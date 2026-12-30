package telemetry

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"sync"
	"time"

	"github.com/Dvorinka/crowsnest/internal/spool"
)

const (
	TraceStream = "otel_traces"
	LogStream   = "otel_logs"
)

// SpoolWriter appends OTLP batches to the durable disk spool and drains them
// into ClickHouse in native batches. Spool offsets advance only after the
// ClickHouse insert succeeds.
type SpoolWriter struct {
	Sp    *spool.Spool
	Svc   TelemetryStore
	Log   *slog.Logger
	Batch int

	notify chan struct{}
	mu     sync.Mutex
}

func NewSpoolWriter(sp *spool.Spool, svc TelemetryStore, log *slog.Logger) *SpoolWriter {
	if log == nil {
		log = slog.Default()
	}
	return &SpoolWriter{Sp: sp, Svc: svc, Log: log, Batch: 500, notify: make(chan struct{}, 1)}
}

func (w *SpoolWriter) signal() {
	select {
	case w.notify <- struct{}{}:
	default:
	}
}

// AppendTraces writes one validated span batch to the spool.
func (w *SpoolWriter) AppendTraces(env SpanEnvelope) error {
	if w == nil || w.Sp == nil {
		return errors.New("telemetry spool is not configured")
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if _, err := w.Sp.Append(TraceStream, raw); err != nil {
		return err
	}
	w.signal()
	return nil
}

// AppendLogs writes one validated log batch to the spool.
func (w *SpoolWriter) AppendLogs(env LogEnvelope) error {
	if w == nil || w.Sp == nil {
		return errors.New("telemetry spool is not configured")
	}
	raw, err := json.Marshal(env)
	if err != nil {
		return err
	}
	if _, err := w.Sp.Append(LogStream, raw); err != nil {
		return err
	}
	if w.Svc != nil && w.Svc.TailHub() != nil && env.ProjectID != "" {
		w.Svc.TailHub().Publish(env.ProjectID, env.Logs)
	}
	w.signal()
	return nil
}

func (w *SpoolWriter) Run(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	// Coalesce write notifications over 100ms to cut ClickHouse insert batches
	// and commit.meta fsync overhead under burst load; flush immediately >= 256 KiB.
	var coalesce *time.Timer
	var coalesceC <-chan time.Time
	stopCoalesce := func() {
		if coalesce != nil {
			if !coalesce.Stop() {
				select {
				case <-coalesce.C:
				default:
				}
			}
			coalesce = nil
			coalesceC = nil
		}
	}
	defer stopCoalesce()
	for {
		select {
		case <-ctx.Done():
			stopCoalesce()
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = w.Flush(flushCtx)
			cancel()
			return
		case <-w.notify:
			if w.Sp != nil && w.Sp.Stats().PendingBytes >= 256<<10 {
				stopCoalesce()
				_ = w.Flush(ctx)
			} else if coalesce == nil {
				coalesce = time.NewTimer(100 * time.Millisecond)
				coalesceC = coalesce.C
			}
		case <-coalesceC:
			coalesce = nil
			coalesceC = nil
			_ = w.Flush(ctx)
		case <-ticker.C:
			stopCoalesce()
			_ = w.Flush(ctx)
		}
	}
}

// Flush drains one spool batch into ClickHouse. The spool offset is committed
// only when all inserts in the batch succeed; retries reuse a deterministic
// deduplication token so a partial failure is exactly-once at the block level.
func (w *SpoolWriter) Flush(ctx context.Context) error {
	if w == nil || w.Sp == nil {
		return nil
	}
	w.mu.Lock()
	defer w.mu.Unlock()
	if w.Svc == nil || !w.Svc.Enabled() {
		return nil
	}
	if !w.Svc.Available(ctx) {
		return w.Svc.Err()
	}
	batchSize := w.Batch
	if batchSize <= 0 || batchSize > 5000 {
		batchSize = 500
	}
	var err error
	for {
		var n int
		n, err = w.Sp.DrainBatch(ctx, batchSize, func(records []spool.Record) error {
			var spans []TraceRecord
			var logs []LogRecord
			var firstSpan, firstLog spool.Offset
			haveSpan, haveLog := false, false
			var spanRecs, logRecs []spool.Record
			for _, rec := range records {
				switch rec.Stream {
				case TraceStream:
					if !haveSpan {
						firstSpan, haveSpan = rec.Offset, true
					}
					var env SpanEnvelope
					if err := json.Unmarshal(rec.Payload, &env); err != nil {
						w.Log.Error("corrupt trace spool envelope skipped", "error", err)
						continue
					}
					spans = append(spans, env.Spans...)
					spanRecs = append(spanRecs, rec)
				case LogStream:
					if !haveLog {
						firstLog, haveLog = rec.Offset, true
					}
					var env LogEnvelope
					if err := json.Unmarshal(rec.Payload, &env); err != nil {
						w.Log.Error("corrupt log spool envelope skipped", "error", err)
						continue
					}
					logs = append(logs, env.Logs...)
					logRecs = append(logRecs, rec)
				}
			}
			if len(spans) > 0 {
				token := batchDedupeToken("crowsnest-traces", firstSpan, spanRecs)
				if err := w.Svc.InsertTraces(ctx, spans, token); err != nil {
					return err
				}
			}
			if len(logs) > 0 {
				token := batchDedupeToken("crowsnest-logs", firstLog, logRecs)
				if err := w.Svc.InsertLogs(ctx, logs, token); err != nil {
					return err
				}
			}
			return nil
		})
		if err != nil || n < batchSize || ctx.Err() != nil {
			break
		}
	}
	if err != nil && !errors.Is(err, spool.ErrClosed) && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

// Stats returns the counters of the underlying telemetry spool.
func (w *SpoolWriter) Stats() spool.Stats {
	if w == nil || w.Sp == nil {
		return spool.Stats{}
	}
	return w.Sp.Stats()
}

func batchDedupeToken(prefix string, first spool.Offset, records []spool.Record) string {
	h := sha256.New()
	h.Write([]byte(prefix))
	fmt.Fprintf(h, ":%d:%d:", first.Segment, first.Pos)
	for _, rec := range records {
		h.Write([]byte(rec.Stream))
		h.Write([]byte{0})
		h.Write(rec.Payload)
		h.Write([]byte{0})
	}
	return prefix + "-" + hex.EncodeToString(h.Sum(nil))[:24]
}

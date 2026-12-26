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

	"github.com/ClickHouse/clickhouse-go/v2"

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
	Svc   *Service
	Log   *slog.Logger
	Batch int

	notify chan struct{}
	mu     sync.Mutex
}

func NewSpoolWriter(sp *spool.Spool, svc *Service, log *slog.Logger) *SpoolWriter {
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
				if err := w.insertTraces(ctx, spans, token); err != nil {
					return err
				}
			}
			if len(logs) > 0 {
				token := batchDedupeToken("crowsnest-logs", firstLog, logRecs)
				if err := w.insertLogs(ctx, logs, token); err != nil {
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

type traceInsertRow struct {
	Timestamp          time.Time           `ch:"Timestamp"`
	TraceID            string              `ch:"TraceId"`
	SpanID             string              `ch:"SpanId"`
	ParentSpanID       string              `ch:"ParentSpanId"`
	TraceState         string              `ch:"TraceState"`
	SpanName           string              `ch:"SpanName"`
	SpanKind           string              `ch:"SpanKind"`
	ServiceName        string              `ch:"ServiceName"`
	ResourceAttributes map[string]string   `ch:"ResourceAttributes"`
	ScopeName          string              `ch:"ScopeName"`
	ScopeVersion       string              `ch:"ScopeVersion"`
	SpanAttributes     map[string]string   `ch:"SpanAttributes"`
	Duration           int64               `ch:"Duration"`
	StatusCode         string              `ch:"StatusCode"`
	StatusMessage      string              `ch:"StatusMessage"`
	ProjectID          string              `ch:"ProjectId"`
	WorkspaceID        string              `ch:"WorkspaceId"`
	EntityIDs          []string            `ch:"EntityIds"`
	EffectiveKind      string              `ch:"EffectiveKind"`
	DependencyType     string              `ch:"DependencyType"`
	DependencySystem   string              `ch:"DependencySystem"`
	DependencyTarget   string              `ch:"DependencyTarget"`
	DependencyEntityID string              `ch:"DependencyEntityId"`
	IngestDedupeToken  string              `ch:"IngestDedupeToken"`
	EventsName         []string            `ch:"Events.Name"`
	EventsTimeUnixNano []uint64            `ch:"Events.TimeUnixNano"`
	EventsAttributes   []map[string]string `ch:"Events.Attributes"`
	LinksTraceID       []string            `ch:"Links.TraceId"`
	LinksSpanID        []string            `ch:"Links.SpanId"`
	LinksTraceState    []string            `ch:"Links.TraceState"`
	LinksAttributes    []map[string]string `ch:"Links.Attributes"`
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

type logInsertRow struct {
	Timestamp          time.Time         `ch:"Timestamp"`
	TraceID            string            `ch:"TraceId"`
	SpanID             string            `ch:"SpanId"`
	TraceFlags         uint32            `ch:"TraceFlags"`
	SeverityText       string            `ch:"SeverityText"`
	SeverityNumber     int32             `ch:"SeverityNumber"`
	ServiceName        string            `ch:"ServiceName"`
	Body               string            `ch:"Body"`
	ResourceSchemaURL  string            `ch:"ResourceSchemaUrl"`
	ResourceAttributes map[string]string `ch:"ResourceAttributes"`
	ScopeSchemaURL     string            `ch:"ScopeSchemaUrl"`
	ScopeName          string            `ch:"ScopeName"`
	ScopeVersion       string            `ch:"ScopeVersion"`
	ScopeAttributes    map[string]string `ch:"ScopeAttributes"`
	LogAttributes      map[string]string `ch:"LogAttributes"`
	ProjectID          string            `ch:"ProjectId"`
	WorkspaceID        string            `ch:"WorkspaceId"`
	EntityIDs          []string          `ch:"EntityIds"`
	IngestDedupeToken  string            `ch:"IngestDedupeToken"`
}

const traceInsertColumns = "Timestamp, TraceId, SpanId, ParentSpanId, TraceState, SpanName, SpanKind, ServiceName, ResourceAttributes, ScopeName, ScopeVersion, SpanAttributes, Duration, StatusCode, StatusMessage, ProjectId, WorkspaceId, EntityIds, EffectiveKind, DependencyType, DependencySystem, DependencyTarget, DependencyEntityId, IngestDedupeToken, Events.Name, Events.TimeUnixNano, Events.Attributes, Links.TraceId, Links.SpanId, Links.TraceState, Links.Attributes"

const logInsertColumns = "Timestamp, TraceId, SpanId, TraceFlags, SeverityText, SeverityNumber, ServiceName, Body, ResourceSchemaUrl, ResourceAttributes, ScopeSchemaUrl, ScopeName, ScopeVersion, ScopeAttributes, LogAttributes, ProjectId, WorkspaceId, EntityIds, IngestDedupeToken"

func (w *SpoolWriter) insertTraces(ctx context.Context, rows []TraceRecord, token string) error {
	insCtx := clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"insert_deduplication_token": token}))
	batch, err := w.Svc.Writer().PrepareBatch(insCtx, "INSERT INTO otel_traces ("+traceInsertColumns+")")
	if err != nil {
		return fmt.Errorf("prepare otel_traces insert: %w", err)
	}
	for i := range rows {
		r := rows[i]
		insert := traceInsertRow{
			Timestamp: r.Timestamp, TraceID: r.TraceID, SpanID: r.SpanID, ParentSpanID: r.ParentSpanID,
			TraceState: r.TraceState, SpanName: r.SpanName, SpanKind: r.SpanKind, ServiceName: r.ServiceName,
			ResourceAttributes: r.ResourceAttributes, ScopeName: r.ScopeName, ScopeVersion: r.ScopeVersion,
			SpanAttributes: r.SpanAttributes, Duration: r.Duration, StatusCode: r.StatusCode, StatusMessage: r.StatusMessage,
			ProjectID: r.ProjectID, WorkspaceID: r.WorkspaceID, EntityIDs: r.EntityIDs, EffectiveKind: r.EffectiveKind,
			DependencyType: r.DependencyType, DependencySystem: r.DependencySystem, DependencyTarget: r.DependencyTarget,
			DependencyEntityID: r.DependencyEntityID, IngestDedupeToken: token,
			EventsName: make([]string, 0, len(r.Events)), EventsTimeUnixNano: make([]uint64, 0, len(r.Events)), EventsAttributes: make([]map[string]string, 0, len(r.Events)),
			LinksTraceID: make([]string, 0, len(r.Links)), LinksSpanID: make([]string, 0, len(r.Links)), LinksTraceState: make([]string, 0, len(r.Links)), LinksAttributes: make([]map[string]string, 0, len(r.Links)),
		}
		for _, ev := range r.Events {
			attrs := ev.Attributes
			if attrs == nil {
				attrs = map[string]string{}
			}
			insert.EventsName = append(insert.EventsName, ev.Name)
			insert.EventsTimeUnixNano = append(insert.EventsTimeUnixNano, ev.TimeUnixNano)
			insert.EventsAttributes = append(insert.EventsAttributes, attrs)
		}
		for _, lk := range r.Links {
			attrs := lk.Attributes
			if attrs == nil {
				attrs = map[string]string{}
			}
			insert.LinksTraceID = append(insert.LinksTraceID, lk.TraceID)
			insert.LinksSpanID = append(insert.LinksSpanID, lk.SpanID)
			insert.LinksTraceState = append(insert.LinksTraceState, lk.TraceState)
			insert.LinksAttributes = append(insert.LinksAttributes, attrs)
		}
		if err := batch.AppendStruct(&insert); err != nil {
			return fmt.Errorf("append otel_traces row: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("insert otel_traces: %w", err)
	}
	return nil
}

func (w *SpoolWriter) insertLogs(ctx context.Context, rows []LogRecord, token string) error {
	insCtx := clickhouse.Context(ctx, clickhouse.WithSettings(clickhouse.Settings{"insert_deduplication_token": token}))
	batch, err := w.Svc.Writer().PrepareBatch(insCtx, "INSERT INTO otel_logs ("+logInsertColumns+")")
	if err != nil {
		return fmt.Errorf("prepare otel_logs insert: %w", err)
	}
	for i := range rows {
		r := rows[i]
		insert := logInsertRow{
			Timestamp: r.Timestamp, TraceID: r.TraceID, SpanID: r.SpanID, TraceFlags: r.TraceFlags,
			SeverityText: r.SeverityText, SeverityNumber: r.SeverityNumber, ServiceName: r.ServiceName, Body: r.Body,
			ResourceSchemaURL: r.ResourceSchemaURL, ResourceAttributes: r.ResourceAttributes, ScopeSchemaURL: r.ScopeSchemaURL,
			ScopeName: r.ScopeName, ScopeVersion: r.ScopeVersion, ScopeAttributes: r.ScopeAttributes,
			LogAttributes: r.LogAttributes, ProjectID: r.ProjectID, WorkspaceID: r.WorkspaceID, EntityIDs: r.EntityIDs,
			IngestDedupeToken: token,
		}
		if err := batch.AppendStruct(&insert); err != nil {
			return fmt.Errorf("append otel_logs row: %w", err)
		}
	}
	if err := batch.Send(); err != nil {
		return fmt.Errorf("insert otel_logs: %w", err)
	}
	return nil
}

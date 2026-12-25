package telemetry

import (
	"context"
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
	w.signal()
	return nil
}

func (w *SpoolWriter) Run(ctx context.Context) {
	ticker := time.NewTicker(500 * time.Millisecond)
	defer ticker.Stop()
	for {
		select {
		case <-ctx.Done():
			flushCtx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
			_ = w.Flush(flushCtx)
			cancel()
			return
		case <-w.notify:
			_ = w.Flush(ctx)
		case <-ticker.C:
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
	_, err := w.Sp.DrainBatch(ctx, batchSize, func(records []spool.Record) error {
		var spans []TraceRecord
		var logs []LogRecord
		var firstSpan, firstLog spool.Offset
		haveSpan, haveLog := false, false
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
			}
		}
		if len(spans) > 0 {
			token := fmt.Sprintf("crowsnest-traces-%d-%d-%d", firstSpan.Segment, firstSpan.Pos, len(spans))
			if err := w.insertTraces(ctx, spans, token); err != nil {
				return err
			}
		}
		if len(logs) > 0 {
			token := fmt.Sprintf("crowsnest-logs-%d-%d-%d", firstLog.Segment, firstLog.Pos, len(logs))
			if err := w.insertLogs(ctx, logs, token); err != nil {
				return err
			}
		}
		return nil
	})
	if err != nil && !errors.Is(err, spool.ErrClosed) && !errors.Is(err, context.Canceled) {
		return err
	}
	return nil
}

type traceInsertRow struct {
	Timestamp          time.Time         `ch:"Timestamp"`
	TraceID            string            `ch:"TraceId"`
	SpanID             string            `ch:"SpanId"`
	ParentSpanID       string            `ch:"ParentSpanId"`
	TraceState         string            `ch:"TraceState"`
	SpanName           string            `ch:"SpanName"`
	SpanKind           string            `ch:"SpanKind"`
	ServiceName        string            `ch:"ServiceName"`
	ResourceAttributes map[string]string `ch:"ResourceAttributes"`
	ScopeName          string            `ch:"ScopeName"`
	ScopeVersion       string            `ch:"ScopeVersion"`
	SpanAttributes     map[string]string `ch:"SpanAttributes"`
	Duration           int64             `ch:"Duration"`
	StatusCode         string            `ch:"StatusCode"`
	StatusMessage      string            `ch:"StatusMessage"`
	ProjectID          string            `ch:"ProjectId"`
	WorkspaceID        string            `ch:"WorkspaceId"`
	EntityIDs          []string          `ch:"EntityIds"`
	EffectiveKind      string            `ch:"EffectiveKind"`
	DependencyType     string            `ch:"DependencyType"`
	DependencySystem   string            `ch:"DependencySystem"`
	DependencyTarget   string            `ch:"DependencyTarget"`
	DependencyEntityID string            `ch:"DependencyEntityId"`
	IngestDedupeToken  string            `ch:"IngestDedupeToken"`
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

const traceInsertColumns = "Timestamp, TraceId, SpanId, ParentSpanId, TraceState, SpanName, SpanKind, ServiceName, ResourceAttributes, ScopeName, ScopeVersion, SpanAttributes, Duration, StatusCode, StatusMessage, ProjectId, WorkspaceId, EntityIds, EffectiveKind, DependencyType, DependencySystem, DependencyTarget, DependencyEntityId, IngestDedupeToken"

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

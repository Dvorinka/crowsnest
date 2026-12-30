package telemetry

import (
	"context"
	"errors"
	"strings"
	"time"
)

// Sentinel errors shared by every telemetry store implementation. ErrDisabled,
// ErrUnavailable and ErrTooLarge are declared alongside the OTLP/service code.
var (
	// ErrBadQuery marks a caller query that cannot be compiled or is invalid.
	ErrBadQuery = errors.New("telemetry: bad query")
)

// IsBadQuery reports whether err is an invalid search query from internal/query
// or a store-specific ErrBadQuery.
func IsBadQuery(err error) bool {
	if err == nil {
		return false
	}
	if errors.Is(err, ErrBadQuery) {
		return true
	}
	return strings.HasPrefix(err.Error(), "query: invalid")
}

// RetentionResult reports how many rows DropBefore removed and from which
// logical signals.
type RetentionResult struct {
	Logs         int64 `json:"logs"`
	Traces       int64 `json:"traces"`
	Events       int64 `json:"events"`
	Sessions     int64 `json:"sessions"`
	Persons      int64 `json:"persons,omitempty"`
	DistinctIDs  int64 `json:"distinctIds,omitempty"`
	TotalDeleted int64 `json:"totalDeleted"`
}

// TableUsage reports one table's disk and row footprint.
type TableUsage struct {
	Table       string `json:"table"`
	Rows        int64  `json:"rows"`
	BytesOnDisk int64  `json:"bytesOnDisk"`
}

// DiskUsage reports the telemetry store's footprint.
type DiskUsage struct {
	Backend    string       `json:"backend"`
	Tables     []TableUsage `json:"tables"`
	TotalRows  int64        `json:"totalRows"`
	TotalBytes int64        `json:"totalBytes"`
}

// TelemetryStore is the backend-neutral contract for logs, traces, product
// events, sessions and rollups. All data structs are plain Go values; no
// ClickHouse driver type leaks through the interface. Implementations must
// fail closed: every method scopes reads and writes to its projectID argument
// (or to the project carried by the summary record).
type TelemetryStore interface {
	SessionsStore
	EventsStore
	LogsStore
	TracesStore
	RollupsStore
	LifecycleStore
}

// LifecycleStore exposes availability, retention and footprint operations.
type LifecycleStore interface {
	Enabled() bool
	Available(ctx context.Context) bool
	Status(ctx context.Context) Status
	Err() error
	Close() error
	TailHub() *LogTailHub
	// DropBefore deletes rows older than before across the store's tables.
	DropBefore(ctx context.Context, before time.Time) (RetentionResult, error)
	// DiskUsage reports per-table and total storage footprint.
	DiskUsage(ctx context.Context) (DiskUsage, error)
	// InsertTraces durably writes validated spans. token is idempotent for
	// spool retries where the backend supports deduplication.
	InsertTraces(ctx context.Context, rows []TraceRecord, token string) error
	// InsertLogs durably writes validated log records.
	InsertLogs(ctx context.Context, rows []LogRecord, token string) error
}

// SessionsStore is the browser session index (replays).
type SessionsStore interface {
	UpsertReplaySession(ctx context.Context, rec ReplaySessionSummary) error
	ListReplaySessions(ctx context.Context, projectID string, start, end time.Time, errorsOnly bool, limit int) ([]ReplaySessionSummary, error)
	GetReplaySession(ctx context.Context, projectID, sessionID string) (ReplaySessionSummary, error)
	ReplaySessionsByDistinctID(ctx context.Context, projectID, distinctID string, limit int) ([]ReplaySessionSummary, error)
	DeleteReplaySessionsByDistinctID(ctx context.Context, projectID, distinctID string) (int64, error)
}

// EventsStore is the product analytics event/person surface.
type EventsStore interface {
	InsertProductEvents(ctx context.Context, events []ProductEvent) error
	AnalyticsOverview(ctx context.Context, f ProductAnalyticsFilter) (AnalyticsOverview, error)
	AnalyticsTrends(ctx context.Context, f ProductAnalyticsFilter) (AnalyticsTrends, error)
	AnalyticsFunnels(ctx context.Context, projectID string, steps []string, start, end time.Time) (AnalyticsFunnels, error)
	AnalyticsRetention(ctx context.Context, projectID, startEvent, returnEvent string, start, end time.Time) (AnalyticsRetention, error)
	AnalyticsPersons(ctx context.Context, projectID, search string, limit int) ([]AnalyticsPerson, error)
	AnalyticsPersonDetail(ctx context.Context, projectID, personID string, sessionLimit int) (AnalyticsPersonDetail, error)
	DeleteProductPerson(ctx context.Context, projectID, distinctID string) (ProductDeleteCounts, error)
	ProductBucketCounts(ctx context.Context, projectID, event string, start, end time.Time, step, timeout time.Duration) ([]TimeCount, error)
}

// LogsStore is the log search, histogram, facet and alerting count surface.
type LogsStore interface {
	QueryLogs(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) (LogQueryResult, error)
	SearchLogs(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]LogRow, error)
	CountQuery(ctx context.Context, projectID, signal, input string, start, end time.Time, timeout time.Duration) (int64, error)
	BucketCounts(ctx context.Context, projectID, signal string, start, end time.Time, step, timeout time.Duration) ([]TimeCount, error)
}

// TracesStore is the trace list/detail/search and bounded span sample surface.
type TracesStore interface {
	ListTraces(ctx context.Context, opts TraceListOptions) (TraceListResult, error)
	GetTrace(ctx context.Context, projectID, traceID string, limit int) (TraceDetailResult, error)
	SearchTraces(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]TraceRow, error)
	SampleSpans(ctx context.Context, projectID string, start, end time.Time, limit int) ([]SpanEdge, int, bool, error)
}

// RollupsStore serves service/dependency RED aggregates and sparklines. In
// PostgreSQL these are computed from the trace table on demand; ClickHouse
// serves materialized one-minute rollups.
type RollupsStore interface {
	ServiceMetrics(ctx context.Context, projectID string, start, end time.Time) ([]ServiceMetric, error)
	DependencyMetrics(ctx context.Context, projectID string, start, end time.Time) ([]DependencyMetric, error)
	ServiceSparklines(ctx context.Context, projectID string, start, end time.Time, buckets int) (map[string][]float64, error)
}

// Compile-time guarantees that both backends satisfy the shared contract.
var (
	_ TelemetryStore = (*Service)(nil)
	_ TelemetryStore = (*PGStore)(nil)
)

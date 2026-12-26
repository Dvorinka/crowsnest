package telemetry

import (
	"context"
	"fmt"
	"strings"
	"time"
)

type migration struct {
	Version    string
	Statements []string
}

// migrations are applied in order by Migrate. Versions are dates so new
// schema changes append after existing rows.
var migrations = []migration{
	{
		Version: "2026122501_otel_tables",
		Statements: []string{
			`CREATE TABLE IF NOT EXISTS otel_traces (
				Timestamp DateTime64(9) CODEC(Delta, ZSTD(1)),
				TraceId String CODEC(ZSTD(1)),
				SpanId String CODEC(ZSTD(1)),
				ParentSpanId String CODEC(ZSTD(1)),
				TraceState String CODEC(ZSTD(1)),
				SpanName LowCardinality(String) CODEC(ZSTD(1)),
				SpanKind LowCardinality(String) CODEC(ZSTD(1)),
				ServiceName LowCardinality(String) CODEC(ZSTD(1)),
				ResourceAttributes Map(LowCardinality(String), String) CODEC(ZSTD(1)),
				ScopeName String CODEC(ZSTD(1)),
				ScopeVersion String CODEC(ZSTD(1)),
				SpanAttributes Map(LowCardinality(String), String) CODEC(ZSTD(1)),
				Duration Int64 CODEC(ZSTD(1)),
				StatusCode LowCardinality(String) CODEC(ZSTD(1)),
				StatusMessage String CODEC(ZSTD(1)),
				Events Nested(Name String, TimeUnixNano UInt64, Attributes Map(LowCardinality(String), String)) CODEC(ZSTD(1)),
				Links Nested(TraceId String, SpanId String, TraceState String, Attributes Map(LowCardinality(String), String)) CODEC(ZSTD(1)),
				ProjectId LowCardinality(String) CODEC(ZSTD(1)),
				WorkspaceId LowCardinality(String) CODEC(ZSTD(1)),
				EntityIds Array(String) CODEC(ZSTD(1)),
				EffectiveKind LowCardinality(String) CODEC(ZSTD(1)),
				IngestDedupeToken String CODEC(ZSTD(1))
			) ENGINE = MergeTree
			PARTITION BY toDate(Timestamp)
			ORDER BY (ProjectId, ServiceName, EffectiveKind, toUnixTimestamp64Nano(Timestamp), TraceId, SpanId)
			TTL toDateTime(Timestamp) + INTERVAL 14 DAY DELETE
			SETTINGS non_replicated_deduplication_window = 1000, index_granularity = 8192`,
			`CREATE TABLE IF NOT EXISTS otel_logs (
				Timestamp DateTime64(9) CODEC(Delta, ZSTD(1)),
				TraceId String CODEC(ZSTD(1)),
				SpanId String CODEC(ZSTD(1)),
				TraceFlags UInt32,
				SeverityText LowCardinality(String) CODEC(ZSTD(1)),
				SeverityNumber Int32,
				ServiceName LowCardinality(String) CODEC(ZSTD(1)),
				Body String CODEC(ZSTD(1)),
				ResourceSchemaUrl String CODEC(ZSTD(1)),
				ResourceAttributes Map(LowCardinality(String), String) CODEC(ZSTD(1)),
				ScopeSchemaUrl String CODEC(ZSTD(1)),
				ScopeName String CODEC(ZSTD(1)),
				ScopeVersion String CODEC(ZSTD(1)),
				ScopeAttributes Map(LowCardinality(String), String) CODEC(ZSTD(1)),
				LogAttributes Map(LowCardinality(String), String) CODEC(ZSTD(1)),
				ProjectId LowCardinality(String) CODEC(ZSTD(1)),
				WorkspaceId LowCardinality(String) CODEC(ZSTD(1)),
				EntityIds Array(String) CODEC(ZSTD(1)),
				IngestDedupeToken String CODEC(ZSTD(1))
			) ENGINE = MergeTree
			PARTITION BY toDate(Timestamp)
			ORDER BY (ProjectId, SeverityText, Timestamp, TraceId)
			TTL toDateTime(Timestamp) + INTERVAL 14 DAY DELETE
			SETTINGS non_replicated_deduplication_window = 1000, index_granularity = 8192`,
		},
	},
	{
		Version: "2026122502_span_dependency_metrics",
		Statements: []string{
			`ALTER TABLE otel_traces ADD COLUMN IF NOT EXISTS DependencyType LowCardinality(String) DEFAULT '' CODEC(ZSTD(1))`,
			`ALTER TABLE otel_traces ADD COLUMN IF NOT EXISTS DependencySystem LowCardinality(String) DEFAULT '' CODEC(ZSTD(1))`,
			`ALTER TABLE otel_traces ADD COLUMN IF NOT EXISTS DependencyTarget LowCardinality(String) DEFAULT '' CODEC(ZSTD(1))`,
			`ALTER TABLE otel_traces ADD COLUMN IF NOT EXISTS DependencyEntityId String DEFAULT '' CODEC(ZSTD(1))`,
			`CREATE TABLE IF NOT EXISTS span_metrics_1m (
				ProjectId LowCardinality(String),
				Minute DateTime,
				ServiceName LowCardinality(String),
				EffectiveKind LowCardinality(String),
				StatusCode LowCardinality(String),
				RequestCount UInt64,
				ErrorCount UInt64,
				DurationSum UInt64,
				DurationQuantiles AggregateFunction(quantiles(0.5, 0.95, 0.99), Int64)
			) ENGINE = AggregatingMergeTree
			PARTITION BY toDate(Minute)
			ORDER BY (ProjectId, Minute, ServiceName, EffectiveKind, StatusCode)
			TTL Minute + INTERVAL 90 DAY DELETE`,
			`CREATE MATERIALIZED VIEW IF NOT EXISTS span_metrics_1m_mv TO span_metrics_1m AS
			SELECT
				ProjectId,
				toStartOfMinute(Timestamp) AS Minute,
				ServiceName,
				EffectiveKind,
				StatusCode,
				count() AS RequestCount,
				countIf(StatusCode = 'error') AS ErrorCount,
				sum(Duration) AS DurationSum,
				quantilesState(0.5, 0.95, 0.99)(Duration) AS DurationQuantiles
			FROM otel_traces
			WHERE EffectiveKind IN ('server', 'consumer')
			   OR (ParentSpanId = '' AND EffectiveKind NOT IN ('client', 'producer'))
			GROUP BY ProjectId, Minute, ServiceName, EffectiveKind, StatusCode`,
			`CREATE TABLE IF NOT EXISTS dependency_metrics_1m (
				ProjectId LowCardinality(String),
				Minute DateTime,
				ServiceName LowCardinality(String),
				DependencyType LowCardinality(String),
				DependencySystem LowCardinality(String),
				DependencyTarget LowCardinality(String),
				DependencyEntityId String,
				CallCount UInt64,
				ErrorCount UInt64,
				DurationSum UInt64,
				DurationQuantiles AggregateFunction(quantiles(0.5, 0.95, 0.99), Int64)
			) ENGINE = AggregatingMergeTree
			PARTITION BY toDate(Minute)
			ORDER BY (ProjectId, Minute, ServiceName, DependencyType, DependencySystem, DependencyTarget, DependencyEntityId)
			TTL Minute + INTERVAL 90 DAY DELETE`,
			`CREATE MATERIALIZED VIEW IF NOT EXISTS dependency_metrics_1m_mv TO dependency_metrics_1m AS
			SELECT
				ProjectId,
				toStartOfMinute(Timestamp) AS Minute,
				ServiceName,
				DependencyType,
				DependencySystem,
				DependencyTarget,
				DependencyEntityId,
				count() AS CallCount,
				countIf(StatusCode = 'error') AS ErrorCount,
				sum(Duration) AS DurationSum,
				quantilesState(0.5, 0.95, 0.99)(Duration) AS DurationQuantiles
			FROM otel_traces
			WHERE DependencyEntityId != ''
			GROUP BY ProjectId, Minute, ServiceName, DependencyType, DependencySystem, DependencyTarget, DependencyEntityId`,
		},
	},
	{
		Version: "2026122503_product_analytics",
		Statements: []string{
			`CREATE TABLE IF NOT EXISTS product_events (
				EventId String CODEC(ZSTD(1)),
				ProjectId LowCardinality(String) CODEC(ZSTD(1)),
				WorkspaceId LowCardinality(String) CODEC(ZSTD(1)),
				Timestamp DateTime64(3),
				Event LowCardinality(String) CODEC(ZSTD(1)),
				DistinctId String CODEC(ZSTD(1)),
				PersonId String CODEC(ZSTD(1)),
				Properties Map(String, String) CODEC(ZSTD(1)),
				Source LowCardinality(String) CODEC(ZSTD(1)),
				IngestDedupeToken String CODEC(ZSTD(1))
			) ENGINE = MergeTree
			PARTITION BY toDate(Timestamp)
			ORDER BY (ProjectId, Event, Timestamp, EventId)
			TTL toDateTime(Timestamp) + INTERVAL 180 DAY DELETE
			SETTINGS non_replicated_deduplication_window = 1000, index_granularity = 8192`,
			`CREATE TABLE IF NOT EXISTS persons (
				ProjectId LowCardinality(String) CODEC(ZSTD(1)),
				PersonId String CODEC(ZSTD(1)),
				Properties Map(String, String) CODEC(ZSTD(1)),
				DistinctIds Array(String) CODEC(ZSTD(1)),
				FirstSeenAt DateTime64(3),
				LastSeenAt DateTime64(3),
				CreatedAt DateTime64(3) DEFAULT now64(3)
			) ENGINE = ReplacingMergeTree(LastSeenAt)
			ORDER BY (ProjectId, PersonId)
			TTL toDateTime(LastSeenAt) + INTERVAL 365 DAY DELETE`,
			`CREATE TABLE IF NOT EXISTS person_distinct_ids (
				ProjectId LowCardinality(String) CODEC(ZSTD(1)),
				DistinctId String CODEC(ZSTD(1)),
				PersonId String CODEC(ZSTD(1)),
				FirstSeenAt DateTime64(3),
				LastSeenAt DateTime64(3)
			) ENGINE = ReplacingMergeTree(LastSeenAt)
			ORDER BY (ProjectId, DistinctId)
			TTL toDateTime(LastSeenAt) + INTERVAL 365 DAY DELETE`,
			`CREATE TABLE IF NOT EXISTS session_replay_events (
				ProjectId LowCardinality(String) CODEC(ZSTD(1)),
				SessionId String CODEC(ZSTD(1)),
				DistinctId String CODEC(ZSTD(1)),
				PersonId String CODEC(ZSTD(1)),
				StartedAt DateTime64(3),
				EndedAt DateTime64(3),
				DurationMs UInt64,
				PageCount UInt32,
				ClickCount UInt32,
				ErrorCount UInt32,
				RageClickCount UInt32,
				Browser LowCardinality(String) CODEC(ZSTD(1)),
				Device LowCardinality(String) CODEC(ZSTD(1)),
				Country LowCardinality(String) CODEC(ZSTD(1)),
				ChunkCount UInt32
			) ENGINE = ReplacingMergeTree(EndedAt)
			ORDER BY (ProjectId, StartedAt, SessionId)
			TTL toDateTime(StartedAt) + INTERVAL 30 DAY DELETE`,
		},
	},
}

// Migrate creates or verifies ClickHouse telemetry tables. It is safe to
// repeat: already-applied versions are skipped and DDL is IF NOT EXISTS.
func (s *Service) Migrate(ctx context.Context) (int, error) {
	if !s.Enabled() {
		return 0, ErrDisabled
	}
	pingCtx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	if err := s.write.Ping(pingCtx); err != nil {
		s.record(false, err)
		return 0, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	s.record(true, nil)
	if err := s.write.Exec(ctx, `CREATE TABLE IF NOT EXISTS schema_migrations (
		version String,
		applied_at DateTime64(3) DEFAULT now64(3)
	) ENGINE = MergeTree ORDER BY version`); err != nil {
		return 0, fmt.Errorf("telemetry: create schema_migrations: %w", err)
	}
	applied := 0
	for _, m := range migrations {
		var count uint64
		if err := s.write.QueryRow(ctx, `SELECT count() FROM schema_migrations WHERE version = ?`, m.Version).Scan(&count); err != nil {
			return applied, fmt.Errorf("telemetry: check migration %s: %w", m.Version, err)
		}
		if count > 0 {
			continue
		}
		for _, stmt := range m.Statements {
			if err := s.write.Exec(ctx, stmt); err != nil {
				return applied, fmt.Errorf("telemetry: migration %s: %w", m.Version, err)
			}
		}
		if err := s.write.Exec(ctx, `INSERT INTO schema_migrations (version) VALUES (?)`, m.Version); err != nil {
			return applied, fmt.Errorf("telemetry: record migration %s: %w", m.Version, err)
		}
		applied++
	}
	return applied, nil
}

// AppliedMigrations lists recorded migration versions.
func (s *Service) AppliedMigrations(ctx context.Context) ([]string, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	rows, err := s.write.Query(ctx, `SELECT version FROM schema_migrations ORDER BY version`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []string{}
	for rows.Next() {
		var v string
		if err := rows.Scan(&v); err != nil {
			return nil, err
		}
		out = append(out, v)
	}
	return out, rows.Err()
}

// MigrationCount is the number of migrations known to this binary.
func MigrationCount() int { return len(migrations) }

// TableNames returns expected telemetry tables for health and doctor output.
func TableNames() []string {
	return []string{"otel_traces", "otel_logs", "span_metrics_1m", "dependency_metrics_1m", "product_events", "persons", "person_distinct_ids", "session_replay_events", "schema_migrations"}
}

// TrimURL removes credentials from a ClickHouse URL for display.
func TrimURL(raw string) string {
	raw = strings.TrimSpace(raw)
	if raw == "" {
		return ""
	}
	if i := strings.Index(raw, "@"); i >= 0 {
		if s := strings.Index(raw, "://"); s >= 0 && s+3 < i {
			raw = raw[:s+3] + "***@" + raw[i+1:]
		}
	}
	return raw
}

package telemetry

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/query"
)

// PostgresLogSchema and PostgresTraceSchema map the shared search grammar to
// the PostgreSQL telemetry tables. Expressions are trusted server constants.
var PostgresLogSchema = query.Schema{
	Table:         "telemetry_logs",
	ProjectColumn: "project_id",
	TimeColumn:    "ts",
	TextColumns:   []string{"body", "severity_text", "service_name"},
	Columns: map[string]query.Column{
		"service":   {Expr: "service_name", Type: query.TypeString},
		"severity":  {Expr: "severity_text", Type: query.TypeString},
		"level":     {Expr: "severity_text", Type: query.TypeString},
		"body":      {Expr: "body", Type: query.TypeString},
		"message":   {Expr: "body", Type: query.TypeString},
		"trace":     {Expr: "trace_id", Type: query.TypeString},
		"span":      {Expr: "span_id", Type: query.TypeString},
		"scope":     {Expr: "scope_name", Type: query.TypeString},
		"host":      {Expr: "COALESCE(resource_attributes->>'host.name', '')", Type: query.TypeString},
		"container": {Expr: "COALESCE(resource_attributes->>'container.name', '')", Type: query.TypeString},
		"env":       {Expr: "COALESCE(resource_attributes->>'deployment.environment', '')", Type: query.TypeString},
		"source":    {Expr: "COALESCE(log_attributes->>'crowsnest.source', '')", Type: query.TypeString},
		"entity":    {Expr: "array_to_string(entity_ids, ',')", Type: query.TypeString},
	},
}

var PostgresTraceSchema = query.Schema{
	Table:         "telemetry_traces",
	ProjectColumn: "project_id",
	TimeColumn:    "ts",
	TextColumns:   []string{"span_name", "service_name", "status_code", "status_message"},
	Columns: map[string]query.Column{
		"service":   {Expr: "service_name", Type: query.TypeString},
		"name":      {Expr: "span_name", Type: query.TypeString},
		"span":      {Expr: "span_name", Type: query.TypeString},
		"kind":      {Expr: "effective_kind", Type: query.TypeString},
		"written":   {Expr: "span_kind", Type: query.TypeString},
		"status":    {Expr: "status_code", Type: query.TypeString},
		"message":   {Expr: "status_message", Type: query.TypeString},
		"trace":     {Expr: "trace_id", Type: query.TypeString},
		"span_id":   {Expr: "span_id", Type: query.TypeString},
		"parent":    {Expr: "parent_span_id", Type: query.TypeString},
		"duration":  {Expr: "(duration_ns / 1000000.0)", Type: query.TypeDuration},
		"scope":     {Expr: "scope_name", Type: query.TypeString},
		"version":   {Expr: "scope_version", Type: query.TypeString},
		"entity":    {Expr: "array_to_string(entity_ids, ',')", Type: query.TypeString},
		"attribute": {Expr: "COALESCE((SELECT string_agg(k, ',') FROM jsonb_object_keys(span_attributes) AS k), '')", Type: query.TypeString},
	},
}

// PGStore is the PostgreSQL-backed TelemetryStore. It is used automatically
// when no ClickHouse URL is configured and stores all telemetry in the Core
// Postgres database with project-scoped rows.
type PGStore struct {
	pool    *pgxpool.Pool
	tailHub *LogTailHub

	mu        sync.Mutex
	available bool
	checkedAt time.Time
	lastErr   string
}

// OpenPostgres opens a PostgreSQL telemetry store over the Core pool.
func OpenPostgres(ctx context.Context, pool *pgxpool.Pool) (*PGStore, error) {
	if pool == nil {
		return nil, errors.New("telemetry: postgres pool is required")
	}
	s := &PGStore{pool: pool, tailHub: NewLogTailHub(128)}
	pingCtx, cancel := context.WithTimeout(ctx, 3*time.Second)
	defer cancel()
	if err := pool.Ping(pingCtx); err != nil {
		s.record(false, err)
		return s, nil
	}
	s.record(true, nil)
	return s, nil
}

func (s *PGStore) Enabled() bool { return s != nil && s.pool != nil }

func (s *PGStore) Available(ctx context.Context) bool {
	if !s.Enabled() {
		return false
	}
	s.mu.Lock()
	if time.Since(s.checkedAt) < 5*time.Second {
		ok := s.available
		s.mu.Unlock()
		return ok
	}
	s.mu.Unlock()
	pingCtx, cancel := context.WithTimeout(ctx, 2*time.Second)
	defer cancel()
	err := s.pool.Ping(pingCtx)
	s.record(err == nil, err)
	return err == nil
}

func (s *PGStore) record(ok bool, err error) {
	s.mu.Lock()
	defer s.mu.Unlock()
	s.available = ok
	s.checkedAt = time.Now().UTC()
	if err != nil {
		s.lastErr = err.Error()
	} else {
		s.lastErr = ""
	}
}

func (s *PGStore) Status(ctx context.Context) Status {
	if !s.Enabled() {
		return Status{Configured: false, Available: false, Backend: "postgres"}
	}
	ok := s.Available(ctx)
	s.mu.Lock()
	defer s.mu.Unlock()
	return Status{
		Configured: true, Available: ok, Backend: "postgres",
		Error: s.lastErr, CheckedAt: s.checkedAt, SchemaVersion: 1,
	}
}

func (s *PGStore) Err() error {
	if s == nil || !s.Enabled() {
		return ErrDisabled
	}
	s.mu.Lock()
	defer s.mu.Unlock()
	if s.lastErr == "" {
		if s.available {
			return nil
		}
		return ErrUnavailable
	}
	return fmt.Errorf("%w: %s", ErrUnavailable, s.lastErr)
}

func (s *PGStore) Close() error { return nil }

func (s *PGStore) TailHub() *LogTailHub {
	if s == nil {
		return nil
	}
	return s.tailHub
}

func (s *PGStore) requireAvailable(ctx context.Context) error {
	if s == nil || !s.Enabled() {
		return ErrDisabled
	}
	if !s.Available(ctx) {
		if err := s.Err(); err != nil {
			return err
		}
		return ErrUnavailable
	}
	return nil
}

func pgRebind(sqlText string) string {
	var b strings.Builder
	idx := 1
	for i := 0; i < len(sqlText); i++ {
		if sqlText[i] == '?' {
			fmt.Fprintf(&b, "$%d", idx)
			idx++
			continue
		}
		b.WriteByte(sqlText[i])
	}
	return b.String()
}

func jsonMapJSON(m map[string]string) []byte {
	if m == nil {
		return []byte("{}")
	}
	raw, err := json.Marshal(m)
	if err != nil {
		return []byte("{}")
	}
	return raw
}

func jsonValue(v any) []byte {
	raw, err := json.Marshal(v)
	if err != nil {
		return []byte("null")
	}
	return raw
}

func decodeStringMap(raw []byte) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]string
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func decodeStringMapFromAny(raw []byte) map[string]string {
	if len(raw) == 0 {
		return nil
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil {
		var direct map[string]string
		if err2 := json.Unmarshal(raw, &direct); err2 == nil {
			return direct
		}
		return nil
	}
	res := make(map[string]string, len(out))
	for k, v := range out {
		switch x := v.(type) {
		case string:
			res[k] = x
		case nil:
			// keep empty string for consistency with flattened properties
			res[k] = ""
		default:
			if b, err := json.Marshal(x); err == nil {
				res[k] = string(b)
			}
		}
	}
	return res
}

func normalizeEntityIDs(ids []string) []string {
	if ids == nil {
		return []string{}
	}
	return ids
}

// InsertTraces writes validated spans, idempotently per project/trace/span.
func (s *PGStore) InsertTraces(ctx context.Context, rows []TraceRecord, token string) error {
	if s == nil || !s.Enabled() || len(rows) == 0 {
		return nil
	}
	if err := s.requireAvailable(ctx); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	const stmt = `INSERT INTO telemetry_traces (
		project_id, trace_id, span_id, workspace_id, ts, parent_span_id, trace_state,
		span_name, span_kind, effective_kind, service_name, resource_attributes,
		scope_name, scope_version, span_attributes, duration_ns, status_code, status_message,
		events, links, entity_ids, dependency_type, dependency_system, dependency_target,
		dependency_entity_id, ingest_dedupe_token)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13,$14,$15::jsonb,$16,$17,$18,$19::jsonb,$20::jsonb,$21,$22,$23,$24,$25,$26)
		ON CONFLICT (project_id, trace_id, span_id) DO NOTHING`
	for i := range rows {
		r := rows[i]
		if r.Timestamp.IsZero() {
			r.Timestamp = time.Now().UTC()
		}
		if r.StatusCode == "" {
			r.StatusCode = "unset"
		}
		events := r.Events
		if events == nil {
			events = []SpanEvent{}
		}
		links := r.Links
		if links == nil {
			links = []SpanLink{}
		}
		if _, err := tx.Exec(ctx, stmt,
			r.ProjectID, r.TraceID, r.SpanID, r.WorkspaceID, r.Timestamp.UTC(), r.ParentSpanID, r.TraceState,
			r.SpanName, r.SpanKind, r.EffectiveKind, r.ServiceName, jsonMapJSON(r.ResourceAttributes),
			r.ScopeName, r.ScopeVersion, jsonMapJSON(r.SpanAttributes), r.Duration, r.StatusCode, r.StatusMessage,
			jsonValue(events), jsonValue(links), normalizeEntityIDs(r.EntityIDs), r.DependencyType, r.DependencySystem,
			r.DependencyTarget, r.DependencyEntityID, token); err != nil {
			return fmt.Errorf("telemetry: insert trace span: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// InsertLogs writes validated logs. A spool retry with the same non-empty
// dedupe token skips a project/token batch that was already stored.
func (s *PGStore) InsertLogs(ctx context.Context, rows []LogRecord, token string) error {
	if s == nil || !s.Enabled() || len(rows) == 0 {
		return nil
	}
	if err := s.requireAvailable(ctx); err != nil {
		return err
	}
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if token != "" {
		seen := map[string]bool{}
		for i := range rows {
			p := rows[i].ProjectID
			if p == "" || seen[p] {
				continue
			}
			var exists bool
			if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM telemetry_logs WHERE project_id = $1 AND ingest_dedupe_token = $2)`, p, token).Scan(&exists); err != nil {
				return err
			}
			if exists {
				seen[p] = true
			}
		}
		filtered := rows[:0]
		for i := range rows {
			if !seen[rows[i].ProjectID] {
				filtered = append(filtered, rows[i])
			}
		}
		rows = filtered
		if len(rows) == 0 {
			return tx.Commit(ctx)
		}
	}
	const stmt = `INSERT INTO telemetry_logs (
		project_id, workspace_id, ts, trace_id, span_id, trace_flags, severity_text, severity_number,
		service_name, body, resource_schema_url, resource_attributes, scope_schema_url, scope_name,
		scope_version, scope_attributes, log_attributes, entity_ids, ingest_dedupe_token)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12::jsonb,$13,$14,$15,$16::jsonb,$17::jsonb,$18,$19)`
	for i := range rows {
		r := rows[i]
		if r.Timestamp.IsZero() {
			r.Timestamp = time.Now().UTC()
		}
		if _, err := tx.Exec(ctx, stmt,
			r.ProjectID, r.WorkspaceID, r.Timestamp.UTC(), r.TraceID, r.SpanID, r.TraceFlags,
			r.SeverityText, r.SeverityNumber, r.ServiceName, r.Body, r.ResourceSchemaURL,
			jsonMapJSON(r.ResourceAttributes), r.ScopeSchemaURL, r.ScopeName, r.ScopeVersion,
			jsonMapJSON(r.ScopeAttributes), jsonMapJSON(r.LogAttributes), normalizeEntityIDs(r.EntityIDs), token); err != nil {
			return fmt.Errorf("telemetry: insert log: %w", err)
		}
	}
	return tx.Commit(ctx)
}

// DropBefore prunes telemetry rows older than before across all signals.
func (s *PGStore) DropBefore(ctx context.Context, before time.Time) (RetentionResult, error) {
	out := RetentionResult{}
	if err := s.requireAvailable(ctx); err != nil {
		return out, err
	}
	cut := before.UTC()
	tx, err := s.pool.Begin(ctx)
	if err != nil {
		return out, err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	del := func(table, column string, target *int64) error {
		tag, err := tx.Exec(ctx, `DELETE FROM `+table+` WHERE `+column+` < $1`, cut)
		if err != nil {
			return err
		}
		*target = tag.RowsAffected()
		out.TotalDeleted += tag.RowsAffected()
		return nil
	}
	if err := del("telemetry_logs", "ts", &out.Logs); err != nil {
		return out, err
	}
	if err := del("telemetry_traces", "ts", &out.Traces); err != nil {
		return out, err
	}
	if err := del("telemetry_product_events", "ts", &out.Events); err != nil {
		return out, err
	}
	if err := del("telemetry_sessions", "started_at", &out.Sessions); err != nil {
		return out, err
	}
	if err := del("telemetry_persons", "last_seen_at", &out.Persons); err != nil {
		return out, err
	}
	if err := del("telemetry_person_distinct_ids", "last_seen_at", &out.DistinctIDs); err != nil {
		return out, err
	}
	if err := tx.Commit(ctx); err != nil {
		return out, err
	}
	return out, nil
}

// DiskUsage reports telemetry table sizes and row counts.
func (s *PGStore) DiskUsage(ctx context.Context) (DiskUsage, error) {
	out := DiskUsage{Backend: "postgres", Tables: []TableUsage{}}
	if err := s.requireAvailable(ctx); err != nil {
		return out, err
	}
	tables := []string{
		"telemetry_logs", "telemetry_traces", "telemetry_product_events",
		"telemetry_sessions", "telemetry_persons", "telemetry_person_distinct_ids",
	}
	for _, table := range tables {
		var rows, size int64
		if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&rows); err != nil {
			return out, err
		}
		if err := s.pool.QueryRow(ctx, `SELECT pg_total_relation_size($1::regclass)`, table).Scan(&size); err != nil {
			return out, err
		}
		out.Tables = append(out.Tables, TableUsage{Table: table, Rows: rows, BytesOnDisk: size})
		out.TotalRows += rows
		out.TotalBytes += size
	}
	return out, nil
}

// QueryLogs searches telemetry_logs and computes histogram bins and facets.
func (s *PGStore) QueryLogs(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) (LogQueryResult, error) {
	if !s.Enabled() {
		return LogQueryResult{}, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return LogQueryResult{}, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 200
	}
	if timeout <= 0 {
		timeout = 10 * time.Second
	}
	if strings.TrimSpace(projectID) == "" {
		return LogQueryResult{}, fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	pred, pargs, _, _, err := query.CompileWhere(input, query.Options{
		Schema: PostgresLogSchema, ProjectID: projectID, Start: start.UTC(), End: end.UTC(),
		Limit: limit, Timeout: timeout, Dialect: query.DialectPostgres,
	})
	if err != nil {
		return LogQueryResult{}, err
	}
	where := `project_id = ? AND ts >= ? AND ts <= ? AND (` + pred + `)`
	whereArgs := append([]any{projectID, start.UTC(), end.UTC()}, pargs...)

	var total uint64
	countSQL := pgRebind(`SELECT count(*) FROM telemetry_logs WHERE ` + where)
	if err := s.pool.QueryRow(qctx, countSQL, whereArgs...).Scan(&total); err != nil {
		return LogQueryResult{}, err
	}

	windowSec := end.Sub(start).Seconds()
	if windowSec < 60 {
		windowSec = 60
	}
	stepSec := windowSec / LogHistBins
	if stepSec < 1 {
		stepSec = 1
	}
	bins := make([]LogBucket, LogHistBins)
	for i := range bins {
		bins[i].Time = start.Add(time.Duration(float64(i)*stepSec) * time.Second).UTC()
	}
	histSQL := pgRebind(`SELECT
		greatest(0, least(? - 1, floor((extract(epoch from ts) - ?) / ?)::int)) AS bin,
		lower(severity_text) AS lvl,
		count(*)
		FROM telemetry_logs WHERE ` + where + ` GROUP BY bin, lvl`)
	histArgs := append([]any{LogHistBins, float64(start.Unix()), stepSec}, whereArgs...)
	hRows, err := s.pool.Query(qctx, histSQL, histArgs...)
	if err != nil {
		return LogQueryResult{}, err
	}
	for hRows.Next() {
		var bin int64
		var lvl string
		var cnt uint64
		if err := hRows.Scan(&bin, &lvl, &cnt); err != nil {
			hRows.Close()
			return LogQueryResult{}, err
		}
		if bin < 0 {
			bin = 0
		}
		if bin >= LogHistBins {
			bin = LogHistBins - 1
		}
		switch {
		case strings.Contains(lvl, "err") || strings.Contains(lvl, "fatal") || strings.Contains(lvl, "crit"):
			bins[bin].Error += cnt
		case strings.Contains(lvl, "warn"):
			bins[bin].Warn += cnt
		case strings.Contains(lvl, "debug") || strings.Contains(lvl, "trace"):
			bins[bin].Debug += cnt
		default:
			bins[bin].Info += cnt
		}
	}
	hRows.Close()

	facets := map[string][]FacetCount{}
	facetSpecs := []struct{ key, expr string }{
		{"level", `upper(CASE WHEN severity_text = '' THEN 'INFO' ELSE severity_text END)`},
		{"service", `service_name`},
		{"host", `COALESCE(resource_attributes->>'host.name', '')`},
		{"container", `COALESCE(resource_attributes->>'container.name', '')`},
		{"environment", `COALESCE(resource_attributes->>'deployment.environment', '')`},
	}
	for _, fs := range facetSpecs {
		fSQL := pgRebind(`SELECT ` + fs.expr + ` AS val, count(*) AS cnt FROM telemetry_logs WHERE ` + where +
			` AND ` + fs.expr + ` <> '' GROUP BY val ORDER BY cnt DESC, val ASC LIMIT 20`)
		fRows, err := s.pool.Query(qctx, fSQL, whereArgs...)
		if err != nil {
			return LogQueryResult{}, err
		}
		list := []FacetCount{}
		for fRows.Next() {
			var fc FacetCount
			if err := fRows.Scan(&fc.Value, &fc.Count); err != nil {
				fRows.Close()
				return LogQueryResult{}, err
			}
			list = append(list, fc)
		}
		fRows.Close()
		facets[fs.key] = list
	}

	listSQL := pgRebind(`SELECT ts, trace_id, span_id, trace_flags, severity_text, severity_number, service_name, body,
		resource_schema_url, resource_attributes, scope_schema_url, scope_name, scope_version, scope_attributes,
		log_attributes, project_id, workspace_id, entity_ids, ingest_dedupe_token
		FROM telemetry_logs WHERE ` + where + ` ORDER BY ts DESC LIMIT ?`)
	listArgs := append(append([]any{}, whereArgs...), limit)
	rows, err := s.pool.Query(qctx, listSQL, listArgs...)
	if err != nil {
		return LogQueryResult{}, err
	}
	defer rows.Close()
	logs := make([]LogRecord, 0)
	for rows.Next() {
		var r LogRecord
		var resAttr, scopeAttr, logAttr []byte
		var scopes []string
		var flags uint32
		if err := rows.Scan(&r.Timestamp, &r.TraceID, &r.SpanID, &flags, &r.SeverityText, &r.SeverityNumber,
			&r.ServiceName, &r.Body, &r.ResourceSchemaURL, &resAttr, &r.ScopeSchemaURL, &r.ScopeName,
			&r.ScopeVersion, &scopeAttr, &logAttr, &r.ProjectID, &r.WorkspaceID, &r.EntityIDs, &r.IngestDedupeToken); err != nil {
			return LogQueryResult{}, err
		}
		r.Timestamp = r.Timestamp.UTC()
		r.TraceFlags = flags
		r.ResourceAttributes = decodeStringMap(resAttr)
		r.ScopeAttributes = decodeStringMap(scopeAttr)
		r.LogAttributes = decodeStringMap(logAttr)
		_ = scopes
		logs = append(logs, r)
	}
	if err := rows.Err(); err != nil {
		return LogQueryResult{}, err
	}
	return LogQueryResult{
		Logs: logs, Histogram: bins, Facets: facets, Total: total,
		Range: map[string]any{"from": start.UTC().Format(time.RFC3339), "to": end.UTC().Format(time.RFC3339)},
	}, nil
}

// SearchLogs runs a compiled search and returns bounded log rows.
func (s *PGStore) SearchLogs(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]LogRow, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 1000 {
		limit = 100
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	pred, pargs, _, _, err := query.CompileWhere(input, query.Options{
		Schema: PostgresLogSchema, ProjectID: projectID, Start: start.UTC(), End: end.UTC(),
		Limit: limit, Timeout: timeout, Dialect: query.DialectPostgres,
	})
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stmt := pgRebind(`SELECT ts, trace_id, span_id, trace_flags, severity_text, severity_number, service_name, body,
		resource_schema_url, resource_attributes, scope_schema_url, scope_name, scope_version, scope_attributes,
		log_attributes, project_id, workspace_id, entity_ids, ingest_dedupe_token
		FROM telemetry_logs WHERE project_id = ? AND ts >= ? AND ts <= ? AND (` + pred + `)
		ORDER BY ts DESC LIMIT ?`)
	args := append([]any{projectID, start.UTC(), end.UTC()}, pargs...)
	args = append(args, limit)
	rows, err := s.pool.Query(qctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []LogRow{}
	for rows.Next() {
		var r LogRow
		var resAttr, scopeAttr, logAttr []byte
		var flags uint32
		if err := rows.Scan(&r.Timestamp, &r.TraceID, &r.SpanID, &flags, &r.SeverityText, &r.SeverityNumber,
			&r.ServiceName, &r.Body, &r.ResourceSchemaURL, &resAttr, &r.ScopeSchemaURL, &r.ScopeName,
			&r.ScopeVersion, &scopeAttr, &logAttr, &r.ProjectID, &r.WorkspaceID, &r.EntityIDs, &r.IngestDedupeToken); err != nil {
			return nil, err
		}
		r.Timestamp = r.Timestamp.UTC()
		r.TraceFlags = flags
		r.ResourceAttributes = decodeStringMap(resAttr)
		r.ScopeAttributes = decodeStringMap(scopeAttr)
		r.Attributes = decodeStringMap(logAttr)
		out = append(out, r)
	}
	return out, rows.Err()
}

// CountQuery counts rows matching a query for alert/query-rule evaluation.
func (s *PGStore) CountQuery(ctx context.Context, projectID, signal, input string, start, end time.Time, timeout time.Duration) (int64, error) {
	if !s.Enabled() {
		return 0, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return 0, err
	}
	schema := PostgresLogSchema
	if signal == "traces" {
		schema = PostgresTraceSchema
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	pred, pargs, _, _, err := query.CompileWhere(input, query.Options{
		Schema: schema, ProjectID: projectID, Start: start.UTC(), End: end.UTC(),
		Limit: 100, Timeout: timeout, Dialect: query.DialectPostgres,
	})
	if err != nil {
		return 0, err
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stmt := pgRebind(`SELECT count(*) FROM ` + schema.Table + ` WHERE project_id = ? AND ts >= ? AND ts <= ? AND (` + pred + `)`)
	args := append([]any{projectID, start.UTC(), end.UTC()}, pargs...)
	var n int64
	if err := s.pool.QueryRow(qctx, stmt, args...).Scan(&n); err != nil {
		return 0, err
	}
	return n, nil
}

// BucketCounts groups error logs or error spans into fixed time buckets.
func (s *PGStore) BucketCounts(ctx context.Context, projectID, signal string, start, end time.Time, step, timeout time.Duration) ([]TimeCount, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	if projectID == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	if !end.After(start) {
		return []TimeCount{}, nil
	}
	if step < time.Second {
		step = time.Minute
	}
	if timeout <= 0 {
		timeout = 5 * time.Second
	}
	stepSec := int64(step / time.Second)
	if stepSec < 1 {
		stepSec = 1
	}
	var table, extra string
	switch signal {
	case "logs_error":
		table, extra = "telemetry_logs", ` AND lower(severity_text) LIKE '%err%'`
	case "traces_error":
		table, extra = "telemetry_traces", ` AND status_code = 'error'`
	case "logs":
		table = "telemetry_logs"
	case "traces":
		table = "telemetry_traces"
	default:
		return nil, fmt.Errorf("%w: unsupported bucket signal %q", ErrBadQuery, signal)
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stmt := pgRebind(`SELECT floor((extract(epoch from ts) - ?) / ?)::bigint AS bucket, count(*)
		FROM ` + table + ` WHERE project_id = ? AND ts >= ? AND ts < ?` + extra + `
		GROUP BY bucket ORDER BY bucket LIMIT 2048`)
	rows, err := s.pool.Query(qctx, stmt, float64(start.Unix()), stepSec, projectID, start.UTC(), end.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TimeCount{}
	for rows.Next() {
		var bucket int64
		var count uint64
		if err := rows.Scan(&bucket, &count); err != nil {
			return nil, err
		}
		out = append(out, TimeCount{Time: start.UTC().Add(time.Duration(bucket) * step), Count: count})
	}
	return out, rows.Err()
}

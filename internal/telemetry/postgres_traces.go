package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/query"
)

// ListTraces returns summarized traces and the 24-bucket duration histogram.
func (s *PGStore) ListTraces(ctx context.Context, opts TraceListOptions) (TraceListResult, error) {
	if !s.Enabled() {
		return TraceListResult{}, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return TraceListResult{}, err
	}
	if opts.Limit <= 0 || opts.Limit > 200 {
		opts.Limit = 50
	}
	if opts.Timeout <= 0 {
		opts.Timeout = 10 * time.Second
	}
	pred, pargs, _, _, err := query.CompileWhere(opts.Query, query.Options{
		Schema: PostgresTraceSchema, ProjectID: opts.ProjectID, Start: opts.Start.UTC(), End: opts.End.UTC(),
		Limit: opts.Limit, Timeout: opts.Timeout, Dialect: query.DialectPostgres,
	})
	if err != nil {
		return TraceListResult{}, err
	}
	where := `project_id = ? AND ts >= ? AND ts <= ? AND (` + pred + `)`
	whereArgs := append([]any{opts.ProjectID, opts.Start.UTC(), opts.End.UTC()}, pargs...)
	if svc := strings.TrimSpace(opts.Service); svc != "" {
		where += ` AND service_name = ?`
		whereArgs = append(whereArgs, svc)
	}
	var having []string
	var havingArgs []any
	switch opts.Status {
	case "error":
		having = append(having, `count(*) FILTER (WHERE status_code = 'error') > 0`)
	case "ok":
		having = append(having, `count(*) FILTER (WHERE status_code = 'error') = 0`)
	}
	if opts.MinDurNS > 0 {
		having = append(having, `max(duration_ns) >= ?`)
		havingArgs = append(havingArgs, opts.MinDurNS)
	}
	if opts.MaxDurNS > 0 {
		having = append(having, `max(duration_ns) <= ?`)
		havingArgs = append(havingArgs, opts.MaxDurNS)
	}
	orderBy := `min(ts) DESC`
	if opts.Sort == "slow" {
		orderBy = `max(duration_ns) DESC, min(ts) DESC`
	}
	qctx, cancel := context.WithTimeout(ctx, opts.Timeout)
	defer cancel()

	hist := make([]uint64, TraceHistBuckets)
	histSQL := pgRebind(`SELECT max_dur FROM (
		SELECT trace_id, max(duration_ns) AS max_dur FROM telemetry_traces WHERE ` + where + ` GROUP BY trace_id
	) t LIMIT 20000`)
	rows, err := s.pool.Query(qctx, histSQL, whereArgs...)
	if err != nil {
		return TraceListResult{}, err
	}
	var total uint64
	for rows.Next() {
		var dur int64
		if err := rows.Scan(&dur); err != nil {
			rows.Close()
			return TraceListResult{}, err
		}
		hist[DurationBucket(dur)]++
		total++
	}
	if err := rows.Err(); err != nil {
		rows.Close()
		return TraceListResult{}, err
	}
	rows.Close()

	havingSQL := ""
	if len(having) > 0 {
		havingSQL = " HAVING " + strings.Join(having, " AND ")
	}
	listSQL := pgRebind(`SELECT
		trace_id,
		(array_agg(span_name ORDER BY (parent_span_id = '') DESC, ts ASC))[1] AS root_span_name,
		(array_agg(service_name ORDER BY (parent_span_id = '') DESC, ts ASC))[1] AS root_service,
		array_agg(DISTINCT service_name) AS services,
		min(ts) AS start_time,
		max(duration_ns) AS duration_ns,
		count(*) AS span_count,
		count(*) FILTER (WHERE status_code = 'error') AS error_count,
		COALESCE(max(dependency_target) FILTER (WHERE dependency_target <> ''), '') AS top_dependency
		FROM telemetry_traces WHERE ` + where + ` GROUP BY trace_id` + havingSQL + `
		ORDER BY ` + orderBy + ` LIMIT ?`)
	listArgs := append(append([]any{}, whereArgs...), havingArgs...)
	listArgs = append(listArgs, opts.Limit)
	lrows, err := s.pool.Query(qctx, listSQL, listArgs...)
	if err != nil {
		return TraceListResult{}, err
	}
	defer lrows.Close()
	traces := []TraceSummary{}
	for lrows.Next() {
		var t TraceSummary
		if err := lrows.Scan(&t.TraceID, &t.RootSpanName, &t.RootService, &t.Services, &t.StartTime,
			&t.DurationNS, &t.SpanCount, &t.ErrorCount, &t.TopDependency); err != nil {
			return TraceListResult{}, err
		}
		t.StartTime = t.StartTime.UTC()
		if t.Services == nil {
			t.Services = []string{}
		}
		if t.ErrorCount > 0 {
			t.Status = "error"
		} else {
			t.Status = "ok"
		}
		traces = append(traces, t)
	}
	if err := lrows.Err(); err != nil {
		return TraceListResult{}, err
	}
	return TraceListResult{
		Traces: traces, Histogram: hist, Total: total,
		Range: map[string]any{
			"from": opts.Start.UTC().Format(time.RFC3339),
			"to":   opts.End.UTC().Format(time.RFC3339),
		},
	}, nil
}

// GetTrace fetches all spans of one trace inside a project (hard cap 5000).
func (s *PGStore) GetTrace(ctx context.Context, projectID, traceID string, limit int) (TraceDetailResult, error) {
	if !s.Enabled() {
		return TraceDetailResult{}, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return TraceDetailResult{}, err
	}
	if limit <= 0 || limit > MaxTraceSpans {
		limit = MaxTraceSpans
	}
	rows, err := s.pool.Query(ctx, `SELECT
		ts, trace_id, span_id, parent_span_id, trace_state, span_name, span_kind, effective_kind,
		service_name, resource_attributes, scope_name, scope_version, span_attributes,
		duration_ns, status_code, status_message, entity_ids,
		dependency_type, dependency_system, dependency_target, dependency_entity_id,
		events, links
		FROM telemetry_traces
		WHERE project_id = $1 AND trace_id = $2
		ORDER BY ts ASC, span_id ASC
		LIMIT $3`, projectID, traceID, limit+1)
	if err != nil {
		return TraceDetailResult{}, err
	}
	defer rows.Close()
	spans := []TraceDetail{}
	truncated := false
	for rows.Next() {
		var sp TraceDetail
		var resAttr, spanAttr, eventsRaw, linksRaw []byte
		if err := rows.Scan(&sp.Timestamp, &sp.TraceID, &sp.SpanID, &sp.ParentSpanID, &sp.TraceState,
			&sp.SpanName, &sp.SpanKind, &sp.EffectiveKind, &sp.ServiceName, &resAttr, &sp.ScopeName,
			&sp.ScopeVersion, &spanAttr, &sp.Duration, &sp.StatusCode, &sp.StatusMessage, &sp.EntityIDs,
			&sp.DependencyType, &sp.DependencySystem, &sp.DependencyTarget, &sp.DependencyEntityID,
			&eventsRaw, &linksRaw); err != nil {
			return TraceDetailResult{}, err
		}
		if len(spans) >= limit {
			truncated = true
			break
		}
		sp.Timestamp = sp.Timestamp.UTC()
		sp.ResourceAttributes = decodeStringMap(resAttr)
		sp.SpanAttributes = decodeStringMap(spanAttr)
		if len(eventsRaw) > 0 {
			_ = json.Unmarshal(eventsRaw, &sp.Events)
		}
		if len(linksRaw) > 0 {
			_ = json.Unmarshal(linksRaw, &sp.Links)
		}
		if sp.StatusCode == "" {
			sp.StatusCode = "unset"
		}
		spans = append(spans, sp)
	}
	if err := rows.Err(); err != nil {
		return TraceDetailResult{}, err
	}
	var logCount uint64
	_ = s.pool.QueryRow(ctx, `SELECT count(*) FROM telemetry_logs WHERE project_id = $1 AND trace_id = $2`, projectID, traceID).Scan(&logCount)
	return TraceDetailResult{TraceID: traceID, Spans: spans, Truncated: truncated, LogCount: logCount}, nil
}

// SearchTraces runs a compiled trace search and returns bounded rows.
func (s *PGStore) SearchTraces(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]TraceRow, error) {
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
		Schema: PostgresTraceSchema, ProjectID: projectID, Start: start.UTC(), End: end.UTC(),
		Limit: limit, Timeout: timeout, Dialect: query.DialectPostgres,
	})
	if err != nil {
		return nil, err
	}
	qctx, cancel := context.WithTimeout(ctx, timeout)
	defer cancel()
	stmt := pgRebind(`SELECT ts, trace_id, span_id, parent_span_id, trace_state, span_name, span_kind,
		effective_kind, service_name, resource_attributes, scope_name, scope_version, span_attributes,
		duration_ns, status_code, status_message, project_id, workspace_id, entity_ids,
		dependency_type, dependency_system, dependency_target, dependency_entity_id, ingest_dedupe_token
		FROM telemetry_traces WHERE project_id = ? AND ts >= ? AND ts <= ? AND (` + pred + `)
		ORDER BY ts DESC LIMIT ?`)
	args := append([]any{projectID, start.UTC(), end.UTC()}, pargs...)
	args = append(args, limit)
	rows, err := s.pool.Query(qctx, stmt, args...)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []TraceRow{}
	for rows.Next() {
		var r TraceRow
		var resAttr, spanAttr []byte
		if err := rows.Scan(&r.Timestamp, &r.TraceID, &r.SpanID, &r.ParentSpanID, &r.TraceState,
			&r.SpanName, &r.SpanKind, &r.EffectiveKind, &r.ServiceName, &resAttr, &r.ScopeName,
			&r.ScopeVersion, &spanAttr, &r.Duration, &r.StatusCode, &r.StatusMessage, &r.ProjectID,
			&r.WorkspaceID, &r.EntityIDs, &r.DependencyType, &r.DependencySystem, &r.DependencyTarget,
			&r.DependencyEntityID, &r.IngestDedupeToken); err != nil {
			return nil, err
		}
		r.Timestamp = r.Timestamp.UTC()
		r.ResourceAttributes = decodeStringMap(resAttr)
		r.Attributes = decodeStringMap(spanAttr)
		out = append(out, r)
	}
	return out, rows.Err()
}

// SampleSpans reads the bounded newest span window for a project and range.
func (s *PGStore) SampleSpans(ctx context.Context, projectID string, start, end time.Time, limit int) ([]SpanEdge, int, bool, error) {
	if !s.Enabled() {
		return nil, 0, false, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, 0, false, err
	}
	if limit <= 0 {
		limit = 20000
	}
	if limit > 25000 {
		limit = 25000
	}
	rows, err := s.pool.Query(ctx, `SELECT ts, trace_id, span_id, parent_span_id, service_name, span_kind,
		effective_kind, status_code, duration_ns, dependency_type, dependency_system, dependency_target,
		dependency_entity_id, resource_attributes
		FROM telemetry_traces WHERE project_id = $1 AND ts >= $2 AND ts <= $3
		ORDER BY ts DESC LIMIT $4`, projectID, start.UTC(), end.UTC(), limit+1)
	if err != nil {
		return nil, 0, false, err
	}
	defer rows.Close()
	out := []SpanEdge{}
	truncated := false
	for rows.Next() {
		var row SpanEdge
		var resAttr []byte
		if err := rows.Scan(&row.Timestamp, &row.TraceID, &row.SpanID, &row.ParentSpanID, &row.ServiceName,
			&row.SpanKind, &row.EffectiveKind, &row.StatusCode, &row.Duration, &row.DependencyType,
			&row.DependencySystem, &row.DependencyTarget, &row.DependencyEntityID, &resAttr); err != nil {
			return nil, 0, false, err
		}
		if len(out) >= limit {
			truncated = true
			break
		}
		row.Timestamp = row.Timestamp.UTC()
		row.ResourceAttributes = decodeStringMap(resAttr)
		out = append(out, row)
	}
	if err := rows.Err(); err != nil {
		return nil, 0, false, err
	}
	return out, len(out), truncated, nil
}

const pgEntrySpanPredicate = `(effective_kind IN ('server', 'consumer') OR (parent_span_id = '' AND effective_kind NOT IN ('client', 'producer')))`

// ServiceMetrics aggregates entry spans into service RED metrics.
func (s *PGStore) ServiceMetrics(ctx context.Context, projectID string, start, end time.Time) ([]ServiceMetric, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT service_name,
		count(*) AS request_count,
		count(*) FILTER (WHERE status_code = 'error') AS error_count,
		COALESCE(sum(duration_ns), 0) AS duration_sum,
		COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ns), 0) AS p50,
		COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ns), 0) AS p95,
		COALESCE(percentile_cont(0.99) WITHIN GROUP (ORDER BY duration_ns), 0) AS p99
		FROM telemetry_traces
		WHERE project_id = $1 AND ts >= $2 AND ts <= $3 AND `+pgEntrySpanPredicate+`
		GROUP BY service_name ORDER BY request_count DESC, service_name LIMIT 500`,
		projectID, start.UTC(), end.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ServiceMetric{}
	for rows.Next() {
		var row ServiceMetric
		var req, errCount, durSum int64
		if err := rows.Scan(&row.ServiceName, &req, &errCount, &durSum, &row.P50, &row.P95, &row.P99); err != nil {
			return nil, err
		}
		row.RequestCount = uint64(req)
		row.ErrorCount = uint64(errCount)
		row.DurationSum = uint64(durSum)
		out = append(out, row)
	}
	return out, rows.Err()
}

// DependencyMetrics aggregates outbound dependency spans into RED metrics.
func (s *PGStore) DependencyMetrics(ctx context.Context, projectID string, start, end time.Time) ([]DependencyMetric, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT service_name, dependency_type, dependency_system, dependency_target,
		dependency_entity_id,
		count(*) AS call_count,
		count(*) FILTER (WHERE status_code = 'error') AS error_count,
		COALESCE(sum(duration_ns), 0) AS duration_sum,
		COALESCE(percentile_cont(0.5) WITHIN GROUP (ORDER BY duration_ns), 0) AS p50,
		COALESCE(percentile_cont(0.95) WITHIN GROUP (ORDER BY duration_ns), 0) AS p95,
		COALESCE(percentile_cont(0.99) WITHIN GROUP (ORDER BY duration_ns), 0) AS p99
		FROM telemetry_traces
		WHERE project_id = $1 AND ts >= $2 AND ts <= $3 AND dependency_target <> ''
		GROUP BY service_name, dependency_type, dependency_system, dependency_target, dependency_entity_id
		ORDER BY call_count DESC LIMIT 2000`,
		projectID, start.UTC(), end.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DependencyMetric{}
	for rows.Next() {
		var row DependencyMetric
		var calls, errCount, durSum int64
		if err := rows.Scan(&row.ServiceName, &row.DependencyType, &row.DependencySystem, &row.DependencyTarget,
			&row.DependencyEntity, &calls, &errCount, &durSum, &row.P50, &row.P95, &row.P99); err != nil {
			return nil, err
		}
		row.CallCount = uint64(calls)
		row.ErrorCount = uint64(errCount)
		row.DurationSum = uint64(durSum)
		out = append(out, row)
	}
	return out, rows.Err()
}

// ServiceSparklines returns per-minute service request counts aligned to the
// selected window.
func (s *PGStore) ServiceSparklines(ctx context.Context, projectID string, start, end time.Time, buckets int) (map[string][]float64, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	if buckets <= 0 || buckets > 60 {
		buckets = 12
	}
	rows, err := s.pool.Query(ctx, `SELECT service_name, extract(epoch from date_trunc('minute', ts))::bigint AS minute, count(*)
		FROM telemetry_traces WHERE project_id = $1 AND ts >= $2 AND ts <= $3 AND `+pgEntrySpanPredicate+`
		GROUP BY service_name, minute ORDER BY minute`, projectID, start.UTC(), end.UTC())
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	raw := map[string]map[int64]float64{}
	for rows.Next() {
		var svc string
		var minute, count int64
		if err := rows.Scan(&svc, &minute, &count); err != nil {
			return nil, err
		}
		if raw[svc] == nil {
			raw[svc] = map[int64]float64{}
		}
		raw[svc][minute] = float64(count)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	span := end.Sub(start)
	if span < time.Minute {
		span = time.Minute
	}
	step := span / time.Duration(buckets)
	if step < time.Minute {
		step = time.Minute
	}
	points := make([]int64, 0, buckets)
	for i := buckets - 1; i >= 0; i-- {
		points = append(points, start.Add(step*time.Duration(i)).Truncate(time.Minute).Unix())
	}
	out := map[string][]float64{}
	for svc, series := range raw {
		vals := make([]float64, len(points))
		for i, pt := range points {
			vals[i] = series[pt]
		}
		out[svc] = vals
	}
	return out, nil
}

var _ = fmt.Sprintf

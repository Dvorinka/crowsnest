package telemetry

import (
	"context"
	"encoding/json"
	"fmt"
	"strconv"
	"time"
)

func decodeCopyStringMap(raw []byte) map[string]string {
	out := decodeStringMap(raw)
	if out == nil {
		return map[string]string{}
	}
	return out
}

func decodeSpanEvents(raw []byte) []SpanEvent {
	if len(raw) == 0 {
		return nil
	}
	var out []SpanEvent
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func decodeSpanLinks(raw []byte) []SpanLink {
	if len(raw) == 0 {
		return nil
	}
	var out []SpanLink
	if err := json.Unmarshal(raw, &out); err != nil {
		return nil
	}
	return out
}

func copyCursorSince(ts time.Time) time.Time {
	if ts.IsZero() {
		parsed, _ := time.Parse(time.RFC3339, copyCheckpointDefault)
		return parsed
	}
	return ts.UTC()
}

func (s *PGStore) exportCopyLogs(ctx context.Context, projectID string, cur copyCursor, limit int) ([]logExportRow, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	afterID, _ := strconv.ParseInt(cur.A, 10, 64)
	rows, err := s.pool.Query(ctx, `SELECT id, project_id, workspace_id, ts, trace_id, span_id, trace_flags,
		severity_text, severity_number, service_name, body, resource_schema_url, resource_attributes,
		scope_schema_url, scope_name, scope_version, scope_attributes, log_attributes, entity_ids, ingest_dedupe_token
		FROM telemetry_logs
		WHERE project_id = $1 AND (ts > $2 OR (ts = $2 AND id > $3))
		ORDER BY ts, id LIMIT $4`, projectID, copyCursorSince(cur.TS), afterID, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: export logs: %w", err)
	}
	defer rows.Close()
	out := []logExportRow{}
	for rows.Next() {
		var id int64
		var rec LogRecord
		var traceFlags int64
		var resourceAttrs, scopeAttrs, logAttrs []byte
		if err := rows.Scan(&id, &rec.ProjectID, &rec.WorkspaceID, &rec.Timestamp, &rec.TraceID, &rec.SpanID, &traceFlags,
			&rec.SeverityText, &rec.SeverityNumber, &rec.ServiceName, &rec.Body, &rec.ResourceSchemaURL, &resourceAttrs,
			&rec.ScopeSchemaURL, &rec.ScopeName, &rec.ScopeVersion, &scopeAttrs, &logAttrs, &rec.EntityIDs, &rec.IngestDedupeToken); err != nil {
			return nil, fmt.Errorf("telemetry: scan export log: %w", err)
		}
		rec.Timestamp = rec.Timestamp.UTC()
		rec.TraceFlags = uint32(traceFlags)
		rec.ResourceAttributes = decodeCopyStringMap(resourceAttrs)
		rec.ScopeAttributes = decodeCopyStringMap(scopeAttrs)
		rec.LogAttributes = decodeCopyStringMap(logAttrs)
		out = append(out, logExportRow{Record: rec, ID: id})
	}
	return out, rows.Err()
}

func (s *PGStore) exportCopyTraces(ctx context.Context, projectID string, cur copyCursor, limit int) ([]traceExportRow, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT project_id, workspace_id, ts, trace_id, span_id, parent_span_id, trace_state,
		span_name, span_kind, effective_kind, service_name, resource_attributes, scope_name, scope_version,
		span_attributes, duration_ns, status_code, status_message, events, links, entity_ids,
		dependency_type, dependency_system, dependency_target, dependency_entity_id, ingest_dedupe_token
		FROM telemetry_traces
		WHERE project_id = $1 AND (ts > $2 OR (ts = $2 AND (trace_id > $3 OR (trace_id = $3 AND span_id > $4))))
		ORDER BY ts, trace_id, span_id LIMIT $5`, projectID, copyCursorSince(cur.TS), cur.A, cur.B, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: export traces: %w", err)
	}
	defer rows.Close()
	out := []traceExportRow{}
	for rows.Next() {
		var rec TraceRecord
		var resourceAttrs, spanAttrs, events, links []byte
		if err := rows.Scan(&rec.ProjectID, &rec.WorkspaceID, &rec.Timestamp, &rec.TraceID, &rec.SpanID, &rec.ParentSpanID, &rec.TraceState,
			&rec.SpanName, &rec.SpanKind, &rec.EffectiveKind, &rec.ServiceName, &resourceAttrs, &rec.ScopeName, &rec.ScopeVersion,
			&spanAttrs, &rec.Duration, &rec.StatusCode, &rec.StatusMessage, &events, &links, &rec.EntityIDs,
			&rec.DependencyType, &rec.DependencySystem, &rec.DependencyTarget, &rec.DependencyEntityID, &rec.IngestDedupeToken); err != nil {
			return nil, fmt.Errorf("telemetry: scan export trace: %w", err)
		}
		rec.Timestamp = rec.Timestamp.UTC()
		rec.ResourceAttributes = decodeCopyStringMap(resourceAttrs)
		rec.SpanAttributes = decodeCopyStringMap(spanAttrs)
		rec.Events = decodeSpanEvents(events)
		rec.Links = decodeSpanLinks(links)
		out = append(out, traceExportRow{Record: rec})
	}
	return out, rows.Err()
}

func (s *PGStore) exportCopyEvents(ctx context.Context, projectID string, cur copyCursor, limit int) ([]eventExportRow, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT project_id, event_id, workspace_id, ts, event, distinct_id, person_id, properties, source
		FROM telemetry_product_events
		WHERE project_id = $1 AND (ts > $2 OR (ts = $2 AND event_id > $3))
		ORDER BY ts, event_id LIMIT $4`, projectID, copyCursorSince(cur.TS), cur.A, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: export product events: %w", err)
	}
	defer rows.Close()
	out := []eventExportRow{}
	for rows.Next() {
		var rec ProductEvent
		var props []byte
		if err := rows.Scan(&rec.ProjectID, &rec.EventID, &rec.WorkspaceID, &rec.Timestamp, &rec.Event, &rec.DistinctID, &rec.PersonID, &props, &rec.Source); err != nil {
			return nil, fmt.Errorf("telemetry: scan export event: %w", err)
		}
		rec.Timestamp = rec.Timestamp.UTC()
		rec.Properties = decodeCopyStringMap(props)
		out = append(out, eventExportRow{Record: rec})
	}
	return out, rows.Err()
}

func (s *PGStore) exportCopySessions(ctx context.Context, projectID string, cur copyCursor, limit int) ([]sessionExportRow, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT `+pgReplaySessionColumns+` FROM telemetry_sessions
		WHERE project_id = $1 AND (started_at > $2 OR (started_at = $2 AND session_id > $3))
		ORDER BY started_at, session_id LIMIT $4`, projectID, copyCursorSince(cur.TS), cur.A, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: export sessions: %w", err)
	}
	defer rows.Close()
	out := []sessionExportRow{}
	for rows.Next() {
		var r ReplaySessionSummary
		var durationMs int64
		var pageCount, clickCount, errorCount, rageCount, chunkCount int
		if err := rows.Scan(&r.ProjectID, &r.SessionID, &r.DistinctID, &r.PersonID, &r.StartedAt, &r.EndedAt,
			&durationMs, &pageCount, &clickCount, &errorCount, &rageCount, &r.Browser, &r.Device, &r.Country, &chunkCount); err != nil {
			return nil, fmt.Errorf("telemetry: scan export session: %w", err)
		}
		r.StartedAt = r.StartedAt.UTC()
		r.EndedAt = r.EndedAt.UTC()
		r.DurationMs = durationMs
		r.PageCount = pageCount
		r.ClickCount = clickCount
		r.ErrorCount = errorCount
		r.RageClickCount = rageCount
		r.ChunkCount = chunkCount
		out = append(out, sessionExportRow{Record: r})
	}
	return out, rows.Err()
}

func (s *PGStore) exportCopyPersons(ctx context.Context, projectID string, cur copyCursor, limit int) ([]personExportRow, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT project_id, person_id, properties, distinct_ids, first_seen_at, last_seen_at
		FROM telemetry_persons
		WHERE project_id = $1 AND (last_seen_at > $2 OR (last_seen_at = $2 AND person_id > $3))
		ORDER BY last_seen_at, person_id LIMIT $4`, projectID, copyCursorSince(cur.TS), cur.A, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: export persons: %w", err)
	}
	defer rows.Close()
	out := []personExportRow{}
	for rows.Next() {
		var rec PersonRecord
		var props []byte
		if err := rows.Scan(&rec.ProjectID, &rec.PersonID, &props, &rec.DistinctIDs, &rec.FirstSeenAt, &rec.LastSeenAt); err != nil {
			return nil, fmt.Errorf("telemetry: scan export person: %w", err)
		}
		rec.Properties = decodeCopyStringMap(props)
		rec.FirstSeenAt = rec.FirstSeenAt.UTC()
		rec.LastSeenAt = rec.LastSeenAt.UTC()
		out = append(out, personExportRow{Record: rec})
	}
	return out, rows.Err()
}

func (s *PGStore) exportCopyDistinctIDs(ctx context.Context, projectID string, cur copyCursor, limit int) ([]distinctExportRow, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	rows, err := s.pool.Query(ctx, `SELECT project_id, distinct_id, person_id, first_seen_at, last_seen_at
		FROM telemetry_person_distinct_ids
		WHERE project_id = $1 AND (last_seen_at > $2 OR (last_seen_at = $2 AND distinct_id > $3))
		ORDER BY last_seen_at, distinct_id LIMIT $4`, projectID, copyCursorSince(cur.TS), cur.A, limit)
	if err != nil {
		return nil, fmt.Errorf("telemetry: export distinct ids: %w", err)
	}
	defer rows.Close()
	out := []distinctExportRow{}
	for rows.Next() {
		var rec PersonDistinctRecord
		if err := rows.Scan(&rec.ProjectID, &rec.DistinctID, &rec.PersonID, &rec.FirstSeenAt, &rec.LastSeenAt); err != nil {
			return nil, fmt.Errorf("telemetry: scan export distinct id: %w", err)
		}
		rec.FirstSeenAt = rec.FirstSeenAt.UTC()
		rec.LastSeenAt = rec.LastSeenAt.UTC()
		out = append(out, distinctExportRow{Record: rec})
	}
	return out, rows.Err()
}

// countCopyRows returns the total rows in PostgreSQL for a project and signal
// plus the rows still remaining after the given cursor.
func (s *PGStore) countCopyRows(ctx context.Context, projectID, signal string, cur copyCursor) (int64, int64, error) {
	if err := s.requireAvailable(ctx); err != nil {
		return 0, 0, err
	}
	var table, totalWhere, remainingWhere string
	args := []any{projectID}
	switch signal {
	case "logs":
		table = "telemetry_logs"
		afterID, _ := strconv.ParseInt(cur.A, 10, 64)
		totalWhere = "project_id = $1"
		remainingWhere = "project_id = $1 AND (ts > $2 OR (ts = $2 AND id > $3))"
		args = append(args, copyCursorSince(cur.TS), afterID)
	case "traces":
		table = "telemetry_traces"
		totalWhere = "project_id = $1"
		remainingWhere = "project_id = $1 AND (ts > $2 OR (ts = $2 AND (trace_id > $3 OR (trace_id = $3 AND span_id > $4))))"
		args = append(args, copyCursorSince(cur.TS), cur.A, cur.B)
	case "events":
		table = "telemetry_product_events"
		totalWhere = "project_id = $1"
		remainingWhere = "project_id = $1 AND (ts > $2 OR (ts = $2 AND event_id > $3))"
		args = append(args, copyCursorSince(cur.TS), cur.A)
	case "persons":
		table = "telemetry_persons"
		totalWhere = "project_id = $1"
		remainingWhere = "project_id = $1 AND (last_seen_at > $2 OR (last_seen_at = $2 AND person_id > $3))"
		args = append(args, copyCursorSince(cur.TS), cur.A)
	case "distinct_ids":
		table = "telemetry_person_distinct_ids"
		totalWhere = "project_id = $1"
		remainingWhere = "project_id = $1 AND (last_seen_at > $2 OR (last_seen_at = $2 AND distinct_id > $3))"
		args = append(args, copyCursorSince(cur.TS), cur.A)
	case "sessions":
		table = "telemetry_sessions"
		totalWhere = "project_id = $1"
		remainingWhere = "project_id = $1 AND (started_at > $2 OR (started_at = $2 AND session_id > $3))"
		args = append(args, copyCursorSince(cur.TS), cur.A)
	default:
		return 0, 0, fmt.Errorf("%w: unknown copy signal %q", ErrBadQuery, signal)
	}
	var total int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE `+totalWhere, projectID).Scan(&total); err != nil {
		return 0, 0, fmt.Errorf("telemetry: count %s rows: %w", signal, err)
	}
	var remaining int64
	if err := s.pool.QueryRow(ctx, `SELECT count(*) FROM `+table+` WHERE `+remainingWhere, args...).Scan(&remaining); err != nil {
		return 0, 0, fmt.Errorf("telemetry: count remaining %s rows: %w", signal, err)
	}
	return total, remaining, nil
}

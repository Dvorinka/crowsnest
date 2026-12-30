package telemetry

import (
	"context"
	"fmt"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// UpsertReplaySession writes or refreshes one session index row, keeping the
// newest ended_at version.
func (s *PGStore) UpsertReplaySession(ctx context.Context, rec ReplaySessionSummary) error {
	if !s.Enabled() {
		return ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return err
	}
	projectID := rec.ProjectID
	if projectID == "" {
		if pid, ok := store.ProjectFromContext(ctx); ok {
			projectID = pid
		}
	}
	if strings.TrimSpace(projectID) == "" {
		return fmt.Errorf("%w: replay session project id is required", ErrBadQuery)
	}
	if rec.SessionID == "" {
		return fmt.Errorf("%w: replay session id is required", ErrBadQuery)
	}
	if rec.StartedAt.IsZero() {
		if rec.EndedAt.IsZero() {
			rec.StartedAt = time.Now().UTC()
		} else {
			rec.StartedAt = rec.EndedAt.UTC()
		}
	}
	if rec.EndedAt.IsZero() {
		rec.EndedAt = rec.StartedAt
	}
	rec.StartedAt = rec.StartedAt.UTC()
	rec.EndedAt = rec.EndedAt.UTC()
	if rec.PersonID == "" && rec.DistinctID != "" {
		rec.PersonID = PersonID(projectID, rec.DistinctID)
	}
	clamp := func(v int) int {
		if v < 0 {
			return 0
		}
		return v
	}
	clamp64 := func(v int64) int64 {
		if v < 0 {
			return 0
		}
		return v
	}
	_, err := s.pool.Exec(ctx, `INSERT INTO telemetry_sessions (
		project_id, workspace_id, session_id, distinct_id, person_id, started_at, ended_at,
		duration_ms, page_count, click_count, error_count, rage_click_count, browser, device,
		country, chunk_count, updated_at)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14,$15,$16,now())
		ON CONFLICT (project_id, session_id) DO UPDATE SET
			workspace_id = EXCLUDED.workspace_id,
			distinct_id = EXCLUDED.distinct_id,
			person_id = EXCLUDED.person_id,
			started_at = EXCLUDED.started_at,
			ended_at = EXCLUDED.ended_at,
			duration_ms = EXCLUDED.duration_ms,
			page_count = EXCLUDED.page_count,
			click_count = EXCLUDED.click_count,
			error_count = EXCLUDED.error_count,
			rage_click_count = EXCLUDED.rage_click_count,
			browser = EXCLUDED.browser,
			device = EXCLUDED.device,
			country = EXCLUDED.country,
			chunk_count = EXCLUDED.chunk_count,
			updated_at = now()
		WHERE telemetry_sessions.ended_at <= EXCLUDED.ended_at`,
		projectID, "", rec.SessionID, rec.DistinctID, rec.PersonID, rec.StartedAt, rec.EndedAt,
		clamp64(rec.DurationMs), clamp(rec.PageCount), clamp(rec.ClickCount), clamp(rec.ErrorCount),
		clamp(rec.RageClickCount), rec.Browser, rec.Device, rec.Country, clamp(rec.ChunkCount))
	if err != nil {
		return fmt.Errorf("telemetry: upsert replay session: %w", err)
	}
	return nil
}

func scanReplaySessions(rows interface {
	Next() bool
	Scan(dest ...any) error
	Err() error
	Close()
}) ([]ReplaySessionSummary, error) {
	out := []ReplaySessionSummary{}
	for rows.Next() {
		var r ReplaySessionSummary
		var durationMs int64
		var pageCount, clickCount, errorCount, rageCount, chunkCount int
		if err := rows.Scan(&r.ProjectID, &r.SessionID, &r.DistinctID, &r.PersonID, &r.StartedAt, &r.EndedAt,
			&durationMs, &pageCount, &clickCount, &errorCount, &rageCount, &r.Browser, &r.Device,
			&r.Country, &chunkCount); err != nil {
			return nil, err
		}
		r.StartedAt = r.StartedAt.UTC()
		r.EndedAt = r.EndedAt.UTC()
		r.DurationMs = durationMs
		r.PageCount = pageCount
		r.ClickCount = clickCount
		r.ErrorCount = errorCount
		r.RageClickCount = rageCount
		r.ChunkCount = chunkCount
		out = append(out, r)
	}
	if err := rows.Err(); err != nil {
		return nil, err
	}
	return out, nil
}

const pgReplaySessionColumns = `project_id, session_id, distinct_id, person_id, started_at, ended_at,
	duration_ms, page_count, click_count, error_count, rage_click_count, browser, device, country, chunk_count`

// ListReplaySessions lists sessions whose started_at lies in [start, end].
func (s *PGStore) ListReplaySessions(ctx context.Context, projectID string, start, end time.Time, errorsOnly bool, limit int) ([]ReplaySessionSummary, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	stmt := `SELECT ` + pgReplaySessionColumns + ` FROM telemetry_sessions
		WHERE project_id = $1 AND started_at >= $2 AND started_at <= $3`
	args := []any{projectID, start.UTC(), end.UTC()}
	if errorsOnly {
		stmt += ` AND (error_count > 0 OR rage_click_count > 0)`
	}
	stmt += ` ORDER BY ended_at DESC, session_id ASC LIMIT $4`
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("telemetry: list replay sessions: %w", err)
	}
	defer rows.Close()
	return scanReplaySessions(rows)
}

// GetReplaySession loads one session index row for the project.
func (s *PGStore) GetReplaySession(ctx context.Context, projectID, sessionID string) (ReplaySessionSummary, error) {
	if !s.Enabled() {
		return ReplaySessionSummary{}, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return ReplaySessionSummary{}, err
	}
	if strings.TrimSpace(projectID) == "" {
		return ReplaySessionSummary{}, fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	if sessionID == "" {
		return ReplaySessionSummary{}, ErrPersonNotFound
	}
	rows, err := s.pool.Query(ctx, `SELECT `+pgReplaySessionColumns+` FROM telemetry_sessions
		WHERE project_id = $1 AND session_id = $2 LIMIT 1`, projectID, sessionID)
	if err != nil {
		return ReplaySessionSummary{}, fmt.Errorf("telemetry: get replay session: %w", err)
	}
	defer rows.Close()
	list, err := scanReplaySessions(rows)
	if err != nil {
		return ReplaySessionSummary{}, err
	}
	if len(list) == 0 {
		return ReplaySessionSummary{}, ErrPersonNotFound
	}
	return list[0], nil
}

// resolvePGIdentity resolves a distinct ID or person ID to its person IDs and
// mapped distinct IDs, scoped to projectID.
func (s *PGStore) resolvePGIdentity(ctx context.Context, projectID, distinctID string) (pids, distincts []string, err error) {
	pidSet := map[string]struct{}{PersonID(projectID, distinctID): {}, distinctID: {}}
	distinctSet := map[string]struct{}{distinctID: {}}
	var mapped string
	err = s.pool.QueryRow(ctx, `SELECT person_id FROM telemetry_person_distinct_ids
		WHERE project_id = $1 AND distinct_id = $2`, projectID, distinctID).Scan(&mapped)
	if err != nil && err.Error() != "no rows in result set" {
		return nil, nil, fmt.Errorf("telemetry: resolve distinct id: %w", err)
	}
	lookup := mapped
	if lookup == "" {
		lookup = distinctID
	}
	rows, err := s.pool.Query(ctx, `SELECT distinct_id, person_id FROM telemetry_person_distinct_ids
		WHERE project_id = $1 AND (person_id = $2 OR distinct_id = $3)`, projectID, lookup, distinctID)
	if err != nil {
		return nil, nil, fmt.Errorf("telemetry: resolve mapped distinct ids: %w", err)
	}
	defer rows.Close()
	for rows.Next() {
		var did, pid string
		if err := rows.Scan(&did, &pid); err != nil {
			return nil, nil, err
		}
		if pid != "" {
			pidSet[pid] = struct{}{}
		}
		if did != "" {
			distinctSet[did] = struct{}{}
			if pid != "" {
				pidSet[pid] = struct{}{}
			}
		}
	}
	rows.Close()
	if mapped != "" {
		pidSet[mapped] = struct{}{}
	}
	return sortedKeys(pidSet), sortedKeys(distinctSet), nil
}

// ReplaySessionsByDistinctID returns sessions for a distinct ID and aliases.
func (s *PGStore) ReplaySessionsByDistinctID(ctx context.Context, projectID, distinctID string, limit int) ([]ReplaySessionSummary, error) {
	if !s.Enabled() {
		return nil, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return nil, err
	}
	if strings.TrimSpace(projectID) == "" {
		return nil, fmt.Errorf("%w: project id is required", ErrBadQuery)
	}
	if distinctID == "" {
		return []ReplaySessionSummary{}, nil
	}
	if limit <= 0 || limit > 200 {
		limit = 50
	}
	pids, distincts, err := s.resolvePGIdentity(ctx, projectID, distinctID)
	if err != nil {
		return nil, err
	}
	args := []any{projectID}
	pred := pgIdentityPredicate(pids, distincts, &args)
	stmt := pgRebind(`SELECT ` + pgReplaySessionColumns + ` FROM telemetry_sessions
		WHERE project_id = ? AND ` + pred + ` ORDER BY ended_at DESC, session_id ASC LIMIT ?`)
	args = append(args, limit)
	rows, err := s.pool.Query(ctx, stmt, args...)
	if err != nil {
		return nil, fmt.Errorf("telemetry: list replay sessions for identity: %w", err)
	}
	defer rows.Close()
	return scanReplaySessions(rows)
}

func pgIdentityPredicate(pids, distincts []string, args *[]any) string {
	parts := []string{}
	if len(pids) > 0 {
		parts = append(parts, "person_id IN ("+pgPlaceholders(len(pids))+")")
		for _, v := range pids {
			*args = append(*args, v)
		}
	}
	if len(distincts) > 0 {
		parts = append(parts, "distinct_id IN ("+pgPlaceholders(len(distincts))+")")
		for _, v := range distincts {
			*args = append(*args, v)
		}
	}
	if len(parts) == 0 {
		return "1=0"
	}
	return "(" + strings.Join(parts, " OR ") + ")"
}

func pgPlaceholders(n int) string {
	if n <= 0 {
		return ""
	}
	var b strings.Builder
	for i := 0; i < n; i++ {
		if i > 0 {
			b.WriteString(",")
		}
		b.WriteString("?")
	}
	return b.String()
}

// DeleteReplaySessionsByDistinctID deletes matching session rows and returns
// the count removed.
func (s *PGStore) DeleteReplaySessionsByDistinctID(ctx context.Context, projectID, distinctID string) (int64, error) {
	if !s.Enabled() {
		return 0, ErrDisabled
	}
	if err := s.requireAvailable(ctx); err != nil {
		return 0, err
	}
	if strings.TrimSpace(projectID) == "" || distinctID == "" {
		return 0, fmt.Errorf("%w: project id and distinct id are required", ErrBadQuery)
	}
	pids, distincts, err := s.resolvePGIdentity(ctx, projectID, distinctID)
	if err != nil {
		return 0, err
	}
	args := []any{projectID}
	pred := pgIdentityPredicate(pids, distincts, &args)
	tag, err := s.pool.Exec(ctx, pgRebind(`DELETE FROM telemetry_sessions WHERE project_id = ? AND `+pred), args...)
	if err != nil {
		return 0, fmt.Errorf("telemetry: delete replay sessions: %w", err)
	}
	return tag.RowsAffected(), nil
}

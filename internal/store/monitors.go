package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type Monitor struct {
	ID        string `json:"id"`
	ProjectID string `json:"-"`
	// Source and SourceID are import provenance, kept out of the public API shape.
	Source          string          `json:"-"`
	SourceID        string          `json:"-"`
	Name            string          `json:"name"`
	Type            string          `json:"type"`
	Target          string          `json:"target"`
	DomainID        *string         `json:"domainId,omitempty"`
	Status          string          `json:"status"`
	IntervalSeconds int             `json:"intervalSeconds"`
	TimeoutSeconds  int             `json:"timeoutSeconds"`
	Retries         int             `json:"retries"`
	Config          json.RawMessage `json:"config"`
	Region          string          `json:"region,omitempty"`
	MinRegions      int             `json:"minRegions,omitempty"`
	RequiredRegions int             `json:"requiredRegions,omitempty"`
	NextRunAt       time.Time       `json:"-"`
	LastCheckAt     *time.Time      `json:"lastCheckAt,omitempty"`
	PausedAt        *time.Time      `json:"pausedAt,omitempty"`
	CreatedAt       time.Time       `json:"createdAt"`
	UpdatedAt       time.Time       `json:"updatedAt"`
}

type CheckResult struct {
	ID int64 `json:"id"`
	// Source and SourceID are import provenance, kept out of the public API shape.
	Source      string          `json:"-"`
	SourceID    string          `json:"-"`
	MonitorID   string          `json:"monitorId"`
	Status      string          `json:"status"`
	LatencyMS   *int            `json:"latencyMs,omitempty"`
	Error       *string         `json:"error,omitempty"`
	Details     json.RawMessage `json:"details"`
	ProbeRegion string          `json:"probeRegion,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
}

type Incident struct {
	ID          string     `json:"id"`
	MonitorID   string     `json:"monitorId"`
	Title       string     `json:"title"`
	State       string     `json:"state"`
	StartedAt   time.Time  `json:"startedAt"`
	ResolvedAt  *time.Time `json:"resolvedAt,omitempty"`
	EscalatedAt *time.Time `json:"escalatedAt,omitempty"`
}

type IncidentEvent struct {
	ID         int64     `json:"id"`
	IncidentID string    `json:"incidentId"`
	Text       string    `json:"text"`
	CreatedAt  time.Time `json:"createdAt"`
}

const monitorColumns = `id, name, type, target, domain_id, status, interval_seconds, timeout_seconds, retries, config, coalesce(region, ''), min_regions, required_regions, next_run_at, last_check_at, paused_at, created_at, updated_at, coalesce(source, ''), coalesce(source_id, ''), project_id`

func scanMonitor(row pgx.Row) (Monitor, error) {
	var m Monitor
	err := row.Scan(&m.ID, &m.Name, &m.Type, &m.Target, &m.DomainID, &m.Status, &m.IntervalSeconds, &m.TimeoutSeconds, &m.Retries, &m.Config, &m.Region, &m.MinRegions, &m.RequiredRegions, &m.NextRunAt, &m.LastCheckAt, &m.PausedAt, &m.CreatedAt, &m.UpdatedAt, &m.Source, &m.SourceID, &m.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Monitor{}, ErrNotFound
	}
	return m, err
}

func (s *Store) CreateMonitor(ctx context.Context, m Monitor) (Monitor, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Monitor{}, err
	}
	if m.ID == "" {
		m.ID = id.New("mon")
	}
	m.ProjectID = projectID
	if m.Status == "" {
		m.Status = "up"
	}
	if m.MinRegions == 0 {
		m.MinRegions = 1
	}
	if m.RequiredRegions == 0 {
		m.RequiredRegions = 1
	}
	if len(m.Config) == 0 {
		m.Config = json.RawMessage(`{}`)
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO monitors (id, name, type, target, domain_id, status, interval_seconds, timeout_seconds, retries, config, region, min_regions, required_regions, source, source_id, project_id)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11, $12, $13, $14, $15, $16
		WHERE $5::text IS NULL OR EXISTS (SELECT 1 FROM domains WHERE id = $5 AND project_id = $16)
		RETURNING created_at, updated_at`,
		m.ID, m.Name, m.Type, m.Target, m.DomainID, m.Status, m.IntervalSeconds, m.TimeoutSeconds, m.Retries, string(m.Config), m.Region, m.MinRegions, m.RequiredRegions, m.Source, m.SourceID, projectID).
		Scan(&m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Monitor{}, ErrNotFound
	}
	return m, err
}

func (s *Store) ListMonitors(ctx context.Context) ([]Monitor, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE project_id = $1 ORDER BY name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Monitor
	for rows.Next() {
		m, err := scanMonitor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) MonitorByID(ctx context.Context, monitorID string) (Monitor, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Monitor{}, err
	}
	return scanMonitor(s.db.QueryRow(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE id = $1 AND project_id = $2`, monitorID, projectID))
}

// MonitorBySourceID returns the monitor imported from one source row.
func (s *Store) MonitorBySourceID(ctx context.Context, source, sourceID string) (Monitor, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Monitor{}, err
	}
	return scanMonitor(s.db.QueryRow(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE source = $1 AND source_id = $2 AND project_id = $3`, source, sourceID, projectID))
}

// UpdateMonitorImport updates imported configuration while preserving the
// monitor identity and operational state managed by checks and the dashboard.
func (s *Store) UpdateMonitorImport(ctx context.Context, m Monitor) (Monitor, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Monitor{}, err
	}
	if len(m.Config) == 0 {
		m.Config = json.RawMessage(`{}`)
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE monitors SET name = $2, type = $3, target = $4, domain_id = $5,
			interval_seconds = $6, timeout_seconds = $7, retries = $8,
			config = $9::jsonb, source = $10, source_id = $11, updated_at = now()
		WHERE id = $1 AND project_id = $12
		  AND ($5::text IS NULL OR EXISTS (SELECT 1 FROM domains WHERE id = $5 AND project_id = $12))`,
		m.ID, m.Name, m.Type, m.Target, m.DomainID, m.IntervalSeconds, m.TimeoutSeconds, m.Retries, string(m.Config), m.Source, m.SourceID, projectID)
	if err != nil {
		return m, err
	}
	if tag.RowsAffected() == 0 {
		return Monitor{}, ErrNotFound
	}
	return s.MonitorByID(ctx, m.ID)
}

func (s *Store) DeleteMonitor(ctx context.Context, monitorID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM monitors WHERE id = $1 AND project_id = $2`, monitorID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetMonitorPaused(ctx context.Context, monitorID string, paused bool) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	var tag pgconnTag
	if paused {
		tag, err = s.db.Exec(ctx, `UPDATE monitors SET paused_at = now(), status = 'paused', updated_at = now() WHERE id = $1 AND project_id = $2`, monitorID, projectID)
	} else {
		tag, err = s.db.Exec(ctx, `UPDATE monitors SET paused_at = NULL, status = 'up', next_run_at = now(), updated_at = now() WHERE id = $1 AND project_id = $2`, monitorID, projectID)
	}
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// pgconnTag is the small part of pgconn.CommandTag the store uses, kept local
// so callers do not need to import pgconn.
type pgconnTag interface{ RowsAffected() int64 }

func (s *Store) UpdateMonitorStatus(ctx context.Context, monitorID, status string, checkedAt time.Time) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE monitors SET status = $2, last_check_at = $3, updated_at = now() WHERE id = $1 AND project_id = $4`, monitorID, status, checkedAt, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) InsertCheckResult(ctx context.Context, r CheckResult) (CheckResult, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return CheckResult{}, err
	}
	if len(r.Details) == 0 {
		r.Details = json.RawMessage(`{}`)
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO check_results (monitor_id, status, latency_ms, error, details, probe_region, project_id)
		SELECT $1, $2, $3, $4, $5::jsonb, $6, $7
		WHERE EXISTS (SELECT 1 FROM monitors WHERE id = $1 AND project_id = $7)
		RETURNING id, created_at`, r.MonitorID, r.Status, r.LatencyMS, r.Error, string(r.Details), r.ProbeRegion, projectID).
		Scan(&r.ID, &r.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CheckResult{}, ErrNotFound
	}
	return r, err
}

type checkRollupExecutor interface {
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
	QueryRow(context.Context, string, ...any) pgx.Row
}

func (s *Store) AddCheckRollup(ctx context.Context, r CheckResult) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	return addCheckRollup(ctx, s.db, r, projectID)
}

func addCheckRollup(ctx context.Context, db checkRollupExecutor, r CheckResult, projectID string) error {
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM monitors WHERE id = $1 AND project_id = $2)`, r.MonitorID, projectID).Scan(&exists); err != nil {
		return err
	}
	if !exists {
		return ErrNotFound
	}
	var latency any
	if r.LatencyMS != nil {
		latency = *r.LatencyMS
	}
	_, err := db.Exec(ctx, `
		INSERT INTO check_rollups (monitor_id, day, total, up, degraded, down, avg_ms, min_ms, max_ms, latency_sum, latency_n, project_id)
		VALUES ($1, $2::date, 1,
			CASE WHEN $3 = 'up' THEN 1 ELSE 0 END,
			CASE WHEN $3 = 'degraded' THEN 1 ELSE 0 END,
			CASE WHEN $3 = 'down' THEN 1 ELSE 0 END,
			$4::int, $4::int, $4::int,
			coalesce($4::int, 0)::bigint, CASE WHEN $4::int IS NOT NULL THEN 1 ELSE 0 END, $5)
		ON CONFLICT (monitor_id, day) DO UPDATE SET
			total = check_rollups.total + 1,
			up = check_rollups.up + EXCLUDED.up,
			degraded = check_rollups.degraded + EXCLUDED.degraded,
			down = check_rollups.down + EXCLUDED.down,
			latency_sum = check_rollups.latency_sum + EXCLUDED.latency_sum,
			latency_n = check_rollups.latency_n + EXCLUDED.latency_n,
			avg_ms = CASE WHEN check_rollups.latency_n + EXCLUDED.latency_n > 0 THEN ((check_rollups.latency_sum + EXCLUDED.latency_sum) / (check_rollups.latency_n + EXCLUDED.latency_n))::int ELSE NULL END,
			min_ms = least(coalesce(check_rollups.min_ms, EXCLUDED.min_ms), EXCLUDED.min_ms),
			max_ms = greatest(coalesce(check_rollups.max_ms, EXCLUDED.max_ms), EXCLUDED.max_ms)
		WHERE check_rollups.project_id = EXCLUDED.project_id`,
		r.MonitorID, r.CreatedAt, r.Status, latency, projectID)
	return err
}

func (s *Store) RecentCheckStatusesForMonitors(ctx context.Context, monitorIDs []string, limit int) (map[string][]string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]string, len(monitorIDs))
	if len(monitorIDs) == 0 {
		return out, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 60
	}
	rows, err := s.db.Query(ctx, `
		SELECT m.id, r.status
		FROM unnest($1::text[]) AS m(id)
		CROSS JOIN LATERAL (
			SELECT status, created_at, id
			FROM check_results
			WHERE project_id = $3 AND monitor_id = m.id AND coalesce(probe_region, '') = ''
			ORDER BY created_at DESC, id DESC
			LIMIT $2
		) r
		ORDER BY m.id, r.created_at ASC, r.id ASC`, monitorIDs, limit, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mid, status string
		if err := rows.Scan(&mid, &status); err != nil {
			return nil, err
		}
		out[mid] = append(out[mid], status)
	}
	return out, rows.Err()
}

func (s *Store) RecentLatenciesForMonitors(ctx context.Context, monitorIDs []string, since time.Time, limit int) (map[string][]int, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]int, len(monitorIDs))
	if len(monitorIDs) == 0 {
		return out, nil
	}
	if limit <= 0 || limit > 500 {
		limit = 96
	}
	rows, err := s.db.Query(ctx, `
		SELECT m.id, r.latency_ms
		FROM unnest($1::text[]) AS m(id)
		CROSS JOIN LATERAL (
			SELECT latency_ms, created_at, id
			FROM check_results
			WHERE project_id = $4 AND monitor_id = m.id AND created_at >= $2 AND coalesce(probe_region, '') = ''
			ORDER BY created_at DESC, id DESC
			LIMIT $3
		) r
		ORDER BY m.id, r.created_at ASC, r.id ASC`, monitorIDs, since, limit, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mid string
		var ms *int
		if err := rows.Scan(&mid, &ms); err != nil {
			return nil, err
		}
		if ms != nil {
			out[mid] = append(out[mid], *ms)
		}
	}
	return out, rows.Err()
}

func (s *Store) RollupsSinceForMonitors(ctx context.Context, monitorIDs []string, since time.Time) (map[string][]Rollup, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	out := make(map[string][]Rollup, len(monitorIDs))
	if len(monitorIDs) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT monitor_id, day, total, up, degraded, down, avg_ms, min_ms, max_ms
		FROM check_rollups
		WHERE monitor_id = ANY($1) AND day >= $2::date AND project_id = $3
		ORDER BY monitor_id, day`, monitorIDs, since, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var mid string
		var r Rollup
		if err := rows.Scan(&mid, &r.Day, &r.Total, &r.Up, &r.Degraded, &r.Down, &r.AvgMS, &r.MinMS, &r.MaxMS); err != nil {
			return nil, err
		}
		out[mid] = append(out[mid], r)
	}
	return out, rows.Err()
}

func (s *Store) RecentCheckResults(ctx context.Context, monitorID string, limit int) ([]CheckResult, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 500 {
		limit = 60
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, monitor_id, status, latency_ms, error, details, coalesce(probe_region, ''), created_at
		FROM check_results WHERE monitor_id = $1 AND coalesce(probe_region, '') = '' AND project_id = $3 ORDER BY created_at DESC, id DESC LIMIT $2`, monitorID, limit, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []CheckResult
	for rows.Next() {
		var r CheckResult
		if err := rows.Scan(&r.ID, &r.MonitorID, &r.Status, &r.LatencyMS, &r.Error, &r.Details, &r.ProbeRegion, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) LatestRegionalResults(ctx context.Context, monitorID string, regions []string) ([]CheckResult, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	out := []CheckResult{}
	if len(regions) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT ON (probe_region) id, monitor_id, status, latency_ms, error, details, probe_region, created_at
		FROM check_results WHERE monitor_id = $1 AND probe_region = ANY($2) AND project_id = $3
		ORDER BY probe_region, created_at DESC, id DESC`, monitorID, regions, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var r CheckResult
		if err := rows.Scan(&r.ID, &r.MonitorID, &r.Status, &r.LatencyMS, &r.Error, &r.Details, &r.ProbeRegion, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type Rollup struct {
	Day      time.Time `json:"day"`
	Total    int       `json:"total"`
	Up       int       `json:"up"`
	Degraded int       `json:"degraded"`
	Down     int       `json:"down"`
	AvgMS    *int      `json:"avgMs,omitempty"`
	MinMS    *int      `json:"minMs,omitempty"`
	MaxMS    *int      `json:"maxMs,omitempty"`
}

func (s *Store) RollupsSince(ctx context.Context, monitorID string, since time.Time) ([]Rollup, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT day, total, up, degraded, down, avg_ms, min_ms, max_ms
		FROM check_rollups WHERE monitor_id = $1 AND day >= $2::date AND project_id = $3 ORDER BY day`, monitorID, since, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Rollup
	for rows.Next() {
		var r Rollup
		if err := rows.Scan(&r.Day, &r.Total, &r.Up, &r.Degraded, &r.Down, &r.AvgMS, &r.MinMS, &r.MaxMS); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) OpenIncident(ctx context.Context, monitorID, title, text string) (Incident, error) {
	inc, _, err := s.openIncident(ctx, monitorID, title, text)
	return inc, err
}

// OpenIncidentCreated opens, groups or returns an incident and reports whether
// this call created a new incident row.
func (s *Store) OpenIncidentCreated(ctx context.Context, monitorID, title, text string) (Incident, bool, error) {
	return s.openIncident(ctx, monitorID, title, text)
}

func (s *Store) openIncident(ctx context.Context, monitorID, title, text string) (Incident, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Incident{}, false, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Incident{}, false, err
	}
	defer tx.Rollback(ctx)
	// Serialize grouping per project so concurrent workers cannot create
	// duplicate incidents for correlated monitors.
	if _, err := tx.Exec(ctx, `SELECT pg_advisory_xact_lock(hashtext('crowsnest:incident-group:' || $1))`, projectID); err != nil {
		return Incident{}, false, err
	}
	var monitorName, monitorType, monitorTarget string
	var domainID *string
	err = tx.QueryRow(ctx, `
		SELECT name, type, target, domain_id FROM monitors
		WHERE id = $1 AND project_id = $2`, monitorID, projectID).
		Scan(&monitorName, &monitorType, &monitorTarget, &domainID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Incident{}, false, ErrNotFound
	}
	if err != nil {
		return Incident{}, false, err
	}
	monitorEntityID, err := ensureIncidentEntityTx(ctx, tx, projectID, "ent_mon_"+monitorID, "monitor", monitorID, monitorName,
		map[string]string{"monitorId": monitorID, "type": monitorType, "target": monitorTarget})
	if err != nil {
		return Incident{}, false, err
	}
	if domainID != nil && *domainID != "" {
		if err := ensureMonitorDomainLinkTx(ctx, tx, projectID, monitorEntityID, *domainID); err != nil {
			return Incident{}, false, err
		}
	}

	// Same-monitor idempotency: an open incident already owned by this monitor
	// wins before any grouping search.
	var existing Incident
	err = tx.QueryRow(ctx, `
		SELECT id, monitor_id, title, state, started_at, resolved_at
		FROM incidents
		WHERE monitor_id = $1 AND project_id = $2 AND state = 'open'
		ORDER BY started_at DESC, id ASC
		LIMIT 1`, monitorID, projectID).
		Scan(&existing.ID, &existing.MonitorID, &existing.Title, &existing.State, &existing.StartedAt, &existing.ResolvedAt)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Incident{}, false, err
	}

	// A monitor previously folded into another monitor's incident stays
	// idempotent through incident_entities even after the grouping window.
	err = tx.QueryRow(ctx, `
		SELECT i.id, i.monitor_id, i.title, i.state, i.started_at, i.resolved_at
		FROM incidents i
		JOIN incident_entities ie ON ie.incident_id = i.id AND ie.project_id = i.project_id
		WHERE i.project_id = $1 AND i.state = 'open' AND ie.entity_id = $2
		ORDER BY i.started_at DESC, i.id ASC
		LIMIT 1`, projectID, monitorEntityID).
		Scan(&existing.ID, &existing.MonitorID, &existing.Title, &existing.State, &existing.StartedAt, &existing.ResolvedAt)
	if err == nil {
		return existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Incident{}, false, err
	}

	// Correlate with an open incident started in the last 10 minutes whose
	// entities are within two undirected hops of this monitor entity.
	err = tx.QueryRow(ctx, `
		WITH RECURSIVE reachable(entity_id, depth) AS (
			SELECT $1::text, 0
			UNION
			SELECT CASE WHEN l.from_id = r.entity_id THEN l.to_id ELSE l.from_id END, r.depth + 1
			FROM reachable r
			JOIN entity_links l
				ON l.project_id = $2 AND (l.from_id = r.entity_id OR l.to_id = r.entity_id)
			WHERE r.depth < 2
		)
		SELECT i.id, i.monitor_id, i.title, i.state, i.started_at, i.resolved_at
		FROM incidents i
		JOIN incident_entities ie ON ie.incident_id = i.id AND ie.project_id = i.project_id
		WHERE i.project_id = $2
			AND i.state = 'open'
			AND i.started_at >= now() - interval '10 minutes'
			AND ie.entity_id IN (SELECT entity_id FROM reachable)
		ORDER BY i.started_at ASC, i.id ASC
		LIMIT 1`, monitorEntityID, projectID).
		Scan(&existing.ID, &existing.MonitorID, &existing.Title, &existing.State, &existing.StartedAt, &existing.ResolvedAt)
	if err == nil {
		tag, err := tx.Exec(ctx, `
			INSERT INTO incident_entities (incident_id, project_id, entity_id)
			VALUES ($1, $2, $3)
			ON CONFLICT (incident_id, entity_id) DO NOTHING`, existing.ID, projectID, monitorEntityID)
		if err != nil {
			return Incident{}, false, err
		}
		if tag.RowsAffected() > 0 {
			note := fmt.Sprintf("Correlated monitor %s: %s", monitorName, title)
			if text != "" {
				note += " - " + text
			}
			if _, err := tx.Exec(ctx, `
				INSERT INTO incident_events (incident_id, text, project_id)
				VALUES ($1, $2, $3)`, existing.ID, note, projectID); err != nil {
				return Incident{}, false, err
			}
		}
		if err := tx.Commit(ctx); err != nil {
			return Incident{}, false, err
		}
		return existing, false, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Incident{}, false, err
	}

	inc := Incident{ID: id.New("inc"), MonitorID: monitorID, Title: title, State: "open", StartedAt: time.Now()}
	if _, err = tx.Exec(ctx, `INSERT INTO incidents (id, monitor_id, title, state, started_at, project_id) VALUES ($1, $2, $3, 'open', $4, $5)`, inc.ID, inc.MonitorID, inc.Title, inc.StartedAt, projectID); err != nil {
		return Incident{}, false, fmt.Errorf("open incident: %w", err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO incident_events (incident_id, text, project_id) VALUES ($1, $2, $3)`, inc.ID, text, projectID); err != nil {
		return Incident{}, false, err
	}
	if _, err = tx.Exec(ctx, `
		INSERT INTO incident_entities (incident_id, project_id, entity_id)
		VALUES ($1, $2, $3)
		ON CONFLICT (incident_id, entity_id) DO NOTHING`, inc.ID, projectID, monitorEntityID); err != nil {
		return Incident{}, false, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Incident{}, false, err
	}
	return inc, true, nil
}

func ensureIncidentEntityTx(ctx context.Context, tx pgx.Tx, projectID, entityID, kind, key, name string, attrs map[string]string) (string, error) {
	raw, err := json.Marshal(attrs)
	if err != nil {
		return "", err
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO entities (id, project_id, kind, key, name, attrs, first_seen_at, last_seen_at)
		VALUES ($1, $2, $3, $4, $5, $6::jsonb, now(), now())
		ON CONFLICT DO NOTHING`, entityID, projectID, kind, key, name, string(raw)); err != nil {
		return "", err
	}
	var id string
	err = tx.QueryRow(ctx, `
		SELECT id FROM entities
		WHERE project_id = $1 AND kind = $2 AND (id = $3 OR key = $4)
		ORDER BY CASE WHEN id = $3 THEN 0 ELSE 1 END
		LIMIT 1`, projectID, kind, entityID, key).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return id, err
}

func ensureMonitorDomainLinkTx(ctx context.Context, tx pgx.Tx, projectID, monitorEntityID, domainID string) error {
	var domainName string
	err := tx.QueryRow(ctx, `SELECT name FROM domains WHERE id = $1 AND project_id = $2`, domainID, projectID).Scan(&domainName)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	domainEntityID, err := ensureIncidentEntityTx(ctx, tx, projectID, "ent_dom_"+domainID, "domain", domainName, domainName,
		map[string]string{"domainId": domainID})
	if err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO entity_links (project_id, from_id, to_id, kind, source, last_seen_at)
		VALUES ($1, $2, $3, 'checks', 'incident', now())
		ON CONFLICT (from_id, to_id, kind) DO UPDATE SET last_seen_at = now()
		WHERE entity_links.project_id = EXCLUDED.project_id`, projectID, monitorEntityID, domainEntityID)
	return err
}

func (s *Store) ResolveIncident(ctx context.Context, monitorID, text string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	var monitorProject string
	if err := s.db.QueryRow(ctx, `SELECT project_id FROM monitors WHERE id = $1`, monitorID).Scan(&monitorProject); errors.Is(err, pgx.ErrNoRows) {
		return ErrNotFound
	} else if err != nil {
		return err
	} else if monitorProject != projectID {
		return ErrNotFound
	}
	var id string
	err = s.db.QueryRow(ctx, `SELECT id FROM incidents WHERE monitor_id = $1 AND project_id = $2 AND state = 'open' LIMIT 1`, monitorID, projectID).Scan(&id)
	if errors.Is(err, pgx.ErrNoRows) {
		return nil
	}
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `UPDATE incidents SET state = 'resolved', resolved_at = now(), updated_at = now() WHERE id = $1 AND project_id = $2`, id, projectID); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO incident_events (incident_id, text, project_id) VALUES ($1, $2, $3)`, id, text, projectID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) AddIncidentEvent(ctx context.Context, incidentID, text string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		INSERT INTO incident_events (incident_id, text, project_id)
		SELECT $1, $2, $3
		WHERE EXISTS (SELECT 1 FROM incidents WHERE id = $1 AND project_id = $3)`, incidentID, text, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) ListIncidents(ctx context.Context) ([]Incident, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, monitor_id, title, state, started_at, resolved_at, escalated_at FROM incidents WHERE project_id = $1 ORDER BY started_at DESC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Incident
	for rows.Next() {
		var i Incident
		if err := rows.Scan(&i.ID, &i.MonitorID, &i.Title, &i.State, &i.StartedAt, &i.ResolvedAt, &i.EscalatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Store) IncidentEvents(ctx context.Context, incidentID string) ([]IncidentEvent, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT id, incident_id, text, created_at FROM incident_events WHERE incident_id = $1 AND project_id = $2 ORDER BY created_at, id`, incidentID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []IncidentEvent
	for rows.Next() {
		var e IncidentEvent
		if err := rows.Scan(&e.ID, &e.IncidentID, &e.Text, &e.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

type escalationCandidate struct {
	ID        string
	ProjectID string
	Title     string
	MonitorID string
	DomainID  string
	Tags      []string
	StartedAt time.Time
}

func (s *Store) OpenIncidentsNeedingEscalation(ctx context.Context) ([]escalationCandidate, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT i.id, i.project_id, i.title, i.monitor_id, coalesce(m.domain_id, ''), coalesce(array_remove(d.tags, '{}')::text[], '{}'), i.started_at
		FROM incidents i
		JOIN project p ON p.id = i.project_id AND p.workspace_id = $1
		JOIN monitors m ON m.id = i.monitor_id AND m.project_id = i.project_id
		LEFT JOIN domains d ON d.id = m.domain_id AND d.project_id = m.project_id
		WHERE i.state = 'open' AND i.escalated_at IS NULL`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []escalationCandidate
	for rows.Next() {
		var c escalationCandidate
		var tags []string
		if err := rows.Scan(&c.ID, &c.ProjectID, &c.Title, &c.MonitorID, &c.DomainID, &tags, &c.StartedAt); err != nil {
			return nil, err
		}
		c.Tags = tags
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) MarkIncidentEscalated(ctx context.Context, incidentID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE incidents SET escalated_at = now() WHERE id = $1 AND project_id = $2 AND escalated_at IS NULL`, incidentID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

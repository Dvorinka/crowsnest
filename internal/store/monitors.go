package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type Monitor struct {
	ID              string          `json:"id"`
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
	ID          int64           `json:"id"`
	MonitorID   string          `json:"monitorId"`
	Status      string          `json:"status"`
	LatencyMS   *int            `json:"latencyMs,omitempty"`
	Error       *string         `json:"error,omitempty"`
	Details     json.RawMessage `json:"details"`
	ProbeRegion string          `json:"probeRegion,omitempty"`
	CreatedAt   time.Time       `json:"createdAt"`
}

type Incident struct {
	ID         string     `json:"id"`
	MonitorID  string     `json:"monitorId"`
	Title      string     `json:"title"`
	State      string     `json:"state"`
	StartedAt  time.Time  `json:"startedAt"`
	ResolvedAt *time.Time `json:"resolvedAt,omitempty"`
}

type IncidentEvent struct {
	ID         int64     `json:"id"`
	IncidentID string    `json:"incidentId"`
	Text       string    `json:"text"`
	CreatedAt  time.Time `json:"createdAt"`
}

const monitorColumns = `id, name, type, target, domain_id, status, interval_seconds, timeout_seconds, retries, config, coalesce(region, ''), min_regions, required_regions, next_run_at, last_check_at, paused_at, created_at, updated_at`

func scanMonitor(row pgx.Row) (Monitor, error) {
	var m Monitor
	err := row.Scan(&m.ID, &m.Name, &m.Type, &m.Target, &m.DomainID, &m.Status, &m.IntervalSeconds, &m.TimeoutSeconds, &m.Retries, &m.Config, &m.Region, &m.MinRegions, &m.RequiredRegions, &m.NextRunAt, &m.LastCheckAt, &m.PausedAt, &m.CreatedAt, &m.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Monitor{}, ErrNotFound
	}
	return m, err
}

func (s *Store) CreateMonitor(ctx context.Context, m Monitor) (Monitor, error) {
	if m.ID == "" {
		m.ID = id.New("mon")
	}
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
	err := s.db.QueryRow(ctx, `
		INSERT INTO monitors (id, name, type, target, domain_id, status, interval_seconds, timeout_seconds, retries, config, region, min_regions, required_regions)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10::jsonb, $11, $12, $13)
		RETURNING created_at, updated_at`,
		m.ID, m.Name, m.Type, m.Target, m.DomainID, m.Status, m.IntervalSeconds, m.TimeoutSeconds, m.Retries, string(m.Config), m.Region, m.MinRegions, m.RequiredRegions).
		Scan(&m.CreatedAt, &m.UpdatedAt)
	return m, err
}

func (s *Store) ListMonitors(ctx context.Context) ([]Monitor, error) {
	rows, err := s.db.Query(ctx, `SELECT `+monitorColumns+` FROM monitors ORDER BY name`)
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
	return scanMonitor(s.db.QueryRow(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE id = $1`, monitorID))
}

func (s *Store) DeleteMonitor(ctx context.Context, monitorID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM monitors WHERE id = $1`, monitorID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) SetMonitorPaused(ctx context.Context, monitorID string, paused bool) error {
	var tag pgconnTag
	var err error
	if paused {
		tag, err = s.db.Exec(ctx, `UPDATE monitors SET paused_at = now(), status = 'paused', updated_at = now() WHERE id = $1`, monitorID)
	} else {
		tag, err = s.db.Exec(ctx, `UPDATE monitors SET paused_at = NULL, status = 'up', next_run_at = now(), updated_at = now() WHERE id = $1`, monitorID)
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
	_, err := s.db.Exec(ctx, `UPDATE monitors SET status = $2, last_check_at = $3, updated_at = now() WHERE id = $1`, monitorID, status, checkedAt)
	return err
}

func (s *Store) InsertCheckResult(ctx context.Context, r CheckResult) (CheckResult, error) {
	if len(r.Details) == 0 {
		r.Details = json.RawMessage(`{}`)
	}
	err := s.db.QueryRow(ctx, `
		INSERT INTO check_results (monitor_id, status, latency_ms, error, details, probe_region)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6)
		RETURNING id, created_at`, r.MonitorID, r.Status, r.LatencyMS, r.Error, string(r.Details), r.ProbeRegion).
		Scan(&r.ID, &r.CreatedAt)
	return r, err
}

func (s *Store) AddCheckRollup(ctx context.Context, r CheckResult) error {
	var latency any
	if r.LatencyMS != nil {
		latency = *r.LatencyMS
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO check_rollups (monitor_id, day, total, up, degraded, down, avg_ms, min_ms, max_ms, latency_sum, latency_n)
		VALUES ($1, $2::date, 1,
			CASE WHEN $3 = 'up' THEN 1 ELSE 0 END,
			CASE WHEN $3 = 'degraded' THEN 1 ELSE 0 END,
			CASE WHEN $3 = 'down' THEN 1 ELSE 0 END,
			$4::int, $4::int, $4::int,
			coalesce($4::int, 0)::bigint, CASE WHEN $4::int IS NOT NULL THEN 1 ELSE 0 END)
		ON CONFLICT (monitor_id, day) DO UPDATE SET
			total = check_rollups.total + 1,
			up = check_rollups.up + EXCLUDED.up,
			degraded = check_rollups.degraded + EXCLUDED.degraded,
			down = check_rollups.down + EXCLUDED.down,
			latency_sum = check_rollups.latency_sum + EXCLUDED.latency_sum,
			latency_n = check_rollups.latency_n + EXCLUDED.latency_n,
			avg_ms = CASE WHEN check_rollups.latency_n + EXCLUDED.latency_n > 0 THEN ((check_rollups.latency_sum + EXCLUDED.latency_sum) / (check_rollups.latency_n + EXCLUDED.latency_n))::int ELSE NULL END,
			min_ms = least(coalesce(check_rollups.min_ms, EXCLUDED.min_ms), EXCLUDED.min_ms),
			max_ms = greatest(coalesce(check_rollups.max_ms, EXCLUDED.max_ms), EXCLUDED.max_ms)`,
		r.MonitorID, r.CreatedAt, r.Status, latency)
	return err
}

func (s *Store) RecentCheckResults(ctx context.Context, monitorID string, limit int) ([]CheckResult, error) {
	if limit <= 0 || limit > 500 {
		limit = 60
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, monitor_id, status, latency_ms, error, details, coalesce(probe_region, ''), created_at
		FROM check_results WHERE monitor_id = $1 AND coalesce(probe_region, '') = '' ORDER BY created_at DESC, id DESC LIMIT $2`, monitorID, limit)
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
	out := []CheckResult{}
	if len(regions) == 0 {
		return out, nil
	}
	rows, err := s.db.Query(ctx, `
		SELECT DISTINCT ON (probe_region) id, monitor_id, status, latency_ms, error, details, probe_region, created_at
		FROM check_results WHERE monitor_id = $1 AND probe_region = ANY($2)
		ORDER BY probe_region, created_at DESC, id DESC`, monitorID, regions)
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
	rows, err := s.db.Query(ctx, `
		SELECT day, total, up, degraded, down, avg_ms, min_ms, max_ms
		FROM check_rollups WHERE monitor_id = $1 AND day >= $2::date ORDER BY day`, monitorID, since)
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
	var existing Incident
	err := s.db.QueryRow(ctx, `SELECT id, monitor_id, title, state, started_at, resolved_at FROM incidents WHERE monitor_id = $1 AND state = 'open' LIMIT 1`, monitorID).
		Scan(&existing.ID, &existing.MonitorID, &existing.Title, &existing.State, &existing.StartedAt, &existing.ResolvedAt)
	if err == nil {
		return existing, nil
	}
	if !errors.Is(err, pgx.ErrNoRows) {
		return Incident{}, err
	}
	inc := Incident{ID: id.New("inc"), MonitorID: monitorID, Title: title, State: "open", StartedAt: time.Now()}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Incident{}, err
	}
	defer tx.Rollback(ctx)
	if _, err = tx.Exec(ctx, `INSERT INTO incidents (id, monitor_id, title, state, started_at) VALUES ($1, $2, $3, 'open', $4)`, inc.ID, inc.MonitorID, inc.Title, inc.StartedAt); err != nil {
		return Incident{}, fmt.Errorf("open incident: %w", err)
	}
	if _, err = tx.Exec(ctx, `INSERT INTO incident_events (incident_id, text) VALUES ($1, $2)`, inc.ID, text); err != nil {
		return Incident{}, err
	}
	return inc, tx.Commit(ctx)
}

func (s *Store) ResolveIncident(ctx context.Context, monitorID, text string) error {
	var id string
	err := s.db.QueryRow(ctx, `SELECT id FROM incidents WHERE monitor_id = $1 AND state = 'open' LIMIT 1`, monitorID).Scan(&id)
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
	if _, err = tx.Exec(ctx, `UPDATE incidents SET state = 'resolved', resolved_at = now(), updated_at = now() WHERE id = $1`, id); err != nil {
		return err
	}
	if _, err = tx.Exec(ctx, `INSERT INTO incident_events (incident_id, text) VALUES ($1, $2)`, id, text); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

func (s *Store) AddIncidentEvent(ctx context.Context, incidentID, text string) error {
	_, err := s.db.Exec(ctx, `INSERT INTO incident_events (incident_id, text) VALUES ($1, $2)`, incidentID, text)
	return err
}

func (s *Store) ListIncidents(ctx context.Context) ([]Incident, error) {
	rows, err := s.db.Query(ctx, `SELECT id, monitor_id, title, state, started_at, resolved_at FROM incidents ORDER BY started_at DESC`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Incident
	for rows.Next() {
		var i Incident
		if err := rows.Scan(&i.ID, &i.MonitorID, &i.Title, &i.State, &i.StartedAt, &i.ResolvedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Store) IncidentEvents(ctx context.Context, incidentID string) ([]IncidentEvent, error) {
	rows, err := s.db.Query(ctx, `SELECT id, incident_id, text, created_at FROM incident_events WHERE incident_id = $1 ORDER BY created_at, id`, incidentID)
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

package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

func (s *Store) UpdateDomain(ctx context.Context, domainID string, tags []string, domainThresholds, certThresholds []int32) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE domains SET tags = $2, domain_thresholds = $3, cert_thresholds = $4, updated_at = now()
		WHERE id = $1 AND project_id = $5 AND archived_at IS NULL`, domainID, tags, domainThresholds, certThresholds, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpdateMonitor(ctx context.Context, m Monitor) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if len(m.Config) == 0 {
		m.Config = json.RawMessage(`{}`)
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE monitors SET name = $2, type = $3, target = $4, domain_id = $5, interval_seconds = $6, timeout_seconds = $7, retries = $8, config = $9::jsonb, region = $10, min_regions = $11, required_regions = $12, next_run_at = now(), updated_at = now()
		WHERE id = $1 AND project_id = $13
		  AND ($5::text IS NULL OR EXISTS (SELECT 1 FROM domains WHERE id = $5 AND project_id = $13))`, m.ID, m.Name, m.Type, m.Target, m.DomainID, m.IntervalSeconds, m.TimeoutSeconds, m.Retries, string(m.Config), m.Region, m.MinRegions, m.RequiredRegions, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) MonitorsByDomain(ctx context.Context, domainID string) ([]Monitor, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE domain_id = $1 AND project_id = $2 ORDER BY name`, domainID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Monitor{}
	for rows.Next() {
		m, err := scanMonitor(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) IncidentByID(ctx context.Context, incidentID string) (Incident, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Incident{}, err
	}
	var i Incident
	err = s.db.QueryRow(ctx, `SELECT id, monitor_id, title, state, started_at, resolved_at, escalated_at FROM incidents WHERE id = $1 AND project_id = $2`, incidentID, projectID).
		Scan(&i.ID, &i.MonitorID, &i.Title, &i.State, &i.StartedAt, &i.ResolvedAt, &i.EscalatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Incident{}, ErrNotFound
	}
	return i, err
}

func (s *Store) IncidentsByMonitor(ctx context.Context, monitorID string, limit int) ([]Incident, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(ctx, `SELECT id, monitor_id, title, state, started_at, resolved_at, escalated_at FROM incidents WHERE monitor_id = $1 AND project_id = $3 ORDER BY started_at DESC LIMIT $2`, monitorID, limit, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Incident{}
	for rows.Next() {
		var i Incident
		if err := rows.Scan(&i.ID, &i.MonitorID, &i.Title, &i.State, &i.StartedAt, &i.ResolvedAt, &i.EscalatedAt); err != nil {
			return nil, err
		}
		out = append(out, i)
	}
	return out, rows.Err()
}

func (s *Store) CheckResultsSince(ctx context.Context, monitorID string, since time.Time, limit int) ([]CheckResult, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 10000 {
		limit = 2000
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, monitor_id, status, latency_ms, error, details, created_at
		FROM check_results WHERE monitor_id = $1 AND created_at >= $2 AND coalesce(probe_region, '') = '' AND project_id = $4
		ORDER BY created_at, id LIMIT $3`, monitorID, since, limit, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CheckResult{}
	for rows.Next() {
		var r CheckResult
		if err := rows.Scan(&r.ID, &r.MonitorID, &r.Status, &r.LatencyMS, &r.Error, &r.Details, &r.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

type Notification struct {
	ID            int64           `json:"id"`
	ChannelID     string          `json:"channelId"`
	Subject       string          `json:"subject"`
	Body          string          `json:"body"`
	Payload       json.RawMessage `json:"payload"`
	Status        string          `json:"status"`
	Attempts      int             `json:"attempts"`
	NextAttemptAt time.Time       `json:"nextAttemptAt"`
	LastError     *string         `json:"lastError,omitempty"`
	SentAt        *time.Time      `json:"sentAt,omitempty"`
	CreatedAt     time.Time       `json:"createdAt"`
}

func (s *Store) DueNotifications(ctx context.Context, limit int) ([]Notification, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 20
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, channel_id, subject, body, payload, status, attempts, next_attempt_at, last_error, sent_at, created_at
		FROM notifications
		WHERE status = 'queued' AND next_attempt_at <= now() AND workspace_id = $2
		ORDER BY id LIMIT $1`, limit, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Notification{}
	for rows.Next() {
		var n Notification
		if err := rows.Scan(&n.ID, &n.ChannelID, &n.Subject, &n.Body, &n.Payload, &n.Status, &n.Attempts, &n.NextAttemptAt, &n.LastError, &n.SentAt, &n.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, n)
	}
	return out, rows.Err()
}

func (s *Store) MarkNotificationSent(ctx context.Context, id int64) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE notifications SET status = 'sent', attempts = attempts + 1, sent_at = now(), last_error = NULL WHERE id = $1 AND workspace_id = $2`, id, workspaceID)
	return err
}

func (s *Store) MarkNotificationFailed(ctx context.Context, id int64, cause error, terminal bool) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	if terminal {
		_, err = s.db.Exec(ctx, `UPDATE notifications SET status = 'failed', attempts = attempts + 1, last_error = $2 WHERE id = $1 AND workspace_id = $3`, id, cause.Error(), workspaceID)
		return err
	}
	backoff := time.Minute
	_, err = s.db.Exec(ctx, `UPDATE notifications SET attempts = attempts + 1, next_attempt_at = now() + $2::interval, last_error = $3 WHERE id = $1 AND workspace_id = $4`, id, backoff.String(), cause.Error(), workspaceID)
	return err
}

func (s *Store) UpdateNotificationChannel(ctx context.Context, c NotificationChannel) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	if len(c.Config) == 0 {
		c.Config = json.RawMessage(`{}`)
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE notification_channels SET name = $2, kind = $3, target = $4, events = $5, enabled = $6, config = $7::jsonb,
			source = $8, source_id = $9, updated_at = now()
		WHERE id = $1 AND workspace_id = $10`, c.ID, c.Name, c.Kind, c.Target, c.Events, c.Enabled, string(c.Config), c.Source, c.SourceID, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) PruneCheckResults(ctx context.Context, retentionDays int) error {
	_, err := s.db.Exec(ctx, `DELETE FROM check_results WHERE created_at < now() - $1 * interval '1 day'`, retentionDays)
	return err
}

func (s *Store) PruneCheckResultsByModule(ctx context.Context, fallbackDays int) error {
	_, err := s.db.Exec(ctx, `
		DELETE FROM check_results cr
		WHERE cr.created_at < now() - COALESCE(
			(SELECT pm.retention_days FROM project_module pm WHERE pm.project_id = cr.project_id AND pm.module = 'uptime'),
			$1
		) * interval '1 day'`, fallbackDays)
	return err
}

// PruneCompletedJobs is the global retention sweep. Commit each batch
// independently so a large backlog never holds all affected rows at once.
func (s *Store) PruneCompletedJobs(ctx context.Context) error {
	const batchSize = 1000
	for {
		tag, err := s.db.Exec(ctx, `
			WITH expired AS (
				SELECT id FROM jobs
				WHERE completed_at < now() - interval '7 days'
				AND (last_error IS NULL OR completed_at < now() - interval '30 days')
				ORDER BY completed_at LIMIT $1 FOR UPDATE SKIP LOCKED
			)
			DELETE FROM jobs j USING expired WHERE j.id = expired.id`, batchSize)
		if err != nil || tag.RowsAffected() < batchSize {
			return err
		}
	}
}

func (s *Store) EventExists(ctx context.Context, typ, subjectType, subjectID string) (bool, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return false, err
	}
	var exists bool
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM events WHERE type = $1 AND subject_type = $2 AND subject_id = $3 AND workspace_id = $4)`, typ, subjectType, subjectID, workspaceID).Scan(&exists)
	return exists, err
}

func (s *Store) UnnotifiedDomainChanges(ctx context.Context, domainID string) ([]DomainChange, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, domain_id, section, path, prior_value, next_value, first_seen_at, confirmed_at, notified_at
		FROM domain_changes WHERE domain_id = $1 AND project_id = $2 AND notified_at IS NULL ORDER BY confirmed_at, id`, domainID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DomainChange{}
	for rows.Next() {
		var c DomainChange
		if err := rows.Scan(&c.ID, &c.DomainID, &c.Section, &c.Path, &c.PriorValue, &c.NextValue, &c.FirstSeenAt, &c.ConfirmedAt, &c.NotifiedAt); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) MarkDomainChangesNotified(ctx context.Context, ids []int64) error {
	if len(ids) == 0 {
		return nil
	}
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE domain_changes SET notified_at = now() WHERE id = ANY($1) AND project_id = $2`, ids, projectID)
	return err
}

func (s *Store) PostponeDueNotifications(ctx context.Context, delay time.Duration) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE notifications SET next_attempt_at = now() + $1::interval WHERE status = 'queued' AND next_attempt_at <= now() AND workspace_id = $2`, delay.String(), workspaceID)
	return err
}

func (s *Store) MonitorByPushToken(ctx context.Context, token string) (Monitor, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Monitor{}, err
	}
	return scanMonitor(s.db.QueryRow(ctx, `SELECT `+monitorColumns+` FROM monitors WHERE type = 'push' AND config->>'pushToken' = $1 AND project_id = $2`, token, projectID))
}

// RecentChange is one confirmed domain change with its domain attached for
// overview and notification rendering.
type RecentChange struct {
	DomainChange
	DomainName string
}

func (s *Store) ListRecentChanges(ctx context.Context, limit int) ([]RecentChange, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 100 {
		limit = 30
	}
	rows, err := s.db.Query(ctx, `
		SELECT c.id, c.domain_id, c.section, c.path, c.prior_value, c.next_value, c.first_seen_at, c.confirmed_at, d.name
		FROM domain_changes c JOIN domains d ON d.id = c.domain_id
		WHERE d.archived_at IS NULL AND c.project_id = $2 AND d.project_id = $2
		ORDER BY c.confirmed_at DESC LIMIT $1`, limit, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []RecentChange{}
	for rows.Next() {
		var c RecentChange
		if err := rows.Scan(&c.ID, &c.DomainID, &c.Section, &c.Path, &c.PriorValue, &c.NextValue, &c.FirstSeenAt, &c.ConfirmedAt, &c.DomainName); err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

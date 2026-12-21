package store

import (
	"context"
	"time"
)

// Metrics is the count snapshot behind GET /metrics.
type Metrics struct {
	Domains              int
	DomainsArchived      int
	MonitorsUp           int
	MonitorsDown         int
	MonitorsDegraded     int
	MonitorsPaused       int
	IncidentsOpen        int
	JobsPending          int
	JobsFailed           int
	NotificationsPending int
	Checks24h            int
	Users                int
}

func (s *Store) Metrics(ctx context.Context) (Metrics, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Metrics{}, err
	}
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return Metrics{}, err
	}
	var m Metrics
	queries := []struct {
		dst  *int
		sql  string
		args []any
	}{
		{&m.Domains, `SELECT count(*) FROM domains WHERE archived_at IS NULL AND project_id = $1`, []any{projectID}},
		{&m.DomainsArchived, `SELECT count(*) FROM domains WHERE archived_at IS NOT NULL AND project_id = $1`, []any{projectID}},
		{&m.MonitorsUp, `SELECT count(*) FROM monitors WHERE status = 'up' AND paused_at IS NULL AND project_id = $1`, []any{projectID}},
		{&m.MonitorsDown, `SELECT count(*) FROM monitors WHERE status = 'down' AND project_id = $1`, []any{projectID}},
		{&m.MonitorsDegraded, `SELECT count(*) FROM monitors WHERE status = 'degraded' AND project_id = $1`, []any{projectID}},
		{&m.MonitorsPaused, `SELECT count(*) FROM monitors WHERE paused_at IS NOT NULL AND project_id = $1`, []any{projectID}},
		{&m.IncidentsOpen, `SELECT count(*) FROM incidents WHERE state = 'open' AND project_id = $1`, []any{projectID}},
		{&m.JobsPending, `SELECT count(*) FROM jobs WHERE completed_at IS NULL AND locked_at IS NULL AND workspace_id = $1`, []any{workspaceID}},
		{&m.JobsFailed, `SELECT count(*) FROM jobs WHERE completed_at IS NOT NULL AND last_error IS NOT NULL AND workspace_id = $1`, []any{workspaceID}},
		{&m.NotificationsPending, `SELECT count(*) FROM notifications WHERE status = 'queued' AND workspace_id = $1`, []any{workspaceID}},
		{&m.Users, `SELECT count(*) FROM workspace_member WHERE workspace_id = $1`, []any{workspaceID}},
	}
	for _, q := range queries {
		if err := s.db.QueryRow(ctx, q.sql, q.args...).Scan(q.dst); err != nil {
			return m, err
		}
	}
	err = s.db.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE created_at > $1 AND project_id = $2`, time.Now().Add(-24*time.Hour), projectID).Scan(&m.Checks24h)
	return m, err
}

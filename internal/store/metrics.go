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
	var m Metrics
	queries := []struct {
		dst *int
		sql string
	}{
		{&m.Domains, `SELECT count(*) FROM domains WHERE archived_at IS NULL`},
		{&m.DomainsArchived, `SELECT count(*) FROM domains WHERE archived_at IS NOT NULL`},
		{&m.MonitorsUp, `SELECT count(*) FROM monitors WHERE status = 'up' AND paused_at IS NULL`},
		{&m.MonitorsDown, `SELECT count(*) FROM monitors WHERE status = 'down'`},
		{&m.MonitorsDegraded, `SELECT count(*) FROM monitors WHERE status = 'degraded'`},
		{&m.MonitorsPaused, `SELECT count(*) FROM monitors WHERE paused_at IS NOT NULL`},
		{&m.IncidentsOpen, `SELECT count(*) FROM incidents WHERE state = 'open'`},
		{&m.JobsPending, `SELECT count(*) FROM jobs WHERE completed_at IS NULL AND locked_at IS NULL`},
		{&m.JobsFailed, `SELECT count(*) FROM jobs WHERE completed_at IS NULL AND locked_at IS NOT NULL AND attempts >= max_attempts`},
		{&m.NotificationsPending, `SELECT count(*) FROM notifications WHERE status = 'queued'`},
		{&m.Users, `SELECT count(*) FROM users`},
	}
	for _, q := range queries {
		if err := s.db.QueryRow(ctx, q.sql).Scan(q.dst); err != nil {
			return m, err
		}
	}
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM check_results WHERE created_at > $1`, time.Now().Add(-24*time.Hour)).Scan(&m.Checks24h)
	return m, err
}

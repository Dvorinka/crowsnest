package jobs

import (
	"context"
	"errors"
	"log/slog"
	"math/rand"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// Scheduler turns per-entity next_run_at columns into queue jobs. It uses the
// same queue for domain intelligence and uptime checks, so workers stay
// stateless and horizontally scalable.
type Scheduler struct {
	log          *slog.Logger
	db           *pgxpool.Pool
	queue        *Queue
	interval     time.Duration
	probeEnqueue func(m store.Monitor) error
	// InboxIMAP enables the optional inbound email poll job when
	// CROWSNEST_INBOX_IMAP_URL is configured.
	InboxIMAP bool
}

func NewScheduler(log *slog.Logger, db *pgxpool.Pool, queue *Queue, probeEnqueue ...func(m store.Monitor) error) *Scheduler {
	s := &Scheduler{log: log, db: db, queue: queue, interval: 5 * time.Second}
	if len(probeEnqueue) > 0 {
		s.probeEnqueue = probeEnqueue[0]
	}
	return s
}

func (s *Scheduler) Run(ctx context.Context) {
	s.log.Info("scheduler started")
	tick := time.NewTicker(s.interval)
	defer tick.Stop()
	for {
		s.scan(ctx)
		select {
		case <-ctx.Done():
			s.log.Info("scheduler stopped")
			return
		case <-tick.C:
		}
	}
}

func (s *Scheduler) scan(ctx context.Context) {
	if err := s.enqueueWorkspaceJobs(ctx); err != nil {
		s.log.Error("schedule workspace jobs", "error", err)
	}
	s.enqueueRetentionIfDue(ctx)
	s.enqueueCloudflareSyncIfDue(ctx)
	s.enqueueStatusPageMaintenance(ctx)
	s.enqueueInboxJobs(ctx)
	s.enqueueInboxIMAP(ctx)
	s.markSilentHostsDown(ctx)
	if err := s.scanMonitors(ctx); err != nil {
		s.log.Error("scan monitors", "error", err)
	}
	if err := s.scanDomains(ctx); err != nil {
		s.log.Error("scan domains", "error", err)
	}
}

// The five-second timer checks for actual work under a short advisory lock.
// Idle checks update a bounded heartbeat, never a queue row. Active checks
// retain the same retry, deduplication and ownership as immediate triggers.
func (s *Scheduler) enqueueWorkspaceJobs(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `
		WITH leader AS MATERIALIZED (
			SELECT pg_try_advisory_xact_lock(hashtextextended('crowsnest.workspace-timers', 0)) AS acquired
		), checks AS MATERIALIZED (
			SELECT w.id AS workspace_id, timer.kind, timer.due
			FROM leader JOIN workspace w ON leader.acquired
			CROSS JOIN LATERAL (VALUES
				('notify.drain', EXISTS (
					SELECT 1 FROM notifications n WHERE n.workspace_id = w.id
					AND n.status = 'queued' AND n.next_attempt_at <= now())),
				('escalation.check', EXISTS (
					SELECT 1 FROM incidents i JOIN project p ON p.id = i.project_id
					WHERE p.workspace_id = w.id AND i.state = 'open' AND (
						(i.escalated_at IS NULL AND EXISTS (
							SELECT 1 FROM notification_rules r WHERE r.workspace_id = w.id
							AND r.enabled AND r.escalation_minutes > 0
							AND i.started_at + r.escalation_minutes * interval '1 minute' <= now()))
						OR (i.acknowledged_at IS NULL AND EXISTS (
							SELECT 1 FROM escalation_policies ep JOIN escalation_steps step ON step.policy_id = ep.id
							CROSS JOIN generate_series(0, greatest(ep.repeat_count - 1, 0)) AS round_number
							WHERE ep.project_id = i.project_id AND ep.workspace_id = w.id
							AND NOT EXISTS (
								SELECT 1 FROM incident_escalations fired
								WHERE fired.incident_id = i.id AND fired.policy_id = ep.id
								AND fired.step_order = step.step_order AND fired.repeat_index = round_number)))
					))),
				('alerting.evaluate', EXISTS (
					SELECT 1 FROM alert_rules a JOIN project p ON p.id = a.project_id
					WHERE a.workspace_id = w.id AND p.workspace_id = w.id AND a.enabled))
			) AS timer(kind, due)
		), pulse AS (
			INSERT INTO workspace_job_heartbeats AS hb (workspace_id, kind, last_success_at)
			SELECT c.workspace_id, c.kind, CASE WHEN NOT c.due THEN now() END FROM checks c
			LEFT JOIN workspace_job_heartbeats old USING (workspace_id, kind)
			WHERE old.workspace_id IS NULL OR (NOT c.due AND
				(old.last_success_at IS NULL OR old.last_success_at < now() - interval '30 seconds'))
			ON CONFLICT (workspace_id, kind) DO UPDATE SET last_success_at = excluded.last_success_at
			WHERE excluded.last_success_at IS NOT NULL
			AND (hb.last_success_at IS NULL OR hb.last_success_at < now() - interval '30 seconds')
		)
		SELECT workspace_id, kind FROM checks WHERE due ORDER BY workspace_id, kind`)
	if err != nil {
		return err
	}
	type due struct{ WorkspaceID, Kind string }
	list, err := pgx.CollectRows(rows, pgx.RowToStructByPos[due])
	if err != nil {
		return err
	}
	var failures []error
	for _, item := range list {
		payload := map[string]string{"workspace_id": item.WorkspaceID}
		if err := s.queue.EnqueueForWorkspace(ctx, item.WorkspaceID, item.Kind, payload, time.Now(), 3); err != nil {
			failures = append(failures, err)
		}
	}
	return errors.Join(failures...)
}

func (s *Scheduler) scanMonitors(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `
		SELECT m.id, m.interval_seconds, coalesce(m.region, ''), m.project_id, p.workspace_id
		FROM monitors m JOIN project p ON p.id = m.project_id
		WHERE m.paused_at IS NULL AND m.next_run_at <= now()`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type due struct {
		id          string
		interval    int
		region      string
		projectID   string
		workspaceID string
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.interval, &d.region, &d.projectID, &d.workspaceID); err != nil {
			return err
		}
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range list {
		if d.region != "" {
			if s.probeEnqueue == nil {
				continue
			}
			scoped := store.New(s.db).ForProject(d.projectID).ForWorkspace(d.workspaceID)
			m, err := scoped.MonitorByID(ctx, d.id)
			if err != nil || s.probeEnqueue(m) != nil {
				continue
			}
		} else if err := s.queue.EnqueueForWorkspace(ctx, d.workspaceID, "monitor.check", map[string]any{
			"monitor_id": d.id, "project_id": d.projectID,
		}, time.Now(), 3); err != nil {
			return err
		}
		if _, err := s.db.Exec(ctx, `UPDATE monitors SET next_run_at = now() + $2 * interval '1 second' WHERE id = $1 AND project_id = $3`, d.id, jitterSeconds(d.interval), d.projectID); err != nil {
			return err
		}
	}
	return nil
}

func (s *Scheduler) markSilentHostsDown(ctx context.Context) {
	changed, err := store.New(s.db).MarkSilentHostsDown(ctx)
	if err != nil {
		s.log.Error("mark silent hosts down", "error", err)
		return
	}
	if changed > 0 {
		s.log.Info("marked silent hosts down", "count", changed)
	}
}

func (s *Scheduler) enqueueRetentionIfDue(ctx context.Context) {
	var last *time.Time
	if err := s.db.QueryRow(ctx, `SELECT max(completed_at) FROM jobs WHERE kind = 'retention.sweep' AND last_error IS NULL`).Scan(&last); err != nil {
		s.log.Error("read retention schedule", "error", err)
		return
	}
	if last != nil && time.Since(*last) < 24*time.Hour {
		return
	}
	_ = s.queue.Enqueue(ctx, "retention.sweep", map[string]any{}, time.Now(), 2)
}

// enqueueStatusPageMaintenance schedules one status-page subscriber email job
// per maintenance occurrence start and end. Finished jobs are checked so an
// idle install never re-enqueues the same event.
func (s *Scheduler) enqueueStatusPageMaintenance(ctx context.Context) {
	now := time.Now().UTC()
	rows, err := s.db.Query(ctx, `
		SELECT w.id, w.project_id, p.workspace_id, w.starts_at, w.ends_at, w.rrule
		FROM maintenance_windows w JOIN project p ON p.id = w.project_id
		WHERE w.active AND w.ends_at > now() - interval '24 hours' AND w.starts_at <= now()`)
	if err != nil {
		s.log.Error("list maintenance windows for status page notifications", "error", err)
		return
	}
	type windowRow struct {
		id, projectID, workspaceID string
		startsAt, endsAt           time.Time
		rrule                      *string
	}
	var list []windowRow
	for rows.Next() {
		var w windowRow
		if err := rows.Scan(&w.id, &w.projectID, &w.workspaceID, &w.startsAt, &w.endsAt, &w.rrule); err != nil {
			s.log.Error("scan maintenance window", "error", err)
			rows.Close()
			return
		}
		list = append(list, w)
	}
	if err := rows.Err(); err != nil {
		s.log.Error("iterate maintenance windows", "error", err)
		rows.Close()
		return
	}
	rows.Close()
	from := now.Add(-24 * time.Hour)
	for _, w := range list {
		model := store.MaintenanceWindow{StartsAt: w.startsAt, EndsAt: w.endsAt, RRule: w.rrule}
		for _, occ := range model.Occurrences(from, now) {
			for _, event := range []struct {
				name string
				at   time.Time
			}{{"start", occ.Start}, {"end", occ.End}} {
				if event.at.After(now) || event.at.Before(from) {
					continue
				}
				occISO := occ.Start.UTC().Format(time.RFC3339Nano)
				var exists bool
				if err := s.db.QueryRow(ctx, `
					SELECT EXISTS (
						SELECT 1 FROM jobs
						WHERE kind = 'statuspage.maintenance'
						  AND payload->>'window_id' = $1
						  AND payload->>'event' = $2
						  AND payload->>'occurrence_start' = $3
					)`, w.id, event.name, occISO).Scan(&exists); err != nil {
					s.log.Error("check status page maintenance job", "error", err)
					continue
				}
				if exists {
					continue
				}
				_ = s.queue.EnqueueForWorkspace(ctx, w.workspaceID, "statuspage.maintenance", map[string]any{
					"workspace_id":     w.workspaceID,
					"project_id":       w.projectID,
					"window_id":        w.id,
					"event":            event.name,
					"occurrence_start": occ.Start.UTC().Format(time.RFC3339Nano),
					"occurrence_end":   occ.End.UTC().Format(time.RFC3339Nano),
				}, time.Now(), 3)
			}
		}
	}
}

// enqueueCloudflareSyncIfDue schedules a DNS sync job for every project with a
// stored Cloudflare token and tracked zones, at most once per six hours.
func (s *Scheduler) enqueueCloudflareSyncIfDue(ctx context.Context) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.workspace_id FROM project p
		JOIN cloudflare_credentials c ON c.project_id = p.id
		WHERE EXISTS (SELECT 1 FROM cloudflare_zones z WHERE z.project_id = p.id AND z.tracked = true)`)
	if err != nil {
		s.log.Error("list cloudflare projects", "error", err)
		return
	}
	defer rows.Close()
	type cfProject struct{ projectID, workspaceID string }
	var projects []cfProject
	for rows.Next() {
		var p cfProject
		if err := rows.Scan(&p.projectID, &p.workspaceID); err != nil {
			s.log.Error("scan cloudflare project", "error", err)
			return
		}
		projects = append(projects, p)
	}
	if err := rows.Err(); err != nil {
		s.log.Error("iterate cloudflare projects", "error", err)
		return
	}
	rows.Close()
	for _, p := range projects {
		var recent bool
		if err := s.db.QueryRow(ctx, `
			SELECT EXISTS (
				SELECT 1 FROM jobs
				WHERE kind = 'cloudflare.sync' AND payload->>'project_id' = $1
				  AND ((completed_at IS NOT NULL AND completed_at > now() - interval '6 hours')
				       OR (completed_at IS NULL AND locked_at IS NOT NULL))
			)`, p.projectID).Scan(&recent); err != nil {
			s.log.Error("check cloudflare sync cadence", "error", err)
			continue
		}
		if recent {
			continue
		}
		_ = s.queue.EnqueueForWorkspace(ctx, p.workspaceID, "cloudflare.sync", map[string]any{
			"workspace_id": p.workspaceID, "project_id": p.projectID,
		}, time.Now(), 3)
	}
}

// jitterSeconds spreads checks by up to ten percent so fleets of monitors
// created together do not stampede DNS, TLS endpoints or the database.
func jitterSeconds(seconds int) int {
	if seconds <= 1 {
		return seconds
	}
	spread := seconds / 10
	if spread < 1 {
		spread = 1
	}
	return seconds + rand.Intn(spread+1)
}

var domainCadence = map[string]time.Duration{
	"registration": 24 * time.Hour,
	"dns":          6 * time.Hour,
	"tls":          6 * time.Hour,
	"hosting":      24 * time.Hour,
	"headers":      24 * time.Hour,
	"seo":          24 * time.Hour,
}

// enqueueInboxJobs schedules periodic inbox watch, outbox retry and automatic
// closing-reply jobs per project where the inbox module is enabled. Identical
// unfinished payloads are deduplicated by the queue and recent completions are
// skipped so the scan cadence does not churn jobs.
func (s *Scheduler) enqueueInboxJobs(ctx context.Context) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.workspace_id FROM project p
		JOIN project_module pm ON pm.project_id = p.id AND pm.module = 'inbox' AND pm.enabled = true
		WHERE EXISTS (SELECT 1 FROM conversations c WHERE c.project_id = p.id AND c.status <> 'resolved')
		   OR EXISTS (SELECT 1 FROM inbox_outbox o WHERE o.project_id = p.id
		              AND o.status IN ('pending', 'failed') AND o.attempts < 5)`)
	if err != nil {
		s.log.Error("list inbox projects", "error", err)
		return
	}
	type inboxProject struct{ projectID, workspaceID string }
	var projects []inboxProject
	for rows.Next() {
		var p inboxProject
		if err := rows.Scan(&p.projectID, &p.workspaceID); err != nil {
			rows.Close()
			s.log.Error("scan inbox project", "error", err)
			return
		}
		projects = append(projects, p)
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		s.log.Error("iterate inbox projects", "error", err)
		return
	}
	for _, p := range projects {
		for _, spec := range []struct {
			kind     string
			interval time.Duration
		}{
			{"inbox.watch", 15 * time.Second},
			{"inbox.outbox.retry", 10 * time.Second},
			{"inbox.autoreply", 20 * time.Second},
		} {
			var recent bool
			if err := s.db.QueryRow(ctx, `
				SELECT EXISTS (
					SELECT 1 FROM jobs
					WHERE kind = $1 AND payload->>'project_id' = $2
					  AND ((completed_at IS NOT NULL AND completed_at > now() - $3::interval)
					       OR (completed_at IS NULL AND locked_at IS NOT NULL))
				)`, spec.kind, p.projectID, spec.interval.String()).Scan(&recent); err != nil {
				s.log.Error("check inbox job cadence", "kind", spec.kind, "error", err)
				continue
			}
			if recent {
				continue
			}
			_ = s.queue.EnqueueForWorkspace(ctx, p.workspaceID, spec.kind, map[string]any{
				"workspace_id": p.workspaceID, "project_id": p.projectID,
			}, time.Now(), 3)
		}
	}
}

func (s *Scheduler) enqueueInboxIMAP(ctx context.Context) {
	if !s.InboxIMAP {
		return
	}
	var recent bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM jobs WHERE kind = 'inbox.imap.poll'
			  AND ((completed_at IS NOT NULL AND completed_at > now() - interval '30 seconds')
			       OR (completed_at IS NULL AND locked_at IS NOT NULL))
		)`).Scan(&recent); err != nil {
		s.log.Error("check inbox imap cadence", "error", err)
		return
	}
	if recent {
		return
	}
	_ = s.queue.EnqueueForWorkspace(ctx, store.DefaultWorkspaceID, "inbox.imap.poll", map[string]any{
		"workspace_id": store.DefaultWorkspaceID,
	}, time.Now(), 3)
}

func (s *Scheduler) scanDomains(ctx context.Context) error {
	var recheckSeconds int
	if err := s.db.QueryRow(ctx, `SELECT domain_recheck_seconds FROM settings WHERE id = 1`).Scan(&recheckSeconds); err != nil {
		return err
	}
	cadence := make(map[string]time.Duration, len(domainCadence))
	for section, interval := range domainCadence {
		cadence[section] = interval
		if recheck := time.Duration(recheckSeconds) * time.Second; recheck > 0 && recheck < interval {
			cadence[section] = recheck
		}
	}
	rows, err := s.db.Query(ctx, `
		SELECT d.id, d.project_id, p.workspace_id,
		       d.next_registration_at <= now(),
		       d.next_dns_at <= now(),
		       d.next_tls_at <= now(),
		       d.next_hosting_at <= now(),
		       d.next_headers_at <= now(),
		       d.next_seo_at <= now()
		FROM domains d JOIN project p ON p.id = d.project_id
		WHERE d.archived_at IS NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type due struct {
		id          string
		projectID   string
		workspaceID string
		sections    []string
	}
	var list []due
	for rows.Next() {
		var d due
		var flags [6]bool
		if err := rows.Scan(&d.id, &d.projectID, &d.workspaceID, &flags[0], &flags[1], &flags[2], &flags[3], &flags[4], &flags[5]); err != nil {
			return err
		}
		sections := []string{"registration", "dns", "tls", "hosting", "headers", "seo"}
		for i, ok := range flags {
			if ok {
				d.sections = append(d.sections, sections[i])
			}
		}
		if len(d.sections) > 0 {
			list = append(list, d)
		}
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range list {
		for _, section := range d.sections {
			if err := s.queue.EnqueueForWorkspace(ctx, d.workspaceID, "domain.refresh", map[string]any{
				"domain_id": d.id, "section": section, "project_id": d.projectID,
			}, time.Now(), 4); err != nil {
				return err
			}
			col := "next_" + section + "_at"
			seconds := jitterSeconds(int(cadence[section].Seconds()))
			if _, err := s.db.Exec(ctx, `UPDATE domains SET `+col+` = now() + $2 * interval '1 second' WHERE id = $1 AND project_id = $3`, d.id, seconds, d.projectID); err != nil {
				return err
			}
		}
	}
	return nil
}

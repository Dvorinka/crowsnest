package jobs

import (
	"context"
	"log/slog"
	"math/rand"
	"time"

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
	// Operational jobs are self-renewing; enqueueing here also recovers them
	// after a terminal worker failure because identical unfinished work is
	// deduplicated by the queue.
	s.enqueueWorkspaceJobs(ctx)
	s.enqueueRetentionIfDue(ctx)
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

func (s *Scheduler) enqueueWorkspaceJobs(ctx context.Context) {
	rows, err := s.db.Query(ctx, `SELECT id FROM workspace ORDER BY id`)
	if err != nil {
		s.log.Error("list workspaces for operational jobs", "error", err)
		return
	}
	defer rows.Close()
	workspaceIDs := []string{}
	for rows.Next() {
		var workspaceID string
		if err := rows.Scan(&workspaceID); err != nil {
			s.log.Error("read workspace for operational jobs", "error", err)
			return
		}
		workspaceIDs = append(workspaceIDs, workspaceID)
	}
	if err := rows.Err(); err != nil {
		s.log.Error("list workspaces for operational jobs", "error", err)
		return
	}
	if len(workspaceIDs) == 0 {
		// Empty databases before setup have only the legacy default workspace.
		workspaceIDs = []string{store.DefaultWorkspaceID}
	}
	for _, workspaceID := range workspaceIDs {
		payload := map[string]any{"workspace_id": workspaceID}
		_ = s.queue.EnqueueForWorkspace(ctx, workspaceID, "notify.drain", payload, time.Now(), 3)
		_ = s.queue.EnqueueForWorkspace(ctx, workspaceID, "escalation.check", payload, time.Now(), 3)
		_ = s.queue.EnqueueForWorkspace(ctx, workspaceID, "alerting.evaluate", payload, time.Now(), 3)
	}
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
		JOIN project_module pm ON pm.project_id = p.id AND pm.module = 'inbox' AND pm.enabled = true`)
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

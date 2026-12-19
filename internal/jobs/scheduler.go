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
	probeEnqueue func(ctx context.Context, region string, m store.Monitor) error
}

func NewScheduler(log *slog.Logger, db *pgxpool.Pool, queue *Queue, probeEnqueue ...func(ctx context.Context, region string, m store.Monitor) error) *Scheduler {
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
	_ = s.queue.Enqueue(ctx, "notify.drain", map[string]any{}, time.Now(), 3)
	s.enqueueRetentionIfDue(ctx)
	if err := s.scanMonitors(ctx); err != nil {
		s.log.Error("scan monitors", "error", err)
	}
	if err := s.scanDomains(ctx); err != nil {
		s.log.Error("scan domains", "error", err)
	}
}

func (s *Scheduler) scanMonitors(ctx context.Context) error {
	rows, err := s.db.Query(ctx, `SELECT id, interval_seconds, region FROM monitors WHERE paused_at IS NULL AND next_run_at <= now()`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type due struct {
		id       string
		interval int
		region   string
	}
	var list []due
	for rows.Next() {
		var d due
		if err := rows.Scan(&d.id, &d.interval, &d.region); err != nil {
			return err
		}
		list = append(list, d)
	}
	if err := rows.Err(); err != nil {
		return err
	}
	for _, d := range list {
		// Try probe first for region-scoped monitors.
		if d.region != "" && s.probeEnqueue != nil {
			var m store.Monitor
			if err := s.db.QueryRow(ctx, `SELECT id, name, type, target, domain_id, status, interval_seconds, timeout_seconds, retries, config, region, min_regions, required_regions FROM monitors WHERE id = $1`, d.id).
				Scan(&m.ID, &m.Name, &m.Type, &m.Target, &m.DomainID, &m.Status, &m.IntervalSeconds, &m.TimeoutSeconds, &m.Retries, &m.Config, &m.Region, &m.MinRegions, &m.RequiredRegions); err == nil {
				if err := s.probeEnqueue(ctx, d.region, m); err == nil {
					if _, err := s.db.Exec(ctx, `UPDATE monitors SET next_run_at = now() + $2 * interval '1 second' WHERE id = $1`, d.id, jitterSeconds(d.interval)); err != nil {
						return err
					}
					continue
				}
				s.log.Warn("no probe for region, falling back to local worker", "region", d.region, "monitorId", d.id)
			}
		}
		if err := s.queue.Enqueue(ctx, "monitor.check", map[string]string{"monitor_id": d.id}, time.Now(), 3); err != nil {
			return err
		}
		if _, err := s.db.Exec(ctx, `UPDATE monitors SET next_run_at = now() + $2 * interval '1 second' WHERE id = $1`, d.id, jitterSeconds(d.interval)); err != nil {
			return err
		}
	}
	return nil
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
		SELECT id,
		       next_registration_at <= now(),
		       next_dns_at <= now(),
		       next_tls_at <= now(),
		       next_hosting_at <= now(),
		       next_headers_at <= now(),
		       next_seo_at <= now()
		FROM domains WHERE archived_at IS NULL`)
	if err != nil {
		return err
	}
	defer rows.Close()
	type due struct {
		id       string
		sections []string
	}
	var list []due
	for rows.Next() {
		var d due
		var flags [6]bool
		if err := rows.Scan(&d.id, &flags[0], &flags[1], &flags[2], &flags[3], &flags[4], &flags[5]); err != nil {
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
			if err := s.queue.Enqueue(ctx, "domain.refresh", map[string]string{"domain_id": d.id, "section": section}, time.Now(), 4); err != nil {
				return err
			}
			col := "next_" + section + "_at"
			seconds := jitterSeconds(int(cadence[section].Seconds()))
			if _, err := s.db.Exec(ctx, `UPDATE domains SET `+col+` = now() + $2 * interval '1 second' WHERE id = $1`, d.id, seconds); err != nil {
				return err
			}
		}
	}
	return nil
}

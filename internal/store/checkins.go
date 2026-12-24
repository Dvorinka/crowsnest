package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// SentryCheckInInput maps one terminal Sentry cron check-in onto an existing
// push monitor heartbeat. Status must be "up" or "down"; in-progress check-ins
// are intentionally ignored by the drainer.
type SentryCheckInInput struct {
	MonitorSlug     string
	CheckInID       string
	Status          string
	LatencyMS       *int
	Error           *string
	Details         json.RawMessage
	OccurredAt      time.Time
	IntervalSeconds int
}

// SentryCheckInOutcome reports the push monitor touched by a check-in and
// whether the check-in ID had already been recorded.
type SentryCheckInOutcome struct {
	Monitor   Monitor
	ResultID  int64
	Duplicate bool
}

// RecordSentryCheckIn creates or reuses the project's Sentry push monitor for
// a monitor slug, records one deduplicated check result, updates the monitor
// status/rollup and opens or resolves its incident transactionally.
func (s *Store) RecordSentryCheckIn(ctx context.Context, in SentryCheckInInput) (SentryCheckInOutcome, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return SentryCheckInOutcome{}, err
	}
	in.MonitorSlug = strings.TrimSpace(in.MonitorSlug)
	in.CheckInID = strings.TrimSpace(in.CheckInID)
	if in.MonitorSlug == "" || len(in.MonitorSlug) > 240 || in.CheckInID == "" || len(in.CheckInID) > 200 {
		return SentryCheckInOutcome{}, ErrInvalid
	}
	if in.Status != "up" && in.Status != "down" {
		return SentryCheckInOutcome{}, ErrInvalid
	}
	if in.OccurredAt.IsZero() {
		in.OccurredAt = time.Now().UTC()
	}
	if len(in.Details) == 0 || !json.Valid(in.Details) {
		in.Details = json.RawMessage(`{}`)
	}
	if in.IntervalSeconds > 0 {
		if in.IntervalSeconds < 5 {
			in.IntervalSeconds = 5
		}
		if in.IntervalSeconds > 7*24*60*60 {
			in.IntervalSeconds = 7 * 24 * 60 * 60
		}
	}

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return SentryCheckInOutcome{}, err
	}
	defer tx.Rollback(ctx)

	// monitors has a global (source, source_id) unique index, so include the
	// project id in the source id to keep slugs isolated across projects.
	monitorSourceID := projectID + ":" + in.MonitorSlug
	intervalSeconds := in.IntervalSeconds
	if intervalSeconds <= 0 {
		intervalSeconds = 300
	}
	mon, err := scanMonitor(tx.QueryRow(ctx,
		`SELECT `+monitorColumns+` FROM monitors WHERE project_id = $1 AND source = 'sentry' AND source_id = $2`,
		projectID, monitorSourceID))
	if errors.Is(err, ErrNotFound) {
		config, _ := json.Marshal(map[string]any{"pushToken": randomToken(16)})
		mon, err = scanMonitor(tx.QueryRow(ctx, `
			INSERT INTO monitors
				(id, name, type, target, status, interval_seconds, timeout_seconds, retries,
				 config, region, min_regions, required_regions, source, source_id, project_id)
			VALUES ($1, $2, 'push', $2, 'up', $3, 10, 0, $4::jsonb, '', 1, 1, 'sentry', $5, $6)
			ON CONFLICT (source, source_id) WHERE source <> '' AND source_id <> ''
			DO UPDATE SET updated_at = monitors.updated_at
			RETURNING `+monitorColumns,
			id.New("mon"), in.MonitorSlug, intervalSeconds, string(config), monitorSourceID, projectID))
	} else if err == nil && in.IntervalSeconds > 0 && mon.IntervalSeconds != intervalSeconds {
		// Adopt the Sentry monitor_config schedule on an existing push monitor.
		mon, err = scanMonitor(tx.QueryRow(ctx, `
			UPDATE monitors SET interval_seconds = $2, updated_at = now()
			WHERE id = $1 AND project_id = $3
			RETURNING `+monitorColumns, mon.ID, intervalSeconds, projectID))
	}
	if err != nil {
		return SentryCheckInOutcome{}, err
	}

	sourceID := projectID + ":" + in.CheckInID
	var result CheckResult
	result.MonitorID = mon.ID
	result.Status = in.Status
	result.LatencyMS = in.LatencyMS
	result.Error = in.Error
	result.Details = in.Details
	result.CreatedAt = in.OccurredAt.UTC()
	err = tx.QueryRow(ctx, `
		INSERT INTO check_results
			(monitor_id, status, latency_ms, error, details, probe_region, project_id, source, source_id, created_at)
		VALUES ($1, $2, $3, $4, $5::jsonb, '', $6, 'sentry', $7, $8)
		ON CONFLICT (source, source_id) WHERE source <> '' AND source_id <> ''
		DO NOTHING
		RETURNING id, created_at`,
		mon.ID, in.Status, in.LatencyMS, in.Error, string(in.Details), projectID, sourceID, in.OccurredAt.UTC()).
		Scan(&result.ID, &result.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		if err := tx.Commit(ctx); err != nil {
			return SentryCheckInOutcome{}, err
		}
		return SentryCheckInOutcome{Monitor: mon, Duplicate: true}, nil
	}
	if err != nil {
		return SentryCheckInOutcome{}, err
	}
	if err := addCheckRollup(ctx, tx, result, projectID); err != nil {
		return SentryCheckInOutcome{}, err
	}
	if _, err := tx.Exec(ctx, `
		UPDATE monitors SET status = $2, last_check_at = $3, updated_at = now()
		WHERE id = $1 AND project_id = $4`, mon.ID, in.Status, result.CreatedAt, projectID); err != nil {
		return SentryCheckInOutcome{}, err
	}
	mon.Status = in.Status
	mon.LastCheckAt = &result.CreatedAt

	if err := recordSentryCheckInIncident(ctx, tx, projectID, mon, in); err != nil {
		return SentryCheckInOutcome{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return SentryCheckInOutcome{}, err
	}
	return SentryCheckInOutcome{Monitor: mon, ResultID: result.ID}, nil
}

func recordSentryCheckInIncident(ctx context.Context, tx pgx.Tx, projectID string, mon Monitor, in SentryCheckInInput) error {
	var incidentID string
	err := tx.QueryRow(ctx, `
		SELECT id FROM incidents
		WHERE monitor_id = $1 AND project_id = $2 AND state = 'open'
		LIMIT 1`, mon.ID, projectID).Scan(&incidentID)
	if errors.Is(err, pgx.ErrNoRows) {
		incidentID = ""
	} else if err != nil {
		return err
	}
	if in.Status == "down" {
		text := "Sentry check-in reported an error."
		if in.Error != nil && strings.TrimSpace(*in.Error) != "" {
			text = strings.TrimSpace(*in.Error)
		}
		if incidentID != "" {
			_, err := tx.Exec(ctx, `
				INSERT INTO incident_events (incident_id, text, project_id)
				VALUES ($1, $2, $3)`, incidentID, "Still down. "+text, projectID)
			return err
		}
		incidentID = id.New("inc")
		if _, err := tx.Exec(ctx, `
			INSERT INTO incidents (id, monitor_id, title, state, started_at, project_id)
			VALUES ($1, $2, $3, 'open', $4, $5)`,
			incidentID, mon.ID, mon.Name+" is down", in.OccurredAt.UTC(), projectID); err != nil {
			return err
		}
		_, err := tx.Exec(ctx, `
			INSERT INTO incident_events (incident_id, text, project_id)
			VALUES ($1, $2, $3)`, incidentID, text, projectID)
		return err
	}
	if incidentID == "" {
		return nil
	}
	if _, err := tx.Exec(ctx, `
		UPDATE incidents SET state = 'resolved', resolved_at = now(), updated_at = now()
		WHERE id = $1 AND project_id = $2`, incidentID, projectID); err != nil {
		return err
	}
	_, err = tx.Exec(ctx, `
		INSERT INTO incident_events (incident_id, text, project_id)
		VALUES ($1, $2, $3)`, incidentID, "Sentry check-in recovered.", projectID)
	return err
}

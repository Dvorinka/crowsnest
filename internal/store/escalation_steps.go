package store

import (
	"context"
	"crypto/sha256"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/oncall"
)

// PolicyEscalationIncident is an open incident that has not been acknowledged,
// so escalation policy steps may still fire for it.
type PolicyEscalationIncident struct {
	ID        string
	ProjectID string
	MonitorID string
	Title     string
	StartedAt time.Time
}

// OpenUnacknowledgedIncidents lists open, unacknowledged incidents for every
// project in the workspace pinned to this store.
func (s *Store) OpenUnacknowledgedIncidents(ctx context.Context) ([]PolicyEscalationIncident, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT i.id, i.project_id, i.monitor_id, i.title, i.started_at
		FROM incidents i
		JOIN project p ON p.id = i.project_id AND p.workspace_id = $1
		WHERE i.state = 'open' AND i.acknowledged_at IS NULL
		ORDER BY i.project_id, i.started_at, i.id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []PolicyEscalationIncident{}
	for rows.Next() {
		var inc PolicyEscalationIncident
		if err := rows.Scan(&inc.ID, &inc.ProjectID, &inc.MonitorID, &inc.Title, &inc.StartedAt); err != nil {
			return nil, err
		}
		out = append(out, inc)
	}
	return out, rows.Err()
}

// FirstEscalationPolicy returns the project's deterministic escalation policy
// (first by created_at, then id) with steps ordered by step_order.
func (s *Store) FirstEscalationPolicy(ctx context.Context) (EscalationPolicy, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return EscalationPolicy{}, err
	}
	var p EscalationPolicy
	err = s.db.QueryRow(ctx, `
		SELECT id, project_id, name, repeat_count, created_at, updated_at
		FROM escalation_policies
		WHERE project_id = $1
		ORDER BY created_at ASC, id ASC
		LIMIT 1`, projectID).
		Scan(&p.ID, &p.ProjectID, &p.Name, &p.RepeatCount, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return EscalationPolicy{}, ErrNotFound
	}
	if err != nil {
		return EscalationPolicy{}, err
	}
	p.Steps = []EscalationStep{}
	rows, err := s.db.Query(ctx, `
		SELECT id, step_order, delay_minutes, target_type, target_id
		FROM escalation_steps
		WHERE policy_id = $1
		ORDER BY step_order ASC, id ASC`, p.ID)
	if err != nil {
		return EscalationPolicy{}, err
	}
	defer rows.Close()
	for rows.Next() {
		var st EscalationStep
		if err := rows.Scan(&st.ID, &st.StepOrder, &st.DelayMinutes, &st.TargetType, &st.TargetID); err != nil {
			return EscalationPolicy{}, err
		}
		p.Steps = append(p.Steps, st)
	}
	return p, rows.Err()
}

// ResolveOnCallSchedule resolves the primary on-call responder for a schedule
// in this project at the supplied instant.
func (s *Store) ResolveOnCallSchedule(ctx context.Context, scheduleID string, at time.Time) (oncall.Resolution, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return oncall.Resolution{}, err
	}
	var sched oncall.Schedule
	err = s.db.QueryRow(ctx, `
		SELECT id, name, timezone FROM oncall_schedules
		WHERE id = $1 AND project_id = $2`, scheduleID, projectID).
		Scan(&sched.ID, &sched.Name, &sched.Timezone)
	if errors.Is(err, pgx.ErrNoRows) {
		return oncall.Resolution{}, ErrNotFound
	}
	if err != nil {
		return oncall.Resolution{}, err
	}
	layers, err := s.listOnCallLayers(ctx, scheduleID)
	if err != nil {
		return oncall.Resolution{}, err
	}
	overrides, err := s.listOnCallOverrides(ctx, scheduleID)
	if err != nil {
		return oncall.Resolution{}, err
	}
	return oncall.Resolve(sched, layers, overrides, at), nil
}

// FiredEscalationStep identifies a unique policy firing.
type FiredEscalationStep struct {
	PolicyID    string
	StepOrder   int
	RepeatIndex int
}

// IncidentEscalationSteps returns the already-recorded firings for an incident.
func (s *Store) IncidentEscalationSteps(ctx context.Context, incidentID string) (map[FiredEscalationStep]bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT policy_id, step_order, repeat_index
		FROM incident_escalations
		WHERE incident_id = $1 AND project_id = $2`, incidentID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[FiredEscalationStep]bool{}
	for rows.Next() {
		var key FiredEscalationStep
		if err := rows.Scan(&key.PolicyID, &key.StepOrder, &key.RepeatIndex); err != nil {
			return nil, err
		}
		out[key] = true
	}
	return out, rows.Err()
}

// IncidentEscalationClaim records one fired escalation step against an
// already-issued ack token.
type IncidentEscalationClaim struct {
	IncidentID  string
	PolicyID    string
	StepID      string
	StepOrder   int
	RepeatIndex int
	Recipient   string
	RawToken    string
}

// ClaimIncidentEscalation inserts the firing row once. It returns false when
// the unique key already exists or the incident is no longer open and
// unacknowledged, so retries and concurrent workers cannot send duplicate pages.
func (s *Store) ClaimIncidentEscalation(ctx context.Context, in IncidentEscalationClaim) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return false, err
	}
	defer tx.Rollback(ctx)
	var incidentID string
	err = tx.QueryRow(ctx, `
		SELECT id FROM incidents
		WHERE id = $1 AND project_id = $2 AND state = 'open' AND acknowledged_at IS NULL
		FOR UPDATE`, in.IncidentID, projectID).Scan(&incidentID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(in.RawToken)))
	var tokenID string
	err = tx.QueryRow(ctx, `
		SELECT id FROM ack_tokens
		WHERE token_hash = $1 AND project_id = $2 AND incident_id = $3 AND used_at IS NULL`,
		sum[:], projectID, in.IncidentID).Scan(&tokenID)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, ErrNotFound
	}
	if err != nil {
		return false, err
	}
	tag, err := tx.Exec(ctx, `
		INSERT INTO incident_escalations
			(id, project_id, incident_id, policy_id, step_id, step_order, repeat_index, recipient, token_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		ON CONFLICT (incident_id, policy_id, step_order, repeat_index) DO NOTHING`,
		id.New("ies"), projectID, in.IncidentID, in.PolicyID, in.StepID, in.StepOrder, in.RepeatIndex,
		strings.TrimSpace(in.Recipient), tokenID)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		return false, nil
	}
	if err := tx.Commit(ctx); err != nil {
		return false, err
	}
	return true, nil
}

// DeleteUnusedAckToken removes a token created for a firing that was not
// claimed (already acknowledged, already fired, or target resolution failed).
func (s *Store) DeleteUnusedAckToken(ctx context.Context, rawToken string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawToken)))
	_, err = s.db.Exec(ctx, `
		DELETE FROM ack_tokens
		WHERE token_hash = $1 AND project_id = $2 AND used_at IS NULL`, sum[:], projectID)
	return err
}

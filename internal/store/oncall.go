package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/oncall"
)

type AlertSilence struct {
	ID          string            `json:"id"`
	ProjectID   string            `json:"projectId"`
	WorkspaceID string            `json:"-"`
	Name        string            `json:"name"`
	Matchers    map[string]string `json:"matchers"`
	Comment     string            `json:"comment"`
	StartsAt    time.Time         `json:"startsAt"`
	EndsAt      time.Time         `json:"endsAt"`
	CreatedBy   string            `json:"createdBy"`
	CreatedAt   time.Time         `json:"createdAt"`
	ExpiredAt   *time.Time        `json:"expiredAt,omitempty"`
}

func (s *Store) ListAlertSilences(ctx context.Context) ([]AlertSilence, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, project_id, name, matchers, comment, starts_at, ends_at, created_by, created_at, expired_at
		FROM alert_silences WHERE project_id = $1
		ORDER BY CASE WHEN expired_at IS NULL AND ends_at > now() THEN 0 ELSE 1 END, starts_at DESC
		LIMIT 200`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertSilence{}
	for rows.Next() {
		var it AlertSilence
		var raw []byte
		if err := rows.Scan(&it.ID, &it.ProjectID, &it.Name, &raw, &it.Comment, &it.StartsAt, &it.EndsAt, &it.CreatedBy, &it.CreatedAt, &it.ExpiredAt); err != nil {
			return nil, err
		}
		it.Matchers = map[string]string{}
		_ = json.Unmarshal(raw, &it.Matchers)
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Store) ActiveAlertSilences(ctx context.Context, at time.Time) ([]AlertSilence, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT id, project_id, name, matchers, comment, starts_at, ends_at, created_by, created_at, expired_at
		FROM alert_silences
		WHERE project_id = $1 AND expired_at IS NULL AND starts_at <= $2 AND ends_at > $2
		ORDER BY created_at DESC`, projectID, at)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertSilence{}
	for rows.Next() {
		var it AlertSilence
		var raw []byte
		if err := rows.Scan(&it.ID, &it.ProjectID, &it.Name, &raw, &it.Comment, &it.StartsAt, &it.EndsAt, &it.CreatedBy, &it.CreatedAt, &it.ExpiredAt); err != nil {
			return nil, err
		}
		it.Matchers = map[string]string{}
		_ = json.Unmarshal(raw, &it.Matchers)
		out = append(out, it)
	}
	return out, rows.Err()
}

func (s *Store) CreateAlertSilence(ctx context.Context, in AlertSilence) (AlertSilence, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return AlertSilence{}, err
	}
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return AlertSilence{}, err
	}
	if in.Matchers == nil {
		in.Matchers = map[string]string{}
	}
	raw, err := json.Marshal(in.Matchers)
	if err != nil {
		return AlertSilence{}, err
	}
	if in.ID == "" {
		in.ID = id.New("sil")
	}
	if in.StartsAt.IsZero() {
		in.StartsAt = time.Now().UTC()
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO alert_silences (id, project_id, workspace_id, name, matchers, comment, starts_at, ends_at, created_by)
		VALUES ($1, $2, $3, $4, $5::jsonb, $6, $7, $8, $9)
		RETURNING id, project_id, name, comment, starts_at, ends_at, created_by, created_at, expired_at`,
		in.ID, projectID, workspaceID, strings.TrimSpace(in.Name), string(raw), strings.TrimSpace(in.Comment), in.StartsAt, in.EndsAt, strings.TrimSpace(in.CreatedBy),
	).Scan(&in.ID, &in.ProjectID, &in.Name, &in.Comment, &in.StartsAt, &in.EndsAt, &in.CreatedBy, &in.CreatedAt, &in.ExpiredAt)
	return in, err
}

func (s *Store) ExpireAlertSilence(ctx context.Context, silenceID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE alert_silences SET expired_at = now() WHERE id = $1 AND project_id = $2 AND expired_at IS NULL`, silenceID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type OnCallScheduleRecord struct {
	ID          string            `json:"id"`
	ProjectID   string            `json:"projectId"`
	Name        string            `json:"name"`
	Timezone    string            `json:"timezone"`
	Description string            `json:"description"`
	Layers      []oncall.Layer    `json:"layers"`
	Overrides   []oncall.Override `json:"overrides"`
	CreatedAt   time.Time         `json:"createdAt"`
	UpdatedAt   time.Time         `json:"updatedAt"`
}

func (s *Store) ListOnCallSchedules(ctx context.Context) ([]OnCallScheduleRecord, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT s.id, s.project_id, s.name, s.timezone, s.description, s.created_at, s.updated_at,
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object(
					'id', l.id,
					'scheduleId', l.schedule_id,
					'name', l.name,
					'position', l.position,
					'rotationType', l.rotation_type,
					'shiftHours', l.shift_hours,
					'members', l.members,
					'startsAt', l.starts_at
				) ORDER BY l.position ASC, l.created_at ASC)
				FROM oncall_layers l WHERE l.schedule_id = s.id
			), '[]'::jsonb),
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object(
					'id', o.id,
					'scheduleId', o.schedule_id,
					'userName', o.user_name,
					'userEmail', o.user_email,
					'startsAt', o.starts_at,
					'endsAt', o.ends_at,
					'reason', o.reason,
					'createdAt', o.created_at
				) ORDER BY o.starts_at ASC)
				FROM oncall_overrides o
				WHERE o.schedule_id = s.id AND o.ends_at > now() - interval '7 days'
			), '[]'::jsonb)
		FROM oncall_schedules s
		WHERE s.project_id = $1
		ORDER BY s.created_at ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []OnCallScheduleRecord{}
	for rows.Next() {
		var r OnCallScheduleRecord
		var layersRaw, overridesRaw []byte
		if err := rows.Scan(&r.ID, &r.ProjectID, &r.Name, &r.Timezone, &r.Description, &r.CreatedAt, &r.UpdatedAt, &layersRaw, &overridesRaw); err != nil {
			return nil, err
		}
		r.Layers = []oncall.Layer{}
		r.Overrides = []oncall.Override{}
		if err := json.Unmarshal(layersRaw, &r.Layers); err != nil {
			return nil, err
		}
		if err := json.Unmarshal(overridesRaw, &r.Overrides); err != nil {
			return nil, err
		}
		if r.Layers == nil {
			r.Layers = []oncall.Layer{}
		}
		if r.Overrides == nil {
			r.Overrides = []oncall.Override{}
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) listOnCallLayers(ctx context.Context, scheduleID string) ([]oncall.Layer, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, schedule_id, name, position, rotation_type, shift_hours, members, starts_at
		FROM oncall_layers WHERE schedule_id = $1 ORDER BY position ASC, created_at ASC`, scheduleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []oncall.Layer{}
	for rows.Next() {
		var l oncall.Layer
		var raw []byte
		if err := rows.Scan(&l.ID, &l.ScheduleID, &l.Name, &l.Position, &l.RotationType, &l.ShiftHours, &raw, &l.StartsAt); err != nil {
			return nil, err
		}
		_ = json.Unmarshal(raw, &l.Members)
		out = append(out, l)
	}
	return out, rows.Err()
}

func (s *Store) listOnCallOverrides(ctx context.Context, scheduleID string) ([]oncall.Override, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, schedule_id, user_name, user_email, starts_at, ends_at, reason, created_at
		FROM oncall_overrides WHERE schedule_id = $1 AND ends_at > now() - interval '7 days'
		ORDER BY starts_at ASC`, scheduleID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []oncall.Override{}
	for rows.Next() {
		var o oncall.Override
		if err := rows.Scan(&o.ID, &o.ScheduleID, &o.UserName, &o.UserEmail, &o.StartsAt, &o.EndsAt, &o.Reason, &o.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, o)
	}
	return out, rows.Err()
}

func (s *Store) CreateOnCallSchedule(ctx context.Context, name, timezone, description string, layers []oncall.Layer) (OnCallScheduleRecord, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return OnCallScheduleRecord{}, err
	}
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return OnCallScheduleRecord{}, err
	}
	if strings.TrimSpace(timezone) == "" {
		timezone = "UTC"
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return OnCallScheduleRecord{}, err
	}
	defer tx.Rollback(ctx)
	rec := OnCallScheduleRecord{
		ID: id.New("sch"), ProjectID: projectID, Name: strings.TrimSpace(name),
		Timezone: strings.TrimSpace(timezone), Description: strings.TrimSpace(description),
		Layers: []oncall.Layer{}, Overrides: []oncall.Override{},
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO oncall_schedules (id, project_id, workspace_id, name, timezone, description)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at, updated_at`,
		rec.ID, projectID, workspaceID, rec.Name, rec.Timezone, rec.Description,
	).Scan(&rec.CreatedAt, &rec.UpdatedAt); err != nil {
		return OnCallScheduleRecord{}, err
	}
	for idx, l := range layers {
		l.ID = id.New("lyr")
		l.ScheduleID = rec.ID
		if l.Position == 0 {
			l.Position = idx
		}
		if l.RotationType == "" {
			l.RotationType = "weekly"
		}
		if l.StartsAt.IsZero() {
			l.StartsAt = time.Now().UTC().Truncate(time.Hour)
		}
		raw, _ := json.Marshal(l.Members)
		if _, err := tx.Exec(ctx, `
			INSERT INTO oncall_layers (id, schedule_id, name, position, rotation_type, shift_hours, members, starts_at)
			VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb, $8)`,
			l.ID, rec.ID, strings.TrimSpace(l.Name), l.Position, l.RotationType, l.ShiftHours, string(raw), l.StartsAt,
		); err != nil {
			return OnCallScheduleRecord{}, err
		}
		rec.Layers = append(rec.Layers, l)
	}
	if err := tx.Commit(ctx); err != nil {
		return OnCallScheduleRecord{}, err
	}
	return rec, nil
}

func (s *Store) DeleteOnCallSchedule(ctx context.Context, scheduleID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM oncall_schedules WHERE id = $1 AND project_id = $2`, scheduleID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateOnCallOverride(ctx context.Context, scheduleID string, ov oncall.Override) (oncall.Override, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return oncall.Override{}, err
	}
	var exists string
	if err := s.db.QueryRow(ctx, `SELECT id FROM oncall_schedules WHERE id = $1 AND project_id = $2`, scheduleID, projectID).Scan(&exists); err != nil {
		if errors.Is(err, pgx.ErrNoRows) {
			return oncall.Override{}, ErrNotFound
		}
		return oncall.Override{}, err
	}
	ov.ID = id.New("ovr")
	ov.ScheduleID = scheduleID
	err = s.db.QueryRow(ctx, `
		INSERT INTO oncall_overrides (id, schedule_id, user_name, user_email, starts_at, ends_at, reason)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at`,
		ov.ID, scheduleID, strings.TrimSpace(ov.UserName), strings.TrimSpace(ov.UserEmail), ov.StartsAt, ov.EndsAt, strings.TrimSpace(ov.Reason),
	).Scan(&ov.CreatedAt)
	return ov, err
}

func (s *Store) DeleteOnCallOverride(ctx context.Context, scheduleID, overrideID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		DELETE FROM oncall_overrides o
		USING oncall_schedules s
		WHERE o.schedule_id = s.id AND s.project_id = $1 AND o.schedule_id = $2 AND o.id = $3`,
		projectID, scheduleID, overrideID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

type EscalationStep struct {
	ID           string `json:"id"`
	StepOrder    int    `json:"stepOrder"`
	DelayMinutes int    `json:"delayMinutes"`
	TargetType   string `json:"targetType"`
	TargetID     string `json:"targetId"`
}

type EscalationPolicy struct {
	ID          string           `json:"id"`
	ProjectID   string           `json:"projectId"`
	Name        string           `json:"name"`
	RepeatCount int              `json:"repeatCount"`
	Steps       []EscalationStep `json:"steps"`
	CreatedAt   time.Time        `json:"createdAt"`
	UpdatedAt   time.Time        `json:"updatedAt"`
}

func (s *Store) ListEscalationPolicies(ctx context.Context) ([]EscalationPolicy, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.project_id, p.name, p.repeat_count, p.created_at, p.updated_at,
			COALESCE((
				SELECT jsonb_agg(jsonb_build_object(
					'id', st.id,
					'stepOrder', st.step_order,
					'delayMinutes', st.delay_minutes,
					'targetType', st.target_type,
					'targetId', st.target_id
				) ORDER BY st.step_order ASC)
				FROM escalation_steps st WHERE st.policy_id = p.id
			), '[]'::jsonb)
		FROM escalation_policies p
		WHERE p.project_id = $1
		ORDER BY p.created_at ASC`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []EscalationPolicy{}
	for rows.Next() {
		var p EscalationPolicy
		var stepsRaw []byte
		if err := rows.Scan(&p.ID, &p.ProjectID, &p.Name, &p.RepeatCount, &p.CreatedAt, &p.UpdatedAt, &stepsRaw); err != nil {
			return nil, err
		}
		p.Steps = []EscalationStep{}
		if err := json.Unmarshal(stepsRaw, &p.Steps); err != nil {
			return nil, err
		}
		if p.Steps == nil {
			p.Steps = []EscalationStep{}
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

func (s *Store) CreateEscalationPolicy(ctx context.Context, name string, repeatCount int, steps []EscalationStep) (EscalationPolicy, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return EscalationPolicy{}, err
	}
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return EscalationPolicy{}, err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return EscalationPolicy{}, err
	}
	defer tx.Rollback(ctx)
	pol := EscalationPolicy{
		ID: id.New("esc"), ProjectID: projectID, Name: strings.TrimSpace(name),
		RepeatCount: repeatCount, Steps: []EscalationStep{},
	}
	if err := tx.QueryRow(ctx, `
		INSERT INTO escalation_policies (id, project_id, workspace_id, name, repeat_count)
		VALUES ($1, $2, $3, $4, $5)
		RETURNING created_at, updated_at`,
		pol.ID, projectID, workspaceID, pol.Name, pol.RepeatCount,
	).Scan(&pol.CreatedAt, &pol.UpdatedAt); err != nil {
		return EscalationPolicy{}, err
	}
	for i, st := range steps {
		st.ID = id.New("est")
		if st.StepOrder == 0 {
			st.StepOrder = i + 1
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO escalation_steps (id, policy_id, step_order, delay_minutes, target_type, target_id)
			VALUES ($1, $2, $3, $4, $5, $6)`,
			st.ID, pol.ID, st.StepOrder, st.DelayMinutes, st.TargetType, strings.TrimSpace(st.TargetID),
		); err != nil {
			return EscalationPolicy{}, err
		}
		pol.Steps = append(pol.Steps, st)
	}
	if err := tx.Commit(ctx); err != nil {
		return EscalationPolicy{}, err
	}
	return pol, nil
}

func (s *Store) DeleteEscalationPolicy(ctx context.Context, policyID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM escalation_policies WHERE id = $1 AND project_id = $2`, policyID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CreateAckToken issues a single-use signed token for acknowledging an incident
// from email/chat without auto-triggering on link-scanning GET requests.
func (s *Store) CreateAckToken(ctx context.Context, incidentID, recipient string, ttl time.Duration) (string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return "", err
	}
	if ttl <= 0 {
		ttl = 24 * time.Hour
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return "", err
	}
	rawToken := "cnack_" + base64.RawURLEncoding.EncodeToString(buf)
	sum := sha256.Sum256([]byte(rawToken))
	tag, err := s.db.Exec(ctx, `
		INSERT INTO ack_tokens (id, project_id, incident_id, token_hash, recipient, expires_at)
		SELECT $1, i.project_id, i.id, $3, $4, $5
		FROM incidents i WHERE i.id = $2 AND i.project_id = $6`,
		id.New("ack"), incidentID, sum[:], strings.TrimSpace(recipient), time.Now().UTC().Add(ttl), projectID,
	)
	if err != nil {
		return "", err
	}
	if tag.RowsAffected() == 0 {
		return "", ErrNotFound
	}
	return rawToken, nil
}

type AckResult struct {
	IncidentID string
	ProjectID  string
	Recipient  string
}

// LookupAckToken reads an unused, unexpired token without consuming it (for GET confirmation pages).
func (s *Store) LookupAckToken(ctx context.Context, rawToken string) (AckResult, error) {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawToken)))
	var res AckResult
	err := s.db.QueryRow(ctx, `
		SELECT incident_id, project_id, recipient
		FROM ack_tokens
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()`, sum[:]).Scan(&res.IncidentID, &res.ProjectID, &res.Recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		return AckResult{}, ErrNotFound
	}
	return res, err
}

// ConsumeAckToken atomically marks a token used and records an acknowledgement timeline note.
func (s *Store) ConsumeAckToken(ctx context.Context, rawToken string) (AckResult, error) {
	sum := sha256.Sum256([]byte(strings.TrimSpace(rawToken)))
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return AckResult{}, err
	}
	defer tx.Rollback(ctx)
	var res AckResult
	err = tx.QueryRow(ctx, `
		UPDATE ack_tokens SET used_at = now()
		WHERE token_hash = $1 AND used_at IS NULL AND expires_at > now()
		RETURNING incident_id, project_id, recipient`, sum[:]).Scan(&res.IncidentID, &res.ProjectID, &res.Recipient)
	if errors.Is(err, pgx.ErrNoRows) {
		return AckResult{}, ErrNotFound
	}
	if err != nil {
		return AckResult{}, err
	}
	who := res.Recipient
	if who == "" {
		who = "responder"
	}
	if _, err := tx.Exec(ctx, `INSERT INTO incident_events (incident_id, text, project_id) VALUES ($1, $2, $3)`, res.IncidentID, "Acknowledged via signed link by "+who, res.ProjectID); err != nil {
		return AckResult{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE incidents SET escalated_at = coalesce(escalated_at, now()), acknowledged_at = coalesce(acknowledged_at, now()) WHERE id = $1 AND project_id = $2`, res.IncidentID, res.ProjectID); err != nil {
		return AckResult{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return AckResult{}, err
	}
	return res, nil
}

// AcknowledgeIncident records an acknowledgement timeline note and stops further escalations.
func (s *Store) AcknowledgeIncident(ctx context.Context, incidentID, actor string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	who := strings.TrimSpace(actor)
	if who == "" {
		who = "responder"
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `UPDATE incidents SET escalated_at = coalesce(escalated_at, now()), acknowledged_at = coalesce(acknowledged_at, now()) WHERE id = $1 AND project_id = $2`, incidentID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	if _, err := tx.Exec(ctx, `INSERT INTO incident_events (incident_id, text, project_id) VALUES ($1, $2, $3)`, incidentID, "Acknowledged by "+who, projectID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// ResolveIncidentByID resolves one open incident explicitly inside the caller's project.
func (s *Store) ResolveIncidentByID(ctx context.Context, incidentID, note string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer tx.Rollback(ctx)
	tag, err := tx.Exec(ctx, `
		UPDATE incidents SET state = 'resolved', resolved_at = now()
		WHERE id = $1 AND project_id = $2 AND state = 'open'`, incidentID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	text := strings.TrimSpace(note)
	if text == "" {
		text = "Resolved manually."
	}
	if _, err := tx.Exec(ctx, `INSERT INTO incident_events (incident_id, text, project_id) VALUES ($1, $2, $3)`, incidentID, text, projectID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// MonitorHostDown reports whether a monitor links via runs_on to a host entity
// whose corresponding host record in the same project is currently down.
func (s *Store) MonitorHostDown(ctx context.Context, monitorID string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	var down bool
	err = s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1
			FROM entity_links l
			JOIN entities e ON e.id = l.to_id AND e.project_id = l.project_id AND e.kind = 'host'
			JOIN hosts h ON h.project_id = l.project_id AND (h.id = replace(e.id, 'ent_host_', '') OR h.name = e.key)
			WHERE l.project_id = $1 AND l.from_id = $2 AND l.kind = 'runs_on' AND h.status = 'down'
		)`, projectID, "ent_mon_"+monitorID).Scan(&down)
	return down, err
}

func resolveOnCallUserIDTx(ctx context.Context, tx pgx.Tx, workspaceID, projectID string, at time.Time) (string, error) {
	srows, err := tx.Query(ctx, `
		SELECT id, name, timezone FROM oncall_schedules
		WHERE project_id = $1 ORDER BY created_at ASC`, projectID)
	if err != nil {
		return "", err
	}
	var schedules []oncall.Schedule
	for srows.Next() {
		var sc oncall.Schedule
		if err := srows.Scan(&sc.ID, &sc.Name, &sc.Timezone); err != nil {
			srows.Close()
			return "", err
		}
		schedules = append(schedules, sc)
	}
	srows.Close()
	if err := srows.Err(); err != nil {
		return "", err
	}
	for _, sc := range schedules {
		lrows, err := tx.Query(ctx, `
			SELECT id, schedule_id, name, position, rotation_type, shift_hours, members, starts_at
			FROM oncall_layers WHERE schedule_id = $1 ORDER BY position ASC, created_at ASC`, sc.ID)
		if err != nil {
			return "", err
		}
		var layers []oncall.Layer
		for lrows.Next() {
			var l oncall.Layer
			var raw []byte
			if err := lrows.Scan(&l.ID, &l.ScheduleID, &l.Name, &l.Position, &l.RotationType, &l.ShiftHours, &raw, &l.StartsAt); err != nil {
				lrows.Close()
				return "", err
			}
			_ = json.Unmarshal(raw, &l.Members)
			layers = append(layers, l)
		}
		lrows.Close()
		if err := lrows.Err(); err != nil {
			return "", err
		}
		orows, err := tx.Query(ctx, `
			SELECT id, schedule_id, user_name, user_email, starts_at, ends_at, reason, created_at
			FROM oncall_overrides WHERE schedule_id = $1 AND ends_at > $2
			ORDER BY starts_at ASC`, sc.ID, at)
		if err != nil {
			return "", err
		}
		var overrides []oncall.Override
		for orows.Next() {
			var ov oncall.Override
			if err := orows.Scan(&ov.ID, &ov.ScheduleID, &ov.UserName, &ov.UserEmail, &ov.StartsAt, &ov.EndsAt, &ov.Reason, &ov.CreatedAt); err != nil {
				orows.Close()
				return "", err
			}
			overrides = append(overrides, ov)
		}
		orows.Close()
		if err := orows.Err(); err != nil {
			return "", err
		}
		res := oncall.Resolve(sc, layers, overrides, at)
		if res.Primary == nil {
			continue
		}
		email := strings.TrimSpace(res.Primary.UserEmail)
		if email == "" {
			continue
		}
		var uid string
		err = tx.QueryRow(ctx, `
			SELECT u.id FROM users u JOIN workspace_member wm ON wm.user_id = u.id
			WHERE wm.workspace_id = $1 AND lower(u.email) = lower($2)
			LIMIT 1`, workspaceID, email).Scan(&uid)
		if err == nil && uid != "" {
			return uid, nil
		}
		if err != nil && !errors.Is(err, pgx.ErrNoRows) {
			return "", err
		}
	}
	return "", pgx.ErrNoRows
}

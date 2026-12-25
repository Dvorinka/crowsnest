package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/alerting"
	"github.com/Dvorinka/crowsnest/internal/id"
)

// AlertRule and Alert are owned by internal/alerting; aliases keep the store
// API in the same namespace as other store models without a package cycle.
type AlertRule = alerting.AlertRule
type Alert = alerting.Alert
type DomainExpiration = alerting.DomainExpiration

const alertRuleColumns = `id, project_id, workspace_id, name, kind, expr, condition, threshold,
	for_seconds, window_seconds, severity, enabled, channel_id, labels, annotations, state,
	pending_since, firing_since, last_eval_at, last_value, last_error, created_at, updated_at`

func scanAlertRule(row pgx.Row) (AlertRule, error) {
	var rawLabels, rawAnnotations []byte
	var r AlertRule
	err := row.Scan(
		&r.ID, &r.ProjectID, &r.WorkspaceID, &r.Name, &r.Kind, &r.Expr, &r.Condition,
		&r.Threshold, &r.ForSeconds, &r.WindowSeconds, &r.Severity, &r.Enabled,
		&r.ChannelID, &rawLabels, &rawAnnotations, &r.State, &r.PendingSince,
		&r.FiringSince, &r.LastEvalAt, &r.LastValue, &r.LastError, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return AlertRule{}, ErrNotFound
	}
	if err != nil {
		return AlertRule{}, err
	}
	r.Labels = map[string]any{}
	r.Annotations = map[string]any{}
	if len(rawLabels) > 0 {
		_ = json.Unmarshal(rawLabels, &r.Labels)
		if r.Labels == nil {
			r.Labels = map[string]any{}
		}
	}
	if len(rawAnnotations) > 0 {
		_ = json.Unmarshal(rawAnnotations, &r.Annotations)
		if r.Annotations == nil {
			r.Annotations = map[string]any{}
		}
	}
	return r, nil
}

func (s *Store) validateAlertRule(ctx context.Context, projectID string, r *AlertRule) error {
	if err := alerting.NormalizeRule(r); err != nil {
		return fmt.Errorf("%w: %v", ErrInvalid, err)
	}
	if err := s.checkChannelInProjectWorkspace(ctx, projectID, r.ChannelID); err != nil {
		return err
	}
	return nil
}

func marshalRuleMaps(r *AlertRule) (string, string, error) {
	if r.Labels == nil {
		r.Labels = map[string]any{}
	}
	if r.Annotations == nil {
		r.Annotations = map[string]any{}
	}
	labels, err := json.Marshal(r.Labels)
	if err != nil {
		return "", "", err
	}
	annotations, err := json.Marshal(r.Annotations)
	if err != nil {
		return "", "", err
	}
	return string(labels), string(annotations), nil
}

// ListAlertRules lists unified alert rules in the resolved project.
func (s *Store) ListAlertRules(ctx context.Context) ([]AlertRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+alertRuleColumns+` FROM alert_rules WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertRule{}
	for rows.Next() {
		r, err := scanAlertRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// ListEnabledAlertRulesForWorkspace returns enabled rules for one workspace so
// the worker can evaluate every project in that workspace on its cadence.
func (s *Store) ListEnabledAlertRulesForWorkspace(ctx context.Context, workspaceID string) ([]AlertRule, error) {
	if strings.TrimSpace(workspaceID) == "" {
		workspaceID = DefaultWorkspaceID
	}
	rows, err := s.db.Query(ctx, `SELECT `+alertRuleColumns+` FROM alert_rules WHERE workspace_id = $1 AND enabled = true ORDER BY project_id, name, id`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []AlertRule{}
	for rows.Next() {
		r, err := scanAlertRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// AlertRuleByID returns one rule only when it belongs to the resolved project.
func (s *Store) AlertRuleByID(ctx context.Context, ruleID string) (AlertRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return AlertRule{}, err
	}
	return scanAlertRule(s.db.QueryRow(ctx, `SELECT `+alertRuleColumns+` FROM alert_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID))
}

// CreateAlertRule validates defaults and channel workspace ownership, then
// inserts a new inactive rule.
func (s *Store) CreateAlertRule(ctx context.Context, r AlertRule) (AlertRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return AlertRule{}, err
	}
	if err := s.validateAlertRule(ctx, projectID, &r); err != nil {
		return AlertRule{}, err
	}
	workspaceID, err := s.workspaceOfProject(ctx, projectID)
	if err != nil {
		return AlertRule{}, err
	}
	rawLabels, rawAnnotations, err := marshalRuleMaps(&r)
	if err != nil {
		return AlertRule{}, err
	}
	r.ID = id.New("alr")
	r.ProjectID = projectID
	r.WorkspaceID = workspaceID
	r.State = alerting.StateInactive
	r.PendingSince = nil
	r.FiringSince = nil
	r.LastEvalAt = nil
	r.LastValue = nil
	r.LastError = ""
	err = s.db.QueryRow(ctx, `
		INSERT INTO alert_rules
			(id, project_id, workspace_id, name, kind, expr, condition, threshold, for_seconds, window_seconds,
			 severity, enabled, channel_id, labels, annotations, state, last_error)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9,$10,$11,$12,$13,$14::jsonb,$15::jsonb,'inactive','')
		RETURNING created_at, updated_at`,
		r.ID, r.ProjectID, r.WorkspaceID, r.Name, r.Kind, r.Expr, r.Condition, r.Threshold,
		r.ForSeconds, r.WindowSeconds, r.Severity, r.Enabled, r.ChannelID, rawLabels, rawAnnotations).
		Scan(&r.CreatedAt, &r.UpdatedAt)
	if isUniqueViolation(err) {
		return AlertRule{}, ErrExists
	}
	if err != nil {
		return AlertRule{}, err
	}
	return r, nil
}

func (s *Store) workspaceOfProject(ctx context.Context, projectID string) (string, error) {
	var workspaceID string
	err := s.db.QueryRow(ctx, `SELECT workspace_id FROM project WHERE id = $1`, projectID).Scan(&workspaceID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return workspaceID, err
}

// UpdateAlertRule replaces the editable fields of an existing rule while
// preserving runtime state and alert history. Callers preserving omitted
// patch fields fetch the rule first and pass the merged rule.
func (s *Store) UpdateAlertRule(ctx context.Context, ruleID string, in AlertRule) (AlertRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return AlertRule{}, err
	}
	if err := s.validateAlertRule(ctx, projectID, &in); err != nil {
		return AlertRule{}, err
	}
	rawLabels, rawAnnotations, err := marshalRuleMaps(&in)
	if err != nil {
		return AlertRule{}, err
	}
	r, err := scanAlertRule(s.db.QueryRow(ctx, `
		UPDATE alert_rules
		SET name = $3, kind = $4, expr = $5, condition = $6, threshold = $7,
			for_seconds = $8, window_seconds = $9, severity = $10, enabled = $11,
			channel_id = $12, labels = $13::jsonb, annotations = $14::jsonb, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+alertRuleColumns,
		ruleID, projectID, in.Name, in.Kind, in.Expr, in.Condition, in.Threshold,
		in.ForSeconds, in.WindowSeconds, in.Severity, in.Enabled, in.ChannelID,
		rawLabels, rawAnnotations))
	if isUniqueViolation(err) {
		return AlertRule{}, ErrExists
	}
	return r, err
}

func (s *Store) DeleteAlertRule(ctx context.Context, ruleID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM alert_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// UpdateAlertRuleState persists the evaluation state machine and last result.
func (s *Store) UpdateAlertRuleState(ctx context.Context, ruleID, state string, pendingSince, firingSince *time.Time, lastEvalAt time.Time, lastValue *float64, lastError string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	switch state {
	case alerting.StateInactive, alerting.StatePending, alerting.StateFiring:
	default:
		return ErrInvalid
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE alert_rules
		SET state = $3, pending_since = $4, firing_since = $5, last_eval_at = $6,
			last_value = $7, last_error = $8, updated_at = now()
		WHERE id = $1 AND project_id = $2`,
		ruleID, projectID, state, pendingSince, firingSince, lastEvalAt.UTC(), lastValue, lastError)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

const alertColumns = `a.id, a.project_id, a.rule_id, coalesce(r.name, ''), a.fingerprint, a.state,
	a.severity, a.title, a.summary, a.value, a.labels, a.incident_id, a.fired_at, a.resolved_at`

func scanAlert(row pgx.Row) (Alert, error) {
	var a Alert
	var rawLabels []byte
	err := row.Scan(
		&a.ID, &a.ProjectID, &a.RuleID, &a.RuleName, &a.Fingerprint, &a.State,
		&a.Severity, &a.Title, &a.Summary, &a.Value, &rawLabels, &a.IncidentID,
		&a.FiredAt, &a.ResolvedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return Alert{}, ErrNotFound
	}
	if err != nil {
		return Alert{}, err
	}
	a.Labels = map[string]any{}
	if len(rawLabels) > 0 {
		_ = json.Unmarshal(rawLabels, &a.Labels)
		if a.Labels == nil {
			a.Labels = map[string]any{}
		}
	}
	return a, nil
}

// UpsertFiringAlert inserts one firing alert per rule and fingerprint, or
// updates the existing active row. The rule row lock serializes concurrent
// workers so a duplicate firing row cannot be created.
func (s *Store) UpsertFiringAlert(ctx context.Context, in Alert) (Alert, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Alert{}, err
	}
	if strings.TrimSpace(in.RuleID) == "" {
		return Alert{}, ErrInvalid
	}
	if in.Labels == nil {
		in.Labels = map[string]any{}
	}
	rawLabels, err := json.Marshal(in.Labels)
	if err != nil {
		return Alert{}, err
	}
	if in.Fingerprint == "" {
		in.Fingerprint = "default"
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return Alert{}, err
	}
	defer tx.Rollback(ctx)
	var lockedID string
	err = tx.QueryRow(ctx, `SELECT id FROM alert_rules WHERE id = $1 AND project_id = $2 FOR UPDATE`, in.RuleID, projectID).Scan(&lockedID)
	if errors.Is(err, pgx.ErrNoRows) {
		return Alert{}, ErrNotFound
	}
	if err != nil {
		return Alert{}, err
	}
	existing, err := scanAlert(tx.QueryRow(ctx, `
		SELECT id, project_id, rule_id, '', fingerprint, state, severity, title, summary,
			value, labels, incident_id, fired_at, resolved_at
		FROM alerts
		WHERE rule_id = $1 AND fingerprint = $2 AND state = 'firing' AND project_id = $3
		ORDER BY fired_at DESC LIMIT 1 FOR UPDATE`, in.RuleID, in.Fingerprint, projectID))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return Alert{}, err
	}
	if err == nil {
		updated, err := scanAlert(tx.QueryRow(ctx, `
			UPDATE alerts
			SET severity = $2, title = $3, summary = $4, value = $5, labels = $6::jsonb
			WHERE id = $1 AND project_id = $7
			RETURNING id, project_id, rule_id, '', fingerprint, state, severity, title, summary,
				value, labels, incident_id, fired_at, resolved_at`,
			existing.ID, in.Severity, in.Title, in.Summary, in.Value, string(rawLabels), projectID))
		if err != nil {
			return Alert{}, err
		}
		if err := tx.Commit(ctx); err != nil {
			return Alert{}, err
		}
		return updated, nil
	}
	if in.ID == "" {
		in.ID = id.New("alt")
	}
	if in.FiredAt.IsZero() {
		in.FiredAt = time.Now().UTC()
	}
	var createdAt time.Time
	err = tx.QueryRow(ctx, `
		INSERT INTO alerts (id, project_id, rule_id, fingerprint, state, severity, title, summary, value, labels, incident_id, fired_at)
		VALUES ($1,$2,$3,$4,'firing',$5,$6,$7,$8,$9::jsonb,$10,$11)
		RETURNING created_at`,
		in.ID, projectID, in.RuleID, in.Fingerprint, in.Severity, in.Title, in.Summary,
		in.Value, string(rawLabels), in.IncidentID, in.FiredAt.UTC()).Scan(&createdAt)
	if err != nil {
		return Alert{}, err
	}
	if err := tx.Commit(ctx); err != nil {
		return Alert{}, err
	}
	in.ProjectID = projectID
	in.State = "firing"
	in.FiredAt = in.FiredAt.UTC()
	in.ResolvedAt = nil
	return in, nil
}

// ResolveRuleAlerts marks every active firing alert for a rule resolved.
func (s *Store) ResolveRuleAlerts(ctx context.Context, ruleID string, resolvedAt time.Time) (int64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE alerts SET state = 'resolved', resolved_at = $3
		WHERE rule_id = $1 AND project_id = $2 AND state = 'firing'`,
		ruleID, projectID, resolvedAt.UTC())
	if err != nil {
		return 0, err
	}
	return tag.RowsAffected(), nil
}

// ListAlerts lists firing and recent resolved alerts in the resolved project.
func (s *Store) ListAlerts(ctx context.Context, state string, limit int) ([]Alert, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	state = strings.ToLower(strings.TrimSpace(state))
	if state != "" && state != "firing" && state != "resolved" {
		return nil, ErrInvalid
	}
	if limit <= 0 {
		limit = 50
	}
	if limit > 200 {
		limit = 200
	}
	rows, err := s.db.Query(ctx, `
		SELECT `+alertColumns+`
		FROM alerts a LEFT JOIN alert_rules r ON r.id = a.rule_id AND r.project_id = a.project_id
		WHERE a.project_id = $1 AND ($2 = '' OR a.state = $2)
		ORDER BY CASE WHEN a.state = 'firing' THEN 0 ELSE 1 END, a.fired_at DESC, a.id DESC
		LIMIT $3`, projectID, state, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Alert{}
	for rows.Next() {
		a, err := scanAlert(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// CountDownChecks counts failed check results in the resolved project inside
// [since, until] for uptime rules. A monitor currently marked down with no
// down check row in the window counts once as a fallback so status-only
// fixtures still evaluate without double counting.
func (s *Store) CountDownChecks(ctx context.Context, since, until time.Time) (int64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = s.db.QueryRow(ctx, `
		SELECT
			(SELECT count(*) FROM check_results
			 WHERE project_id = $1 AND status = 'down' AND created_at >= $2 AND created_at <= $3)
			+ (SELECT count(*) FROM monitors m
			   WHERE m.project_id = $1 AND m.status = 'down'
			     AND NOT EXISTS (
			       SELECT 1 FROM check_results cr
			       WHERE cr.project_id = $1 AND cr.monitor_id = m.id AND cr.status = 'down'
			         AND cr.created_at >= $2 AND cr.created_at <= $3
			     ))`,
		projectID, since.UTC(), until.UTC()).Scan(&count)
	return count, err
}

// CountProductEvents counts app_events in the resolved project inside
// [since, until], optionally limited to one event name.
func (s *Store) CountProductEvents(ctx context.Context, name string, since, until time.Time) (int64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = s.db.QueryRow(ctx, `
		SELECT count(*) FROM app_events
		WHERE project_id = $1 AND ts >= $2 AND ts <= $3 AND ($4 = '' OR name = $4)`,
		projectID, since.UTC(), until.UTC(), strings.TrimSpace(name)).Scan(&count)
	return count, err
}

// ListDomainExpirations returns each non-archived domain's earliest confirmed
// registration or certificate expiry.
func (s *Store) ListDomainExpirations(ctx context.Context) ([]DomainExpiration, error) {
	domains, err := s.ListDomains(ctx, false)
	if err != nil {
		return nil, err
	}
	ids := make([]string, 0, len(domains))
	for _, d := range domains {
		ids = append(ids, d.ID)
	}
	confirmed, _, err := s.LatestSnapshotsForDomains(ctx, ids, []string{"registration", "tls"})
	if err != nil {
		return nil, err
	}
	out := []DomainExpiration{}
	for _, d := range domains {
		bySection := confirmed[d.ID]
		if len(bySection) == 0 {
			continue
		}
		var earliest *time.Time
		for section, path := range map[string]string{"registration": "expiresAt", "tls": "notAfter"} {
			snap, ok := bySection[section]
			if !ok {
				continue
			}
			t := snapshotTime(snap.Data, path)
			if t == nil {
				continue
			}
			if earliest == nil || t.Before(*earliest) {
				earliest = t
			}
		}
		if earliest == nil {
			continue
		}
		out = append(out, DomainExpiration{DomainID: d.ID, Name: d.Name, Tags: d.Tags, ExpiresAt: earliest.UTC()})
	}
	return out, nil
}

func snapshotTime(data json.RawMessage, field string) *time.Time {
	var raw map[string]any
	if err := json.Unmarshal(data, &raw); err != nil {
		return nil
	}
	value, _ := raw[field].(string)
	if value == "" {
		return nil
	}
	parsed, err := time.Parse(time.RFC3339, value)
	if err != nil {
		return nil
	}
	return &parsed
}

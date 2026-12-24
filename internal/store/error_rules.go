package store

import (
	"context"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// ErrorRule is one project-scoped alert rule evaluated by the error drainer.
// Kind selects the trigger: new_issue and regression fire on issue transitions,
// frequency counts events in a rolling window, crash_free watches release
// health. State tracks firing transitions for frequency and crash_free rules.
type ErrorRule struct {
	ID            string     `json:"id"`
	ProjectID     string     `json:"projectId"`
	Name          string     `json:"name"`
	Kind          string     `json:"kind"`
	Enabled       bool       `json:"enabled"`
	Severity      string     `json:"severity"`
	Threshold     float64    `json:"threshold"`
	WindowMinutes int        `json:"windowMinutes"`
	ChannelID     *string    `json:"channelId,omitempty"`
	State         string     `json:"state"`
	LastFiredAt   *time.Time `json:"lastFiredAt,omitempty"`
	CreatedAt     time.Time  `json:"createdAt"`
	UpdatedAt     time.Time  `json:"updatedAt"`
}

const errorRuleCols = `id, project_id, name, kind, enabled, severity, threshold, window_minutes, channel_id, state, last_fired_at, created_at, updated_at`

func scanErrorRule(row pgx.Row) (ErrorRule, error) {
	var r ErrorRule
	err := row.Scan(
		&r.ID, &r.ProjectID, &r.Name, &r.Kind, &r.Enabled, &r.Severity,
		&r.Threshold, &r.WindowMinutes, &r.ChannelID, &r.State,
		&r.LastFiredAt, &r.CreatedAt, &r.UpdatedAt,
	)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrorRule{}, ErrNotFound
	}
	return r, err
}

var errorRuleKinds = map[string]bool{
	"new_issue": true, "regression": true, "frequency": true, "crash_free": true,
}

var errorRuleSeverities = map[string]bool{
	"info": true, "warning": true, "critical": true,
}

var errorRuleStates = map[string]bool{
	"inactive": true, "pending": true, "firing": true,
}

// validateErrorRule normalizes and validates one rule before write. It returns
// ErrInvalid on bad input and ErrNotFound when the channel is outside the
// project's workspace.
func (s *Store) validateErrorRule(ctx context.Context, projectID string, r *ErrorRule) error {
	r.Name = strings.TrimSpace(r.Name)
	if r.Name == "" || utf8.RuneCountInString(r.Name) > 120 {
		return ErrInvalid
	}
	r.Kind = strings.ToLower(strings.TrimSpace(r.Kind))
	if !errorRuleKinds[r.Kind] {
		return ErrInvalid
	}
	r.Severity = strings.ToLower(strings.TrimSpace(r.Severity))
	if r.Severity == "" {
		r.Severity = "warning"
	}
	if !errorRuleSeverities[r.Severity] {
		return ErrInvalid
	}
	if r.WindowMinutes == 0 {
		r.WindowMinutes = 60
	}
	if r.WindowMinutes < 1 || r.WindowMinutes > 1440 {
		return ErrInvalid
	}
	switch r.Kind {
	case "new_issue", "regression":
		r.Threshold = 0
	case "frequency":
		if r.Threshold < 1 {
			return ErrInvalid
		}
	case "crash_free":
		if r.Threshold < 0 || r.Threshold > 100 {
			return ErrInvalid
		}
	}
	if r.ChannelID != nil && strings.TrimSpace(*r.ChannelID) == "" {
		r.ChannelID = nil
	}
	if err := s.checkChannelInProjectWorkspace(ctx, projectID, r.ChannelID); err != nil {
		return err
	}
	return nil
}

func (s *Store) ListErrorRules(ctx context.Context) ([]ErrorRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+errorRuleCols+` FROM error_rules WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ErrorRule{}
	for rows.Next() {
		r, err := scanErrorRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) GetErrorRule(ctx context.Context, ruleID string) (ErrorRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorRule{}, err
	}
	return scanErrorRule(s.db.QueryRow(ctx, `SELECT `+errorRuleCols+` FROM error_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID))
}

func (s *Store) CreateErrorRule(ctx context.Context, r ErrorRule) (ErrorRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorRule{}, err
	}
	if err := s.validateErrorRule(ctx, projectID, &r); err != nil {
		return ErrorRule{}, err
	}
	r.ID = id.New("erul")
	r.ProjectID = projectID
	r.State = "inactive"
	err = s.db.QueryRow(ctx, `
		INSERT INTO error_rules (id, project_id, name, kind, enabled, severity, threshold, window_minutes, channel_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING created_at, updated_at`,
		r.ID, r.ProjectID, r.Name, r.Kind, r.Enabled, r.Severity, r.Threshold, r.WindowMinutes, r.ChannelID).
		Scan(&r.CreatedAt, &r.UpdatedAt)
	if isUniqueViolation(err) {
		return ErrorRule{}, ErrExists
	}
	return r, err
}

// ErrorRulePatch carries optional field updates. HasChannelID distinguishes
// "clear the channel" from "leave the channel unchanged".
type ErrorRulePatch struct {
	Name          *string
	Kind          *string
	Enabled       *bool
	Severity      *string
	Threshold     *float64
	WindowMinutes *int
	ChannelID     *string
	HasChannelID  bool
}

func (s *Store) UpdateErrorRule(ctx context.Context, ruleID string, p ErrorRulePatch) (ErrorRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorRule{}, err
	}
	current, err := s.GetErrorRule(ctx, ruleID)
	if err != nil {
		return ErrorRule{}, err
	}
	next := current
	if p.Name != nil {
		next.Name = *p.Name
	}
	if p.Kind != nil {
		next.Kind = *p.Kind
	}
	if p.Enabled != nil {
		next.Enabled = *p.Enabled
	}
	if p.Severity != nil {
		next.Severity = *p.Severity
	}
	if p.Threshold != nil {
		next.Threshold = *p.Threshold
	}
	if p.WindowMinutes != nil {
		next.WindowMinutes = *p.WindowMinutes
	}
	if p.HasChannelID {
		next.ChannelID = p.ChannelID
	}
	if err := s.validateErrorRule(ctx, projectID, &next); err != nil {
		return ErrorRule{}, err
	}
	var channelID *string
	if p.HasChannelID {
		channelID = next.ChannelID
	} else {
		channelID = current.ChannelID
	}
	updated, err := scanErrorRule(s.db.QueryRow(ctx, `
		UPDATE error_rules
		SET name = $3, kind = $4, enabled = $5, severity = $6, threshold = $7,
			window_minutes = $8, channel_id = $9, updated_at = now()
		WHERE id = $1 AND project_id = $2
		RETURNING `+errorRuleCols,
		ruleID, projectID, next.Name, next.Kind, next.Enabled, next.Severity,
		next.Threshold, next.WindowMinutes, channelID))
	if isUniqueViolation(err) {
		return ErrorRule{}, ErrExists
	}
	return updated, err
}

func (s *Store) DeleteErrorRule(ctx context.Context, ruleID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM error_rules WHERE id = $1 AND project_id = $2`, ruleID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ListEnabledErrorRules returns enabled rules for the current project,
// optionally filtered to one kind. Empty kind returns all kinds.
func (s *Store) ListEnabledErrorRules(ctx context.Context, kind string) ([]ErrorRule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	kind = strings.ToLower(strings.TrimSpace(kind))
	var rows pgx.Rows
	if kind == "" {
		rows, err = s.db.Query(ctx, `SELECT `+errorRuleCols+` FROM error_rules WHERE project_id = $1 AND enabled = true ORDER BY name, id`, projectID)
	} else {
		rows, err = s.db.Query(ctx, `SELECT `+errorRuleCols+` FROM error_rules WHERE project_id = $1 AND enabled = true AND kind = $2 ORDER BY name, id`, projectID, kind)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ErrorRule{}
	for rows.Next() {
		r, err := scanErrorRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

// SetErrorRuleState transitions a rule's state. It returns true when the state
// actually changed. Transitioning to firing stamps last_fired_at.
func (s *Store) SetErrorRuleState(ctx context.Context, ruleID, state string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	if !errorRuleStates[state] {
		return false, ErrInvalid
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE error_rules
		SET state = $3,
			last_fired_at = CASE WHEN $3 = 'firing' AND state <> 'firing' THEN now() ELSE last_fired_at END,
			updated_at = now()
		WHERE id = $1 AND project_id = $2 AND state <> $3`,
		ruleID, projectID, state)
	if err != nil {
		return false, err
	}
	if tag.RowsAffected() == 0 {
		var exists bool
		if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM error_rules WHERE id = $1 AND project_id = $2)`, ruleID, projectID).Scan(&exists); err != nil {
			return false, err
		}
		if !exists {
			return false, ErrNotFound
		}
		return false, nil
	}
	return true, nil
}

// RecordErrorRuleFired stamps last_fired_at without changing state. Used by
// new_issue and regression rules that notify on every occurrence.
func (s *Store) RecordErrorRuleFired(ctx context.Context, ruleID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE error_rules SET last_fired_at = now(), updated_at = now()
		WHERE id = $1 AND project_id = $2`, ruleID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// CountErrorEventsBetween counts stored error events in the current project
// with received_at in [since, until].
func (s *Store) CountErrorEventsBetween(ctx context.Context, since, until time.Time) (int64, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return 0, err
	}
	var count int64
	err = s.db.QueryRow(ctx, `
		SELECT count(*) FROM error_events
		WHERE project_id = $1 AND received_at >= $2 AND received_at <= $3`,
		projectID, since.UTC(), until.UTC()).Scan(&count)
	return count, err
}

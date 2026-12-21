package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type NotificationRule struct {
	ID                string    `json:"id"`
	Name              string    `json:"name"`
	Event             string    `json:"event"`
	MatchType         string    `json:"matchType"`
	MatchValue        string    `json:"matchValue"`
	ChannelID         string    `json:"channelId"`
	Enabled           bool      `json:"enabled"`
	EscalationMinutes int       `json:"escalationMinutes"`
	CreatedAt         time.Time `json:"createdAt"`
	UpdatedAt         time.Time `json:"updatedAt"`
}

const notificationRuleColumns = `id, name, event, match_type, match_value, channel_id, enabled, escalation_minutes, created_at, updated_at`

func scanNotificationRule(row pgx.Row) (NotificationRule, error) {
	var r NotificationRule
	err := row.Scan(&r.ID, &r.Name, &r.Event, &r.MatchType, &r.MatchValue, &r.ChannelID, &r.Enabled, &r.EscalationMinutes, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationRule{}, ErrNotFound
	}
	return r, err
}

func (s *Store) CreateNotificationRule(ctx context.Context, r NotificationRule) (NotificationRule, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return NotificationRule{}, err
	}
	var channelExists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notification_channels WHERE id = $1 AND workspace_id = $2)`, r.ChannelID, workspaceID).Scan(&channelExists); err != nil {
		return NotificationRule{}, err
	}
	if !channelExists {
		return NotificationRule{}, ErrNotFound
	}
	if r.ID == "" {
		r.ID = id.New("nrl")
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO notification_rules (id, name, event, match_type, match_value, channel_id, enabled, escalation_minutes, workspace_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING created_at, updated_at`, r.ID, r.Name, r.Event, r.MatchType, r.MatchValue, r.ChannelID, r.Enabled, r.EscalationMinutes, workspaceID).
		Scan(&r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func (s *Store) ListNotificationRules(ctx context.Context) ([]NotificationRule, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+notificationRuleColumns+` FROM notification_rules WHERE workspace_id = $1 ORDER BY name`, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationRule{}
	for rows.Next() {
		r, err := scanNotificationRule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, r)
	}
	return out, rows.Err()
}

func (s *Store) NotificationRuleByID(ctx context.Context, ruleID string) (NotificationRule, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return NotificationRule{}, err
	}
	return scanNotificationRule(s.db.QueryRow(ctx, `SELECT `+notificationRuleColumns+` FROM notification_rules WHERE id = $1 AND workspace_id = $2`, ruleID, workspaceID))
}

func (s *Store) UpdateNotificationRule(ctx context.Context, r NotificationRule) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	var channelExists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notification_channels WHERE id = $1 AND workspace_id = $2)`, r.ChannelID, workspaceID).Scan(&channelExists); err != nil {
		return err
	}
	if !channelExists {
		return ErrNotFound
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE notification_rules SET name = $2, event = $3, match_type = $4, match_value = $5, channel_id = $6, enabled = $7, escalation_minutes = $8, updated_at = now()
		WHERE id = $1 AND workspace_id = $9`, r.ID, r.Name, r.Event, r.MatchType, r.MatchValue, r.ChannelID, r.Enabled, r.EscalationMinutes, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteNotificationRule(ctx context.Context, ruleID string) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM notification_rules WHERE id = $1 AND workspace_id = $2`, ruleID, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type NotificationRule struct {
	ID         string    `json:"id"`
	Name       string    `json:"name"`
	Event      string    `json:"event"`
	MatchType  string    `json:"matchType"`
	MatchValue string    `json:"matchValue"`
	ChannelID  string    `json:"channelId"`
	Enabled    bool      `json:"enabled"`
	CreatedAt  time.Time `json:"createdAt"`
	UpdatedAt  time.Time `json:"updatedAt"`
}

const notificationRuleColumns = `id, name, event, match_type, match_value, channel_id, enabled, created_at, updated_at`

func scanNotificationRule(row pgx.Row) (NotificationRule, error) {
	var r NotificationRule
	err := row.Scan(&r.ID, &r.Name, &r.Event, &r.MatchType, &r.MatchValue, &r.ChannelID, &r.Enabled, &r.CreatedAt, &r.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationRule{}, ErrNotFound
	}
	return r, err
}

func (s *Store) CreateNotificationRule(ctx context.Context, r NotificationRule) (NotificationRule, error) {
	if r.ID == "" {
		r.ID = id.New("nrl")
	}
	err := s.db.QueryRow(ctx, `
		INSERT INTO notification_rules (id, name, event, match_type, match_value, channel_id, enabled)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		RETURNING created_at, updated_at`, r.ID, r.Name, r.Event, r.MatchType, r.MatchValue, r.ChannelID, r.Enabled).
		Scan(&r.CreatedAt, &r.UpdatedAt)
	return r, err
}

func (s *Store) ListNotificationRules(ctx context.Context) ([]NotificationRule, error) {
	rows, err := s.db.Query(ctx, `SELECT `+notificationRuleColumns+` FROM notification_rules ORDER BY name`)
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
	return scanNotificationRule(s.db.QueryRow(ctx, `SELECT `+notificationRuleColumns+` FROM notification_rules WHERE id = $1`, ruleID))
}

func (s *Store) UpdateNotificationRule(ctx context.Context, r NotificationRule) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE notification_rules SET name = $2, event = $3, match_type = $4, match_value = $5, channel_id = $6, enabled = $7, updated_at = now()
		WHERE id = $1`, r.ID, r.Name, r.Event, r.MatchType, r.MatchValue, r.ChannelID, r.Enabled)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) DeleteNotificationRule(ctx context.Context, ruleID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM notification_rules WHERE id = $1`, ruleID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

package store

import (
	"context"
	"encoding/json"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type Settings struct {
	OrgName              string          `json:"orgName"`
	PublicURL            string          `json:"publicUrl"`
	DomainRecheckSeconds int             `json:"domainRecheckSeconds"`
	RetentionDays        int             `json:"retentionDays"`
	QuietHours           json.RawMessage `json:"quietHours"`
	UpdatedAt            time.Time       `json:"updatedAt"`
}

func (s *Store) Settings(ctx context.Context) (Settings, error) {
	var out Settings
	err := s.db.QueryRow(ctx, `SELECT org_name, public_url, domain_recheck_seconds, retention_days, quiet_hours, updated_at FROM settings WHERE id = 1`).
		Scan(&out.OrgName, &out.PublicURL, &out.DomainRecheckSeconds, &out.RetentionDays, &out.QuietHours, &out.UpdatedAt)
	return out, err
}

func (s *Store) UpdateSettings(ctx context.Context, in Settings) error {
	_, err := s.db.Exec(ctx, `
		UPDATE settings SET org_name = $1, public_url = $2, domain_recheck_seconds = $3, retention_days = $4, quiet_hours = $5::jsonb, updated_at = now()
		WHERE id = 1`, in.OrgName, in.PublicURL, in.DomainRecheckSeconds, in.RetentionDays, string(in.QuietHours))
	return err
}

type NotificationChannel struct {
	ID        string          `json:"id"`
	Name      string          `json:"name"`
	Kind      string          `json:"kind"`
	Target    string          `json:"target"`
	Events    []string        `json:"events"`
	Enabled   bool            `json:"enabled"`
	Config    json.RawMessage `json:"config"`
	CreatedAt time.Time       `json:"createdAt"`
}

func (s *Store) CreateNotificationChannel(ctx context.Context, c NotificationChannel) (NotificationChannel, error) {
	if c.ID == "" {
		c.ID = id.New("chn")
	}
	if len(c.Config) == 0 {
		c.Config = json.RawMessage(`{}`)
	}
	if c.Events == nil {
		c.Events = []string{"down", "expiry", "change"}
	}
	err := s.db.QueryRow(ctx, `
		INSERT INTO notification_channels (id, name, kind, target, events, enabled, config)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)
		RETURNING created_at`, c.ID, c.Name, c.Kind, c.Target, c.Events, c.Enabled, string(c.Config)).Scan(&c.CreatedAt)
	return c, err
}

func scanChannel(row pgx.Row) (NotificationChannel, error) {
	var c NotificationChannel
	err := row.Scan(&c.ID, &c.Name, &c.Kind, &c.Target, &c.Events, &c.Enabled, &c.Config, &c.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return NotificationChannel{}, ErrNotFound
	}
	return c, err
}

func (s *Store) ListNotificationChannels(ctx context.Context) ([]NotificationChannel, error) {
	rows, err := s.db.Query(ctx, `SELECT id, name, kind, target, events, enabled, config, created_at FROM notification_channels ORDER BY name`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []NotificationChannel{}
	for rows.Next() {
		c, err := scanChannel(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, c)
	}
	return out, rows.Err()
}

func (s *Store) NotificationChannelByID(ctx context.Context, channelID string) (NotificationChannel, error) {
	return scanChannel(s.db.QueryRow(ctx, `SELECT id, name, kind, target, events, enabled, config, created_at FROM notification_channels WHERE id = $1`, channelID))
}

func (s *Store) DeleteNotificationChannel(ctx context.Context, channelID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM notification_channels WHERE id = $1`, channelID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) QueueNotification(ctx context.Context, channelID, subject, body string, payload json.RawMessage) error {
	if len(payload) == 0 {
		payload = json.RawMessage(`{}`)
	}
	_, err := s.db.Exec(ctx, `
		INSERT INTO notifications (channel_id, subject, body, payload) VALUES ($1, $2, $3, $4::jsonb)`,
		channelID, subject, body, string(payload))
	return err
}

func (s *Store) QueueEvent(ctx context.Context, typ, subjectType, subjectID string, payload any) error {
	raw, err := json.Marshal(payload)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO events (type, subject_type, subject_id, data) VALUES ($1, $2, $3, $4::jsonb)`, typ, subjectType, subjectID, string(raw))
	return err
}

type StatusPage struct {
	ID        string          `json:"id"`
	Slug      string          `json:"slug"`
	Title     string          `json:"title"`
	Groups    json.RawMessage `json:"groups"`
	CreatedAt time.Time       `json:"createdAt"`
	UpdatedAt time.Time       `json:"updatedAt"`
}

func (s *Store) StatusPageBySlug(ctx context.Context, slug string) (StatusPage, error) {
	var p StatusPage
	err := s.db.QueryRow(ctx, `SELECT id, slug, title, groups, created_at, updated_at FROM status_pages WHERE slug = $1`, slug).
		Scan(&p.ID, &p.Slug, &p.Title, &p.Groups, &p.CreatedAt, &p.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return StatusPage{}, ErrNotFound
	}
	return p, err
}

func (s *Store) UpsertStatusPage(ctx context.Context, slug, title string, groups json.RawMessage) (StatusPage, error) {
	var p StatusPage
	err := s.db.QueryRow(ctx, `
		INSERT INTO status_pages (id, slug, title, groups) VALUES ($1, $2, $3, $4::jsonb)
		ON CONFLICT (slug) DO UPDATE SET title = EXCLUDED.title, groups = EXCLUDED.groups, updated_at = now()
		RETURNING id, slug, title, groups, created_at, updated_at`,
		id.New("stp"), slug, title, string(groups)).Scan(&p.ID, &p.Slug, &p.Title, &p.Groups, &p.CreatedAt, &p.UpdatedAt)
	return p, err
}

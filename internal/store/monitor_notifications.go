package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
)

// MonitorNotificationLink is a Kuma monitor_notification association. It is
// separate from user-managed notification_rules so importing it cannot rewrite
// those rules or their config-as-code lifecycle.
type MonitorNotificationLink struct {
	ID        int64     `json:"id"`
	MonitorID string    `json:"monitorId"`
	ChannelID string    `json:"channelId"`
	Source    string    `json:"-"`
	SourceID  string    `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
}

const monitorNotificationLinkColumns = `id, monitor_id, channel_id, source, source_id, created_at, updated_at`

func scanMonitorNotificationLink(row pgx.Row) (MonitorNotificationLink, error) {
	var link MonitorNotificationLink
	err := row.Scan(&link.ID, &link.MonitorID, &link.ChannelID, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorNotificationLink{}, ErrNotFound
	}
	return link, err
}

func (s *Store) monitorNotificationLinkScope(ctx context.Context, monitorID, channelID string) (string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return "", err
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM monitors m
			JOIN project p ON p.id = m.project_id
			JOIN notification_channels c ON c.workspace_id = p.workspace_id
			WHERE m.id = $1 AND m.project_id = $2 AND c.id = $3
		)`, monitorID, projectID, channelID).Scan(&exists); err != nil {
		return "", err
	}
	if !exists {
		return "", ErrNotFound
	}
	return projectID, nil
}

func (s *Store) ListMonitorNotificationLinks(ctx context.Context) ([]MonitorNotificationLink, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+monitorNotificationLinkColumns+` FROM monitor_notification_links WHERE project_id = $1 ORDER BY monitor_id, channel_id, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MonitorNotificationLink
	for rows.Next() {
		link, err := scanMonitorNotificationLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func (s *Store) MonitorNotificationLinksForMonitor(ctx context.Context, monitorID string) ([]MonitorNotificationLink, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+monitorNotificationLinkColumns+` FROM monitor_notification_links WHERE monitor_id = $1 AND project_id = $2 ORDER BY channel_id, id`, monitorID, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MonitorNotificationLink
	for rows.Next() {
		link, err := scanMonitorNotificationLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func (s *Store) UpsertMonitorNotificationLink(ctx context.Context, link MonitorNotificationLink) (MonitorNotificationLink, error) {
	projectID, err := s.monitorNotificationLinkScope(ctx, link.MonitorID, link.ChannelID)
	if err != nil {
		return MonitorNotificationLink{}, err
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO monitor_notification_links (monitor_id, channel_id, source, source_id, project_id)
		VALUES ($1, $2, $3, $4, $5)
		ON CONFLICT (monitor_id, channel_id) DO UPDATE SET
			source = EXCLUDED.source, source_id = EXCLUDED.source_id, updated_at = now()
		WHERE monitor_notification_links.project_id = EXCLUDED.project_id
		RETURNING `+monitorNotificationLinkColumns,
		link.MonitorID, link.ChannelID, link.Source, link.SourceID, projectID).
		Scan(&link.ID, &link.MonitorID, &link.ChannelID, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorNotificationLink{}, ErrNotFound
	}
	return link, err
}

func (s *Store) UpdateMonitorNotificationLink(ctx context.Context, link MonitorNotificationLink) (MonitorNotificationLink, error) {
	projectID, err := s.monitorNotificationLinkScope(ctx, link.MonitorID, link.ChannelID)
	if err != nil {
		return link, err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE monitor_notification_links SET monitor_id = $2, channel_id = $3,
			source = $4, source_id = $5, updated_at = now()
		WHERE id = $1 AND project_id = $6`, link.ID, link.MonitorID, link.ChannelID, link.Source, link.SourceID, projectID)
	if err != nil {
		return link, err
	}
	if tag.RowsAffected() == 0 {
		return link, ErrNotFound
	}
	return scanMonitorNotificationLink(s.db.QueryRow(ctx, `SELECT `+monitorNotificationLinkColumns+` FROM monitor_notification_links WHERE id = $1 AND project_id = $2`, link.ID, projectID))
}

func (s *Store) DeleteMonitorNotificationLink(ctx context.Context, linkID int64) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM monitor_notification_links WHERE id = $1 AND project_id = $2`, linkID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// NotificationRoutingImported reports whether a source has completed its
// notification import for the resolved project. The marker lets the router
// distinguish an imported empty association set from a monitor that has not
// been imported yet.
func (s *Store) NotificationRoutingImported(ctx context.Context, source string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	var exists bool
	err = s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM notification_routing_imports WHERE project_id = $1 AND source = $2)`, projectID, source).Scan(&exists)
	return exists, err
}

func (s *Store) MarkNotificationRoutingImported(ctx context.Context, source string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `INSERT INTO notification_routing_imports (project_id, source) VALUES ($1, $2) ON CONFLICT (project_id, source) DO NOTHING`, projectID, source)
	return err
}

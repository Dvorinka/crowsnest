package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// MonitorTag is a Kuma-style tag definition. It is deliberately separate from
// Domain.Tags, which contain notification-routing labels rather than monitor
// metadata.
type MonitorTag struct {
	ID        string    `json:"id"`
	Source    string    `json:"-"`
	SourceID  string    `json:"-"`
	Name      string    `json:"name"`
	Color     string    `json:"color"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ProjectID string    `json:"-"`
}

// MonitorGroup is a Kuma monitor group definition. Group membership is stored
// in MonitorGroupLink, not in the monitor's domain.
type MonitorGroup struct {
	ID           string    `json:"id"`
	Source       string    `json:"-"`
	SourceID     string    `json:"-"`
	Name         string    `json:"name"`
	Public       bool      `json:"public"`
	Active       bool      `json:"active"`
	Weight       int       `json:"weight"`
	StatusPageID *string   `json:"-"`
	CreatedAt    time.Time `json:"createdAt"`
	UpdatedAt    time.Time `json:"updatedAt"`
	ProjectID    string    `json:"-"`
}

// MonitorTagLink associates a monitor with a tag. Value preserves Kuma's
// optional per-monitor tag value; multiple values for one tag are distinct.
type MonitorTagLink struct {
	ID        int64     `json:"id"`
	MonitorID string    `json:"monitorId"`
	TagID     string    `json:"tagId"`
	Value     string    `json:"value"`
	Source    string    `json:"-"`
	SourceID  string    `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ProjectID string    `json:"-"`
}

// MonitorGroupLink associates a monitor with a group and preserves the Kuma
// ordering and URL-forwarding settings.
type MonitorGroupLink struct {
	ID        int64     `json:"id"`
	MonitorID string    `json:"monitorId"`
	GroupID   string    `json:"groupId"`
	Weight    int       `json:"weight"`
	SendURL   bool      `json:"sendUrl"`
	CustomURL string    `json:"-"`
	Source    string    `json:"-"`
	SourceID  string    `json:"-"`
	CreatedAt time.Time `json:"createdAt"`
	UpdatedAt time.Time `json:"updatedAt"`
	ProjectID string    `json:"-"`
}

const monitorTagColumns = `id, source, source_id, name, color, created_at, updated_at, project_id`
const monitorGroupColumns = `id, source, source_id, name, public, active, weight, status_page_id, created_at, updated_at, project_id`
const monitorTagLinkColumns = `id, monitor_id, tag_id, value, source, source_id, created_at, updated_at, project_id`
const monitorGroupLinkColumns = `id, monitor_id, group_id, weight, send_url, custom_url, source, source_id, created_at, updated_at, project_id`

func scanMonitorTag(row pgx.Row) (MonitorTag, error) {
	var tag MonitorTag
	err := row.Scan(&tag.ID, &tag.Source, &tag.SourceID, &tag.Name, &tag.Color, &tag.CreatedAt, &tag.UpdatedAt, &tag.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorTag{}, ErrNotFound
	}
	return tag, err
}

func scanMonitorGroup(row pgx.Row) (MonitorGroup, error) {
	var group MonitorGroup
	err := row.Scan(&group.ID, &group.Source, &group.SourceID, &group.Name, &group.Public, &group.Active, &group.Weight, &group.StatusPageID, &group.CreatedAt, &group.UpdatedAt, &group.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorGroup{}, ErrNotFound
	}
	return group, err
}

func scanMonitorTagLink(row pgx.Row) (MonitorTagLink, error) {
	var link MonitorTagLink
	err := row.Scan(&link.ID, &link.MonitorID, &link.TagID, &link.Value, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt, &link.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorTagLink{}, ErrNotFound
	}
	return link, err
}

func scanMonitorGroupLink(row pgx.Row) (MonitorGroupLink, error) {
	var link MonitorGroupLink
	err := row.Scan(&link.ID, &link.MonitorID, &link.GroupID, &link.Weight, &link.SendURL, &link.CustomURL, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt, &link.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorGroupLink{}, ErrNotFound
	}
	return link, err
}

func (s *Store) CreateMonitorTag(ctx context.Context, tag MonitorTag) (MonitorTag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MonitorTag{}, err
	}
	if tag.ID == "" {
		tag.ID = id.New("mtag")
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO monitor_tags (id, source, source_id, name, color, project_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		RETURNING created_at, updated_at, project_id`, tag.ID, tag.Source, tag.SourceID, tag.Name, tag.Color, projectID).
		Scan(&tag.CreatedAt, &tag.UpdatedAt, &tag.ProjectID)
	return tag, err
}

func (s *Store) MonitorTagByID(ctx context.Context, tagID string) (MonitorTag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MonitorTag{}, err
	}
	return scanMonitorTag(s.db.QueryRow(ctx, `SELECT `+monitorTagColumns+` FROM monitor_tags WHERE id = $1 AND project_id = $2`, tagID, projectID))
}

func (s *Store) MonitorTagBySourceID(ctx context.Context, source, sourceID string) (MonitorTag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MonitorTag{}, err
	}
	return scanMonitorTag(s.db.QueryRow(ctx, `SELECT `+monitorTagColumns+` FROM monitor_tags WHERE source = $1 AND source_id = $2 AND project_id = $3`, source, sourceID, projectID))
}

func (s *Store) ListMonitorTags(ctx context.Context) ([]MonitorTag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+monitorTagColumns+` FROM monitor_tags WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MonitorTag
	for rows.Next() {
		tag, err := scanMonitorTag(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, tag)
	}
	return out, rows.Err()
}

func (s *Store) UpdateMonitorTag(ctx context.Context, tag MonitorTag) (MonitorTag, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MonitorTag{}, err
	}
	_, err = s.db.Exec(ctx, `
		UPDATE monitor_tags SET source = $2, source_id = $3, name = $4, color = $5, updated_at = now()
		WHERE id = $1 AND project_id = $6`, tag.ID, tag.Source, tag.SourceID, tag.Name, tag.Color, projectID)
	if err != nil {
		return tag, err
	}
	return s.MonitorTagByID(ctx, tag.ID)
}

func (s *Store) CreateMonitorGroup(ctx context.Context, group MonitorGroup) (MonitorGroup, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MonitorGroup{}, err
	}
	if group.ID == "" {
		group.ID = id.New("mgroup")
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO monitor_groups (id, source, source_id, name, public, active, weight, status_page_id, project_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9)
		RETURNING created_at, updated_at, project_id`, group.ID, group.Source, group.SourceID, group.Name, group.Public, group.Active, group.Weight, group.StatusPageID, projectID).
		Scan(&group.CreatedAt, &group.UpdatedAt, &group.ProjectID)
	return group, err
}

func (s *Store) MonitorGroupByID(ctx context.Context, groupID string) (MonitorGroup, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MonitorGroup{}, err
	}
	return scanMonitorGroup(s.db.QueryRow(ctx, `SELECT `+monitorGroupColumns+` FROM monitor_groups WHERE id = $1 AND project_id = $2`, groupID, projectID))
}

func (s *Store) MonitorGroupBySourceID(ctx context.Context, source, sourceID string) (MonitorGroup, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MonitorGroup{}, err
	}
	return scanMonitorGroup(s.db.QueryRow(ctx, `SELECT `+monitorGroupColumns+` FROM monitor_groups WHERE source = $1 AND source_id = $2 AND project_id = $3`, source, sourceID, projectID))
}

func (s *Store) ListMonitorGroups(ctx context.Context) ([]MonitorGroup, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+monitorGroupColumns+` FROM monitor_groups WHERE project_id = $1 ORDER BY name, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MonitorGroup
	for rows.Next() {
		group, err := scanMonitorGroup(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, group)
	}
	return out, rows.Err()
}

func (s *Store) UpdateMonitorGroup(ctx context.Context, group MonitorGroup) (MonitorGroup, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return MonitorGroup{}, err
	}
	_, err = s.db.Exec(ctx, `
		UPDATE monitor_groups SET source = $2, source_id = $3, name = $4, public = $5, active = $6, weight = $7,
			status_page_id = $8, updated_at = now()
		WHERE id = $1 AND project_id = $9`, group.ID, group.Source, group.SourceID, group.Name, group.Public, group.Active, group.Weight, group.StatusPageID, projectID)
	if err != nil {
		return group, err
	}
	return s.MonitorGroupByID(ctx, group.ID)
}

func (s *Store) DeleteMonitorGroup(ctx context.Context, groupID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	result, err := s.db.Exec(ctx, `DELETE FROM monitor_groups WHERE id = $1 AND project_id = $2`, groupID, projectID)
	if err != nil {
		return err
	}
	if result.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) monitorTagLinkScope(ctx context.Context, monitorID, tagID string) (string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return "", err
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM monitors m
			JOIN monitor_tags t ON t.project_id = m.project_id
			WHERE m.id = $1 AND t.id = $2 AND m.project_id = $3
		)`, monitorID, tagID, projectID).Scan(&exists); err != nil {
		return "", err
	}
	if !exists {
		return "", ErrNotFound
	}
	return projectID, nil
}

func (s *Store) monitorGroupLinkScope(ctx context.Context, monitorID, groupID string) (string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return "", err
	}
	var exists bool
	if err := s.db.QueryRow(ctx, `
		SELECT EXISTS (
			SELECT 1 FROM monitors m
			JOIN monitor_groups g ON g.project_id = m.project_id
			WHERE m.id = $1 AND g.id = $2 AND m.project_id = $3
		)`, monitorID, groupID, projectID).Scan(&exists); err != nil {
		return "", err
	}
	if !exists {
		return "", ErrNotFound
	}
	return projectID, nil
}

func (s *Store) UpsertMonitorTagLink(ctx context.Context, link MonitorTagLink) (MonitorTagLink, error) {
	projectID, err := s.monitorTagLinkScope(ctx, link.MonitorID, link.TagID)
	if err != nil {
		return MonitorTagLink{}, err
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO monitor_tag_links (monitor_id, tag_id, value, source, source_id, project_id)
		VALUES ($1, $2, $3, $4, $5, $6)
		ON CONFLICT (monitor_id, tag_id, value) DO UPDATE SET
			source = EXCLUDED.source, source_id = EXCLUDED.source_id, updated_at = now()
		WHERE monitor_tag_links.project_id = EXCLUDED.project_id
		RETURNING `+monitorTagLinkColumns,
		link.MonitorID, link.TagID, link.Value, link.Source, link.SourceID, projectID).
		Scan(&link.ID, &link.MonitorID, &link.TagID, &link.Value, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt, &link.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorTagLink{}, ErrNotFound
	}
	return link, err
}

func (s *Store) UpdateMonitorTagLink(ctx context.Context, link MonitorTagLink) (MonitorTagLink, error) {
	projectID, err := s.monitorTagLinkScope(ctx, link.MonitorID, link.TagID)
	if err != nil {
		return MonitorTagLink{}, err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE monitor_tag_links SET monitor_id = $2, tag_id = $3, value = $4,
			source = $5, source_id = $6, updated_at = now()
		WHERE id = $1 AND project_id = $7`, link.ID, link.MonitorID, link.TagID, link.Value, link.Source, link.SourceID, projectID)
	if err != nil {
		return link, err
	}
	if tag.RowsAffected() == 0 {
		return link, ErrNotFound
	}
	return scanMonitorTagLink(s.db.QueryRow(ctx, `SELECT `+monitorTagLinkColumns+` FROM monitor_tag_links WHERE id = $1 AND project_id = $2`, link.ID, projectID))
}

func (s *Store) ListMonitorTagLinks(ctx context.Context) ([]MonitorTagLink, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+monitorTagLinkColumns+` FROM monitor_tag_links WHERE project_id = $1 ORDER BY monitor_id, tag_id, value, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MonitorTagLink
	for rows.Next() {
		link, err := scanMonitorTagLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func (s *Store) DeleteMonitorTagLink(ctx context.Context, linkID int64) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM monitor_tag_links WHERE id = $1 AND project_id = $2`, linkID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UpsertMonitorGroupLink(ctx context.Context, link MonitorGroupLink) (MonitorGroupLink, error) {
	projectID, err := s.monitorGroupLinkScope(ctx, link.MonitorID, link.GroupID)
	if err != nil {
		return MonitorGroupLink{}, err
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO monitor_group_links (monitor_id, group_id, weight, send_url, custom_url, source, source_id, project_id)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8)
		ON CONFLICT (monitor_id, group_id) DO UPDATE SET
			weight = EXCLUDED.weight, send_url = EXCLUDED.send_url, custom_url = EXCLUDED.custom_url,
			source = EXCLUDED.source, source_id = EXCLUDED.source_id, updated_at = now()
		WHERE monitor_group_links.project_id = EXCLUDED.project_id
		RETURNING `+monitorGroupLinkColumns,
		link.MonitorID, link.GroupID, link.Weight, link.SendURL, link.CustomURL, link.Source, link.SourceID, projectID).
		Scan(&link.ID, &link.MonitorID, &link.GroupID, &link.Weight, &link.SendURL, &link.CustomURL, &link.Source, &link.SourceID, &link.CreatedAt, &link.UpdatedAt, &link.ProjectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return MonitorGroupLink{}, ErrNotFound
	}
	return link, err
}

func (s *Store) UpdateMonitorGroupLink(ctx context.Context, link MonitorGroupLink) (MonitorGroupLink, error) {
	projectID, err := s.monitorGroupLinkScope(ctx, link.MonitorID, link.GroupID)
	if err != nil {
		return MonitorGroupLink{}, err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE monitor_group_links SET monitor_id = $2, group_id = $3, weight = $4,
			send_url = $5, custom_url = $6, source = $7, source_id = $8, updated_at = now()
		WHERE id = $1 AND project_id = $9`, link.ID, link.MonitorID, link.GroupID, link.Weight, link.SendURL, link.CustomURL, link.Source, link.SourceID, projectID)
	if err != nil {
		return link, err
	}
	if tag.RowsAffected() == 0 {
		return link, ErrNotFound
	}
	return scanMonitorGroupLink(s.db.QueryRow(ctx, `SELECT `+monitorGroupLinkColumns+` FROM monitor_group_links WHERE id = $1 AND project_id = $2`, link.ID, projectID))
}

func (s *Store) ListMonitorGroupLinks(ctx context.Context) ([]MonitorGroupLink, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+monitorGroupLinkColumns+` FROM monitor_group_links WHERE project_id = $1 ORDER BY monitor_id, group_id, id`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []MonitorGroupLink
	for rows.Next() {
		link, err := scanMonitorGroupLink(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, link)
	}
	return out, rows.Err()
}

func (s *Store) DeleteMonitorGroupLink(ctx context.Context, linkID int64) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM monitor_group_links WHERE id = $1 AND project_id = $2`, linkID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

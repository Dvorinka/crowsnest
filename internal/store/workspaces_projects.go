package store

import (
	"context"
	"database/sql"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// Workspace is a tenant grouping shared by its projects and operational
// configuration. A user is a member of a workspace with a role.
type Workspace struct {
	ID   string `json:"id"`
	Name string `json:"name"`
	Slug string `json:"slug"`
	Role string `json:"role,omitempty"`
}

// Project is a billing and isolation boundary inside a workspace. Monitors,
// domains and other entity rows carry project_id.
type Project struct {
	ID          string    `json:"id"`
	WorkspaceID string    `json:"workspaceId"`
	Name        string    `json:"name"`
	Slug        string    `json:"slug"`
	CreatedAt   time.Time `json:"createdAt"`
}

const workspaceColumns = `w.id, w.name, w.slug, wm.role`

func scanWorkspace(row pgx.Row) (Workspace, error) {
	var w Workspace
	err := row.Scan(&w.ID, &w.Name, &w.Slug, &w.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return Workspace{}, ErrNotFound
	}
	return w, err
}

const projectColumns = `p.id, p.workspace_id, p.name, p.slug, p.created_at`

func scanProject(row pgx.Row) (Project, error) {
	var p Project
	var created sql.NullTime
	err := row.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Slug, &created)
	if errors.Is(err, pgx.ErrNoRows) {
		return Project{}, ErrNotFound
	}
	if err != nil {
		return Project{}, err
	}
	if created.Valid {
		p.CreatedAt = created.Time
	}
	return p, err
}

// ListWorkspaces returns the workspaces a user is a member of, newest first.
func (s *Store) ListWorkspaces(ctx context.Context, userID string) ([]Workspace, error) {
	if !validTenancyID(userID) {
		return nil, ErrInvalid
	}
	rows, err := s.db.Query(ctx, `
		SELECT `+workspaceColumns+`
		FROM workspace w
		JOIN workspace_member wm ON wm.workspace_id = w.id AND wm.user_id = $1
		ORDER BY w.name`, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Workspace
	for rows.Next() {
		w, err := scanWorkspace(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, w)
	}
	return out, rows.Err()
}

// WorkspaceForUser returns a workspace by id only if the user is a member.
func (s *Store) WorkspaceForUser(ctx context.Context, userID, id string) (Workspace, error) {
	if !validTenancyID(userID) || !validTenancyID(id) {
		return Workspace{}, ErrInvalid
	}
	return scanWorkspace(s.db.QueryRow(ctx, `
		SELECT `+workspaceColumns+`
		FROM workspace w
		JOIN workspace_member wm ON wm.workspace_id = w.id AND wm.user_id = $1
		WHERE w.id = $2`, userID, id))
}

// WorkspaceByID returns a workspace by id without checking membership.
func (s *Store) WorkspaceByID(ctx context.Context, id string) (Workspace, error) {
	if !validTenancyID(id) {
		return Workspace{}, ErrInvalid
	}
	return scanWorkspace(s.db.QueryRow(ctx, `
		SELECT w.id, w.name, w.slug, '' FROM workspace w WHERE w.id = $1`, id))
}

// ListProjects returns the projects in a workspace that the user is a member of.
func (s *Store) ListProjects(ctx context.Context, userID, workspaceID string) ([]Project, error) {
	if !validTenancyID(userID) || !validTenancyID(workspaceID) {
		return nil, ErrInvalid
	}
	rows, err := s.db.Query(ctx, `
		SELECT `+projectColumns+`
		FROM project p
		JOIN workspace_member wm ON wm.workspace_id = p.workspace_id AND wm.user_id = $1
		WHERE p.workspace_id = $2
		ORDER BY p.created_at DESC, p.name`, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []Project
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// Project returns a project by id without checking membership.
func (s *Store) Project(ctx context.Context, id string) (Project, error) {
	if !validTenancyID(id) {
		return Project{}, ErrInvalid
	}
	return scanProject(s.db.QueryRow(ctx, `
		SELECT `+projectColumns+` FROM project p WHERE p.id = $1`, id))
}

// ProjectForUser returns a project by id only if the user is a member of its workspace.
func (s *Store) ProjectForUser(ctx context.Context, userID, id string) (Project, error) {
	if !validTenancyID(userID) || !validTenancyID(id) {
		return Project{}, ErrInvalid
	}
	return scanProject(s.db.QueryRow(ctx, `
		SELECT `+projectColumns+`
		FROM project p
		JOIN workspace_member wm ON wm.workspace_id = p.workspace_id AND wm.user_id = $1
		WHERE p.id = $2`, userID, id))
}

// CreateProject inserts a project in a workspace the user is a member of.
func (s *Store) CreateProject(ctx context.Context, userID, workspaceID, name, slug string) (Project, error) {
	if !validTenancyID(userID) || !validTenancyID(workspaceID) {
		return Project{}, ErrInvalid
	}
	name = strings.TrimSpace(name)
	if name == "" || utf8.RuneCountInString(name) > 120 {
		return Project{}, ErrInvalid
	}
	if slug == "" {
		slug = slugify(name)
	}
	slug = strings.TrimSpace(slug)
	if !validSlug(slug) {
		return Project{}, ErrInvalid
	}
	var member bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM workspace_member WHERE workspace_id = $1 AND user_id = $2)`, workspaceID, userID).Scan(&member); err != nil {
		return Project{}, err
	}
	if !member {
		return Project{}, ErrNotFound
	}
	var taken bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project WHERE slug = $1)`, slug).Scan(&taken); err != nil {
		return Project{}, err
	}
	if taken {
		return Project{}, ErrExists
	}
	var p Project
	var created sql.NullTime
	err := s.db.QueryRow(ctx, `
		INSERT INTO project (id, workspace_id, name, slug)
		VALUES ($1, $2, $3, $4)
		RETURNING id, workspace_id, name, slug, created_at`,
		id.New("proj"), workspaceID, name, slug).
		Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Slug, &created)
	if err != nil {
		return Project{}, err
	}
	if created.Valid {
		p.CreatedAt = created.Time
	}
	// Enable Core modules by default so a new project is usable immediately.
	if _, err := s.db.Exec(ctx, `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		SELECT
			$1,
			modules.module,
			modules.module IN ('uptime', 'domains', 'status_pages'),
			'{}'::jsonb,
			COALESCE((SELECT retention_days FROM settings WHERE id = 1), 90)
		FROM (VALUES
			('uptime'), ('domains'), ('status_pages'), ('hosts'), ('metrics'),
			('logs'), ('traces'), ('issues'), ('sessions'), ('analytics'), ('inbox'), ('flags')
		) AS modules(module)`, p.ID); err != nil {
		return Project{}, err
	}
	return p, nil
}

// UpdateProject changes a project's name and/or slug.
func (s *Store) UpdateProject(ctx context.Context, id, name, slug string) (Project, error) {
	if !validTenancyID(id) {
		return Project{}, ErrInvalid
	}
	if name != "" {
		if strings.TrimSpace(name) == "" || utf8.RuneCountInString(name) > 120 {
			return Project{}, ErrInvalid
		}
	}
	if slug != "" && !validSlug(slug) {
		return Project{}, ErrInvalid
	}
	_, err := s.db.Exec(ctx, `
		UPDATE project SET name = COALESCE(NULLIF($2, ''), name), slug = COALESCE(NULLIF($3, ''), slug)
		WHERE id = $1`, id, name, slug)
	if err != nil {
		return Project{}, err
	}
	return s.Project(ctx, id)
}

// DeleteProject removes a project and cascades to its modules and owned rows.
func (s *Store) DeleteProject(ctx context.Context, id string) error {
	if !validTenancyID(id) {
		return ErrInvalid
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM project WHERE id = $1`, id)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func validSlug(slug string) bool {
	if slug == "" || utf8.RuneCountInString(slug) > 63 {
		return false
	}
	for i, r := range slug {
		if r != '-' && r != '_' && (r < 'a' || r > 'z') && (r < '0' || r > '9') {
			return false
		}
		if i == 0 && (r == '-' || r == '_') {
			return false
		}
	}
	return true
}

func slugify(name string) string {
	var b []byte
	for _, r := range name {
		switch {
		case r >= 'a' && r <= 'z', r >= '0' && r <= '9':
			b = append(b, byte(r))
		case r >= 'A' && r <= 'Z':
			b = append(b, byte(r+32))
		case r == ' ' || r == '_' || r == '.':
			if len(b) > 0 && b[len(b)-1] != '-' {
				b = append(b, '-')
			}
		}
	}
	for len(b) > 0 && b[len(b)-1] == '-' {
		b = b[:len(b)-1]
	}
	return string(b)
}

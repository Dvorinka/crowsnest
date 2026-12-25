package store

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"

	"github.com/jackc/pgx/v5"
)

// ProjectModule is the per-project enablement, settings and retention for one
// functional module. A disabled module returns 403 module_disabled from the API.
type ProjectModule struct {
	Module        string          `json:"module"`
	Enabled       bool            `json:"enabled"`
	Settings      json.RawMessage `json:"settings"`
	RetentionDays *int            `json:"retentionDays,omitempty"`
	ProjectID     string          `json:"-"`
}

const projectModuleColumns = `project_id, module, enabled, settings, retention_days`

func scanProjectModule(row pgx.Row) (ProjectModule, error) {
	var m ProjectModule
	var retention sql.NullInt64
	err := row.Scan(&m.ProjectID, &m.Module, &m.Enabled, &m.Settings, &retention)
	if errors.Is(err, pgx.ErrNoRows) {
		return ProjectModule{}, ErrNotFound
	}
	if err != nil {
		return ProjectModule{}, err
	}
	if retention.Valid {
		days := int(retention.Int64)
		m.RetentionDays = &days
	}
	return m, err
}

func (s *Store) ListProjectModules(ctx context.Context) ([]ProjectModule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+projectModuleColumns+` FROM project_module WHERE project_id = $1 ORDER BY module`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []ProjectModule
	for rows.Next() {
		m, err := scanProjectModule(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, m)
	}
	return out, rows.Err()
}

func (s *Store) ProjectModuleByModule(ctx context.Context, module string) (ProjectModule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProjectModule{}, err
	}
	return scanProjectModule(s.db.QueryRow(ctx, `SELECT `+projectModuleColumns+` FROM project_module WHERE project_id = $1 AND module = $2`, projectID, module))
}

func (s *Store) UpdateProjectModule(ctx context.Context, module string, enabled *bool, settings json.RawMessage, retentionDays *int) (ProjectModule, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ProjectModule{}, err
	}
	_, err = s.db.Exec(ctx, `
		UPDATE project_module SET enabled = COALESCE($3, enabled), settings = COALESCE($4, settings), retention_days = COALESCE($5, retention_days)
		WHERE project_id = $1 AND module = $2`, projectID, module, enabled, settings, retentionDays)
	if err != nil {
		return ProjectModule{}, err
	}
	return s.ProjectModuleByModule(ctx, module)
}

// ProjectsWithModuleEnabled lists every project whose named module is enabled.
func (s *Store) ProjectsWithModuleEnabled(ctx context.Context, module string) ([]Project, error) {
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.workspace_id, p.name, p.slug, p.created_at
		FROM project p JOIN project_module pm ON pm.project_id = p.id AND pm.module = $1 AND pm.enabled = true
		ORDER BY p.id`, module)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []Project{}
	for rows.Next() {
		p, err := scanProject(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// ProjectRetentionDays returns the effective retention window in days for every
// project for one module, using the project's enabled module setting and
// falling back to fallbackDays when the module is unset, disabled, or has no
// retention value.
func (s *Store) ProjectRetentionDays(ctx context.Context, module string, fallbackDays int) (map[string]int, error) {
	if module == "" {
		return nil, ErrInvalid
	}
	if fallbackDays < 1 {
		fallbackDays = 1
	}
	rows, err := s.db.Query(ctx, `
		SELECT p.id,
			COALESCE((
				SELECT pm.retention_days FROM project_module pm
				WHERE pm.project_id = p.id AND pm.module = $1 AND pm.enabled
			), $2)
		FROM project p`, module, fallbackDays)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := map[string]int{}
	for rows.Next() {
		var id string
		var days int
		if err := rows.Scan(&id, &days); err != nil {
			return nil, err
		}
		out[id] = days
	}
	return out, rows.Err()
}

package store

import (
	"context"
	"errors"
	"strings"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"
)

// ResolvedProject is the tenant and workspace role authorized for one request.
type ResolvedProject struct {
	ID          string
	WorkspaceID string
	Name        string
	Slug        string
	Role        string
}

func validTenancyID(id string) bool {
	if id == "" || utf8.RuneCountInString(id) > 128 {
		return false
	}
	for _, r := range id {
		if r <= 0x20 || r == 0x7f {
			return false
		}
	}
	return true
}

func scanResolvedProject(row pgx.Row) (ResolvedProject, error) {
	var p ResolvedProject
	err := row.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Slug, &p.Role)
	if errors.Is(err, pgx.ErrNoRows) {
		return ResolvedProject{}, ErrNotFound
	}
	return p, err
}

// ProjectByID returns the workspace scope for a known project without
// requiring a user or membership. It is used by public resource routes after
// they have resolved the resource's own project; it is not an authorization
// check and must not be used to select a tenant from client input.
func (s *Store) ProjectByID(ctx context.Context, projectID string) (ResolvedProject, error) {
	if !validTenancyID(projectID) {
		return ResolvedProject{}, ErrInvalid
	}
	return scanResolvedProject(s.db.QueryRow(ctx, `
		SELECT p.id, p.workspace_id, p.name, p.slug, ''
		FROM project p WHERE p.id = $1`, projectID))
}

// ResolveProject resolves a user, API key, workspace and project once. A
// bearer key can never select a project outside its workspace or its explicit
// project scope. Cookie users may select any project in which they are a member.
func (s *Store) ResolveProject(ctx context.Context, u User, requestedProjectID string, key *APIKey) (ResolvedProject, error) {
	requestedProjectID = strings.TrimSpace(requestedProjectID)
	if requestedProjectID != "" && !validTenancyID(requestedProjectID) {
		return ResolvedProject{}, ErrInvalid
	}
	workspaceConstraint := ""
	if key != nil {
		if key.WorkspaceID == "" {
			return ResolvedProject{}, ErrNotFound
		}
		workspaceConstraint = key.WorkspaceID
		if key.ProjectID != "" {
			if requestedProjectID != "" && requestedProjectID != key.ProjectID {
				return ResolvedProject{}, ErrNotFound
			}
			requestedProjectID = key.ProjectID
		}
	} else if requestedProjectID == "" && u.LastProjectID != "" {
		requestedProjectID = u.LastProjectID
	}

	if requestedProjectID != "" {
		return scanResolvedProject(s.db.QueryRow(ctx, `
			SELECT p.id, p.workspace_id, p.name, p.slug, wm.role
			FROM project p
			JOIN workspace_member wm ON wm.workspace_id = p.workspace_id AND wm.user_id = $2
			WHERE p.id = $1 AND ($3::text = '' OR p.workspace_id = $3)`,
			requestedProjectID, u.ID, workspaceConstraint))
	}

	// With no selection, use the known legacy default when present, or the
	// sole accessible project. Multiple non-default choices require an explicit
	// selection rather than an arbitrary cross-project fallback.
	rows, err := s.db.Query(ctx, `
		SELECT p.id, p.workspace_id, p.name, p.slug, wm.role
		FROM project p
		JOIN workspace_member wm ON wm.workspace_id = p.workspace_id AND wm.user_id = $1
		WHERE ($2::text = '' OR p.workspace_id = $2)
		ORDER BY CASE WHEN p.id = 'proj_default' THEN 0 ELSE 1 END, p.created_at, p.id
		LIMIT 2`, u.ID, workspaceConstraint)
	if err != nil {
		return ResolvedProject{}, err
	}
	defer rows.Close()
	var candidates []ResolvedProject
	for rows.Next() {
		var p ResolvedProject
		if err := rows.Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Slug, &p.Role); err != nil {
			return ResolvedProject{}, err
		}
		candidates = append(candidates, p)
	}
	if err := rows.Err(); err != nil {
		return ResolvedProject{}, err
	}
	if len(candidates) == 0 {
		return ResolvedProject{}, ErrNotFound
	}
	if candidates[0].ID == DefaultProjectID || len(candidates) == 1 {
		return candidates[0], nil
	}
	return ResolvedProject{}, ErrInvalid
}

// SetLastProject persists an explicitly authorized cookie-session selection.
func (s *Store) SetLastProject(ctx context.Context, userID, projectID string) error {
	tag, err := s.db.Exec(ctx, `
		UPDATE users AS u SET last_project_id = $2
		WHERE u.id = $1 AND EXISTS (
			SELECT 1 FROM project p
			JOIN workspace_member wm ON wm.workspace_id = p.workspace_id AND wm.user_id = u.id
			WHERE p.id = $2
		)`, userID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ResolveAPIKeyProject applies the same membership and workspace checks to a
// key used outside the normal /api/v1 middleware (calendar and metrics).
func (s *Store) ResolveAPIKeyProject(ctx context.Context, key APIKey) (ResolvedProject, error) {
	u, err := s.UserByID(ctx, key.UserID)
	if err != nil {
		return ResolvedProject{}, err
	}
	return s.ResolveProject(ctx, u, "", &key)
}

// ResolveIngestProject requires a concrete project on the key. Workspace-wide
// keys are not allowed to guess a project for event ingestion.
func (s *Store) ResolveIngestProject(ctx context.Context, key APIKey) (ResolvedProject, error) {
	if key.ProjectID == "" {
		return ResolvedProject{}, ErrInvalid
	}
	return s.ResolveAPIKeyProject(ctx, key)
}

func scanProjectID(row pgx.Row) (string, error) {
	var projectID string
	err := row.Scan(&projectID)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return projectID, err
}

// These lookups resolve a public resource to its own project. They do not
// return resource data and never accept a tenant header.
func (s *Store) ProjectIDForDomainName(ctx context.Context, name string) (string, error) {
	return scanProjectID(s.db.QueryRow(ctx, `SELECT project_id FROM domains WHERE name = $1`, name))
}

func (s *Store) ProjectIDForMonitorID(ctx context.Context, monitorID string) (string, error) {
	return scanProjectID(s.db.QueryRow(ctx, `SELECT project_id FROM monitors WHERE id = $1`, monitorID))
}

func (s *Store) ProjectIDForPushToken(ctx context.Context, token string) (string, error) {
	return scanProjectID(s.db.QueryRow(ctx, `SELECT project_id FROM monitors WHERE type = 'push' AND config->>'pushToken' = $1`, token))
}

func (s *Store) ProjectIDForStatusPage(ctx context.Context, slug string) (string, error) {
	return scanProjectID(s.db.QueryRow(ctx, `SELECT project_id FROM status_pages WHERE slug = $1`, slug))
}

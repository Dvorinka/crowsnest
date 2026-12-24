package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/jackc/pgx/v5"
)

// ReleaseArtifact is one stored source map/artifact bundle on the local data
// directory, indexed by project, release and debug id.
type ReleaseArtifact struct {
	ID        string    `json:"id"`
	ProjectID string    `json:"projectId"`
	Release   string    `json:"release"`
	DebugID   string    `json:"debugId"`
	Kind      string    `json:"kind"`
	Path      string    `json:"path"`
	SizeBytes int64     `json:"sizeBytes"`
	CreatedAt time.Time `json:"createdAt"`
}

const releaseArtifactColumns = `id, project_id, release, debug_id, kind, path, size_bytes, created_at`

// UpsertReleaseArtifact records a stored artifact bundle path for the current
// project, replacing the prior row for the same debug id and kind.
func (s *Store) UpsertReleaseArtifact(ctx context.Context, a ReleaseArtifact) (ReleaseArtifact, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ReleaseArtifact{}, err
	}
	a.DebugID = strings.ToLower(strings.TrimSpace(a.DebugID))
	a.Release = strings.TrimSpace(a.Release)
	a.Kind = strings.TrimSpace(a.Kind)
	if a.Kind == "" {
		a.Kind = "artifact_bundle"
	}
	a.Path = strings.TrimSpace(a.Path)
	if a.DebugID == "" || len(a.DebugID) > 120 || a.Path == "" || a.SizeBytes < 0 {
		return ReleaseArtifact{}, ErrInvalid
	}
	if a.ID == "" {
		a.ID = id.New("art")
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO release_artifacts (id, project_id, release, debug_id, kind, path, size_bytes)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (project_id, debug_id, kind) DO UPDATE SET
			release = EXCLUDED.release, path = EXCLUDED.path, size_bytes = EXCLUDED.size_bytes
		RETURNING `+releaseArtifactColumns,
		a.ID, projectID, a.Release, a.DebugID, a.Kind, a.Path, a.SizeBytes).
		Scan(&a.ID, &a.ProjectID, &a.Release, &a.DebugID, &a.Kind, &a.Path, &a.SizeBytes, &a.CreatedAt)
	if err != nil {
		return ReleaseArtifact{}, err
	}
	return a, nil
}

// ListReleaseArtifacts lists stored artifact bundles for the current project,
// optionally filtered by kind.
func (s *Store) ListReleaseArtifacts(ctx context.Context, kind string) ([]ReleaseArtifact, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+releaseArtifactColumns+` FROM release_artifacts
		WHERE project_id = $1 AND ($2 = '' OR kind = $2) ORDER BY debug_id`, projectID, strings.TrimSpace(kind))
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ReleaseArtifact{}
	for rows.Next() {
		var a ReleaseArtifact
		if err := rows.Scan(&a.ID, &a.ProjectID, &a.Release, &a.DebugID, &a.Kind, &a.Path, &a.SizeBytes, &a.CreatedAt); err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// ReleaseArtifactByDebugID loads one artifact row for the current project.
func (s *Store) ReleaseArtifactByDebugID(ctx context.Context, debugID, kind string) (ReleaseArtifact, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ReleaseArtifact{}, err
	}
	if kind == "" {
		kind = "artifact_bundle"
	}
	var a ReleaseArtifact
	err = s.db.QueryRow(ctx, `SELECT `+releaseArtifactColumns+` FROM release_artifacts
		WHERE project_id = $1 AND debug_id = $2 AND kind = $3`, projectID, strings.ToLower(strings.TrimSpace(debugID)), kind).
		Scan(&a.ID, &a.ProjectID, &a.Release, &a.DebugID, &a.Kind, &a.Path, &a.SizeBytes, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ReleaseArtifact{}, ErrNotFound
	}
	return a, err
}

// ResolveArtifactProject resolves the Sentry project slug/id list from an
// artifact upload to one project the API key is allowed to write. A
// project-scoped key must match that project; workspace-wide keys may pick a
// project in their workspace.
func (s *Store) ResolveArtifactProject(ctx context.Context, key APIKey, projectRefs []string) (ResolvedProject, error) {
	if key.WorkspaceID == "" {
		return ResolvedProject{}, ErrNotFound
	}
	refs := make([]string, 0, len(projectRefs))
	for _, ref := range projectRefs {
		ref = strings.TrimSpace(ref)
		if ref != "" {
			refs = append(refs, ref)
		}
	}
	if len(refs) == 0 && key.ProjectID != "" {
		refs = []string{key.ProjectID}
	}
	if len(refs) == 0 {
		return ResolvedProject{}, ErrInvalid
	}
	var found ResolvedProject
	for _, ref := range refs {
		var p ResolvedProject
		err := s.db.QueryRow(ctx, `
			SELECT p.id, p.workspace_id, p.name, p.slug, ''
			FROM project p
			WHERE p.workspace_id = $1 AND ($3 = '' OR p.id = $3) AND (p.id = $2 OR p.slug = $2)`,
			key.WorkspaceID, ref, key.ProjectID).
			Scan(&p.ID, &p.WorkspaceID, &p.Name, &p.Slug, &p.Role)
		if errors.Is(err, pgx.ErrNoRows) {
			return ResolvedProject{}, ErrNotFound
		}
		if err != nil {
			return ResolvedProject{}, err
		}
		if found.ID != "" && found.ID != p.ID {
			return ResolvedProject{}, ErrInvalid
		}
		found = p
	}
	return found, nil
}

// ListSymbolicationEvents returns recent project error events for
// re-symbolication after a source map bundle arrives.
func (s *Store) ListSymbolicationEvents(ctx context.Context, limit int) ([]ErrorEvent, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	if limit <= 0 || limit > 2000 {
		limit = 500
	}
	rows, err := s.db.Query(ctx, `SELECT `+errorEventColumns+` FROM error_events
		WHERE project_id = $1 ORDER BY received_at DESC LIMIT $2`, projectID, limit)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ErrorEvent{}
	for rows.Next() {
		e, err := scanErrorEvent(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, e)
	}
	return out, rows.Err()
}

// UpdateEventStacktrace replaces a stored event's stacktrace JSON while
// keeping its raw payload and every other field unchanged.
func (s *Store) UpdateEventStacktrace(ctx context.Context, eventRowID string, stacktrace json.RawMessage) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if len(stacktrace) == 0 || !json.Valid(stacktrace) {
		return ErrInvalid
	}
	tag, err := s.db.Exec(ctx, `UPDATE error_events SET stacktrace = $3::jsonb WHERE id = $1 AND project_id = $2`,
		eventRowID, projectID, string(stacktrace))
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// Package store contains crowsnest's handwritten pgx queries.
package store

import (
	"context"
	"errors"

	"github.com/jackc/pgx/v5/pgxpool"
)

const (
	DefaultWorkspaceID = "ws_default"
	DefaultProjectID   = "proj_default"
)

var (
	ErrNotFound = errors.New("not found")
	ErrExists   = errors.New("already exists")
	ErrInvalid  = errors.New("invalid input")
	ErrConflict = errors.New("conflict")
)

type Store struct {
	db               *pgxpool.Pool
	fixedProjectID   string
	fixedWorkspaceID string
	legacyDefault    bool
}

// New returns the legacy default-project store used by workers, importers and
// tests. HTTP code must use RequireProject so a missing tenant is an error.
func New(db *pgxpool.Pool) *Store { return &Store{db: db, legacyDefault: true} }

// RequireProject returns a store that only reads or writes the tenant attached
// to the request context. It never falls back to another project.
func (s *Store) RequireProject() *Store {
	clone := *s
	clone.fixedProjectID = ""
	clone.fixedWorkspaceID = ""
	clone.legacyDefault = false
	return &clone
}

// ForProject pins a store to one explicit project for internal callers.
func (s *Store) ForProject(projectID string) *Store {
	clone := *s
	clone.fixedProjectID = projectID
	clone.legacyDefault = false
	return &clone
}

// ForWorkspace pins a store to one explicit workspace for internal callers.
func (s *Store) ForWorkspace(workspaceID string) *Store {
	clone := *s
	clone.fixedWorkspaceID = workspaceID
	clone.legacyDefault = false
	return &clone
}

type projectContextKey struct{}
type workspaceContextKey struct{}

func WithProject(ctx context.Context, projectID string) context.Context {
	return context.WithValue(ctx, projectContextKey{}, projectID)
}

func ProjectFromContext(ctx context.Context) (string, bool) {
	projectID, _ := ctx.Value(projectContextKey{}).(string)
	return projectID, projectID != ""
}

func WithWorkspace(ctx context.Context, workspaceID string) context.Context {
	return context.WithValue(ctx, workspaceContextKey{}, workspaceID)
}

func WorkspaceFromContext(ctx context.Context) (string, bool) {
	workspaceID, _ := ctx.Value(workspaceContextKey{}).(string)
	return workspaceID, workspaceID != ""
}

func (s *Store) projectFor(ctx context.Context) (string, error) {
	if s.fixedProjectID != "" {
		return s.fixedProjectID, nil
	}
	if projectID, ok := ProjectFromContext(ctx); ok {
		return projectID, nil
	}
	if s.legacyDefault {
		return DefaultProjectID, nil
	}
	return "", ErrInvalid
}

func (s *Store) workspaceFor(ctx context.Context) (string, error) {
	if s.fixedWorkspaceID != "" {
		return s.fixedWorkspaceID, nil
	}
	if workspaceID, ok := WorkspaceFromContext(ctx); ok {
		return workspaceID, nil
	}
	if s.legacyDefault {
		return DefaultWorkspaceID, nil
	}
	return "", ErrInvalid
}

func (s *Store) DB() *pgxpool.Pool { return s.db }

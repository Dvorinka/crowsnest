package main

import (
	"context"
	"errors"
	"fmt"
	"strings"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// resolveProjectScope pins a CLI command to one project. An empty project ID
// keeps the documented legacy default (proj_default) for existing scripts.
func resolveProjectScope(ctx context.Context, pool *pgxpool.Pool, projectID string) (*store.Store, context.Context, string, error) {
	projectID = strings.TrimSpace(projectID)
	if projectID == "" {
		projectID = store.DefaultProjectID
	}
	project, err := store.New(pool).ProjectByID(ctx, projectID)
	if err != nil {
		if errors.Is(err, store.ErrNotFound) {
			return nil, ctx, "", fmt.Errorf("project %q: not found", projectID)
		}
		return nil, ctx, "", fmt.Errorf("project %q: %w", projectID, err)
	}
	scopedCtx := store.WithProject(store.WithWorkspace(ctx, project.WorkspaceID), project.ID)
	scoped := store.New(pool).ForProject(project.ID).ForWorkspace(project.WorkspaceID)
	return scoped, scopedCtx, projectID, nil
}

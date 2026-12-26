package store

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// DeletionStoreProgress is one store's status inside a cross-store deletion
// request. Its JSON shape matches OpenAPI DeletionStoreProgress.
type DeletionStoreProgress struct {
	Store     string    `json:"store"`
	Status    string    `json:"status"`
	Deleted   int64     `json:"deleted"`
	Detail    string    `json:"detail,omitempty"`
	Error     string    `json:"error,omitempty"`
	UpdatedAt time.Time `json:"updatedAt,omitempty"`
}

// StoreDeletionProgress is kept as an alias for callers that use the
// requirement's plan name.
type StoreDeletionProgress = DeletionStoreProgress

// DeletionRequest tracks one distinct ID deletion across every store. Its JSON
// shape matches OpenAPI DeletionRequest.
type DeletionRequest struct {
	ID          string                  `json:"id"`
	ProjectID   string                  `json:"projectId"`
	WorkspaceID string                  `json:"-"`
	DistinctID  string                  `json:"distinctId"`
	Status      string                  `json:"status"`
	RequestedBy string                  `json:"requestedBy"`
	CreatedAt   time.Time               `json:"createdAt"`
	UpdatedAt   time.Time               `json:"updatedAt"`
	CompletedAt *time.Time              `json:"completedAt,omitempty"`
	Stores      []DeletionStoreProgress `json:"stores"`
}

const deletionRequestColumns = `id, project_id, workspace_id, distinct_id, status, requested_by,
	stores, created_at, updated_at, completed_at`

func scanDeletionRequest(row pgx.Row) (DeletionRequest, error) {
	var out DeletionRequest
	var rawStores []byte
	err := row.Scan(&out.ID, &out.ProjectID, &out.WorkspaceID, &out.DistinctID, &out.Status,
		&out.RequestedBy, &rawStores, &out.CreatedAt, &out.UpdatedAt, &out.CompletedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return DeletionRequest{}, ErrNotFound
	}
	if err != nil {
		return DeletionRequest{}, err
	}
	out.Stores = []DeletionStoreProgress{}
	if len(rawStores) > 0 {
		if err := json.Unmarshal(rawStores, &out.Stores); err != nil {
			return DeletionRequest{}, err
		}
	}
	if out.Stores == nil {
		out.Stores = []DeletionStoreProgress{}
	}
	return out, nil
}

func validDeletionStoreListID(v string) bool {
	if strings.ContainsRune(v, 0) {
		return false
	}
	n := utf8.RuneCountInString(v)
	return n >= 1 && n <= 200
}

// CreateDeletionRequest inserts one pending request for the resolved project.
func (s *Store) CreateDeletionRequest(ctx context.Context, req DeletionRequest) (DeletionRequest, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return DeletionRequest{}, err
	}
	workspaceID, err := s.workspaceOfProject(ctx, projectID)
	if err != nil {
		return DeletionRequest{}, err
	}
	req.DistinctID = strings.TrimSpace(req.DistinctID)
	if !validDeletionStoreListID(req.DistinctID) {
		return DeletionRequest{}, ErrInvalid
	}
	if req.ID == "" {
		req.ID = id.New("del")
	}
	if req.Status == "" {
		req.Status = "pending"
	}
	if req.Stores == nil {
		req.Stores = []DeletionStoreProgress{}
	}
	rawStores, err := json.Marshal(req.Stores)
	if err != nil {
		return DeletionRequest{}, err
	}
	out, err := scanDeletionRequest(s.db.QueryRow(ctx, `
		INSERT INTO deletion_requests
			(id, project_id, workspace_id, distinct_id, status, requested_by, stores)
		VALUES ($1, $2, $3, $4, $5, $6, $7::jsonb)
		RETURNING `+deletionRequestColumns,
		req.ID, projectID, workspaceID, req.DistinctID, req.Status, strings.TrimSpace(req.RequestedBy), string(rawStores)))
	if err != nil {
		return DeletionRequest{}, err
	}
	return out, nil
}

// UpdateDeletionRequest saves status, per-store progress, and completion time
// for one request in the resolved project.
func (s *Store) UpdateDeletionRequest(ctx context.Context, req DeletionRequest) (DeletionRequest, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return DeletionRequest{}, err
	}
	if strings.TrimSpace(req.ID) == "" {
		return DeletionRequest{}, ErrInvalid
	}
	if req.Stores == nil {
		req.Stores = []DeletionStoreProgress{}
	}
	rawStores, err := json.Marshal(req.Stores)
	if err != nil {
		return DeletionRequest{}, err
	}
	out, err := scanDeletionRequest(s.db.QueryRow(ctx, `
		UPDATE deletion_requests
		SET status = $3, stores = $4::jsonb, updated_at = now(), completed_at = $5
		WHERE id = $1 AND project_id = $2
		RETURNING `+deletionRequestColumns,
		req.ID, projectID, req.Status, string(rawStores), req.CompletedAt))
	if err != nil {
		return DeletionRequest{}, err
	}
	return out, nil
}

// GetDeletionRequest loads one request only from the resolved project.
func (s *Store) GetDeletionRequest(ctx context.Context, requestID string) (DeletionRequest, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return DeletionRequest{}, err
	}
	return scanDeletionRequest(s.db.QueryRow(ctx, `
		SELECT `+deletionRequestColumns+`
		FROM deletion_requests
		WHERE id = $1 AND project_id = $2`, strings.TrimSpace(requestID), projectID))
}

// ListDeletionRequests returns recent deletion requests in the resolved project.
func (s *Store) ListDeletionRequests(ctx context.Context) ([]DeletionRequest, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT `+deletionRequestColumns+`
		FROM deletion_requests
		WHERE project_id = $1
		ORDER BY created_at DESC, id DESC
		LIMIT 200`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DeletionRequest{}
	for rows.Next() {
		req, err := scanDeletionRequest(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, req)
	}
	return out, rows.Err()
}

package store

import (
	"context"
	"encoding/hex"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// MaxErrorAttachmentBytes is the largest Sentry attachment stored in the blob
// path. The receiver refuses larger items.
const MaxErrorAttachmentBytes = 10 << 20

// ErrorAttachment is metadata for one stored Sentry attachment blob. BlobPath
// is relative to the server data directory and never leaves the server.
type ErrorAttachment struct {
	ID             string    `json:"id"`
	ProjectID      string    `json:"projectId"`
	IssueID        *string   `json:"issueId,omitempty"`
	EventID        string    `json:"eventId"`
	Filename       string    `json:"filename"`
	ContentType    string    `json:"contentType"`
	AttachmentType string    `json:"attachmentType,omitempty"`
	SizeBytes      int64     `json:"sizeBytes"`
	SHA256         string    `json:"sha256"`
	BlobPath       string    `json:"-"`
	CreatedAt      time.Time `json:"createdAt"`
}

// ErrorAttachmentInput carries the metadata and blob location for one stored
// attachment. The drainer writes the blob before calling SaveErrorAttachment.
type ErrorAttachmentInput struct {
	EventID        string
	Filename       string
	ContentType    string
	AttachmentType string
	SizeBytes      int64
	SHA256         string
	BlobPath       string
}

const errorAttachmentColumns = `id, project_id, issue_id, event_id, filename, content_type,
	attachment_type, size_bytes, sha256, blob_path, created_at`

func scanErrorAttachment(row interface{ Scan(...any) error }) (ErrorAttachment, error) {
	var a ErrorAttachment
	err := row.Scan(&a.ID, &a.ProjectID, &a.IssueID, &a.EventID, &a.Filename, &a.ContentType,
		&a.AttachmentType, &a.SizeBytes, &a.SHA256, &a.BlobPath, &a.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrorAttachment{}, ErrNotFound
	}
	return a, err
}

func validSHA256Hex(s string) bool {
	if len(s) != 64 {
		return false
	}
	_, err := hex.DecodeString(s)
	return err == nil
}

// SaveErrorAttachment stores attachment metadata for the current project. It
// links to an issue when the event was already stored; a retry of the same
// event attachment returns the existing row without duplicating metadata.
func (s *Store) SaveErrorAttachment(ctx context.Context, in ErrorAttachmentInput) (ErrorAttachment, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorAttachment{}, err
	}
	in.EventID = strings.TrimSpace(in.EventID)
	in.Filename = strings.TrimSpace(in.Filename)
	in.ContentType = strings.TrimSpace(in.ContentType)
	in.AttachmentType = strings.TrimSpace(in.AttachmentType)
	in.SHA256 = strings.ToLower(strings.TrimSpace(in.SHA256))
	in.BlobPath = strings.TrimSpace(in.BlobPath)
	if in.EventID == "" || utf8.RuneCountInString(in.EventID) > 200 ||
		in.Filename == "" || utf8.RuneCountInString(in.Filename) > 200 ||
		!validSHA256Hex(in.SHA256) || in.BlobPath == "" || len(in.BlobPath) > 500 ||
		in.SizeBytes < 0 || in.SizeBytes > MaxErrorAttachmentBytes {
		return ErrorAttachment{}, ErrInvalid
	}
	if in.ContentType == "" {
		in.ContentType = "application/octet-stream"
	}
	if utf8.RuneCountInString(in.ContentType) > 120 {
		in.ContentType = "application/octet-stream"
	}
	if utf8.RuneCountInString(in.AttachmentType) > 80 {
		in.AttachmentType = ""
	}
	var issueID *string
	var idValue string
	err = s.db.QueryRow(ctx, `SELECT issue_id FROM error_event_ids WHERE project_id = $1 AND event_id = $2`, projectID, in.EventID).Scan(&idValue)
	if err == nil {
		issueID = &idValue
	} else if !errors.Is(err, pgx.ErrNoRows) {
		return ErrorAttachment{}, err
	}
	row := s.db.QueryRow(ctx, `
		INSERT INTO error_attachments
			(id, project_id, issue_id, event_id, filename, content_type, attachment_type, size_bytes, sha256, blob_path)
		VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10)
		ON CONFLICT (project_id, event_id, filename, sha256) DO UPDATE SET
			blob_path = EXCLUDED.blob_path,
			size_bytes = EXCLUDED.size_bytes,
			issue_id = COALESCE(error_attachments.issue_id, EXCLUDED.issue_id)
		RETURNING `+errorAttachmentColumns,
		id.New("errat"), projectID, issueID, in.EventID, in.Filename, in.ContentType,
		in.AttachmentType, in.SizeBytes, in.SHA256, in.BlobPath)
	return scanErrorAttachment(row)
}

// ListErrorAttachments lists attachment metadata for one issue in the current
// project, newest first.
func (s *Store) ListErrorAttachments(ctx context.Context, issueID string) ([]ErrorAttachment, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+errorAttachmentColumns+` FROM error_attachments
		WHERE project_id = $1 AND issue_id = $2 ORDER BY created_at DESC, id`, projectID, issueID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []ErrorAttachment{}
	for rows.Next() {
		a, err := scanErrorAttachment(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, a)
	}
	return out, rows.Err()
}

// GetErrorAttachment loads one attachment row for the current project.
func (s *Store) GetErrorAttachment(ctx context.Context, attachmentID string) (ErrorAttachment, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return ErrorAttachment{}, err
	}
	return scanErrorAttachment(s.db.QueryRow(ctx, `SELECT `+errorAttachmentColumns+`
		FROM error_attachments WHERE id = $1 AND project_id = $2`, attachmentID, projectID))
}

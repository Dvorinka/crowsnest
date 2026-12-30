package store

import (
	"context"
	"errors"
	"strings"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// StatusPageSubscriber is a customer email subscribed to one public status
// page. Token hashes are never returned by the API.
type StatusPageSubscriber struct {
	ID                   string     `json:"id"`
	ProjectID            string     `json:"-"`
	StatusPageID         string     `json:"-"`
	Email                string     `json:"email"`
	ConfirmedAt          *time.Time `json:"confirmedAt"`
	ConfirmTokenHash     string     `json:"-"`
	UnsubscribeTokenHash string     `json:"-"`
	CreatedAt            time.Time  `json:"createdAt"`
	UpdatedAt            time.Time  `json:"updatedAt"`
}

const statusPageSubscriberColumns = `id, project_id, status_page_id, email, confirmed_at, confirm_token_hash, unsubscribe_token_hash, created_at, updated_at`

func scanStatusPageSubscriber(row pgx.Row) (StatusPageSubscriber, error) {
	var sub StatusPageSubscriber
	err := row.Scan(&sub.ID, &sub.ProjectID, &sub.StatusPageID, &sub.Email, &sub.ConfirmedAt,
		&sub.ConfirmTokenHash, &sub.UnsubscribeTokenHash, &sub.CreatedAt, &sub.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return StatusPageSubscriber{}, ErrNotFound
	}
	return sub, err
}

// SubscribeStatusPage adds or refreshes a subscriber for a page in the resolved
// project. A confirmed subscriber stays confirmed when resubscribed.
func (s *Store) SubscribeStatusPage(ctx context.Context, pageID, email, confirmTokenHash string, confirmNow bool) (StatusPageSubscriber, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return StatusPageSubscriber{}, err
	}
	email = strings.ToLower(strings.TrimSpace(email))
	var exists bool
	if err := s.db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM status_pages WHERE id = $1 AND project_id = $2)`, pageID, projectID).Scan(&exists); err != nil {
		return StatusPageSubscriber{}, err
	}
	if !exists {
		return StatusPageSubscriber{}, ErrNotFound
	}
	sub, err := scanStatusPageSubscriber(s.db.QueryRow(ctx, `
		INSERT INTO status_page_subscribers
			(id, project_id, status_page_id, email, confirmed_at, confirm_token_hash, unsubscribe_token_hash)
		VALUES ($1, $2, $3, $4, CASE WHEN $5 THEN now() ELSE NULL END, $6, '')
		ON CONFLICT (status_page_id, email) DO UPDATE SET
			confirm_token_hash = EXCLUDED.confirm_token_hash,
			confirmed_at = CASE WHEN status_page_subscribers.confirmed_at IS NOT NULL
				THEN status_page_subscribers.confirmed_at ELSE EXCLUDED.confirmed_at END,
			updated_at = now()
		RETURNING `+statusPageSubscriberColumns,
		id.New("sps"), projectID, pageID, email, confirmNow, confirmTokenHash))
	if err != nil {
		return StatusPageSubscriber{}, err
	}
	return sub, nil
}

// ListStatusPageSubscribers lists subscribers for one page in the resolved project.
func (s *Store) ListStatusPageSubscribers(ctx context.Context, pageID string) ([]StatusPageSubscriber, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+statusPageSubscriberColumns+`
		FROM status_page_subscribers WHERE project_id = $1 AND status_page_id = $2
		ORDER BY created_at DESC, id`, projectID, pageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusPageSubscriber{}
	for rows.Next() {
		sub, err := scanStatusPageSubscriber(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// ConfirmedStatusPageSubscribers returns only double opt-in/confirmed emails.
func (s *Store) ConfirmedStatusPageSubscribers(ctx context.Context, pageID string) ([]StatusPageSubscriber, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+statusPageSubscriberColumns+`
		FROM status_page_subscribers
		WHERE project_id = $1 AND status_page_id = $2 AND confirmed_at IS NOT NULL
		ORDER BY id`, projectID, pageID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []StatusPageSubscriber{}
	for rows.Next() {
		sub, err := scanStatusPageSubscriber(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

// DeleteStatusPageSubscriber removes one subscriber scoped to the page and project.
func (s *Store) DeleteStatusPageSubscriber(ctx context.Context, pageID, subscriberID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `DELETE FROM status_page_subscribers
		WHERE id = $1 AND status_page_id = $2 AND project_id = $3`, subscriberID, pageID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ConfirmStatusPageSubscriber confirms a pending subscription by token hash and
// returns the subscriber email.
func (s *Store) ConfirmStatusPageSubscriber(ctx context.Context, pageID, tokenHash string) (string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return "", err
	}
	var email string
	err = s.db.QueryRow(ctx, `UPDATE status_page_subscribers
		SET confirmed_at = now(), confirm_token_hash = '', updated_at = now()
		WHERE status_page_id = $1 AND project_id = $2 AND confirm_token_hash = $3
			AND confirm_token_hash <> '' AND confirmed_at IS NULL
		RETURNING email`, pageID, projectID, tokenHash).Scan(&email)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return email, err
}

// RecordStatusPageNotification claims one notification audit row for a page.
// Returning false means the same (page, kind, subject) was already recorded.
func (s *Store) RecordStatusPageNotification(ctx context.Context, pageID, kind, subjectID string, delivered, skipped int, errMsg string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	if len(errMsg) > 500 {
		errMsg = errMsg[:500]
	}
	tag, err := s.db.Exec(ctx, `INSERT INTO status_page_notifications
		(project_id, status_page_id, kind, subject_id, delivered, skipped, error)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (status_page_id, kind, subject_id) DO NOTHING`,
		projectID, pageID, kind, subjectID, delivered, skipped, errMsg)
	if err != nil {
		return false, err
	}
	return tag.RowsAffected() > 0, nil
}

// StatusPageNotificationRecorded reports whether a notification audit row exists.
func (s *Store) StatusPageNotificationRecorded(ctx context.Context, pageID, kind, subjectID string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	var exists bool
	err = s.db.QueryRow(ctx, `SELECT EXISTS (
		SELECT 1 FROM status_page_notifications
		WHERE project_id = $1 AND status_page_id = $2 AND kind = $3 AND subject_id = $4)`,
		projectID, pageID, kind, subjectID).Scan(&exists)
	return exists, err
}

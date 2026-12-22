package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/notify"
)

type WebPushSubscription struct {
	ID          string     `json:"id"`
	WorkspaceID string     `json:"-"`
	UserID      string     `json:"userId"`
	Endpoint    string     `json:"endpoint"`
	P256DH      string     `json:"-"`
	Auth        string     `json:"-"`
	UserAgent   string     `json:"userAgent"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
}

const webPushColumns = `id, workspace_id, user_id, endpoint, p256dh, auth, user_agent, created_at, last_used_at, revoked_at`

func scanWebPushSubscription(row pgx.Row) (WebPushSubscription, error) {
	var sub WebPushSubscription
	err := row.Scan(&sub.ID, &sub.WorkspaceID, &sub.UserID, &sub.Endpoint, &sub.P256DH, &sub.Auth, &sub.UserAgent, &sub.CreatedAt, &sub.LastUsedAt, &sub.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return WebPushSubscription{}, ErrNotFound
	}
	return sub, err
}

// GetOrCreateVAPIDKeys returns the instance VAPID key pair, generating and
// persisting one atomically on first use.
func (s *Store) GetOrCreateVAPIDKeys(ctx context.Context) (pub, priv string, err error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return "", "", err
	}
	defer tx.Rollback(ctx)
	if err := tx.QueryRow(ctx, `SELECT vapid_public_key, vapid_private_key FROM settings WHERE id = 1 FOR UPDATE`).Scan(&pub, &priv); err != nil {
		return "", "", err
	}
	if pub == "" || priv == "" {
		keys, err := notify.GenerateVAPIDKeys()
		if err != nil {
			return "", "", err
		}
		pub, priv = keys.PublicKey, keys.PrivateKey
		if _, err := tx.Exec(ctx, `UPDATE settings SET vapid_public_key = $1, vapid_private_key = $2 WHERE id = 1`, pub, priv); err != nil {
			return "", "", err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return "", "", err
	}
	return pub, priv, nil
}

func (s *Store) UpsertWebPushSubscription(ctx context.Context, userID, endpoint, p256dh, auth, userAgent string) (WebPushSubscription, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return WebPushSubscription{}, err
	}
	subID := id.New("wps")
	return scanWebPushSubscription(s.db.QueryRow(ctx, `
		INSERT INTO web_push_subscriptions (id, workspace_id, user_id, endpoint, p256dh, auth, user_agent)
		VALUES ($1, $2, $3, $4, $5, $6, $7)
		ON CONFLICT (workspace_id, user_id, endpoint) DO UPDATE SET
			p256dh = EXCLUDED.p256dh,
			auth = EXCLUDED.auth,
			user_agent = EXCLUDED.user_agent,
			revoked_at = NULL
		RETURNING `+webPushColumns, subID, workspaceID, userID, endpoint, p256dh, auth, userAgent))
}

func (s *Store) ListWebPushSubscriptions(ctx context.Context, userID string) ([]WebPushSubscription, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `
		SELECT `+webPushColumns+`
		FROM web_push_subscriptions
		WHERE workspace_id = $1 AND user_id = $2 AND revoked_at IS NULL
		ORDER BY created_at DESC`, workspaceID, userID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WebPushSubscription{}
	for rows.Next() {
		sub, err := scanWebPushSubscription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (s *Store) ActiveWebPushSubscriptions(ctx context.Context, target string) ([]WebPushSubscription, error) {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return nil, err
	}
	var rows pgx.Rows
	if target == "workspace" {
		rows, err = s.db.Query(ctx, `
			SELECT `+webPushColumns+`
			FROM web_push_subscriptions
			WHERE workspace_id = $1 AND revoked_at IS NULL
			ORDER BY created_at`, workspaceID)
	} else {
		rows, err = s.db.Query(ctx, `
			SELECT `+webPushColumns+`
			FROM web_push_subscriptions
			WHERE workspace_id = $1 AND user_id = $2 AND revoked_at IS NULL
			ORDER BY created_at`, workspaceID, target)
	}
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []WebPushSubscription{}
	for rows.Next() {
		sub, err := scanWebPushSubscription(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sub)
	}
	return out, rows.Err()
}

func (s *Store) RevokeWebPushSubscription(ctx context.Context, subID, userID string) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE web_push_subscriptions
		SET revoked_at = now()
		WHERE id = $1 AND workspace_id = $2 AND revoked_at IS NULL
		  AND ($3 = '' OR user_id = $3)`, subID, workspaceID, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) TouchWebPushSubscription(ctx context.Context, subID string) error {
	workspaceID, err := s.workspaceFor(ctx)
	if err != nil {
		return err
	}
	_, err = s.db.Exec(ctx, `UPDATE web_push_subscriptions SET last_used_at = now() WHERE id = $1 AND workspace_id = $2`, subID, workspaceID)
	return err
}

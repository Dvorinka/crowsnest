package store

import (
	"context"
	"errors"
	"fmt"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

type User struct {
	ID            string    `json:"id"`
	Email         string    `json:"email"`
	Name          string    `json:"name"`
	PasswordHash  string    `json:"-"`
	Role          string    `json:"role"`
	OIDCSubject   string    `json:"oidcSubject,omitempty"`
	LastProjectID string    `json:"-"`
	CreatedAt     time.Time `json:"createdAt"`
}

type Session struct {
	ID        string
	UserID    string
	TokenHash []byte
	CSRFToken string
	ExpiresAt time.Time
}

type APIKey struct {
	ID          string     `json:"id"`
	UserID      string     `json:"-"`
	WorkspaceID string     `json:"-"`
	ProjectID   string     `json:"-"`
	Name        string     `json:"name"`
	Prefix      string     `json:"prefix"`
	Scopes      []string   `json:"scopes"`
	CreatedAt   time.Time  `json:"createdAt"`
	LastUsedAt  *time.Time `json:"lastUsedAt,omitempty"`
	RevokedAt   *time.Time `json:"revokedAt,omitempty"`
}

func (s *Store) CountUsers(ctx context.Context) (int, error) {
	var n int
	err := s.db.QueryRow(ctx, `SELECT count(*) FROM users`).Scan(&n)
	return n, err
}

type userStoreExecutor interface {
	QueryRow(context.Context, string, ...any) pgx.Row
	Exec(context.Context, string, ...any) (pgconn.CommandTag, error)
}

func ensureDefaultMembership(ctx context.Context, db userStoreExecutor, userID, role string) (bool, error) {
	var exists bool
	if err := db.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM workspace WHERE id = 'ws_default') AND EXISTS (SELECT 1 FROM project WHERE id = 'proj_default')`).Scan(&exists); err != nil {
		return false, err
	}
	if !exists {
		return false, nil
	}
	if _, err := db.Exec(ctx, `
		INSERT INTO workspace_member (workspace_id, user_id, role)
		SELECT 'ws_default', $1, $2
		ON CONFLICT (workspace_id, user_id) DO NOTHING`, userID, role); err != nil {
		return false, err
	}
	if _, err := db.Exec(ctx, `UPDATE users SET last_project_id = 'proj_default' WHERE id = $1`, userID); err != nil {
		return false, err
	}
	return true, nil
}

func (s *Store) CreateOwner(ctx context.Context, email, name, passwordHash string) (User, error) {
	tx, err := s.db.BeginTx(ctx, pgx.TxOptions{IsoLevel: pgx.ReadCommitted})
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx)
	// Serialize setup across processes before checking the fresh count.
	if _, err := tx.Exec(ctx, "LOCK TABLE users IN SHARE ROW EXCLUSIVE MODE"); err != nil {
		return User{}, err
	}
	var exists bool
	if err := tx.QueryRow(ctx, "SELECT EXISTS (SELECT 1 FROM users)").Scan(&exists); err != nil {
		return User{}, err
	}
	if exists {
		return User{}, ErrExists
	}
	u, err := createUser(ctx, tx, email, name, passwordHash, "owner")
	if err != nil {
		return User{}, err
	}
	hasDefault, err := ensureDefaultMembership(ctx, tx, u.ID, u.Role)
	if err != nil {
		return User{}, err
	}
	if hasDefault {
		u.LastProjectID = DefaultProjectID
		// Enable Core modules on a brand-new install where no module has been switched on yet.
		var anyEnabled bool
		if err := tx.QueryRow(ctx, `SELECT EXISTS (SELECT 1 FROM project_module WHERE project_id = 'proj_default' AND enabled = true)`).Scan(&anyEnabled); err != nil {
			return User{}, err
		}
		if !anyEnabled {
			if _, err := tx.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module IN ('uptime', 'domains', 'status_pages')`); err != nil {
				return User{}, err
			}
		}
	}
	return u, tx.Commit(ctx)
}

func (s *Store) CreateUser(ctx context.Context, email, name, passwordHash, role string) (User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx)
	u, err := createUser(ctx, tx, email, name, passwordHash, role)
	if err != nil {
		return User{}, err
	}
	hasDefault, err := ensureDefaultMembership(ctx, tx, u.ID, u.Role)
	if err != nil {
		return User{}, err
	}
	if hasDefault {
		u.LastProjectID = DefaultProjectID
	}
	return u, tx.Commit(ctx)
}

func createUser(ctx context.Context, db userStoreExecutor, email, name, passwordHash, role string) (User, error) {
	u := User{ID: id.New("usr"), Email: email, Name: name, PasswordHash: passwordHash, Role: role}
	err := db.QueryRow(ctx, `
		INSERT INTO users (id, email, name, password_hash, role, oidc_subject)
		VALUES ($1, $2, $3, $4, $5, NULLIF($6, ''))
		RETURNING created_at`, u.ID, u.Email, u.Name, u.PasswordHash, u.Role, u.OIDCSubject).Scan(&u.CreatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			return User{}, ErrExists
		}
		return User{}, fmt.Errorf("create user: %w", err)
	}
	return u, nil
}

func (s *Store) ListUsers(ctx context.Context) ([]User, error) {
	rows, err := s.db.Query(ctx, `SELECT id, email, name, password_hash, role, COALESCE(oidc_subject, ''), COALESCE(last_project_id, ''), created_at FROM users ORDER BY email`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	users := []User{}
	for rows.Next() {
		var u User
		if err := rows.Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &u.OIDCSubject, &u.LastProjectID, &u.CreatedAt); err != nil {
			return nil, err
		}
		users = append(users, u)
	}
	return users, rows.Err()
}

func (s *Store) UpdateUserRole(ctx context.Context, userID, role string) (User, error) {
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return User{}, err
	}
	defer tx.Rollback(ctx)
	u, err := scanUser(tx.QueryRow(ctx, `
		SELECT id, email, name, password_hash, role, COALESCE(oidc_subject, ''), COALESCE(last_project_id, ''), created_at
		FROM users WHERE id = $1 AND role <> 'owner' FOR UPDATE`, userID))
	if err != nil {
		return User{}, err
	}
	if u.Role == role {
		return u, nil
	}
	if _, err := tx.Exec(ctx, `UPDATE users SET role = $2 WHERE id = $1`, userID, role); err != nil {
		return User{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE workspace_member SET role = $2 WHERE user_id = $1 AND workspace_id = 'ws_default'`, userID, role); err != nil {
		return User{}, err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM sessions WHERE user_id = $1`, userID); err != nil {
		return User{}, err
	}
	if _, err := tx.Exec(ctx, `UPDATE api_keys SET revoked_at = now() WHERE user_id = $1 AND revoked_at IS NULL`, userID); err != nil {
		return User{}, err
	}
	u.Role = role
	return u, tx.Commit(ctx)
}

func (s *Store) DeleteUser(ctx context.Context, userID string) error {
	tag, err := s.db.Exec(ctx, `DELETE FROM users WHERE id = $1 AND role <> 'owner'`, userID)
	if err == nil && tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return err
}

func scanUser(row pgx.Row) (User, error) {
	var u User
	err := row.Scan(&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &u.OIDCSubject, &u.LastProjectID, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, ErrNotFound
	}
	return u, err
}

func (s *Store) UserByEmail(ctx context.Context, email string) (User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT id, email, name, password_hash, role, COALESCE(oidc_subject, ''), COALESCE(last_project_id, ''), created_at FROM users WHERE email = $1`, email))
}

func (s *Store) UserByID(ctx context.Context, userID string) (User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT id, email, name, password_hash, role, COALESCE(oidc_subject, ''), COALESCE(last_project_id, ''), created_at FROM users WHERE id = $1`, userID))
}

func (s *Store) UserByOIDCSubject(ctx context.Context, subject string) (User, error) {
	return scanUser(s.db.QueryRow(ctx, `SELECT id, email, name, password_hash, role, COALESCE(oidc_subject, ''), COALESCE(last_project_id, ''), created_at FROM users WHERE oidc_subject = $1`, subject))
}

func (s *Store) LinkOIDC(ctx context.Context, userID, subject string) error {
	tag, err := s.db.Exec(ctx, `UPDATE users SET oidc_subject = $2 WHERE id = $1 AND (oidc_subject IS NULL OR oidc_subject = $2)`, userID, subject)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) UnlinkOIDC(ctx context.Context, userID string) error {
	tag, err := s.db.Exec(ctx, `UPDATE users SET oidc_subject = NULL WHERE id = $1`, userID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

func (s *Store) CreateSession(ctx context.Context, userID string, tokenHash []byte, csrf string, ttl time.Duration) (Session, error) {
	sess := Session{ID: id.New("ses"), UserID: userID, TokenHash: tokenHash, CSRFToken: csrf, ExpiresAt: time.Now().Add(ttl)}
	_, err := s.db.Exec(ctx, `
		INSERT INTO sessions (id, user_id, token_hash, csrf_token, expires_at)
		VALUES ($1, $2, $3, $4, $5)`, sess.ID, sess.UserID, sess.TokenHash, sess.CSRFToken, sess.ExpiresAt)
	return sess, err
}

func (s *Store) SessionByTokenHash(ctx context.Context, hash []byte) (Session, User, error) {
	var sess Session
	var u User
	err := s.db.QueryRow(ctx, `
		SELECT s.id, s.user_id, s.token_hash, s.csrf_token, s.expires_at,
		       u.id, u.email, u.name, u.password_hash, u.role, COALESCE(u.last_project_id, ''), u.created_at
		FROM sessions s JOIN users u ON u.id = s.user_id
		WHERE s.token_hash = $1 AND s.expires_at > now()`, hash).
		Scan(&sess.ID, &sess.UserID, &sess.TokenHash, &sess.CSRFToken, &sess.ExpiresAt,
			&u.ID, &u.Email, &u.Name, &u.PasswordHash, &u.Role, &u.LastProjectID, &u.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return Session{}, User{}, ErrNotFound
	}
	if err != nil {
		return Session{}, User{}, err
	}
	_, _ = s.db.Exec(ctx, `UPDATE sessions SET last_seen_at = now() WHERE id = $1`, sess.ID)
	return sess, u, nil
}

func (s *Store) DeleteSession(ctx context.Context, hash []byte) error {
	_, err := s.db.Exec(ctx, `DELETE FROM sessions WHERE token_hash = $1`, hash)
	return err
}

func (s *Store) CreateAPIKey(ctx context.Context, userID, workspaceID string, projectID *string, name, prefix string, hash []byte, scopes []string) (APIKey, error) {
	k := APIKey{ID: id.New("key"), UserID: userID, WorkspaceID: workspaceID, Name: name, Prefix: prefix, Scopes: scopes}
	var projectValue any
	if projectID != nil {
		k.ProjectID = *projectID
		projectValue = *projectID
	}
	err := s.db.QueryRow(ctx, `
		INSERT INTO api_keys (id, user_id, name, prefix, token_hash, scopes, workspace_id, project_id)
		SELECT $1, $2, $3, $4, $5, $6, $7, $8::text
		WHERE EXISTS (SELECT 1 FROM workspace_member WHERE workspace_id = $7 AND user_id = $2)
		  AND ($8::text IS NULL OR EXISTS (SELECT 1 FROM project WHERE id = $8 AND workspace_id = $7))
		RETURNING created_at`, k.ID, k.UserID, k.Name, k.Prefix, hash, k.Scopes, k.WorkspaceID, projectValue).
		Scan(&k.CreatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return APIKey{}, ErrNotFound
	}
	return k, err
}

func (s *Store) AuthenticateAPIKey(ctx context.Context, hash []byte) (APIKey, error) {
	var k APIKey
	err := s.db.QueryRow(ctx, `
		SELECT id, user_id, workspace_id, COALESCE(project_id, ''), name, prefix, scopes, created_at, last_used_at, revoked_at
		FROM api_keys WHERE token_hash = $1 AND revoked_at IS NULL`, hash).
		Scan(&k.ID, &k.UserID, &k.WorkspaceID, &k.ProjectID, &k.Name, &k.Prefix, &k.Scopes, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return APIKey{}, ErrNotFound
	}
	if err != nil {
		return APIKey{}, err
	}
	_, _ = s.db.Exec(ctx, `UPDATE api_keys SET last_used_at = now() WHERE id = $1`, k.ID)
	return k, nil
}

func (s *Store) ListAPIKeys(ctx context.Context, userID, workspaceID string) ([]APIKey, error) {
	rows, err := s.db.Query(ctx, `
		SELECT id, user_id, workspace_id, COALESCE(project_id, ''), name, prefix, scopes, created_at, last_used_at, revoked_at
		FROM api_keys WHERE user_id = $1 AND workspace_id = $2 ORDER BY created_at DESC`, userID, workspaceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	var out []APIKey
	for rows.Next() {
		var k APIKey
		if err := rows.Scan(&k.ID, &k.UserID, &k.WorkspaceID, &k.ProjectID, &k.Name, &k.Prefix, &k.Scopes, &k.CreatedAt, &k.LastUsedAt, &k.RevokedAt); err != nil {
			return nil, err
		}
		out = append(out, k)
	}
	return out, rows.Err()
}

func (s *Store) RevokeAPIKey(ctx context.Context, userID, workspaceID, keyID string) error {
	tag, err := s.db.Exec(ctx, `UPDATE api_keys SET revoked_at = now() WHERE id = $1 AND user_id = $2 AND workspace_id = $3 AND revoked_at IS NULL`, keyID, userID, workspaceID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

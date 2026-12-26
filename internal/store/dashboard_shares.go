package store

import (
	"context"
	"crypto/rand"
	"crypto/sha256"
	"encoding/base64"
	"encoding/json"
	"errors"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/jackc/pgx/v5"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// DashboardShare is one revocable read-only dashboard share link. The plaintext
// token is only returned when it is created; only its SHA-256 hash is stored.
type DashboardShare struct {
	ID          string            `json:"id"`
	ProjectID   string            `json:"projectId"`
	DashboardID string            `json:"dashboardId"`
	Label       string            `json:"label"`
	TokenPrefix string            `json:"tokenPrefix"`
	Variables   map[string]string `json:"variables"`
	CreatedBy   string            `json:"createdBy"`
	CreatedAt   time.Time         `json:"createdAt"`
	RevokedAt   *time.Time        `json:"revokedAt,omitempty"`
	LastUsedAt  *time.Time        `json:"lastUsedAt,omitempty"`
}

const dashboardShareColumns = `id, project_id, dashboard_id, label, token_prefix, variables, created_by, created_at, revoked_at, last_used_at`

func scanDashboardShare(row interface{ Scan(...any) error }) (DashboardShare, error) {
	var sh DashboardShare
	var varsRaw []byte
	err := row.Scan(&sh.ID, &sh.ProjectID, &sh.DashboardID, &sh.Label, &sh.TokenPrefix,
		&varsRaw, &sh.CreatedBy, &sh.CreatedAt, &sh.RevokedAt, &sh.LastUsedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return DashboardShare{}, ErrNotFound
	}
	if err != nil {
		return DashboardShare{}, err
	}
	sh.Variables = map[string]string{}
	if len(varsRaw) > 0 {
		_ = json.Unmarshal(varsRaw, &sh.Variables)
	}
	return sh, nil
}

func hashDashboardShareToken(token string) []byte {
	sum := sha256.Sum256([]byte(token))
	return sum[:]
}

// CreateDashboardShare creates a share token fixed to the dashboard's project
// and stored variables. It returns the plaintext token once.
func (s *Store) CreateDashboardShare(ctx context.Context, dashboardID, label string, variables map[string]string, createdBy string) (DashboardShare, string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return DashboardShare{}, "", err
	}
	label = strings.TrimSpace(label)
	if utf8.RuneCountInString(label) > 120 || utf8.RuneCountInString(createdBy) > 120 {
		return DashboardShare{}, "", ErrInvalid
	}
	if len(variables) > 32 {
		return DashboardShare{}, "", ErrInvalid
	}
	cleanVars := map[string]string{}
	for k, v := range variables {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k == "" || utf8.RuneCountInString(k) > 64 || utf8.RuneCountInString(v) > 200 {
			return DashboardShare{}, "", ErrInvalid
		}
		cleanVars[k] = v
	}
	dashboard, err := s.GetDashboard(ctx, dashboardID)
	if err != nil {
		return DashboardShare{}, "", err
	}
	// Every override must name a variable defined on this board.
	defined := map[string]bool{}
	for _, v := range dashboard.Variables {
		defined[v.Name] = true
	}
	for k := range cleanVars {
		if !defined[k] {
			return DashboardShare{}, "", ErrInvalid
		}
	}
	var count int
	if err := s.db.QueryRow(ctx, `SELECT count(*) FROM dashboard_shares WHERE dashboard_id = $1 AND revoked_at IS NULL`, dashboardID).Scan(&count); err != nil {
		return DashboardShare{}, "", err
	}
	if count >= 20 {
		return DashboardShare{}, "", ErrInvalid
	}
	buf := make([]byte, 24)
	if _, err := rand.Read(buf); err != nil {
		return DashboardShare{}, "", err
	}
	token := base64.RawURLEncoding.EncodeToString(buf)
	hash := hashDashboardShareToken(token)
	varsJSON, _ := json.Marshal(cleanVars)
	sh, err := scanDashboardShare(s.db.QueryRow(ctx, `
		INSERT INTO dashboard_shares (id, project_id, dashboard_id, label, token_hash, token_prefix, variables, created_by)
		VALUES ($1,$2,$3,$4,$5,$6,$7::jsonb,$8)
		RETURNING `+dashboardShareColumns,
		id.New("dshs"), projectID, dashboardID, label, hash, token[:8], string(varsJSON), strings.TrimSpace(createdBy)))
	if err != nil {
		return DashboardShare{}, "", err
	}
	return sh, token, nil
}

// ListDashboardShares lists shares for one dashboard in the current project.
func (s *Store) ListDashboardShares(ctx context.Context, dashboardID string) ([]DashboardShare, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+dashboardShareColumns+` FROM dashboard_shares
		WHERE project_id = $1 AND dashboard_id = $2 ORDER BY created_at DESC, id`, projectID, dashboardID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []DashboardShare{}
	for rows.Next() {
		sh, err := scanDashboardShare(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, sh)
	}
	return out, rows.Err()
}

// RevokeDashboardShare invalidates a share so open viewers are refused at
// their next refresh.
func (s *Store) RevokeDashboardShare(ctx context.Context, shareID string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `UPDATE dashboard_shares SET revoked_at = now()
		WHERE id = $1 AND project_id = $2 AND revoked_at IS NULL`, shareID, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// ResolveDashboardShare looks up an active share token without a tenant
// context, returning the share, its project's dashboard and effective
// variables. Revoked or unknown tokens return ErrNotFound.
func (s *Store) ResolveDashboardShare(ctx context.Context, token string) (DashboardShare, Dashboard, error) {
	token = strings.TrimSpace(token)
	if token == "" || len(token) > 128 {
		return DashboardShare{}, Dashboard{}, ErrNotFound
	}
	hash := hashDashboardShareToken(token)
	sh, err := scanDashboardShare(s.db.QueryRow(ctx, `SELECT `+dashboardShareColumns+`
		FROM dashboard_shares WHERE token_hash = $1 AND revoked_at IS NULL`, hash))
	if err != nil {
		return DashboardShare{}, Dashboard{}, err
	}
	scoped := s.ForProject(sh.ProjectID)
	dashboard, err := scoped.GetDashboard(ctx, sh.DashboardID)
	if err != nil {
		return DashboardShare{}, Dashboard{}, err
	}
	if _, err := s.db.Exec(ctx, `UPDATE dashboard_shares SET last_used_at = now() WHERE id = $1`, sh.ID); err != nil {
		return DashboardShare{}, Dashboard{}, err
	}
	return sh, dashboard, nil
}

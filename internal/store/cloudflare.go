package store

import (
	"context"
	"errors"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// CloudflareCredential is a project-scoped stored Cloudflare API token. The
// ciphertext is never serialized to API clients.
type CloudflareCredential struct {
	ProjectID      string     `json:"-"`
	TokenCipher    []byte     `json:"-"`
	TokenHint      string     `json:"hint"`
	APIBase        string     `json:"apiBase,omitempty"`
	LastZoneSyncAt *time.Time `json:"lastZoneSyncAt,omitempty"`
	LastError      string     `json:"lastError,omitempty"`
	CreatedAt      time.Time  `json:"-"`
	UpdatedAt      time.Time  `json:"updatedAt"`
}

// CloudflareZone is one Cloudflare zone imported or listed for a project.
type CloudflareZone struct {
	ProjectID    string     `json:"-"`
	ZoneID       string     `json:"id"`
	ZoneName     string     `json:"name"`
	Status       string     `json:"status"`
	NameServers  []string   `json:"nameServers"`
	DomainID     string     `json:"domainId,omitempty"`
	Tracked      bool       `json:"tracked"`
	LastSyncedAt *time.Time `json:"lastSyncedAt,omitempty"`
	LastError    string     `json:"lastError,omitempty"`
	UpdatedAt    time.Time  `json:"updatedAt"`
}

const cloudflareCredentialColumns = `project_id, token_cipher, token_hint, api_base, last_zone_sync_at, last_error, created_at, updated_at`
const cloudflareZoneColumns = `project_id, zone_id, zone_name, status, name_servers, coalesce(domain_id, ''), tracked, last_synced_at, last_error, updated_at`

func scanCloudflareCredential(row pgx.Row) (CloudflareCredential, error) {
	var c CloudflareCredential
	err := row.Scan(&c.ProjectID, &c.TokenCipher, &c.TokenHint, &c.APIBase, &c.LastZoneSyncAt, &c.LastError, &c.CreatedAt, &c.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CloudflareCredential{}, ErrNotFound
	}
	return c, err
}

func scanCloudflareZone(row pgx.Row) (CloudflareZone, error) {
	var z CloudflareZone
	err := row.Scan(&z.ProjectID, &z.ZoneID, &z.ZoneName, &z.Status, &z.NameServers, &z.DomainID, &z.Tracked, &z.LastSyncedAt, &z.LastError, &z.UpdatedAt)
	if errors.Is(err, pgx.ErrNoRows) {
		return CloudflareZone{}, ErrNotFound
	}
	if z.NameServers == nil {
		z.NameServers = []string{}
	}
	return z, err
}

// UpsertCloudflareCredential stores/replaces the encrypted token for the
// current project.
func (s *Store) UpsertCloudflareCredential(ctx context.Context, cipher []byte, hint, apiBase string) (CloudflareCredential, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return CloudflareCredential{}, err
	}
	if len(cipher) == 0 {
		return CloudflareCredential{}, ErrInvalid
	}
	row := s.db.QueryRow(ctx, `
		INSERT INTO cloudflare_credentials (project_id, token_cipher, token_hint, api_base, last_error, updated_at)
		VALUES ($1, $2, $3, $4, '', now())
		ON CONFLICT (project_id) DO UPDATE SET
			token_cipher = EXCLUDED.token_cipher,
			token_hint = EXCLUDED.token_hint,
			api_base = EXCLUDED.api_base,
			last_error = '',
			updated_at = now()
		RETURNING `+cloudflareCredentialColumns, projectID, cipher, hint, apiBase)
	return scanCloudflareCredential(row)
}

// GetCloudflareCredential returns the stored credential for the current project.
func (s *Store) GetCloudflareCredential(ctx context.Context) (CloudflareCredential, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return CloudflareCredential{}, err
	}
	return scanCloudflareCredential(s.db.QueryRow(ctx, `SELECT `+cloudflareCredentialColumns+` FROM cloudflare_credentials WHERE project_id = $1`, projectID))
}

// GetCloudflareCredentialForProject returns a credential without relying on
// the context project, for scheduled workers.
func (s *Store) GetCloudflareCredentialForProject(ctx context.Context, projectID string) (CloudflareCredential, error) {
	return scanCloudflareCredential(s.db.QueryRow(ctx, `SELECT `+cloudflareCredentialColumns+` FROM cloudflare_credentials WHERE project_id = $1`, projectID))
}

// ListProjectsWithCloudflareCredential returns every project with a stored
// token and tracked zones, for scheduled sync.
type CloudflareSyncProject struct {
	ProjectID   string
	WorkspaceID string
}

func (s *Store) ListProjectsWithCloudflareCredential(ctx context.Context) ([]CloudflareSyncProject, error) {
	rows, err := s.db.Query(ctx, `SELECT DISTINCT c.project_id, p.workspace_id
		FROM cloudflare_credentials c
		JOIN project p ON p.id = c.project_id
		JOIN cloudflare_zones z ON z.project_id = c.project_id AND z.tracked = true
		ORDER BY c.project_id`)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CloudflareSyncProject{}
	for rows.Next() {
		var p CloudflareSyncProject
		if err := rows.Scan(&p.ProjectID, &p.WorkspaceID); err != nil {
			return nil, err
		}
		out = append(out, p)
	}
	return out, rows.Err()
}

// DeleteCloudflareCredential removes the stored token and zone registry for
// the current project. Imported domains remain tracked.
func (s *Store) DeleteCloudflareCredential(ctx context.Context) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return err
	}
	defer func() { _ = tx.Rollback(ctx) }()
	if _, err := tx.Exec(ctx, `DELETE FROM cloudflare_zones WHERE project_id = $1`, projectID); err != nil {
		return err
	}
	if _, err := tx.Exec(ctx, `DELETE FROM cloudflare_credentials WHERE project_id = $1`, projectID); err != nil {
		return err
	}
	return tx.Commit(ctx)
}

// UpsertCloudflareZone records one Cloudflare zone and its import state.
func (s *Store) UpsertCloudflareZone(ctx context.Context, z CloudflareZone) (CloudflareZone, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return CloudflareZone{}, err
	}
	if z.ZoneID == "" || z.ZoneName == "" {
		return CloudflareZone{}, ErrInvalid
	}
	if z.NameServers == nil {
		z.NameServers = []string{}
	}
	var domainID *string
	if z.DomainID != "" {
		domainID = &z.DomainID
	}
	row := s.db.QueryRow(ctx, `
		INSERT INTO cloudflare_zones (project_id, zone_id, zone_name, status, name_servers, domain_id, tracked, updated_at)
		VALUES ($1, $2, $3, $4, $5::text[], $6, $7, now())
		ON CONFLICT (project_id, zone_id) DO UPDATE SET
			zone_name = EXCLUDED.zone_name,
			status = EXCLUDED.status,
			name_servers = EXCLUDED.name_servers,
			domain_id = COALESCE(EXCLUDED.domain_id, cloudflare_zones.domain_id),
			tracked = cloudflare_zones.tracked OR EXCLUDED.tracked,
			updated_at = now()
		RETURNING `+cloudflareZoneColumns,
		projectID, z.ZoneID, z.ZoneName, z.Status, z.NameServers, domainID, z.Tracked)
	return scanCloudflareZone(row)
}

// ListCloudflareZones returns all recorded zones for the current project.
func (s *Store) ListCloudflareZones(ctx context.Context) ([]CloudflareZone, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return nil, err
	}
	rows, err := s.db.Query(ctx, `SELECT `+cloudflareZoneColumns+` FROM cloudflare_zones WHERE project_id = $1 ORDER BY zone_name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CloudflareZone{}
	for rows.Next() {
		z, err := scanCloudflareZone(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// ListTrackedCloudflareZonesForProject returns tracked zones for a worker.
func (s *Store) ListTrackedCloudflareZonesForProject(ctx context.Context, projectID string) ([]CloudflareZone, error) {
	rows, err := s.db.Query(ctx, `SELECT `+cloudflareZoneColumns+` FROM cloudflare_zones WHERE project_id = $1 AND tracked = true ORDER BY zone_name`, projectID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	out := []CloudflareZone{}
	for rows.Next() {
		z, err := scanCloudflareZone(rows)
		if err != nil {
			return nil, err
		}
		out = append(out, z)
	}
	return out, rows.Err()
}

// MarkCloudflareZoneSynced records the outcome of a zone sync.
func (s *Store) MarkCloudflareZoneSynced(ctx context.Context, projectID, zoneID string, at time.Time, lastErr string) error {
	_, err := s.db.Exec(ctx, `UPDATE cloudflare_zones SET last_synced_at = $3, last_error = $4, updated_at = now()
		WHERE project_id = $1 AND zone_id = $2`, projectID, zoneID, at.UTC(), lastErr)
	return err
}

// MarkCloudflareZoneSyncRun records the credential's last sync outcome.
func (s *Store) MarkCloudflareZoneSyncRun(ctx context.Context, projectID string, at time.Time, lastErr string) error {
	_, err := s.db.Exec(ctx, `UPDATE cloudflare_credentials SET last_zone_sync_at = $2, last_error = $3, updated_at = now()
		WHERE project_id = $1`, projectID, at.UTC(), lastErr)
	return err
}

// EnsureCloudflareDomain creates or links a tracked domain for a Cloudflare
// zone. It is idempotent: an existing domain with the same name/zone is
// returned with created=false.
func (s *Store) EnsureCloudflareDomain(ctx context.Context, zoneID, zoneName, verificationToken string) (Domain, bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return Domain{}, false, err
	}
	// Prefer a domain already linked to this zone.
	if d, err := scanDomain(s.db.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE project_id = $1 AND source = 'cloudflare' AND source_id = $2`, projectID, zoneID)); err == nil {
		return d, false, nil
	} else if !errors.Is(err, ErrNotFound) {
		return Domain{}, false, err
	}
	// Otherwise an existing tracked domain with the same name wins.
	existing, err := scanDomain(s.db.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE project_id = $1 AND name = $2`, projectID, zoneName))
	if err == nil {
		if existing.Source == "" || existing.Source == "cloudflare" {
			_, uerr := s.db.Exec(ctx, `UPDATE domains SET source = 'cloudflare', source_id = $3, updated_at = now()
				WHERE id = $1 AND project_id = $2 AND (source = '' OR source = 'cloudflare')`, existing.ID, projectID, zoneID)
			if uerr != nil {
				return Domain{}, false, uerr
			}
			existing.Source = "cloudflare"
			existing.SourceID = zoneID
		}
		return existing, false, nil
	}
	if !errors.Is(err, ErrNotFound) {
		return Domain{}, false, err
	}
	if verificationToken == "" {
		verificationToken = "cf-" + zoneID
	}
	d := Domain{
		ID: id.New("dom"), ProjectID: projectID, Name: zoneName, UnicodeName: zoneName,
		Registrable: zoneName, VerificationToken: verificationToken,
		Tags: []string{}, Source: "cloudflare", SourceID: zoneID,
	}
	err = s.db.QueryRow(ctx, `
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, tags, project_id, source, source_id)
		VALUES ($1,$2,$3,$4,$5,$6,$7,$8,$9)
		RETURNING created_at, updated_at`,
		d.ID, d.Name, d.UnicodeName, d.Registrable, d.VerificationToken, d.Tags, projectID, d.Source, d.SourceID).
		Scan(&d.CreatedAt, &d.UpdatedAt)
	if err != nil {
		var pgErr *pgconn.PgError
		if errors.As(err, &pgErr) && pgErr.Code == "23505" {
			// Concurrent import: return the winner.
			if again, ferr := scanDomain(s.db.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE project_id = $1 AND name = $2`, projectID, zoneName)); ferr == nil {
				return again, false, nil
			}
		}
		return Domain{}, false, err
	}
	d.DomainThresholds = []int32{30, 14, 7, 1}
	d.CertThresholds = []int32{14, 7, 3, 1}
	return d, true, nil
}

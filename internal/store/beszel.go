package store

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// DomainImportSnapshot is a typed observation written alongside an imported
// domain using the same canonical hash as regular domain tracking.
type DomainImportSnapshot struct {
	Section   string
	Data      json.RawMessage
	Hash      string
	FetchedAt time.Time
}

// DomainImportResult reports what ImportDomain changed.
type DomainImportResult struct {
	Domain            Domain
	Action            string // created, updated, adopted, or unchanged
	DomainChanged     bool
	SnapshotsInserted int
}

// ImportDomain creates or updates a source-owned domain and its snapshots in
// one transaction. Verification and refresh state stay with the existing row
// on adoption, and snapshots belonging to another owner are never replaced.
func (s *Store) ImportDomain(ctx context.Context, desired Domain, snapshots []DomainImportSnapshot) (DomainImportResult, error) {
	if desired.Source == "" || desired.SourceID == "" || desired.Name == "" {
		return DomainImportResult{}, fmt.Errorf("domain import requires source, source id, and name")
	}
	if desired.Tags == nil {
		desired.Tags = []string{}
	}
	if desired.DomainThresholds == nil {
		desired.DomainThresholds = []int32{}
	}
	if desired.CertThresholds == nil {
		desired.CertThresholds = []int32{}
	}
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return DomainImportResult{}, err
	}
	desired.ProjectID = projectID

	tx, err := s.db.Begin(ctx)
	if err != nil {
		return DomainImportResult{}, err
	}
	defer tx.Rollback(ctx)

	existing, found, err := importedDomainBySource(ctx, tx, desired, projectID)
	if err != nil {
		return DomainImportResult{}, err
	}
	if !found && desired.ID != "" {
		existing, err = scanDomain(tx.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE id = $1 AND project_id = $2 FOR UPDATE`, desired.ID, projectID))
		if err == nil {
			found = true
		} else if !errors.Is(err, ErrNotFound) {
			return DomainImportResult{}, err
		}
		if !found {
			return DomainImportResult{}, ErrNotFound
		}
	}

	result := DomainImportResult{Action: "created"}
	if found {
		if desired.ID != "" && existing.ID != desired.ID {
			return DomainImportResult{}, ErrExists
		}
		if existing.Source != "" && (existing.Source != desired.Source || existing.SourceID != desired.SourceID) {
			return DomainImportResult{}, ErrExists
		}
		result.Action = "updated"
		if existing.Source == "" || existing.SourceID == "" {
			result.Action = "adopted"
		}
		preserveDomainRuntimeState(&desired, existing)
		if sameImportedDomain(existing, desired) {
			desired = existing
		} else {
			if _, err := tx.Exec(ctx, `
				UPDATE domains SET name = $2, unicode_name = $3, registrable = $4, tags = $5,
					domain_thresholds = $6, cert_thresholds = $7, archived_at = $8,
					source = $9, source_id = $10, updated_at = now()
				WHERE id = $1 AND project_id = $11`, desired.ID, desired.Name, desired.UnicodeName, desired.Registrable,
				desired.Tags, desired.DomainThresholds, desired.CertThresholds, desired.ArchivedAt,
				desired.Source, desired.SourceID, projectID); err != nil {
				return DomainImportResult{}, domainImportWriteError(err)
			}
			result.DomainChanged = true
		}
	} else {
		if desired.VerificationToken == "" {
			return DomainImportResult{}, fmt.Errorf("new imported domain requires a verification token")
		}
		if desired.ID == "" {
			desired.ID = id.New("dom")
		}
		now := time.Now()
		if desired.CreatedAt.IsZero() {
			desired.CreatedAt = now
		}
		if desired.UpdatedAt.IsZero() {
			desired.UpdatedAt = desired.CreatedAt
		}
		nextRefresh := now.Add(24 * time.Hour)
		if desired.NextRegistrationAt.IsZero() {
			desired.NextRegistrationAt = nextRefresh
		}
		if desired.NextDNSAt.IsZero() {
			desired.NextDNSAt = nextRefresh
		}
		if desired.NextTLSAt.IsZero() {
			desired.NextTLSAt = nextRefresh
		}
		if desired.NextHostingAt.IsZero() {
			desired.NextHostingAt = nextRefresh
		}
		if desired.NextHeadersAt.IsZero() {
			desired.NextHeadersAt = nextRefresh
		}
		if desired.NextSEOAt.IsZero() {
			desired.NextSEOAt = nextRefresh
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO domains (id, name, unicode_name, registrable, tags, verification_token,
				verification_method, verified_at, archived_at, domain_thresholds, cert_thresholds,
				next_registration_at, next_dns_at, next_tls_at, next_hosting_at, next_headers_at,
				next_seo_at, created_at, updated_at, source, source_id, project_id)
			VALUES ($1, $2, $3, $4, $5, $6, $7, $8, $9, $10, $11, $12, $13, $14, $15, $16, $17, $18, $19, $20, $21, $22)`,
			desired.ID, desired.Name, desired.UnicodeName, desired.Registrable, desired.Tags,
			desired.VerificationToken, desired.VerificationMethod, desired.VerifiedAt, desired.ArchivedAt,
			desired.DomainThresholds, desired.CertThresholds, desired.NextRegistrationAt, desired.NextDNSAt,
			desired.NextTLSAt, desired.NextHostingAt, desired.NextHeadersAt, desired.NextSEOAt,
			desired.CreatedAt, desired.UpdatedAt, desired.Source, desired.SourceID, projectID); err != nil {
			return DomainImportResult{}, domainImportWriteError(err)
		}
		result.DomainChanged = true
	}

	saved, err := scanDomain(tx.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE id = $1 AND project_id = $2`, desired.ID, projectID))
	if err != nil {
		return DomainImportResult{}, err
	}
	result.Domain = saved
	for _, snapshot := range snapshots {
		if snapshot.Section == "" || len(snapshot.Data) == 0 || snapshot.Hash == "" {
			return DomainImportResult{}, fmt.Errorf("imported domain snapshot requires section, data, and hash")
		}
		inserted, err := insertImportedDomainSnapshot(ctx, tx, saved.ID, desired, snapshot, projectID)
		if err != nil {
			return DomainImportResult{}, err
		}
		if inserted {
			result.SnapshotsInserted++
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return DomainImportResult{}, err
	}
	if result.Action == "updated" && !result.DomainChanged && result.SnapshotsInserted == 0 {
		result.Action = "unchanged"
	}
	return result, nil
}

func importedDomainBySource(ctx context.Context, tx pgx.Tx, desired Domain, projectID string) (Domain, bool, error) {
	existing, err := scanDomain(tx.QueryRow(ctx, `
		SELECT `+domainColumns+` FROM domains
		WHERE source = $1 AND source_id = $2 AND project_id = $3 FOR UPDATE`,
		desired.Source, desired.SourceID, projectID))
	if err == nil {
		return existing, true, nil
	}
	if errors.Is(err, ErrNotFound) {
		return Domain{}, false, nil
	}
	return Domain{}, false, err
}

func preserveDomainRuntimeState(desired *Domain, existing Domain) {
	desired.ID = existing.ID
	desired.CreatedAt = existing.CreatedAt
	desired.VerificationToken = existing.VerificationToken
	desired.VerificationMethod = existing.VerificationMethod
	desired.VerifiedAt = existing.VerifiedAt
	desired.NextRegistrationAt = existing.NextRegistrationAt
	desired.NextDNSAt = existing.NextDNSAt
	desired.NextTLSAt = existing.NextTLSAt
	desired.NextHostingAt = existing.NextHostingAt
	desired.NextHeadersAt = existing.NextHeadersAt
	desired.NextSEOAt = existing.NextSEOAt
}

func sameImportedDomain(a, b Domain) bool {
	return a.Name == b.Name && a.UnicodeName == b.UnicodeName && a.Registrable == b.Registrable &&
		slices.Equal(a.Tags, b.Tags) && slices.Equal(a.DomainThresholds, b.DomainThresholds) &&
		slices.Equal(a.CertThresholds, b.CertThresholds) && sameArchivePresence(a.ArchivedAt, b.ArchivedAt) &&
		a.Source == b.Source && a.SourceID == b.SourceID
}

// sameArchivePresence ignores timestamp drift for repeated inactive imports.
func sameArchivePresence(a, b *time.Time) bool {
	return (a == nil) == (b == nil)
}

func domainImportWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrExists
	}
	return err
}

func insertImportedDomainSnapshot(ctx context.Context, tx pgx.Tx, domainID string, desired Domain, snapshot DomainImportSnapshot, projectID string) (bool, error) {
	latest, err := scanSnapshot(tx.QueryRow(ctx, `
		SELECT `+snapshotColumns+` FROM domain_snapshots
		WHERE domain_id = $1 AND section = $2 AND project_id = $3
		ORDER BY fetched_at DESC, id DESC LIMIT 1 FOR UPDATE`, domainID, snapshot.Section, projectID))
	if err != nil && !errors.Is(err, ErrNotFound) {
		return false, err
	}
	if err == nil {
		// Empty provenance belongs to the user, and other importers own theirs.
		if latest.Source == "" || latest.Source != desired.Source || latest.SourceID != desired.SourceID {
			return false, nil
		}
		if latest.Hash == snapshot.Hash {
			return false, nil
		}
	}
	if snapshot.FetchedAt.IsZero() {
		snapshot.FetchedAt = time.Now()
	}
	if _, err := tx.Exec(ctx, `
		INSERT INTO domain_snapshots (domain_id, section, state, data, hash, error, fetched_at, source, source_id, project_id)
		VALUES ($1, $2, 'confirmed', $3::jsonb, $4, NULL, $5, $6, $7, $8)`,
		domainID, snapshot.Section, string(snapshot.Data), snapshot.Hash, snapshot.FetchedAt,
		desired.Source, desired.SourceID, projectID); err != nil {
		return false, err
	}
	return true, nil
}

func hashBeszelToken(token string) []byte {
	digest := sha256.Sum256([]byte(token))
	return digest[:]
}

// FindHostByBeszelToken resolves the host owning a Beszel agent token hash.
func (s *Store) FindHostByBeszelToken(ctx context.Context, token string) (*Host, error) {
	if len(token) < 1 || len(token) > 64 {
		return nil, ErrInvalid
	}
	host, err := scanHost(s.db.QueryRow(ctx, `
		SELECT id, project_id, entity_id, name, hostname, role, source, source_id,
			token_hash, token_prefix, status, os, arch, kernel, cores, memory_bytes,
			uptime_seconds, agent_version, region, labels, latest_metrics,
			last_seen_at, created_at, updated_at
		FROM hosts WHERE beszel_token_hash = $1
	`, hashBeszelToken(token)))
	if errors.Is(err, ErrNotFound) {
		return nil, ErrNotFound
	}
	if err != nil {
		return nil, err
	}
	return host, nil
}

// SetHostBeszelToken configures the hash of an agent token for a host.
func (s *Store) SetHostBeszelToken(ctx context.Context, id, token string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	if len(token) < 1 || len(token) > 64 {
		return ErrInvalid
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE hosts SET beszel_token_hash = $2, updated_at = now()
		WHERE id = $1 AND project_id = $3
	`, id, hashBeszelToken(token), projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// HostBeszelFingerprint returns the stored fingerprint for a host.
func (s *Store) HostBeszelFingerprint(ctx context.Context, id string) (string, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return "", err
	}
	var fingerprint string
	err = s.db.QueryRow(ctx, `
		SELECT beszel_fingerprint FROM hosts WHERE id = $1 AND project_id = $2
	`, id, projectID).Scan(&fingerprint)
	if errors.Is(err, pgx.ErrNoRows) {
		return "", ErrNotFound
	}
	return fingerprint, err
}

// SetHostBeszelFingerprint records the fingerprint reported during the first
// successful challenge handshake.
func (s *Store) SetHostBeszelFingerprint(ctx context.Context, id, fingerprint string) error {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return err
	}
	tag, err := s.db.Exec(ctx, `
		UPDATE hosts SET beszel_fingerprint = $2, updated_at = now()
		WHERE id = $1 AND project_id = $3
	`, id, fingerprint, projectID)
	if err != nil {
		return err
	}
	if tag.RowsAffected() == 0 {
		return ErrNotFound
	}
	return nil
}

// BeszelHostTokenValid checks that the host still exists in the scoped project
// and still owns the token hash, so rotation revokes open sessions.
func (s *Store) BeszelHostTokenValid(ctx context.Context, id, token string) (bool, error) {
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return false, err
	}
	if len(token) < 1 || len(token) > 64 {
		return false, nil
	}
	var stored []byte
	err = s.db.QueryRow(ctx, `
		SELECT beszel_token_hash FROM hosts WHERE id = $1 AND project_id = $2
	`, id, projectID).Scan(&stored)
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	if stored == nil {
		return false, nil
	}
	return slices.Equal(stored, hashBeszelToken(token)), nil
}

// BeszelSystemImportResult reports what ImportBeszelSystem changed.
type BeszelSystemImportResult struct {
	Host        Host
	Action      string // created, updated, or unchanged
	HostChanged bool
}

// ImportBeszelSystem creates or updates a host adopted from a Beszel systems
// row. Provenance is source "beszel" plus the system id; the optional agent
// token is stored only as a hash. Repeats return "unchanged" when core host
// fields match.
func (s *Store) ImportBeszelSystem(ctx context.Context, desired Host, beszelToken string) (BeszelSystemImportResult, error) {
	if desired.Source != "beszel" || desired.SourceID == "" || desired.Name == "" {
		return BeszelSystemImportResult{}, fmt.Errorf("beszel system import requires source=beszel, source id, and name")
	}
	projectID, err := s.projectFor(ctx)
	if err != nil {
		return BeszelSystemImportResult{}, err
	}
	desired.ProjectID = projectID
	tx, err := s.db.Begin(ctx)
	if err != nil {
		return BeszelSystemImportResult{}, err
	}
	defer tx.Rollback(ctx)

	existing, err := scanHost(tx.QueryRow(ctx, `
		SELECT id, project_id, entity_id, name, hostname, role, source, source_id,
			token_hash, token_prefix, status, os, arch, kernel, cores, memory_bytes,
			uptime_seconds, agent_version, region, labels, latest_metrics,
			last_seen_at, created_at, updated_at
		FROM hosts WHERE source = 'beszel' AND source_id = $1 AND project_id = $2
		FOR UPDATE
	`, desired.SourceID, projectID))
	found := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return BeszelSystemImportResult{}, err
	}

	result := BeszelSystemImportResult{Action: "created"}
	var hostID string
	if found {
		result.Action = "updated"
		hostID = existing.ID
		changed := existing.Name != desired.Name || existing.Hostname != desired.Hostname || existing.Role != desired.Role
		if !changed {
			result.Action = "unchanged"
			result.Host = *existing
			if beszelToken != "" {
				if _, err := tx.Exec(ctx, `
					UPDATE hosts SET beszel_token_hash = $2 WHERE id = $1 AND project_id = $3
				`, hostID, hashBeszelToken(beszelToken), projectID); err != nil {
					return BeszelSystemImportResult{}, err
				}
			}
			if err := tx.Commit(ctx); err != nil {
				return BeszelSystemImportResult{}, err
			}
			return result, nil
		}
		if _, err := tx.Exec(ctx, `
			UPDATE hosts SET name = $2, hostname = $3, role = $4, updated_at = now()
			WHERE id = $1 AND project_id = $5
		`, hostID, desired.Name, desired.Hostname, desired.Role, projectID); err != nil {
			return BeszelSystemImportResult{}, err
		}
		result.HostChanged = true
	} else {
		hostID = id.New("hst")
		if desired.ID != "" {
			hostID = desired.ID
		}
		if desired.EntityID == "" {
			desired.EntityID = id.New("ent")
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO hosts (id, project_id, entity_id, name, hostname, role, source, source_id, status)
			VALUES ($1, $2, $3, $4, $5, $6, 'beszel', $7, 'pending')
		`, hostID, projectID, desired.EntityID, desired.Name, desired.Hostname, desired.Role, desired.SourceID); err != nil {
			return BeszelSystemImportResult{}, domainImportWriteError(err)
		}
		result.HostChanged = true
	}
	if beszelToken != "" {
		if _, err := tx.Exec(ctx, `
			UPDATE hosts SET beszel_token_hash = $2 WHERE id = $1 AND project_id = $3
		`, hostID, hashBeszelToken(beszelToken), projectID); err != nil {
			return BeszelSystemImportResult{}, err
		}
	}
	if err := tx.Commit(ctx); err != nil {
		return BeszelSystemImportResult{}, err
	}
	saved, err := scanHost(s.db.QueryRow(ctx, `
		SELECT id, project_id, entity_id, name, hostname, role, source, source_id,
			token_hash, token_prefix, status, os, arch, kernel, cores, memory_bytes,
			uptime_seconds, agent_version, region, labels, latest_metrics,
			last_seen_at, created_at, updated_at
		FROM hosts WHERE id = $1 AND project_id = $2
	`, hostID, projectID))
	if err != nil {
		return BeszelSystemImportResult{}, err
	}
	result.Host = *saved
	return result, nil
}

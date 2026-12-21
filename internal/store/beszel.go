// Ported from Dvorinka/beszel internal/entities/domain and its PocketBase domains collection (MIT, henrygd).
package store

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"time"

	"github.com/jackc/pgx/v5/pgconn"

	"github.com/Dvorinka/crowsnest/internal/id"
)

// DomainImportSnapshot is one typed observation to store with source
// provenance. The hash is the same canonical hash used by domain tracking.
type DomainImportSnapshot struct {
	Section   string
	Data      json.RawMessage
	Hash      string
	FetchedAt time.Time
}

// DomainImportResult describes the writes performed by ImportDomain.
type DomainImportResult struct {
	Domain            Domain
	Action            string // created, updated, adopted, or unchanged
	DomainChanged     bool
	SnapshotsInserted int
}

// ImportDomain atomically creates or updates a source-owned domain and its
// imported snapshots. User-managed verification and refresh state are retained
// on adoption, and snapshots owned by another source are never overwritten.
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

	var existing Domain
	existing, err = scanDomain(tx.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE source = $1 AND source_id = $2 AND project_id = $3 FOR UPDATE`, desired.Source, desired.SourceID, projectID))
	found := err == nil
	if err != nil && !errors.Is(err, ErrNotFound) {
		return DomainImportResult{}, err
	}
	if !found && desired.ID != "" {
		existing, err = scanDomain(tx.QueryRow(ctx, `SELECT `+domainColumns+` FROM domains WHERE id = $1 AND project_id = $2 FOR UPDATE`, desired.ID, projectID))
		found = err == nil
		if err != nil && !errors.Is(err, ErrNotFound) {
			return DomainImportResult{}, err
		}
	}
	if !found && desired.ID != "" {
		return DomainImportResult{}, ErrNotFound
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
		if domainImportCoreEqual(existing, desired) {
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
		next := now.Add(24 * time.Hour)
		if desired.NextRegistrationAt.IsZero() {
			desired.NextRegistrationAt = next
		}
		if desired.NextDNSAt.IsZero() {
			desired.NextDNSAt = next
		}
		if desired.NextTLSAt.IsZero() {
			desired.NextTLSAt = next
		}
		if desired.NextHostingAt.IsZero() {
			desired.NextHostingAt = next
		}
		if desired.NextHeadersAt.IsZero() {
			desired.NextHeadersAt = next
		}
		if desired.NextSEOAt.IsZero() {
			desired.NextSEOAt = next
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
		var latest Snapshot
		latest, err = scanSnapshot(tx.QueryRow(ctx, `
			SELECT `+snapshotColumns+` FROM domain_snapshots
			WHERE domain_id = $1 AND section = $2 AND project_id = $3
			ORDER BY fetched_at DESC, id DESC LIMIT 1 FOR UPDATE`, saved.ID, snapshot.Section, projectID))
		if err != nil && !errors.Is(err, ErrNotFound) {
			return DomainImportResult{}, err
		}
		if err == nil {
			// Empty provenance is user-managed. Another source is also preserved.
			if latest.Source == "" || latest.Source != desired.Source || latest.SourceID != desired.SourceID {
				continue
			}
			if latest.Hash == snapshot.Hash {
				continue
			}
		}
		if snapshot.FetchedAt.IsZero() {
			snapshot.FetchedAt = time.Now()
		}
		if _, err := tx.Exec(ctx, `
			INSERT INTO domain_snapshots (domain_id, section, state, data, hash, error, fetched_at, source, source_id, project_id)
			VALUES ($1, $2, 'confirmed', $3::jsonb, $4, NULL, $5, $6, $7, $8)`,
			saved.ID, snapshot.Section, string(snapshot.Data), snapshot.Hash, snapshot.FetchedAt,
			desired.Source, desired.SourceID, projectID); err != nil {
			return DomainImportResult{}, err
		}
		result.SnapshotsInserted++
	}
	if err := tx.Commit(ctx); err != nil {
		return DomainImportResult{}, err
	}
	if result.Action == "updated" && !result.DomainChanged && result.SnapshotsInserted == 0 {
		result.Action = "unchanged"
	}
	return result, nil
}

func domainImportCoreEqual(a, b Domain) bool {
	return a.Name == b.Name && a.UnicodeName == b.UnicodeName && a.Registrable == b.Registrable &&
		slices.Equal(a.Tags, b.Tags) && slices.Equal(a.DomainThresholds, b.DomainThresholds) &&
		slices.Equal(a.CertThresholds, b.CertThresholds) && equalDomainArchiveState(a.ArchivedAt, b.ArchivedAt) &&
		a.Source == b.Source && a.SourceID == b.SourceID
}

func equalDomainArchiveState(a, b *time.Time) bool {
	// Imported inactive rows may have different source timestamps on repeat
	// reads. Archive presence is the meaningful state transition.
	return (a == nil) == (b == nil)
}

func domainImportWriteError(err error) error {
	var pgErr *pgconn.PgError
	if errors.As(err, &pgErr) && pgErr.Code == "23505" {
		return ErrExists
	}
	return err
}

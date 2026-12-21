// Ported from Dvorinka/beszel PocketBase domain boolean-state regressions (MIT, henrygd).
package api

import (
	"database/sql"
	"path/filepath"
	"slices"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func makeBeszelBooleanSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "beszel-booleans.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(`CREATE TABLE domains (
		id TEXT PRIMARY KEY, domain_name TEXT, active BOOLEAN,
		ssl_alert_enabled BOOLEAN, ssl_alert_days INTEGER, created TEXT, updated TEXT
	)`); err != nil {
		t.Fatal(err)
	}
	return path
}

func beszelBooleanExec(t *testing.T, path, query string, args ...any) {
	t.Helper()
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	if _, err := db.Exec(query, args...); err != nil {
		t.Fatal(err)
	}
}

func TestImportBeszelSQLiteUnknownBooleansCreateSafeDefaults(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeBeszelBooleanSQLite(t)
	beszelBooleanExec(t, path, `INSERT INTO domains (id, domain_name, active, ssl_alert_enabled, ssl_alert_days)
		VALUES ('invalid-create', 'invalid-create.example.com', 'perhaps', 'perhaps', 21)`)
	beszelBooleanExec(t, path, `INSERT INTO domains (id, domain_name, active, ssl_alert_enabled)
		VALUES ('missing-create', 'missing-create.example.com', NULL, NULL)`)

	result, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Domains != 2 || len(result.Imported) != 2 {
		t.Fatalf("create result: %#v", result)
	}
	domains, err := st.ListDomains(ctx, true)
	if err != nil || len(domains) != 2 {
		t.Fatalf("created domains: %+v, %v", domains, err)
	}
	for _, domain := range domains {
		if domain.ArchivedAt != nil {
			t.Errorf("unknown active archived new domain %s", domain.Name)
		}
		if len(domain.CertThresholds) != 0 {
			t.Errorf("unknown ssl_alert_enabled enabled thresholds for %s: %v", domain.Name, domain.CertThresholds)
		}
		if domain.VerificationToken == "" {
			t.Errorf("new domain %s has no verification token", domain.Name)
		}
	}
	warnings := strings.Join(result.Warnings, "\n")
	for _, want := range []string{"new domain was created active", "certificate alerts were disabled for the new domain"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("missing safe-default warning %q in %s", want, warnings)
		}
	}
	if strings.Contains(warnings, "perhaps") {
		t.Fatalf("invalid source value appeared in warnings: %s", warnings)
	}
}

func TestImportBeszelSQLiteUnknownBooleansPreserveUpdateState(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeBeszelBooleanSQLite(t)
	beszelBooleanExec(t, path, `INSERT INTO domains
		(id, domain_name, active, ssl_alert_enabled, ssl_alert_days, created, updated)
		VALUES ('state-update', 'state-update.example.com', 1, 1, 21, '2026-01-01 00:00:00', '2026-01-01 00:00:00')`)
	if _, err := ImportBeszelSQLite(ctx, st, path, false); err != nil {
		t.Fatal(err)
	}
	before, err := st.DomainByName(ctx, "state-update.example.com")
	if err != nil {
		t.Fatal(err)
	}
	verifiedAt := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	next := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if _, err := pool.Exec(ctx, `UPDATE domains SET verification_method = $2, verified_at = $3,
		next_registration_at = $4, next_dns_at = $5, next_tls_at = $6,
		next_hosting_at = $7, next_headers_at = $8, next_seo_at = $9 WHERE id = $1`,
		before.ID, "dns", verifiedAt, next, next, next, next, next, next); err != nil {
		t.Fatal(err)
	}
	before, err = st.DomainByID(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}

	beszelBooleanExec(t, path, `UPDATE domains SET active = 'perhaps', ssl_alert_enabled = 'perhaps' WHERE id = 'state-update'`)
	invalidResult, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	after, err := st.DomainByID(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertBeszelBooleanStatePreserved(t, before, after)
	warnings := strings.Join(invalidResult.Warnings, "\n")
	if !strings.Contains(warnings, "existing archive state was preserved") || !strings.Contains(warnings, "existing certificate thresholds were preserved") {
		t.Fatalf("missing preservation warnings: %s", warnings)
	}

	beszelBooleanExec(t, path, `UPDATE domains SET active = NULL, ssl_alert_enabled = NULL WHERE id = 'state-update'`)
	if _, err := ImportBeszelSQLite(ctx, st, path, false); err != nil {
		t.Fatal(err)
	}
	after, err = st.DomainByID(ctx, before.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertBeszelBooleanStatePreserved(t, before, after)
}

func TestImportBeszelSQLiteUnknownBooleansPreserveAdoptionState(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	legacy, err := st.CreateDomain(ctx, "adopt-boolean.example.com", "adopt-boolean.example.com", "adopt-boolean.example.com", "legacy-token", nil)
	if err != nil {
		t.Fatal(err)
	}
	archivedAt := time.Date(2026, 1, 2, 3, 4, 5, 0, time.UTC)
	verifiedAt := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	next := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if _, err := pool.Exec(ctx, `UPDATE domains SET archived_at = $2, cert_thresholds = $3,
		verification_method = $4, verified_at = $5, next_registration_at = $6,
		next_dns_at = $7, next_tls_at = $8, next_hosting_at = $9,
		next_headers_at = $10, next_seo_at = $11 WHERE id = $1`,
		legacy.ID, archivedAt, []int32{9, 4}, "dns", verifiedAt, next, next, next, next, next, next); err != nil {
		t.Fatal(err)
	}
	before, err := st.DomainByID(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	path := makeBeszelBooleanSQLite(t)
	beszelBooleanExec(t, path, `INSERT INTO domains
		(id, domain_name, active, ssl_alert_enabled, ssl_alert_days, created, updated)
		VALUES ('adopt-boolean', 'adopt-boolean.example.com', 'perhaps', 'perhaps', 21, '2026-01-01 00:00:00', '2026-01-01 00:00:00')`)

	result, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	adopted := false
	for _, item := range result.Imported {
		if item.Domain.ID == legacy.ID && item.Action == "adopted" {
			adopted = true
		}
	}
	if !adopted {
		t.Fatalf("legacy row was not adopted: %#v", result.Imported)
	}
	after, err := st.DomainByID(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	assertBeszelBooleanStatePreserved(t, before, after)
	warnings := strings.Join(result.Warnings, "\n")
	if !strings.Contains(warnings, "existing archive state was preserved") || !strings.Contains(warnings, "existing certificate thresholds were preserved") {
		t.Fatalf("missing adoption preservation warnings: %s", warnings)
	}
}

func assertBeszelBooleanStatePreserved(t *testing.T, before, after store.Domain) {
	t.Helper()
	if !beszelOptionalTimeEqual(before.ArchivedAt, after.ArchivedAt) {
		t.Errorf("archive state changed: before=%v after=%v", before.ArchivedAt, after.ArchivedAt)
	}
	if !slices.Equal(before.CertThresholds, after.CertThresholds) {
		t.Errorf("certificate thresholds changed: before=%v after=%v", before.CertThresholds, after.CertThresholds)
	}
	if before.VerificationToken != after.VerificationToken || !beszelOptionalStringEqual(before.VerificationMethod, after.VerificationMethod) || !beszelOptionalTimeEqual(before.VerifiedAt, after.VerifiedAt) {
		t.Errorf("verification state changed: before=%+v after=%+v", before, after)
	}
	for _, item := range []struct {
		name          string
		before, after time.Time
	}{
		{"registration", before.NextRegistrationAt, after.NextRegistrationAt},
		{"dns", before.NextDNSAt, after.NextDNSAt},
		{"tls", before.NextTLSAt, after.NextTLSAt},
		{"hosting", before.NextHostingAt, after.NextHostingAt},
		{"headers", before.NextHeadersAt, after.NextHeadersAt},
		{"seo", before.NextSEOAt, after.NextSEOAt},
	} {
		if !item.before.Equal(item.after) {
			t.Errorf("%s refresh schedule changed: before=%v after=%v", item.name, item.before, item.after)
		}
	}
}

func beszelOptionalTimeEqual(a, b *time.Time) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return a.Equal(*b)
}

func beszelOptionalStringEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}

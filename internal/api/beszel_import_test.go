// Ported from Dvorinka/beszel PocketBase domains import tests (MIT, henrygd).
package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/intel"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func makeBeszelSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "beszel-pocketbase.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE domains (
			id TEXT PRIMARY KEY, domain_name TEXT, active BOOLEAN, tags TEXT,
			alert_days_before INTEGER, ssl_alert_enabled BOOLEAN, ssl_alert_days INTEGER,
			created TEXT, updated TEXT, last_checked TEXT,
			registrar_name TEXT, creation_date TEXT, expiry_date TEXT, updated_date TEXT,
			auto_renew BOOLEAN, dnssec TEXT, name_servers TEXT, domain_statuses TEXT,
			ssl_issuer TEXT, ssl_valid_from TEXT, ssl_valid_to TEXT,
			ipv4_addresses TEXT, ipv6_addresses TEXT, host_as TEXT, host_org TEXT,
			host_country TEXT, host_region TEXT, host_city TEXT, host_lat REAL, host_lon REAL,
			host_isp TEXT, whois_raw TEXT, mx_records TEXT, user TEXT
		)`,
		`CREATE TABLE monitors (id TEXT PRIMARY KEY, config TEXT)`,
		`INSERT INTO monitors (id, config) VALUES ('deferred', 'MONITOR-SECRET')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	_, err = db.Exec(`INSERT INTO domains (
		id, domain_name, active, tags, alert_days_before, ssl_alert_enabled, ssl_alert_days,
		created, updated, last_checked, registrar_name, creation_date, expiry_date, updated_date,
		auto_renew, dnssec, name_servers, domain_statuses, ssl_issuer, ssl_valid_from, ssl_valid_to,
		ipv4_addresses, ipv6_addresses, host_as, host_org, host_country, host_region, host_city,
		host_lat, host_lon, host_isp, whois_raw, mx_records, user
	) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		"pb-domain-1", "Example.COM", true, `["prod"," Prod ","bad,tag"]`, 45, true, 21,
		"2026-01-01 00:00:00", "2026-01-01 01:00:00", "2026-01-02 03:04:05",
		"Example Registrar", "2020-01-01 00:00:00", "2027-01-01 00:00:00", "2026-01-01 00:00:00",
		true, "signedDelegation", `["ns1.example.net","ns2.example.net"]`, `["clientTransferProhibited"]`,
		"Example CA", "2026-01-01 00:00:00", "2027-01-01 00:00:00",
		`["192.0.2.10"]`, `[]`, "AS64500", "Example Hosting", "US", "CA", "Example City",
		12.5, -45.25, "Example ISP", "WHOIS-SECRET", `["MX-SECRET"]`, "USER-SECRET")
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO domains (id, domain_name, active, ssl_alert_enabled, created, updated)
		VALUES (?, ?, ?, ?, ?, ?)`, "pb-domain-2", "old.example.com", false, false,
		"2026-01-01 00:00:00", "2026-01-03 00:00:00")
	if err != nil {
		t.Fatal(err)
	}
	return path
}

func beszelTableCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestImportBeszelSQLiteDryRunImportRepeatAndWarnings(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeBeszelSQLite(t)

	dryRun, err := ImportBeszelSQLite(ctx, st, path, true)
	if err != nil {
		t.Fatal(err)
	}
	if dryRun.Domains != 2 || dryRun.Snapshots != 4 || len(dryRun.Imported) != 2 {
		t.Fatalf("dry-run plan: %#v", dryRun)
	}
	for _, table := range []string{"domains", "domain_snapshots", "jobs", "notifications"} {
		if count := beszelTableCount(t, ctx, pool, table); count != 0 {
			t.Errorf("dry run wrote %s: %d rows", table, count)
		}
	}
	warningText := strings.Join(dryRun.Warnings, "\n")
	for _, secret := range []string{"WHOIS-SECRET", "MX-SECRET", "USER-SECRET", "MONITOR-SECRET"} {
		if strings.Contains(warningText, secret) {
			t.Errorf("source value appeared in warnings: %s", secret)
		}
	}
	for _, want := range []string{"monitors collection", "whois_raw", "mx_records", "invalid tag"} {
		if !strings.Contains(warningText, want) {
			t.Errorf("missing warning %q in %s", want, warningText)
		}
	}

	result, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Domains != 2 || result.Snapshots != 4 || len(result.Imported) != 2 {
		t.Fatalf("import result: %#v", result)
	}
	domains, err := st.ListDomains(ctx, true)
	if err != nil || len(domains) != 2 {
		t.Fatalf("domains after import: %+v, %v", domains, err)
	}
	byName := map[string]store.Domain{}
	for _, domain := range domains {
		byName[domain.Name] = domain
	}
	first := byName["example.com"]
	if first.Source != beszelImportSource || first.SourceID != "pb-domain-1" || first.VerificationToken == "" {
		t.Fatalf("domain provenance: %+v", first)
	}
	if len(first.Tags) != 1 || first.Tags[0] != "prod" || len(first.DomainThresholds) != 1 || first.DomainThresholds[0] != 45 || len(first.CertThresholds) != 1 || first.CertThresholds[0] != 21 {
		t.Fatalf("domain mapping: %+v", first)
	}
	if first.ArchivedAt != nil {
		t.Fatalf("active domain was archived: %+v", first)
	}
	second := byName["old.example.com"]
	if second.ArchivedAt == nil || len(second.CertThresholds) != 0 {
		t.Fatalf("inactive mapping: %+v", second)
	}
	for _, section := range []string{"registration", "dns", "tls", "hosting"} {
		snapshot, err := st.LatestSnapshot(ctx, first.ID, section)
		if err != nil {
			t.Fatalf("latest %s snapshot: %v", section, err)
		}
		if snapshot.Source != beszelImportSource || snapshot.SourceID != "pb-domain-1" {
			t.Errorf("%s provenance: %+v", section, snapshot)
		}
		if strings.Contains(string(snapshot.Data), "SECRET") {
			t.Errorf("%s snapshot copied a source secret", section)
		}
	}
	registration, err := st.LatestSnapshot(ctx, first.ID, "registration")
	if err != nil {
		t.Fatal(err)
	}
	var registrationData intel.Registration
	if err := json.Unmarshal(registration.Data, &registrationData); err != nil {
		t.Fatal(err)
	}
	if registrationData.Registrar != "Example Registrar" || !registrationData.DNSSEC || registrationData.Raw != nil || len(registrationData.Nameservers) != 2 {
		t.Fatalf("registration mapping: %+v", registrationData)
	}
	hosting, err := st.LatestSnapshot(ctx, first.ID, "hosting")
	if err != nil {
		t.Fatal(err)
	}
	var hostingData intel.HostingData
	if err := json.Unmarshal(hosting.Data, &hostingData); err != nil {
		t.Fatal(err)
	}
	if len(hostingData.IPs) != 1 || hostingData.IPs[0].IP != "192.0.2.10" || hostingData.IPs[0].Lat == nil || *hostingData.IPs[0].Lat != 12.5 {
		t.Fatalf("hosting mapping: %+v", hostingData)
	}
	if count := beszelTableCount(t, ctx, pool, "jobs"); count != 0 {
		t.Fatalf("import queued %d jobs", count)
	}
	if count := beszelTableCount(t, ctx, pool, "notifications"); count != 0 {
		t.Fatalf("import queued %d notifications", count)
	}

	repeat, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.Domains != 0 || repeat.Snapshots != 0 || len(repeat.Imported) != 0 {
		t.Fatalf("repeat was not idempotent: %#v", repeat)
	}
	if count := beszelTableCount(t, ctx, pool, "domain_snapshots"); count != 4 {
		t.Fatalf("repeat changed snapshot count to %d", count)
	}
}

func TestImportBeszelSQLiteChangedRowAndLegacyAdoption(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeBeszelSQLite(t)
	legacy, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "legacy-token", []string{"user"})
	if err != nil {
		t.Fatal(err)
	}
	_, err = st.InsertSnapshot(ctx, legacy.ID, "registration", "confirmed", json.RawMessage(`{"registrar":"user-managed"}`), "user-hash", "")
	if err != nil {
		t.Fatal(err)
	}

	dryRun, err := ImportBeszelSQLite(ctx, st, path, true)
	if err != nil {
		t.Fatal(err)
	}
	if dryRun.Domains != 2 || dryRun.Snapshots != 3 {
		t.Fatalf("legacy dry-run plan: %#v", dryRun)
	}
	if count := beszelTableCount(t, ctx, pool, "domains"); count != 1 {
		t.Fatalf("dry run changed domains: %d", count)
	}
	result, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	adopted := false
	for _, item := range result.Imported {
		if item.Domain.ID == legacy.ID {
			adopted = item.Action == "adopted"
		}
	}
	if !adopted {
		t.Fatalf("legacy row was not adopted: %#v", result.Imported)
	}
	after, err := st.DomainByID(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Source != beszelImportSource || after.SourceID != "pb-domain-1" || after.VerificationToken != "legacy-token" {
		t.Fatalf("adopted provenance/token: %+v", after)
	}
	registration, err := st.LatestSnapshot(ctx, legacy.ID, "registration")
	if err != nil {
		t.Fatal(err)
	}
	if registration.Hash != "user-hash" || registration.Source != "" {
		t.Fatalf("user snapshot was overwritten: %+v", registration)
	}

	// Change only source-owned fields. The user-managed registration snapshot
	// remains authoritative, while the domain thresholds are updated.
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE domains SET alert_days_before = 60, registrar_name = 'changed-registrar' WHERE id = 'pb-domain-1'`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	changed, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if changed.Domains != 1 || changed.Snapshots != 0 {
		t.Fatalf("changed source row plan: %#v", changed)
	}
	after, err = st.DomainByID(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if len(after.DomainThresholds) != 1 || after.DomainThresholds[0] != 60 {
		t.Fatalf("changed thresholds were not applied: %+v", after)
	}
	registration, err = st.LatestSnapshot(ctx, legacy.ID, "registration")
	if err != nil {
		t.Fatal(err)
	}
	if registration.Hash != "user-hash" {
		t.Fatal("changed import replaced the user snapshot")
	}
	repeat, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.Domains != 0 || repeat.Snapshots != 0 {
		t.Fatalf("changed row repeat was not idempotent: %#v", repeat)
	}
	if !strings.Contains(strings.Join(changed.Warnings, "\n"), "user-managed registration snapshot") {
		t.Fatalf("missing snapshot preservation warning: %#v", changed.Warnings)
	}
}

func TestImportBeszelSQLiteRejectsBadSchemaAndSkipsInvalidRows(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	missing := filepath.Join(t.TempDir(), "missing.db")
	if _, err := ImportBeszelSQLite(ctx, st, missing, true); err == nil {
		t.Fatal("missing database was accepted")
	}
	badSchema := filepath.Join(t.TempDir(), "bad-schema.db")
	db, err := sql.Open("sqlite", badSchema)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE domains (id TEXT)`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportBeszelSQLite(ctx, st, badSchema, true); err == nil || !strings.Contains(err.Error(), "domain_name") {
		t.Fatalf("bad schema error = %v", err)
	}

	path := makeBeszelSQLite(t)
	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO domains (id, domain_name, active) VALUES ('bad-row', 'not a domain', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	_, err = db.Exec(`INSERT INTO domains (id, domain_name, active) VALUES ('duplicate-row', 'Example.COM', 1)`)
	if err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Skipped) != 2 {
		t.Fatalf("invalid rows were not skipped: %#v", result.Skipped)
	}
	warningText := strings.Join(result.Warnings, "\n")
	for _, secret := range []string{"WHOIS-SECRET", "MX-SECRET", "USER-SECRET", "MONITOR-SECRET"} {
		if strings.Contains(warningText, secret) {
			t.Errorf("source value appeared in failure warnings: %s", secret)
		}
	}
}

func TestImportBeszelSQLiteReportsRenameConflict(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	if _, err := st.CreateDomain(ctx, "conflict.example.com", "conflict.example.com", "conflict.example.com", "other-token", nil); err != nil {
		t.Fatal(err)
	}
	path := makeBeszelSQLite(t)
	if _, err := ImportBeszelSQLite(ctx, st, path, false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE domains SET domain_name = 'conflict.example.com' WHERE id = 'pb-domain-1'`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Skipped) != 1 || result.Skipped[0].Name != "domain:pb-domain-1" {
		t.Fatalf("rename conflict was not reported: %#v", result)
	}
	domains, err := st.ListDomains(ctx, true)
	if err != nil || len(domains) != 3 {
		t.Fatalf("conflict changed domain count: %+v, %v", domains, err)
	}
	for _, domain := range domains {
		if domain.SourceID == "pb-domain-1" && domain.Name != "example.com" {
			t.Fatalf("conflicting rename was committed: %+v", domain)
		}
	}
}

func TestBeszelImportDoesNotChangePublicDomainShape(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	if _, err := ImportBeszelSQLite(ctx, st, makeBeszelSQLite(t), false); err != nil {
		t.Fatal(err)
	}
	domains, err := st.ListDomains(ctx, true)
	if err != nil || len(domains) == 0 {
		t.Fatalf("domains: %+v, %v", domains, err)
	}
	encoded, err := json.Marshal(domains[0])
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(encoded), `"source"`) || strings.Contains(string(encoded), `"sourceId"`) || !strings.Contains(string(encoded), `"verificationToken"`) {
		t.Fatalf("unexpected public domain shape: %s", encoded)
	}
}

func TestBeszelStringSliceWarningsAndJSONDefaults(t *testing.T) {
	values, warnings := beszelStringSliceWarnings(map[string]any{"tags": `["prod",7]`}, "tags")
	if len(values) != 1 || values[0] != "prod" || len(warnings) != 1 {
		t.Fatalf("mixed tags: values=%#v warnings=%#v", values, warnings)
	}
	values, warnings = beszelStringSliceWarnings(map[string]any{"tags": `not-json`}, "tags")
	if len(values) != 0 || len(warnings) != 1 || !strings.Contains(warnings[0], "not valid JSON") {
		t.Fatalf("invalid JSON: values=%#v warnings=%#v", values, warnings)
	}
	for _, value := range []string{"null", "[]", "{}"} {
		if beszelFieldPresent(map[string]any{"certificates": value}, "certificates") {
			t.Errorf("JSON default %q was treated as present", value)
		}
	}
}

func TestBeszelMappingWarnsWithoutFabricatingOrLeaking(t *testing.T) {
	normalized := intel.NormalizedName{Name: "example.com", UnicodeName: "example.com", Registrable: "example.com"}
	_, snapshots, warnings := beszelDomainFromRow(map[string]any{
		"ssl_fingerprint": "FINGERPRINT-SECRET",
		"certificates":    `[{"subject":"CERTIFICATE-SECRET"}]`,
	}, normalized)
	for _, snapshot := range snapshots {
		if snapshot.Section == "tls" {
			t.Fatal("unsupported certificate-only fields fabricated a TLS snapshot")
		}
	}
	warningText := strings.Join(warnings, "\n")
	if !strings.Contains(warningText, "ssl_fingerprint") || !strings.Contains(warningText, "certificates") {
		t.Fatalf("unsupported fields were not named: %#v", warnings)
	}
	if strings.Contains(warningText, "FINGERPRINT-SECRET") || strings.Contains(warningText, "CERTIFICATE-SECRET") {
		t.Fatal("certificate payload appeared in warnings")
	}

	_, _, warnings = beszelDomainFromRow(map[string]any{
		"active": "perhaps", "created": "not-a-time", "ssl_alert_enabled": "perhaps",
	}, normalized)
	warningText = strings.Join(warnings, "\n")
	for _, want := range []string{"active", "created", "ssl_alert_enabled"} {
		if !strings.Contains(warningText, want) {
			t.Errorf("missing invalid-value warning for %s: %s", want, warningText)
		}
	}
	if strings.Contains(warningText, "perhaps") || strings.Contains(warningText, "not-a-time") {
		t.Fatal("invalid source value appeared in warnings")
	}
}

func TestBeszelSQLiteReaderKeepsSchemaVerbatim(t *testing.T) {
	path := makeBeszelSQLite(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`ALTER TABLE domains ADD COLUMN push_token TEXT`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE domains SET push_token = 'BESZEL-SECRET' WHERE id = 'pb-domain-1'`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	objects, err := readBeszelSQLiteObjects(t.Context(), path)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, row := range objects.Domains {
		if _, ok := row["pushToken"]; ok {
			t.Fatal("Beszel row received a Kuma-only alias")
		}
		if value, ok := row["push_token"]; ok && value == "BESZEL-SECRET" {
			found = true
		}
	}
	if !found {
		t.Fatal("Beszel source column was not preserved")
	}
	if strings.Contains(strings.Join(objects.Warnings, "\n"), "BESZEL-SECRET") {
		t.Fatal("source credential appeared in decoder warnings")
	}
}

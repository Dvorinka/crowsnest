// Ported from henrygd/beszel v0.21.2 PocketBase collections import tests
// (MIT, henrygd). Tests the A4c adoption slice: systems, alerts, users and
// network_monitors import with idempotent repeats.
package api

import (
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func makeBeszelAdoptionSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "beszel-adoption.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE domains (id TEXT PRIMARY KEY, domain_name TEXT)`,
		`CREATE TABLE systems (
			id TEXT PRIMARY KEY, name TEXT, host TEXT, port INTEGER,
			status TEXT, info TEXT, users TEXT, created TEXT, updated TEXT
		)`,
		`CREATE TABLE fingerprints (
			id TEXT PRIMARY KEY, system TEXT, token TEXT, fingerprint TEXT, updated TEXT
		)`,
		`CREATE TABLE alerts (
			id TEXT PRIMARY KEY, user TEXT, system TEXT, name TEXT, type TEXT,
			value REAL, min REAL, triggered BOOLEAN, state TEXT, created TEXT, updated TEXT
		)`,
		`CREATE TABLE users (
			id TEXT PRIMARY KEY, email TEXT, username TEXT, role TEXT, verified BOOLEAN,
			password TEXT, tokenKey TEXT, created TEXT, updated TEXT
		)`,
		`CREATE TABLE network_monitors (
			id TEXT PRIMARY KEY, system TEXT, name TEXT, type TEXT, host TEXT,
			port INTEGER, created TEXT, updated TEXT
		)`,
		// System 1: a web server
		`INSERT INTO systems (id, name, host, port, status, info)
		 VALUES ('sys-1', 'web-server-1', '192.168.1.10', 45876, 'up', '{"role":"web"}')`,
		// System 2: a database server
		`INSERT INTO systems (id, name, host, port, status)
		 VALUES ('sys-2', 'db-server-1', '192.168.1.11', 45876, 'up')`,
		// Fingerprints with tokens for both systems
		`INSERT INTO fingerprints (id, system, token, fingerprint)
		 VALUES ('fp-1', 'sys-1', 'beszel-token-sys1-abc123', 'fp-sys1-xyz')`,
		`INSERT INTO fingerprints (id, system, token, fingerprint)
		 VALUES ('fp-2', 'sys-2', 'beszel-token-sys2-def456', 'fp-sys2-uvw')`,
		// Alert thresholds
		`INSERT INTO alerts (id, system, name, type, value, min, triggered)
		 VALUES ('alert-1', 'sys-1', 'High CPU', 'cpu', 90, 0, false)`,
		`INSERT INTO alerts (id, system, name, type, value, min, triggered)
		 VALUES ('alert-2', 'sys-1', 'High Memory', 'memory', 85, 0, true)`,
		`INSERT INTO alerts (id, system, name, type, value, min, triggered)
		 VALUES ('alert-3', 'sys-2', 'Disk Almost Full', 'disk', 95, 0, false)`,
		// Users (with secrets that must NOT be imported)
		`INSERT INTO users (id, email, username, role, verified, password, tokenKey)
		 VALUES ('user-1', 'admin@example.com', 'admin', 'admin', true, 'SECRET-PASSWORD-HASH', 'SECRET-TOKEN-KEY')`,
		`INSERT INTO users (id, email, username, role, verified, password, tokenKey)
		 VALUES ('user-2', 'viewer@example.com', 'viewer', 'readonly', true, 'SECRET-PASSWORD-HASH2', 'SECRET-TOKEN-KEY2')`,
		// Network monitors
		`INSERT INTO network_monitors (id, system, name, type, host, port)
		 VALUES ('nm-1', 'sys-1', 'Gateway Ping', 'ping', '192.168.1.1', 0)`,
		`INSERT INTO network_monitors (id, system, name, type, host, port)
		 VALUES ('nm-2', 'sys-1', 'Router TCP', 'tcp', '192.168.1.1', 443)`,
	}
	for _, stmt := range statements {
		if _, err := db.Exec(stmt); err != nil {
			t.Fatalf("exec: %s: %v", stmt, err)
		}
	}
	return path
}

func TestImportBeszelAdoptionSystemsAlertsUsersNetworkMonitors(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeBeszelAdoptionSQLite(t)

	// First import.
	result, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}

	// Systems should be imported as hosts.
	if result.Systems != 2 {
		t.Errorf("systems: got %d, want 2", result.Systems)
	}
	if len(result.ImportedSystems) != 2 {
		t.Errorf("imported systems: got %d, want 2", len(result.ImportedSystems))
	}

	// Alerts should be imported as metric alert rules.
	if result.Alerts != 3 {
		t.Errorf("alerts: got %d, want 3", result.Alerts)
	}

	// Users should be reported as skipped (read-only, no secrets imported).
	if len(result.SkippedUsers) != 2 {
		t.Errorf("skipped users: got %d, want 2", len(result.SkippedUsers))
	}

	// Network monitors should be imported as monitors.
	// (2 network monitors + 0 from the monitors collection)
	if result.Monitors < 2 {
		t.Errorf("monitors: got %d, want at least 2", result.Monitors)
	}

	// Verify hosts were created with source="beszel".
	hosts, err := st.ListHosts(ctx, "beszel")
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 2 {
		t.Errorf("hosts with source=beszel: got %d, want 2", len(hosts))
	}

	// Verify the Beszel token hash was stored (can look up by token).
	host, err := st.FindHostByBeszelToken(ctx, "beszel-token-sys1-abc123")
	if err != nil {
		t.Errorf("find host by beszel token: %v", err)
	}
	if host == nil || host.Name != "web-server-1" {
		t.Errorf("host by token: got %+v, want web-server-1", host)
	}

	// Verify no secrets leaked into warnings.
	warningText := strings.Join(result.Warnings, "\n")
	for _, secret := range []string{"SECRET-PASSWORD-HASH", "SECRET-TOKEN-KEY", "beszel-token-sys1-abc123", "beszel-token-sys2-def456"} {
		if strings.Contains(warningText, secret) {
			t.Errorf("secret %q leaked into warnings", secret)
		}
	}

	// Second import: must be idempotent (no changes).
	result2, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if result2.Systems != 0 {
		t.Errorf("repeat systems: got %d, want 0 (idempotent)", result2.Systems)
	}
	if result2.Alerts != 0 {
		t.Errorf("repeat alerts: got %d, want 0 (idempotent)", result2.Alerts)
	}

	// Host count should be unchanged.
	hosts2, err := st.ListHosts(ctx, "beszel")
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts2) != 2 {
		t.Errorf("hosts after repeat: got %d, want 2", len(hosts2))
	}
}

func TestImportBeszelAdoptionDryRun(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeBeszelAdoptionSQLite(t)

	result, err := ImportBeszelSQLite(ctx, st, path, true)
	if err != nil {
		t.Fatal(err)
	}

	// Dry run should report what would be imported.
	if result.Systems != 2 {
		t.Errorf("dry-run systems: got %d, want 2", result.Systems)
	}
	if result.Alerts != 3 {
		t.Errorf("dry-run alerts: got %d, want 3", result.Alerts)
	}

	// Dry run must not write anything.
	hosts, err := st.ListHosts(ctx, "beszel")
	if err != nil {
		t.Fatal(err)
	}
	if len(hosts) != 0 {
		t.Errorf("dry-run wrote %d hosts, want 0", len(hosts))
	}
}

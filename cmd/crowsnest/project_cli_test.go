package main

import (
	"bytes"
	"database/sql"
	"os"
	"path/filepath"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestCLIProjectFlagScopesApplyMarkAndImport(t *testing.T) {
	pool := testdb.New(t)
	ctx := t.Context()
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_cli', 'CLI workspace', 'cli-workspace');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_cli', 'ws_cli', 'CLI project', 'cli-project');
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		SELECT 'proj_cli', module, true, '{}'::jsonb, 90 FROM project_module WHERE project_id = 'proj_default'`); err != nil {
		t.Fatal(err)
	}

	configPath := filepath.Join(t.TempDir(), "crowsnest.yaml")
	if err := os.WriteFile(configPath, []byte("version: 1\ndomains:\n  - name: cli.example.com\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	var out bytes.Buffer
	if err := applyConfig(ctx, []string{"--project", "proj_cli", configPath}, pool, func(string) string { return "" }, nil, &out); err != nil {
		t.Fatalf("apply --project: %v", err)
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM domains WHERE project_id = 'proj_cli' AND name = 'cli.example.com'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("project CLI domains = %d err=%v, want 1", count, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM domains WHERE project_id = 'proj_default' AND name = 'cli.example.com'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("default project inherited applied domain: count=%d err=%v", count, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM change_events WHERE project_id = 'proj_cli' AND kind = 'config'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("project CLI config change events = %d err=%v, want 1", count, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM change_events WHERE project_id = 'proj_default' AND kind = 'config'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("default project got config change event: count=%d err=%v", count, err)
	}
	if err := applyConfig(ctx, []string{"--project", "proj_missing", configPath}, pool, func(string) string { return "" }, nil, &out); err == nil {
		t.Fatal("apply with a missing project succeeded")
	}

	out.Reset()
	if err := markCommand(ctx, []string{"deploy", "--version", "v-cli", "--project", "proj_cli"}, pool, &out); err != nil {
		t.Fatalf("mark --project: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM change_events WHERE project_id = 'proj_cli' AND kind = 'deploy' AND version = 'v-cli'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("project CLI deploy events = %d err=%v, want 1", count, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM change_events WHERE project_id = 'proj_default' AND version = 'v-cli'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("default project got deploy event: count=%d err=%v", count, err)
	}

	kumaPath := filepath.Join(t.TempDir(), "kuma.db")
	db, err := sql.Open("sqlite", kumaPath)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`CREATE TABLE monitor (
		id INTEGER PRIMARY KEY, name TEXT, active INTEGER NOT NULL DEFAULT 1,
		interval INTEGER NOT NULL DEFAULT 60, url TEXT, type TEXT,
		hostname TEXT, port INTEGER, keyword TEXT, maxretries INTEGER NOT NULL DEFAULT 0,
		upside_down INTEGER NOT NULL DEFAULT 0, accepted_statuscodes_json TEXT,
		method TEXT, headers TEXT, auth_method TEXT, basic_auth_user TEXT,
		basic_auth_pass TEXT, push_token TEXT, retry_interval INTEGER NOT NULL DEFAULT 0,
		resend_interval INTEGER NOT NULL DEFAULT 0
	)`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO monitor (id, name, active, interval, url, type) VALUES (10, 'CLI imported', 1, 60, 'https://cli-import.example', 'http')`); err != nil {
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	out.Reset()
	if err := importCommand(ctx, []string{"uptime-kuma", "--sqlite", kumaPath, "--project", "proj_cli"}, pool, &out); err != nil {
		t.Fatalf("import --project: %v", err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM monitors WHERE project_id = 'proj_cli' AND name = 'CLI imported'`).Scan(&count); err != nil || count != 1 {
		t.Fatalf("project CLI imported monitors = %d err=%v, want 1", count, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM monitors WHERE project_id = 'proj_default' AND name = 'CLI imported'`).Scan(&count); err != nil || count != 0 {
		t.Fatalf("default project got imported monitor: count=%d err=%v", count, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE workspace_id = 'ws_cli' AND kind = 'monitor.check' AND payload->>'project_id' = 'proj_cli'`).Scan(&count); err != nil || count == 0 {
		t.Fatalf("project CLI import jobs = %d err=%v, want at least 1", count, err)
	}
	if err := importCommand(ctx, []string{"uptime-kuma", "--sqlite", kumaPath, "--project", "proj_missing"}, pool, &out); err == nil {
		t.Fatal("import with a missing project succeeded")
	}
	if err := importCommand(ctx, []string{"beszel", "--sqlite", kumaPath, "--project", "proj_missing"}, pool, &out); err == nil {
		t.Fatal("beszel import with a missing project succeeded")
	}
}

package api

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func makeKumaSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kuma.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE monitor (
			id INTEGER PRIMARY KEY,
			name TEXT,
			active INTEGER NOT NULL DEFAULT 1,
			interval INTEGER NOT NULL DEFAULT 20,
			url TEXT,
			type TEXT,
			hostname TEXT,
			port INTEGER,
			keyword TEXT,
			maxretries INTEGER NOT NULL DEFAULT 0,
			upside_down INTEGER NOT NULL DEFAULT 0,
			accepted_statuscodes_json TEXT,
			method TEXT,
			headers TEXT,
			auth_method TEXT,
			basic_auth_user TEXT,
			basic_auth_pass TEXT,
			push_token TEXT,
			retry_interval INTEGER NOT NULL DEFAULT 0,
			resend_interval INTEGER NOT NULL DEFAULT 0
		)`,
		`CREATE TABLE tag (id INTEGER PRIMARY KEY, name TEXT)`,
		`INSERT INTO tag (id, name) VALUES (1, 'production')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := db.Exec(`INSERT INTO monitor
		(id, name, active, interval, url, type, maxretries, upside_down, accepted_statuscodes_json, method, headers, auth_method, basic_auth_user, basic_auth_pass, retry_interval)
		VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`,
		1, "Site", 1, 120, "https://www.example.com/health", "http", 2, 0, `["200-299"]`, "GET", `{"X-Test":"1"}`, "basic", "u", "p", 0); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO monitor (id, name, active, interval, type, push_token) VALUES (?, ?, ?, ?, ?, ?)`,
		2, "Push", 0, 60, "push", "kuma-token"); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`INSERT INTO monitor (id, name, active, interval, url, type) VALUES (?, ?, ?, ?, ?, ?)`,
		3, "Game", 1, 60, "example.invalid", "steam"); err != nil {
		t.Fatal(err)
	}
	return path
}

func TestImportKumaSQLite(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	queue := jobs.NewQueue(pool)
	ctx := t.Context()
	domain, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	path := makeKumaSQLite(t)

	dryRun, err := ImportKumaSQLite(ctx, st, queue, path, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(dryRun.Imported) != 2 || len(dryRun.Skipped) != 1 {
		t.Fatalf("dry run result: %#v", dryRun)
	}
	if len(dryRun.Warnings) != 0 {
		t.Fatalf("imported tags must not produce an optional-object warning: %#v", dryRun.Warnings)
	}
	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(monitors) != 0 {
		t.Fatalf("dry run wrote %d monitors", len(monitors))
	}
	var jobCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'monitor.check'`).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if jobCount != 0 {
		t.Fatalf("dry run queued %d jobs", jobCount)
	}

	result, err := ImportKumaSQLite(ctx, st, queue, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Imported) != 2 || len(result.Skipped) != 1 {
		t.Fatalf("import result: %#v", result)
	}
	monitors, err = st.ListMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(monitors) != 2 {
		t.Fatalf("created %d monitors, want 2", len(monitors))
	}
	byName := map[string]store.Monitor{}
	for _, monitor := range monitors {
		byName[monitor.Name] = monitor
	}
	site := byName["Site"]
	if site.Type != "http" || site.IntervalSeconds != 120 || site.Retries != 2 || site.Status != "up" {
		t.Fatalf("SQLite site mapping: %+v", site)
	}
	if site.Source != kumaImportSource || site.SourceID != "1" {
		t.Fatalf("SQLite site provenance: %+v", site)
	}
	if site.DomainID == nil || *site.DomainID != domain.ID {
		t.Fatalf("SQLite domain link: %+v", site.DomainID)
	}
	var siteConfig map[string]any
	if err := json.Unmarshal(site.Config, &siteConfig); err != nil {
		t.Fatal(err)
	}
	codes, ok := siteConfig["acceptedStatuses"].([]any)
	if !ok || len(codes) != 1 || codes[0] != "200-299" {
		t.Fatalf("accepted status codes: %#v", siteConfig["acceptedStatuses"])
	}
	headers, ok := siteConfig["headers"].(map[string]any)
	if !ok || headers["X-Test"] != "1" || headers["Authorization"] == "" {
		t.Fatalf("SQLite headers/auth: %#v", siteConfig["headers"])
	}
	push := byName["Push"]
	if push.Type != "push" || push.Status != "paused" || push.PausedAt == nil {
		t.Fatalf("SQLite push mapping: %+v", push)
	}
	if push.Source != kumaImportSource || push.SourceID != "2" {
		t.Fatalf("SQLite push provenance: %+v", push)
	}
	var pushConfig map[string]any
	if err := json.Unmarshal(push.Config, &pushConfig); err != nil || pushConfig["pushToken"] != "kuma-token" {
		t.Fatalf("push token was not preserved: %s (%v)", push.Config, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'monitor.check'`).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if jobCount != 1 {
		t.Fatalf("active import queued %d jobs, want 1", jobCount)
	}

	repeat, err := ImportKumaSQLite(ctx, st, queue, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(repeat.Imported) != 0 || len(repeat.Skipped) != 3 {
		t.Fatalf("repeat import is not idempotent: %#v", repeat)
	}
	monitors, err = st.ListMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(monitors) != 2 {
		t.Fatalf("repeat import created duplicates: %d monitors", len(monitors))
	}
}

func TestImportKumaSQLiteRejectsInvalidDatabase(t *testing.T) {
	pool := testdb.New(t)
	_, err := ImportKumaSQLite(t.Context(), store.New(pool), nil, t.TempDir(), true)
	if err == nil {
		t.Fatal("a directory must not be accepted as a SQLite database")
	}
}

func TestMapKumaMonitorKeywordInversion(t *testing.T) {
	for _, raw := range []map[string]any{
		{"name": "Keyword", "type": "keyword", "url": "https://example.com", "keyword": `[{"value":"ok","invert":true}]`},
		normalizeKumaSQLiteRow(map[string]any{"name": "Keyword", "type": "keyword", "url": "https://example.com", "keyword": "ok", "invert_keyword": int64(1)}),
	} {
		src := mapKumaMonitor(raw)
		if src.Reason != "" {
			t.Fatalf("keyword mapping failed: %s", src.Reason)
		}
		var config map[string]any
		if err := json.Unmarshal(src.Monitor.Config, &config); err != nil {
			t.Fatal(err)
		}
		if config["keyword"] != "ok" || config["keywordType"] != "absent" {
			t.Fatalf("inverted keyword config: %#v", config)
		}
	}
}

func TestImportKumaSQLiteUpdatesBySourceID(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	queue := jobs.NewQueue(pool)
	ctx := t.Context()
	path := makeKumaSQLite(t)
	first, err := ImportKumaSQLite(ctx, st, queue, path, false)
	if err != nil {
		t.Fatal(err)
	}
	var original store.Monitor
	for _, item := range first.Imported {
		if item.Monitor.Name == "Site" {
			original = item.Monitor
		}
	}
	if original.ID == "" {
		t.Fatal("initial import did not create Site")
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE monitor SET name = ?, url = ?, interval = ? WHERE id = ?`, "Site renamed", "https://www.example.com/changed", 180, 1); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	second, err := ImportKumaSQLite(ctx, st, queue, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(second.Imported) != 1 || second.Imported[0].Action != "updated" || len(second.Skipped) != 2 {
		t.Fatalf("source-id update result: %#v", second)
	}
	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(monitors) != 2 {
		t.Fatalf("source-id update created a duplicate: %d monitors", len(monitors))
	}
	var updated store.Monitor
	for _, monitor := range monitors {
		if monitor.Name == "Site renamed" {
			updated = monitor
		}
	}
	if updated.ID != original.ID || updated.Target != "https://www.example.com/changed" || updated.IntervalSeconds != 180 || updated.SourceID != "1" {
		t.Fatalf("source-id update did not update the original row: %+v", updated)
	}
	third, err := ImportKumaSQLite(ctx, st, queue, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(third.Imported) != 0 || len(third.Skipped) != 3 {
		t.Fatalf("unchanged source-id repeat was not idempotent: %#v", third)
	}
}

func TestImportKumaSQLiteAdoptsLegacyRow(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	queue := jobs.NewQueue(pool)
	ctx := t.Context()
	legacy, err := st.CreateMonitor(ctx, store.Monitor{
		Name: "Site", Type: "http", Target: "https://www.example.com/health", IntervalSeconds: 60, TimeoutSeconds: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	result, err := ImportKumaSQLite(ctx, st, queue, makeKumaSQLite(t), false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Imported) != 2 || len(result.Skipped) != 1 {
		t.Fatalf("legacy adoption result: %#v", result)
	}
	adoptedAction := ""
	for _, item := range result.Imported {
		if item.Monitor.ID == legacy.ID {
			adoptedAction = item.Action
		}
	}
	if adoptedAction != "adopted" {
		t.Fatalf("legacy row was not adopted: %#v", result.Imported)
	}
	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(monitors) != 2 {
		t.Fatalf("legacy adoption created a duplicate: %d monitors", len(monitors))
	}
	var adopted store.Monitor
	for _, monitor := range monitors {
		if monitor.Name == "Site" {
			adopted = monitor
		}
	}
	if adopted.ID != legacy.ID || adopted.Source != kumaImportSource || adopted.SourceID != "1" || adopted.IntervalSeconds != 120 {
		t.Fatalf("legacy row was not backfilled and updated: %+v", adopted)
	}
}

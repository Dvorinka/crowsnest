// Ported from Dvorinka/beszel PocketBase website monitor regressions (MIT, henrygd).
package api

import (
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func makeBeszelMonitorSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "beszel-monitors.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE domains (id TEXT PRIMARY KEY, domain_name TEXT, active BOOLEAN, ssl_alert_enabled BOOLEAN, created TEXT, updated TEXT)`,
		`CREATE TABLE monitors (
			id TEXT PRIMARY KEY, name TEXT, type TEXT, url TEXT, hostname TEXT, port INTEGER,
			method TEXT, headers TEXT, body TEXT, interval NUMERIC, timeout NUMERIC, retries NUMERIC,
			retry_interval NUMERIC, max_redirects NUMERIC, keyword TEXT, json_query TEXT,
			expected_value TEXT, invert_keyword BOOLEAN, dns_resolve_server TEXT, dns_resolver_mode TEXT,
			active BOOLEAN, ignore_tls_error BOOLEAN, tags JSON, description TEXT, status TEXT,
			last_check TEXT, uptime_stats JSON, user TEXT, cert_expiry_notification BOOLEAN,
			cert_expiry_days NUMERIC, notify_on_down BOOLEAN, notify_on_recover BOOLEAN,
			notify_on_response_time BOOLEAN, response_time_threshold NUMERIC,
			notify_on_uptime_drop BOOLEAN, uptime_threshold NUMERIC, notify_repeated_failures BOOLEAN,
			consecutive_failures NUMERIC, quiet_hours_enabled BOOLEAN, quiet_hours_start TEXT,
			quiet_hours_end TEXT, db_username TEXT, db_password TEXT, db_name TEXT,
			mqtt_topic TEXT, grpc_keyword TEXT
		)`,
		`CREATE TABLE network_monitors (id TEXT PRIMARY KEY, system TEXT, target TEXT, protocol TEXT, enabled BOOLEAN)`,
		`INSERT INTO domains (id, domain_name, active, ssl_alert_enabled, created, updated) VALUES ('dom-1', 'example.com', 1, 0, '2026-01-01 00:00:00', '2026-01-01 00:00:00')`,
		`INSERT INTO network_monitors (id, system, target, protocol, enabled) VALUES ('net-1', 'SYSTEM-SECRET', '192.0.2.1', 'icmp', 1)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	rows := []struct {
		query string
		args  []any
	}{
		{`INSERT INTO monitors (id, name, type, url, active, interval, timeout, retries, method, headers, body, max_redirects, ignore_tls_error) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?, ?)`, []any{"mon-http", "Site", "https", "https://example.com/health", 1, 120, 20, 2, "POST", `{"X-Test":"1"}`, "hello", 10, 0}},
		{`INSERT INTO monitors (id, name, type, hostname, port, active, interval, timeout, retries) VALUES (?, ?, ?, ?, ?, ?, ?, ?, ?)`, []any{"mon-tcp", "TCP", "tcp", "example.com", 8080, 1, 60, 10, 0}},
		{`INSERT INTO monitors (id, name, type, hostname, dns_resolver_mode, active) VALUES (?, ?, ?, ?, ?, ?)`, []any{"mon-dns", "DNS", "dns", "example.com", "MX", 1}},
		{`INSERT INTO monitors (id, name, type, url, keyword, invert_keyword, active) VALUES (?, ?, ?, ?, ?, ?, ?)`, []any{"mon-keyword", "Keyword", "keyword", "https://example.com", "ok", 1, 0}},
		{`INSERT INTO monitors (id, name, type, url, json_query, expected_value, active) VALUES (?, ?, ?, ?, ?, ?, ?)`, []any{"mon-json", "JSON", "json-query", "https://example.com", "data.status", "ok", 1}},
		{`INSERT INTO monitors (id, name, type, url, active) VALUES (?, ?, ?, ?, ?)`, []any{"mon-ws", "WebSocket", "websocket-upgrade", "wss://example.com/socket", 1}},
		{`INSERT INTO monitors (id, name, type, url, active) VALUES (?, ?, ?, ?, ?)`, []any{"mon-invalid", "Invalid", "http", "https://example.com", "perhaps"}},
		{`INSERT INTO monitors (id, name, type, url, active) VALUES (?, ?, ?, ?, ?)`, []any{"mon-missing", "Missing", "http", "https://example.com", nil}},
		{`INSERT INTO monitors (id, name, type, db_username, db_password) VALUES (?, ?, ?, ?, ?)`, []any{"mon-db", "Database", "mysql", "DB-USER-SECRET", "DB-PASS-SECRET"}},
		{`INSERT INTO monitors (id, name, type, hostname, dns_resolve_server) VALUES (?, ?, ?, ?, ?)`, []any{"mon-custom-dns", "Custom DNS", "dns", "example.com", "192.0.2.53"}},
	}
	for _, row := range rows {
		if _, err := db.Exec(row.query, row.args...); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func TestImportBeszelSQLiteWebsiteMonitorsDryRunImportAndRepeat(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeBeszelMonitorSQLite(t)

	dryRun, err := ImportBeszelSQLite(ctx, st, path, true)
	if err != nil {
		t.Fatal(err)
	}
	if dryRun.Domains != 1 || dryRun.Monitors != 8 || len(dryRun.ImportedMonitors) != 8 || len(dryRun.SkippedMonitors) != 2 {
		t.Fatalf("monitor dry-run plan: %#v", dryRun)
	}
	for _, table := range []string{"domains", "monitors", "jobs", "notifications"} {
		if count := beszelTableCount(t, ctx, pool, table); count != 0 {
			t.Errorf("dry run wrote %s: %d rows", table, count)
		}
	}
	warnings := strings.Join(dryRun.Warnings, "\n")
	for _, secret := range []string{"DB-USER-SECRET", "DB-PASS-SECRET", "SYSTEM-SECRET"} {
		if strings.Contains(warnings, secret) {
			t.Errorf("source secret appeared in warnings: %s", secret)
		}
	}
	for _, want := range []string{"network_monitors collection", "database connection profiles", "custom DNS resolvers"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("missing warning %q in %s", want, warnings)
		}
	}

	result, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.Domains != 1 || result.Monitors != 8 || len(result.ImportedMonitors) != 8 {
		t.Fatalf("monitor import result: %#v", result)
	}
	domains, err := st.ListDomains(ctx, true)
	if err != nil || len(domains) != 1 {
		t.Fatalf("domains: %+v, %v", domains, err)
	}
	monitors, err := st.ListMonitors(ctx)
	if err != nil || len(monitors) != 8 {
		t.Fatalf("monitors after import: %+v, %v", monitors, err)
	}
	byName := map[string]store.Monitor{}
	for _, monitor := range monitors {
		byName[monitor.Name] = monitor
	}
	http := byName["Site"]
	if http.Source != beszelImportSource || http.SourceID != "mon-http" || http.Type != "http" || http.Target != "https://example.com/health" || http.IntervalSeconds != 120 || http.TimeoutSeconds != 20 || http.Retries != 2 {
		t.Fatalf("HTTP mapping: %+v", http)
	}
	if http.DomainID == nil || *http.DomainID != domains[0].ID {
		t.Fatalf("HTTP domain link: %+v", http)
	}
	var httpConfig map[string]any
	if err := json.Unmarshal(http.Config, &httpConfig); err != nil {
		t.Fatal(err)
	}
	if httpConfig["method"] != "POST" || httpConfig["body"] != "hello" || httpConfig["acceptedStatuses"].([]any)[0] != "200-299" {
		t.Fatalf("HTTP config: %#v", httpConfig)
	}
	tcp := byName["TCP"]
	tcpConfig := beszelMonitorConfig(t, tcp)
	if tcp.Type != "tcp" || tcp.Target != "example.com" || tcpConfig["port"] != float64(8080) {
		t.Fatalf("TCP mapping: %+v config=%#v", tcp, tcpConfig)
	}
	dns := byName["DNS"]
	dnsConfig := beszelMonitorConfig(t, dns)
	if dns.Type != "dns" || dns.Target != "example.com" || dnsConfig["recordType"] != "MX" {
		t.Fatalf("DNS mapping: %+v config=%#v", dns, dnsConfig)
	}
	keyword := byName["Keyword"]
	keywordConfig := beszelMonitorConfig(t, keyword)
	if keyword.Status != "paused" || keyword.PausedAt == nil || keywordConfig["keywordType"] != "absent" {
		t.Fatalf("paused keyword mapping: %+v config=%#v", keyword, keywordConfig)
	}
	jsonMonitor := byName["JSON"]
	jsonConfig := beszelMonitorConfig(t, jsonMonitor)
	if jsonMonitor.Type != "json" || jsonConfig["jsonPath"] != "data.status" || jsonConfig["expectedValue"] != "ok" {
		t.Fatalf("JSON mapping: %+v config=%#v", jsonMonitor, jsonConfig)
	}
	if websocket := byName["WebSocket"]; websocket.Type != "websocket" || websocket.Target != "wss://example.com/socket" {
		t.Fatalf("WebSocket mapping: %+v", websocket)
	}
	for _, name := range []string{"Invalid", "Missing"} {
		if monitor := byName[name]; monitor.Status != "up" || monitor.PausedAt != nil {
			t.Errorf("unknown active created unsafe monitor %s: %+v", name, monitor)
		}
	}
	if _, ok := byName["Database"]; ok {
		t.Fatal("database monitor with credentials was imported")
	}
	if _, ok := byName["Custom DNS"]; ok {
		t.Fatal("custom-resolver monitor was imported")
	}
	for _, table := range []string{"jobs", "notifications"} {
		if count := beszelTableCount(t, ctx, pool, table); count != 0 {
			t.Errorf("monitor import wrote %s: %d rows", table, count)
		}
	}

	repeat, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.Monitors != 0 || len(repeat.ImportedMonitors) != 0 {
		t.Fatalf("monitor repeat was not idempotent: %#v", repeat)
	}
	if count := beszelTableCount(t, ctx, pool, "monitors"); count != 8 {
		t.Fatalf("repeat changed monitor count to %d", count)
	}
}

func TestMapBeszelMonitorRejectsUnsafeOptions(t *testing.T) {
	for _, raw := range []map[string]any{
		{"name": "Site", "type": "http", "url": "https://example.com", "ignore_tls_error": "perhaps"},
		{"name": "Site", "type": "http", "url": "https://example.com", "max_redirects": "perhaps"},
		{"name": "Site", "type": "keyword", "url": "https://example.com", "ignore_tls_error": true},
	} {
		if mapping := mapBeszelMonitor(raw); mapping.skipReason == "" {
			t.Errorf("unsafe options were accepted: %#v", raw)
		}
	}
	mapping := mapBeszelMonitor(map[string]any{"name": "Site", "type": "keyword", "url": "https://example.com", "invert_keyword": "perhaps"})
	if !strings.Contains(strings.Join(mapping.warnings, "\n"), "invalid or missing invert_keyword") {
		t.Fatalf("invalid inversion was not warned about: %#v", mapping.warnings)
	}
}

func TestMapBeszelMonitorKeywordInversionDefaultsSafely(t *testing.T) {
	for _, raw := range []map[string]any{
		{"name": "Keyword", "type": "keyword", "url": "https://example.com", "keyword": "ok", "invert_keyword": "perhaps"},
		{"name": "Keyword", "type": "keyword", "url": "https://example.com", "keyword": "ok"},
	} {
		mapping := mapBeszelMonitor(raw)
		if mapping.skipReason != "" || mapping.invertKnown {
			t.Fatalf("unknown inversion was accepted as known: %#v", mapping)
		}
		var config map[string]any
		if err := json.Unmarshal(mapping.monitor.Config, &config); err != nil {
			t.Fatal(err)
		}
		if _, exists := config["keywordType"]; exists {
			t.Fatalf("new monitor did not use the safe present-keyword default: %#v", config)
		}
		if !strings.Contains(strings.Join(mapping.warnings, "\n"), "new monitors use present-keyword behavior") {
			t.Fatalf("missing safe create warning: %#v", mapping.warnings)
		}
	}
}

func beszelMonitorConfig(t *testing.T, monitor store.Monitor) map[string]any {
	t.Helper()
	var config map[string]any
	if err := json.Unmarshal(monitor.Config, &config); err != nil {
		t.Fatal(err)
	}
	return config
}

func TestImportBeszelSQLiteWebsiteMonitorUpdateAndLegacyAdoption(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeBeszelMonitorSQLite(t)
	legacy, err := st.CreateMonitor(ctx, store.Monitor{Name: "Site", Type: "http", Target: "https://example.com/health", IntervalSeconds: 60, TimeoutSeconds: 10})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMonitorPaused(ctx, legacy.ID, true); err != nil {
		t.Fatal(err)
	}
	legacyKeyword, err := st.CreateMonitor(ctx, store.Monitor{
		Name: "Keyword", Type: "keyword", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 10,
		Config: json.RawMessage(`{"keyword":"ok","keywordType":"absent"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMonitorPaused(ctx, legacyKeyword.ID, true); err != nil {
		t.Fatal(err)
	}
	lastCheck := time.Date(2026, 2, 3, 4, 5, 6, 0, time.UTC)
	nextRun := time.Date(2026, 3, 4, 5, 6, 7, 0, time.UTC)
	if _, err := pool.Exec(ctx, `UPDATE monitors SET last_check_at = $2, next_run_at = $3, region = 'eu', min_regions = 2, required_regions = 2 WHERE id = $1`, legacy.ID, lastCheck, nextRun); err != nil {
		t.Fatal(err)
	}
	before, err := st.MonitorByID(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE monitors SET active = 'perhaps' WHERE id = 'mon-http'`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE monitors SET invert_keyword = 'perhaps' WHERE id = 'mon-keyword'`); err != nil {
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
	adopted := false
	for _, item := range result.ImportedMonitors {
		if item.Monitor.ID == legacy.ID && item.Action == "adopted" {
			adopted = true
		}
	}
	if !adopted {
		t.Fatalf("legacy monitor was not adopted: %#v", result.ImportedMonitors)
	}
	after, err := st.MonitorByID(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Source != beszelImportSource || after.SourceID != "mon-http" || after.Status != before.Status || !after.PausedAt.Equal(*before.PausedAt) || !after.LastCheckAt.Equal(*before.LastCheckAt) || !after.NextRunAt.Equal(before.NextRunAt) || after.Region != "eu" || after.MinRegions != 2 || after.RequiredRegions != 2 {
		t.Fatalf("adoption changed operational state: before=%+v after=%+v", before, after)
	}
	if !strings.Contains(strings.Join(result.Warnings, "\n"), "existing pause state was preserved") {
		t.Fatalf("missing invalid-active adoption warning: %#v", result.Warnings)
	}
	afterKeyword, err := st.MonitorByID(ctx, legacyKeyword.ID)
	if err != nil {
		t.Fatal(err)
	}
	keywordConfig := beszelMonitorConfig(t, afterKeyword)
	if afterKeyword.SourceID != "mon-keyword" || afterKeyword.Status != "paused" || keywordConfig["keywordType"] != "absent" {
		t.Fatalf("invalid inversion changed adopted keyword state: %+v config=%#v", afterKeyword, keywordConfig)
	}
	if !strings.Contains(strings.Join(result.Warnings, "\n"), "updates preserve the existing keyword match state") {
		t.Fatalf("missing invalid-inversion preservation warning: %#v", result.Warnings)
	}

	db, err = sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE monitors SET interval = 180, url = 'https://example.com/changed' WHERE id = 'mon-http'`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	updatedResult, err := ImportBeszelSQLite(ctx, st, path, false)
	if err != nil {
		t.Fatal(err)
	}
	updated := false
	for _, item := range updatedResult.ImportedMonitors {
		if item.Monitor.ID == legacy.ID && item.Action == "updated" && item.Monitor.IntervalSeconds == 180 && item.Monitor.Target == "https://example.com/changed" {
			updated = true
		}
	}
	if !updated {
		t.Fatalf("source-ID update was not applied: %#v", updatedResult.ImportedMonitors)
	}
	after, err = st.MonitorByID(ctx, legacy.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after.Status != before.Status || !after.PausedAt.Equal(*before.PausedAt) || !after.LastCheckAt.Equal(*before.LastCheckAt) || !after.NextRunAt.Equal(before.NextRunAt) {
		t.Fatalf("source update changed operational state: before=%+v after=%+v", before, after)
	}
	if !strings.Contains(strings.Join(updatedResult.Warnings, "\n"), "existing pause state was preserved") {
		t.Fatalf("missing invalid-active update warning: %#v", updatedResult.Warnings)
	}
}

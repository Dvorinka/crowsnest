package testdb

import (
	"context"
	"fmt"
	"reflect"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/migrations"
)

const defaultTenancyPreviousVersion int64 = 20261220180000

var defaultTenancyProjectTables = []string{
	"domains", "domain_snapshots", "domain_changes", "monitors", "check_results",
	"check_rollups", "incidents", "incident_events", "maintenance_windows", "status_pages",
	"subdomains", "screenshots", "monitor_tags", "monitor_groups", "monitor_tag_links",
	"monitor_group_links", "monitor_notification_links", "maintenance_window_monitor_links",
	"maintenance_window_status_page_links", "check_result_imports", "app_events",
}

var defaultTenancyWorkspaceTables = []string{
	"api_keys", "notification_channels", "notification_rules", "notifications",
	"probes", "jobs", "events", "mcp_write_receipts",
}

var defaultTenancyGlobalTables = []string{
	"users", "sessions", "settings", "notification_routing_imports",
}

func defaultTenancyScopes() map[string]string {
	scopes := make(map[string]string, len(defaultTenancyProjectTables)+len(defaultTenancyWorkspaceTables))
	for _, table := range defaultTenancyProjectTables {
		scopes[table] = "project_id"
	}
	for _, table := range defaultTenancyWorkspaceTables {
		scopes[table] = "workspace_id"
	}
	return scopes
}

func defaultTenancyDefault(column string) string {
	if column == "project_id" {
		return "proj_default"
	}
	return "ws_default"
}

func defaultTenancyTarget(column string) string {
	if column == "project_id" {
		return "project"
	}
	return "workspace"
}

func defaultTenancyExec(t *testing.T, ctx context.Context, pool *pgxpool.Pool, statement string) {
	t.Helper()
	if _, err := pool.Exec(ctx, statement); err != nil {
		t.Fatalf("execute fixture statement: %v\n%s", err, statement)
	}
}

func seedDefaultTenancyFixture(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	statements := []string{
		`UPDATE settings SET org_name = 'Acme & Co', retention_days = 45 WHERE id = 1`,
		`INSERT INTO users (id, email, name, password_hash, role) VALUES
			('usr_owner', 'owner@example.test', 'Owner', 'hash', 'owner'),
			('usr_admin', 'admin@example.test', 'Admin', 'hash', 'admin'),
			('usr_viewer', 'viewer@example.test', 'Viewer', 'hash', 'viewer')`,
		`INSERT INTO sessions (id, user_id, token_hash, csrf_token, expires_at)
			VALUES ('sess_one', 'usr_owner', decode('01', 'hex'), 'csrf', now() + interval '1 hour')`,
		`INSERT INTO api_keys (id, user_id, name, prefix, token_hash, scopes)
			VALUES ('key_one', 'usr_owner', 'Key', 'prefix', decode('00', 'hex'), ARRAY['domains:read']::text[])`,
		`INSERT INTO domains (id, name, unicode_name, registrable, verification_token)
			VALUES ('dom_one', 'example.com', 'example.com', 'example.com', 'token')`,
		`INSERT INTO status_pages (id, slug, title, groups)
			VALUES ('stp_one', 'status', 'Status', '[]'::jsonb)`,
		`INSERT INTO domain_snapshots (domain_id, section, state, hash)
			VALUES ('dom_one', 'dns', 'confirmed', 'hash-one')`,
		`INSERT INTO domain_changes (domain_id, section, path, prior_value, next_value)
			VALUES ('dom_one', 'dns', 'records.A', '{}'::jsonb, '{"records.A":"192.0.2.1"}'::jsonb)`,
		`INSERT INTO subdomains (id, domain_id, subdomain, source)
			VALUES ('sub_one', 'dom_one', 'www.example.com', 'dns')`,
		`INSERT INTO screenshots (id, domain_id, url, png)
			VALUES ('shot_one', 'dom_one', 'https://example.com', decode('00', 'hex'))`,
		`INSERT INTO app_events (ts, name, source, distinct_id, key_id)
			VALUES (now(), 'page_view', 'http', 'user-1', 'key_one')`,
		`INSERT INTO monitors (id, name, type, target, domain_id, interval_seconds)
			VALUES ('mon_one', 'Example', 'http', 'https://example.com', 'dom_one', 60)`,
		`INSERT INTO check_results (monitor_id, status, latency_ms)
			VALUES ('mon_one', 'up', 123)`,
		`INSERT INTO check_rollups (monitor_id, day, total, up)
			VALUES ('mon_one', CURRENT_DATE, 1, 1)`,
		`INSERT INTO incidents (id, monitor_id, title, state)
			VALUES ('inc_one', 'mon_one', 'Example down', 'open')`,
		`INSERT INTO incident_events (incident_id, text) VALUES ('inc_one', 'opened')`,
		`INSERT INTO notification_channels (id, name, kind, target)
			VALUES ('chan_one', 'Ops', 'email', 'ops@example.test')`,
		`INSERT INTO notification_rules (id, name, event, match_type, match_value, channel_id)
			VALUES ('nrl_one', 'Down', 'down', 'all', '', 'chan_one')`,
		`INSERT INTO notifications (channel_id, subject, body)
			VALUES ('chan_one', 'Down', 'body')`,
		`INSERT INTO maintenance_windows (id, title, domain_id, monitor_id, starts_at, ends_at)
			VALUES ('mnt_one', 'Maintenance', 'dom_one', 'mon_one', now(), now() + interval '1 hour')`,
		`INSERT INTO probes (id, region) VALUES ('probe_one', 'eu-west')`,
		`INSERT INTO jobs (kind, payload) VALUES ('monitor.check', '{"monitor_id":"mon_one"}'::jsonb)`,
		`INSERT INTO events (type, subject_type, subject_id, data)
			VALUES ('domain.snapshot', 'domain', 'dom_one', '{}'::jsonb)`,
		`INSERT INTO monitor_tags (id, name) VALUES ('tag_one', 'prod')`,
		`INSERT INTO monitor_groups (id, name, status_page_id) VALUES ('grp_one', 'Core', 'stp_one')`,
		`INSERT INTO monitor_tag_links (monitor_id, tag_id, value) VALUES ('mon_one', 'tag_one', 'yes')`,
		`INSERT INTO monitor_group_links (monitor_id, group_id) VALUES ('mon_one', 'grp_one')`,
		`INSERT INTO monitor_notification_links (monitor_id, channel_id) VALUES ('mon_one', 'chan_one')`,
		`INSERT INTO notification_routing_imports (source) VALUES ('uptime-kuma')`,
		`INSERT INTO maintenance_window_monitor_links (window_id, monitor_id) VALUES ('mnt_one', 'mon_one')`,
		`INSERT INTO maintenance_window_status_page_links (window_id, status_page_id) VALUES ('mnt_one', 'stp_one')`,
		`INSERT INTO check_result_imports (source, source_id, monitor_id, check_result_id)
			SELECT 'uptime-kuma', 'result-1', 'mon_one', id FROM check_results WHERE monitor_id = 'mon_one' LIMIT 1`,
		`INSERT INTO mcp_write_receipts
			(actor_type, actor_id, user_id, idempotency_key, tool, subject_type, subject_id, request_hash, result)
			VALUES ('api_key', 'key_one', 'usr_owner', 'key-1', 'pause_monitor', 'monitor', 'mon_one', 'hash', '{}'::jsonb)`,
	}
	for _, statement := range statements {
		defaultTenancyExec(t, ctx, pool, statement)
	}
}

func defaultTenancyCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil {
		t.Fatalf("count %s: %v", table, err)
	}
	return count
}

func defaultTenancyCounts(t *testing.T, ctx context.Context, pool *pgxpool.Pool) map[string]int {
	t.Helper()
	tables := append(append(append([]string{}, defaultTenancyProjectTables...), defaultTenancyWorkspaceTables...), defaultTenancyGlobalTables...)
	counts := make(map[string]int, len(tables))
	for _, table := range tables {
		counts[table] = defaultTenancyCount(t, ctx, pool, table)
	}
	return counts
}

func assertDefaultTenancyCounts(t *testing.T, ctx context.Context, pool *pgxpool.Pool, want map[string]int) {
	t.Helper()
	for table, expected := range want {
		if got := defaultTenancyCount(t, ctx, pool, table); got != expected {
			t.Errorf("%s row count = %d, want %d", table, got, expected)
		}
	}
}

func assertDefaultTenancyScope(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table, column string) {
	t.Helper()
	defaultID := defaultTenancyDefault(column)
	var invalid int
	query := fmt.Sprintf(`SELECT count(*) FROM %s WHERE %s IS NULL OR %s <> $1`, table, column, column)
	if err := pool.QueryRow(ctx, query, defaultID).Scan(&invalid); err != nil {
		t.Fatalf("check %s.%s backfill: %v", table, column, err)
	}
	if invalid != 0 {
		t.Errorf("%s.%s has %d rows not assigned to %s", table, column, invalid, defaultID)
	}
	var nullable string
	if err := pool.QueryRow(ctx, `SELECT is_nullable FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`, table, column).Scan(&nullable); err != nil {
		t.Fatalf("inspect %s.%s nullability: %v", table, column, err)
	}
	if nullable != "NO" {
		t.Errorf("%s.%s is_nullable = %s, want NO", table, column, nullable)
	}
	var defaultExpression string
	if err := pool.QueryRow(ctx, `SELECT column_default FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`, table, column).Scan(&defaultExpression); err != nil {
		t.Fatalf("inspect %s.%s default: %v", table, column, err)
	}
	if !strings.Contains(defaultExpression, defaultID) {
		t.Errorf("%s.%s default = %q, want it to contain %q", table, column, defaultExpression, defaultID)
	}
	var foreignKeys int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_constraint
		WHERE conrelid = $1::regclass AND contype = 'f'
		  AND pg_get_constraintdef(oid) LIKE '%FOREIGN KEY (' || $2 || ')%'`, table, column).Scan(&foreignKeys); err != nil {
		t.Fatalf("inspect %s.%s foreign key: %v", table, column, err)
	}
	if foreignKeys != 1 {
		t.Errorf("%s.%s foreign key count = %d, want 1", table, column, foreignKeys)
	}
	var indexes int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_indexes
		WHERE schemaname = 'public' AND tablename = $1 AND indexname = $2`, table, table+"_"+column+"_idx").Scan(&indexes); err != nil {
		t.Fatalf("inspect %s.%s index: %v", table, column, err)
	}
	if indexes != 1 {
		t.Errorf("%s.%s scope index count = %d, want 1", table, column, indexes)
	}
}

func assertDefaultTenancy(t *testing.T, ctx context.Context, pool *pgxpool.Pool, counts map[string]int) {
	t.Helper()
	for table, column := range defaultTenancyScopes() {
		assertDefaultTenancyScope(t, ctx, pool, table, column)
	}
	assertDefaultTenancyCounts(t, ctx, pool, counts)
	for _, index := range []struct {
		table string
		name  string
	}{
		{"workspace_member", "workspace_member_user_id_idx"},
		{"project", "project_workspace_id_idx"},
		{"project_module", "project_module_enabled_idx"},
	} {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM pg_indexes
			WHERE schemaname = 'public' AND tablename = $1 AND indexname = $2`, index.table, index.name).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Errorf("index %s on %s count = %d, want 1", index.name, index.table, count)
		}
	}

	var workspaceName, workspaceSlug, projectID, projectName, projectSlug, projectWorkspace string
	if err := pool.QueryRow(ctx, `SELECT w.name, w.slug, p.id, p.name, p.slug, p.workspace_id
		FROM workspace w JOIN project p ON p.workspace_id = w.id WHERE w.id = 'ws_default'`).Scan(
		&workspaceName, &workspaceSlug, &projectID, &projectName, &projectSlug, &projectWorkspace); err != nil {
		t.Fatalf("read default workspace/project: %v", err)
	}
	if workspaceName != "Acme & Co" || workspaceSlug != "acme-co" || projectID != "proj_default" ||
		projectName != "Production site" || projectSlug != "production-site" || projectWorkspace != "ws_default" {
		t.Errorf("default tenancy = %q/%q %q/%q/%q/%q, want Acme & Co/acme-co proj_default/Production site/production-site/ws_default",
			workspaceName, workspaceSlug, projectID, projectName, projectSlug, projectWorkspace)
	}

	rows, err := pool.Query(ctx, `SELECT user_id, role FROM workspace_member ORDER BY user_id`)
	if err != nil {
		t.Fatal(err)
	}
	members := map[string]string{}
	for rows.Next() {
		var userID, role string
		if err := rows.Scan(&userID, &role); err != nil {
			rows.Close()
			t.Fatal(err)
		}
		members[userID] = role
	}
	rows.Close()
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	wantMembers := map[string]string{"usr_owner": "owner", "usr_admin": "admin", "usr_viewer": "viewer"}
	if !reflect.DeepEqual(members, wantMembers) {
		t.Errorf("workspace members = %#v, want %#v", members, wantMembers)
	}

	moduleRows, err := pool.Query(ctx, `SELECT module, enabled, retention_days FROM project_module`)
	if err != nil {
		t.Fatal(err)
	}
	modules := map[string]bool{}
	retention := map[string]int{}
	for moduleRows.Next() {
		var module string
		var enabled bool
		var days int
		if err := moduleRows.Scan(&module, &enabled, &days); err != nil {
			moduleRows.Close()
			t.Fatal(err)
		}
		modules[module] = enabled
		retention[module] = days
	}
	moduleRows.Close()
	if err := moduleRows.Err(); err != nil {
		t.Fatal(err)
	}
	if len(modules) != 11 {
		t.Errorf("project module count = %d, want 11", len(modules))
	}
	for module, enabled := range modules {
		want := module == "domains" || module == "uptime" || module == "status_pages"
		if enabled != want {
			t.Errorf("module %s enabled = %v, want %v", module, enabled, want)
		}
		if retention[module] != 45 {
			t.Errorf("module %s retention_days = %d, want 45", module, retention[module])
		}
	}

	for _, table := range defaultTenancyGlobalTables {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 AND column_name IN ('project_id', 'workspace_id')`, table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("global table %s unexpectedly gained a tenancy column", table)
		}
	}

	classified := make(map[string]bool, len(defaultTenancyProjectTables)+len(defaultTenancyWorkspaceTables)+len(defaultTenancyGlobalTables)+4)
	for table := range defaultTenancyScopes() {
		classified[table] = true
	}
	for _, table := range defaultTenancyGlobalTables {
		classified[table] = true
	}
	for _, table := range []string{"workspace", "workspace_member", "project", "project_module"} {
		classified[table] = true
	}
	tableRows, err := pool.Query(ctx, `SELECT table_name FROM information_schema.tables
		WHERE table_schema = 'public' AND table_type = 'BASE TABLE' AND table_name <> 'goose_db_version'`)
	if err != nil {
		t.Fatal(err)
	}
	for tableRows.Next() {
		var table string
		if err := tableRows.Scan(&table); err != nil {
			tableRows.Close()
			t.Fatal(err)
		}
		if !classified[table] {
			t.Errorf("pre-existing table %s has no tenancy scope classification", table)
		}
	}
	tableRows.Close()
	if err := tableRows.Err(); err != nil {
		t.Fatal(err)
	}
}

func assertDefaultTenancyRolledBack(t *testing.T, ctx context.Context, pool *pgxpool.Pool, counts map[string]int) {
	t.Helper()
	for table, column := range defaultTenancyScopes() {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`, table, column).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("rollback left %s.%s in place", table, column)
		}
	}
	for _, table := range []string{"workspace", "workspace_member", "project", "project_module"} {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
			WHERE table_schema = 'public' AND table_name = $1`, table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("rollback left table %s in place", table)
		}
	}
	assertDefaultTenancyCounts(t, ctx, pool, counts)
}

func assertDefaultTenancyLegacyInserts(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	defaultTenancyExec(t, ctx, pool, `INSERT INTO domains (id, name, unicode_name, registrable, verification_token)
		VALUES ('dom_legacy', 'legacy.example', 'legacy.example', 'legacy.example', 'token')`)
	defaultTenancyExec(t, ctx, pool, `INSERT INTO api_keys (id, user_id, name, prefix, token_hash, scopes)
		VALUES ('key_legacy', 'usr_owner', 'Legacy', 'legacy', decode('02', 'hex'), ARRAY['domains:read']::text[])`)
	defaultTenancyExec(t, ctx, pool, `INSERT INTO app_events (ts, name, source) VALUES (now(), 'legacy', 'http')`)
	defaultTenancyExec(t, ctx, pool, `INSERT INTO jobs (kind, payload) VALUES ('legacy', '{}'::jsonb)`)
	defaultTenancyExec(t, ctx, pool, `INSERT INTO notification_channels (id, name, kind, target)
		VALUES ('chan_legacy', 'Legacy', 'email', 'legacy@example.test')`)

	checks := []struct {
		query string
		want  string
	}{
		{`SELECT project_id FROM domains WHERE id = 'dom_legacy'`, "proj_default"},
		{`SELECT workspace_id FROM api_keys WHERE id = 'key_legacy'`, "ws_default"},
		{`SELECT project_id FROM app_events WHERE name = 'legacy' ORDER BY id DESC LIMIT 1`, "proj_default"},
		{`SELECT workspace_id FROM jobs WHERE kind = 'legacy' ORDER BY id DESC LIMIT 1`, "ws_default"},
		{`SELECT workspace_id FROM notification_channels WHERE id = 'chan_legacy'`, "ws_default"},
	}
	for _, check := range checks {
		var got string
		if err := pool.QueryRow(ctx, check.query).Scan(&got); err != nil {
			t.Fatalf("read legacy default: %v", err)
		}
		if got != check.want {
			t.Errorf("legacy default = %q, want %q (%s)", got, check.want, check.query)
		}
	}

	if _, err := pool.Exec(ctx, `INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id)
		VALUES ('dom_null', 'null.example', 'null.example', 'null.example', 'token', NULL)`); err == nil {
		t.Error("explicit NULL project_id was accepted")
	}
	if _, err := pool.Exec(ctx, `INSERT INTO api_keys (id, user_id, name, prefix, token_hash, scopes, workspace_id)
		VALUES ('key_null', 'usr_owner', 'Null', 'null', decode('03', 'hex'), ARRAY['domains:read']::text[], NULL)`); err == nil {
		t.Error("explicit NULL workspace_id was accepted")
	}
}

func assertTenancyResolution(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	rows, err := pool.Query(ctx, `SELECT id, COALESCE(last_project_id, '') FROM users ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var userID, projectID string
		if err := rows.Scan(&userID, &projectID); err != nil {
			t.Fatal(err)
		}
		if projectID != "proj_default" {
			t.Errorf("user %s last_project_id = %q, want proj_default", userID, projectID)
		}
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	var keyProject string
	if err := pool.QueryRow(ctx, `SELECT COALESCE(project_id, '') FROM api_keys WHERE id = 'key_one'`).Scan(&keyProject); err != nil {
		t.Fatal(err)
	}
	if keyProject != "proj_default" {
		t.Errorf("existing API key project_id = %q, want proj_default", keyProject)
	}
	for _, check := range []struct {
		table  string
		column string
	}{
		{"users", "last_project_id"},
		{"api_keys", "project_id"},
	} {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`, check.table, check.column).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Errorf("%s.%s column count = %d, want 1", check.table, check.column, count)
		}
	}
}

func assertTenancyResolutionRolledBack(t *testing.T, ctx context.Context, pool *pgxpool.Pool) {
	t.Helper()
	for _, check := range []struct {
		table  string
		column string
	}{
		{"users", "last_project_id"},
		{"api_keys", "project_id"},
	} {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
			WHERE table_schema = 'public' AND table_name = $1 AND column_name = $2`, check.table, check.column).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("rollback left %s.%s in place", check.table, check.column)
		}
	}
}

func TestDefaultTenancyMigrationRoundTrip(t *testing.T) {
	pool := Empty(t)
	provider, err := migrations.Provider(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, defaultTenancyPreviousVersion); err != nil {
		t.Fatalf("apply pre-tenancy migrations: %v", err)
	}
	seedDefaultTenancyFixture(t, ctx, pool)
	counts := defaultTenancyCounts(t, ctx, pool)

	if _, err := provider.UpTo(ctx, 20261220200000); err != nil {
		t.Fatalf("apply default tenancy migration: %v", err)
	}
	assertDefaultTenancy(t, ctx, pool, counts)
	assertTenancyResolution(t, ctx, pool)

	if _, err := provider.DownTo(ctx, defaultTenancyPreviousVersion); err != nil {
		t.Fatalf("roll back tenancy migrations: %v", err)
	}
	assertDefaultTenancyRolledBack(t, ctx, pool, counts)
	assertTenancyResolutionRolledBack(t, ctx, pool)

	if _, err := provider.UpTo(ctx, 20261220200000); err != nil {
		t.Fatalf("reapply tenancy migrations: %v", err)
	}
	assertDefaultTenancy(t, ctx, pool, counts)
	assertTenancyResolution(t, ctx, pool)
	assertDefaultTenancyLegacyInserts(t, ctx, pool)
}

func TestEntitiesAndChangesMigrationRoundTrip(t *testing.T) {
	pool := Empty(t)
	provider, err := migrations.Provider(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 20261220200000); err != nil {
		t.Fatalf("apply up to tenancy resolution: %v", err)
	}
	defaultTenancyExec(t, ctx, pool, `INSERT INTO domains (id, name, unicode_name, registrable, verification_token)
		VALUES ('dom_bf', 'backfill.example', 'backfill.example', 'backfill.example', 'tok')`)
	defaultTenancyExec(t, ctx, pool, `INSERT INTO monitors (id, name, type, target, domain_id, interval_seconds)
		VALUES ('mon_bf', 'Backfill Mon', 'http', 'https://backfill.example', 'dom_bf', 60)`)

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("apply entities migration: %v", err)
	}
	var entCount, linkCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM entities WHERE id IN ('ent_dom_dom_bf', 'ent_mon_mon_bf')`).Scan(&entCount); err != nil {
		t.Fatal(err)
	}
	if entCount != 2 {
		t.Fatalf("backfilled entities = %d, want 2", entCount)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM entity_links WHERE from_id = 'ent_mon_mon_bf' AND to_id = 'ent_dom_dom_bf' AND kind = 'checks'`).Scan(&linkCount); err != nil {
		t.Fatal(err)
	}
	if linkCount != 1 {
		t.Fatalf("backfilled entity links = %d, want 1", linkCount)
	}

	if _, err := provider.DownTo(ctx, 20261220200000); err != nil {
		t.Fatalf("roll back entities migration: %v", err)
	}
	for _, table := range []string{"entities", "entity_links", "change_events"} {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, table).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("rollback left table %s", table)
		}
	}
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("reapply entities migration: %v", err)
	}
}

func TestIngestFoundationMigrationRoundTrip(t *testing.T) {
	pool := Empty(t)
	provider, err := migrations.Provider(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	ctx := context.Background()
	if _, err := provider.UpTo(ctx, 20261221100000); err != nil {
		t.Fatalf("apply up to entities migration: %v", err)
	}
	if _, err := provider.UpTo(ctx, 20261221110000); err != nil {
		t.Fatalf("apply ingest foundation migration: %v", err)
	}
	tables := []string{"ingest_keys", "ingest_source_stats", "saved_measures", "event_field_roles", "webhook_mappings"}
	for _, tbl := range tables {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, tbl).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Errorf("table %s missing after up", tbl)
		}
	}
	if _, err := provider.DownTo(ctx, 20261221100000); err != nil {
		t.Fatalf("roll back ingest foundation migration: %v", err)
	}
	for _, tbl := range tables {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, tbl).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("rollback left table %s", tbl)
		}
	}
	if _, err := provider.UpTo(ctx, 20261221110000); err != nil {
		t.Fatalf("reapply ingest foundation migration: %v", err)
	}
}

func TestMetricsSoundingsMigrationRoundTrip(t *testing.T) {
	pool := New(t)
	ctx := t.Context()
	provider, err := migrations.Provider(pool)
	if err != nil {
		t.Fatalf("migration provider: %v", err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 20261221110000); err != nil {
		t.Fatalf("apply prior migrations: %v", err)
	}
	if _, err := provider.UpTo(ctx, 20261222100000); err != nil {
		t.Fatalf("apply metrics soundings migration: %v", err)
	}
	tables := []string{"scrape_targets", "metric_alert_rules"}
	for _, tbl := range tables {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, tbl).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 1 {
			t.Errorf("table %s missing after up", tbl)
		}
	}
	if _, err := provider.DownTo(ctx, 20261221110000); err != nil {
		t.Fatalf("roll back metrics soundings migration: %v", err)
	}
	for _, tbl := range tables {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = $1`, tbl).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Errorf("rollback left table %s", tbl)
		}
	}
	if _, err := provider.UpTo(ctx, 20261222100000); err != nil {
		t.Fatalf("reapply metrics soundings migration: %v", err)
	}
}

func TestCoreV11CloseoutMigrationRoundTrip(t *testing.T) {
	pool := New(t)
	ctx := t.Context()
	provider, err := migrations.Provider(pool)
	if err != nil {
		t.Fatalf("migration provider: %v", err)
	}
	defer provider.Close()
	if _, err := provider.UpTo(ctx, 20261222100000); err != nil {
		t.Fatalf("apply prior migrations: %v", err)
	}
	if _, err := provider.UpTo(ctx, 20261223010000); err != nil {
		t.Fatalf("apply core v1.1 closeout migration: %v", err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO users (id, email, name, password_hash, role) VALUES ('usr_wp', 'wp@example.test', 'WP', 'hash', 'owner');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_wp', 'ws_default', 'WP Project', 'wp-project');
		INSERT INTO notification_channels (id, name, kind, target, events, enabled, config, workspace_id)
		VALUES
			('chn_herald', 'Herald', 'herald', 'https://herald.example.test', '{down}', true, '{"apiKey":"k","from":"a@example.test","to":["b@example.test"]}', 'ws_default'),
			('chn_webpush', 'Push', 'webpush', 'workspace', '{down}', true, '{}', 'ws_default');
		INSERT INTO web_push_subscriptions (id, workspace_id, user_id, endpoint, p256dh, auth)
		VALUES ('wps_1', 'ws_default', 'usr_wp', 'https://push.example.test/sub', 'p256', 'auth');
		INSERT INTO notification_routing_imports (project_id, source)
		VALUES ('proj_default', 'uptime-kuma'), ('proj_wp', 'uptime-kuma');
	`); err != nil {
		t.Fatalf("seed closeout schema: %v", err)
	}
	var markerCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notification_routing_imports WHERE source = 'uptime-kuma'`).Scan(&markerCount); err != nil || markerCount != 2 {
		t.Fatalf("project-scoped routing markers = %d err=%v, want 2", markerCount, err)
	}
	if _, err := provider.DownTo(ctx, 20261222100000); err != nil {
		t.Fatalf("roll back core v1.1 closeout migration: %v", err)
	}
	var tblCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables WHERE table_schema = 'public' AND table_name = 'web_push_subscriptions'`).Scan(&tblCount); err != nil || tblCount != 0 {
		t.Fatalf("rollback left web_push_subscriptions: %d err=%v", tblCount, err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM notification_routing_imports WHERE source = 'uptime-kuma'`).Scan(&markerCount); err != nil || markerCount != 1 {
		t.Fatalf("rollback routing marker count = %d err=%v, want 1", markerCount, err)
	}
	if _, err := provider.UpTo(ctx, 20261223010000); err != nil {
		t.Fatalf("reapply core v1.1 closeout migration: %v", err)
	}
}

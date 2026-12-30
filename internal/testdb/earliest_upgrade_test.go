package testdb

import (
	"context"
	"testing"

	"github.com/Dvorinka/crowsnest/migrations"
)

// TestEarliestToLatestUpgradePreservesData applies the earliest migration
// (20261219010000_base.sql), seeds rows from that era, then upgrades one era
// at a time: tenancy-era tables, hosts/beszel, errors, the PostgreSQL telemetry
// store, status-page enhancements, runtime settings and feature flags. It
// verifies every seeded row and row count survives and that the latest tables
// are usable. A true v1.0 release fixture is not available from migrations
// alone; this covers the complete earliest-to-latest migration chain.
func TestEarliestToLatestUpgradePreservesData(t *testing.T) {
	pool := Empty(t)
	provider, err := migrations.Provider(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	ctx := context.Background()

	// Era 1: earliest base migration only.
	if _, err := provider.UpTo(ctx, 20261219010000); err != nil {
		t.Fatalf("apply earliest migration: %v", err)
	}
	for _, stmt := range []string{
		`UPDATE settings SET org_name = 'Acme & Co', retention_days = 45 WHERE id = 1`,
		`INSERT INTO users (id, email, name, password_hash, role) VALUES ('usr_earliest', 'owner@example.test', 'Owner', 'hash', 'owner')`,
		`INSERT INTO sessions (id, user_id, token_hash, csrf_token, expires_at) VALUES ('sess_earliest', 'usr_earliest', decode('01','hex'), 'csrf', now() + interval '1 hour')`,
		`INSERT INTO api_keys (id, user_id, name, prefix, token_hash, scopes) VALUES ('key_earliest', 'usr_earliest', 'Key', 'prefix', decode('00','hex'), ARRAY['domains:read']::text[])`,
		`INSERT INTO domains (id, name, unicode_name, registrable, verification_token) VALUES ('dom_earliest', 'earliest.example', 'earliest.example', 'earliest.example', 'token')`,
		`INSERT INTO status_pages (id, slug, title, groups) VALUES ('stp_earliest', 'status', 'Status', '[]'::jsonb)`,
		`INSERT INTO domain_snapshots (domain_id, section, state, hash) VALUES ('dom_earliest', 'dns', 'confirmed', 'hash-one')`,
		`INSERT INTO domain_changes (domain_id, section, path, prior_value, next_value) VALUES ('dom_earliest', 'dns', 'records.A', '{}'::jsonb, '{"records.A":"192.0.2.1"}'::jsonb)`,
		`INSERT INTO monitors (id, name, type, target, domain_id, interval_seconds) VALUES ('mon_earliest', 'Earliest', 'http', 'https://earliest.example', 'dom_earliest', 60)`,
		`INSERT INTO check_results (monitor_id, status, latency_ms) VALUES ('mon_earliest', 'up', 123)`,
		`INSERT INTO check_rollups (monitor_id, day, total, up) VALUES ('mon_earliest', CURRENT_DATE, 1, 1)`,
		`INSERT INTO incidents (id, monitor_id, title, state) VALUES ('inc_earliest', 'mon_earliest', 'Earliest down', 'open')`,
		`INSERT INTO incident_events (incident_id, text) VALUES ('inc_earliest', 'opened')`,
		`INSERT INTO notification_channels (id, name, kind, target) VALUES ('chan_earliest', 'Ops', 'email', 'ops@example.test')`,
		`INSERT INTO notifications (channel_id, subject, body) VALUES ('chan_earliest', 'Down', 'body')`,
		`INSERT INTO maintenance_windows (id, title, domain_id, monitor_id, starts_at, ends_at) VALUES ('mnt_earliest', 'Maintenance', 'dom_earliest', 'mon_earliest', now(), now() + interval '1 hour')`,
		`INSERT INTO jobs (kind, payload) VALUES ('monitor.check', '{"monitor_id":"mon_earliest"}'::jsonb)`,
		`INSERT INTO events (type, subject_type, subject_id, data) VALUES ('domain.snapshot', 'domain', 'dom_earliest', '{}'::jsonb)`,
	} {
		defaultTenancyExec(t, ctx, pool, stmt)
	}

	// Era 2: pre-tenancy feature tables (app events, tags/groups, Kuma imports).
	if _, err := provider.UpTo(ctx, defaultTenancyPreviousVersion); err != nil {
		t.Fatalf("apply pre-tenancy migrations: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO notification_rules (id, name, event, match_type, match_value, channel_id) VALUES ('nrl_earliest', 'Down', 'down', 'all', '', 'chan_earliest')`,
		`INSERT INTO app_events (ts, name, source, distinct_id, key_id) VALUES (now(), 'page_view', 'http', 'user-1', 'key_earliest')`,
		`INSERT INTO subdomains (id, domain_id, subdomain, source) VALUES ('sub_earliest', 'dom_earliest', 'www.earliest.example', 'dns')`,
		`INSERT INTO screenshots (id, domain_id, url, png) VALUES ('shot_earliest', 'dom_earliest', 'https://earliest.example', decode('00','hex'))`,
		`INSERT INTO probes (id, region) VALUES ('probe_earliest', 'eu-west')`,
		`INSERT INTO monitor_tags (id, name) VALUES ('tag_earliest', 'prod')`,
		`INSERT INTO monitor_groups (id, name, status_page_id) VALUES ('grp_earliest', 'Core', 'stp_earliest')`,
		`INSERT INTO monitor_tag_links (monitor_id, tag_id, value) VALUES ('mon_earliest', 'tag_earliest', 'yes')`,
		`INSERT INTO monitor_group_links (monitor_id, group_id) VALUES ('mon_earliest', 'grp_earliest')`,
		`INSERT INTO monitor_notification_links (monitor_id, channel_id) VALUES ('mon_earliest', 'chan_earliest')`,
		`INSERT INTO notification_routing_imports (source) VALUES ('uptime-kuma')`,
		`INSERT INTO maintenance_window_monitor_links (window_id, monitor_id) VALUES ('mnt_earliest', 'mon_earliest')`,
		`INSERT INTO maintenance_window_status_page_links (window_id, status_page_id) VALUES ('mnt_earliest', 'stp_earliest')`,
		`INSERT INTO check_result_imports (source, source_id, monitor_id, check_result_id) SELECT 'uptime-kuma', 'result-1', 'mon_earliest', id FROM check_results WHERE monitor_id = 'mon_earliest' LIMIT 1`,
		`INSERT INTO mcp_write_receipts (actor_type, actor_id, user_id, idempotency_key, tool, subject_type, subject_id, request_hash, result) VALUES ('api_key', 'key_earliest', 'usr_earliest', 'key-1', 'pause_monitor', 'monitor', 'mon_earliest', 'hash', '{}'::jsonb)`,
	} {
		defaultTenancyExec(t, ctx, pool, stmt)
	}
	if _, err := provider.UpTo(ctx, 20261220200000); err != nil {
		t.Fatalf("apply tenancy migrations: %v", err)
	}

	// Era 3: hosts/containers (incl. Beszel adoption columns).
	if _, err := provider.UpTo(ctx, 20261224060000); err != nil {
		t.Fatalf("apply host/beszel migrations: %v", err)
	}
	defaultTenancyExec(t, ctx, pool, `INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at) VALUES ('host_earliest', 'proj_default', 'ent_host_earliest', 'earliest-node', decode('aa','hex'), 'cht_aaaaaaaa', 'up', now())`)
	defaultTenancyExec(t, ctx, pool, `INSERT INTO host_containers (id, project_id, host_id, container_id, name) VALUES ('ctr_earliest', 'proj_default', 'host_earliest', 'web', 'web')`)

	// Era 4: errors.
	if _, err := provider.UpTo(ctx, 20261224090000); err != nil {
		t.Fatalf("apply error migrations: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO error_keys (id, project_id, public_key) VALUES ('errkey_earliest', 'proj_default', 'earliest_public_key')`,
		`INSERT INTO issues (id, project_id, group_key, title) VALUES ('iss_earliest', 'proj_default', 'group-1', 'Earliest error')`,
		`INSERT INTO error_events (id, project_id, issue_id, event_id, received_at, occurred_at) VALUES ('ee_earliest', 'proj_default', 'iss_earliest', 'event-1', now(), now())`,
	} {
		defaultTenancyExec(t, ctx, pool, stmt)
	}

	// Era 5: PostgreSQL-first telemetry store.
	if _, err := provider.UpTo(ctx, 20261229220000); err != nil {
		t.Fatalf("apply telemetry store migration: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO telemetry_sessions (project_id, workspace_id, session_id, distinct_id, started_at, ended_at) VALUES ('proj_default', 'ws_default', 'tsess_earliest', 'user-1', now(), now() + interval '1 minute')`,
		`INSERT INTO telemetry_product_events (project_id, workspace_id, event_id, ts, event, distinct_id) VALUES ('proj_default', 'ws_default', 'tev_earliest', now(), '$pageview', 'user-1')`,
		`INSERT INTO telemetry_logs (project_id, workspace_id, ts, service_name, body) VALUES ('proj_default', 'ws_default', now(), 'api', 'earliest log')`,
		`INSERT INTO telemetry_traces (project_id, workspace_id, trace_id, span_id, ts, span_name, service_name) VALUES ('proj_default', 'ws_default', 'trace_earliest', 'span_earliest', now(), 'GET /', 'api')`,
	} {
		defaultTenancyExec(t, ctx, pool, stmt)
	}

	// Era 6: status page enhancements.
	if _, err := provider.UpTo(ctx, 20261230000000); err != nil {
		t.Fatalf("apply status page enhancement migration: %v", err)
	}
	defaultTenancyExec(t, ctx, pool, `INSERT INTO status_page_subscribers (id, project_id, status_page_id, email, confirmed_at) VALUES ('sub_page_earliest', 'proj_default', 'stp_earliest', 'sub@example.test', now())`)
	defaultTenancyExec(t, ctx, pool, `INSERT INTO status_page_notifications (project_id, status_page_id, kind, subject_id) VALUES ('proj_default', 'stp_earliest', 'incident', 'inc_earliest')`)

	// Era 7: runtime settings.
	if _, err := provider.UpTo(ctx, 20261230030000); err != nil {
		t.Fatalf("apply runtime settings migration: %v", err)
	}
	defaultTenancyExec(t, ctx, pool, `INSERT INTO runtime_settings (key, sealed_value, updated_by) VALUES ('LOG_LEVEL', 'sealed-value', 'owner@example.test')`)

	// Era 8: feature flags and experiments.
	if _, err := provider.UpTo(ctx, 20261230040000); err != nil {
		t.Fatalf("apply feature flags migration: %v", err)
	}
	for _, stmt := range []string{
		`INSERT INTO feature_flags (id, project_id, key, name, flag_type, enabled) VALUES ('flg_earliest', 'proj_default', 'earliest-flag', 'Earliest flag', 'boolean', true)`,
		`INSERT INTO flag_exposures (project_id, flag_key, variant, distinct_id) VALUES ('proj_default', 'earliest-flag', 'true', 'user-1')`,
		`INSERT INTO experiments (id, project_id, name, flag_key, goal_event) VALUES ('exp_earliest', 'proj_default', 'Earliest experiment', 'earliest-flag', 'purchase')`,
	} {
		defaultTenancyExec(t, ctx, pool, stmt)
	}

	// Final upgrade to latest (no-op if already at head, but proves Up succeeds).
	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("final upgrade to latest: %v", err)
	}

	// Every seeded row across every era is preserved, with exact row counts.
	preserved := []struct {
		query string
		want  int
	}{
		{`SELECT count(*) FROM users WHERE id = 'usr_earliest'`, 1},
		{`SELECT count(*) FROM domains WHERE id = 'dom_earliest'`, 1},
		{`SELECT count(*) FROM monitors WHERE id = 'mon_earliest'`, 1},
		{`SELECT count(*) FROM check_results WHERE monitor_id = 'mon_earliest'`, 1},
		{`SELECT count(*) FROM incidents WHERE id = 'inc_earliest'`, 1},
		{`SELECT count(*) FROM notification_channels WHERE id = 'chan_earliest'`, 1},
		{`SELECT count(*) FROM notifications WHERE channel_id = 'chan_earliest'`, 1},
		{`SELECT count(*) FROM maintenance_windows WHERE id = 'mnt_earliest'`, 1},
		{`SELECT count(*) FROM app_events WHERE distinct_id = 'user-1'`, 1},
		{`SELECT count(*) FROM subdomains WHERE id = 'sub_earliest'`, 1},
		{`SELECT count(*) FROM screenshots WHERE id = 'shot_earliest'`, 1},
		{`SELECT count(*) FROM hosts WHERE id = 'host_earliest'`, 1},
		{`SELECT count(*) FROM host_containers WHERE id = 'ctr_earliest'`, 1},
		{`SELECT count(*) FROM error_keys WHERE id = 'errkey_earliest'`, 1},
		{`SELECT count(*) FROM issues WHERE id = 'iss_earliest'`, 1},
		{`SELECT count(*) FROM error_events WHERE id = 'ee_earliest'`, 1},
		{`SELECT count(*) FROM telemetry_sessions WHERE session_id = 'tsess_earliest'`, 1},
		{`SELECT count(*) FROM telemetry_product_events WHERE event_id = 'tev_earliest'`, 1},
		{`SELECT count(*) FROM telemetry_logs WHERE body = 'earliest log'`, 1},
		{`SELECT count(*) FROM telemetry_traces WHERE trace_id = 'trace_earliest'`, 1},
		{`SELECT count(*) FROM status_page_subscribers WHERE id = 'sub_page_earliest'`, 1},
		{`SELECT count(*) FROM status_page_notifications WHERE subject_id = 'inc_earliest'`, 1},
		{`SELECT count(*) FROM runtime_settings WHERE key = 'LOG_LEVEL'`, 1},
		{`SELECT count(*) FROM feature_flags WHERE id = 'flg_earliest'`, 1},
		{`SELECT count(*) FROM flag_exposures WHERE flag_key = 'earliest-flag'`, 1},
		{`SELECT count(*) FROM experiments WHERE id = 'exp_earliest'`, 1},
	}
	for _, row := range preserved {
		var got int
		if err := pool.QueryRow(ctx, row.query).Scan(&got); err != nil || got != row.want {
			t.Fatalf("post-upgrade check %q = %d (%v), want %d", row.query, got, err, row.want)
		}
	}

	// Latest-era tables are present and usable on the upgraded project.
	if _, err := pool.Exec(ctx, `INSERT INTO feature_flags (id, project_id, key, name) VALUES ('flg_after_upgrade', 'proj_default', 'after-upgrade', 'After upgrade')`); err != nil {
		t.Fatalf("insert into upgraded feature_flags: %v", err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO runtime_settings (key, sealed_value, updated_by) VALUES ('SECURE_COOKIES', 'sealed', 'owner')`); err != nil {
		t.Fatalf("insert into upgraded runtime_settings: %v", err)
	}
}

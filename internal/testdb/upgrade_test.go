package testdb

import (
	"context"
	"testing"

	"github.com/Dvorinka/crowsnest/migrations"
)

// TestV131ToLatestUpgradePreservesData applies the v1.3.1 schema, seeds every
// scoped table, upgrades through all 11 branch migrations to the latest schema
// and verifies existing rows survive and every new table is present.
func TestV131ToLatestUpgradePreservesData(t *testing.T) {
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
	if _, err := provider.UpTo(ctx, 20261220200000); err != nil {
		t.Fatalf("apply tenancy migrations: %v", err)
	}
	if _, err := provider.UpTo(ctx, 20261224090000); err != nil {
		t.Fatalf("apply v1.3.1 migrations: %v", err)
	}
	// Add a host on the v1.3.1 schema so the upgrade carries host rows too.
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at)
		VALUES ('host_v131', 'proj_default', 'ent_host_v131', 'v131-node', decode('aa', 'hex'), 'cht_aaaaaaaa', 'up', now())`)
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO host_containers (id, project_id, host_id, container_id, name)
		VALUES ('ctr_v131', 'proj_default', 'host_v131', 'web', 'web')`)

	preserved := []struct {
		query string
		want  int
	}{
		{`SELECT count(*) FROM domains WHERE id = 'dom_one'`, 1},
		{`SELECT count(*) FROM monitors WHERE id = 'mon_one'`, 1},
		{`SELECT count(*) FROM incidents WHERE id = 'inc_one'`, 1},
		{`SELECT count(*) FROM app_events WHERE distinct_id = 'user-1'`, 1},
		{`SELECT count(*) FROM users WHERE id = 'usr_owner'`, 1},
		{`SELECT count(*) FROM hosts WHERE id = 'host_v131'`, 1},
		{`SELECT count(*) FROM host_containers WHERE id = 'ctr_v131'`, 1},
	}
	for _, row := range preserved {
		var got int
		if err := pool.QueryRow(ctx, row.query).Scan(&got); err != nil || got != row.want {
			t.Fatalf("pre-upgrade check %q = %d (%v), want %d", row.query, got, err, row.want)
		}
	}

	if _, err := provider.Up(ctx); err != nil {
		t.Fatalf("upgrade from v1.3.1 to latest: %v", err)
	}
	for _, table := range []string{
		"error_attachments", "dashboards", "panels", "dashboard_shares",
		"customers", "conversations", "messages", "routing_rules", "reply_targets",
		"inbox_addresses", "inbox_outbox", "inbox_miss_notices", "telemetry_query_rules",
		"alert_silences", "oncall_schedules", "oncall_layers", "oncall_overrides",
		"escalation_policies", "escalation_steps", "ack_tokens",
		"alert_rules", "alerts", "incident_entities", "incident_escalations",
		"deletion_requests",
	} {
		var count int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
			WHERE table_schema = 'public' AND table_name = $1`, table).Scan(&count); err != nil || count != 1 {
			t.Errorf("upgraded schema missing table %s (count=%d err=%v)", table, count, err)
		}
	}
	var acknowledgedColumn int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.columns
		WHERE table_schema = 'public' AND table_name = 'incidents' AND column_name = 'acknowledged_at'`).Scan(&acknowledgedColumn); err != nil || acknowledgedColumn != 1 {
		t.Errorf("incidents.acknowledged_at column missing: count=%d err=%v", acknowledgedColumn, err)
	}
	for _, row := range preserved {
		var got int
		if err := pool.QueryRow(ctx, row.query).Scan(&got); err != nil || got != row.want {
			t.Fatalf("post-upgrade check %q = %d (%v), want %d", row.query, got, err, row.want)
		}
	}
	// New tables are usable by the upgraded project immediately.
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO alert_rules (id, project_id, workspace_id, name, kind, expr)
		VALUES ('rule_upgrade', 'proj_default', 'ws_default', 'Upgrade rule', 'uptime', 'up')`)
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO deletion_requests (id, project_id, workspace_id, distinct_id, status, requested_by, stores)
		VALUES ('del_upgrade', 'proj_default', 'ws_default', 'user-1', 'pending', 'owner@example.test', '[]'::jsonb)`)
}

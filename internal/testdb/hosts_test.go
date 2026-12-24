package testdb

import (
	"context"
	"testing"

	"github.com/Dvorinka/crowsnest/migrations"
)

func TestHostsMigrationPopulatedUpgrade(t *testing.T) {
	pool := Empty(t)
	provider, err := migrations.Provider(pool)
	if err != nil {
		t.Fatal(err)
	}
	defer provider.Close()
	ctx := context.Background()

	if _, err := provider.UpTo(ctx, 20261223010000); err != nil {
		t.Fatalf("apply pre-hosts migrations: %v", err)
	}
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token)
		VALUES ('dom_hosts_migration', 'hosts.example', 'hosts.example', 'hosts.example', 'tok')`)
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO monitors (id, name, type, target, domain_id, interval_seconds)
		VALUES ('mon_hosts_migration', 'Hosts web', 'http', 'https://hosts.example', 'dom_hosts_migration', 60)`)
	defaultTenancyExec(t, ctx, pool, `
		UPDATE project_module SET enabled = true, retention_days = 30
		WHERE project_id = 'proj_default' AND module = 'hosts'`)

	if _, err := provider.UpTo(ctx, 20261224010000); err != nil {
		t.Fatalf("apply hosts engine room migration: %v", err)
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM domains WHERE id = 'dom_hosts_migration'`:                              1,
		`SELECT count(*) FROM monitors WHERE id = 'mon_hosts_migration'`:                             1,
		`SELECT count(*) FROM project_module WHERE project_id = 'proj_default' AND module = 'hosts'`: 1,
	} {
		var got int
		if err := pool.QueryRow(ctx, query).Scan(&got); err != nil {
			t.Fatalf("check existing row %q: %v", query, err)
		}
		if got != want {
			t.Errorf("%s = %d, want %d", query, got, want)
		}
	}
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status, last_seen_at)
		VALUES ('host_upgrade', 'proj_default', 'ent_host_upgrade', 'upgrade-node',
			decode('aa', 'hex'), 'cht_aaaaaaaa', 'up', now())`)
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO host_containers (id, project_id, host_id, container_id, name)
		VALUES ('ctr_upgrade', 'proj_default', 'host_upgrade', 'web', 'web')`)

	if _, err := provider.UpTo(ctx, 20261224020000); err != nil {
		t.Fatalf("apply hosts liveness migration: %v", err)
	}
	var interval int
	var status string
	if err := pool.QueryRow(ctx, `SELECT interval_seconds, status FROM hosts WHERE id = 'host_upgrade'`).Scan(&interval, &status); err != nil {
		t.Fatalf("read upgraded host: %v", err)
	}
	if interval != 10 || status != "up" {
		t.Errorf("upgraded host interval=%d status=%q, want 10 and up", interval, status)
	}
	var containers int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM host_containers WHERE id = 'ctr_upgrade'`).Scan(&containers); err != nil {
		t.Fatal(err)
	}
	if containers != 1 {
		t.Errorf("upgraded host containers = %d, want 1", containers)
	}
	if _, err := pool.Exec(ctx, `UPDATE hosts SET interval_seconds = 0 WHERE id = 'host_upgrade'`); err == nil {
		t.Error("host interval_seconds accepted zero")
	}

	if _, err := provider.DownTo(ctx, 20261223010000); err != nil {
		t.Fatalf("roll back hosts migrations: %v", err)
	}
	for _, table := range []string{"hosts", "host_containers", "proxmox_connections", "proxmox_guests", "proxmox_tasks"} {
		var tables int
		if err := pool.QueryRow(ctx, `SELECT count(*) FROM information_schema.tables
			WHERE table_schema = 'public' AND table_name = $1`, table).Scan(&tables); err != nil {
			t.Fatal(err)
		}
		if tables != 0 {
			t.Errorf("rollback left hosts table %s in place", table)
		}
	}
	for query, want := range map[string]int{
		`SELECT count(*) FROM domains WHERE id = 'dom_hosts_migration'`:  1,
		`SELECT count(*) FROM monitors WHERE id = 'mon_hosts_migration'`: 1,
	} {
		var got int
		if err := pool.QueryRow(ctx, query).Scan(&got); err != nil {
			t.Fatalf("check preserved row %q: %v", query, err)
		}
		if got != want {
			t.Errorf("%s after rollback = %d, want %d", query, got, want)
		}
	}

	if _, err := provider.UpTo(ctx, 20261224020000); err != nil {
		t.Fatalf("reapply hosts migrations: %v", err)
	}
	defaultTenancyExec(t, ctx, pool, `
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix)
		VALUES ('host_reapplied', 'proj_default', 'ent_host_reapplied', 'reapplied-node',
			decode('bb', 'hex'), 'cht_bbbbbbbb')`)
	if err := pool.QueryRow(ctx, `SELECT interval_seconds FROM hosts WHERE id = 'host_reapplied'`).Scan(&interval); err != nil {
		t.Fatal(err)
	}
	if interval != 10 {
		t.Errorf("default interval_seconds after reapply = %d, want 10", interval)
	}
}

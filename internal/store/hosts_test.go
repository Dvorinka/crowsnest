package store

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestHostCreateGetListTouch(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	t.Cleanup(func() { pool.Close() })
	s := New(pool)

	created, token, err := s.CreateHost(ctx, "proj_default", HostInput{
		Name:     "node-1",
		Hostname: "node-1.example",
		Role:     "worker",
		Source:   "agent",
	})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	if created.ID == "" || created.ProjectID != "proj_default" || created.Name != "node-1" {
		t.Fatalf("unexpected created host: %+v", created)
	}
	if token == "" || created.TokenPrefix != "cht_"+token[:8] {
		t.Fatalf("token not returned: %q prefix %q", token, created.TokenPrefix)
	}
	if created.TokenHash == nil {
		t.Fatal("expected token hash to be stored")
	}
	if created.Status != "pending" {
		t.Fatalf("expected pending status, got %q", created.Status)
	}

	got, err := s.GetHost(ctx, created.ID)
	if err != nil {
		t.Fatalf("get host: %v", err)
	}
	if got.Name != "node-1" || got.ID != created.ID {
		t.Fatalf("get host mismatch: %+v", got)
	}

	// Wrong token must not authenticate.
	if _, err := s.FindHostByToken(ctx, "wrongtoken0000000000000000000"); err == nil {
		t.Fatal("expected not found for wrong token")
	}
	// Right token authenticates.
	found, err := s.FindHostByToken(ctx, token)
	if err != nil {
		t.Fatalf("find host by token: %v", err)
	}
	if found.ID != created.ID {
		t.Fatalf("find by token returned wrong host: %+v", found)
	}

	list, err := s.ListHosts(ctx, "agent")
	if err != nil {
		t.Fatalf("list hosts: %v", err)
	}
	if len(list) != 1 || list[0].ID != created.ID {
		t.Fatalf("expected one agent host, got %d", len(list))
	}

	now := time.Now()
	if err := s.TouchHost(ctx, created.ID, "up", json.RawMessage(`{"cpuPct":12.5}`)); err != nil {
		t.Fatalf("touch host: %v", err)
	}
	touched, err := s.GetHost(ctx, created.ID)
	if err != nil {
		t.Fatalf("get host after touch: %v", err)
	}
	if touched.Status != "up" {
		t.Fatalf("expected up status after touch, got %q", touched.Status)
	}
	if touched.LastSeenAt.Time.Before(now.Add(-time.Minute)) {
		t.Fatalf("last_seen_at not updated: %v", touched.LastSeenAt)
	}
	var m map[string]any
	if err := json.Unmarshal(touched.LatestMetrics, &m); err != nil {
		t.Fatalf("latest metrics not stored: %v", err)
	}
	if m["cpuPct"] != 12.5 {
		t.Fatalf("unexpected metrics: %v", m)
	}
}

func TestHostDuplicateNameRejected(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	t.Cleanup(func() { pool.Close() })
	s := New(pool)

	if _, _, err := s.CreateHost(ctx, "proj_default", HostInput{Name: "node-1"}); err != nil {
		t.Fatalf("create first host: %v", err)
	}
	if _, _, err := s.CreateHost(ctx, "proj_default", HostInput{Name: "node-1"}); err == nil {
		t.Fatal("expected duplicate name error")
	}
}

func TestHostHeartbeatKeepsMetricsAndFacts(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	t.Cleanup(func() { pool.Close() })
	s := New(pool)

	created, _, err := s.CreateHost(ctx, "proj_default", HostInput{Name: "facts-1"})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	metrics := json.RawMessage(`{"cpuPct":42.5}`)
	facts := HostFacts{
		Hostname: "facts.example", OS: "linux", Arch: "amd64", Kernel: "6.1.0",
		Cores: 8, MemoryBytes: 16 << 30, UptimeSeconds: 12345, AgentVersion: "1.2.3",
	}
	if err := s.StoreHostMetrics(ctx, created.ID, facts, metrics); err != nil {
		t.Fatalf("store metrics: %v", err)
	}
	if err := s.HeartbeatHost(ctx, created.ID); err != nil {
		t.Fatalf("heartbeat host: %v", err)
	}
	got, err := s.GetHost(ctx, created.ID)
	if err != nil {
		t.Fatalf("get host: %v", err)
	}
	if got.Status != "up" || got.LastSeenAt.Time.IsZero() {
		t.Fatalf("liveness not recorded: status=%q lastSeen=%v", got.Status, got.LastSeenAt)
	}
	var m map[string]any
	if err := json.Unmarshal(got.LatestMetrics, &m); err != nil || m["cpuPct"] != 42.5 {
		t.Fatalf("heartbeat changed metrics: %s err=%v", got.LatestMetrics, err)
	}
	if got.Hostname != facts.Hostname || got.OS != facts.OS || got.Arch != facts.Arch || got.Kernel != facts.Kernel ||
		got.Cores != facts.Cores || got.MemoryBytes != facts.MemoryBytes || got.UptimeSeconds != facts.UptimeSeconds || got.AgentVersion != facts.AgentVersion {
		t.Fatalf("facts not stored: %+v", got)
	}
	if err := s.TouchHost(ctx, created.ID, "up", nil); err != nil {
		t.Fatalf("touch host nil metrics: %v", err)
	}
	got, err = s.GetHost(ctx, created.ID)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(got.LatestMetrics, &m); err != nil || m["cpuPct"] != 42.5 {
		t.Fatalf("nil touch changed metrics: %s err=%v", got.LatestMetrics, err)
	}
}

func TestMarkSilentHostsDownThresholds(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	t.Cleanup(func() { pool.Close() })
	s := New(pool)

	create := func(name string, intervalSeconds, ageSeconds int) string {
		t.Helper()
		h, _, err := s.CreateHost(ctx, "proj_default", HostInput{Name: name})
		if err != nil {
			t.Fatalf("create %s: %v", name, err)
		}
		if err := s.SetHostInterval(ctx, h.ID, intervalSeconds); err != nil {
			t.Fatalf("set interval %s: %v", name, err)
		}
		if err := s.HeartbeatHost(ctx, h.ID); err != nil {
			t.Fatalf("heartbeat %s: %v", name, err)
		}
		if _, err := pool.Exec(ctx, `UPDATE hosts SET last_seen_at = now() - make_interval(secs => $2::double precision) WHERE id = $1`, h.ID, ageSeconds); err != nil {
			t.Fatalf("age %s: %v", name, err)
		}
		return h.ID
	}
	keep := []string{
		create("keep-10s", 10, 30), // 3*10 = 30, floor 60
		create("keep-5s", 5, 30),   // 3*5 = 15, floor 60
		create("keep-30s", 30, 60), // 3*30 = 90
	}
	down := []string{
		create("down-10s", 10, 90),
		create("down-5s", 5, 90),
		create("down-30s", 30, 150),
	}
	pending, _, err := s.CreateHost(ctx, "proj_default", HostInput{Name: "still-pending"})
	if err != nil {
		t.Fatal(err)
	}

	changed, err := s.MarkSilentHostsDown(ctx)
	if err != nil {
		t.Fatalf("mark silent hosts down: %v", err)
	}
	if changed != int64(len(down)) {
		t.Errorf("changed = %d, want %d", changed, len(down))
	}
	for _, id := range keep {
		h, err := s.GetHost(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if h.Status != "up" {
			t.Errorf("host %s status = %q, want up", id, h.Status)
		}
	}
	for _, id := range down {
		h, err := s.GetHost(ctx, id)
		if err != nil {
			t.Fatal(err)
		}
		if h.Status != "down" {
			t.Errorf("host %s status = %q, want down", id, h.Status)
		}
	}
	h, err := s.GetHost(ctx, pending.ID)
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != "pending" {
		t.Errorf("pending host status = %q, want pending", h.Status)
	}
	if err := s.HeartbeatHost(ctx, down[0]); err != nil {
		t.Fatalf("recover heartbeat: %v", err)
	}
	h, err = s.GetHost(ctx, down[0])
	if err != nil {
		t.Fatal(err)
	}
	if h.Status != "up" {
		t.Errorf("recovered host status = %q, want up", h.Status)
	}
}

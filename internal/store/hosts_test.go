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

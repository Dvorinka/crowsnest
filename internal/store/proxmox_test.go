package store

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestProxmoxConnectionLifecycleAndValidation(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	s := New(pool)
	st := s.ForProject(DefaultProjectID)

	invalid := []ProxmoxConnection{
		{Name: "", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_TOKEN", PollIntervalSeconds: 30},
		{Name: "pve", Origin: "http://pve.example.test:8006", MonitorTokenEnv: "PX_TOKEN", PollIntervalSeconds: 30},
		{Name: "pve", Origin: "https://pve.example.test:8006/api2", MonitorTokenEnv: "PX_TOKEN", PollIntervalSeconds: 30},
		{Name: "pve", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "bad env", PollIntervalSeconds: 30},
		{Name: "pve", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_TOKEN", AllowedVMIDs: []int{0}, PollIntervalSeconds: 30},
		{Name: "pve", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_TOKEN", AllowedActions: []string{"destroy"}, PollIntervalSeconds: 30},
		{Name: "pve", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_TOKEN", PollIntervalSeconds: 5},
	}
	for i, in := range invalid {
		if _, err := st.CreateProxmoxConnection(ctx, in); !errors.Is(err, ErrInvalid) {
			t.Fatalf("invalid[%d] err=%v, want ErrInvalid", i, err)
		}
	}

	conn, err := st.CreateProxmoxConnection(ctx, ProxmoxConnection{
		Name: "Home cluster", Origin: "https://pve.example.test:8006/",
		MonitorTokenEnv: "PX_MONITOR_TOKEN", ActionTokenEnv: "PX_ACTION_TOKEN",
		CACertPEM:    "-----BEGIN CERTIFICATE-----\nsynthetic-public-cert\n-----END CERTIFICATE-----",
		AllowedVMIDs: []int{102, 101}, AllowedPool: "prod", PollIntervalSeconds: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	if conn.ID == "" || conn.ProjectID != DefaultProjectID || conn.Origin != "https://pve.example.test:8006" || conn.PollIntervalSeconds != 30 || len(conn.AllowedVMIDs) != 2 {
		t.Fatalf("created connection = %+v", conn)
	}
	if conn.ActionsEnabled || conn.AllowedActions == nil {
		t.Fatalf("defaults = %+v", conn)
	}
	if _, err := st.CreateProxmoxConnection(ctx, ProxmoxConnection{Name: "Home cluster", Origin: "https://pve2.example.test:8006", MonitorTokenEnv: "PX_TOKEN"}); !errors.Is(err, ErrExists) {
		t.Fatalf("duplicate err=%v, want ErrExists", err)
	}
	list, err := st.ListProxmoxConnections(ctx)
	if err != nil || len(list) != 1 || list[0].ID != conn.ID {
		t.Fatalf("list = %+v (%v)", list, err)
	}
	got, err := st.GetProxmoxConnection(ctx, conn.ID)
	if err != nil || got.Name != "Home cluster" {
		t.Fatalf("get = %+v (%v)", got, err)
	}
	updated, err := st.UpdateProxmoxConnection(ctx, conn.ID, ProxmoxConnection{
		Name: "Renamed cluster", Origin: "https://pve.example.test:8007",
		MonitorTokenEnv: "PX_MONITOR_TOKEN_2", AllowedVMIDs: []int{101}, AllowedPool: "prod-a",
		PollIntervalSeconds: 60,
	})
	if err != nil {
		t.Fatal(err)
	}
	if updated.Name != "Renamed cluster" || updated.Origin != "https://pve.example.test:8007" || updated.PollIntervalSeconds != 60 || updated.AllowedPool != "prod-a" || len(updated.AllowedVMIDs) != 1 || updated.ActionTokenEnv != "" {
		t.Fatalf("updated = %+v", updated)
	}
	if _, err := st.UpdateProxmoxConnection(ctx, "pxc_missing", ProxmoxConnection{Name: "x", Origin: "https://x.example.test", MonitorTokenEnv: "PX"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("update missing err=%v", err)
	}
	if err := st.DeleteProxmoxConnection(ctx, conn.ID); err != nil {
		t.Fatal(err)
	}
	if _, err := st.GetProxmoxConnection(ctx, conn.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("get deleted err=%v", err)
	}
	if err := st.DeleteProxmoxConnection(ctx, conn.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("delete missing err=%v", err)
	}
}

func TestProxmoxGuestInventorySamplesAndScope(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	s := New(pool)
	st := s.ForProject(DefaultProjectID)
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_px_other', 'Other', 'px-other');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_px_other', 'ws_px_other', 'Other', 'px-other');`); err != nil {
		t.Fatal(err)
	}
	other := s.ForProject("proj_px_other")
	conn, err := st.CreateProxmoxConnection(ctx, ProxmoxConnection{Name: "PVE", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	if list, err := other.ListProxmoxConnections(ctx); err != nil || len(list) != 0 {
		t.Fatalf("other list = %+v (%v)", list, err)
	}
	if _, err := other.GetProxmoxConnection(ctx, conn.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other get err=%v", err)
	}
	if _, err := other.UpdateProxmoxConnection(ctx, conn.ID, ProxmoxConnection{Name: "PVE", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_TOKEN"}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other update err=%v", err)
	}
	if _, _, _, err := other.SyncProxmoxGuests(ctx, conn.ID, []ProxmoxGuestUpsert{{VMID: 101, Node: "node1", Status: "running"}}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other sync err=%v", err)
	}
	if err := other.DeleteProxmoxConnection(ctx, conn.ID); !errors.Is(err, ErrNotFound) {
		t.Fatalf("other delete err=%v", err)
	}

	created, updated, retired, err := st.SyncProxmoxGuests(ctx, conn.ID, []ProxmoxGuestUpsert{
		{VMID: 101, Name: "web", Node: "node1", Status: "running", CPUs: 2, MaxMemoryBytes: 1 << 30, MaxDiskBytes: 8 << 30},
		{VMID: 102, Name: "", Node: "node2", Status: "stopped", CPUs: 1, MaxMemoryBytes: 512 << 20, MaxDiskBytes: 4 << 30},
	})
	if err != nil || created != 2 || updated != 0 || retired != 0 {
		t.Fatalf("first sync = %d/%d/%d (%v)", created, updated, retired, err)
	}
	guests, err := st.ListProxmoxGuests(ctx, conn.ID)
	if err != nil || len(guests) != 2 || guests[0].VMID != 101 || guests[0].Name != "web" || guests[0].CPUs != 2 || guests[1].Name != "lxc-102" || guests[1].Status != "stopped" {
		t.Fatalf("guests = %+v (%v)", guests, err)
	}
	web, lxc102 := guests[0], guests[1]

	// Simulate links created during service/host mapping; retiring must clear them.
	if _, err := pool.Exec(ctx, `UPDATE proxmox_guests SET host_id = NULL, entity_id = 'ent_linked' WHERE id = $1`, lxc102.ID); err != nil {
		t.Fatal(err)
	}

	created, updated, retired, err = st.SyncProxmoxGuests(ctx, conn.ID, []ProxmoxGuestUpsert{
		{VMID: 101, Name: "web-renamed", Node: "node9", Status: "running", CPUs: 4, MaxMemoryBytes: 2 << 30, MaxDiskBytes: 16 << 30},
		{VMID: 101, Name: "duplicate-ignored", Node: "node9", Status: "running"},
	})
	if err != nil || created != 0 || updated != 1 || retired != 1 {
		t.Fatalf("second sync = %d/%d/%d (%v)", created, updated, retired, err)
	}
	guests, err = st.ListProxmoxGuests(ctx, conn.ID)
	if err != nil || len(guests) != 2 {
		t.Fatalf("guests after sync = %+v (%v)", guests, err)
	}
	if guests[0].Name != "web-renamed" || guests[0].Node != "node9" || guests[0].Status != "running" || guests[0].CPUs != 4 {
		t.Fatalf("updated guest = %+v", guests[0])
	}
	if guests[1].Status != "retired" || guests[1].RetiredAt == nil || guests[1].EntityID != "" || guests[1].HostID != nil {
		t.Fatalf("retired guest = %+v", guests[1])
	}
	if err := st.MarkProxmoxGuestState(ctx, conn.ID, 102, "unavailable"); !errors.Is(err, ErrNotFound) {
		t.Fatalf("mark retired guest err=%v", err)
	}

	// Rediscovering a retired vmid reactivates it without links.
	created, updated, retired, err = st.SyncProxmoxGuests(ctx, conn.ID, []ProxmoxGuestUpsert{
		{VMID: 101, Name: "web-renamed", Node: "node9", Status: "running"},
		{VMID: 102, Name: "recreated", Node: "node3", Status: "running", CPUs: 2},
	})
	if err != nil || created != 0 || updated != 2 || retired != 0 {
		t.Fatalf("reactivate sync = %d/%d/%d (%v)", created, updated, retired, err)
	}
	guests, _ = st.ListProxmoxGuests(ctx, conn.ID)
	if guests[1].Status != "running" || guests[1].Name != "recreated" || guests[1].RetiredAt != nil || guests[1].EntityID != "" || guests[1].HostID != nil {
		t.Fatalf("reactivated guest = %+v", guests[1])
	}

	// Direct sample update stores all gauges and rates.
	now := time.Now().UTC().Truncate(time.Second)
	netIn, netOut, rd, wr := 123.5, 45.25, 10.0, 20.0
	sampled, err := st.UpdateProxmoxGuestSample(ctx, conn.ID, 101, ProxmoxGuestSampleUpdate{
		Status: "running", CPUs: 4, CPURatio: 0.42, MemoryBytes: 700, MaxMemoryBytes: 2048,
		SwapBytes: 12, MaxSwapBytes: 64, DiskBytes: 4096, MaxDiskBytes: 8192, DiskScope: "rootfs",
		NetInRate: &netIn, NetOutRate: &netOut, DiskReadRate: &rd, DiskWriteRate: &wr,
		UptimeSeconds: 999, LastSampleAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	if sampled.CPURatio != 0.42 || sampled.MemoryBytes != 700 || sampled.MaxMemoryBytes != 2048 || sampled.NetInRate == nil || *sampled.NetInRate != netIn || sampled.DiskScope != "rootfs" || sampled.LastSampleAt == nil || !sampled.LastSampleAt.Equal(now) {
		t.Fatalf("sample = %+v", sampled)
	}
	if err := st.MarkProxmoxGuestState(ctx, conn.ID, 101, "unavailable"); err != nil {
		t.Fatal(err)
	}
	after, err := st.ListProxmoxGuests(ctx, conn.ID)
	if err != nil {
		t.Fatal(err)
	}
	if after[0].Status != "unavailable" || after[0].LastSampleAt == nil || !after[0].LastSampleAt.Equal(now) || after[0].MemoryBytes != 700 {
		t.Fatalf("unavailable guest lost last sample: %+v", after[0])
	}
	if err := st.MarkProxmoxGuestState(ctx, conn.ID, 101, "running"); !errors.Is(err, ErrInvalid) {
		t.Fatalf("mark running err=%v", err)
	}
	// Retired guests reject sample updates.
	if _, _, _, err := st.SyncProxmoxGuests(ctx, conn.ID, []ProxmoxGuestUpsert{{VMID: 101, Name: "web-renamed", Node: "node9", Status: "running"}}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpdateProxmoxGuestSample(ctx, conn.ID, 102, ProxmoxGuestSampleUpdate{Status: "running", LastSampleAt: now}); !errors.Is(err, ErrNotFound) {
		t.Fatalf("sample retired guest err=%v", err)
	}

	// Poll outcome keeps last success time on failure and bounds errors.
	if err := st.UpdateProxmoxPollResult(ctx, conn.ID, now, ""); err != nil {
		t.Fatal(err)
	}
	longErr := strings.Repeat("x", 700)
	if err := st.UpdateProxmoxPollResult(ctx, conn.ID, now.Add(time.Hour), longErr); err != nil {
		t.Fatal(err)
	}
	reloaded, err := st.GetProxmoxConnection(ctx, conn.ID)
	if err != nil || reloaded.LastPollAt == nil || !reloaded.LastPollAt.Equal(now) || len([]rune(reloaded.LastError)) != 500 {
		t.Fatalf("poll failure = %+v (%v)", reloaded, err)
	}
	if err := st.UpdateProxmoxPollResult(ctx, conn.ID, now.Add(2*time.Minute), ""); err != nil {
		t.Fatal(err)
	}
	reloaded, _ = st.GetProxmoxConnection(ctx, conn.ID)
	if reloaded.LastError != "" || reloaded.LastPollAt == nil || !reloaded.LastPollAt.Equal(now.Add(2*time.Minute)) {
		t.Fatalf("poll success = %+v", reloaded)
	}
	if err := st.UpdateProxmoxPollResult(ctx, "pxc_missing", now, ""); !errors.Is(err, ErrNotFound) {
		t.Fatalf("poll missing err=%v", err)
	}

	// Other project cannot see guests; delete cascades.
	if guests, err := other.ListProxmoxGuests(ctx, ""); err != nil || len(guests) != 0 {
		t.Fatalf("other guests = %+v (%v)", guests, err)
	}
	_ = web
	if err := st.DeleteProxmoxConnection(ctx, conn.ID); err != nil {
		t.Fatal(err)
	}
	guests, err = st.ListProxmoxGuests(ctx, "")
	if err != nil || len(guests) != 0 {
		t.Fatalf("guests after delete = %+v (%v)", guests, err)
	}
}

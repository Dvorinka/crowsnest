package work

import (
	"context"
	"encoding/json"
	"encoding/pem"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"
	"time"

	"github.com/prometheus/prometheus/promql"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/proxmox"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type fakePVEState struct {
	mu       sync.Mutex
	authFail bool
	omit102  bool
	netIn    int64
	netOut   int64
	diskRead int64
	diskWr   int64
	statusPD map[string]int
}

func newFakePVEServer(t *testing.T, state *fakePVEState) (*httptest.Server, []byte) {
	t.Helper()
	const token = "monitor@pam!test=fixture-secret"
	handler := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		state.mu.Lock()
		authFail, omit102 := state.authFail, state.omit102
		in, out, rd, wr := state.netIn, state.netOut, state.diskRead, state.diskWr
		state.mu.Unlock()
		if authFail || r.Header.Get("Authorization") != "PVEAPIToken="+token {
			writeJSON(w, http.StatusUnauthorized, map[string]any{"errors": map[string]any{"auth": "fixture secret failure"}})
			return
		}
		switch r.URL.Path {
		case "/api2/json/cluster/resources":
			if r.URL.Query().Get("type") != "vm" {
				writeJSON(w, http.StatusBadRequest, map[string]any{"data": nil})
				return
			}
			items := []map[string]any{
				{"type": "lxc", "vmid": 101, "name": "web", "node": "node1", "status": "running", "maxcpu": 2, "maxmem": 2048, "maxdisk": 8000},
				{"type": "qemu", "vmid": 9000, "name": "vm", "node": "node1", "status": "running", "maxcpu": 1, "maxmem": 1024, "maxdisk": 4096},
			}
			if !omit102 {
				items = append(items, map[string]any{"type": "lxc", "vmid": 102, "name": "db", "node": "node2", "status": "stopped", "maxcpu": 1, "maxmem": 1024, "maxdisk": 4096})
			}
			writeJSON(w, http.StatusOK, map[string]any{"data": items})
		case "/api2/json/nodes/node1/lxc/101/status/current":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"status": "running", "cpu": 0.5, "cpus": 2,
				"mem": 512, "maxmem": 2048, "swap": 16, "maxswap": 64,
				"disk": 1000, "maxdisk": 8000, "netin": in, "netout": out,
				"diskread": rd, "diskwrite": wr, "uptime": 600,
			}})
		case "/api2/json/nodes/node2/lxc/102/status/current":
			writeJSON(w, http.StatusOK, map[string]any{"data": map[string]any{
				"status": "stopped", "cpu": 0, "cpus": 1, "mem": 0, "maxmem": 1024, "disk": 0, "maxdisk": 4096, "uptime": 0,
			}})
		default:
			writeJSON(w, http.StatusNotFound, map[string]any{"data": nil})
		}
	})
	srv := httptest.NewTLSServer(handler)
	t.Cleanup(srv.Close)
	caPEM := pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: srv.Certificate().Raw})
	return srv, caPEM
}

func writeJSON(w http.ResponseWriter, status int, body any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(body)
}

func TestProxmoxPollerDiscoverySamplesRatesRetireAndFailures(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	// Enable hosts + metrics modules for the default test project.
	if _, err := pool.Exec(ctx, `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES
			('proj_default', 'hosts', true, '{}'::jsonb, 90),
			('proj_default', 'metrics', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 1000})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	state := &fakePVEState{netIn: 1000, netOut: 500, diskRead: 100, diskWr: 200}
	srv, caPEM := newFakePVEServer(t, state)
	scoped := st.ForProject(store.DefaultProjectID)
	conn, err := scoped.CreateProxmoxConnection(ctx, store.ProxmoxConnection{
		Name: "PVE", Origin: srv.URL, MonitorTokenEnv: "TEST_PVE_TOKEN",
		CACertPEM: string(caPEM), PollIntervalSeconds: 30,
	})
	if err != nil {
		t.Fatal(err)
	}
	t.Setenv("TEST_PVE_TOKEN", "monitor@pam!test=fixture-secret")
	d := Deps{Store: st, Metrics: ms, AllowPrivate: true, Log: slog.New(slog.NewTextHandler(io.Discard, nil))}
	tracker := proxmox.NewDeltaTracker()
	now := time.Now().UTC().Truncate(time.Second)

	// Poll 1: discover two LXC guests, ignore qemu 9000, store first sample and TSDB gauges.
	if err := PollProxmoxConnection(ctx, d, conn, now, tracker); err != nil {
		t.Fatal(err)
	}
	guests, err := scoped.ListProxmoxGuests(ctx, conn.ID)
	if err != nil || len(guests) != 2 || guests[0].VMID != 101 || guests[1].VMID != 102 {
		t.Fatalf("guests = %+v (%v)", guests, err)
	}
	if guests[0].Status != "running" || guests[0].CPUs != 2 || guests[0].CPURatio != 0.5 || guests[0].MemoryBytes != 512 || guests[0].DiskScope != "rootfs" || guests[0].LastSampleAt == nil || !guests[0].LastSampleAt.Equal(now) || guests[0].NetInRate != nil {
		t.Fatalf("guest 101 first sample = %+v", guests[0])
	}
	if guests[1].Status != "stopped" || guests[1].MemoryBytes != 0 {
		t.Fatalf("guest 102 first sample = %+v", guests[1])
	}
	if guests[0].HostID == nil || guests[0].EntityID == "" {
		t.Fatalf("guest 101 host link = host %v entity %q", guests[0].HostID, guests[0].EntityID)
	}
	mirrored, err := scoped.ListHosts(ctx, "proxmox")
	if err != nil || len(mirrored) != 2 {
		t.Fatalf("mirrored hosts = %+v (%v)", mirrored, err)
	}
	byName := map[string]*store.Host{}
	for _, h := range mirrored {
		byName[h.Name] = h
	}
	webHost, ok := byName["web"]
	if !ok || webHost.Status != "up" || webHost.Hostname != "node1" || webHost.Cores != 2 || webHost.Role != "Proxmox LXC" {
		t.Fatalf("mirrored web host = %+v", webHost)
	}
	var hostMetrics map[string]any
	if err := json.Unmarshal(webHost.LatestMetrics, &hostMetrics); err != nil || hostMetrics["cpuPct"] != float64(50) || hostMetrics["memPct"] != float64(25) || hostMetrics["diskPct"] != float64(12.5) || hostMetrics["node"] != "node1" {
		t.Fatalf("mirrored web metrics = %s (%v)", webHost.LatestMetrics, err)
	}
	if dbHost, ok := byName["db"]; !ok || dbHost.Status != "off" {
		t.Fatalf("mirrored db host = %+v (present=%v)", dbHost, ok)
	}
	reloaded, err := scoped.GetProxmoxConnection(ctx, conn.ID)
	if err != nil || reloaded.LastPollAt == nil || !reloaded.LastPollAt.Equal(now) || reloaded.LastError != "" {
		t.Fatalf("connection after first poll = %+v (%v)", reloaded, err)
	}
	vectorValue(t, ctx, ms, store.DefaultProjectID, fmt.Sprintf(`crowsnest_proxmox_guest_up{connection_id=%q,vmid="101"}`, conn.ID), now, 1)
	vectorValue(t, ctx, ms, store.DefaultProjectID, fmt.Sprintf(`crowsnest_proxmox_guest_up{connection_id=%q,vmid="102"}`, conn.ID), now, 0)
	if res, err := ms.InstantQuery(ctx, store.DefaultProjectID, fmt.Sprintf(`crowsnest_proxmox_guest_up{connection_id=%q,vmid="9000"}`, conn.ID), now); err != nil {
		t.Fatal(err)
	} else if vec, ok := res.Value.(promql.Vector); !ok || len(vec) != 0 {
		t.Fatalf("qemu guest should not produce series: %#v", res.Value)
	}

	selector := fmt.Sprintf(`{host_id=%q,host="web",source="proxmox",node="node1"}`, webHost.ID)
	for name, want := range map[string]float64{"cpu_percent": 50, "memory_percent": 25, "disk_percent": 12.5} {
		vectorValue(t, ctx, ms, store.DefaultProjectID, "crowsnest_host_"+name+selector, now, want)
	}
	// Poll 2: counters advance over 60s; rates are computed from the prior sample.
	state.mu.Lock()
	state.netIn, state.netOut, state.diskRead, state.diskWr = 4000, 1500, 400, 800
	state.mu.Unlock()
	now2 := now.Add(time.Minute)
	if err := PollProxmoxConnection(ctx, d, conn, now2, tracker); err != nil {
		t.Fatal(err)
	}
	guests, _ = scoped.ListProxmoxGuests(ctx, conn.ID)
	g := guests[0]
	if g.NetInRate == nil || *g.NetInRate != 50 || g.NetOutRate == nil || *g.NetOutRate != 50-500.0/60+500.0/60 {
		// netout delta is (1500-500)/60 = 16.666..., check explicitly below
	}
	if g.NetInRate == nil || *g.NetInRate != 50 || g.NetOutRate == nil || *g.NetOutRate < 16.66 || *g.NetOutRate > 16.67 || g.DiskReadRate == nil || *g.DiskReadRate != 5 || g.DiskWriteRate == nil || *g.DiskWriteRate != 10 {
		t.Fatalf("guest rates = %+v in=%v out=%v read=%v write=%v", g, g.NetInRate, g.NetOutRate, g.DiskReadRate, g.DiskWriteRate)
	}
	vectorValue(t, ctx, ms, store.DefaultProjectID, fmt.Sprintf(`crowsnest_proxmox_guest_network_receive_bytes_per_second{connection_id=%q,vmid="101"}`, conn.ID), now2, 50)

	vectorValue(t, ctx, ms, store.DefaultProjectID, "crowsnest_host_net_bytes"+selector, now2, *g.NetInRate+*g.NetOutRate)

	// Poll 3: counter reset drops only the reset rate, never a negative rate.
	state.mu.Lock()
	state.netIn = 100
	state.mu.Unlock()
	now3 := now2.Add(time.Minute)
	if err := PollProxmoxConnection(ctx, d, conn, now3, tracker); err != nil {
		t.Fatal(err)
	}
	guests, _ = scoped.ListProxmoxGuests(ctx, conn.ID)
	g = guests[0]
	if g.NetInRate != nil {
		t.Fatalf("reset netin rate = %v, want nil", *g.NetInRate)
	}
	if g.NetOutRate == nil || *g.NetOutRate != 0 {
		t.Fatalf("other rate lost on netin reset: %v", g.NetOutRate)
	}

	// Poll 4: guest 102 disappears from discovery and is retired.
	state.mu.Lock()
	state.omit102 = true
	state.mu.Unlock()
	now4 := now3.Add(time.Minute)
	if err := PollProxmoxConnection(ctx, d, conn, now4, tracker); err != nil {
		t.Fatal(err)
	}
	guests, _ = scoped.ListProxmoxGuests(ctx, conn.ID)
	if guests[1].Status != "retired" || guests[1].RetiredAt == nil {
		t.Fatalf("guest 102 after omission = %+v", guests[1])
	}
	mirrored, _ = scoped.ListHosts(ctx, "proxmox")
	if len(mirrored) != 1 || mirrored[0].Name != "web" {
		t.Fatalf("mirrored hosts after retire = %+v", mirrored)
	}

	// Poll 5: auth failure keeps inventory/last sample, preserves last successful
	// poll time, marks active guests unavailable and leaks no token/body.
	state.mu.Lock()
	state.authFail = true
	state.mu.Unlock()
	now5 := now4.Add(time.Minute)
	err = PollProxmoxConnection(ctx, d, conn, now5, tracker)
	if err == nil || !strings.Contains(err.Error(), "authentication") {
		t.Fatalf("auth failure err = %v", err)
	}
	if strings.Contains(err.Error(), "fixture-secret") || strings.Contains(err.Error(), "fixture secret failure") {
		t.Fatalf("auth failure leaked secret or response body: %v", err)
	}
	reloaded, _ = scoped.GetProxmoxConnection(ctx, conn.ID)
	if reloaded.LastError == "" || strings.Contains(reloaded.LastError, "fixture-secret") || reloaded.LastPollAt == nil || !reloaded.LastPollAt.Equal(now4) {
		t.Fatalf("connection after auth failure = %+v", reloaded)
	}
	guests, _ = scoped.ListProxmoxGuests(ctx, conn.ID)
	if guests[0].Status != "unavailable" || guests[0].LastSampleAt == nil || !guests[0].LastSampleAt.Equal(now4) || guests[1].Status != "retired" {
		t.Fatalf("guests after auth failure = %+v", guests)
	}
	mirrored, _ = scoped.ListHosts(ctx, "proxmox")
	if len(mirrored) != 1 || mirrored[0].Status != "down" || !mirrored[0].LastSeenAt.Valid || !mirrored[0].LastSeenAt.Time.Equal(now4) {
		t.Fatalf("mirrored hosts after auth failure = status %s lastSeen %+v now4 %v len %d", mirrored[0].Status, mirrored[0].LastSeenAt, now4, len(mirrored))
	}

	// Poll 6: recovery clears the error and samples again.
	state.mu.Lock()
	state.authFail = false
	state.netIn = 7000
	state.mu.Unlock()
	now6 := now5.Add(time.Minute)
	if err := PollProxmoxConnection(ctx, d, conn, now6, tracker); err != nil {
		t.Fatal(err)
	}
	reloaded, _ = scoped.GetProxmoxConnection(ctx, conn.ID)
	if reloaded.LastError != "" || reloaded.LastPollAt == nil || !reloaded.LastPollAt.Equal(now6) {
		t.Fatalf("connection after recovery = %+v", reloaded)
	}
	guests, _ = scoped.ListProxmoxGuests(ctx, conn.ID)
	if guests[0].Status != "running" || guests[0].LastSampleAt == nil || !guests[0].LastSampleAt.Equal(now6) || guests[0].NetInRate == nil || *guests[0].NetInRate != 57.5 {
		t.Fatalf("guest after recovery = %+v rate=%v", guests[0], guests[0].NetInRate)
	}
	mirrored, _ = scoped.ListHosts(ctx, "proxmox")
	if len(mirrored) != 1 || mirrored[0].Status != "up" || !mirrored[0].LastSeenAt.Valid || !mirrored[0].LastSeenAt.Time.Equal(now6) {
		t.Fatalf("mirrored hosts after recovery = %+v", mirrored)
	}
}

func vectorValue(t *testing.T, ctx context.Context, ms *metrics.Store, projectID, query string, at time.Time, want float64) {
	t.Helper()
	res, err := ms.InstantQuery(ctx, projectID, query, at)
	if err != nil {
		t.Fatalf("query %s: %v", query, err)
	}
	vec, ok := res.Value.(promql.Vector)
	if !ok || len(vec) != 1 {
		t.Fatalf("query %s = %#v, want one sample", query, res.Value)
	}
	if vec[0].F != want {
		t.Fatalf("query %s = %v, want %v", query, vec[0].F, want)
	}
}

func TestProxmoxPollerResetsBackoffOnConnectionUpdate(t *testing.T) {
	p := NewProxmoxPoller()
	now := time.Now().UTC()
	conn := store.ProxmoxConnection{ID: "pxc_1", UpdatedAt: now}
	p.mu.Lock()
	p.noteConfigLocked(conn)
	p.next[conn.ID] = now.Add(15 * time.Minute)
	p.failures[conn.ID] = 5
	// An unchanged connection keeps its failure backoff.
	p.noteConfigLocked(conn)
	if !p.next[conn.ID].Equal(now.Add(15*time.Minute)) || p.failures[conn.ID] != 5 {
		t.Fatalf("unchanged config reset backoff: next=%v failures=%d", p.next[conn.ID], p.failures[conn.ID])
	}
	// Editing the connection clears backoff so the next tick polls promptly.
	conn.UpdatedAt = now.Add(time.Minute)
	p.noteConfigLocked(conn)
	if _, ok := p.next[conn.ID]; ok || p.failures[conn.ID] != 0 {
		t.Fatalf("updated config kept backoff: next=%v failures=%d", p.next[conn.ID], p.failures[conn.ID])
	}
	p.mu.Unlock()
}

func TestProxmoxTokenRefAndPollDelay(t *testing.T) {
	t.Setenv("PX_TOKEN_OK", "monitor@pam!crowsnest=fixture=secret")
	id, secret, err := parseProxmoxTokenRef("PX_TOKEN_OK")
	if err != nil || id != "monitor@pam!crowsnest" || secret != "fixture=secret" {
		t.Fatalf("parsed = %q/%q (%v)", id, secret, err)
	}
	t.Setenv("PX_TOKEN_EMPTY", "")
	if _, _, err := parseProxmoxTokenRef("PX_TOKEN_EMPTY"); err == nil || !strings.Contains(err.Error(), "is not set") {
		t.Fatalf("empty ref err = %v", err)
	}
	t.Setenv("PX_TOKEN_BAD", "fixture-bad-value-without-separator")
	if _, _, err := parseProxmoxTokenRef("PX_TOKEN_BAD"); err == nil || strings.Contains(err.Error(), "fixture-bad-value") {
		t.Fatalf("bad ref err = %v", err)
	}
	if d := proxmoxPollDelay(30*time.Second, 0, 0); d != 30*time.Second {
		t.Fatalf("no jitter delay = %v", d)
	}
	if d := proxmoxPollDelay(30*time.Second, 0, 0.5); d != 31500*time.Millisecond && d != 31*time.Second+500*time.Millisecond {
		t.Fatalf("jitter delay = %v", d)
	}
	if d := proxmoxPollDelay(30*time.Second, 1, 0.5); d != time.Minute {
		t.Fatalf("backoff 1 = %v", d)
	}
	if d := proxmoxPollDelay(30*time.Second, 2, 0.5); d != 2*time.Minute {
		t.Fatalf("backoff 2 = %v", d)
	}
	if d := proxmoxPollDelay(5*time.Second, 10, 0.5); d != 15*time.Minute {
		t.Fatalf("backoff cap = %v", d)
	}
	if d := proxmoxPollDelay(time.Second, 0, 0); d != 30*time.Second {
		t.Fatalf("min interval delay = %v", d)
	}
}

package api

import (
	"context"
	"net/http"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestProxmoxConnectionsAndGuestsAPI(t *testing.T) {
	pool, st, ts, cookies := newHostsIsolationServer(t)
	write := hostsMutationHeaders(cookies, "proj_default")
	read := tenancyProjectHeader("proj_default")

	// Create with minimal fields plus scope filters.
	w, body := ts.do(http.MethodPost, "/api/v1/proxmox/connections", `{"name":"Home PVE","origin":"https://pve.example.test:8006/","monitorTokenEnv":"PX_MONITOR_TOKEN","allowedVmids":[102,101],"allowedPool":"prod","pollIntervalSeconds":30}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create connection: %d %s", w.Code, w.Body.String())
	}
	conn := body["connection"].(map[string]any)
	connID := conn["id"].(string)
	if conn["origin"] != "https://pve.example.test:8006" || conn["pollIntervalSeconds"].(float64) != 30 || len(conn["allowedVmids"].([]any)) != 2 {
		t.Fatalf("created connection = %#v", conn)
	}

	// Validation, duplicate, CSRF and malformed JSON errors.
	for _, tc := range []struct {
		name string
		body string
		code int
	}{
		{"http origin", `{"name":"Bad","origin":"http://pve.example.test:8006","monitorTokenEnv":"PX_TOKEN"}`, http.StatusBadRequest},
		{"bad env", `{"name":"Bad","origin":"https://pve.example.test:8006","monitorTokenEnv":"bad env"}`, http.StatusBadRequest},
		{"duplicate", `{"name":"Home PVE","origin":"https://pve2.example.test:8006","monitorTokenEnv":"PX_TOKEN"}`, http.StatusConflict},
		{"missing fields", `{"name":"No origin"}`, http.StatusBadRequest},
		{"bad json", `{`, http.StatusBadRequest},
	} {
		w, _ := ts.do(http.MethodPost, "/api/v1/proxmox/connections", tc.body, write, cookies)
		if w.Code != tc.code {
			t.Fatalf("%s: status %d want %d body %s", tc.name, w.Code, tc.code, w.Body.String())
		}
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/proxmox/connections", `{"name":"No CSRF","origin":"https://pve.example.test:8006","monitorTokenEnv":"PX_TOKEN"}`, read, cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("missing CSRF status = %d", w.Code)
	}

	// Read-only API key can list but cannot create or update.
	_, keyResp := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"hosts reader","scopes":["hosts:read"]}`, write, cookies)
	reader := map[string]string{"Authorization": "Bearer " + keyResp["token"].(string)}
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/connections", "", reader, nil)
	if w.Code != http.StatusOK || len(body["connections"].([]any)) != 1 {
		t.Fatalf("reader list: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/proxmox/connections", `{"name":"Denied","origin":"https://pve.example.test:8006","monitorTokenEnv":"PX_TOKEN"}`, reader, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("reader create status = %d", w.Code)
	}
	w, _ = ts.do(http.MethodPatch, "/api/v1/proxmox/connections/"+connID, `{"name":"Denied"}`, reader, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("reader patch status = %d", w.Code)
	}

	// Project isolation: project B cannot read, update or delete project A's connection.
	otherWrite := hostsMutationHeaders(cookies, "proj_b")
	otherRead := tenancyProjectHeader("proj_b")
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/connections", "", otherRead, cookies)
	if w.Code != http.StatusOK || len(body["connections"].([]any)) != 0 {
		t.Fatalf("other project list: %d %s", w.Code, w.Body.String())
	}
	for _, tc := range []struct {
		method string
		path   string
		body   string
		code   int
	}{
		{http.MethodGet, "/api/v1/proxmox/connections/" + connID, "", http.StatusNotFound},
		{http.MethodPatch, "/api/v1/proxmox/connections/" + connID, `{"name":"Hijack"}`, http.StatusNotFound},
		{http.MethodDelete, "/api/v1/proxmox/connections/" + connID, "", http.StatusNotFound},
	} {
		w, _ := ts.do(tc.method, tc.path, tc.body, otherWrite, cookies)
		if w.Code != tc.code {
			t.Fatalf("other project %s %s: %d %s", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// Partial patch preserves omitted fields and validates values.
	w, body = ts.do(http.MethodPatch, "/api/v1/proxmox/connections/"+connID, `{"allowedPool":"staging","actionTokenEnv":"PX_ACTION","allowedActions":["start","reboot"],"actionGuestVmids":[101]}`, write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	patched := body["connection"].(map[string]any)
	if patched["name"] != "Home PVE" || patched["allowedPool"] != "staging" || patched["actionTokenEnv"] != "PX_ACTION" || len(patched["allowedActions"].([]any)) != 2 || len(patched["allowedVmids"].([]any)) != 2 {
		t.Fatalf("patched = %#v", patched)
	}
	w, _ = ts.do(http.MethodPatch, "/api/v1/proxmox/connections/"+connID, `{"origin":"http://insecure.example.test"}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("patch invalid origin status = %d", w.Code)
	}

	// Guests are scoped to the connection/project and included in detail.
	ctx := context.Background()
	scoped := st.ForProject(store.DefaultProjectID)
	if _, _, _, err := scoped.SyncProxmoxGuests(ctx, connID, []store.ProxmoxGuestUpsert{
		{VMID: 101, Name: "web", Node: "node1", Status: "running", CPUs: 2, MaxMemoryBytes: 1024, MaxDiskBytes: 2048},
		{VMID: 102, Name: "db", Node: "node2", Status: "stopped", CPUs: 1},
	}); err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/connections/"+connID, "", read, cookies)
	if w.Code != http.StatusOK || len(body["guests"].([]any)) != 2 || body["connection"].(map[string]any)["id"] != connID {
		t.Fatalf("connection detail: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/guests?connectionId="+connID, "", read, cookies)
	if w.Code != http.StatusOK || len(body["guests"].([]any)) != 2 {
		t.Fatalf("guests list: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/guests", "", otherRead, cookies)
	if w.Code != http.StatusOK || len(body["guests"].([]any)) != 0 {
		t.Fatalf("other project guests: %d %s", w.Code, w.Body.String())
	}

	// Module gate applies to reads and writes.
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module = 'hosts'`); err != nil {
		t.Fatal(err)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/proxmox/guests", "", read, cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("disabled module status = %d", w.Code)
	}
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'hosts'`); err != nil {
		t.Fatal(err)
	}

	// Delete cascades guests and is project scoped.
	w, _ = ts.do(http.MethodDelete, "/api/v1/proxmox/connections/"+connID, "", write, cookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete status = %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/proxmox/guests", "", read, cookies)
	if w.Code != http.StatusOK || len(body["guests"].([]any)) != 0 {
		t.Fatalf("guests after delete: %d %s", w.Code, w.Body.String())
	}
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM proxmox_guests WHERE connection_id = $1`, connID).Scan(&count); err != nil || count != 0 {
		t.Fatalf("orphan guests = %d (%v)", count, err)
	}
}

func TestProxmoxMirroredHostDetailUsesGuestSeries(t *testing.T) {
	pool, st, ts, cookies := newHostsIsolationServer(t)
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 100})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	if _, err := pool.Exec(context.Background(), `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default', 'metrics', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	ts.engine = New(Deps{DB: pool, Store: st, PublicURL: "https://watch.example.test", Metrics: ms})
	ctx := context.Background()
	scoped := st.ForProject(store.DefaultProjectID)
	conn, err := scoped.CreateProxmoxConnection(ctx, store.ProxmoxConnection{Name: "PVE", Origin: "https://pve.example.test:8006", MonitorTokenEnv: "PX_TOKEN"})
	if err != nil {
		t.Fatal(err)
	}
	if _, _, _, err := scoped.SyncProxmoxGuests(ctx, conn.ID, []store.ProxmoxGuestUpsert{{VMID: 101, Name: "web", Node: "node1", Status: "running", CPUs: 2, MaxMemoryBytes: 2048, MaxDiskBytes: 8192}}); err != nil {
		t.Fatal(err)
	}
	guests, err := scoped.ListProxmoxGuests(ctx, conn.ID)
	if err != nil || len(guests) != 1 {
		t.Fatalf("guests = %+v (%v)", guests, err)
	}
	now := time.Now().UTC()
	hostID, err := scoped.MirrorProxmoxGuestHost(ctx, conn.ID, guests[0], store.ProxmoxHostMirror{
		Name: "web", Node: "node1", Status: "up", CPUs: 2, MemoryBytes: 2048,
		LatestMetrics: []byte(`{"cpuPct":50,"memPct":25,"diskPct":12.5}`), LastSeenAt: now,
	})
	if err != nil {
		t.Fatal(err)
	}
	label := func(name string) []metrics.Label {
		return []metrics.Label{{Name: "__name__", Value: name}, {Name: "connection_id", Value: conn.ID}, {Name: "vmid", Value: "101"}, {Name: "kind", Value: "lxc"}}
	}
	at := now.Add(-11 * time.Minute)
	samples := []metrics.Sample{
		{Labels: label("crowsnest_proxmox_guest_cpu_usage_ratio"), TimestampMS: at.UnixMilli(), Value: 0.5},
		{Labels: label("crowsnest_proxmox_guest_memory_used_bytes"), TimestampMS: at.UnixMilli(), Value: 512},
		{Labels: label("crowsnest_proxmox_guest_memory_limit_bytes"), TimestampMS: at.UnixMilli(), Value: 2048},
		{Labels: label("crowsnest_proxmox_guest_disk_used_bytes"), TimestampMS: at.UnixMilli(), Value: 1024},
		{Labels: label("crowsnest_proxmox_guest_disk_limit_bytes"), TimestampMS: at.UnixMilli(), Value: 8192},
	}
	if res, err := ms.WriteSamples(ctx, store.DefaultProjectID, samples, nil); err != nil || res.Accepted != len(samples) {
		t.Fatalf("write samples accepted=%d err=%v", res.Accepted, err)
	}
	for metric, want := range map[string]float64{"cpu": 50, "mem": 25} {
		w, body := ts.do(http.MethodGet, "/api/v1/hosts/heatmap?metric="+metric, "", tenancyProjectHeader("proj_default"), cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("heatmap: %d %s", w.Code, w.Body.String())
		}
		row := heatmapRow(t, body)
		values := row["values"].([]any)
		if len(values) != 72 || values[69] != want {
			t.Errorf("%s heatmap missing historic Proxmox value %v: %#v", metric, want, values)
		}
	}

	w, body := ts.do(http.MethodGet, "/api/v1/hosts/"+hostID, "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("host detail: %d %s", w.Code, w.Body.String())
	}
	host := body["host"].(map[string]any)
	if host["source"] != "proxmox" || host["role"] != "Proxmox LXC" {
		t.Fatalf("host = %#v", host)
	}
	if lastSeen, ok := host["lastSeenAt"].(string); !ok || lastSeen == "" {
		t.Fatalf("host lastSeenAt = %#v, want RFC3339 string", host["lastSeenAt"])
	}
	series := body["series"].(map[string]any)
	for _, key := range []string{"cpu", "mem", "disk"} {
		points, ok := series[key].([]any)
		if !ok || len(points) == 0 {
			t.Fatalf("series %s missing: %#v", key, series[key])
		}
		found := false
		for _, point := range points {
			if p, ok := point.(map[string]any); ok && p["value"] != nil {
				found = true
				break
			}
		}
		if !found {
			t.Fatalf("series %s has no values: %#v", key, points)
		}
	}
	if io, ok := series["io"].([]any); !ok || len(io) != 0 {
		t.Fatalf("proxmox io series = %#v, want empty", series["io"])
	}
}

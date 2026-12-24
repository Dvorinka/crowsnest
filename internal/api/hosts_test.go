package api

import (
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestAgentConnectUnauthenticated(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, AgentToken: strings.Repeat("x", 32), Log: log}))
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + proto.ConnectPath
	_, resp, err := websocket.DefaultDialer.DialContext(ctx, ws, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth: response %v, error %v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestAgentConnectHandshakeAndHeartbeat(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	token := strings.Repeat("x", 32)
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, AgentToken: token, Log: log, Version: "test"}))
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + proto.ConnectPath
	dialer := websocket.DefaultDialer
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	conn, _, err := dialer.DialContext(ctx, ws, header)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	// Send hello.
	hello := proto.Frame{Type: "hello", Name: "node-1", Region: "east", Version: "dev"}
	raw, err := proto.Encode(hello)
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, raw); err != nil {
		t.Fatalf("write hello: %v", err)
	}

	// Read welcome.
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	welcome, err := proto.Decode(data)
	if err != nil || welcome.Type != "welcome" || welcome.Name != "node-1" {
		t.Fatalf("unexpected welcome: %+v err %v", welcome, err)
	}

	// Send a heartbeat.
	hb := proto.Frame{Type: "heartbeat"}
	hbRaw, _ := proto.Encode(hb)
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, hbRaw); err != nil {
		t.Fatalf("write heartbeat: %v", err)
	}

	// Send metrics.
	sample := proto.HostSample{Hostname: "node-1", CPUPct: 12.5, MemoryBytes: 1024}
	mfRaw, _ := proto.Encode(proto.Frame{Type: "metrics", Metrics: &sample})
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, mfRaw); err != nil {
		t.Fatalf("write metrics: %v", err)
	}

	// Wait for heartbeat/metrics to be processed.
	deadline := time.Now().Add(5 * time.Second)
	var host *store.Host
	for time.Now().Before(deadline) {
		list, err := st.ListHosts(ctx, "agent")
		if err != nil {
			t.Fatalf("list hosts: %v", err)
		}
		if len(list) == 1 && list[0].Name == "node-1" {
			host = list[0]
			if host.Status == "up" && host.LatestMetrics != nil {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if host == nil {
		t.Fatalf("expected one host node-1")
	}
	if host.Status != "up" {
		t.Fatalf("expected up status, got %q", host.Status)
	}
	var m map[string]any
	if err := json.Unmarshal(host.LatestMetrics, &m); err != nil {
		t.Fatalf("latest metrics: %v", err)
	}
	if m["cpuPct"] != 12.5 {
		t.Fatalf("unexpected metrics: %v", m)
	}
}

type hostRouteRequest struct {
	method string
	path   string
	body   string
}

func newHostsIsolationServer(t *testing.T) (*pgxpool.Pool, *store.Store, testServer, []*http.Cookie) {
	t.Helper()
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES
			('proj_default', 'hosts', true, '{}'::jsonb, 90),
			('proj_b', 'hosts', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatalf("enable hosts module: %v", err)
	}
	return pool, st, ts, cookies
}

func hostsMutationHeaders(cookies []*http.Cookie, project string) map[string]string {
	headers := tenancyProjectHeader(project)
	headers["X-Crowsnest-CSRF"] = cookieNamed(cookies, csrfCookieName).Value
	return headers
}

func postHostForProject(t *testing.T, ts testServer, cookies []*http.Cookie, project, name string) string {
	t.Helper()
	w, body := ts.do(http.MethodPost, "/api/v1/hosts", fmt.Sprintf(`{"name":%q}`, name), hostsMutationHeaders(cookies, project), cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create host %q in %s: status = %d body = %s", name, project, w.Code, w.Body.String())
	}
	host, ok := body["host"].(map[string]any)
	if !ok {
		t.Fatalf("create host %q response lacks host: %#v", name, body)
	}
	hostID, _ := host["id"].(string)
	if hostID == "" {
		t.Fatalf("create host %q response has no id: %#v", name, body)
	}
	return hostID
}

func responseIDs(t *testing.T, body map[string]any, key string) []string {
	t.Helper()
	items, ok := body[key].([]any)
	if !ok {
		t.Fatalf("%s = %#v, want an array", key, body[key])
	}
	ids := make([]string, 0, len(items))
	for _, raw := range items {
		item, ok := raw.(map[string]any)
		if !ok {
			t.Fatalf("%s item = %#v, want an object", key, raw)
		}
		id, _ := item["id"].(string)
		if id == "" {
			t.Fatalf("%s item has no id: %#v", key, item)
		}
		ids = append(ids, id)
	}
	return ids
}

func assertOnlyResponseID(t *testing.T, body map[string]any, key, want string) {
	t.Helper()
	ids := responseIDs(t, body, key)
	if len(ids) != 1 || ids[0] != want {
		t.Errorf("%s ids = %v, want [%s]", key, ids, want)
	}
}

func hostManagementRouteRequests(hostID string) []hostRouteRequest {
	return []hostRouteRequest{
		{http.MethodGet, "/api/v1/hosts", ""},
		{http.MethodPost, "/api/v1/hosts", `{"name":"module-gate-host"}`},
		{http.MethodGet, "/api/v1/hosts/" + hostID, ""},
		{http.MethodPatch, "/api/v1/hosts/" + hostID, `{"role":"module-gate-role"}`},
		{http.MethodDelete, "/api/v1/hosts/" + hostID, ""},
		{http.MethodPost, "/api/v1/hosts/" + hostID + "/rotate-token", ""},
		{http.MethodGet, "/api/v1/hosts/containers", ""},
		{http.MethodGet, "/api/v1/hosts/containers?hostId=" + hostID, ""},
		{http.MethodGet, "/api/v1/hosts/heatmap", ""},
		{http.MethodPost, "/api/v1/hosts/default-alerts", ""},
	}
}

func TestHostsManagementRoutesAreIsolatedAcrossProjects(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	hostA := postHostForProject(t, ts, owner, "proj_default", "host-a")
	hostB := postHostForProject(t, ts, owner, "proj_b", "host-b")

	for _, want := range []struct {
		id, project, name string
	}{
		{hostA, "proj_default", "host-a"},
		{hostB, "proj_b", "host-b"},
	} {
		var projectID, name string
		if err := pool.QueryRow(t.Context(), `SELECT project_id, name FROM hosts WHERE id = $1`, want.id).Scan(&projectID, &name); err != nil {
			t.Fatalf("load created host %s: %v", want.id, err)
		}
		if projectID != want.project || name != want.name {
			t.Errorf("host %s created in project %q as %q, want project %q name %q", want.id, projectID, name, want.project, want.name)
		}
	}

	if _, err := pool.Exec(t.Context(), `
		INSERT INTO host_containers (id, project_id, host_id, container_id, name) VALUES
			('ctr-hosts-a', 'proj_default', $1, 'web', 'web-a'),
			('ctr-hosts-b', 'proj_b', $2, 'web', 'web-b')`, hostA, hostB); err != nil {
		t.Fatalf("create host containers: %v", err)
	}

	var tokenA, tokenB string
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE(encode(token_hash, 'hex'), '') FROM hosts WHERE id = $1`, hostA).Scan(&tokenA); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE(encode(token_hash, 'hex'), '') FROM hosts WHERE id = $1`, hostB).Scan(&tokenB); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		name, project, hostID, containerID string
	}{
		{"project default", "proj_default", hostA, "ctr-hosts-a"},
		{"project b", "proj_b", hostB, "ctr-hosts-b"},
	} {
		t.Run("reads "+tc.name, func(t *testing.T) {
			headers := tenancyProjectHeader(tc.project)
			w, body := ts.do(http.MethodGet, "/api/v1/hosts", "", headers, owner)
			if w.Code != http.StatusOK {
				t.Fatalf("list hosts: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "hosts", tc.hostID)

			w, body = ts.do(http.MethodGet, "/api/v1/hosts/"+tc.hostID, "", headers, owner)
			if w.Code != http.StatusOK || body["id"] != tc.hostID {
				t.Errorf("get host %s: status = %d body = %s", tc.hostID, w.Code, w.Body.String())
			}

			w, body = ts.do(http.MethodGet, "/api/v1/hosts/containers", "", headers, owner)
			if w.Code != http.StatusOK {
				t.Fatalf("list containers: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "containers", tc.containerID)

			w, body = ts.do(http.MethodGet, "/api/v1/hosts/containers?hostId="+tc.hostID, "", headers, owner)
			if w.Code != http.StatusOK {
				t.Fatalf("list host containers: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "containers", tc.containerID)

			w, body = ts.do(http.MethodGet, "/api/v1/hosts/heatmap", "", headers, owner)
			if w.Code != http.StatusOK {
				t.Fatalf("host heatmap: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "rows", tc.hostID)

			w, _ = ts.do(http.MethodPost, "/api/v1/hosts/default-alerts", "", hostsMutationHeaders(owner, tc.project), owner)
			if w.Code != http.StatusOK {
				t.Errorf("default alerts: status = %d body = %s", w.Code, w.Body.String())
			}
		})
	}

	for _, tc := range []struct {
		name, project, foreignHost string
	}{
		{"default rejects project b host", "proj_default", hostB},
		{"project b rejects default host", "proj_b", hostA},
	} {
		t.Run(tc.name, func(t *testing.T) {
			discovery := tenancyProjectHeader(tc.project)
			mutation := hostsMutationHeaders(owner, tc.project)

			w, _ := ts.do(http.MethodGet, "/api/v1/hosts/"+tc.foreignHost, "", discovery, owner)
			if w.Code != http.StatusNotFound {
				t.Errorf("get foreign host status = %d, want 404; body = %s", w.Code, w.Body.String())
			}
			w, _ = ts.do(http.MethodPatch, "/api/v1/hosts/"+tc.foreignHost, `{"name":"cross-project","role":"cross-project"}`, mutation, owner)
			if w.Code != http.StatusNotFound {
				t.Errorf("patch foreign host status = %d, want 404; body = %s", w.Code, w.Body.String())
			}
			w, _ = ts.do(http.MethodPost, "/api/v1/hosts/"+tc.foreignHost+"/rotate-token", "", mutation, owner)
			if w.Code != http.StatusNotFound {
				t.Errorf("rotate foreign host status = %d, want 404; body = %s", w.Code, w.Body.String())
			}
			w, _ = ts.do(http.MethodGet, "/api/v1/hosts/containers?hostId="+tc.foreignHost, "", discovery, owner)
			if w.Code != http.StatusNotFound {
				t.Errorf("list foreign host containers status = %d, want 404; body = %s", w.Code, w.Body.String())
			}
			w, _ = ts.do(http.MethodDelete, "/api/v1/hosts/"+tc.foreignHost, "", mutation, owner)
			if w.Code != http.StatusNotFound {
				t.Errorf("delete foreign host status = %d, want 404; body = %s", w.Code, w.Body.String())
			}
		})
	}

	for _, want := range []struct {
		id, project, name, token string
	}{
		{hostA, "proj_default", "host-a", tokenA},
		{hostB, "proj_b", "host-b", tokenB},
	} {
		var projectID, name, role, token string
		err := pool.QueryRow(t.Context(), `SELECT project_id, name, role, COALESCE(encode(token_hash, 'hex'), '') FROM hosts WHERE id = $1`, want.id).Scan(&projectID, &name, &role, &token)
		if err != nil {
			t.Errorf("host %s missing after foreign requests: %v", want.id, err)
			continue
		}
		if projectID != want.project || name != want.name || role != "" || token != want.token {
			t.Errorf("host %s changed after foreign requests: project=%q name=%q role=%q tokenChanged=%v", want.id, projectID, name, role, token != want.token)
		}
	}
	var containerCount int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM host_containers WHERE id IN ('ctr-hosts-a', 'ctr-hosts-b')`).Scan(&containerCount); err != nil {
		t.Fatal(err)
	}
	if containerCount != 2 {
		t.Errorf("containers remaining = %d, want 2", containerCount)
	}
}

func TestHostsManagementModuleGate(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO hosts (id, project_id, entity_id, name, token_hash, token_prefix, status) VALUES
			('host-gate-a', 'proj_default', 'ent_host_gate_a', 'gate-a', decode('aa', 'hex'), 'cht_aaaaaaaa', 'pending'),
			('host-gate-b', 'proj_b', 'ent_host_gate_b', 'gate-b', decode('bb', 'hex'), 'cht_bbbbbbbb', 'pending')`); err != nil {
		t.Fatalf("insert module gate hosts: %v", err)
	}

	for _, state := range []struct {
		name string
		sql  string
	}{
		{"disabled", `UPDATE project_module SET enabled = false WHERE project_id = 'proj_b' AND module = 'hosts'`},
		{"missing", `DELETE FROM project_module WHERE project_id = 'proj_b' AND module = 'hosts'`},
	} {
		t.Run(state.name, func(t *testing.T) {
			if _, err := pool.Exec(t.Context(), state.sql); err != nil {
				t.Fatalf("set module state %s: %v", state.name, err)
			}
			headers := hostsMutationHeaders(owner, "proj_b")
			for _, req := range hostManagementRouteRequests("host-gate-b") {
				w, body := ts.do(req.method, req.path, req.body, headers, owner)
				if w.Code != http.StatusForbidden || errorString(body) != "module_disabled" {
					t.Errorf("%s %s status = %d code = %q, want 403 module_disabled; body = %s", req.method, req.path, w.Code, errorString(body), w.Body.String())
				}
			}

			w, _ := ts.do(http.MethodGet, "/api/v1/hosts", "", tenancyProjectHeader("proj_default"), owner)
			if w.Code != http.StatusOK {
				t.Errorf("project default host list while project b module is %s: status = %d body = %s", state.name, w.Code, w.Body.String())
			}

			var projectID, name, role, token string
			err := pool.QueryRow(t.Context(), `SELECT project_id, name, role, COALESCE(encode(token_hash, 'hex'), '') FROM hosts WHERE id = 'host-gate-b'`).Scan(&projectID, &name, &role, &token)
			if err != nil {
				t.Fatalf("load gate host b: %v", err)
			}
			if projectID != "proj_b" || name != "gate-b" || role != "" || token != "bb" {
				t.Errorf("gate host b changed while module %s: project=%q name=%q role=%q token=%q", state.name, projectID, name, role, token)
			}
			var defaultCount, projectBCount int
			if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM hosts WHERE project_id = 'proj_default'`).Scan(&defaultCount); err != nil {
				t.Fatal(err)
			}
			if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM hosts WHERE project_id = 'proj_b'`).Scan(&projectBCount); err != nil {
				t.Fatal(err)
			}
			if defaultCount != 1 || projectBCount != 1 {
				t.Errorf("host counts while module %s: proj_default=%d proj_b=%d, want 1 and 1", state.name, defaultCount, projectBCount)
			}
		})
	}
}

func TestHostsManagementViewerAndAdminRoles(t *testing.T) {
	pool, st, ts, owner := newHostsIsolationServer(t)
	_ = postHostForProject(t, ts, owner, "proj_default", "roles-host-a")
	hostB := postHostForProject(t, ts, owner, "proj_b", "roles-host-b")

	var projectID string
	if err := pool.QueryRow(t.Context(), `SELECT project_id FROM hosts WHERE id = $1`, hostB).Scan(&projectID); err != nil {
		t.Fatalf("load role host: %v", err)
	}
	if projectID != "proj_b" {
		t.Fatalf("role host created in %q, want proj_b", projectID)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO host_containers (id, project_id, host_id, container_id, name)
		VALUES ('ctr-roles-b', 'proj_b', $1, 'web', 'roles-web')`, hostB); err != nil {
		t.Fatalf("create role container: %v", err)
	}

	viewer := createTenancyUser(t, pool, st, ts, "hosts-viewer@example.com", "viewer")
	admin := createTenancyUser(t, pool, st, ts, "hosts-admin@example.com", "admin")
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO workspace_member (workspace_id, user_id, role)
		SELECT 'ws_b', id, role FROM users WHERE email IN ('hosts-viewer@example.com', 'hosts-admin@example.com')`); err != nil {
		t.Fatalf("add role users to project b workspace: %v", err)
	}

	for _, actor := range []struct {
		name    string
		cookies []*http.Cookie
	}{
		{"viewer", viewer},
		{"admin", admin},
	} {
		t.Run(actor.name+" reads project b", func(t *testing.T) {
			headers := tenancyProjectHeader("proj_b")
			w, body := ts.do(http.MethodGet, "/api/v1/hosts", "", headers, actor.cookies)
			if w.Code != http.StatusOK {
				t.Fatalf("list hosts: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "hosts", hostB)

			w, body = ts.do(http.MethodGet, "/api/v1/hosts/"+hostB, "", headers, actor.cookies)
			if w.Code != http.StatusOK || body["id"] != hostB {
				t.Errorf("get host: status = %d body = %s", w.Code, w.Body.String())
			}
			w, body = ts.do(http.MethodGet, "/api/v1/hosts/containers", "", headers, actor.cookies)
			if w.Code != http.StatusOK {
				t.Fatalf("list containers: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "containers", "ctr-roles-b")
			w, body = ts.do(http.MethodGet, "/api/v1/hosts/containers?hostId="+hostB, "", headers, actor.cookies)
			if w.Code != http.StatusOK {
				t.Fatalf("list host containers: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "containers", "ctr-roles-b")
			w, body = ts.do(http.MethodGet, "/api/v1/hosts/heatmap", "", headers, actor.cookies)
			if w.Code != http.StatusOK {
				t.Fatalf("host heatmap: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "rows", hostB)
		})
	}

	var beforeToken string
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE(encode(token_hash, 'hex'), '') FROM hosts WHERE id = $1`, hostB).Scan(&beforeToken); err != nil {
		t.Fatal(err)
	}
	for _, req := range []hostRouteRequest{
		{http.MethodPost, "/api/v1/hosts", `{"name":"viewer-host"}`},
		{http.MethodPatch, "/api/v1/hosts/" + hostB, `{"name":"viewer-renamed","role":"viewer-role"}`},
		{http.MethodDelete, "/api/v1/hosts/" + hostB, ""},
		{http.MethodPost, "/api/v1/hosts/" + hostB + "/rotate-token", ""},
		{http.MethodPost, "/api/v1/hosts/default-alerts", ""},
	} {
		w, body := ts.do(req.method, req.path, req.body, hostsMutationHeaders(viewer, "proj_b"), viewer)
		if w.Code != http.StatusForbidden || errorString(body) != "forbidden" {
			t.Errorf("viewer %s %s status = %d code = %q, want 403 forbidden; body = %s", req.method, req.path, w.Code, errorString(body), w.Body.String())
		}
	}

	var name, role, afterToken string
	if err := pool.QueryRow(t.Context(), `SELECT name, role, COALESCE(encode(token_hash, 'hex'), '') FROM hosts WHERE id = $1`, hostB).Scan(&name, &role, &afterToken); err != nil {
		t.Fatalf("load host after viewer writes: %v", err)
	}
	if name != "roles-host-b" || role != "" || afterToken != beforeToken {
		t.Errorf("viewer write changed host: name=%q role=%q tokenChanged=%v", name, role, afterToken != beforeToken)
	}
	var projectBCount, viewerHosts int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM hosts WHERE project_id = 'proj_b'`).Scan(&projectBCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM hosts WHERE name = 'viewer-host'`).Scan(&viewerHosts); err != nil {
		t.Fatal(err)
	}
	if projectBCount != 1 || viewerHosts != 0 {
		t.Errorf("viewer write created hosts: project b count=%d viewer-host count=%d", projectBCount, viewerHosts)
	}

	mutation := hostsMutationHeaders(admin, "proj_b")
	w, body := ts.do(http.MethodPost, "/api/v1/hosts", `{"name":"admin-host"}`, mutation, admin)
	if w.Code != http.StatusCreated {
		t.Fatalf("admin create host: status = %d body = %s", w.Code, w.Body.String())
	}
	adminHost, _ := body["host"].(map[string]any)
	adminHostID, _ := adminHost["id"].(string)
	if adminHostID == "" {
		t.Fatalf("admin create host response lacks id: %#v", body)
	}
	if err := pool.QueryRow(t.Context(), `SELECT project_id FROM hosts WHERE id = $1`, adminHostID).Scan(&projectID); err != nil {
		t.Fatalf("load admin host: %v", err)
	}
	if projectID != "proj_b" {
		t.Errorf("admin host created in %q, want proj_b", projectID)
	}

	w, _ = ts.do(http.MethodPost, "/api/v1/hosts/default-alerts", "", mutation, admin)
	if w.Code != http.StatusOK {
		t.Errorf("admin default alerts: status = %d body = %s", w.Code, w.Body.String())
	}

	w, body = ts.do(http.MethodPatch, "/api/v1/hosts/"+hostB, `{"name":"roles-host-updated","role":"admin-role"}`, mutation, admin)
	if w.Code != http.StatusOK || body["id"] != hostB || body["name"] != "roles-host-updated" || body["role"] != "admin-role" {
		t.Errorf("admin patch host: status = %d body = %s", w.Code, w.Body.String())
	}

	w, body = ts.do(http.MethodPost, "/api/v1/hosts/"+hostB+"/rotate-token", "", mutation, admin)
	if w.Code != http.StatusOK {
		t.Fatalf("admin rotate token: status = %d body = %s", w.Code, w.Body.String())
	}
	token, _ := body["token"].(string)
	if token == "" {
		t.Errorf("admin rotate token response lacks token: %#v", body)
	}
	if err := pool.QueryRow(t.Context(), `SELECT COALESCE(encode(token_hash, 'hex'), '') FROM hosts WHERE id = $1`, hostB).Scan(&afterToken); err != nil {
		t.Fatalf("load rotated token: %v", err)
	}
	if afterToken == beforeToken {
		t.Errorf("admin rotate token did not change token hash")
	}

	w, _ = ts.do(http.MethodDelete, "/api/v1/hosts/"+adminHostID, "", mutation, admin)
	if w.Code != http.StatusOK {
		t.Errorf("admin delete host: status = %d body = %s", w.Code, w.Body.String())
	}
	var adminHostCount int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM hosts WHERE id = $1`, adminHostID).Scan(&adminHostCount); err != nil {
		t.Fatal(err)
	}
	if adminHostCount != 0 {
		t.Errorf("admin deleted host still present: count = %d", adminHostCount)
	}
}

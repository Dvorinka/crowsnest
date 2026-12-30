package api

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"
	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/agent"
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
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, Log: log}))
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + proto.ConnectPath
	_, resp, err := websocket.DefaultDialer.DialContext(ctx, ws, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth: response %v, error %v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestAgentConnectHandshakeAndHeartbeat(t *testing.T) {
	pool, st, ts, _ := newHostsIsolationServer(t)
	host, token, err := st.CreateHost(t.Context(), "", store.HostInput{Name: "node-1", Source: "agent"})
	if err != nil {
		t.Fatalf("create host: %v", err)
	}
	srv := httptest.NewServer(ts.engine)
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + proto.ConnectPath
	dialer := websocket.DefaultDialer
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	conn, _, err := dialer.Dial(ws, header)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	// Send hello with a different name: identity comes from the host token.
	hello := proto.Frame{Type: "hello", Name: "ignored-name", Region: "east", Version: "dev"}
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

	waitHostState(t, pool, host.ID, "up", 12.5)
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
	ts.engine = New(Deps{DB: pool, Store: st, PublicURL: "https://watch.example.test"})
	return pool, st, ts, cookies
}

func hostsMutationHeaders(cookies []*http.Cookie, project string) map[string]string {
	headers := tenancyProjectHeader(project)
	headers["X-Crowsnest-CSRF"] = cookieNamed(cookies, csrfCookieName).Value
	return headers
}

func postHostForProject(t *testing.T, ts testServer, cookies []*http.Cookie, project, name string) string {
	t.Helper()
	id, _ := postHostWithTokenForProject(t, ts, cookies, project, name)
	return id
}

func postHostWithTokenForProject(t *testing.T, ts testServer, cookies []*http.Cookie, project, name string) (string, string) {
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
	token, _ := body["token"].(string)
	if hostID == "" || token == "" {
		t.Fatalf("create host %q response lacks id or token: %#v", name, body)
	}
	return hostID, token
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
			gotHost, _ := body["host"].(map[string]any)
			if w.Code != http.StatusOK || gotHost["id"] != tc.hostID {
				t.Errorf("get host %s: status = %d body = %s", tc.hostID, w.Code, w.Body.String())
			}
			if seen, present := gotHost["lastSeenAt"]; !present || seen != nil {
				t.Errorf("unseen host %s lastSeenAt = %#v (present=%v), want null", tc.hostID, seen, present)
			}

			w, body = ts.do(http.MethodGet, "/api/v1/hosts/containers", "", headers, owner)
			if w.Code != http.StatusOK {
				t.Fatalf("list containers: status = %d body = %s", w.Code, w.Body.String())
			}
			assertOnlyResponseID(t, body, "containers", tc.containerID)

			w, body = ts.do(http.MethodGet, "/api/v1/hosts/containers?state=exited", "", headers, owner)
			if containers, ok := body["containers"].([]any); w.Code != http.StatusOK || !ok || len(containers) != 0 {
				t.Fatalf("state filter returned running containers: %d %s", w.Code, w.Body.String())
			}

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

			w, body = ts.do(http.MethodPost, "/api/v1/hosts/default-alerts", "", hostsMutationHeaders(owner, tc.project), owner)
			if w.Code != http.StatusOK || body["created"] != float64(len(defaultHostAlertRules)) || body["existing"] != float64(0) {
				t.Errorf("default alerts: status = %d body = %s, want 200 created=%d existing=0", w.Code, w.Body.String(), len(defaultHostAlertRules))
			}
			w, body = ts.do(http.MethodPost, "/api/v1/hosts/default-alerts", "", hostsMutationHeaders(owner, tc.project), owner)
			if w.Code != http.StatusOK || body["created"] != float64(0) || body["existing"] != float64(len(defaultHostAlertRules)) {
				t.Errorf("repeat default alerts: status = %d body = %s, want 200 created=0 existing=%d", w.Code, w.Body.String(), len(defaultHostAlertRules))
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
			gotHost, _ := body["host"].(map[string]any)
			if w.Code != http.StatusOK || gotHost["id"] != hostB {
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

	w, body = ts.do(http.MethodPost, "/api/v1/hosts/default-alerts", "", mutation, admin)
	if w.Code != http.StatusOK || body["created"] != float64(len(defaultHostAlertRules)) {
		t.Errorf("admin default alerts: status = %d body = %s, want 200 created=%d", w.Code, w.Body.String(), len(defaultHostAlertRules))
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

func queryHostState(t *testing.T, pool *pgxpool.Pool, hostID string) (status string, metrics map[string]any, seen bool) {
	t.Helper()
	var raw string
	if err := pool.QueryRow(t.Context(), `SELECT status, latest_metrics::text, last_seen_at IS NOT NULL FROM hosts WHERE id = $1`, hostID).Scan(&status, &raw, &seen); err != nil {
		t.Fatalf("query host %s: %v", hostID, err)
	}
	metrics = map[string]any{}
	if raw != "" {
		if err := json.Unmarshal([]byte(raw), &metrics); err != nil {
			t.Fatalf("decode host %s metrics %q: %v", hostID, raw, err)
		}
	}
	return status, metrics, seen
}

func waitHostState(t *testing.T, pool *pgxpool.Pool, hostID, wantStatus string, wantCPU float64) {
	t.Helper()
	deadline := time.Now().Add(5 * time.Second)
	var status, raw string
	for {
		err := pool.QueryRow(t.Context(), `SELECT status, latest_metrics::text FROM hosts WHERE id = $1`, hostID).Scan(&status, &raw)
		if err == nil && status == wantStatus {
			var m map[string]any
			if json.Unmarshal([]byte(raw), &m) == nil && m["cpuPct"] == wantCPU {
				return
			}
		}
		if time.Now().After(deadline) {
			t.Fatalf("host %s status=%q metrics=%s, want status %q cpuPct %v", hostID, status, raw, wantStatus, wantCPU)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func startAgentWS(t *testing.T, ts testServer) string {
	t.Helper()
	srv := httptest.NewServer(ts.engine)
	t.Cleanup(srv.Close)
	return strings.Replace(srv.URL, "http://", "ws://", 1) + proto.ConnectPath
}

func dialHostAgent(t *testing.T, wsURL, token, helloName, region string) (*websocket.Conn, proto.Frame) {
	t.Helper()
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err != nil {
		status := 0
		if resp != nil {
			status = resp.StatusCode
			_ = resp.Body.Close()
		}
		t.Fatalf("dial agent (hello name %q): status %d error %v", helloName, status, err)
	}
	t.Cleanup(func() { _ = conn.Close() })
	sendAgentFrame(t, conn, proto.Frame{Type: "hello", Name: helloName, Region: region, Version: "test"})
	_ = conn.SetReadDeadline(time.Now().Add(5 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read welcome for %q: %v", helloName, err)
	}
	welcome, err := proto.Decode(raw)
	if err != nil || welcome.Type != "welcome" {
		t.Fatalf("bad welcome for %q: %+v err %v", helloName, welcome, err)
	}
	return conn, welcome
}

func sendAgentFrame(t *testing.T, conn *websocket.Conn, frame proto.Frame) {
	t.Helper()
	raw, err := proto.Encode(frame)
	if err != nil {
		t.Fatalf("encode %s frame: %v", frame.Type, err)
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, raw); err != nil {
		t.Fatalf("write %s frame: %v", frame.Type, err)
	}
}

func expectAgentDialStatus(t *testing.T, wsURL, token string, wantStatus int, wantCode string) {
	t.Helper()
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	conn, resp, err := websocket.DefaultDialer.Dial(wsURL, header)
	if err == nil {
		_ = conn.Close()
		t.Fatalf("agent handshake succeeded, want HTTP %d", wantStatus)
	}
	if resp == nil {
		t.Fatalf("agent handshake failed without HTTP response: %v", err)
	}
	defer resp.Body.Close()
	body, _ := io.ReadAll(io.LimitReader(resp.Body, 4096))
	if resp.StatusCode != wantStatus {
		t.Fatalf("agent handshake status = %d body = %s, want %d", resp.StatusCode, body, wantStatus)
	}
	if wantCode != "" && !strings.Contains(string(body), wantCode) {
		t.Fatalf("agent handshake body = %s, want code %q", body, wantCode)
	}
}

func expectAgentClosed(t *testing.T, conn *websocket.Conn, what string) {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(3 * time.Second))
	if _, _, err := conn.ReadMessage(); err == nil {
		t.Fatalf("%s: agent connection is still open", what)
	}
}

func TestHostAgentTokenIdentityIsolation(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	hostA, tokenA := postHostWithTokenForProject(t, ts, owner, "proj_default", "agent-a")
	hostB, tokenB := postHostWithTokenForProject(t, ts, owner, "proj_b", "agent-b")
	wsURL := startAgentWS(t, ts)

	// A project B token claiming project A's host name still binds to project B's host.
	connB, welcomeB := dialHostAgent(t, wsURL, tokenB, "agent-a", "region-b")
	if welcomeB.Name != "agent-b" {
		t.Fatalf("project b welcome name = %q, want agent-b", welcomeB.Name)
	}
	sendAgentFrame(t, connB, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{Hostname: "agent-a", CPUPct: 7.5}})
	waitHostState(t, pool, hostB, "up", 7.5)
	statusA, metricsA, seenA := queryHostState(t, pool, hostA)
	if statusA != "pending" || seenA || len(metricsA) != 0 {
		t.Errorf("project b write changed project a host: status=%q seen=%v metrics=%v", statusA, seenA, metricsA)
	}
	_ = connB.Close()

	// A project A token claiming project B's host name still binds to project A's host.
	connA, welcomeA := dialHostAgent(t, wsURL, tokenA, "agent-b", "region-a")
	if welcomeA.Name != "agent-a" {
		t.Fatalf("project a welcome name = %q, want agent-a", welcomeA.Name)
	}
	sendAgentFrame(t, connA, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{Hostname: "agent-b", CPUPct: 12.5}})
	waitHostState(t, pool, hostA, "up", 12.5)
	statusB, metricsB, seenB := queryHostState(t, pool, hostB)
	if statusB != "up" || !seenB || metricsB["cpuPct"] != 7.5 {
		t.Errorf("project a write changed project b host: status=%q seen=%v metrics=%v", statusB, seenB, metricsB)
	}

	var count int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM hosts`).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 2 {
		t.Errorf("host count = %d, want 2", count)
	}

	expectAgentDialStatus(t, wsURL, strings.Repeat("x", 32), http.StatusUnauthorized, "unauthorized")
	expectAgentDialStatus(t, wsURL, "cht_unknown-token", http.StatusUnauthorized, "unauthorized")
}

func TestHostAgentTokenRotationAndDelete(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	hostA, tokenA := postHostWithTokenForProject(t, ts, owner, "proj_default", "rotate-a")
	hostB, tokenB := postHostWithTokenForProject(t, ts, owner, "proj_b", "rotate-b")
	wsURL := startAgentWS(t, ts)

	connA, _ := dialHostAgent(t, wsURL, tokenA, "rotate-a", "east")
	sendAgentFrame(t, connA, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{CPUPct: 11}})
	waitHostState(t, pool, hostA, "up", 11)

	w, body := ts.do(http.MethodPost, "/api/v1/hosts/"+hostA+"/rotate-token", "", hostsMutationHeaders(owner, "proj_default"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("rotate token: status = %d body = %s", w.Code, w.Body.String())
	}
	rotatedToken, _ := body["token"].(string)
	if rotatedToken == "" || rotatedToken == tokenA {
		t.Fatalf("rotated token = %q, old token = %q", rotatedToken, tokenA)
	}
	expectAgentClosed(t, connA, "rotate token")
	expectAgentDialStatus(t, wsURL, tokenA, http.StatusUnauthorized, "unauthorized")

	connRot, welcome := dialHostAgent(t, wsURL, rotatedToken, "rotate-a", "east")
	if welcome.Name != "rotate-a" {
		t.Fatalf("welcome after rotation = %q, want rotate-a", welcome.Name)
	}
	sendAgentFrame(t, connRot, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{CPUPct: 22}})
	waitHostState(t, pool, hostA, "up", 22)

	// Simulate a rotation in another server process without closing this socket.
	otherToken := strings.Repeat("ab", 32)
	otherHash := sha256.Sum256([]byte(otherToken))
	if _, err := pool.Exec(t.Context(), `
		UPDATE hosts SET token_hash = $1, token_prefix = $2, updated_at = now() WHERE id = $3`,
		otherHash[:], "cht_"+otherToken[:8], hostA); err != nil {
		t.Fatalf("rotate token out of process: %v", err)
	}
	sendAgentFrame(t, connRot, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{CPUPct: 99}})
	expectAgentClosed(t, connRot, "cross-process rotation")
	statusA, metricsA, _ := queryHostState(t, pool, hostA)
	if statusA != "up" || metricsA["cpuPct"] != 22.0 {
		t.Errorf("rejected write changed host: status=%q metrics=%v", statusA, metricsA)
	}
	connOther, welcomeOther := dialHostAgent(t, wsURL, otherToken, "rotate-a", "east")
	if welcomeOther.Name != "rotate-a" {
		t.Fatalf("welcome with out-of-process token = %q, want rotate-a", welcomeOther.Name)
	}
	_ = connOther.Close()

	// Delete closes an open session and revokes its token.
	connB, _ := dialHostAgent(t, wsURL, tokenB, "rotate-b", "west")
	sendAgentFrame(t, connB, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{CPUPct: 33}})
	waitHostState(t, pool, hostB, "up", 33)
	w, _ = ts.do(http.MethodDelete, "/api/v1/hosts/"+hostB, "", hostsMutationHeaders(owner, "proj_b"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("delete host: status = %d body = %s", w.Code, w.Body.String())
	}
	expectAgentClosed(t, connB, "delete host")
	expectAgentDialStatus(t, wsURL, tokenB, http.StatusUnauthorized, "unauthorized")
	var remaining int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM hosts WHERE id = $1`, hostB).Scan(&remaining); err != nil {
		t.Fatal(err)
	}
	if remaining != 0 {
		t.Errorf("deleted host rows = %d, want 0", remaining)
	}
}

func TestHostAgentModuleGate(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	hostA, _ := postHostWithTokenForProject(t, ts, owner, "proj_default", "gate-a")
	hostB, tokenB := postHostWithTokenForProject(t, ts, owner, "proj_b", "gate-b")
	wsURL := startAgentWS(t, ts)

	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = false WHERE project_id = 'proj_b' AND module = 'hosts'`); err != nil {
		t.Fatalf("disable project b hosts module: %v", err)
	}
	expectAgentDialStatus(t, wsURL, tokenB, http.StatusForbidden, "module_disabled")

	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_b' AND module = 'hosts'`); err != nil {
		t.Fatalf("enable project b hosts module: %v", err)
	}
	connB, _ := dialHostAgent(t, wsURL, tokenB, "gate-b", "west")
	sendAgentFrame(t, connB, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{CPUPct: 5}})
	waitHostState(t, pool, hostB, "up", 5)

	// Disable the module from another process while the session is open.
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = false WHERE project_id = 'proj_b' AND module = 'hosts'`); err != nil {
		t.Fatal(err)
	}
	sendAgentFrame(t, connB, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{CPUPct: 88}})
	expectAgentClosed(t, connB, "module disabled")
	statusB, metricsB, _ := queryHostState(t, pool, hostB)
	if statusB != "up" || metricsB["cpuPct"] != 5.0 {
		t.Errorf("write succeeded with module disabled: status=%q metrics=%v", statusB, metricsB)
	}

	// Missing module rows behave the same way at connect and on writes.
	if _, err := pool.Exec(t.Context(), `DELETE FROM project_module WHERE project_id = 'proj_b' AND module = 'hosts'`); err != nil {
		t.Fatal(err)
	}
	expectAgentDialStatus(t, wsURL, tokenB, http.StatusForbidden, "module_disabled")

	if _, err := pool.Exec(t.Context(), `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_b', 'hosts', true, '{}'::jsonb, 90)`); err != nil {
		t.Fatal(err)
	}
	connB2, _ := dialHostAgent(t, wsURL, tokenB, "gate-b", "west")
	sendAgentFrame(t, connB2, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{CPUPct: 6}})
	waitHostState(t, pool, hostB, "up", 6)
	if _, err := pool.Exec(t.Context(), `DELETE FROM project_module WHERE project_id = 'proj_b' AND module = 'hosts'`); err != nil {
		t.Fatal(err)
	}
	sendAgentFrame(t, connB2, proto.Frame{Type: "metrics", Metrics: &proto.HostSample{CPUPct: 77}})
	expectAgentClosed(t, connB2, "module row missing")
	statusB, metricsB, _ = queryHostState(t, pool, hostB)
	if statusB != "up" || metricsB["cpuPct"] != 6.0 {
		t.Errorf("write succeeded with module row missing: status=%q metrics=%v", statusB, metricsB)
	}

	statusA, _, _ := queryHostState(t, pool, hostA)
	if statusA != "pending" {
		t.Errorf("project a host changed by project b module gate: status=%q", statusA)
	}
}

func waitHostStatus(t *testing.T, pool *pgxpool.Pool, hostID, wantStatus string) {
	t.Helper()
	waitHostStatusFor(t, pool, hostID, wantStatus, 5*time.Second)
}

func waitHostStatusFor(t *testing.T, pool *pgxpool.Pool, hostID, wantStatus string, within time.Duration) {
	t.Helper()
	deadline := time.Now().Add(within)
	var status string
	for {
		err := pool.QueryRow(t.Context(), `SELECT status FROM hosts WHERE id = $1`, hostID).Scan(&status)
		if err == nil && status == wantStatus {
			return
		}
		if time.Now().After(deadline) {
			t.Fatalf("host %s status=%q err=%v, want %q", hostID, status, err, wantStatus)
		}
		time.Sleep(25 * time.Millisecond)
	}
}

func readAgentFrame(t *testing.T, conn *websocket.Conn, within time.Duration) proto.Frame {
	t.Helper()
	_ = conn.SetReadDeadline(time.Now().Add(within))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read agent frame: %v", err)
	}
	f, err := proto.Decode(raw)
	if err != nil {
		t.Fatalf("decode agent frame: %v", err)
	}
	return f
}

func TestHostAgentHeartbeatFactsAndReply(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	hostID, token := postHostWithTokenForProject(t, ts, owner, "proj_default", "facts-node")
	wsURL := startAgentWS(t, ts)

	conn, welcome := dialHostAgent(t, wsURL, token, "ignored", "east")
	if welcome.Name != "facts-node" {
		t.Fatalf("welcome name = %q, want facts-node", welcome.Name)
	}

	// A checks-only-style heartbeat sets activity without metrics and gets a reply.
	sendAgentFrame(t, conn, proto.Frame{Type: "heartbeat"})
	if reply := readAgentFrame(t, conn, 3*time.Second); reply.Type != "heartbeat" {
		t.Fatalf("heartbeat reply type = %q, want heartbeat", reply.Type)
	}
	waitHostStatus(t, pool, hostID, "up")
	status, metrics, seen := queryHostState(t, pool, hostID)
	if status != "up" || !seen || len(metrics) != 0 {
		t.Fatalf("after heartbeat: status=%q seen=%v metrics=%v", status, seen, metrics)
	}

	sample := proto.HostSample{
		TimestampMS:   time.Now().UnixMilli(),
		Hostname:      "facts-host.example",
		OS:            "linux",
		Arch:          "amd64",
		Kernel:        "6.1.0-test",
		Cores:         8,
		MemoryBytes:   16 << 30,
		UptimeSeconds: 12345,
		AgentVersion:  "1.2.3-test",
		CPUPct:        42.5,
	}
	sendAgentFrame(t, conn, proto.Frame{Type: "metrics", Metrics: &sample})
	waitHostState(t, pool, hostID, "up", 42.5)

	w, body := ts.do(http.MethodGet, "/api/v1/hosts/"+hostID, "", tenancyProjectHeader("proj_default"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("get host: status = %d body = %s", w.Code, w.Body.String())
	}
	hostBody, _ := body["host"].(map[string]any)
	if _, ok := body["containers"].([]any); !ok {
		t.Errorf("host detail containers = %#v, want array", body["containers"])
	}
	if _, ok := body["series"].(map[string]any); !ok {
		t.Errorf("host detail series = %#v, want object", body["series"])
	}
	for _, field := range []struct {
		key  string
		want any
	}{
		{"hostname", "facts-host.example"},
		{"os", "linux"},
		{"arch", "amd64"},
		{"kernel", "6.1.0-test"},
		{"cores", float64(8)},
		{"memoryBytes", float64(16 << 30)},
		{"uptimeSeconds", float64(12345)},
		{"agentVersion", "1.2.3-test"},
		{"status", "up"},
	} {
		if hostBody[field.key] != field.want {
			t.Errorf("host %s = %#v, want %#v", field.key, hostBody[field.key], field.want)
		}
	}

	// A heartbeat after metrics must not clear or fail the stored metrics.
	sendAgentFrame(t, conn, proto.Frame{Type: "heartbeat"})
	if reply := readAgentFrame(t, conn, 3*time.Second); reply.Type != "heartbeat" {
		t.Fatalf("second heartbeat reply type = %q, want heartbeat", reply.Type)
	}
	_, metrics, _ = queryHostState(t, pool, hostID)
	if metrics["cpuPct"] != 42.5 {
		t.Errorf("heartbeat changed latest metrics: %v", metrics)
	}
}

func TestHostAgentSilentSweepAndRecovery(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	hostID, token := postHostWithTokenForProject(t, ts, owner, "proj_default", "silent-node")
	wsURL := startAgentWS(t, ts)

	conn, _ := dialHostAgent(t, wsURL, token, "silent-node", "east")
	sendAgentFrame(t, conn, proto.Frame{Type: "heartbeat"})
	if reply := readAgentFrame(t, conn, 3*time.Second); reply.Type != "heartbeat" {
		t.Fatalf("heartbeat reply type = %q, want heartbeat", reply.Type)
	}
	waitHostStatus(t, pool, hostID, "up")
	_ = conn.Close()

	// Age the heartbeat beyond 3 intervals (10 s each), then run the sweep.
	if _, err := pool.Exec(t.Context(), `UPDATE hosts SET last_seen_at = now() - interval '61 seconds' WHERE id = $1`, hostID); err != nil {
		t.Fatal(err)
	}
	changed, err := store.New(pool).MarkSilentHostsDown(t.Context())
	if err != nil {
		t.Fatalf("mark silent hosts down: %v", err)
	}
	if changed < 1 {
		t.Fatalf("sweep changed %d hosts, want at least 1", changed)
	}
	status, _, _ := queryHostState(t, pool, hostID)
	if status != "down" {
		t.Fatalf("silent host status = %q, want down", status)
	}

	// A reconnect and heartbeat recover the host.
	conn2, _ := dialHostAgent(t, wsURL, token, "silent-node", "east")
	sendAgentFrame(t, conn2, proto.Frame{Type: "heartbeat"})
	if reply := readAgentFrame(t, conn2, 3*time.Second); reply.Type != "heartbeat" {
		t.Fatalf("recovery heartbeat reply type = %q, want heartbeat", reply.Type)
	}
	waitHostStatus(t, pool, hostID, "up")
}

func TestHostAgentIdleSessionStaysConnectedPastDeadline(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	hostID, token := postHostWithTokenForProject(t, ts, owner, "proj_default", "idle-node")

	var connects atomic.Int32
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == proto.ConnectPath {
			connects.Add(1)
		}
		ts.engine.ServeHTTP(w, r)
	}))
	defer srv.Close()

	ctx, cancel := context.WithCancel(t.Context())
	defer cancel()
	done := make(chan error, 1)
	go func() {
		done <- agent.Run(ctx, agent.Config{
			Server:     srv.URL,
			Token:      token,
			Name:       "idle-node",
			Region:     "east",
			Interval:   time.Second,
			ChecksOnly: true,
			Version:    "test",
		}, slog.New(slog.NewTextHandler(io.Discard, nil)))
	}()

	// Wait until the first heartbeat has been accepted (generous startup budget
	// for loaded -race/CI hosts; the idle deadline assertion below is unchanged).
	started := time.Now()
	waitHostStatusFor(t, pool, hostID, "up", 40*time.Second)
	// Stay connected past the 45-second read deadline the client and server use.
	if remaining := 48*time.Second - time.Since(started); remaining > 0 {
		select {
		case err := <-done:
			t.Fatalf("agent stopped before the idle deadline elapsed: %v", err)
		case <-time.After(remaining):
		}
	}
	if got := connects.Load(); got != 1 {
		t.Errorf("agent connected %d times in 48s, want 1 (no reconnect)", got)
	}
	status, _, seen := queryHostState(t, pool, hostID)
	if status != "up" || !seen {
		t.Errorf("idle host status=%q seen=%v, want up and seen", status, seen)
	}
	cancel()
	select {
	case err := <-done:
		if err != nil {
			t.Errorf("agent Run returned error after cancel: %v", err)
		}
	case <-time.After(5 * time.Second):
		t.Fatal("agent Run did not stop after cancel")
	}
}

func heatmapRow(t *testing.T, body map[string]any) map[string]any {
	t.Helper()
	rows, ok := body["rows"].([]any)
	if !ok || len(rows) != 1 {
		t.Fatalf("heatmap rows = %#v, want one row", body["rows"])
	}
	row, ok := rows[0].(map[string]any)
	if !ok {
		t.Fatalf("heatmap row = %#v, want object", rows[0])
	}
	return row
}

func TestHostsManagementHonestSurface(t *testing.T) {
	pool, _, ts, owner := newHostsIsolationServer(t)
	mutation := hostsMutationHeaders(owner, "proj_default")

	w, body := ts.do(http.MethodPost, "/api/v1/hosts", `{"name":"surface-host"}`, mutation, owner)
	if w.Code != http.StatusCreated {
		t.Fatalf("create host: status = %d body = %s", w.Code, w.Body.String())
	}
	token, _ := body["token"].(string)
	if token == "" {
		t.Fatalf("create host response has no token: %#v", body)
	}
	wantCommand := "CROWSNEST_SERVER=https://watch.example.test CROWSNEST_AGENT_TOKEN=" + token + " crowsnest agent"
	if body["installCommand"] != wantCommand {
		t.Errorf("installCommand = %#v, want %q", body["installCommand"], wantCommand)
	}
	if _, exists := body["dockerCommand"]; exists {
		t.Errorf("create host response still exposes dockerCommand: %#v", body["dockerCommand"])
	}
	host, _ := body["host"].(map[string]any)
	hostID, _ := host["id"].(string)
	if hostID == "" {
		t.Fatalf("create host response lacks host id: %#v", body)
	}

	w, body = ts.do(http.MethodPost, "/api/v1/hosts/default-alerts", "", mutation, owner)
	if w.Code != http.StatusOK || body["created"] != float64(len(defaultHostAlertRules)) {
		t.Errorf("default alerts: status = %d body = %s, want 200 created=%d", w.Code, w.Body.String(), len(defaultHostAlertRules))
	}

	w, body = ts.do(http.MethodGet, "/api/v1/hosts/heatmap?metric=cpu", "", tenancyProjectHeader("proj_default"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("heatmap before metrics: status = %d body = %s", w.Code, w.Body.String())
	}
	row := heatmapRow(t, body)
	values, ok := row["values"].([]any)
	if !ok || len(values) != 72 {
		t.Fatalf("heatmap values = %#v, want 72 buckets", row["values"])
	}
	for i, v := range values {
		if v != nil {
			t.Fatalf("heatmap before metrics invented value at bucket %d: %v", i, v)
		}
	}
	if row["now"] != nil {
		t.Errorf("heatmap now before metrics = %#v, want null", row["now"])
	}

	if _, err := pool.Exec(t.Context(), `
		UPDATE hosts SET status = 'up',
			latest_metrics = '{"cpuPct":42.5,"memPct":33.5,"cpuIOWaitPct":4.25}'::jsonb
		WHERE id = $1`, hostID); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		metric string
		want   float64
	}{
		{"cpu", 42.5},
		{"mem", 33.5},
		{"io", 4.25},
	} {
		w, body = ts.do(http.MethodGet, "/api/v1/hosts/heatmap?metric="+tc.metric, "", tenancyProjectHeader("proj_default"), owner)
		if w.Code != http.StatusOK {
			t.Fatalf("heatmap %s: status = %d body = %s", tc.metric, w.Code, w.Body.String())
		}
		if body["metric"] != tc.metric {
			t.Errorf("heatmap metric = %#v, want %q", body["metric"], tc.metric)
		}
		row = heatmapRow(t, body)
		values, _ = row["values"].([]any)
		if len(values) != 72 {
			t.Fatalf("heatmap %s values len = %d, want 72", tc.metric, len(values))
		}
		for i := 0; i < len(values)-1; i++ {
			if values[i] != nil {
				t.Errorf("heatmap %s invented bucket %d = %v, want null", tc.metric, i, values[i])
			}
		}
		if values[len(values)-1] != tc.want {
			t.Errorf("heatmap %s last bucket = %v, want %v", tc.metric, values[len(values)-1], tc.want)
		}
		if row["now"] != tc.want {
			t.Errorf("heatmap %s now = %v, want %v", tc.metric, row["now"], tc.want)
		}
	}

	if _, err := pool.Exec(t.Context(), `UPDATE hosts SET latest_metrics = '{}'::jsonb WHERE id = $1`, hostID); err != nil {
		t.Fatal(err)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/hosts/heatmap?metric=cpu", "", tenancyProjectHeader("proj_default"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("heatmap after clearing metrics: status = %d body = %s", w.Code, w.Body.String())
	}
	row = heatmapRow(t, body)
	for i, v := range row["values"].([]any) {
		if v != nil {
			t.Errorf("heatmap invented value at bucket %d after clearing metrics: %v", i, v)
		}
	}
	if row["now"] != nil {
		t.Errorf("heatmap now after clearing metrics = %#v, want null", row["now"])
	}

	w, body = ts.do(http.MethodPost, "/api/v1/hosts/"+hostID+"/rotate-token", "", mutation, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("rotate token: status = %d body = %s", w.Code, w.Body.String())
	}
	rotated, _ := body["token"].(string)
	wantRotated := "CROWSNEST_SERVER=https://watch.example.test CROWSNEST_AGENT_TOKEN=" + rotated + " crowsnest agent"
	if body["installCommand"] != wantRotated {
		t.Errorf("rotated installCommand = %#v, want %q", body["installCommand"], wantRotated)
	}
	if _, exists := body["dockerCommand"]; exists {
		t.Errorf("rotate response still exposes dockerCommand: %#v", body["dockerCommand"])
	}
}

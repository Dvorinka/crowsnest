package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func newTenancyIsolationServer(t *testing.T) (*pgxpool.Pool, *store.Store, testServer, []*http.Cookie) {
	t.Helper()
	loginLimiter.reset()
	pool := testdb.New(t)
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module IN ('domains', 'uptime', 'status_pages', 'metrics')`); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st})}
	cookies := setupOwner(t, ts)
	var ownerID string
	if err := pool.QueryRow(t.Context(), `SELECT id FROM users WHERE email = 'owner@example.com'`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_b', 'Workspace B', 'workspace-b');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_b', 'ws_b', 'Project B', 'project-b');
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		SELECT 'proj_b', module, true, '{}'::jsonb, 90
		FROM (VALUES ('domains'), ('uptime'), ('status_pages'), ('metrics')) AS m(module);
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id) VALUES
			('dom_a', 'a.example', 'a.example', 'a.example', 'token-a', 'proj_default'),
			('dom_b', 'b.example', 'b.example', 'b.example', 'token-b', 'proj_b');
		INSERT INTO monitors (id, name, type, target, interval_seconds, timeout_seconds, project_id) VALUES
			('mon_a', 'Monitor A', 'http', 'https://a.example', 60, 5, 'proj_default'),
			('mon_b', 'Monitor B', 'http', 'https://b.example', 60, 5, 'proj_b');
		INSERT INTO incidents (id, monitor_id, title, state, project_id) VALUES
			('inc_a', 'mon_a', 'Incident A', 'open', 'proj_default'),
			('inc_b', 'mon_b', 'Incident B', 'open', 'proj_b')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_b', $1, 'owner')`, ownerID); err != nil {
		t.Fatal(err)
	}
	return pool, st, ts, cookies
}

func tenancyCSRF(cookies []*http.Cookie) map[string]string {
	return map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}
}

func tenancyProjectHeader(project string) map[string]string {
	headers := map[string]string{}
	if project != "" {
		headers["X-Crowsnest-Project"] = project
	}
	return headers
}

func assertTenancyIDs(t *testing.T, body map[string]any, key, want string) {
	t.Helper()
	items, ok := body[key].([]any)
	if !ok || len(items) != 1 {
		t.Fatalf("%s = %#v, want one item", key, body[key])
	}
	item, ok := items[0].(map[string]any)
	if !ok {
		t.Fatalf("%s item = %#v, want an object", key, items[0])
	}
	id := item["id"]
	if domain, ok := item["domain"].(map[string]any); ok {
		id = domain["id"]
	}
	if id != want {
		t.Fatalf("%s item = %#v, want id %s", key, items[0], want)
	}
}

func TestProjectRoutesAreIsolatedAcrossWorkspaces(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	for _, tc := range []struct {
		name    string
		path    string
		project string
		key     string
		want    string
	}{
		{"default domains", "/api/v1/domains", "", "domains", "dom_a"},
		{"default monitors", "/api/v1/monitors", "", "monitors", "mon_a"},
		{"header domains", "/api/v1/domains", "proj_b", "domains", "dom_b"},
		{"header monitors", "/api/v1/monitors", "proj_b", "monitors", "mon_b"},
		{"query domains", "/api/v1/domains?project=proj_b", "", "domains", "dom_b"},
		{"header wins over query", "/api/v1/domains?project=proj_b", "proj_default", "domains", "dom_a"},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, body := ts.do(http.MethodGet, tc.path, "", tenancyProjectHeader(tc.project), cookies)
			if w.Code != http.StatusOK {
				t.Fatalf("status = %d body = %s", w.Code, w.Body.String())
			}
			assertTenancyIDs(t, body, tc.key, tc.want)
		})
	}

	for _, tc := range []struct {
		method  string
		path    string
		project string
		body    string
	}{
		{http.MethodGet, "/api/v1/domains/b.example", "proj_default", ""},
		{http.MethodGet, "/api/v1/monitors/mon_b", "proj_default", ""},
		{http.MethodGet, "/api/v1/incidents/inc_b", "proj_default", ""},
		{http.MethodGet, "/api/v1/domains/a.example", "proj_b", ""},
		{http.MethodGet, "/api/v1/monitors/mon_a", "proj_b", ""},
		{http.MethodGet, "/api/v1/incidents/inc_a", "proj_b", ""},
		{http.MethodPatch, "/api/v1/domains/b.example", "proj_default", `{"tags":["cross-project"]}`},
		{http.MethodPatch, "/api/v1/monitors/mon_b", "proj_default", `{"name":"cross-project"}`},
		{http.MethodPost, "/api/v1/monitors/mon_b/pause", "proj_default", ""},
		{http.MethodPost, "/api/v1/incidents/inc_b/events", "proj_default", `{"text":"cross-project"}`},
	} {
		headers := tenancyProjectHeader(tc.project)
		if tc.method != http.MethodGet {
			headers["X-Crowsnest-CSRF"] = cookieNamed(cookies, csrfCookieName).Value
		}
		w, _ := ts.do(tc.method, tc.path, tc.body, headers, cookies)
		if w.Code != http.StatusNotFound {
			t.Errorf("%s %s with %s: status = %d, want 404; body = %s", tc.method, tc.path, tc.project, w.Code, w.Body.String())
		}
	}

	var name string
	var paused bool
	var events int
	if err := pool.QueryRow(t.Context(), `SELECT name, paused_at IS NOT NULL FROM monitors WHERE id = 'mon_b'`).Scan(&name, &paused); err != nil {
		t.Fatal(err)
	}
	if name != "Monitor B" || paused {
		t.Errorf("workspace B monitor was mutated: name=%q paused=%v", name, paused)
	}
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM incident_events WHERE incident_id = 'inc_b'`).Scan(&events); err != nil {
		t.Fatal(err)
	}
	if events != 0 {
		t.Errorf("workspace B incident received %d cross-project events", events)
	}
	var domainTags string
	if err := pool.QueryRow(t.Context(), `SELECT tags::text FROM domains WHERE id = 'dom_b'`).Scan(&domainTags); err != nil {
		t.Fatal(err)
	}
	if domainTags != "{}" {
		t.Errorf("workspace B domain tags = %s, want unchanged", domainTags)
	}
}

func TestProjectSelectionAndAPIKeyScope(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	csrf := tenancyCSRF(cookies)

	lastProject := func(t *testing.T) string {
		t.Helper()
		var lastProject string
		if err := pool.QueryRow(t.Context(), `SELECT last_project_id FROM users WHERE email = 'owner@example.com'`).Scan(&lastProject); err != nil {
			t.Fatal(err)
		}
		return lastProject
	}

	// The deliberate selection path: the switcher endpoint persists the choice.
	w, body := ts.do(http.MethodGet, "/api/v1/workspaces?project=proj_b", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("switch to proj_b: %d %s", w.Code, w.Body.String())
	}
	if got := lastProject(t); got != "proj_b" {
		t.Fatalf("last project after switch = %q, want proj_b", got)
	}

	// A data read naming another project is a fan-out read and must not move it.
	w, body = ts.do(http.MethodGet, "/api/v1/domains?project=proj_default", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("fan-out read proj_default: %d %s", w.Code, w.Body.String())
	}
	assertTenancyIDs(t, body, "domains", "dom_a")
	if got := lastProject(t); got != "proj_b" {
		t.Fatalf("last project after fan-out read = %q, want proj_b (unchanged)", got)
	}

	// The default follows the deliberate selection, not the last fan-out.
	w, body = ts.do(http.MethodGet, "/api/v1/domains", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("read default: %d %s", w.Code, w.Body.String())
	}
	assertTenancyIDs(t, body, "domains", "dom_b")

	// Switch back and confirm a fan-out read of proj_b leaves proj_default selected.
	w, _ = ts.do(http.MethodGet, "/api/v1/workspaces?project=proj_default", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("switch to proj_default: %d %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/domains?project=proj_b", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("fan-out read proj_b: %d %s", w.Code, w.Body.String())
	}
	assertTenancyIDs(t, body, "domains", "dom_b")
	if got := lastProject(t); got != "proj_default" {
		t.Fatalf("last project after proj_b fan-out = %q, want proj_default (unchanged)", got)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/domains", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("read default after fan-out: %d %s", w.Code, w.Body.String())
	}
	assertTenancyIDs(t, body, "domains", "dom_a")

	createKey := func(project, requested string) (string, string) {
		t.Helper()
		headers := tenancyProjectHeader(project)
		for k, v := range csrf {
			headers[k] = v
		}
		payload := fmt.Sprintf(`{"name":%q,"scopes":["domains:read","domains:write","monitors:read","monitors:write","keys:read","keys:write"],"projectId":%q}`, project+" key", requested)
		w, response := ts.do(http.MethodPost, "/api/v1/api-keys", payload, headers, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create %s key: %d %s", project, w.Code, w.Body.String())
		}
		return response["token"].(string), response["key"].(map[string]any)["id"].(string)
	}
	tokenA, _ := createKey("proj_default", "proj_default")
	tokenB, keyB := createKey("proj_b", "proj_b")

	for _, tc := range []struct {
		name    string
		token   string
		project string
		path    string
		want    int
		id      string
	}{
		{"key A reads A", tokenA, "", "/api/v1/domains", http.StatusOK, "dom_a"},
		{"key A cannot select B", tokenA, "proj_b", "/api/v1/domains", http.StatusNotFound, ""},
		{"key A cannot read B", tokenA, "", "/api/v1/domains/b.example", http.StatusNotFound, ""},
		{"key B reads B", tokenB, "", "/api/v1/domains", http.StatusOK, "dom_b"},
		{"key B cannot read A", tokenB, "", "/api/v1/domains/a.example", http.StatusNotFound, ""},
	} {
		t.Run(tc.name, func(t *testing.T) {
			headers := tenancyProjectHeader(tc.project)
			headers["Authorization"] = "Bearer " + tc.token
			w, response := ts.do(http.MethodGet, tc.path, "", headers, nil)
			if w.Code != tc.want {
				t.Fatalf("status = %d, want %d; body = %s", w.Code, tc.want, w.Body.String())
			}
			if tc.want == http.StatusOK {
				assertTenancyIDs(t, response, "domains", tc.id)
			}
		})
	}

	headers := tenancyProjectHeader("proj_default")
	for k, v := range csrf {
		headers[k] = v
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"cross","scopes":["domains:read"],"projectId":"proj_b"}`, headers, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("cross-workspace key creation status = %d, want 400", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/api-keys/"+keyB, "", headers, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("revoke B key from A workspace = %d, want 404", w.Code)
	}
	headers = tenancyProjectHeader("proj_b")
	for k, v := range csrf {
		headers[k] = v
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/api-keys/"+keyB, "", headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("revoke B key from B workspace = %d, want 200", w.Code)
	}
}

func createTenancyUser(t *testing.T, pool *pgxpool.Pool, st *store.Store, ts testServer, email, role string) []*http.Cookie {
	t.Helper()
	hash, err := hashPassword("correct horse battery")
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateUser(t.Context(), email, email, hash, role); err != nil {
		t.Fatal(err)
	}
	w, _ := ts.do(http.MethodPost, "/api/v1/auth/login", fmt.Sprintf(`{"email":%q,"password":"correct horse battery"}`, email), nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("login %s: %d %s", email, w.Code, w.Body.String())
	}
	return w.Result().Cookies()
}

func TestWorkspaceRolesProtectProjectWrites(t *testing.T) {
	pool, st, ts, ownerCookies := newTenancyIsolationServer(t)
	viewerCookies := createTenancyUser(t, pool, st, ts, "viewer@example.com", "viewer")
	memberCookies := createTenancyUser(t, pool, st, ts, "member@example.com", "viewer")
	if _, err := pool.Exec(t.Context(), `UPDATE workspace_member SET role = 'member' WHERE user_id = (SELECT id FROM users WHERE email = 'member@example.com')`); err != nil {
		t.Fatal(err)
	}

	w, _ := ts.do(http.MethodPost, "/api/v1/domains", `{"input":"viewer.example"}`, tenancyCSRF(viewerCookies), viewerCookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer write status = %d, want 403", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/domains", `{"input":"member.example"}`, tenancyCSRF(memberCookies), memberCookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("member write status = %d, want 201: %s", w.Code, w.Body.String())
	}

	if _, err := pool.Exec(t.Context(), `INSERT INTO subdomains (id, domain_id, subdomain, source, project_id) VALUES ('sub_a', 'dom_a', 'www.a.example', 'dns', 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		method string
		path   string
	}{
		{http.MethodPost, "/api/v1/domains/a.example/subdomains/discover"},
		{http.MethodDelete, "/api/v1/domains/a.example/subdomains/www.a.example"},
	} {
		w, _ = ts.do(tc.method, tc.path, "", tenancyCSRF(viewerCookies), viewerCookies)
		if w.Code != http.StatusForbidden {
			t.Errorf("viewer %s %s status = %d, want 403", tc.method, tc.path, w.Code)
		}
	}
	var subdomainCount int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM subdomains WHERE id = 'sub_a'`).Scan(&subdomainCount); err != nil {
		t.Fatal(err)
	}
	if subdomainCount != 1 {
		t.Fatalf("viewer deleted subdomain; count = %d, want 1", subdomainCount)
	}

	ownerID := ""
	if err := pool.QueryRow(t.Context(), `SELECT id FROM users WHERE email = 'owner@example.com'`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE workspace_member SET role = 'viewer' WHERE workspace_id = 'ws_b' AND user_id = $1`, ownerID); err != nil {
		t.Fatal(err)
	}
	headers := tenancyProjectHeader("proj_b")
	headers["X-Crowsnest-CSRF"] = cookieNamed(ownerCookies, csrfCookieName).Value
	w, _ = ts.do(http.MethodPatch, "/api/v1/monitors/mon_b", `{"name":"not allowed"}`, headers, ownerCookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("global owner with viewer workspace role write status = %d, want 403", w.Code)
	}
	var name string
	if err := pool.QueryRow(t.Context(), `SELECT name FROM monitors WHERE id = 'mon_b'`).Scan(&name); err != nil {
		t.Fatal(err)
	}
	if name != "Monitor B" {
		t.Fatalf("forbidden write changed monitor name to %q", name)
	}
}

func createTenancyKeyForTest(t *testing.T, ts testServer, cookies []*http.Cookie, project string, scopes ...string) string {
	t.Helper()
	rawScopes, err := json.Marshal(scopes)
	if err != nil {
		t.Fatal(err)
	}
	headers := tenancyProjectHeader(project)
	headers["X-Crowsnest-CSRF"] = cookieNamed(cookies, csrfCookieName).Value
	payload := fmt.Sprintf(`{"name":"test key","scopes":%s,"projectId":%q}`, rawScopes, project)
	w, response := ts.do(http.MethodPost, "/api/v1/api-keys", payload, headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key for %s: %d %s", project, w.Code, w.Body.String())
	}
	token, ok := response["token"].(string)
	if !ok || token == "" {
		t.Fatalf("key response lacks token: %#v", response)
	}
	return token
}

func TestPublicRoutesUseResourceProject(t *testing.T) {
	pool, _, ts, _ := newTenancyIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `
		UPDATE monitors SET status = 'down' WHERE id = 'mon_b';
		INSERT INTO status_pages (id, slug, title, groups, project_id) VALUES
			('stp_a', 'status-a', 'Status A', '[{"name":"Core","monitorIds":["mon_a"]}]'::jsonb, 'proj_default'),
			('stp_b', 'status-b', 'Status B', '[{"name":"Core","monitorIds":["mon_b"]}]'::jsonb, 'proj_b');
		INSERT INTO check_rollups (monitor_id, day, total, up, down, project_id) VALUES
			('mon_a', CURRENT_DATE, 1, 1, 0, 'proj_default'),
			('mon_b', CURRENT_DATE, 1, 0, 1, 'proj_b')`); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		slug          string
		monitorID     string
		wantMonitor   string
		otherMonitor  string
		wantIncident  string
		otherIncident string
		wantPercent   string
		wantBadge     string
	}{
		{"status-a", "mon_a", "Monitor A", "Monitor B", "Incident A", "Incident B", "100%", "operational"},
		{"status-b", "mon_b", "Monitor B", "Monitor A", "Incident B", "Incident A", "0%", "outage"},
	} {
		t.Run(tc.slug, func(t *testing.T) {
			w, _ := ts.do(http.MethodGet, "/api/v1/public/status/"+tc.slug, "", nil, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("public status: %d %s", w.Code, w.Body.String())
			}
			body := w.Body.String()
			for _, want := range []string{tc.wantMonitor, tc.wantIncident} {
				if !strings.Contains(body, want) {
					t.Errorf("public status missing %q: %s", want, body)
				}
			}
			for _, unwanted := range []string{tc.otherMonitor, tc.otherIncident} {
				if strings.Contains(body, unwanted) {
					t.Errorf("public status contains cross-project %q: %s", unwanted, body)
				}
			}
			w, _ = ts.do(http.MethodGet, "/api/v1/public/badge/monitor/"+tc.monitorID, "", nil, nil)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.wantPercent) {
				t.Errorf("monitor badge = %d %s, want percent %s", w.Code, w.Body.String(), tc.wantPercent)
			}
			w, _ = ts.do(http.MethodGet, "/api/v1/public/badge/status/"+tc.slug, "", nil, nil)
			if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), tc.wantBadge) {
				t.Errorf("status badge = %d %s, want %s", w.Code, w.Body.String(), tc.wantBadge)
			}
		})
	}
}

func TestPushHeartbeatUsesTokenProject(t *testing.T) {
	pool, _, ts, _ := newTenancyIsolationServer(t)
	tokenA := "push-token-a-1234567890"
	tokenB := "push-token-b-1234567890"
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO monitors (id, name, type, target, config, status, interval_seconds, timeout_seconds, project_id) VALUES
			('mon_push_a', 'Push A', 'push', '', $1, 'down', 60, 5, 'proj_default'),
			('mon_push_b', 'Push B', 'push', '', $2, 'down', 60, 5, 'proj_b')`,
		fmt.Sprintf(`{"pushToken":%q}`, tokenA), fmt.Sprintf(`{"pushToken":%q}`, tokenB)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO incidents (id, monitor_id, title, state, project_id) VALUES
			('inc_push_a', 'mon_push_a', 'Push A down', 'open', 'proj_default'),
			('inc_push_b', 'mon_push_b', 'Push B down', 'open', 'proj_b')`); err != nil {
		t.Fatal(err)
	}
	w, _ := ts.do(http.MethodPost, "/api/v1/push/"+tokenB+"?ms=25", "", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("heartbeat: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/push/"+tokenB+"?ms=30", "", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("kuma push alias: %d %s", w.Code, w.Body.String())
	}
	for monitorID, want := range map[string]int{"mon_push_a": 0, "mon_push_b": 2} {
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM check_results WHERE monitor_id = $1`, monitorID).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != want {
			t.Errorf("%s check results = %d, want %d", monitorID, count, want)
		}
	}
	for monitorID, want := range map[string]string{"mon_push_a": "down", "mon_push_b": "up"} {
		var status string
		if err := pool.QueryRow(t.Context(), `SELECT status FROM monitors WHERE id = $1`, monitorID).Scan(&status); err != nil {
			t.Fatal(err)
		}
		if status != want {
			t.Errorf("%s status = %q, want %q", monitorID, status, want)
		}
	}
	for incidentID, want := range map[string]string{"inc_push_a": "open", "inc_push_b": "resolved"} {
		var state string
		if err := pool.QueryRow(t.Context(), `SELECT state FROM incidents WHERE id = $1`, incidentID).Scan(&state); err != nil {
			t.Fatal(err)
		}
		if state != want {
			t.Errorf("%s state = %q, want %q", incidentID, state, want)
		}
	}
}

func TestTokenRoutesUseAPIKeyProject(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `UPDATE monitors SET status = 'down' WHERE id = 'mon_b'`); err != nil {
		t.Fatal(err)
	}
	token := createTenancyKeyForTest(t, ts, cookies, "proj_b", "calendar:read", "metrics:read")
	w, _ := ts.do(http.MethodGet, "/api/v1/calendar.ics?token="+token, "", nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("calendar: %d %s", w.Code, w.Body.String())
	}
	body := w.Body.String()
	if !strings.Contains(body, "Incident B") || strings.Contains(body, "Incident A") {
		t.Errorf("calendar contains the wrong project's incidents: %s", body)
	}
	w, _ = ts.do(http.MethodGet, "/metrics", "", map[string]string{"Authorization": "Bearer " + token}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("metrics: %d %s", w.Code, w.Body.String())
	}
	body = w.Body.String()
	for _, want := range []string{"crowsnest_domains_tracked 1", "crowsnest_monitors_down 1", "crowsnest_users 1"} {
		if !strings.Contains(body, want) {
			t.Errorf("metrics missing %q: %s", want, body)
		}
	}
}

func TestWorkspaceWideAPIKeyScope(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_b_two', 'ws_b', 'Project B two', 'project-b-two');
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id) VALUES
			('dom_b_two', 'b-two.example', 'b-two.example', 'b-two.example', 'token-b-two', 'proj_b_two')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_b_two', 'domains', true, '{}'::jsonb, 90) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	headers := tenancyProjectHeader("proj_b")
	headers["X-Crowsnest-CSRF"] = cookieNamed(cookies, csrfCookieName).Value
	w, response := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"workspace key","scopes":["domains:read"],"projectId":null}`, headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create workspace key: %d %s", w.Code, w.Body.String())
	}
	key := response["key"].(map[string]any)
	if key["projectId"] != nil {
		t.Fatalf("workspace key projectId = %#v, want null", key["projectId"])
	}
	token := response["token"].(string)
	auth := map[string]string{"Authorization": "Bearer " + token}
	w, _ = ts.do(http.MethodGet, "/api/v1/domains/b-two.example?project=proj_b_two", "", auth, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("workspace key read sibling project: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/domains/a.example?project=proj_default", "", auth, nil)
	if w.Code != http.StatusNotFound {
		t.Fatalf("workspace key crossed workspace boundary: %d %s", w.Code, w.Body.String())
	}

	w, response = ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"defaulted key","scopes":["domains:read"]}`, headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create defaulted key: %d %s", w.Code, w.Body.String())
	}
	defaulted := response["key"].(map[string]any)
	if defaulted["projectId"] != "proj_b" {
		t.Fatalf("omitted projectId = %#v, want proj_b", defaulted["projectId"])
	}
	var storedProject string
	if err := pool.QueryRow(t.Context(), `SELECT project_id FROM api_keys WHERE id = $1`, defaulted["id"]).Scan(&storedProject); err != nil {
		t.Fatal(err)
	}
	if storedProject != "proj_b" {
		t.Fatalf("stored defaulted project = %q, want proj_b", storedProject)
	}

	w, _ = ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"bad project","scopes":["domains:read"],"projectId":42}`, headers, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("non-string projectId status = %d, want 400", w.Code)
	}
}

func TestProjectCRUDWithinSecondWorkspace(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	headers := tenancyProjectHeader("proj_b")
	headers["X-Crowsnest-CSRF"] = cookieNamed(cookies, csrfCookieName).Value

	w, body := ts.do(http.MethodPost, "/api/v1/domains", `{"input":"crud-b.example"}`, headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create domain in project B: %d %s", w.Code, w.Body.String())
	}
	domains := body["domains"].([]any)
	domainID := domains[0].(map[string]any)["id"].(string)
	w, _ = ts.do(http.MethodPatch, "/api/v1/domains/crud-b.example", `{"tags":["crud"]}`, headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("update domain in project B: %d %s", w.Code, w.Body.String())
	}

	w, _ = ts.do(http.MethodPost, "/api/v1/monitors", `{"name":"Bad cross","type":"http","target":"https://crud-b.example","domainName":"a.example","intervalSeconds":60,"timeoutSeconds":5}`, headers, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("cross-project parent monitor status = %d, want 400: %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodPost, "/api/v1/monitors", `{"name":"CRUD B","type":"http","target":"https://crud-b.example","domainName":"crud-b.example","intervalSeconds":60,"timeoutSeconds":5}`, headers, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create monitor in project B: %d %s", w.Code, w.Body.String())
	}
	monitorID := body["monitor"].(map[string]any)["id"].(string)
	w, _ = ts.do(http.MethodPatch, "/api/v1/monitors/"+monitorID, `{"name":"CRUD B updated"}`, headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("update monitor in project B: %d %s", w.Code, w.Body.String())
	}
	for _, action := range []string{"pause", "resume"} {
		w, _ = ts.do(http.MethodPost, "/api/v1/monitors/"+monitorID+"/"+action, "", headers, cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("%s monitor in project B: %d %s", action, w.Code, w.Body.String())
		}
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/monitors/"+monitorID, "", headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("delete monitor in project B: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/domains/crud-b.example", "", headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("archive domain in project B: %d %s", w.Code, w.Body.String())
	}

	var projectID string
	var archived bool
	if err := pool.QueryRow(t.Context(), `SELECT project_id, archived_at IS NOT NULL FROM domains WHERE id = $1`, domainID).Scan(&projectID, &archived); err != nil {
		t.Fatal(err)
	}
	if projectID != "proj_b" || !archived {
		t.Fatalf("domain scope/archive = %s/%v, want proj_b/true", projectID, archived)
	}
	var badMonitors int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM monitors WHERE name = 'Bad cross'`).Scan(&badMonitors); err != nil {
		t.Fatal(err)
	}
	if badMonitors != 0 {
		t.Fatalf("cross-project parent created %d monitors", badMonitors)
	}
}

func TestWorkspaceAndProjectTenancyIsolation(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	// Discover the workspaces: ws_b is inserted above, the other is the default from setup.
	var wsB string
	if err := pool.QueryRow(t.Context(), `SELECT id FROM workspace WHERE slug = 'workspace-b'`).Scan(&wsB); err != nil {
		t.Fatal(err)
	}
	var wsOther string
	if err := pool.QueryRow(t.Context(), `SELECT id FROM workspace WHERE slug <> 'workspace-b' LIMIT 1`).Scan(&wsOther); err != nil {
		t.Fatal(err)
	}
	// A workspace the owner is NOT a member of.
	if _, err := pool.Exec(t.Context(), `INSERT INTO workspace (id, name, slug) VALUES ('ws_c', 'Workspace C', 'workspace-c')`); err != nil {
		t.Fatal(err)
	}

	headers := map[string]string{"X-Crowsnest-CSRF": csrf}

	t.Run("list workspaces is membership scoped", func(t *testing.T) {
		w, body := ts.do(http.MethodGet, "/api/v1/workspaces", "", nil, cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("list workspaces: %d %s", w.Code, w.Body.String())
		}
		workspaces := body["workspaces"].([]any)
		if len(workspaces) != 2 {
			t.Fatalf("workspaces = %d, want 2 (default + ws_b)", len(workspaces))
		}
		ids := map[string]bool{}
		for _, w_ := range workspaces {
			ids[w_.(map[string]any)["id"].(string)] = true
		}
		if !ids[wsB] || !ids[wsOther] {
			t.Fatalf("workspaces = %#v, want both %q and %q", workspaces, wsOther, wsB)
		}
	})

	t.Run("list projects in member workspace", func(t *testing.T) {
		w, body := ts.do(http.MethodGet, "/api/v1/workspaces/"+wsB+"/projects", "", nil, cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("list projects ws_b: %d %s", w.Code, w.Body.String())
		}
		projects := body["projects"].([]any)
		found := false
		for _, p := range projects {
			if p.(map[string]any)["id"] == "proj_b" {
				found = true
			}
		}
		if !found {
			t.Fatalf("proj_b not listed in ws_b: %#v", projects)
		}
	})

	t.Run("list projects in non-member workspace is empty", func(t *testing.T) {
		w, body := ts.do(http.MethodGet, "/api/v1/workspaces/ws_c/projects", "", nil, cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("list projects ws_c: %d %s", w.Code, w.Body.String())
		}
		if got := body["projects"].([]any); len(got) != 0 {
			t.Fatalf("non-member workspace listed %d projects, want 0", len(got))
		}
	})

	t.Run("create project in member workspace", func(t *testing.T) {
		w, _ := ts.do(http.MethodPost, "/api/v1/workspaces/"+wsB+"/projects", `{"name":"New Project B"}`, headers, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create project in ws_b: %d %s", w.Code, w.Body.String())
		}
	})

	t.Run("create project in non-member workspace is 404", func(t *testing.T) {
		w, _ := ts.do(http.MethodPost, "/api/v1/workspaces/ws_c/projects", `{"name":"Project C"}`, headers, cookies)
		if w.Code != http.StatusNotFound {
			t.Fatalf("create project in non-member ws_c: %d %s, want 404", w.Code, w.Body.String())
		}
	})

	// proj_b belongs to ws_b, which the owner is a member of: accessible.
	t.Run("get project in member workspace", func(t *testing.T) {
		w, _ := ts.do(http.MethodGet, "/api/v1/projects/proj_b", "", nil, cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("get proj_b: %d %s", w.Code, w.Body.String())
		}
	})

	// Create a project directly in ws_c (owner is not a member) to test cross-workspace denial.
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO project (id, workspace_id, name, slug, created_at)
		VALUES ('proj_c', 'ws_c', 'Project C', 'project-c', now())`); err != nil {
		t.Fatal(err)
	}

	for _, tc := range []struct {
		method string
		path   string
		body   string
	}{
		{http.MethodGet, "/api/v1/projects/proj_c", ""},
		{http.MethodPatch, "/api/v1/projects/proj_c", `{"name":"tampered"}`},
		{http.MethodDelete, "/api/v1/projects/proj_c", ""},
	} {
		h := headers
		if tc.method == http.MethodPatch {
			h = map[string]string{"X-Crowsnest-CSRF": csrf}
		}
		w, _ := ts.do(tc.method, tc.path, tc.body, h, cookies)
		if w.Code != http.StatusNotFound {
			t.Fatalf("%s %s cross-workspace: %d %s, want 404", tc.method, tc.path, w.Code, w.Body.String())
		}
	}

	// Non-member workspace lookup returns 404.
	t.Run("get non-member workspace is 404", func(t *testing.T) {
		w, _ := ts.do(http.MethodGet, "/api/v1/workspaces/ws_c", "", nil, cookies)
		if w.Code != http.StatusNotFound {
			t.Fatalf("GET /workspaces/ws_c = %d %s, want 404", w.Code, w.Body.String())
		}
	})

	// List status pages is strictly project-scoped.
	t.Run("list status pages is project scoped", func(t *testing.T) {
		if _, err := pool.Exec(t.Context(), `
			INSERT INTO status_pages (id, slug, title, groups, project_id) VALUES
				('stp_ls_a', 'ls-a', 'LS A', '[]'::jsonb, 'proj_default'),
				('stp_ls_b', 'ls-b', 'LS B', '[]'::jsonb, 'proj_b')`); err != nil {
			t.Fatal(err)
		}
		w, body := ts.do(http.MethodGet, "/api/v1/status-pages", "", tenancyProjectHeader("proj_b"), cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("list status pages: %d %s", w.Code, w.Body.String())
		}
		pages := body["pages"].([]any)
		if len(pages) != 1 || pages[0].(map[string]any)["slug"] != "ls-b" {
			t.Fatalf("proj_b status pages = %#v, want only ls-b", pages)
		}
	})

	// Entities and change events API are strictly project-scoped.
	t.Run("entities and change events are project scoped", func(t *testing.T) {
		projAHeaders := tenancyProjectHeader("proj_default")
		projAHeaders["X-Crowsnest-CSRF"] = csrf
		w, monAResp := ts.do(http.MethodPost, "/api/v1/monitors", `{"name":"Entity A","type":"http","target":"https://entity-a.example","intervalSeconds":60,"timeoutSeconds":5}`, projAHeaders, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create monitor A: %d %s", w.Code, w.Body.String())
		}
		monAID := monAResp["monitor"].(map[string]any)["id"].(string)
		wantEntA := "ent_mon_" + monAID

		projBHeaders := tenancyProjectHeader("proj_b")
		projBHeaders["X-Crowsnest-CSRF"] = csrf
		w, monBResp := ts.do(http.MethodPost, "/api/v1/monitors", `{"name":"Entity B","type":"http","target":"https://entity-b.example","intervalSeconds":60,"timeoutSeconds":5}`, projBHeaders, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create monitor B: %d %s", w.Code, w.Body.String())
		}
		monBID := monBResp["monitor"].(map[string]any)["id"].(string)
		wantEntB := "ent_mon_" + monBID

		w, entResA := ts.do(http.MethodGet, "/api/v1/entities", "", tenancyProjectHeader("proj_default"), cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("list entities proj_default: %d %s", w.Code, w.Body.String())
		}
		entsA := entResA["entities"].([]any)
		if len(entsA) != 1 || entsA[0].(map[string]any)["id"] != wantEntA {
			t.Fatalf("proj_default entities = %#v, want only %s", entsA, wantEntA)
		}

		w, entResB := ts.do(http.MethodGet, "/api/v1/entities", "", tenancyProjectHeader("proj_b"), cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("list entities proj_b: %d %s", w.Code, w.Body.String())
		}
		entsB := entResB["entities"].([]any)
		if len(entsB) != 1 || entsB[0].(map[string]any)["id"] != wantEntB {
			t.Fatalf("proj_b entities = %#v, want only %s", entsB, wantEntB)
		}

		w, _ = ts.do(http.MethodGet, "/api/v1/entities/"+wantEntB, "", tenancyProjectHeader("proj_default"), cookies)
		if w.Code != http.StatusNotFound {
			t.Fatalf("cross-project GET entity B from proj_default: %d %s, want 404", w.Code, w.Body.String())
		}

		w, ce := ts.do(http.MethodPost, "/api/v1/change-events", `{"kind":"deploy","title":"Release 1","version":"1.0.0","environment":"production"}`, projBHeaders, cookies)
		if w.Code != http.StatusCreated || ce["title"] != "Release 1" {
			t.Fatalf("create change event: %d %s", w.Code, w.Body.String())
		}
		w, listA := ts.do(http.MethodGet, "/api/v1/change-events", "", tenancyProjectHeader("proj_default"), cookies)
		if w.Code != http.StatusOK || len(listA["changes"].([]any)) != 0 {
			t.Fatalf("proj_default saw proj_b change event: %d %#v", w.Code, listA)
		}
	})

	// proj_c must still exist (access denied, not deleted).
	var exists int
	if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM project WHERE id = 'proj_c'`).Scan(&exists); err != nil {
		t.Fatal(err)
	}
	if exists != 1 {
		t.Fatalf("proj_c was deleted or missing: count = %d", exists)
	}
}

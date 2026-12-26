package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func callMCPStructured(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any) map[string]any {
	t.Helper()
	result, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if result.IsError {
		t.Fatalf("tool %s returned error: %#v", name, result.Content)
	}
	out, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("tool %s structured content = %T", name, result.StructuredContent)
	}
	return out
}

func mcpToolResultError(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any) string {
	t.Helper()
	result, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: arguments})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatalf("tool %s unexpectedly succeeded: %#v", name, result)
	}
	if result == nil {
		return err.Error()
	}
	var text strings.Builder
	for _, content := range result.Content {
		if tc, ok := content.(*sdkmcp.TextContent); ok {
			text.WriteString(tc.Text)
			text.WriteString(" ")
		}
	}
	if text.Len() == 0 && err != nil {
		return err.Error()
	}
	return text.String()
}

func TestMCPPlatformStatusPermissionParityAndProjectPin(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	engine := New(Deps{DB: pool, Store: st, PublicURL: "http://localhost", Version: "test"})
	ts := testServer{t: t, engine: engine, pool: pool}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default'`); err != nil {
		t.Fatal(err)
	}
	// A second project in the same workspace with its own audit row.
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other', 'ws_default', 'Other', 'other');
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_other','domains',true,'{}'::jsonb,90), ('proj_other','uptime',true,'{}'::jsonb,90), ('proj_other','issues',true,'{}'::jsonb,90)`); err != nil {
		t.Fatal(err)
	}
	wsA := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	wsB := store.WithWorkspace(store.WithProject(context.Background(), "proj_other"), store.DefaultWorkspaceID)
	if err := st.QueueEvent(wsA, "mcp.write", "project", store.DefaultProjectID, map[string]any{
		"projectId": store.DefaultProjectID, "actorType": "api_key", "actorId": "key_a", "userId": "usr_a", "tool": "pause_monitor",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.QueueEvent(wsB, "mcp.write", "project", "proj_other", map[string]any{
		"projectId": "proj_other", "actorType": "api_key", "actorId": "key_b", "userId": "usr_b", "tool": "resolve_incident",
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id)
		VALUES ('dom_parity', 'parity.example', 'parity.example', 'parity.example', 'tok', 'proj_default')`); err != nil {
		t.Fatal(err)
	}

	createKey := func(name string, scopes []string, projectID any) string {
		body, _ := json.Marshal(map[string]any{"name": name, "scopes": scopes, "projectId": projectID})
		w, response := ts.do(http.MethodPost, "/api/v1/api-keys", string(body), map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create key %s: %d %s", name, w.Code, w.Body.String())
		}
		return response["token"].(string)
	}
	srv := httptest.NewServer(engine)
	defer srv.Close()
	endpoint := srv.URL + "/api/v1/mcp"

	// 1. mcp:read alone grants transport access but not resource scopes.
	noScope := createKey("no-resource-scope", []string{"mcp:read"}, store.DefaultProjectID)
	noScopeSession := connectAPIMCP(t, endpoint, bearerRoundTripper{token: noScope, base: http.DefaultTransport})
	if msg := mcpToolResultError(t, noScopeSession, "get_platform_status", map[string]any{"resource": "settings"}); !strings.Contains(msg, "settings:read") {
		t.Fatalf("settings without scope error = %q", msg)
	}
	if msg := mcpToolResultError(t, noScopeSession, "search_domains", map[string]any{}); !strings.Contains(msg, "domains:read") {
		t.Fatalf("domains without scope error = %q", msg)
	}

	// 2. Owner key with REST scopes gets settings, channels, rules and pinned audit.
	pinnedScopes := []string{"mcp:read", "settings:read", "notifications:read", "monitors:read", "keys:read", "events:read", "domains:read"}
	pinned := createKey("pinned-owner", pinnedScopes, store.DefaultProjectID)
	pinnedSession := connectAPIMCP(t, endpoint, bearerRoundTripper{token: pinned, base: http.DefaultTransport})
	for _, resource := range []string{"settings", "modules", "workspaces", "projects", "telemetry", "channels", "notification-rules", "ingest", "error-keys", "me"} {
		out := callMCPStructured(t, pinnedSession, "get_platform_status", map[string]any{"resource": resource})
		if out["resource"] != resource {
			t.Fatalf("pinned %s = %#v", resource, out)
		}
	}
	audit := callMCPStructured(t, pinnedSession, "get_platform_status", map[string]any{"resource": "audit"})
	auditRaw, _ := json.Marshal(audit)
	if !strings.Contains(string(auditRaw), "pause_monitor") || strings.Contains(string(auditRaw), "resolve_incident") || strings.Contains(string(auditRaw), "proj_other") {
		t.Fatalf("pinned audit leaked another project or missed own entry: %s", auditRaw)
	}
	projectsOut := callMCPStructured(t, pinnedSession, "get_platform_status", map[string]any{"resource": "projects"})
	projectsRaw, _ := json.Marshal(projectsOut)
	if !strings.Contains(string(projectsRaw), store.DefaultProjectID) || strings.Contains(string(projectsRaw), "proj_other") {
		t.Fatalf("pinned projects leaked another project: %s", projectsRaw)
	}
	workspacesOut := callMCPStructured(t, pinnedSession, "get_platform_status", map[string]any{"resource": "workspaces"})
	workspacesRaw, _ := json.Marshal(workspacesOut)
	if strings.Contains(string(workspacesRaw), "proj_other") {
		t.Fatalf("pinned workspaces leaked another project: %s", workspacesRaw)
	}

	// 3. Workspace-wide key sees workspace-wide audit and projects.
	workspaceWide := createKey("workspace-wide", []string{"mcp:read", "settings:read"}, nil)
	wideSession := connectAPIMCP(t, endpoint, bearerRoundTripper{token: workspaceWide, base: http.DefaultTransport})
	wideAudit := callMCPStructured(t, wideSession, "get_platform_status", map[string]any{"resource": "audit"})
	wideRaw, _ := json.Marshal(wideAudit)
	if !strings.Contains(string(wideRaw), "pause_monitor") || !strings.Contains(string(wideRaw), "resolve_incident") {
		t.Fatalf("workspace-wide audit missing entries: %s", wideRaw)
	}
	wideProjects := callMCPStructured(t, wideSession, "get_platform_status", map[string]any{"resource": "projects"})
	wideProjectsRaw, _ := json.Marshal(wideProjects)
	if !strings.Contains(string(wideProjectsRaw), "proj_other") {
		t.Fatalf("workspace-wide projects missing project: %s", wideProjectsRaw)
	}

	// 4. A viewer API key can read settings/channels/rules (REST allows normal
	// members) but cannot read the owner/admin audit view.
	viewer, err := st.CreateUser(context.Background(), "viewer-parity@example.com", "Viewer", dummyPasswordHash, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	viewerToken := "cn_viewer_parity_token_1234567890"
	defaultProject := store.DefaultProjectID
	if _, err := st.CreateAPIKey(context.Background(), viewer.ID, store.DefaultWorkspaceID, &defaultProject, "viewer-parity", "cn_viewer_pa", tokenHash(viewerToken), pinnedScopes); err != nil {
		t.Fatal(err)
	}
	viewerSession := connectAPIMCP(t, endpoint, bearerRoundTripper{token: viewerToken, base: http.DefaultTransport})
	for _, resource := range []string{"settings", "channels", "notification-rules", "ingest", "error-keys", "me"} {
		callMCPStructured(t, viewerSession, "get_platform_status", map[string]any{"resource": resource})
	}
	if msg := mcpToolResultError(t, viewerSession, "get_platform_status", map[string]any{"resource": "audit"}); !strings.Contains(msg, "workspace role") {
		t.Fatalf("viewer audit error = %q", msg)
	}
	// REST parity: same viewer key gets settings but not audit.
	if w, _ := ts.do(http.MethodGet, "/api/v1/settings", "", map[string]string{"Authorization": "Bearer " + viewerToken}, nil); w.Code != http.StatusOK {
		t.Fatalf("viewer REST settings = %d, want 200", w.Code)
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/admin/audit", "", map[string]string{"Authorization": "Bearer " + viewerToken}, nil); w.Code != http.StatusForbidden {
		t.Fatalf("viewer REST audit = %d, want 403", w.Code)
	}

	// 5. Cookie sessions keep read-only tools, allow normal reads, deny audit
	// for viewers, and allow audit for owners.
	ownerCookieSession := connectAPIMCP(t, endpoint, cookieMCPRoundTripper{cookies: cookies, csrf: csrf, base: http.DefaultTransport})
	ownerAudit := callMCPStructured(t, ownerCookieSession, "get_platform_status", map[string]any{"resource": "audit"})
	ownerAuditRaw, _ := json.Marshal(ownerAudit)
	if !strings.Contains(string(ownerAuditRaw), "pause_monitor") || !strings.Contains(string(ownerAuditRaw), "resolve_incident") {
		t.Fatalf("owner cookie audit = %s", ownerAuditRaw)
	}
	w, _ := ts.do(http.MethodPost, "/api/v1/auth/login", `{"email":"viewer-parity@example.com","password":"correct horse battery"}`, nil, nil)
	if w.Code != http.StatusOK {
		// Password hash is the shared dummy hash; set a login-capable hash for this viewer.
		if _, err := pool.Exec(t.Context(), `UPDATE users SET password_hash = (SELECT password_hash FROM users WHERE email = 'owner@example.com') WHERE id = $1`, viewer.ID); err != nil {
			t.Fatal(err)
		}
		w, _ = ts.do(http.MethodPost, "/api/v1/auth/login", `{"email":"viewer-parity@example.com","password":"correct horse battery"}`, nil, nil)
	}
	if w.Code != http.StatusOK {
		t.Fatalf("viewer login = %d %s", w.Code, w.Body.String())
	}
	viewerCookies := w.Result().Cookies()
	viewerCSRF := cookieNamed(viewerCookies, csrfCookieName).Value
	viewerCookieSession := connectAPIMCP(t, endpoint, cookieMCPRoundTripper{cookies: viewerCookies, csrf: viewerCSRF, base: http.DefaultTransport})
	if names := mcpToolNames(t, viewerCookieSession); len(names) != 29 {
		t.Fatalf("viewer cookie tool count = %d, want read-only 29", len(names))
	}
	callMCPStructured(t, viewerCookieSession, "get_platform_status", map[string]any{"resource": "settings"})
	if msg := mcpToolResultError(t, viewerCookieSession, "get_platform_status", map[string]any{"resource": "audit"}); !strings.Contains(msg, "workspace role") {
		t.Fatalf("viewer cookie audit error = %q", msg)
	}
	requireAPIMCPError(t, viewerCookieSession, store.MCPWritePauseMonitor, map[string]any{"id": "mon_x", "idempotencyKey": "viewer-cookie", "confirm": true})

	// 6. Module gates mirror REST: disabled domains or issues modules deny data.
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module IN ('domains','issues')`); err != nil {
		t.Fatal(err)
	}
	if msg := mcpToolResultError(t, pinnedSession, "search_domains", map[string]any{}); !strings.Contains(msg, "domains module is disabled") {
		t.Fatalf("disabled domains module error = %q", msg)
	}
	if msg := mcpToolResultError(t, pinnedSession, "get_platform_status", map[string]any{"resource": "error-keys"}); !strings.Contains(msg, "issues module is disabled") {
		t.Fatalf("disabled issues module error = %q", msg)
	}
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module IN ('domains','issues')`); err != nil {
		t.Fatal(err)
	}
	callMCPStructured(t, pinnedSession, "search_domains", map[string]any{})
	callMCPStructured(t, pinnedSession, "get_platform_status", map[string]any{"resource": "error-keys"})

	// 7. Marker/count parity: read-only key still sees the stable read tool list.
	if names := mcpToolNames(t, pinnedSession); len(names) != 29 {
		t.Fatalf("pinned read tool count = %d, want 29", len(names))
	}
}

func TestAgentWriteAuditProjectionAPISafeAndComplete(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	token, keyID := createMCPTestKey(t, ts, cookies, csrf, "agent-writer", []string{"notifications:write"})
	srv := httptest.NewServer(ts.engine)
	defer srv.Close()
	_ = srv
	idemSecret := "idem-header-secret-value"
	w, _ := ts.do(http.MethodPost, "/api/v1/silences",
		`{"name":"Audit same","matchers":{"monitor":"mon_audit"},"durationMinutes":30}`,
		map[string]string{
			"Authorization":   "Bearer " + token,
			"X-Request-Id":    "req-audit-fixed",
			"Idempotency-Key": idemSecret,
		}, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("API-key create silence = %d %s", w.Code, w.Body.String())
	}
	w, body := ts.do(http.MethodGet, "/api/v1/admin/audit?kind=agent_write", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("audit API = %d %s", w.Code, w.Body.String())
	}
	entries := auditEntries(t, body)
	if len(entries) != 1 {
		t.Fatalf("agent_write audit entries = %d, want 1: %#v", len(entries), entries)
	}
	entry := entries[0]
	if entry["kind"] != "agent_write" || entry["action"] != "agent.write" || entry["status"] != "ok" {
		t.Fatalf("agent.write audit entry = %#v", entry)
	}
	if entry["actor"] != keyID || entry["projectId"] != store.DefaultProjectID {
		t.Fatalf("agent.write actor/project = %#v", entry)
	}
	detail, _ := entry["detail"].(string)
	for _, want := range []string{"POST", "/api/v1/silences", "201", "req-audit-fixed"} {
		if !strings.Contains(detail, want) {
			t.Errorf("audit detail %q missing %q", detail, want)
		}
	}
	meta, _ := entry["metadata"].(map[string]any)
	for k, want := range map[string]string{
		"actorType": "api_key", "actorId": keyID, "tokenIdentity": "api_key:" + keyID,
		"method": "POST", "route": "/api/v1/silences", "status": "201", "requestId": "req-audit-fixed",
	} {
		if meta[k] != want {
			t.Errorf("audit metadata[%q] = %#v, want %q", k, meta[k], want)
		}
	}
	raw, _ := json.Marshal(entries)
	for _, secret := range []string{token, idemSecret, "Authorization", "Bearer"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("audit API leaked %q: %s", secret, raw)
		}
	}
}

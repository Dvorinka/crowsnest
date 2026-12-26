package api

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"slices"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func createMCPTestKey(t *testing.T, ts testServer, cookies []*http.Cookie, csrf, name string, scopes []string) (string, string) {
	t.Helper()
	body, err := json.Marshal(map[string]any{"name": name, "scopes": scopes})
	if err != nil {
		t.Fatal(err)
	}
	w, response := ts.do(http.MethodPost, "/api/v1/api-keys", string(body), map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key %s: status %d body %s", name, w.Code, w.Body.String())
	}
	return response["token"].(string), response["key"].(map[string]any)["id"].(string)
}

func connectAPIMCP(t *testing.T, endpoint string, transport http.RoundTripper) *sdkmcp.ClientSession {
	t.Helper()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "test"}, nil)
	session, err := client.Connect(context.Background(), &sdkmcp.StreamableClientTransport{
		Endpoint: endpoint, HTTPClient: &http.Client{Transport: transport},
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	t.Cleanup(func() { _ = session.Close() })
	return session
}

func requireAPIMCPError(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any) {
	t.Helper()
	result, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: arguments})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatalf("tool %s unexpectedly succeeded: %#v", name, result)
	}
}

func mcpToolNames(t *testing.T, session *sdkmcp.ClientSession) []string {
	t.Helper()
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
	}
	slices.Sort(names)
	return names
}

func TestMCPWriteScopeCompositionAndBearerWrites(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	engine := New(Deps{DB: pool, Store: st, PublicURL: "http://localhost", Version: "test"})
	ts := testServer{t: t, engine: engine}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	readToken, _ := createMCPTestKey(t, ts, cookies, csrf, "read", []string{"mcp:read"})
	writeToken, writeKeyID := createMCPTestKey(t, ts, cookies, csrf, "write", []string{"mcp:write", "monitors:write", "incidents:write", "notifications:write"})
	bothToken, _ := createMCPTestKey(t, ts, cookies, csrf, "both", []string{"mcp:read", "mcp:write", "settings:read", "monitors:write", "incidents:write", "notifications:write"})
	wrongToken, _ := createMCPTestKey(t, ts, cookies, csrf, "wrong", []string{"domains:read"})

	monitor, err := st.CreateMonitor(context.Background(), store.Monitor{
		Name: "Homepage", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5,
		Config: json.RawMessage(`{"pushToken":"push-secret","authorization":"auth-secret"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	incident, err := st.OpenIncident(context.Background(), monitor.ID, "Homepage down", "first failure")
	if err != nil {
		t.Fatal(err)
	}

	w, _ := ts.do(http.MethodPost, "/api/v1/mcp", mcpInitialize, mcpHeaders(wrongToken), nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("wrong-scope initialize status %d, want 403", w.Code)
	}
	srv := httptest.NewServer(engine)
	defer srv.Close()
	endpoint := srv.URL + "/api/v1/mcp"
	bearerTransport := func(token string) http.RoundTripper {
		return bearerRoundTripper{token: token, base: http.DefaultTransport}
	}

	readSession := connectAPIMCP(t, endpoint, bearerTransport(readToken))
	if got := mcpToolNames(t, readSession); len(got) != 29 {
		t.Fatalf("read-only tool count = %d, want 29: %v", len(got), got)
	}
	requireAPIMCPError(t, readSession, store.MCPWritePauseMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "read-cannot-write", "confirm": true})

	writeSession := connectAPIMCP(t, endpoint, bearerTransport(writeToken))
	if got := mcpToolNames(t, writeSession); len(got) != 6 {
		t.Fatalf("write-only tool count = %d, want 6: %v", len(got), got)
	}
	requireAPIMCPError(t, writeSession, "get_overview", map[string]any{})
	pauseResult, err := writeSession.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: store.MCPWritePauseMonitor, Arguments: map[string]any{
		"id": monitor.ID, "idempotencyKey": "bearer-pause", "confirm": true,
	}})
	if err != nil || pauseResult.IsError {
		payload, _ := json.Marshal(pauseResult)
		t.Fatalf("bearer pause failed: %v %s", err, payload)
	}
	paused, err := st.MonitorByID(context.Background(), monitor.ID)
	if err != nil || paused.Status != "paused" {
		t.Fatalf("bearer pause did not persist: %+v, %v", paused, err)
	}
	var actorID string
	if err := pool.QueryRow(context.Background(), `SELECT actor_id FROM mcp_write_receipts WHERE idempotency_key = 'bearer-pause'`).Scan(&actorID); err != nil {
		t.Fatal(err)
	}
	if actorID != writeKeyID {
		t.Fatalf("audit actor = %q, want %q", actorID, writeKeyID)
	}

	bothSession := connectAPIMCP(t, endpoint, bearerTransport(bothToken))
	if got := mcpToolNames(t, bothSession); len(got) != 35 {
		t.Fatalf("combined tool count = %d, want 35: %v", len(got), got)
	}
	if _, err := bothSession.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "get_overview", Arguments: map[string]any{}}); err != nil {
		t.Fatalf("combined key could not read: %v", err)
	}
	resumeResult, err := bothSession.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: store.MCPWriteResumeMonitor, Arguments: map[string]any{
		"id": monitor.ID, "idempotencyKey": "combined-resume",
	}})
	if err != nil || resumeResult.IsError {
		t.Fatalf("combined resume failed: %v %#v", err, resumeResult)
	}
	resolved, err := bothSession.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: store.MCPWriteResolveIncident, Arguments: map[string]any{
		"id": incident.ID, "text": "Resolved over HTTP", "idempotencyKey": "combined-resolve", "confirm": true,
	}})
	if err != nil || resolved.IsError {
		t.Fatalf("combined resolve failed: %v %#v", err, resolved)
	}
}

type cookieMCPRoundTripper struct {
	cookies []*http.Cookie
	csrf    string
	base    http.RoundTripper
}

func (t cookieMCPRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	for _, cookie := range t.cookies {
		req.AddCookie(cookie)
	}
	if req.Method != http.MethodGet && req.Method != http.MethodHead && req.Method != http.MethodOptions {
		req.Header.Set("X-Crowsnest-CSRF", t.csrf)
	}
	return t.base.RoundTrip(req)
}

func TestMCPCookieRemainsReadOnlyAndCSRFProtected(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	engine := New(Deps{DB: pool, Store: st, PublicURL: "http://localhost", Version: "test"})
	ts := testServer{t: t, engine: engine}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	monitor, err := st.CreateMonitor(context.Background(), store.Monitor{Name: "Homepage", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}

	w, _ := ts.do(http.MethodPost, "/api/v1/mcp", mcpInitialize, map[string]string{
		"Content-Type": "application/json", "Accept": "application/json, text/event-stream",
	}, cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("cookie POST without CSRF status %d, want 403", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/mcp", mcpInitialize, map[string]string{
		"Content-Type": "application/json", "Accept": "application/json, text/event-stream", "X-Crowsnest-CSRF": csrf,
	}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("cookie POST with CSRF status %d body %s", w.Code, w.Body.String())
	}

	srv := httptest.NewServer(engine)
	defer srv.Close()
	session := connectAPIMCP(t, srv.URL+"/api/v1/mcp", cookieMCPRoundTripper{cookies: cookies, csrf: csrf, base: http.DefaultTransport})
	if got := mcpToolNames(t, session); len(got) != 29 {
		t.Fatalf("cookie tool count = %d, want read-only 29: %v", len(got), got)
	}
	requireAPIMCPError(t, session, store.MCPWritePauseMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "cookie-cannot-write", "confirm": true})
	after, err := st.MonitorByID(context.Background(), monitor.ID)
	if err != nil || after.Status != "up" {
		t.Fatalf("cookie write changed monitor: %+v, %v", after, err)
	}
}

func TestMCPWriteScopeRequiresOwnerOrAdmin(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	engine := New(Deps{DB: pool, Store: st, PublicURL: "http://localhost", Version: "test"})
	ts := testServer{t: t, engine: engine}
	setupOwner(t, ts)
	viewer, err := st.CreateUser(context.Background(), "viewer@example.com", "Viewer", dummyPasswordHash, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	token := "cn_viewer_token_1234567890"
	projectID := store.DefaultProjectID
	if _, err := st.CreateAPIKey(context.Background(), viewer.ID, store.DefaultWorkspaceID, &projectID, "viewer", "cn_viewer", tokenHash(token), []string{"mcp:write"}); err != nil {
		t.Fatal(err)
	}
	w, _ := ts.do(http.MethodPost, "/api/v1/mcp", mcpInitialize, mcpHeaders(token), nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer write-only key status %d, want 403", w.Code)
	}
}

func TestMCPWriteRequiresLiteralOptInScope(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	engine := New(Deps{DB: pool, Store: st, PublicURL: "http://localhost", Version: "test"})
	ts := testServer{t: t, engine: engine}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	wildcardToken, wildcardKeyID := createMCPTestKey(t, ts, cookies, csrf, "wildcard", []string{"mcp:read"})
	if _, err := pool.Exec(context.Background(), `UPDATE api_keys SET scopes = $1 WHERE id = $2`, []string{"mcp:*"}, wildcardKeyID); err != nil {
		t.Fatal(err)
	}
	monitor, err := st.CreateMonitor(context.Background(), store.Monitor{Name: "Homepage", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}

	srv := httptest.NewServer(engine)
	defer srv.Close()
	session := connectAPIMCP(t, srv.URL+"/api/v1/mcp", bearerRoundTripper{token: wildcardToken, base: http.DefaultTransport})
	if got := mcpToolNames(t, session); len(got) != 29 {
		t.Fatalf("wildcard read tool count = %d, want 29: %v", len(got), got)
	}
	requireAPIMCPError(t, session, store.MCPWritePauseMonitor, map[string]any{
		"id": monitor.ID, "idempotencyKey": "wildcard-cannot-write", "confirm": true,
	})
	after, err := st.MonitorByID(context.Background(), monitor.ID)
	if err != nil || after.Status != "up" {
		t.Fatalf("wildcard write changed monitor: %+v, %v", after, err)
	}
	var receipts int
	if err := pool.QueryRow(context.Background(), `SELECT count(*) FROM mcp_write_receipts WHERE actor_id = $1`, wildcardKeyID).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != 0 {
		t.Fatalf("wildcard write created %d receipts", receipts)
	}
}

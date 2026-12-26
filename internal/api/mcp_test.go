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

type bearerRoundTripper struct {
	token string
	base  http.RoundTripper
}

func (t bearerRoundTripper) RoundTrip(req *http.Request) (*http.Response, error) {
	req = req.Clone(req.Context())
	req.Header.Set("Authorization", "Bearer "+t.token)
	return t.base.RoundTrip(req)
}

func mcpHeaders(token string) map[string]string {
	return map[string]string{
		"Authorization": "Bearer " + token,
		"Content-Type":  "application/json",
		"Accept":        "application/json, text/event-stream",
	}
}

const mcpInitialize = `{"jsonrpc":"2.0","id":1,"method":"initialize","params":{"protocolVersion":"2025-11-25","capabilities":{},"clientInfo":{"name":"test","version":"test"}}}`

func TestMCPHTTPRequiresScopedAPIKeyAndServesTools(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	engine := New(Deps{DB: pool, Store: st, PublicURL: "http://localhost", Version: "test"})
	ts := testServer{t: t, engine: engine}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	w, keyResponse := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"agent","scopes":["mcp:read","settings:read"]}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create mcp key status %d body %s", w.Code, w.Body.String())
	}
	token := keyResponse["token"].(string)
	w, otherKeyResponse := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"domains","scopes":["domains:read"]}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create domains key status %d body %s", w.Code, w.Body.String())
	}
	otherToken := otherKeyResponse["token"].(string)

	w, _ = ts.do(http.MethodPost, "/api/v1/mcp", mcpInitialize, map[string]string{"Content-Type": "application/json", "Accept": "application/json, text/event-stream"}, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated MCP status %d, want 401", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/mcp", mcpInitialize, mcpHeaders(otherToken), nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("wrong-scope MCP status %d body %s, want 403", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/mcp", mcpInitialize, mcpHeaders(token), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("legacy initialize status %d body %s, want 200", w.Code, w.Body.String())
	}
	if !strings.HasPrefix(w.Header().Get("Content-Type"), "text/event-stream") {
		t.Fatalf("legacy initialize content type %q, want SSE", w.Header().Get("Content-Type"))
	}
	_, data, ok := strings.Cut(w.Body.String(), "data: ")
	if !ok {
		t.Fatalf("legacy initialize SSE has no data frame: %q", w.Body.String())
	}
	data, _, _ = strings.Cut(data, "\n")
	var envelope struct {
		Result struct {
			ProtocolVersion string `json:"protocolVersion"`
			ServerInfo      struct {
				Name string `json:"name"`
			} `json:"serverInfo"`
		} `json:"result"`
	}
	if err := json.Unmarshal([]byte(data), &envelope); err != nil {
		t.Fatalf("decode legacy initialize SSE data: %v", err)
	}
	if envelope.Result.ProtocolVersion != "2025-11-25" || envelope.Result.ServerInfo.Name != "crowsnest" {
		t.Fatalf("legacy initialize result wrong: %s", data)
	}
	legacy2024 := strings.Replace(mcpInitialize, "2025-11-25", "2024-11-05", 1)
	w, _ = ts.do(http.MethodPost, "/api/v1/mcp", legacy2024, mcpHeaders(token), nil)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), `"protocolVersion":"2024-11-05"`) {
		t.Fatalf("2024 legacy initialize status %d body %s, want negotiated 2024-11-05", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/mcp", "", mcpHeaders(token), nil)
	if w.Code != http.StatusMethodNotAllowed || w.Header().Get("Allow") != "POST" {
		t.Fatalf("GET MCP status %d allow %q, want stateless 405 POST", w.Code, w.Header().Get("Allow"))
	}

	if _, err := st.CreateMonitor(context.Background(), store.Monitor{Name: "Homepage", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5}); err != nil {
		t.Fatal(err)
	}
	srv := httptest.NewServer(engine)
	defer srv.Close()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "test"}, nil)
	session, err := client.Connect(context.Background(), &sdkmcp.StreamableClientTransport{
		Endpoint: srv.URL + "/api/v1/mcp",
		HTTPClient: &http.Client{Transport: bearerRoundTripper{
			token: token, base: http.DefaultTransport,
		}},
		DisableStandaloneSSE: true,
		MaxRetries:           -1,
	}, nil)
	if err != nil {
		t.Fatalf("connect MCP client: %v", err)
	}
	defer session.Close()
	tools, err := session.ListTools(context.Background(), nil)
	if err != nil {
		t.Fatalf("list tools over HTTP: %v", err)
	}
	if len(tools.Tools) != 29 {
		t.Fatalf("HTTP tool count = %d, want 29", len(tools.Tools))
	}
	result, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: "get_overview", Arguments: map[string]any{}})
	if err != nil {
		t.Fatalf("call overview over HTTP: %v", err)
	}
	if result.IsError {
		t.Fatalf("overview tool error: %#v", result.Content)
	}
	payload, err := json.Marshal(result.StructuredContent)
	if err != nil {
		t.Fatal(err)
	}
	var decoded struct {
		Monitors map[string]int `json:"monitors"`
	}
	if err := json.Unmarshal(payload, &decoded); err != nil {
		t.Fatal(err)
	}
	if decoded.Monitors["up"] != 1 {
		t.Fatalf("overview up monitors = %d, want 1; payload %s", decoded.Monitors["up"], payload)
	}
}

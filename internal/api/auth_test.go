package api

import (
	"bytes"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type testServer struct {
	t      *testing.T
	engine http.Handler
	pool   *pgxpool.Pool
}

func newTestServer(t *testing.T) testServer {
	t.Helper()
	loginLimiter.reset()
	pool := testdb.New(t)
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module IN ('domains', 'uptime', 'status_pages', 'metrics')`); err != nil {
		t.Fatalf("enable default modules: %v", err)
	}
	return testServer{t: t, engine: New(Deps{DB: pool, Store: store.New(pool), PublicURL: "http://localhost"}), pool: pool}
}

func (ts testServer) do(method, path, body string, headers map[string]string, cookies []*http.Cookie) (*httptest.ResponseRecorder, map[string]any) {
	ts.t.Helper()
	var reader *bytes.Reader
	if body == "" {
		reader = bytes.NewReader(nil)
	} else {
		reader = bytes.NewReader([]byte(body))
	}
	req := httptest.NewRequest(method, path, reader)
	if body != "" {
		req.Header.Set("Content-Type", "application/json")
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	for _, cookie := range cookies {
		req.AddCookie(cookie)
	}
	w := httptest.NewRecorder()
	ts.engine.ServeHTTP(w, req)
	var decoded map[string]any
	if strings.HasPrefix(w.Header().Get("Content-Type"), "application/json") {
		_ = json.Unmarshal(w.Body.Bytes(), &decoded)
	}
	return w, decoded
}

func cookieNamed(cookies []*http.Cookie, name string) *http.Cookie {
	for _, c := range cookies {
		if c.Name == name {
			return c
		}
	}
	return nil
}

func setupOwner(t *testing.T, ts testServer) []*http.Cookie {
	t.Helper()
	w, decoded := ts.do(http.MethodPost, "/api/v1/auth/setup", `{"name":"Owner","email":"owner@example.com","password":"correct horse battery"}`, nil, nil)
	if w.Code != http.StatusCreated {
		t.Fatalf("setup status %d body %s", w.Code, w.Body.String())
	}
	if decoded["user"].(map[string]any)["role"] != "owner" {
		t.Fatalf("setup did not return owner: %#v", decoded)
	}
	cookies := w.Result().Cookies()
	if cookieNamed(cookies, sessionCookieName) == nil || cookieNamed(cookies, csrfCookieName) == nil {
		t.Fatalf("setup did not issue both cookies: %#v", cookies)
	}
	return cookies
}

func TestAuthSetupSessionCSRFAndAPIKey(t *testing.T) {
	ts := newTestServer(t)
	w, state := ts.do(http.MethodGet, "/api/v1/auth/state", "", nil, nil)
	if w.Code != 200 || state["needsSetup"] != true || state["authenticated"] != false {
		t.Fatalf("initial state %#v status %d", state, w.Code)
	}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	w, _ = ts.do(http.MethodGet, "/api/v1/me", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("me with session: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/me", "", nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("me without session status %d", w.Code)
	}

	w, keyResponse := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"automation","scopes":["domains:read","calendar:read"]}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key without csrf status %d body %s", w.Code, w.Body.String())
	}
	token := keyResponse["token"].(string)
	if !strings.HasPrefix(token, "cn_") {
		t.Fatalf("token lacks cn_ prefix")
	}

	w, _ = ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"bad","scopes":["domains:read"]}`, nil, cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("mutation without CSRF status %d, want 403", w.Code)
	}
	w, domains := ts.do(http.MethodGet, "/api/v1/domains", "", map[string]string{"Authorization": "Bearer " + token}, nil)
	if w.Code != http.StatusOK || domains["domains"] == nil {
		t.Fatalf("api key domains status %d body %#v", w.Code, domains)
	}
	w, forbidden := ts.do(http.MethodGet, "/api/v1/settings", "", map[string]string{"Authorization": "Bearer " + token}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("settings with missing scope status %d body %#v, want 403", w.Code, forbidden)
	}
	errObj := forbidden["error"].(map[string]any)
	if errObj["code"] != "missing_scope" || errObj["request_id"] == "" {
		t.Fatalf("error shape wrong: %#v", forbidden)
	}
}

func TestLoginRejectsBadPasswordAndDuplicateSetup(t *testing.T) {
	ts := newTestServer(t)
	setupOwner(t, ts)
	w, _ := ts.do(http.MethodPost, "/api/v1/auth/setup", `{"name":"Second","email":"second@example.com","password":"correct horse battery"}`, nil, nil)
	if w.Code != http.StatusConflict {
		t.Fatalf("second setup status %d, want 409", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/auth/login", `{"email":"owner@example.com","password":"wrong wrong wrong"}`, nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Fatalf("bad login status %d, want 401", w.Code)
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/auth/login", `{"email":"owner@example.com","password":"correct horse battery"}`, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("good login status %d body %s", w.Code, w.Body.String())
	}
}

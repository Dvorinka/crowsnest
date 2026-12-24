package api

import (
	"encoding/json"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func interopTestServer(t *testing.T) (*pgxpool.Pool, *store.Store, testServer) {
	t.Helper()
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module IN ('domains', 'uptime', 'status_pages', 'metrics')`); err != nil {
		t.Fatal(err)
	}
	return pool, st, testServer{t: t, engine: New(Deps{DB: pool, Store: st, Queue: jobs.NewQueue(pool), PublicURL: "http://localhost", Version: "test"})}
}

func createScopedKey(t *testing.T, ts testServer, cookies []*http.Cookie, name string, scopes ...string) string {
	t.Helper()
	encoded, err := json.Marshal(scopes)
	if err != nil {
		t.Fatal(err)
	}
	body := fmt.Sprintf(`{"name":%q,"scopes":%s}`, name, encoded)
	w, decoded := ts.do(http.MethodPost, "/api/v1/api-keys", body, map[string]string{
		"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value,
	}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create API key %s: %d %s", name, w.Code, w.Body.String())
	}
	token, ok := decoded["token"].(string)
	if !ok || token == "" {
		t.Fatalf("API key response lacks token: %#v", decoded)
	}
	return token
}

func bearer(token string) map[string]string {
	return map[string]string{"Authorization": "Bearer " + token}
}

func TestMetricsEndpointScopesAndValues(t *testing.T) {
	pool, st, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	metricsToken := createScopedKey(t, ts, cookies, "metrics", "metrics:read")
	wrongToken := createScopedKey(t, ts, cookies, "wrong-scope", "settings:read")
	ctx := t.Context()

	if _, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "token", nil); err != nil {
		t.Fatal(err)
	}
	archived, err := st.CreateDomain(ctx, "old.example", "old.example", "old.example", "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	if err := st.ArchiveDomain(ctx, archived.ID); err != nil {
		t.Fatal(err)
	}
	monitors := map[string]store.Monitor{}
	for _, status := range []string{"up", "down", "degraded"} {
		m, err := st.CreateMonitor(ctx, store.Monitor{Name: status, Type: "http", Target: "https://example.com", Status: status, IntervalSeconds: 60, TimeoutSeconds: 5})
		if err != nil {
			t.Fatal(err)
		}
		monitors[status] = m
	}
	paused, err := st.CreateMonitor(ctx, store.Monitor{Name: "paused", Type: "http", Target: "https://example.com", IntervalSeconds: 60, TimeoutSeconds: 5})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.SetMonitorPaused(ctx, paused.ID, true); err != nil {
		t.Fatal(err)
	}
	if _, err := st.OpenIncident(ctx, monitors["down"].ID, "down", "observed down"); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, err := st.InsertCheckResult(ctx, store.CheckResult{MonitorID: monitors["up"].ID, Status: "up"}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO check_results (monitor_id, status, details, created_at) VALUES ($1, 'up', '{}'::jsonb, $2)`, monitors["up"].ID, time.Now().Add(-48*time.Hour)); err != nil {
		t.Fatal(err)
	}
	channel, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{Name: "mail", Kind: "email", Target: "ops@example.com", Enabled: true})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.QueueNotification(ctx, channel.ID, "subject", "body", nil); err != nil {
		t.Fatal(err)
	}
	queue := jobs.NewQueue(pool)
	if err := queue.Enqueue(ctx, "test.terminal", map[string]string{"id": "1"}, time.Now(), 1); err != nil {
		t.Fatal(err)
	}
	job, err := queue.Claim(ctx, "metrics-test")
	if err != nil {
		t.Fatal(err)
	}
	if err := queue.Fail(ctx, job, fmt.Errorf("terminal failure")); err != nil {
		t.Fatal(err)
	}
	for _, tc := range []struct {
		name  string
		token string
		want  int
	}{
		{"missing key", "", http.StatusUnauthorized},
		{"wrong scope", wrongToken, http.StatusForbidden},
		{"metrics scope", metricsToken, http.StatusOK},
	} {
		headers := map[string]string{}
		if tc.token != "" {
			headers = bearer(tc.token)
		}
		w, _ := ts.do(http.MethodGet, "/metrics", "", headers, nil)
		if w.Code != tc.want {
			t.Fatalf("%s: status %d body %q, want %d", tc.name, w.Code, w.Body.String(), tc.want)
		}
	}

	w, _ := ts.do(http.MethodGet, "/metrics", "", bearer(metricsToken), nil)
	body := w.Body.String()
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/plain; version=0.0.4") {
		t.Fatalf("metrics content type %q", ct)
	}
	for _, want := range []string{
		`crowsnest_info{version="test"} 1`,
		"crowsnest_domains_tracked 1",
		"crowsnest_domains_archived 1",
		"crowsnest_monitors_up 1",
		"crowsnest_monitors_down 1",
		"crowsnest_monitors_degraded 1",
		"crowsnest_monitors_paused 1",
		"crowsnest_incidents_open 1",
		"crowsnest_jobs_pending 0",
		"crowsnest_jobs_exhausted 1",
		"crowsnest_notifications_pending 1",
		"crowsnest_checks_24h 2",
		"crowsnest_users 1",
	} {
		if !strings.Contains(body, want+"\n") {
			t.Errorf("metrics missing %q in:\n%s", want, body)
		}
	}
}

func TestExportFormatsAndScopes(t *testing.T) {
	_, st, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	domainOnly := createScopedKey(t, ts, cookies, "domain-only", "domains:read")
	bothScopes := createScopedKey(t, ts, cookies, "export", "domains:read", "monitors:read")
	ctx := t.Context()
	d, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "token", []string{"prod"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateMonitor(ctx, store.Monitor{Name: "Site", Type: "http", Target: "https://example.com", DomainID: &d.ID, IntervalSeconds: 60, TimeoutSeconds: 5}); err != nil {
		t.Fatal(err)
	}

	w, _ := ts.do(http.MethodGet, "/api/v1/export", "", bearer(domainOnly), nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("JSON export with only domains:read: %d %s, want 403", w.Code, w.Body.String())
	}
	w, decoded := ts.do(http.MethodGet, "/api/v1/export", "", bearer(bothScopes), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("JSON export: %d %s", w.Code, w.Body.String())
	}
	if got := w.Header().Get("Content-Disposition"); !strings.Contains(got, "crowsnest-export.json") {
		t.Fatalf("JSON content disposition %q", got)
	}
	if len(decoded["domains"].([]any)) != 1 || len(decoded["monitors"].([]any)) != 1 || decoded["exportedAt"] == nil {
		t.Fatalf("unexpected JSON export shape: %#v", decoded)
	}

	w, _ = ts.do(http.MethodGet, "/api/v1/export?format=csv", "", bearer(domainOnly), nil)
	if w.Code != http.StatusOK {
		t.Fatalf("CSV export with domains:read: %d %s", w.Code, w.Body.String())
	}
	if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "text/csv") {
		t.Fatalf("CSV content type %q", ct)
	}
	csvBody := w.Body.String()
	if !strings.Contains(csvBody, "name,registrable,unicodeName") || !strings.Contains(csvBody, "example.com,example.com,example.com") {
		t.Fatalf("unexpected CSV export:\n%s", csvBody)
	}

	w, _ = ts.do(http.MethodGet, "/api/v1/export?format=xml", "", bearer(bothScopes), nil)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid export format: %d %s, want 400", w.Code, w.Body.String())
	}
}

func TestImportUptimeKumaEndToEnd(t *testing.T) {
	pool, st, ts := interopTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := map[string]string{"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value}
	ctx := t.Context()
	d, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "token", nil)
	if err != nil {
		t.Fatal(err)
	}
	payload := `{"monitorList":[
		{"name":"Site","type":"http","url":"https://www.example.com/health","interval":120,"timeout":20,"maxretries":2,"active":true},
		{"name":"Push","type":"push","active":false},
		{"name":"Game","type":"steam","url":"example.invalid"},
		{"name":"Site","type":"http","url":"https://www.example.com/health","interval":120,"active":true}
	]}`
	w, decoded := ts.do(http.MethodPost, "/api/v1/import/uptime-kuma", payload, csrf, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("import: %d %s", w.Code, w.Body.String())
	}
	if len(decoded["imported"].([]any)) != 2 || len(decoded["skipped"].([]any)) != 2 {
		t.Fatalf("imported/skipped counts wrong: %#v", decoded)
	}

	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(monitors) != 2 {
		t.Fatalf("created %d monitors, want 2: %#v", len(monitors), monitors)
	}
	byName := map[string]store.Monitor{}
	for _, m := range monitors {
		byName[m.Name] = m
	}
	site := byName["Site"]
	if site.Type != "http" || site.DomainID == nil || *site.DomainID != d.ID || site.IntervalSeconds != 120 || site.TimeoutSeconds != 20 || site.Retries != 2 {
		t.Fatalf("site import wrong: %+v", site)
	}
	if site.Source != "" || site.SourceID != "" {
		t.Fatalf("JSON import must retain legacy provenance behavior: %+v", site)
	}
	push := byName["Push"]
	if push.Type != "push" || push.Status != "paused" || push.PausedAt == nil {
		t.Fatalf("push import wrong: %+v", push)
	}
	var pushConfig map[string]any
	if err := json.Unmarshal(push.Config, &pushConfig); err != nil || pushConfig["pushToken"] == "" {
		t.Fatalf("push config lacks generated token: %s %v", push.Config, err)
	}
	var jobCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'monitor.check' AND payload->>'monitor_id' = $1`, site.ID).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if jobCount != 1 {
		t.Fatalf("active import enqueued %d jobs, want 1", jobCount)
	}

	w, decoded = ts.do(http.MethodPost, "/api/v1/import/uptime-kuma", payload, csrf, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("repeat import: %d %s", w.Code, w.Body.String())
	}
	if len(decoded["imported"].([]any)) != 0 || len(decoded["skipped"].([]any)) != 4 {
		t.Fatalf("repeat import is not idempotent: %#v", decoded)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM jobs WHERE kind = 'monitor.check'`).Scan(&jobCount); err != nil {
		t.Fatal(err)
	}
	if jobCount != 1 {
		t.Fatalf("repeat import enqueued duplicate work: %d jobs", jobCount)
	}

	w, _ = ts.do(http.MethodPost, "/api/v1/import/uptime-kuma", `{"not":"a backup"}`, csrf, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid import: %d %s, want 400", w.Code, w.Body.String())
	}
}

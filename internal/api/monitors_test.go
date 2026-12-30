package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestCreateProtocolMonitors(t *testing.T) {
	ts := newTestServer(t)
	owner := setupOwner(t, ts)
	headers := map[string]string{"X-Crowsnest-CSRF": cookieNamed(owner, csrfCookieName).Value}
	for _, tc := range []struct {
		kind   string
		target string
		want   int
	}{
		{"websocket", "wss://example.com/socket", 201},
		{"websocket", "https://example.com/socket", 400},
		{"smtp", "mail.example.com:587", 201},
		{"smtp", "mail.example.com:65536", 400},
		{"postgres", "APP", 201},
		{"mysql", "APP", 201},
		{"redis", "CACHE_2", 201},
		{"postgres", "postgres://monitor:secret@example.com/app", 400},
		{"redis", "cache.example.com", 400},
		{"grpc", "grpcs://example.com:443/svc", 201},
		{"grpc", "https://example.com", 400},
		{"mqtt", "BROKER_2", 201},
		{"mqtt", "mqtts://probe:secret@example.com", 400},
		{"ntp", "pool.ntp.org", 201},
		{"ntp", "ntp.example.com:123", 201},
		{"ntp", "https://ntp.example.com", 400},
		{"ntp", "bad target", 400},
		{"snmp", "udp://switch.example:161/1.3.6.1.2.1.1.3.0?community=public", 201},
		{"snmp", "udp://switch.example:161/", 400},
		{"snmp", "switch.example", 400},
		{"snmp", "bad target", 400},
		{"browser", "https://example.com/checkout", 201},
		{"browser", "ftp://example.com", 400},
	} {
		body := fmt.Sprintf(`{"name":"Protocol check","type":%q,"target":%q,"intervalSeconds":60}`, tc.kind, tc.target)
		w, _ := ts.do(http.MethodPost, "/api/v1/monitors", body, headers, owner)
		if w.Code != tc.want {
			t.Errorf("%s %s: got %d, want %d: %s", tc.kind, tc.target, w.Code, tc.want, w.Body)
		}
	}
}

func TestCreateSNMPMonitorNeedsOIDFromTargetOrConfig(t *testing.T) {
	ts := newTestServer(t)
	owner := setupOwner(t, ts)
	headers := map[string]string{"X-Crowsnest-CSRF": cookieNamed(owner, csrfCookieName).Value}
	// Plain host without config.oid is rejected.
	w, body := ts.do(http.MethodPost, "/api/v1/monitors", `{"name":"Switch","type":"snmp","target":"switch.example","intervalSeconds":60}`, headers, owner)
	if w.Code != http.StatusBadRequest || errorString(body) != "invalid_config" {
		t.Fatalf("snmp without OID = %d %s, want 400 invalid_config", w.Code, w.Body.String())
	}
	// Plain host plus config.oid/community is accepted.
	w, _ = ts.do(http.MethodPost, "/api/v1/monitors", `{"name":"Switch","type":"snmp","target":"switch.example","intervalSeconds":60,"config":{"oid":"1.3.6.1.2.1.1.3.0","community":"public"}}`, headers, owner)
	if w.Code != http.StatusCreated {
		t.Fatalf("snmp host+config = %d %s, want 201", w.Code, w.Body.String())
	}
	// Invalid OID is rejected.
	w, _ = ts.do(http.MethodPost, "/api/v1/monitors", `{"name":"Switch","type":"snmp","target":"switch.example","intervalSeconds":60,"config":{"oid":"not-an-oid"}}`, headers, owner)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("snmp bad OID = %d %s, want 400", w.Code, w.Body.String())
	}
}

func TestCheckMonitorNowQueuesJob(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	if _, err := pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'uptime'`); err != nil {
		t.Fatal(err)
	}
	q := jobs.NewQueue(pool)
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st, Queue: q})}
	cookies := setupOwner(t, ts)
	m, err := st.CreateMonitor(t.Context(), store.Monitor{
		Name: "Database check", Type: "postgres", Target: "APP", IntervalSeconds: 60, TimeoutSeconds: 5,
	})
	if err != nil {
		t.Fatal(err)
	}
	w, _ := ts.do(http.MethodPost, "/api/v1/monitors/"+m.ID+"/check", "", map[string]string{
		"X-Crowsnest-CSRF": cookieNamed(cookies, csrfCookieName).Value,
	}, cookies)
	if w.Code != http.StatusAccepted {
		t.Fatalf("check: %d %s", w.Code, w.Body)
	}
	job, err := q.Claim(t.Context(), "test")
	if err != nil || job.Kind != "monitor.check" || !strings.Contains(string(job.Payload), m.ID) {
		t.Fatalf("unexpected job: %+v, %v", job, err)
	}
}

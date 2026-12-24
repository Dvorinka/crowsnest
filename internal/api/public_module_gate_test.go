package api

import (
	"fmt"
	"net/http"
	"strings"
	"testing"
)

func setProjectModule(t *testing.T, ts testServer, module string, enabled bool) {
	t.Helper()
	if _, err := ts.pool.Exec(t.Context(), `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default', $1, $2, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = EXCLUDED.enabled`, module, enabled); err != nil {
		t.Fatalf("set module %s enabled=%v: %v", module, enabled, err)
	}
}

func deleteProjectModule(t *testing.T, ts testServer, module string) {
	t.Helper()
	if _, err := ts.pool.Exec(t.Context(), `DELETE FROM project_module WHERE project_id = 'proj_default' AND module = $1`, module); err != nil {
		t.Fatalf("delete module %s: %v", module, err)
	}
}

func TestPublicRoutesRespectModuleGate(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	ts.pool = pool
	pushToken := "gate-push-token-1234567890"
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO status_pages (id, slug, title, groups, project_id) VALUES
			('stp_gate', 'gate-status', 'Gate Status', '[{"name":"Core","monitorIds":["mon_a"]}]'::jsonb, 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO monitors (id, name, type, target, config, status, interval_seconds, timeout_seconds, project_id) VALUES
			('mon_push_gate', 'Push gate', 'push', '', $1, 'up', 60, 5, 'proj_default')`,
		fmt.Sprintf(`{"pushToken":%q}`, pushToken)); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id) VALUES
			('dom_expiry_gate', 'expiry-gate.com', 'expiry-gate.com', 'expiry-gate.com', 'token-expiry', 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	keyToken := createTenancyKeyForTest(t, ts, cookies, "proj_default", "calendar:read", "metrics:read")

	type check struct {
		name   string
		module string
		call   func(t *testing.T) (int, string)
		onOK   func(code int, body string) bool
		offOK  func(code int, body string) bool
	}
	checks := []check{
		{
			name: "public status page", module: "status_pages",
			call: func(t *testing.T) (int, string) {
				w, _ := ts.do(http.MethodGet, "/api/v1/public/status/gate-status", "", nil, nil)
				return w.Code, w.Body.String()
			},
			onOK: func(code int, body string) bool {
				return code == http.StatusOK && strings.Contains(body, "Gate Status")
			},
			offOK: func(code int, body string) bool { return code == http.StatusNotFound },
		},
		{
			name: "status badge", module: "status_pages",
			call: func(t *testing.T) (int, string) {
				w, _ := ts.do(http.MethodGet, "/api/v1/public/badge/status/gate-status", "", nil, nil)
				return w.Code, w.Body.String()
			},
			onOK:  func(code int, body string) bool { return code == http.StatusOK && !strings.Contains(body, "not found") },
			offOK: func(code int, body string) bool { return code == http.StatusOK && strings.Contains(body, "not found") },
		},
		{
			name: "monitor badge", module: "uptime",
			call: func(t *testing.T) (int, string) {
				w, _ := ts.do(http.MethodGet, "/api/v1/public/badge/monitor/mon_a", "", nil, nil)
				return w.Code, w.Body.String()
			},
			onOK:  func(code int, body string) bool { return code == http.StatusOK && !strings.Contains(body, "not found") },
			offOK: func(code int, body string) bool { return code == http.StatusOK && strings.Contains(body, "not found") },
		},
		{
			name: "push heartbeat", module: "uptime",
			call: func(t *testing.T) (int, string) {
				w, _ := ts.do(http.MethodPost, "/api/v1/push/"+pushToken, "", nil, nil)
				return w.Code, w.Body.String()
			},
			onOK:  func(code int, body string) bool { return code == http.StatusOK },
			offOK: func(code int, body string) bool { return code == http.StatusNotFound },
		},
		{
			name: "calendar token feed", module: "uptime",
			call: func(t *testing.T) (int, string) {
				w, _ := ts.do(http.MethodGet, "/api/v1/calendar.ics?token="+keyToken, "", nil, nil)
				return w.Code, w.Body.String()
			},
			onOK: func(code int, body string) bool {
				return code == http.StatusOK && strings.Contains(body, "BEGIN:VCALENDAR")
			},
			offOK: func(code int, body string) bool {
				return code == http.StatusForbidden && strings.Contains(body, "module_disabled")
			},
		},
		{
			name: "domain expiry badge", module: "domains",
			call: func(t *testing.T) (int, string) {
				w, _ := ts.do(http.MethodGet, "/api/v1/public/badge/expiry/expiry-gate.com", "", nil, nil)
				return w.Code, w.Body.String()
			},
			onOK: func(code int, body string) bool {
				return code == http.StatusOK && !strings.Contains(body, "not tracked")
			},
			offOK: func(code int, body string) bool {
				return code == http.StatusOK && strings.Contains(body, "not tracked")
			},
		},
		{
			name: "metrics scrape endpoint", module: "metrics",
			call: func(t *testing.T) (int, string) {
				w, _ := ts.do(http.MethodGet, "/metrics", "", map[string]string{"Authorization": "Bearer " + keyToken}, nil)
				return w.Code, w.Body.String()
			},
			onOK: func(code int, body string) bool {
				return code == http.StatusOK && strings.Contains(body, "crowsnest_info")
			},
			offOK: func(code int, body string) bool {
				return code == http.StatusForbidden && strings.Contains(body, "metrics module is disabled")
			},
		},
	}
	for _, c := range checks {
		t.Run(c.name, func(t *testing.T) {
			setProjectModule(t, ts, c.module, false)
			if code, body := c.call(t); !c.offOK(code, body) {
				t.Errorf("disabled %s: status=%d body=%s", c.module, code, body)
			}
			deleteProjectModule(t, ts, c.module)
			if code, body := c.call(t); !c.offOK(code, body) {
				t.Errorf("missing %s: status=%d body=%s", c.module, code, body)
			}
			setProjectModule(t, ts, c.module, true)
			if code, body := c.call(t); !c.onOK(code, body) {
				t.Errorf("enabled %s: status=%d body=%s", c.module, code, body)
			}
		})
	}
}

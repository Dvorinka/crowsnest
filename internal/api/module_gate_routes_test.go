package api

import (
	"net/http"
	"testing"
)

type gatedRoute struct{ method, path, module string }

var gatedRoutes = []gatedRoute{
	{"GET", "/api/v1/domains", "domains"},
	{"POST", "/api/v1/domains", "domains"},
	{"GET", "/api/v1/domains/missing", "domains"},
	{"GET", "/api/v1/domains/missing/favicon", "domains"},
	{"PATCH", "/api/v1/domains/missing", "domains"},
	{"DELETE", "/api/v1/domains/missing", "domains"},
	{"POST", "/api/v1/domains/missing/refresh", "domains"},
	{"POST", "/api/v1/domains/missing/verify", "domains"},
	{"GET", "/api/v1/domains/missing/subdomains", "domains"},
	{"POST", "/api/v1/domains/missing/subdomains/discover", "domains"},
	{"DELETE", "/api/v1/domains/missing/subdomains/missing", "domains"},
	{"GET", "/api/v1/domains/missing/screenshots", "domains"},
	{"POST", "/api/v1/domains/missing/screenshots", "domains"},
	{"GET", "/api/v1/domains/missing/screenshots/missing", "domains"},
	{"DELETE", "/api/v1/domains/missing/screenshots/missing", "domains"},
	{"GET", "/api/v1/changes", "domains"},
	{"GET", "/api/v1/export", "domains"},
	{"POST", "/api/v1/import/uptime-kuma", "uptime"},
	{"GET", "/api/v1/monitors", "uptime"},
	{"POST", "/api/v1/monitors", "uptime"},
	{"GET", "/api/v1/monitors/missing", "uptime"},
	{"PATCH", "/api/v1/monitors/missing", "uptime"},
	{"DELETE", "/api/v1/monitors/missing", "uptime"},
	{"POST", "/api/v1/monitors/missing/check", "uptime"},
	{"POST", "/api/v1/monitors/missing/pause", "uptime"},
	{"POST", "/api/v1/monitors/missing/resume", "uptime"},
	{"GET", "/api/v1/incidents", "uptime"},
	{"GET", "/api/v1/incidents/missing", "uptime"},
	{"POST", "/api/v1/incidents/missing/events", "uptime"},
	{"GET", "/api/v1/calendar", "uptime"},
	{"GET", "/api/v1/maintenance-windows", "uptime"},
	{"POST", "/api/v1/maintenance-windows", "uptime"},
	{"DELETE", "/api/v1/maintenance-windows/missing", "uptime"},
	{"GET", "/api/v1/status-pages", "status_pages"},
	{"GET", "/api/v1/status-pages/missing", "status_pages"},
	{"PUT", "/api/v1/status-pages/missing", "status_pages"},
	{"GET", "/api/v1/hosts", "hosts"},
	{"POST", "/api/v1/hosts", "hosts"},
	{"GET", "/api/v1/hosts/missing", "hosts"},
	{"PATCH", "/api/v1/hosts/missing", "hosts"},
	{"DELETE", "/api/v1/hosts/missing", "hosts"},
	{"POST", "/api/v1/hosts/missing/rotate-token", "hosts"},
	{"GET", "/api/v1/hosts/containers", "hosts"},
	{"GET", "/api/v1/hosts/heatmap", "hosts"},
	{"POST", "/api/v1/hosts/default-alerts", "hosts"},
	{"GET", "/api/v1/query", "metrics"},
	{"POST", "/api/v1/query", "metrics"},
	{"GET", "/api/v1/query_range", "metrics"},
	{"POST", "/api/v1/query_range", "metrics"},
	{"GET", "/api/v1/series", "metrics"},
	{"POST", "/api/v1/series", "metrics"},
	{"GET", "/api/v1/labels", "metrics"},
	{"POST", "/api/v1/labels", "metrics"},
	{"GET", "/api/v1/label/missing/values", "metrics"},
	{"GET", "/api/v1/metadata", "metrics"},
	{"GET", "/api/v1/metrics/cardinality", "metrics"},
	{"GET", "/api/v1/metrics/targets", "metrics"},
	{"POST", "/api/v1/metrics/targets", "metrics"},
	{"PATCH", "/api/v1/metrics/targets/missing", "metrics"},
	{"DELETE", "/api/v1/metrics/targets/missing", "metrics"},
	{"POST", "/api/v1/metrics/targets/missing/scrape", "metrics"},
	{"GET", "/api/v1/metrics/alerts", "metrics"},
	{"POST", "/api/v1/metrics/alerts", "metrics"},
	{"PATCH", "/api/v1/metrics/alerts/missing", "metrics"},
	{"DELETE", "/api/v1/metrics/alerts/missing", "metrics"},
	{"POST", "/api/v1/metrics/alerts/missing/evaluate", "metrics"},
	{"POST", "/api/v1/import/prometheus", "metrics"},
	{"GET", "/api/v1/probes", "uptime"},
	{"DELETE", "/api/v1/probes/missing", "uptime"},
	{"GET", "/api/v1/projects/proj_default/conversations", "inbox"},
	{"POST", "/api/v1/projects/proj_default/conversations", "inbox"},
	{"GET", "/api/v1/projects/proj_default/inbox/misses", "inbox"},
	{"GET", "/api/v1/conversations/missing", "inbox"},
	{"GET", "/api/v1/issues", "issues"},
	{"POST", "/api/v1/error-keys", "issues"},
	{"GET", "/api/v1/issues/missing/attachments", "issues"},
	{"GET", "/api/v1/attachments/missing", "issues"},
	{"GET", "/api/v1/error-rules", "issues"},
	{"POST", "/api/v1/error-rules", "issues"},
	{"GET", "/api/v1/logs", "logs"},
	{"GET", "/api/v1/traces", "traces"},
	{"GET", "/api/v1/traces/missing", "traces"},
	{"GET", "/api/v1/service-map", "traces"},
	{"GET", "/api/v1/dashboards", "metrics"},
	{"GET", "/api/v1/dashboards/missing", "metrics"},
	{"GET", "/api/v1/dashboard-builtins", "metrics"},
	{"GET", "/api/v1/analytics/overview", "analytics"},
	{"GET", "/api/v1/analytics/trends", "analytics"},
	{"GET", "/api/v1/analytics/funnels", "analytics"},
	{"GET", "/api/v1/analytics/retention", "analytics"},
	{"GET", "/api/v1/analytics/persons", "analytics"},
	{"POST", "/api/v1/analytics/delete", "analytics"},
	{"GET", "/api/v1/sessions", "sessions"},
	{"GET", "/api/v1/sessions/missing", "sessions"},
}

func TestModuleGateCoversEveryGatedManagementRoute(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	for _, route := range gatedRoutes {
		name := route.module + " " + route.method + " " + route.path
		t.Run(name, func(t *testing.T) {
			headers := map[string]string{}
			body := ""
			if route.method != http.MethodGet {
				headers["X-Crowsnest-CSRF"] = csrf
				body = "{}"
			}
			call := func() (int, string) {
				w, decoded := ts.do(route.method, route.path, body, headers, cookies)
				return w.Code, errorString(decoded)
			}
			t.Cleanup(func() {
				_, _ = ts.pool.Exec(t.Context(), `
					INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
					VALUES ('proj_default', $1, true, '{}'::jsonb, 90)
					ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`, route.module)
			})

			if _, err := ts.pool.Exec(t.Context(), `
				INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
				VALUES ('proj_default', $1, false, '{}'::jsonb, 90)
				ON CONFLICT (project_id, module) DO UPDATE SET enabled = false`, route.module); err != nil {
				t.Fatal(err)
			}
			if code, errCode := call(); code != http.StatusForbidden || errCode != "module_disabled" {
				t.Errorf("disabled module: status = %d code = %q, want 403 module_disabled", code, errCode)
			}

			if _, err := ts.pool.Exec(t.Context(), `DELETE FROM project_module WHERE project_id = 'proj_default' AND module = $1`, route.module); err != nil {
				t.Fatal(err)
			}
			if code, errCode := call(); code != http.StatusForbidden || errCode != "module_disabled" {
				t.Errorf("missing module: status = %d code = %q, want 403 module_disabled", code, errCode)
			}

			if _, err := ts.pool.Exec(t.Context(), `
				INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
				VALUES ('proj_default', $1, true, '{}'::jsonb, 90)`, route.module); err != nil {
				t.Fatal(err)
			}
			code, errCode := call()
			if code == http.StatusForbidden && errCode == "module_disabled" {
				t.Errorf("enabled module still returned 403 module_disabled")
			}
		})
	}
}

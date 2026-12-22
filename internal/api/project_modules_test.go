package api

import (
	"net/http"
	"testing"
)

func errorString(body map[string]any) string {
	errObj, ok := body["error"].(map[string]any)
	if !ok {
		return ""
	}
	code, _ := errObj["code"].(string)
	return code
}

func TestProjectModulesAPI(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)

	// Enable the uptime module for proj_default via SQL (as an admin would).
	if _, err := ts.pool.Exec(t.Context(), `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'uptime'`); err != nil {
		t.Fatalf("enable uptime module: %v", err)
	}

	// Create an API key with monitors:read and monitors:write scope for proj_default.
	csrf := cookieNamed(cookies, csrfCookieName).Value
	w, keyResp := ts.do(http.MethodPost, "/api/v1/api-keys",
		`{"name":"test key","scopes":["monitors:read","monitors:write"],"projectId":"proj_default"}`,
		map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create API key: %d %s", w.Code, w.Body.String())
	}
	token := keyResp["token"].(string)
	auth := map[string]string{"Authorization": "Bearer " + token}

	// List modules.
	w, body := ts.do(http.MethodGet, "/api/v1/project-modules", "", auth, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("list modules: %d %s", w.Code, w.Body.String())
	}
	modules, ok := body["modules"].([]any)
	if !ok || len(modules) != 11 {
		t.Fatalf("expected 11 modules, got %#v", body["modules"])
	}

	// Get one module via list filtering (no single-get route).
	var uptime map[string]any
	for _, m := range modules {
		mm := m.(map[string]any)
		if mm["module"] == "uptime" {
			uptime = mm
			break
		}
	}
	if uptime == nil {
		t.Fatal("uptime module not found in list")
	}
	if uptime["enabled"] != true {
		t.Errorf("uptime enabled = %v, want true", uptime["enabled"])
	}

	// PATCH: disable uptime.
	w, body = ts.do(http.MethodPatch, "/api/v1/project-modules/uptime",
		`{"enabled":false}`, auth, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("patch uptime disable: %d %s", w.Code, w.Body.String())
	}
	if body["enabled"] != false {
		t.Errorf("uptime enabled after disable = %v, want false", body["enabled"])
	}

	// PATCH: re-enable with settings and retention.
	w, body = ts.do(http.MethodPatch, "/api/v1/project-modules/uptime",
		`{"enabled":true,"settings":{"probeRegions":["eu-west"]},"retentionDays":30}`, auth, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("patch uptime update: %d %s", w.Code, w.Body.String())
	}
	if body["enabled"] != true {
		t.Errorf("uptime enabled after re-enable = %v, want true", body["enabled"])
	}
	settings, ok := body["settings"].(map[string]any)
	if !ok {
		t.Fatalf("settings not an object: %#v", body["settings"])
	}
	regions, ok := settings["probeRegions"].([]any)
	if !ok || len(regions) != 1 || regions[0] != "eu-west" {
		t.Errorf("settings probeRegions = %v, want [eu-west]", settings["probeRegions"])
	}
	if body["retentionDays"] != float64(30) {
		t.Errorf("retentionDays = %v, want 30", body["retentionDays"])
	}

	// PATCH omitting retentionDays preserves existing retention (30).
	w, body = ts.do(http.MethodPatch, "/api/v1/project-modules/uptime",
		`{"enabled":true}`, auth, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("patch uptime omit retention: %d %s", w.Code, w.Body.String())
	}
	if body["retentionDays"] != float64(30) {
		t.Errorf("retentionDays after omit = %v, want 30", body["retentionDays"])
	}

	// PATCH unknown module -> 404.
	w, _ = ts.do(http.MethodPatch, "/api/v1/project-modules/nope",
		`{"enabled":true}`, auth, nil)
	if w.Code != http.StatusNotFound {
		t.Errorf("patch unknown module: %d, want 404", w.Code)
	}

	// PATCH invalid retention -> 400.
	w, _ = ts.do(http.MethodPatch, "/api/v1/project-modules/uptime",
		`{"retentionDays":99999}`, auth, nil)
	if w.Code != http.StatusBadRequest {
		t.Errorf("patch invalid retention: %d, want 400", w.Code)
	}

	// No auth -> 401.
	w, _ = ts.do(http.MethodGet, "/api/v1/project-modules", "", nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("list without auth: %d, want 401", w.Code)
	}

	// Read-only scope (monitors:read) cannot PATCH -> 403.
	w, keyRespRO := ts.do(http.MethodPost, "/api/v1/api-keys",
		`{"name":"ro key","scopes":["monitors:read"],"projectId":"proj_default"}`,
		map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create RO key: %d %s", w.Code, w.Body.String())
	}
	authRO := map[string]string{"Authorization": "Bearer " + keyRespRO["token"].(string)}
	w, _ = ts.do(http.MethodPatch, "/api/v1/project-modules/uptime",
		`{"enabled":true}`, authRO, nil)
	if w.Code != http.StatusForbidden {
		t.Errorf("patch with read scope: %d, want 403", w.Code)
	}
}

func TestProjectModuleDisabledReturns403(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	if _, err := ts.pool.Exec(t.Context(), `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module = 'uptime'`); err != nil {
		t.Fatalf("disable uptime: %v", err)
	}

	w, keyResp := ts.do(http.MethodPost, "/api/v1/api-keys",
		`{"name":"read key","scopes":["monitors:read"],"projectId":"proj_default"}`,
		map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", w.Code, w.Body.String())
	}
	auth := map[string]string{"Authorization": "Bearer " + keyResp["token"].(string)}

	// Disabled row on an existing authenticated route.
	w, body := ts.do(http.MethodGet, "/api/v1/monitors", "", auth, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("GET /monitors with uptime disabled: %d %s, want 403", w.Code, w.Body.String())
	}
	if code := errorString(body); code != "module_disabled" {
		t.Errorf("disabled module error code = %q, want module_disabled", code)
	}

	// Missing row is also disabled, not a 500 or an open gate.
	if _, err := ts.pool.Exec(t.Context(), `DELETE FROM project_module WHERE project_id = 'proj_default' AND module = 'uptime'`); err != nil {
		t.Fatalf("delete uptime module: %v", err)
	}
	w, body = ts.do(http.MethodGet, "/api/v1/monitors", "", auth, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("GET /monitors with uptime row missing: %d %s, want 403", w.Code, w.Body.String())
	}
	if code := errorString(body); code != "module_disabled" {
		t.Errorf("missing module error code = %q, want module_disabled", code)
	}

	// Re-enabling restores the route.
	if _, err := ts.pool.Exec(t.Context(), `INSERT INTO project_module (project_id, module, enabled, settings) VALUES ('proj_default', 'uptime', true, '{}'::jsonb)`); err != nil {
		t.Fatalf("re-enable uptime: %v", err)
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/monitors", "", auth, nil)
	if w.Code != http.StatusOK {
		t.Errorf("GET /monitors after re-enable: %d, want 200", w.Code)
	}
}

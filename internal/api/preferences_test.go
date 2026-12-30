package api

import (
	"net/http"
	"testing"
)

func TestPreferencesNewPersonDefaultsSaveUpdateAndReset(t *testing.T) {
	ts := newTestServer(t)
	owner := setupOwner(t, ts)
	csrf := cookieNamed(owner, csrfCookieName).Value
	mutate := map[string]string{"X-Crowsnest-CSRF": csrf}

	w, body := ts.do(http.MethodGet, "/api/v1/me/preferences", "", nil, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("default prefs: status = %d body = %s", w.Code, w.Body.String())
	}
	if body["spacing"] != "comfortable" {
		t.Errorf("default spacing = %v", body["spacing"])
	}
	if _, saved := body["updatedAt"]; saved {
		t.Errorf("new person has updatedAt = %v, want absent", body["updatedAt"])
	}
	order, _ := body["homeOrder"].([]any)
	if len(order) != 5 || order[0] != "totals" || order[4] != "changes" {
		t.Errorf("default homeOrder = %#v", body["homeOrder"])
	}

	put := `{"spacing":"compact","homeOrder":["focus","totals","unknown"],"homeHidden":["sites","sites"],"pinnedNav":["hosts","hosts",""],"thresholds":{"default":{"cpuPercent":85},"tags":{"prod":{"diskPercent":90}},"hosts":{"host_1":{"memoryPercent":75}}}}`
	w, body = ts.do(http.MethodPut, "/api/v1/me/preferences", put, mutate, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("put prefs: status = %d body = %s", w.Code, w.Body.String())
	}
	if body["spacing"] != "compact" {
		t.Errorf("saved spacing = %v", body["spacing"])
	}
	order, _ = body["homeOrder"].([]any)
	if len(order) != 5 || order[0] != "focus" || order[1] != "totals" || order[2] != "sites" || order[4] != "changes" {
		t.Errorf("normalized homeOrder = %#v", body["homeOrder"])
	}
	hidden, _ := body["homeHidden"].([]any)
	if len(hidden) != 1 || hidden[0] != "sites" {
		t.Errorf("homeHidden = %#v", body["homeHidden"])
	}
	pinned, _ := body["pinnedNav"].([]any)
	if len(pinned) != 1 || pinned[0] != "hosts" {
		t.Errorf("pinnedNav = %#v", body["pinnedNav"])
	}
	if body["updatedAt"] == nil {
		t.Error("saved prefs have no updatedAt")
	}
	thresholds, _ := body["thresholds"].(map[string]any)
	def, _ := thresholds["default"].(map[string]any)
	if def["cpuPercent"] != float64(85) {
		t.Errorf("thresholds.default = %#v", thresholds["default"])
	}

	w, body = ts.do(http.MethodGet, "/api/v1/me/preferences", "", nil, owner)
	if w.Code != http.StatusOK || body["spacing"] != "compact" {
		t.Fatalf("get saved prefs: status = %d body = %s", w.Code, w.Body.String())
	}
	w, body = ts.do(http.MethodGet, "/api/v1/export?format=json", "", nil, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("export with prefs: status = %d body = %s", w.Code, w.Body.String())
	}
	exported, ok := body["preferences"].(map[string]any)
	if !ok || exported["spacing"] != "compact" {
		t.Errorf("export preferences = %#v, want saved compact spacing", body["preferences"])
	}

	w, body = ts.do(http.MethodPut, "/api/v1/me/preferences", `{"reset":true}`, mutate, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("reset prefs: status = %d body = %s", w.Code, w.Body.String())
	}
	if body["spacing"] != "comfortable" {
		t.Errorf("reset spacing = %v", body["spacing"])
	}
	if _, saved := body["updatedAt"]; saved {
		t.Errorf("reset still has updatedAt = %v", body["updatedAt"])
	}
	w, body = ts.do(http.MethodGet, "/api/v1/me/preferences", "", nil, owner)
	if w.Code != http.StatusOK || body["spacing"] != "comfortable" {
		t.Errorf("get after reset: status = %d body = %s", w.Code, w.Body.String())
	}
	pinned, _ = body["pinnedNav"].([]any)
	if len(pinned) != 0 {
		t.Errorf("pinnedNav after reset = %#v", body["pinnedNav"])
	}
}

func TestPreferencesArePerUserAndPerProject(t *testing.T) {
	ts := newTestServer(t)
	owner := setupOwner(t, ts)
	csrf := cookieNamed(owner, csrfCookieName).Value
	mutate := map[string]string{"X-Crowsnest-CSRF": csrf}

	w, _ := ts.do(http.MethodPut, "/api/v1/me/preferences", `{"spacing":"compact","pinnedNav":["hosts"]}`, mutate, owner)
	if w.Code != http.StatusOK {
		t.Fatalf("owner put prefs: %d %s", w.Code, w.Body.String())
	}

	// A second person starts from the defaults, never from the owner's layout.
	w, _ = ts.do(http.MethodPost, "/api/v1/users", `{"name":"Viewer","email":"viewer@example.com","password":"correct horse battery","role":"viewer"}`, mutate, owner)
	if w.Code != http.StatusCreated {
		t.Fatalf("create viewer: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPost, "/api/v1/auth/login", `{"email":"viewer@example.com","password":"correct horse battery"}`, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("viewer login: %d %s", w.Code, w.Body.String())
	}
	viewer := w.Result().Cookies()
	viewerCSRF := cookieNamed(viewer, csrfCookieName).Value

	w, body := ts.do(http.MethodGet, "/api/v1/me/preferences", "", nil, viewer)
	if w.Code != http.StatusOK {
		t.Fatalf("viewer get prefs: %d %s", w.Code, w.Body.String())
	}
	if body["spacing"] != "comfortable" {
		t.Errorf("new person spacing = %v, want comfortable (not the owner's compact)", body["spacing"])
	}
	pinned, _ := body["pinnedNav"].([]any)
	if len(pinned) != 0 {
		t.Errorf("new person pinnedNav = %#v, want empty", body["pinnedNav"])
	}
	// A viewer still saves their own layout.
	w, body = ts.do(http.MethodPut, "/api/v1/me/preferences", `{"spacing":"compact"}`, map[string]string{"X-Crowsnest-CSRF": viewerCSRF}, viewer)
	if w.Code != http.StatusOK || body["spacing"] != "compact" {
		t.Errorf("viewer put prefs: status = %d body = %s", w.Code, w.Body.String())
	}

	// The owner's copy is unchanged.
	w, body = ts.do(http.MethodGet, "/api/v1/me/preferences", "", nil, owner)
	if w.Code != http.StatusOK || body["spacing"] != "compact" {
		t.Errorf("owner prefs after viewer save: %d %s", w.Code, w.Body.String())
	}
	pinned, _ = body["pinnedNav"].([]any)
	if len(pinned) != 1 || pinned[0] != "hosts" {
		t.Errorf("owner pinnedNav = %#v, want [hosts]", body["pinnedNav"])
	}

	// The same person gets independent preferences in another project.
	_, _, ten, tenOwner := newTenancyIsolationServer(t)
	tenCSRF := cookieNamed(tenOwner, csrfCookieName).Value
	tenHeaders := func(project string) map[string]string {
		h := tenancyProjectHeader(project)
		h["X-Crowsnest-CSRF"] = tenCSRF
		return h
	}
	w, body = ten.do(http.MethodPut, "/api/v1/me/preferences", `{"spacing":"compact"}`, tenHeaders("proj_default"), tenOwner)
	if w.Code != http.StatusOK {
		t.Fatalf("put prefs in default project: %d %s", w.Code, w.Body.String())
	}
	w, body = ten.do(http.MethodGet, "/api/v1/me/preferences", "", tenancyProjectHeader("proj_b"), tenOwner)
	if w.Code != http.StatusOK {
		t.Fatalf("get prefs in project B: %d %s", w.Code, w.Body.String())
	}
	if body["spacing"] != "comfortable" {
		t.Errorf("project B spacing = %v, want default comfortable", body["spacing"])
	}
	w, body = ten.do(http.MethodPut, "/api/v1/me/preferences", `{"spacing":"compact","pinnedNav":["sites"]}`, tenHeaders("proj_b"), tenOwner)
	if w.Code != http.StatusOK {
		t.Fatalf("put prefs in project B: %d %s", w.Code, w.Body.String())
	}
	w, body = ten.do(http.MethodGet, "/api/v1/me/preferences", "", tenancyProjectHeader("proj_default"), tenOwner)
	if w.Code != http.StatusOK {
		t.Fatalf("get prefs in default project: %d %s", w.Code, w.Body.String())
	}
	pinned, _ = body["pinnedNav"].([]any)
	if len(pinned) != 0 {
		t.Errorf("default project pinnedNav = %#v, want unchanged empty", body["pinnedNav"])
	}
}

func TestPreferencesValidation(t *testing.T) {
	ts := newTestServer(t)
	owner := setupOwner(t, ts)
	csrf := cookieNamed(owner, csrfCookieName).Value
	mutate := map[string]string{"X-Crowsnest-CSRF": csrf}
	for _, tc := range []struct {
		name string
		body string
	}{
		{"invalid spacing", `{"spacing":"dense"}`},
		{"threshold out of range", `{"thresholds":{"default":{"cpuPercent":200}}}`},
		{"malformed", `{`},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, body := ts.do(http.MethodPut, "/api/v1/me/preferences", tc.body, mutate, owner)
			if w.Code != http.StatusBadRequest {
				t.Fatalf("status = %d body = %s, want 400", w.Code, w.Body.String())
			}
			if errorString(body) == "" {
				t.Errorf("error code missing: %#v", body)
			}
		})
	}
	// Writes need the session CSRF token.
	w, _ := ts.do(http.MethodPut, "/api/v1/me/preferences", `{"spacing":"compact"}`, nil, owner)
	if w.Code != http.StatusForbidden {
		t.Errorf("put without CSRF status = %d, want 403", w.Code)
	}
}

package api

import (
	"net/http"
	"testing"
)

func TestScrapeDiscoveriesAreProjectScopedAndValidated(t *testing.T) {
	_, _, ts, cookies := newTenancyIsolationServer(t)
	csrf := tenancyCSRF(cookies)["X-Crowsnest-CSRF"]
	write := func(project string) map[string]string {
		h := tenancyProjectHeader(project)
		h["X-Crowsnest-CSRF"] = csrf
		return h
	}
	body := `{"name":"local files","kind":"file","job":"nodes","config":{"paths":["/var/tmp/crowsnest-sd/nodes.json"]},"labels":{"team":"core"},"relabel":[{"action":"replace","sourceLabels":["__address__"],"targetLabel":"cluster","regex":".*","replacement":"prod"}]}`
	w, created := ts.do(http.MethodPost, "/api/v1/metrics/discoveries", body, write("proj_default"), cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create discovery: %d %s", w.Code, w.Body.String())
	}
	id, _ := created["id"].(string)
	if id == "" || created["kind"] != "file" || created["job"] != "nodes" || created["intervalSeconds"] != float64(30) {
		t.Fatalf("created discovery = %#v", created)
	}
	w, list := ts.do(http.MethodGet, "/api/v1/metrics/discoveries", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK || len(list["discoveries"].([]any)) != 1 {
		t.Fatalf("default discoveries = %d %s", w.Code, w.Body.String())
	}
	w, list = ts.do(http.MethodGet, "/api/v1/metrics/discoveries", "", tenancyProjectHeader("proj_b"), cookies)
	if w.Code != http.StatusOK || len(list["discoveries"].([]any)) != 0 {
		t.Fatalf("project B saw default discovery: %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodPatch, "/api/v1/metrics/discoveries/"+id, `{"name":"cross"}`, write("proj_b"), cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign patch = %d, want 404", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/metrics/discoveries/"+id, "", write("proj_b"), cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("foreign delete = %d, want 404", w.Code)
	}
	// Relative paths and unknown kinds are rejected at the API boundary.
	for _, bad := range []string{
		`{"name":"relative","kind":"file","job":"nodes","config":{"paths":["nodes.json"]}}`,
		`{"name":"bad kind","kind":"etcd","job":"nodes","config":{"paths":["/var/tmp/x"]}}`,
		`{"name":"bad dns","kind":"dns","job":"nodes","config":{"names":["a.example"],"recordType":"MX"}}`,
		`{"name":"bad relabel","kind":"file","job":"nodes","config":{"paths":["/var/tmp/x"]},"relabel":[{"action":"explode"}]}`,
	} {
		w, _ := ts.do(http.MethodPost, "/api/v1/metrics/discoveries", bad, write("proj_default"), cookies)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid discovery accepted: %d %s", w.Code, w.Body.String())
		}
	}
	// A second discovery cannot reuse the first name; a valid update keeps scope.
	w, _ = ts.do(http.MethodPost, "/api/v1/metrics/discoveries", body, write("proj_default"), cookies)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate discovery = %d %s, want 409", w.Code, w.Body.String())
	}
	w, updated := ts.do(http.MethodPatch, "/api/v1/metrics/discoveries/"+id, `{"timeoutSeconds":15,"enabled":false}`, write("proj_default"), cookies)
	if w.Code != http.StatusOK || updated["timeoutSeconds"] != float64(15) || updated["enabled"] != false {
		t.Fatalf("update discovery = %d %s", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/metrics/discoveries/"+id, "", write("proj_default"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("delete discovery = %d %s", w.Code, w.Body.String())
	}
}

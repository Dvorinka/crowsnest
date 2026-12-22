package api

import (
	"net/http"
	"testing"
)

func TestWorkspacesAndProjectsAPI(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	// List workspaces: the owner is a member of ws_default.
	w, body := ts.do(http.MethodGet, "/api/v1/workspaces", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("list workspaces: %d %s", w.Code, w.Body.String())
	}
	workspaces, ok := body["workspaces"].([]any)
	if !ok || len(workspaces) == 0 {
		t.Fatalf("expected workspaces, got %#v", body["workspaces"])
	}
	foundDefault := false
	for _, ws := range workspaces {
		wm := ws.(map[string]any)
		if wm["id"] == "ws_default" {
			foundDefault = true
			if wm["role"] != "owner" {
				t.Errorf("ws_default role = %v, want owner", wm["role"])
			}
		}
	}
	if !foundDefault {
		t.Fatal("ws_default not in workspace list")
	}

	// Create a project in ws_default.
	w, body = ts.do(http.MethodPost, "/api/v1/workspaces/ws_default/projects",
		`{"name":"Acme Corp","slug":"acme-corp","workspaceId":"ws_default"}`,
		map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create project: %d %s", w.Code, w.Body.String())
	}
	if body["name"] != "Acme Corp" || body["slug"] != "acme-corp" || body["workspaceId"] != "ws_default" {
		t.Errorf("unexpected created project: %#v", body)
	}
	projectID := body["id"].(string)
	if projectID == "" {
		t.Fatal("create project returned no id")
	}

	// List projects in ws_default.
	w, body = ts.do(http.MethodGet, "/api/v1/workspaces/ws_default/projects", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("list projects: %d %s", w.Code, w.Body.String())
	}
	projects, ok := body["projects"].([]any)
	if !ok || len(projects) != 2 {
		t.Fatalf("expected 2 projects (default + acme), got %d", len(projects))
	}

	// Get the project.
	w, body = ts.do(http.MethodGet, "/api/v1/projects/"+projectID, "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("get project: %d %s", w.Code, w.Body.String())
	}
	if body["name"] != "Acme Corp" {
		t.Errorf("get project name = %v, want Acme Corp", body["name"])
	}

	// Update the project name and slug.
	w, body = ts.do(http.MethodPatch, "/api/v1/projects/"+projectID,
		`{"name":"Acme Updated","slug":"acme-updated"}`,
		map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("update project: %d %s", w.Code, w.Body.String())
	}
	if body["name"] != "Acme Updated" || body["slug"] != "acme-updated" {
		t.Errorf("unexpected updated project: %#v", body)
	}

	// Duplicate slug -> 409 (slug already exists in this workspace).
	w, _ = ts.do(http.MethodPost, "/api/v1/workspaces/ws_default/projects",
		`{"name":"Dup","slug":"acme-updated","workspaceId":"ws_default"}`,
		map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusConflict {
		t.Errorf("duplicate slug: %d, want 409", w.Code)
	}

	// Cross-workspace project creation -> 404 (not a member of ws_nope).
	w, _ = ts.do(http.MethodPost, "/api/v1/workspaces/ws_nope/projects",
		`{"name":"Nope","slug":"nope","workspaceId":"ws_nope"}`,
		map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusNotFound {
		t.Errorf("cross-workspace create: %d, want 404", w.Code)
	}

	// No auth -> 401.
	w, _ = ts.do(http.MethodGet, "/api/v1/workspaces", "", nil, nil)
	if w.Code != http.StatusUnauthorized {
		t.Errorf("list workspaces without auth: %d, want 401", w.Code)
	}

	// Delete the project.
	w, body = ts.do(http.MethodDelete, "/api/v1/projects/"+projectID,
		"", map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("delete project: %d %s", w.Code, w.Body.String())
	}
	if body["ok"] != true {
		t.Errorf("delete project ok = %#v, want true", body)
	}

	// Deleted project is gone.
	w, _ = ts.do(http.MethodGet, "/api/v1/projects/"+projectID, "", nil, cookies)
	if w.Code != http.StatusNotFound {
		t.Errorf("deleted project get: %d, want 404", w.Code)
	}

	// Modules were created for the new project with Core modules enabled by default.
	w, body = ts.do(http.MethodPost, "/api/v1/workspaces/ws_default/projects",
		`{"name":"Mods","slug":"mods","workspaceId":"ws_default"}`,
		map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create mods project: %d %s", w.Code, w.Body.String())
	}
	modsID := body["id"].(string)
	w, body = ts.do(http.MethodGet, "/api/v1/project-modules", "", map[string]string{"X-Crowsnest-Project": modsID}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("list modules for new project: %d %s", w.Code, w.Body.String())
	}
	modules, ok := body["modules"].([]any)
	if !ok || len(modules) != 11 {
		t.Fatalf("expected 11 modules for new project, got %d", len(modules))
	}
	for _, raw := range modules {
		mm := raw.(map[string]any)
		mod := mm["module"].(string)
		want := mod == "uptime" || mod == "domains" || mod == "status_pages"
		if mm["enabled"] != want {
			t.Errorf("new project module %s enabled = %v, want %v", mod, mm["enabled"], want)
		}
	}
	// GET /me reports active workspace/project context.
	w, body = ts.do(http.MethodGet, "/api/v1/me", "", map[string]string{"X-Crowsnest-Project": modsID}, cookies)
	if w.Code != http.StatusOK || body["projectId"] != modsID || body["workspaceId"] != "ws_default" {
		t.Fatalf("GET /me context = %d %#v", w.Code, body)
	}
	// Cleanup.
	ts.do(http.MethodDelete, "/api/v1/projects/"+modsID, "", map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
}

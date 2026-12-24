package api

import (
	"net/http"
	"testing"
)

// Every link the dashboard generates for an entity stays inside the active
// project: entity lists, entity detail links, generated domain/check paths and
// change events do not read or write another project's rows.
func TestEntityGeneratedLinksStayInsideProject(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	if _, err := pool.Exec(t.Context(), `
		INSERT INTO entities (id, project_id, kind, key, name) VALUES
			('ent_dom_dom_a', 'proj_default', 'domain', 'a.example', 'a.example'),
			('ent_mon_mon_a', 'proj_default', 'monitor', 'mon_a', 'Monitor A'),
			('ent_dom_dom_b', 'proj_b', 'domain', 'b.example', 'b.example'),
			('ent_mon_mon_b', 'proj_b', 'monitor', 'mon_b', 'Monitor B');
		INSERT INTO entity_links (project_id, from_id, to_id, kind, source) VALUES
			('proj_default', 'ent_mon_mon_a', 'ent_dom_dom_a', 'checks', 'monitor'),
			('proj_b', 'ent_mon_mon_b', 'ent_dom_dom_b', 'checks', 'monitor');
		INSERT INTO change_events (id, project_id, entity_id, kind, title, environment) VALUES
			('chg_a', 'proj_default', 'ent_mon_mon_a', 'deploy', 'Release A', 'production'),
			('chg_b', 'proj_b', 'ent_mon_mon_b', 'deploy', 'Release B', 'production')`); err != nil {
		t.Fatal(err)
	}
	csrf := tenancyCSRF(cookies)["X-Crowsnest-CSRF"]
	projectWrite := func(project string) map[string]string {
		h := tenancyProjectHeader(project)
		h["X-Crowsnest-CSRF"] = csrf
		return h
	}

	for _, tc := range []struct {
		name, path, project string
		status              int
		check               func(t *testing.T, body map[string]any)
	}{
		{
			name: "default entity list", path: "/api/v1/entities", project: "proj_default", status: http.StatusOK,
			check: func(t *testing.T, body map[string]any) {
				items := body["entities"].([]any)
				if len(items) != 2 {
					t.Fatalf("entities = %#v, want only project A entities", items)
				}
				for _, raw := range items {
					if raw.(map[string]any)["id"] == "ent_mon_mon_b" || raw.(map[string]any)["id"] == "ent_dom_dom_b" {
						t.Fatalf("default entity list leaked %#v", raw)
					}
				}
			},
		},
		{
			name: "project B entity list", path: "/api/v1/entities", project: "proj_b", status: http.StatusOK,
			check: func(t *testing.T, body map[string]any) {
				if items := body["entities"].([]any); len(items) != 2 || items[0].(map[string]any)["id"] != "ent_dom_dom_b" {
					t.Fatalf("project B entities = %#v", items)
				}
			},
		},
		{
			name: "own monitor entity with links and changes", path: "/api/v1/entities/ent_mon_mon_a", project: "proj_default", status: http.StatusOK,
			check: func(t *testing.T, body map[string]any) {
				links := body["links"].([]any)
				if len(links) != 1 || links[0].(map[string]any)["toId"] != "ent_dom_dom_a" {
					t.Fatalf("links = %#v, want only project A domain", links)
				}
				changes := body["changes"].([]any)
				if len(changes) != 1 || changes[0].(map[string]any)["id"] != "chg_a" {
					t.Fatalf("changes = %#v, want only chg_a", changes)
				}
			},
		},
		{
			name: "default list change events", path: "/api/v1/change-events?environment=production", project: "proj_default", status: http.StatusOK,
			check: func(t *testing.T, body map[string]any) {
				changes := body["changes"].([]any)
				if len(changes) != 1 || changes[0].(map[string]any)["id"] != "chg_a" {
					t.Fatalf("changes = %#v, want only chg_a", changes)
				}
			},
		},
		{
			name: "foreign generated domain link", path: "/api/v1/domains/b.example", project: "proj_default", status: http.StatusNotFound,
		},
		{
			name: "foreign generated check link", path: "/api/v1/monitors/mon_b", project: "proj_default", status: http.StatusNotFound,
		},
		{
			name: "foreign monitor entity detail", path: "/api/v1/entities/ent_mon_mon_b", project: "proj_default", status: http.StatusNotFound,
		},
		{
			name: "foreign domain entity detail", path: "/api/v1/entities/ent_dom_dom_b", project: "proj_default", status: http.StatusNotFound,
		},
		{
			name: "reverse foreign monitor detail", path: "/api/v1/monitors/mon_a", project: "proj_b", status: http.StatusNotFound,
		},
		{
			name: "reverse foreign domain detail", path: "/api/v1/domains/a.example", project: "proj_b", status: http.StatusNotFound,
		},
		{
			name: "reverse foreign entity", path: "/api/v1/entities/ent_mon_mon_a", project: "proj_b", status: http.StatusNotFound,
		},
	} {
		t.Run(tc.name, func(t *testing.T) {
			w, body := ts.do(http.MethodGet, tc.path, "", tenancyProjectHeader(tc.project), cookies)
			if w.Code != tc.status {
				t.Fatalf("GET %s as %s = %d, want %d; body = %s", tc.path, tc.project, w.Code, tc.status, w.Body.String())
			}
			if tc.check != nil {
				tc.check(t, body)
			}
		})
	}

	t.Run("foreign entity cannot receive a change event", func(t *testing.T) {
		w, _ := ts.do(http.MethodPost, "/api/v1/change-events", `{"entityId":"ent_mon_mon_b","kind":"deploy","title":"Cross-project"}`, projectWrite("proj_default"), cookies)
		if w.Code != http.StatusNotFound {
			t.Fatalf("status = %d, want 404; body = %s", w.Code, w.Body.String())
		}
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM change_events WHERE title = 'Cross-project'`).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count != 0 {
			t.Fatalf("cross-project change event stored %d times", count)
		}
	})

	t.Run("own entity accepts a change event and isolates it", func(t *testing.T) {
		w, created := ts.do(http.MethodPost, "/api/v1/change-events", `{"entityId":"ent_mon_mon_a","kind":"deploy","title":"Release A2"}`, projectWrite("proj_default"), cookies)
		if w.Code != http.StatusCreated || created["title"] != "Release A2" {
			t.Fatalf("create = %d %s", w.Code, w.Body.String())
		}
		w, body := ts.do(http.MethodGet, "/api/v1/change-events", "", tenancyProjectHeader("proj_b"), cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("project B list = %d %s", w.Code, w.Body.String())
		}
		for _, raw := range body["changes"].([]any) {
			if raw.(map[string]any)["title"] == "Release A2" {
				t.Fatalf("project B saw project A change event %#v", raw)
			}
		}
	})
}

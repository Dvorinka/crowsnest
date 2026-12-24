package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"path/filepath"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

const kumaStatusPagePassword = "never-print-this-password"

func makeKumaStatusPagesSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kuma-status-pages.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	statements := []string{
		`CREATE TABLE monitor (
			id INTEGER PRIMARY KEY, name TEXT, active INTEGER NOT NULL DEFAULT 1,
			interval INTEGER NOT NULL DEFAULT 20, url TEXT, type TEXT,
			maxretries INTEGER NOT NULL DEFAULT 0, upside_down INTEGER NOT NULL DEFAULT 0,
			method TEXT, push_token TEXT
		)`,
		`CREATE TABLE status_page (
			id INTEGER PRIMARY KEY, slug TEXT, title TEXT, description TEXT, icon TEXT,
			theme TEXT, published INTEGER NOT NULL DEFAULT 1, search_engine_index INTEGER,
			show_tags INTEGER, password TEXT, footer_text TEXT, custom_css TEXT,
			show_powered_by INTEGER, google_analytics_tag_id TEXT
		)`,
		`CREATE TABLE "group" (
			id INTEGER PRIMARY KEY, name TEXT, public INTEGER, active INTEGER,
			weight INTEGER, status_page_id INTEGER
		)`,
		`CREATE TABLE monitor_group (
			id INTEGER PRIMARY KEY, monitor_id INTEGER, group_id INTEGER,
			weight INTEGER, send_url INTEGER, custom_url TEXT
		)`,
		`CREATE TABLE incident (id INTEGER PRIMARY KEY, status_page_id INTEGER)`,
		`CREATE TABLE status_page_cname (id INTEGER PRIMARY KEY, status_page_id INTEGER)`,
		`INSERT INTO monitor (id, name, active, interval, url, type, method) VALUES
			(1, 'Site', 1, 60, 'https://www.example.com', 'http', 'GET'),
			(2, 'Push', 0, 60, NULL, 'push', 'GET')`,
		`UPDATE monitor SET push_token = 'status-page-monitor-token' WHERE id = 2`,
		`INSERT INTO status_page (id, slug, title, description, custom_css, published) VALUES
			(1, 'public', 'Public status', 'unsupported description', 'body{color:red}', 1),
			(2, 'draft', 'Draft status', NULL, NULL, 0),
			(3, 'secret', 'Secret status', NULL, NULL, 1)`,
		`UPDATE status_page SET password = '` + kumaStatusPagePassword + `' WHERE id = 3`,
		`INSERT INTO "group" (id, name, public, active, weight, status_page_id) VALUES
			(1, 'Core', 1, 1, 1000, 1),
			(2, 'Private', 0, 1, 500, 1),
			(3, 'Draft group', 1, 0, 750, 1),
			(4, 'Other', 1, 1, 1000, 2)`,
		`INSERT INTO monitor_group (id, monitor_id, group_id, weight, send_url, custom_url) VALUES
			(1, 1, 1, 2000, 1, 'https://status.example.com/site'),
			(2, 2, 1, 1000, 0, NULL),
			(3, 1, 2, 1000, 0, NULL),
			(4, 2, 4, 1000, 0, NULL)`,
		`INSERT INTO incident (id, status_page_id) VALUES (1, 1)`,
		`INSERT INTO status_page_cname (id, status_page_id) VALUES (1, 1)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func kumaStatusPageMonitorIDs(t *testing.T, ctx context.Context, st *store.Store) map[string]string {
	t.Helper()
	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, monitor := range monitors {
		ids[monitor.SourceID] = monitor.ID
	}
	return ids
}

func decodeKumaStatusPageGroups(t *testing.T, raw json.RawMessage) []kumaStatusPageGroupJSON {
	t.Helper()
	var groups []kumaStatusPageGroupJSON
	if err := json.Unmarshal(raw, &groups); err != nil {
		t.Fatal(err)
	}
	return groups
}

func TestImportKumaSQLiteStatusPagesDryRunImportAndRepeat(t *testing.T) {
	pool := testdb.New(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default', 'status_pages', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaStatusPagesSQLite(t)

	dryRun, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(dryRun.Imported) != 2 || dryRun.StatusPages != 2 || dryRun.StatusPageGroups != 4 || dryRun.StatusPageAssociations != 4 {
		t.Fatalf("status-page dry-run plan: %#v", dryRun)
	}
	for _, table := range []string{"status_pages", "monitor_groups", "monitor_group_links"} {
		if count := kumaTableCount(t, ctx, pool, table); count != 0 {
			t.Errorf("dry run wrote %s: %d rows", table, count)
		}
	}
	warnings := strings.Join(dryRun.Warnings, "\n")
	if strings.Contains(warnings, kumaStatusPagePassword) || strings.Contains(warnings, "status-page-monitor-token") {
		t.Fatalf("credential value appeared in warnings: %s", warnings)
	}
	for _, want := range []string{"unsupported description", "unsupported custom CSS", "Kuma incidents", "Kuma custom domains", "password protection"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("missing warning %q in %s", want, warnings)
		}
	}

	result, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.StatusPages != 2 || result.StatusPageGroups != 4 || result.StatusPageAssociations != 4 {
		t.Fatalf("status-page import counts: %#v", result)
	}
	if strings.Contains(strings.Join(result.Warnings, "\n"), kumaStatusPagePassword) {
		t.Fatal("password value appeared in import warnings")
	}
	pages, err := st.ListStatusPages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(pages) != 2 {
		t.Fatalf("status page count = %d, want 2", len(pages))
	}
	bySlug := map[string]store.StatusPage{}
	for _, page := range pages {
		bySlug[page.Slug] = page
		if page.Source != kumaImportSource || page.SourceID == "" {
			t.Errorf("page provenance was not preserved: %+v", page)
		}
	}
	public := bySlug["public"]
	groups := decodeKumaStatusPageGroups(t, public.Groups)
	monitorIDs := kumaStatusPageMonitorIDs(t, ctx, st)
	if len(groups) != 1 || groups[0].Name != "Core" || len(groups[0].MonitorIDs) != 2 || groups[0].MonitorIDs[0] != monitorIDs["2"] || groups[0].MonitorIDs[1] != monitorIDs["1"] {
		t.Fatalf("public group projection: %#v (monitor ids %#v)", groups, monitorIDs)
	}
	if !public.Published || bySlug["draft"].Published {
		t.Fatal("publication state was not preserved")
	}
	if _, ok := bySlug["secret"]; ok {
		t.Fatal("password-protected page was imported")
	}
	monitorGroups, err := st.ListMonitorGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(monitorGroups) != 4 {
		t.Fatalf("monitor group count = %d, want 4", len(monitorGroups))
	}
	for _, group := range monitorGroups {
		if group.StatusPageID == nil {
			t.Errorf("group was not assigned to a page: %+v", group)
		}
	}
	groupLinks, err := st.ListMonitorGroupLinks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groupLinks) != 4 {
		t.Fatalf("group link count = %d, want 4", len(groupLinks))
	}
	for _, link := range groupLinks {
		if link.SourceID == "1" && link.CustomURL != "https://status.example.com/site" {
			t.Errorf("custom URL was not preserved: %+v", link)
		}
	}

	engine := New(Deps{DB: pool, Store: st})
	for slug, want := range map[string]int{"public": http.StatusOK, "draft": http.StatusNotFound} {
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/public/status/"+slug, nil))
		if recorder.Code != want {
			t.Errorf("public %s status = %d, want %d; body=%s", slug, recorder.Code, want, recorder.Body.String())
		}
	}

	repeat, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.StatusPages != 0 || repeat.StatusPageGroups != 0 || repeat.StatusPageAssociations != 0 || repeat.StatusPageAssociationsRemoved != 0 {
		t.Fatalf("status-page repeat was not a no-op: %#v", repeat)
	}
	for table, want := range map[string]int{"status_pages": 2, "monitor_groups": 4, "monitor_group_links": 4} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("repeat %s count = %d, want %d", table, count, want)
		}
	}
}

func TestImportKumaSQLiteStatusPagesLegacyAdoption(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaStatusPagesSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	before, err := st.ListStatusPages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	ids := map[string]string{}
	for _, page := range before {
		ids[page.Slug] = page.ID
	}
	for _, statement := range []string{
		`UPDATE status_pages SET source = '', source_id = ''`,
		`UPDATE monitor_groups SET source = '', source_id = '', status_page_id = NULL`,
		`UPDATE monitor_group_links SET source = '', source_id = ''`,
	} {
		if _, err := pool.Exec(ctx, statement); err != nil {
			t.Fatal(err)
		}
	}
	adopted, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if adopted.StatusPages != 2 {
		t.Fatalf("legacy page adoption counts: %#v", adopted)
	}
	after, err := st.ListStatusPages(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(after) != len(before) {
		t.Fatalf("legacy adoption duplicated pages: %d", len(after))
	}
	for _, page := range after {
		if page.ID != ids[page.Slug] || page.Source != kumaImportSource || page.SourceID == "" {
			t.Errorf("legacy page identity/provenance changed: %+v", page)
		}
	}
	monitorGroups, err := st.ListMonitorGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range monitorGroups {
		if group.StatusPageID == nil {
			t.Errorf("legacy group assignment was not restored: %+v", group)
		}
	}
}

func TestImportKumaSQLiteStatusPagesPreservesUserConflict(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	if _, err := st.UpsertStatusPage(ctx, "public", "Operator title", json.RawMessage(`[]`)); err != nil {
		t.Fatal(err)
	}
	result, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), makeKumaStatusPagesSQLite(t), false)
	if err != nil {
		t.Fatal(err)
	}
	page, err := st.StatusPageBySlug(ctx, "public")
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "Operator title" || page.Source != "" || page.SourceID != "" {
		t.Fatalf("user-managed conflict was overwritten: %+v", page)
	}
	foundConflict := false
	for _, skipped := range result.Skipped {
		if skipped.Name == "public" && strings.Contains(skipped.Reason, "user-managed") {
			foundConflict = true
		}
	}
	if !foundConflict {
		t.Fatalf("conflict was not reported: %#v", result.Skipped)
	}
	monitorGroups, err := st.ListMonitorGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range monitorGroups {
		if group.StatusPageID != nil && *group.StatusPageID == page.ID {
			t.Errorf("conflicting page received imported group assignments: %+v", group)
		}
	}
}

func TestImportKumaSQLiteStatusPagesUpdatesSlugBySourceID(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaStatusPagesSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	before, err := st.StatusPageBySlug(ctx, "public")
	if err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`UPDATE status_page SET slug = 'public-renamed', title = 'Public renamed' WHERE id = 1`); err != nil {
		db.Close()
		t.Fatal(err)
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	if _, err := st.StatusPageBySlug(ctx, "public"); err == nil {
		t.Fatal("old slug still exists after a source-id update")
	}
	after, err := st.StatusPageBySlug(ctx, "public-renamed")
	if err != nil {
		t.Fatal(err)
	}
	if after.ID != before.ID || after.SourceID != before.SourceID || after.Title != "Public renamed" {
		t.Fatalf("source-id slug update changed identity: before=%+v after=%+v", before, after)
	}
}

func TestImportKumaSQLiteStatusPagesUserEditDetachesImport(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaStatusPagesSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	page, err := st.StatusPageBySlug(ctx, "public")
	if err != nil {
		t.Fatal(err)
	}
	editedGroups := json.RawMessage(`[{"name":"Operator","monitorIds":[]}]`)
	if _, err := st.UpsertStatusPage(ctx, "public", "Operator edit", editedGroups); err != nil {
		t.Fatal(err)
	}
	page, err = st.StatusPageBySlug(ctx, "public")
	if err != nil {
		t.Fatal(err)
	}
	if page.Source != "" || page.SourceID != "" || page.Title != "Operator edit" || !kumaJSONEqual(page.Groups, editedGroups) {
		t.Fatalf("user edit was not preserved: %+v", page)
	}
	monitorGroups, err := st.ListMonitorGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, group := range monitorGroups {
		if group.StatusPageID != nil && *group.StatusPageID == page.ID {
			t.Fatalf("user edit left imported group assignments attached: %+v", group)
		}
	}
	again, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	page, err = st.StatusPageBySlug(ctx, "public")
	if err != nil {
		t.Fatal(err)
	}
	if page.Title != "Operator edit" || page.Source != "" || !kumaJSONEqual(page.Groups, editedGroups) {
		t.Fatalf("later import overwrote user edit: %+v (result %#v)", page, again)
	}
}

func TestImportKumaSQLiteStatusPagesReconcilesStaleAssociations(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaStatusPagesSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`DELETE FROM monitor_group WHERE id = 2`,
		`UPDATE "group" SET weight = 2000 WHERE id = 1`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	changed, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if changed.StatusPageAssociationsRemoved != 1 {
		t.Fatalf("stale association was not accounted for: %#v", changed)
	}
	if count := kumaTableCount(t, ctx, pool, "monitor_group_links"); count != 3 {
		t.Fatalf("stale link was not removed: count=%d", count)
	}
	page, err := st.StatusPageBySlug(ctx, "public")
	if err != nil {
		t.Fatal(err)
	}
	groups := decodeKumaStatusPageGroups(t, page.Groups)
	monitorIDs := kumaStatusPageMonitorIDs(t, ctx, st)
	if len(groups) != 1 || len(groups[0].MonitorIDs) != 1 || groups[0].MonitorIDs[0] != monitorIDs["1"] {
		t.Fatalf("stale monitor remained in public projection: %#v", groups)
	}
}

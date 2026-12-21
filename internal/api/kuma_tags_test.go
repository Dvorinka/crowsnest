package api

import (
	"context"
	"database/sql"
	"path/filepath"
	"strings"
	"testing"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func makeKumaTagsSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kuma-tags.db")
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
			method TEXT, headers TEXT, auth_method TEXT, basic_auth_user TEXT,
			basic_auth_pass TEXT, push_token TEXT
		)`,
		`CREATE TABLE tag (id INTEGER PRIMARY KEY, name TEXT, color TEXT)`,
		`CREATE TABLE "group" (id INTEGER PRIMARY KEY, name TEXT, public INTEGER, active INTEGER, weight INTEGER)`,
		`CREATE TABLE monitor_tag (id INTEGER PRIMARY KEY, monitor_id INTEGER, tag_id INTEGER, value TEXT)`,
		`CREATE TABLE monitor_group (id INTEGER PRIMARY KEY, monitor_id INTEGER, group_id INTEGER, weight INTEGER, send_url INTEGER)`,
		`CREATE TABLE status_page (id INTEGER PRIMARY KEY)`,
		`CREATE TABLE maintenance (id INTEGER PRIMARY KEY)`,
		`CREATE TABLE heartbeat (id INTEGER PRIMARY KEY)`,
		`INSERT INTO monitor (id, name, active, interval, url, type, maxretries, upside_down, method) VALUES
			(1, 'Site', 1, 60, 'https://www.example.com', 'http', 0, 0, 'GET'),
			(2, 'Push', 0, 60, NULL, 'push', 0, 0, 'GET')`,
		`UPDATE monitor SET push_token = 'kuma-token' WHERE id = 2`,
		`INSERT INTO tag (id, name, color) VALUES (1, 'production', '#ff0000'), (2, 'legacy', '#00ff00')`,
		`INSERT INTO "group" (id, name, public, active, weight) VALUES (1, 'core', 1, 1, 1000)`,
		`INSERT INTO monitor_tag (id, monitor_id, tag_id, value) VALUES
			(1, 1, 1, ''), (2, 1, 2, 'canary'), (3, 2, 1, '')`,
		`INSERT INTO monitor_group (id, monitor_id, group_id, weight, send_url) VALUES
			(1, 1, 1, 1000, 1), (2, 2, 1, 500, 0)`,
		`INSERT INTO status_page (id) VALUES (1)`,
		`INSERT INTO maintenance (id) VALUES (1)`,
		`INSERT INTO heartbeat (id) VALUES (1)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func kumaTableCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var count int
	// Test callers pass only the fixed table names below.
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func TestImportKumaSQLiteTagsGroupsDryRunAndRepeat(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaTagsSQLite(t)

	dryRun, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, true)
	if err != nil {
		t.Fatal(err)
	}
	if len(dryRun.Imported) != 2 || len(dryRun.Skipped) != 0 || dryRun.Tags != 2 || dryRun.Groups != 1 || dryRun.Associations != 5 {
		t.Fatalf("dry-run plan: %#v", dryRun)
	}
	if len(dryRun.Warnings) != 3 {
		t.Fatalf("deferred object warnings: %#v", dryRun.Warnings)
	}
	warningText := strings.Join(dryRun.Warnings, "\n")
	for _, want := range []string{"status pages", "maintenance windows", "heartbeat history"} {
		if !strings.Contains(warningText, want) {
			t.Errorf("missing deferred warning %q in %s", want, warningText)
		}
	}
	if strings.Contains(warningText, "Kuma tags") || strings.Contains(warningText, "Kuma monitor groups") {
		t.Fatalf("imported tag/group objects were warned about: %s", warningText)
	}
	for _, table := range []string{"monitors", "monitor_tags", "monitor_groups", "monitor_tag_links", "monitor_group_links"} {
		if count := kumaTableCount(t, ctx, pool, table); count != 0 {
			t.Errorf("dry run wrote %s: %d rows", table, count)
		}
	}

	result, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(result.Imported) != 2 || len(result.Skipped) != 0 || result.Tags != 2 || result.Groups != 1 || result.Associations != 5 {
		t.Fatalf("import result: %#v", result)
	}
	for table, want := range map[string]int{"monitors": 2, "monitor_tags": 2, "monitor_groups": 1, "monitor_tag_links": 3, "monitor_group_links": 2} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("%s count = %d, want %d", table, count, want)
		}
	}
	tags, err := st.ListMonitorTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range tags {
		if tag.Source != kumaImportSource || tag.SourceID == "" {
			t.Errorf("tag provenance was not preserved: %+v", tag)
		}
	}
	groups, err := st.ListMonitorGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].SourceID != "1" || !groups[0].Public || !groups[0].Active || groups[0].Weight != 1000 {
		t.Fatalf("group mapping: %+v", groups)
	}
	links, err := st.ListMonitorTagLinks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundCanary := false
	for _, link := range links {
		if link.Value == "canary" {
			foundCanary = true
			if link.Source != kumaImportSource || link.SourceID != "2" {
				t.Errorf("tag link provenance: %+v", link)
			}
		}
	}
	if !foundCanary {
		t.Fatal("monitor_tag value association was not imported")
	}
	groupLinks, err := st.ListMonitorGroupLinks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groupLinks) != 2 || groupLinks[0].SourceID == "" || groupLinks[1].SourceID == "" {
		t.Fatalf("group link provenance: %+v", groupLinks)
	}

	repeat, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if len(repeat.Imported) != 0 || len(repeat.Skipped) != 2 || repeat.Tags != 0 || repeat.Groups != 0 || repeat.Associations != 0 || repeat.AssociationsRemoved != 0 {
		t.Fatalf("repeat was not a no-op: %#v", repeat)
	}
	for table, want := range map[string]int{"monitors": 2, "monitor_tags": 2, "monitor_groups": 1, "monitor_tag_links": 3, "monitor_group_links": 2} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("repeat %s count = %d, want %d", table, count, want)
		}
	}
}

func TestImportKumaSQLiteTagsGroupsLegacyAdoption(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaTagsSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`UPDATE monitors SET source = '', source_id = ''`,
		`UPDATE monitor_tags SET source = '', source_id = ''`,
		`UPDATE monitor_groups SET source = '', source_id = ''`,
		`UPDATE monitor_tag_links SET source = '', source_id = ''`,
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
	if len(adopted.Imported) != 2 || len(adopted.Skipped) != 0 || adopted.Tags != 2 || adopted.Groups != 1 || adopted.Associations != 5 {
		t.Fatalf("legacy adoption result: %#v", adopted)
	}
	for table, want := range map[string]int{"monitors": 2, "monitor_tags": 2, "monitor_groups": 1, "monitor_tag_links": 3, "monitor_group_links": 2} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("legacy adoption %s count = %d, want %d", table, count, want)
		}
	}
	monitors, err := st.ListMonitors(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, monitor := range monitors {
		if monitor.Source != kumaImportSource || monitor.SourceID == "" {
			t.Errorf("legacy monitor was not adopted: %+v", monitor)
		}
	}
}

func TestImportKumaSQLiteTagsGroupsReconcilesChanges(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaTagsSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`UPDATE tag SET name = 'prod', color = '#111111' WHERE id = 1`,
		`UPDATE "group" SET weight = 2000 WHERE id = 1`,
		`UPDATE monitor_tag SET value = 'canary-v2' WHERE id = 2`,
		`DELETE FROM monitor_tag WHERE id = 3`,
		`DELETE FROM monitor_group WHERE id = 1`,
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
	if changed.Tags != 1 || changed.Groups != 1 || changed.Associations != 1 || changed.AssociationsRemoved != 2 {
		t.Fatalf("reconciliation result: %#v", changed)
	}
	for table, want := range map[string]int{"monitor_tags": 2, "monitor_groups": 1, "monitor_tag_links": 2, "monitor_group_links": 1} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("reconciled %s count = %d, want %d", table, count, want)
		}
	}
	tags, err := st.ListMonitorTags(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, tag := range tags {
		if tag.SourceID == "1" && (tag.Name != "prod" || tag.Color != "#111111") {
			t.Errorf("tag update was not saved: %+v", tag)
		}
	}
	groups, err := st.ListMonitorGroups(ctx)
	if err != nil {
		t.Fatal(err)
	}
	if len(groups) != 1 || groups[0].Weight != 2000 {
		t.Fatalf("group update was not saved: %+v", groups)
	}
	links, err := st.ListMonitorTagLinks(ctx)
	if err != nil {
		t.Fatal(err)
	}
	for _, link := range links {
		if link.SourceID == "2" && link.Value != "canary-v2" {
			t.Errorf("tag link update was not saved: %+v", link)
		}
	}
}

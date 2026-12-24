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
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func makeKumaMaintenanceSQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kuma-maintenance.db")
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	defer db.Close()
	// The fixture has dozens of statements; avoid fsync stalls on test runners
	// with slow or contended disks.
	if _, err := db.Exec(`PRAGMA synchronous=OFF`); err != nil {
		t.Fatal(err)
	}
	if _, err := db.Exec(`PRAGMA journal_mode=MEMORY`); err != nil {
		t.Fatal(err)
	}
	statements := []string{
		`CREATE TABLE monitor (
			id INTEGER PRIMARY KEY, name TEXT, active INTEGER NOT NULL DEFAULT 1,
			interval INTEGER NOT NULL DEFAULT 20, url TEXT, type TEXT,
			maxretries INTEGER NOT NULL DEFAULT 0, upside_down INTEGER NOT NULL DEFAULT 0,
			method TEXT, push_token TEXT
		)`,
		`CREATE TABLE status_page (id INTEGER PRIMARY KEY, slug TEXT, title TEXT, published INTEGER NOT NULL DEFAULT 1, password TEXT)`,
		`CREATE TABLE "group" (id INTEGER PRIMARY KEY, name TEXT, public INTEGER, active INTEGER, weight INTEGER, status_page_id INTEGER)`,
		`CREATE TABLE monitor_group (id INTEGER PRIMARY KEY, monitor_id INTEGER, group_id INTEGER, weight INTEGER, send_url INTEGER, custom_url TEXT)`,
		`CREATE TABLE maintenance (
			id INTEGER PRIMARY KEY, title TEXT, description TEXT, user_id INTEGER,
			active INTEGER NOT NULL DEFAULT 1, strategy TEXT, start_date TEXT, end_date TEXT,
			start_time TEXT, end_time TEXT, weekdays TEXT, days_of_month TEXT,
			interval_day INTEGER, cron TEXT, duration INTEGER, timezone TEXT, last_start_date TEXT
		)`,
		`CREATE TABLE maintenance_timeslot (id INTEGER PRIMARY KEY, maintenance_id INTEGER, start_date TEXT, end_date TEXT, generated_next INTEGER)`,
		`CREATE TABLE monitor_maintenance (id INTEGER PRIMARY KEY, monitor_id INTEGER, maintenance_id INTEGER)`,
		`CREATE TABLE maintenance_status_page (id INTEGER PRIMARY KEY, status_page_id INTEGER, maintenance_id INTEGER)`,
		`CREATE TABLE heartbeat (id INTEGER PRIMARY KEY)`,
		`INSERT INTO monitor (id, name, active, interval, url, type, method) VALUES
			(1, 'Site', 1, 60, 'https://www.example.com', 'http', 'GET'),
			(2, 'Push', 0, 60, NULL, 'push', 'GET')`,
		`UPDATE monitor SET push_token = 'maintenance-monitor-token' WHERE id = 2`,
		`INSERT INTO status_page (id, slug, title, published) VALUES (1, 'public', 'Public', 1), (2, 'other', 'Other', 1)`,
		`INSERT INTO "group" (id, name, public, active, weight, status_page_id) VALUES
			(1, 'Core', 1, 1, 1000, 1), (2, 'Other', 1, 1, 1000, 2)`,
		`INSERT INTO monitor_group (id, monitor_id, group_id, weight, send_url) VALUES
			(1, 1, 1, 1000, 0), (2, 2, 1, 2000, 0),
			(3, 1, 2, 1000, 0), (4, 2, 2, 2000, 0)`,
		`INSERT INTO maintenance (id, title, description, user_id, active, strategy, start_date, end_date, cron, duration, timezone) VALUES
			(1, 'Single maintenance', 'fake description', 7, 1, 'single', datetime('now', '-1 hour'), datetime('now', '+1 hour'), NULL, NULL, NULL),
			(2, 'Recurring maintenance', 'recurring description', NULL, 1, 'recurring-daily', NULL, NULL, '0 2 * * *', 3600, 'UTC'),
			(3, 'Inactive maintenance', NULL, NULL, 0, 'single', '2026-03-01 02:00:00', '2026-03-01 03:00:00', NULL, NULL, NULL),
			(4, 'Unsupported recurring', NULL, NULL, 1, 'recurring-monthly', NULL, NULL, NULL, NULL, NULL),
			(5, 'Broken single', NULL, NULL, 1, 'single', 'not-a-date', NULL, NULL, NULL, NULL)`,
		`INSERT INTO maintenance_timeslot (id, maintenance_id, start_date, end_date) VALUES
			(10, 2, datetime('now', '-30 minutes'), datetime('now', '+30 minutes')),
			(11, 2, '2027-02-02 02:00:00', '2027-02-02 03:00:00')`,
		`INSERT INTO monitor_maintenance (id, monitor_id, maintenance_id) VALUES
			(1, 1, 1), (2, 2, 1), (3, 1, 2), (4, 2, 3), (5, 1, 4), (6, 1, 5)`,
		`INSERT INTO maintenance_status_page (id, status_page_id, maintenance_id) VALUES
			(1, 1, 1), (2, 2, 1), (3, 1, 2), (4, 2, 3), (5, 1, 4), (6, 1, 5)`,
		`INSERT INTO heartbeat (id) VALUES (1)`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func kumaMaintenanceMonitorIDs(t *testing.T, ctx context.Context, st *store.Store) map[string]string {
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

func kumaMaintenanceBySource(t *testing.T, ctx context.Context, st *store.Store) map[string]store.MaintenanceWindow {
	t.Helper()
	windows, err := st.ListMaintenanceWindows(ctx)
	if err != nil {
		t.Fatal(err)
	}
	out := map[string]store.MaintenanceWindow{}
	for _, window := range windows {
		out[window.SourceID] = window
	}
	return out
}

func TestImportKumaSQLiteMaintenanceDryRunImportAndRepeat(t *testing.T) {
	pool := testdb.New(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default', 'status_pages', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaMaintenanceSQLite(t)

	dryRun, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, true)
	if err != nil {
		t.Fatal(err)
	}
	if dryRun.MaintenanceWindows != 4 || dryRun.MaintenanceAssociations != 5 || dryRun.MaintenanceStatusPageAssociations != 5 {
		t.Fatalf("maintenance dry-run plan: %#v", dryRun)
	}
	for _, table := range []string{"maintenance_windows", "maintenance_window_monitor_links", "maintenance_window_status_page_links", "status_pages", "monitor_groups"} {
		if count := kumaTableCount(t, ctx, pool, table); count != 0 {
			t.Errorf("dry run wrote %s: %d rows", table, count)
		}
	}
	warnings := strings.Join(dryRun.Warnings, "\n")
	if strings.Contains(warnings, "maintenance-monitor-token") {
		t.Fatal("monitor credential appeared in maintenance warnings")
	}
	for _, want := range []string{"unsupported description", "unsupported cron recurrence", "recurring-monthly", "requires valid start_date and end_date", "heartbeat history"} {
		if !strings.Contains(warnings, want) {
			t.Errorf("missing maintenance warning %q in %s", want, warnings)
		}
	}

	result, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.MaintenanceWindows != 4 || result.MaintenanceAssociations != 5 || result.MaintenanceStatusPageAssociations != 5 || result.MaintenanceWindowsRemoved != 0 {
		t.Fatalf("maintenance import counts: %#v", result)
	}
	if len(result.Skipped) != 2 {
		t.Fatalf("unsupported/broken maintenance rows were not skipped exactly once: %#v", result.Skipped)
	}
	windows := kumaMaintenanceBySource(t, ctx, st)
	if len(windows) != 4 {
		t.Fatalf("maintenance window count = %d, want 4", len(windows))
	}
	for _, sourceID := range []string{"1", "2:10", "2:11", "3"} {
		if _, ok := windows[sourceID]; !ok {
			t.Errorf("missing imported maintenance source %q", sourceID)
		}
	}
	if windows["3"].Active {
		t.Fatal("inactive Kuma maintenance was activated")
	}
	if len(windows["1"].MonitorIDs) != 2 || len(windows["1"].StatusPageIDs) != 2 {
		t.Fatalf("single maintenance associations: %+v", windows["1"])
	}
	monitorIDs := kumaMaintenanceMonitorIDs(t, ctx, st)
	now := time.Now()
	for _, monitorID := range []string{monitorIDs["1"], monitorIDs["2"]} {
		active, err := st.MonitorInMaintenance(ctx, monitorID, now)
		if err != nil || !active {
			t.Errorf("current maintenance did not suppress monitor %s: active=%v err=%v", monitorID, active, err)
		}
	}
	future := time.Date(2027, 2, 2, 2, 30, 0, 0, time.UTC)
	if active, err := st.MonitorInMaintenance(ctx, monitorIDs["1"], future); err != nil || !active {
		t.Errorf("future timeslot did not cover monitor 1: %v %v", active, err)
	}
	if active, err := st.MonitorInMaintenance(ctx, monitorIDs["2"], future); err != nil || active {
		t.Errorf("future timeslot unexpectedly covered monitor 2: %v %v", active, err)
	}
	inactive := time.Date(2026, 3, 1, 2, 30, 0, 0, time.UTC)
	if active, err := st.MonitorInMaintenance(ctx, monitorIDs["2"], inactive); err != nil || active {
		t.Errorf("inactive maintenance suppressed monitor 2: %v %v", active, err)
	}
	if active, err := st.MonitorInMaintenanceForStatusPage(ctx, monitorIDs["1"], windows["1"].StatusPageIDs[0], future); err != nil || !active {
		t.Errorf("linked status page did not show future maintenance: %v %v", active, err)
	}
	for _, pageID := range windows["1"].StatusPageIDs {
		if pageID == windows["1"].StatusPageIDs[0] {
			continue
		}
		if active, err := st.MonitorInMaintenanceForStatusPage(ctx, monitorIDs["1"], pageID, future); err != nil || active {
			t.Errorf("unlinked status page showed future maintenance: %v %v", active, err)
		}
	}

	engine := New(Deps{DB: pool, Store: st})
	recorder := httptest.NewRecorder()
	engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/public/status/public", nil))
	if recorder.Code != http.StatusOK {
		t.Fatalf("public status page status = %d: %s", recorder.Code, recorder.Body.String())
	}
	var body struct {
		Groups []struct {
			Monitors []struct {
				ID          string `json:"id"`
				Maintenance bool   `json:"maintenance"`
			} `json:"monitors"`
		} `json:"groups"`
	}
	if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
		t.Fatal(err)
	}
	for _, group := range body.Groups {
		for _, monitor := range group.Monitors {
			if !monitor.Maintenance {
				t.Errorf("current imported maintenance missing from public monitor %s", monitor.ID)
			}
		}
	}

	repeat, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.MaintenanceWindows != 0 || repeat.MaintenanceAssociations != 0 || repeat.MaintenanceStatusPageAssociations != 0 || repeat.MaintenanceAssociationsRemoved != 0 || repeat.MaintenanceStatusPageAssociationsRemoved != 0 || repeat.MaintenanceWindowsRemoved != 0 {
		t.Fatalf("maintenance repeat was not a no-op: %#v", repeat)
	}
	for table, want := range map[string]int{"maintenance_windows": 4, "maintenance_window_monitor_links": 5, "maintenance_window_status_page_links": 5} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("repeat %s count = %d, want %d", table, count, want)
		}
	}
}

func TestImportKumaSQLiteMaintenanceCalendarAndPageLinks(t *testing.T) {
	pool := testdb.New(t)
	if _, err := pool.Exec(t.Context(), `INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_default', 'status_pages', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	st := store.New(pool)
	ctx := t.Context()
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), makeKumaMaintenanceSQLite(t), false); err != nil {
		t.Fatal(err)
	}
	windows := kumaMaintenanceBySource(t, ctx, st)

	recorder := httptest.NewRecorder()
	c, _ := gin.CreateTestContext(recorder)
	c.Request = httptest.NewRequest(http.MethodGet, "/api/v1/calendar?from=2026-01-01T00:00:00Z&to=2028-01-01T00:00:00Z", nil)
	events, err := (&handlers{store: st}).calendarEvents(c)
	if err != nil {
		t.Fatal(err)
	}
	maintenanceEvents := []calendarEvent{}
	for _, event := range events {
		if event.Kind == "maintenance" {
			maintenanceEvents = append(maintenanceEvents, event)
		}
	}
	if len(maintenanceEvents) != 4 {
		t.Fatalf("maintenance calendar events = %d, want 4: %#v", len(maintenanceEvents), maintenanceEvents)
	}
	seenIDs := map[string]bool{}
	for _, event := range maintenanceEvents {
		if seenIDs[event.ID] || event.WindowID == windows["3"].ID {
			t.Errorf("duplicate or inactive calendar event: %+v", event)
		}
		seenIDs[event.ID] = true
	}

	// Remove only the single window's link to the other page. The current
	// recurring window is linked only to the first page, so the other page
	// must no longer report either monitor as under maintenance.
	otherPageID := ""
	for _, pageID := range windows["1"].StatusPageIDs {
		if pageID != windows["1"].StatusPageIDs[0] {
			otherPageID = pageID
		}
	}
	if otherPageID == "" {
		t.Fatal("fixture did not contain two status-page links")
	}
	if _, err := pool.Exec(ctx, `DELETE FROM maintenance_window_status_page_links WHERE window_id = $1 AND status_page_id = $2`, windows["1"].ID, otherPageID); err != nil {
		t.Fatal(err)
	}
	engine := New(Deps{DB: pool, Store: st})
	for _, slug := range []string{"public", "other"} {
		recorder := httptest.NewRecorder()
		engine.ServeHTTP(recorder, httptest.NewRequest(http.MethodGet, "/api/v1/public/status/"+slug, nil))
		if recorder.Code != http.StatusOK {
			t.Fatalf("%s page status = %d", slug, recorder.Code)
		}
		var body struct {
			Groups []struct {
				Monitors []struct {
					ID          string `json:"id"`
					Maintenance bool   `json:"maintenance"`
				} `json:"monitors"`
			} `json:"groups"`
		}
		if err := json.Unmarshal(recorder.Body.Bytes(), &body); err != nil {
			t.Fatal(err)
		}
		for _, group := range body.Groups {
			for _, monitor := range group.Monitors {
				want := slug == "public"
				if monitor.Maintenance != want {
					t.Errorf("%s monitor %s maintenance = %v, want %v", slug, monitor.ID, monitor.Maintenance, want)
				}
			}
		}
	}
}

func TestImportKumaSQLiteMaintenanceLegacyAdoption(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaMaintenanceSQLite(t)
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`DELETE FROM monitor_maintenance WHERE maintenance_id IN (2, 3, 4, 5)`,
		`DELETE FROM maintenance_status_page WHERE maintenance_id IN (2, 3, 4, 5)`,
		`DELETE FROM maintenance_timeslot WHERE maintenance_id = 2`,
		`DELETE FROM maintenance WHERE id IN (2, 3, 4, 5)`,
		`DELETE FROM monitor_maintenance WHERE id = 2`,
		`DELETE FROM maintenance_status_page`,
		`UPDATE maintenance SET start_date = '2026-01-01 02:00:00', end_date = '2026-01-01 04:00:00' WHERE id = 1`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	legacyMonitor, err := st.CreateMonitor(ctx, store.Monitor{Name: "Site", Type: "http", Target: "https://www.example.com", IntervalSeconds: 60, TimeoutSeconds: 10})
	if err != nil {
		t.Fatal(err)
	}
	start := time.Date(2026, 1, 1, 2, 0, 0, 0, time.UTC)
	legacyWindow, err := st.CreateMaintenanceWindow(ctx, store.MaintenanceWindow{Title: "Single maintenance", MonitorID: &legacyMonitor.ID, StartsAt: start, EndsAt: start.Add(2 * time.Hour)})
	if err != nil {
		t.Fatal(err)
	}
	result, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.MaintenanceWindows != 1 || result.MaintenanceAssociations != 1 || result.MaintenanceStatusPageAssociations != 0 {
		t.Fatalf("legacy maintenance adoption counts: %#v", result)
	}
	adopted, err := st.MaintenanceWindowByID(ctx, legacyWindow.ID)
	if err != nil {
		t.Fatal(err)
	}
	if adopted.Source != kumaImportSource || adopted.SourceID != "1" || len(adopted.MonitorIDs) != 1 || adopted.MonitorIDs[0] != legacyMonitor.ID {
		t.Fatalf("legacy maintenance was not adopted correctly: %+v", adopted)
	}
	if count := kumaTableCount(t, ctx, pool, "maintenance_windows"); count != 1 {
		t.Fatalf("legacy adoption duplicated windows: %d", count)
	}
}

func TestImportKumaSQLiteMaintenanceIncompleteSnapshotPreservesLinks(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaMaintenanceSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`DELETE FROM monitor_maintenance WHERE id = 2`,
		`INSERT INTO monitor_maintenance (id, monitor_id, maintenance_id) VALUES (7, 999, 1)`,
	} {
		if _, err := db.Exec(statement); err != nil {
			db.Close()
			t.Fatal(err)
		}
	}
	if err := db.Close(); err != nil {
		t.Fatal(err)
	}
	result, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	foundFailure := false
	for _, skipped := range result.Skipped {
		if strings.Contains(skipped.Reason, "unknown monitor") {
			foundFailure = true
		}
	}
	if !foundFailure {
		t.Fatalf("unresolved monitor association was not reported: %#v", result.Skipped)
	}
	if count := kumaTableCount(t, ctx, pool, "maintenance_window_monitor_links"); count != 5 {
		t.Fatalf("incomplete snapshot deleted associations: count=%d, want 5", count)
	}
	if result.MaintenanceAssociationsRemoved != 0 || result.MaintenanceStatusPageAssociationsRemoved != 0 || result.MaintenanceWindowsRemoved != 0 {
		t.Fatalf("incomplete snapshot performed destructive cleanup: %#v", result)
	}
}

func TestImportKumaSQLiteMaintenanceReconcilesStaleRows(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaMaintenanceSQLite(t)
	if _, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false); err != nil {
		t.Fatal(err)
	}
	db, err := sql.Open("sqlite", path)
	if err != nil {
		t.Fatal(err)
	}
	for _, statement := range []string{
		`DELETE FROM maintenance WHERE id IN (4, 5)`,
		`DELETE FROM monitor_maintenance WHERE maintenance_id IN (4, 5)`,
		`DELETE FROM maintenance_status_page WHERE maintenance_id IN (4, 5)`,
		`DELETE FROM monitor_maintenance WHERE id = 2`,
		`DELETE FROM maintenance_status_page WHERE id = 2`,
		`DELETE FROM maintenance_timeslot WHERE id = 11`,
		`DELETE FROM maintenance WHERE id = 3`,
		`DELETE FROM monitor_maintenance WHERE maintenance_id = 3`,
		`DELETE FROM maintenance_status_page WHERE maintenance_id = 3`,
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
	if changed.MaintenanceWindowsRemoved != 2 || changed.MaintenanceAssociationsRemoved != 3 || changed.MaintenanceStatusPageAssociationsRemoved != 3 {
		t.Fatalf("stale maintenance reconciliation counts: %#v", changed)
	}
	for table, want := range map[string]int{"maintenance_windows": 2, "maintenance_window_monitor_links": 2, "maintenance_window_status_page_links": 2} {
		if count := kumaTableCount(t, ctx, pool, table); count != want {
			t.Errorf("reconciled %s count = %d, want %d", table, count, want)
		}
	}
	repeat, err := ImportKumaSQLite(ctx, st, jobs.NewQueue(pool), path, false)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.MaintenanceWindows != 0 || repeat.MaintenanceAssociations != 0 || repeat.MaintenanceStatusPageAssociations != 0 || repeat.MaintenanceAssociationsRemoved != 0 || repeat.MaintenanceStatusPageAssociationsRemoved != 0 || repeat.MaintenanceWindowsRemoved != 0 {
		t.Fatalf("post-reconciliation repeat was not a no-op: %#v", repeat)
	}
}

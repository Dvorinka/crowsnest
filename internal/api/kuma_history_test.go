package api

import (
	"context"
	"database/sql"
	"encoding/json"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func makeKumaHistorySQLite(t *testing.T) string {
	t.Helper()
	path := filepath.Join(t.TempDir(), "kuma-history.db")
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
		`CREATE TABLE heartbeat (
			id INTEGER PRIMARY KEY, important INTEGER NOT NULL DEFAULT 0,
			monitor_id INTEGER NOT NULL, status INTEGER NOT NULL, msg TEXT,
			time TEXT NOT NULL, ping INTEGER, duration INTEGER NOT NULL DEFAULT 0,
			down_count INTEGER NOT NULL DEFAULT 0, retries INTEGER NOT NULL DEFAULT 0,
			response TEXT
		)`,
		`INSERT INTO monitor (id, name, active, interval, url, type, method) VALUES
			(1, 'Site', 1, 60, 'https://www.example.com', 'http', 'GET')`,
		`INSERT INTO heartbeat (id, important, monitor_id, status, msg, time, ping, duration, down_count, retries, response) VALUES
			(1, 0, 1, 1, 'ok', datetime('now', '-2 days'), 42, 0, 0, 0, NULL),
			(2, 1, 1, 0, 'fake down message', datetime('now', '-1 day'), NULL, 120, 2, 1, NULL),
			(3, 0, 1, 2, 'pending-secret', datetime('now'), 10, 0, 0, 0, NULL),
			(4, 0, 1, 3, 'maintenance-secret', datetime('now'), 10, 0, 0, 0, NULL),
			(5, 0, 999, 1, 'unknown-secret', datetime('now'), 10, 0, 0, 0, NULL),
			(6, 0, 1, 99, 'bad-status-secret', datetime('now'), 10, 0, 0, 0, NULL),
			(7, 0, 1, 1, 'bad-time-secret', 'not-a-time', 10, 0, 0, 0, NULL),
			(8, 0, 1, 1, NULL, datetime('now', '-1 hour'), -5, 0, 0, 0, NULL),
			(9, 0, 1, 1, NULL, datetime('now'), 77, 0, 0, 0, 'fake-response-secret')`,
	}
	for _, statement := range statements {
		if _, err := db.Exec(statement); err != nil {
			t.Fatal(err)
		}
	}
	return path
}

func kumaHistoryTableCount(t *testing.T, ctx context.Context, pool *pgxpool.Pool, table string) int {
	t.Helper()
	var count int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM `+table).Scan(&count); err != nil {
		t.Fatal(err)
	}
	return count
}

func kumaHistoryRollupTotals(t *testing.T, ctx context.Context, pool *pgxpool.Pool, monitorID string) (int, int, int, int64, int) {
	t.Helper()
	var total, up, down, latencyN int
	var latencySum int64
	if err := pool.QueryRow(ctx, `SELECT coalesce(sum(total), 0), coalesce(sum(up), 0), coalesce(sum(down), 0), coalesce(sum(latency_sum), 0), coalesce(sum(latency_n), 0) FROM check_rollups WHERE monitor_id = $1`, monitorID).
		Scan(&total, &up, &down, &latencySum, &latencyN); err != nil {
		t.Fatal(err)
	}
	return total, up, down, latencySum, latencyN
}

func TestImportKumaSQLiteHeartbeatDryRunImportRepeatAndRetention(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	path := makeKumaHistorySQLite(t)

	dryRun, err := ImportKumaSQLite(ctx, st, nil, path, true)
	if err != nil {
		t.Fatal(err)
	}
	if dryRun.HeartbeatResults != 4 {
		t.Fatalf("heartbeat dry-run plan = %d, want 4: %#v", dryRun.HeartbeatResults, dryRun)
	}
	for _, table := range []string{"monitors", "check_results", "check_rollups", "check_result_imports", "jobs", "notifications"} {
		if count := kumaHistoryTableCount(t, ctx, pool, table); count != 0 {
			t.Errorf("dry run wrote %s: %d rows", table, count)
		}
	}
	warningText := strings.Join(dryRun.Warnings, "\n")
	for _, secret := range []string{"pending-secret", "maintenance-secret", "unknown-secret", "bad-status-secret", "bad-time-secret", "fake-response-secret"} {
		if strings.Contains(warningText, secret) {
			t.Errorf("private heartbeat value appeared in warnings: %s", secret)
		}
	}
	for _, want := range []string{"pending", "maintenance", "unknown or unsupported monitor", "status 99", "valid time", "invalid ping", "response payload"} {
		if !strings.Contains(warningText, want) {
			t.Errorf("missing heartbeat warning %q in %s", want, warningText)
		}
	}

	result, err := ImportKumaSQLite(ctx, st, nil, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if result.HeartbeatResults != 4 {
		t.Fatalf("heartbeat import count = %d, want 4: %#v", result.HeartbeatResults, result)
	}
	if len(result.Skipped) != 5 {
		t.Fatalf("unsupported heartbeat rows were not skipped exactly once: %#v", result.Skipped)
	}
	for table, want := range map[string]int{"check_results": 4, "check_result_imports": 4} {
		if count := kumaHistoryTableCount(t, ctx, pool, table); count != want {
			t.Errorf("%s count = %d, want %d", table, count, want)
		}
	}
	monitors, err := st.ListMonitors(ctx)
	if err != nil || len(monitors) != 1 {
		t.Fatalf("imported monitors: %+v, %v", monitors, err)
	}
	monitor := monitors[0]
	if monitor.Source != kumaImportSource || monitor.SourceID != "1" {
		t.Fatalf("monitor provenance: %+v", monitor)
	}
	if monitor.Status != "up" || monitor.LastCheckAt != nil {
		t.Fatalf("heartbeat import changed monitor state: %+v", monitor)
	}
	if incidents, err := st.ListIncidents(ctx); err != nil || len(incidents) != 0 {
		t.Fatalf("heartbeat import created incidents: %+v, %v", incidents, err)
	}
	if count := kumaHistoryTableCount(t, ctx, pool, "jobs"); count != 0 {
		t.Fatalf("heartbeat import queued %d jobs", count)
	}
	if count := kumaHistoryTableCount(t, ctx, pool, "notifications"); count != 0 {
		t.Fatalf("heartbeat import queued %d notifications", count)
	}

	first, err := st.CheckResultBySourceID(ctx, kumaImportSource, "1")
	if err != nil {
		t.Fatal(err)
	}
	if first.Status != "up" || first.LatencyMS == nil || *first.LatencyMS != 42 || first.Source != kumaImportSource || first.SourceID != "1" {
		t.Fatalf("imported up sample: %+v", first)
	}
	down, err := st.CheckResultBySourceID(ctx, kumaImportSource, "2")
	if err != nil {
		t.Fatal(err)
	}
	if down.Status != "down" || down.Error == nil || *down.Error != "fake down message" {
		t.Fatalf("imported down sample: %+v", down)
	}
	var details map[string]any
	if err := json.Unmarshal(down.Details, &details); err != nil {
		t.Fatal(err)
	}
	if details["kumaStatus"] != float64(0) || details["kumaImportant"] != true || details["kumaDuration"] != float64(120) || details["kumaDownCount"] != float64(2) || details["kumaRetries"] != float64(1) {
		t.Fatalf("heartbeat metadata: %#v", details)
	}
	negativePing, err := st.CheckResultBySourceID(ctx, kumaImportSource, "8")
	if err != nil || negativePing.LatencyMS != nil {
		t.Fatalf("negative ping was not treated as missing latency: %+v, %v", negativePing, err)
	}
	withResponse, err := st.CheckResultBySourceID(ctx, kumaImportSource, "9")
	if err != nil || withResponse.LatencyMS == nil || *withResponse.LatencyMS != 77 {
		t.Fatalf("valid latency was not preserved: %+v, %v", withResponse, err)
	}
	if strings.Contains(string(withResponse.Details), "fake-response-secret") {
		t.Fatal("response payload was copied into check details")
	}
	publicJSON, err := json.Marshal(checkResultJSON(first))
	if err != nil {
		t.Fatal(err)
	}
	var publicFields map[string]any
	if err := json.Unmarshal(publicJSON, &publicFields); err != nil {
		t.Fatal(err)
	}
	if _, ok := publicFields["source"]; ok {
		t.Fatal("source provenance leaked into the public check-result shape")
	}
	if _, ok := publicFields["sourceId"]; ok {
		t.Fatal("source id leaked into the public check-result shape")
	}
	projection, err := (&handlers{store: st}).monitorJSON(ctx, monitor)
	if err != nil {
		t.Fatal(err)
	}
	recent, ok := projection["recent"].([]string)
	if !ok || strings.Join(recent, ",") != "up,down,up,up" {
		t.Fatalf("monitor history projection = %#v, want up,down,up,up", projection["recent"])
	}
	if history, ok := projection["history"].([]string); !ok || len(history) != 90 {
		t.Fatalf("monitor daily history projection = %#v", projection["history"])
	}

	monitorID := monitor.ID
	total, up, downCount, latencySum, latencyN := kumaHistoryRollupTotals(t, ctx, pool, monitorID)
	if total != 4 || up != 3 || downCount != 1 || latencySum != 119 || latencyN != 2 {
		t.Fatalf("rollup totals = %d/%d/%d latency %d/%d, want 4/3/1 latency 119/2", total, up, downCount, latencySum, latencyN)
	}
	var ordered []string
	rows, err := pool.Query(ctx, `SELECT source_id FROM check_results WHERE monitor_id = $1 ORDER BY created_at DESC, id DESC`, monitorID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	for rows.Next() {
		var sourceID string
		if err := rows.Scan(&sourceID); err != nil {
			t.Fatal(err)
		}
		ordered = append(ordered, sourceID)
	}
	if err := rows.Err(); err != nil {
		t.Fatal(err)
	}
	if strings.Join(ordered, ",") != "9,8,2,1" {
		t.Fatalf("heartbeat ordering = %v, want 9,8,2,1", ordered)
	}

	repeat, err := ImportKumaSQLite(ctx, st, nil, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if repeat.HeartbeatResults != 0 {
		t.Fatalf("heartbeat repeat imported %d rows", repeat.HeartbeatResults)
	}
	if count := kumaHistoryTableCount(t, ctx, pool, "check_results"); count != 4 {
		t.Fatalf("repeat duplicated check results: %d", count)
	}
	repeatTotal, repeatUp, repeatDown, repeatSum, repeatN := kumaHistoryRollupTotals(t, ctx, pool, monitorID)
	if repeatTotal != total || repeatUp != up || repeatDown != downCount || repeatSum != latencySum || repeatN != latencyN {
		t.Fatalf("repeat changed rollups: %d/%d/%d %d/%d", repeatTotal, repeatUp, repeatDown, repeatSum, repeatN)
	}

	if err := st.PruneCheckResults(ctx, 1); err != nil {
		t.Fatal(err)
	}
	if count := kumaHistoryTableCount(t, ctx, pool, "check_results"); count != 2 {
		t.Fatalf("retention left %d raw samples, want 2 recent samples", count)
	}
	if count := kumaHistoryTableCount(t, ctx, pool, "check_result_imports"); count != 4 {
		t.Fatalf("retention removed deduplication ledger entries: %d", count)
	}
	afterPruneTotal, afterPruneUp, afterPruneDown, afterPruneSum, afterPruneN := kumaHistoryRollupTotals(t, ctx, pool, monitorID)
	if afterPruneTotal != total || afterPruneUp != up || afterPruneDown != downCount || afterPruneSum != latencySum || afterPruneN != latencyN {
		t.Fatalf("retention changed existing rollup semantics: %d/%d/%d %d/%d", afterPruneTotal, afterPruneUp, afterPruneDown, afterPruneSum, afterPruneN)
	}
	afterRetention, err := ImportKumaSQLite(ctx, st, nil, path, false)
	if err != nil {
		t.Fatal(err)
	}
	if afterRetention.HeartbeatResults != 0 {
		t.Fatalf("post-retention repeat imported %d rows", afterRetention.HeartbeatResults)
	}
	if count := kumaHistoryTableCount(t, ctx, pool, "check_results"); count != 2 {
		t.Fatalf("post-retention repeat reinserted pruned samples: %d", count)
	}
	finalTotal, finalUp, finalDown, finalSum, finalN := kumaHistoryRollupTotals(t, ctx, pool, monitorID)
	if finalTotal != total || finalUp != up || finalDown != downCount || finalSum != latencySum || finalN != latencyN {
		t.Fatalf("post-retention repeat double-counted rollups: %d/%d/%d %d/%d", finalTotal, finalUp, finalDown, finalSum, finalN)
	}
}

func TestImportKumaSQLiteHeartbeatPreservesLegacyRowsAndState(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	legacyMonitor, err := st.CreateMonitor(ctx, store.Monitor{
		Name: "Site", Type: "http", Target: "https://www.example.com",
		Status: "up", IntervalSeconds: 60, TimeoutSeconds: 10,
	})
	if err != nil {
		t.Fatal(err)
	}
	legacyCheckTime := time.Now().Add(-time.Hour)
	if err := st.UpdateMonitorStatus(ctx, legacyMonitor.ID, "down", legacyCheckTime); err != nil {
		t.Fatal(err)
	}
	legacyResult, err := st.InsertCheckResult(ctx, store.CheckResult{MonitorID: legacyMonitor.ID, Status: "down"})
	if err != nil {
		t.Fatal(err)
	}

	result, err := ImportKumaSQLite(ctx, st, nil, makeKumaHistorySQLite(t), false)
	if err != nil {
		t.Fatal(err)
	}
	if result.HeartbeatResults != 4 {
		t.Fatalf("legacy heartbeat import count = %d, want 4", result.HeartbeatResults)
	}
	monitors, err := st.ListMonitors(ctx)
	if err != nil || len(monitors) != 1 {
		t.Fatalf("legacy monitor was duplicated: %+v, %v", monitors, err)
	}
	if monitors[0].ID != legacyMonitor.ID || monitors[0].SourceID != "1" || monitors[0].Status != "down" || monitors[0].LastCheckAt == nil || monitors[0].LastCheckAt.Sub(legacyCheckTime) > time.Second || legacyCheckTime.Sub(*monitors[0].LastCheckAt) > time.Second {
		t.Fatalf("legacy monitor state was not preserved: %+v", monitors[0])
	}
	var source, sourceID string
	if err := pool.QueryRow(ctx, `SELECT source, source_id FROM check_results WHERE id = $1`, legacyResult.ID).Scan(&source, &sourceID); err != nil {
		t.Fatal(err)
	}
	if source != "" || sourceID != "" {
		t.Fatalf("legacy check result was rewritten: source=%q source_id=%q", source, sourceID)
	}
	if count := kumaHistoryTableCount(t, ctx, pool, "check_results"); count != 5 {
		t.Fatalf("legacy plus imported history count = %d, want 5", count)
	}
}

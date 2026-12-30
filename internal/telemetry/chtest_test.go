//go:build chtest

package telemetry

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/spool"
)

func TestClickHouseFreshAndRepeatMigrations(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc, err := Open(ctx, Config{URL: raw})
	if err != nil {
		t.Fatalf("open: %v", err)
	}
	if svc == nil || !svc.Available(ctx) {
		t.Fatalf("clickhouse unavailable: %v", svc.Err())
	}
	defer svc.Close()
	// Fresh: drop the tables this package manages, then migrate from zero.
	for _, table := range []string{"otel_traces", "otel_logs", "schema_migrations"} {
		if err := svc.Writer().Exec(ctx, "DROP TABLE IF EXISTS "+table); err != nil {
			t.Fatalf("drop %s: %v", table, err)
		}
	}
	applied, err := svc.Migrate(ctx)
	if err != nil {
		t.Fatalf("fresh migrate: %v", err)
	}
	if applied != MigrationCount() {
		t.Fatalf("fresh applied = %d, want %d", applied, MigrationCount())
	}
	repeat, err := svc.Migrate(ctx)
	if err != nil || repeat != 0 {
		t.Fatalf("repeat migrate = %d, %v (want 0, nil)", repeat, err)
	}
	versions, err := svc.AppliedMigrations(ctx)
	if err != nil || len(versions) != MigrationCount() {
		t.Fatalf("applied versions = %v, %v", versions, err)
	}
}

func TestClickHouseWriterAndSearchRoundTrip(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc, err := Open(ctx, Config{URL: raw})
	if err != nil || svc == nil || !svc.Available(ctx) {
		t.Fatalf("clickhouse unavailable: %v", err)
	}
	defer svc.Close()
	if _, err := svc.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sp, err := spool.Open(t.TempDir(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	w := NewSpoolWriter(sp, svc, nil)
	now := time.Now().UTC().Truncate(time.Second)
	span := TraceRecord{
		Timestamp: now, TraceID: "0102030405060708090a0b0c0d0e0f10", SpanID: "0102030405060708",
		SpanName: "GET /orders", SpanKind: "server", EffectiveKind: "server", ServiceName: "api",
		SpanAttributes: map[string]string{"http.route": "/orders"}, ResourceAttributes: map[string]string{"service.name": "api"},
		Duration: 250000000, StatusCode: "ok", ProjectID: "proj_a", WorkspaceID: "ws_a",
		Events: []SpanEvent{{Name: "exception", TimeUnixNano: uint64(now.UnixNano()), Attributes: map[string]string{"type": "err"}}},
		Links:  []SpanLink{{TraceID: "aa", SpanID: "bb"}},
	}
	if err := w.AppendTraces(SpanEnvelope{ProjectID: "proj_a", Spans: []TraceRecord{span}}); err != nil {
		t.Fatal(err)
	}
	logRow := LogRecord{
		Timestamp: now, ServiceName: "api", SeverityText: "ERROR", SeverityNumber: 17, Body: "deadline exceeded",
		LogAttributes: map[string]string{"http.route": "/orders"}, ProjectID: "proj_a", WorkspaceID: "ws_a",
	}
	if err := w.AppendLogs(LogEnvelope{ProjectID: "proj_a", Logs: []LogRecord{logRow}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	var traceCount, logCount uint64
	if err := svc.Writer().QueryRow(ctx, `SELECT count() FROM otel_traces WHERE ProjectId = 'proj_a' AND TraceId = ?`, span.TraceID).Scan(&traceCount); err != nil {
		t.Fatal(err)
	}
	if err := svc.Writer().QueryRow(ctx, `SELECT count() FROM otel_logs WHERE ProjectId = 'proj_a' AND Body = ?`, "deadline exceeded").Scan(&logCount); err != nil {
		t.Fatal(err)
	}
	if traceCount != 1 || logCount != 1 {
		t.Fatalf("counts traces=%d logs=%d, want 1/1", traceCount, logCount)
	}
	rows, err := svc.SearchTraces(ctx, "proj_a", `service:api duration>=100ms "orders"`, now.Add(-time.Hour), now.Add(time.Hour), 10, 5*time.Second)
	if err != nil || len(rows) != 1 || rows[0].SpanName != "GET /orders" || rows[0].Duration != 250000000 {
		t.Fatalf("search traces rows=%+v err=%v", rows, err)
	}
	logs, err := svc.SearchLogs(ctx, "proj_a", `service:api level:error "deadline"`, now.Add(-time.Hour), now.Add(time.Hour), 10, 5*time.Second)
	if err != nil || len(logs) != 1 || logs[0].Body != "deadline exceeded" {
		t.Fatalf("search logs rows=%+v err=%v", logs, err)
	}
	// Another project cannot see the rows.
	other, err := svc.SearchTraces(ctx, "proj_b", "service:api", now.Add(-time.Hour), now.Add(time.Hour), 10, 5*time.Second)
	if err != nil || len(other) != 0 {
		t.Fatalf("cross-project rows=%+v err=%v", other, err)
	}
	// Spool offset committed after successful insert.
	if stats := sp.Stats(); stats.Drained < 2 || stats.PendingBytes != 0 {
		t.Fatalf("spool stats = %+v", stats)
	}
}

func TestClickHouseEntrySpanAndDependencyMetrics(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc, err := Open(ctx, Config{URL: raw})
	if err != nil || svc == nil || !svc.Available(ctx) {
		t.Fatalf("clickhouse unavailable: %v", err)
	}
	defer svc.Close()
	if _, err := svc.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	project := "proj_metrics_" + strings.ReplaceAll(time.Now().UTC().Format("150405.000000000"), ".", "_")
	now := time.Now().UTC().Truncate(time.Minute)
	span := func(trace, id, parent, name, kind, effective, status string, dur int64, depType, depSys, depTarget, depEntity string) TraceRecord {
		return TraceRecord{
			Timestamp: now, TraceID: trace, SpanID: id, ParentSpanID: parent, SpanName: name,
			SpanKind: kind, EffectiveKind: effective, ServiceName: "api", StatusCode: status,
			Duration: dur, ProjectID: project, DependencyType: depType, DependencySystem: depSys,
			DependencyTarget: depTarget, DependencyEntityID: depEntity,
		}
	}
	rows := []TraceRecord{
		span("t1", "s1", "", "GET /orders", "server", "server", "ok", 100_000_000, "", "", "", ""),
		span("t1", "s2", "s1", "SELECT orders", "client", "client", "ok", 20_000_000, "database", "postgresql", "shop", "ent_db"),
		span("t1", "s3", "s1", "POST https://hooks.example/x", "client", "client", "error", 30_000_000, "http", "http", "hooks.example", "ent_http"),
		// Child internal span is not an entry span and must not be counted in service RED.
		span("t1", "s4", "s1", "internal work", "internal", "internal", "error", 500_000_000, "", "", "", ""),
	}
	sp, err := spool.Open(t.TempDir(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	w := NewSpoolWriter(sp, svc, nil)
	if err := w.AppendTraces(SpanEnvelope{ProjectID: project, Spans: rows}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	time.Sleep(1200 * time.Millisecond)
	metrics, err := svc.ServiceMetrics(ctx, project, now.Add(-2*time.Minute), now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(metrics) != 1 || metrics[0].ServiceName != "api" || metrics[0].RequestCount != 1 || metrics[0].ErrorCount != 0 {
		t.Fatalf("service metrics = %+v", metrics)
	}
	if metrics[0].P95 < 100_000_000 || metrics[0].P95 > 101_000_000 {
		t.Fatalf("service p95 = %v, want ~100ms", metrics[0].P95)
	}
	deps, err := svc.DependencyMetrics(ctx, project, now.Add(-2*time.Minute), now.Add(2*time.Minute))
	if err != nil {
		t.Fatal(err)
	}
	if len(deps) != 2 {
		t.Fatalf("dependency metrics = %+v", deps)
	}
	seenDB, seenHTTP := false, false
	for _, d := range deps {
		if d.DependencyTarget == "shop" && d.DependencyType == "database" && d.CallCount == 1 && d.DependencyEntity == "ent_db" {
			seenDB = true
		}
		if d.DependencyTarget == "hooks.example" && d.DependencyType == "http" && d.ErrorCount == 1 {
			seenHTTP = true
		}
	}
	if !seenDB || !seenHTTP {
		t.Fatalf("dependency rows = %+v", deps)
	}
}

func TestClickHouseSpoolCrashAndDedupeDurability(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc, err := Open(ctx, Config{URL: raw})
	if err != nil || svc == nil || !svc.Available(ctx) {
		t.Fatalf("clickhouse unavailable: %v", err)
	}
	defer svc.Close()
	if _, err := svc.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	project := "proj_dedupe_" + strings.ReplaceAll(time.Now().UTC().Format("150405.000000000"), ".", "_")
	dir := t.TempDir()
	sp, err := spool.Open(dir, 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC().Truncate(time.Second)
	w := NewSpoolWriter(sp, svc, nil)
	if err := w.AppendTraces(SpanEnvelope{ProjectID: project, Spans: []TraceRecord{{
		Timestamp: now, TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", SpanID: "1111111111111111",
		SpanName: "GET /dedupe", SpanKind: "server", EffectiveKind: "server", ServiceName: "api",
		Duration: 1000000, StatusCode: "ok", ProjectID: project,
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := sp.Close(); err != nil {
		t.Fatal(err)
	}
	// Simulate restart after crash: reopen spool from disk without advancing offset,
	// insert once directly using the exact content-hashed token, then Flush replays it.
	sp2, err := spool.Open(dir, 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp2.Close()
	var captured []spool.Record
	if _, err := sp2.DrainBatch(ctx, 10, func(recs []spool.Record) error {
		captured = append(captured, recs...)
		return errSentinelStop
	}); err == nil {
		t.Fatal("expected sentinel error to keep offset uncommitted")
	}
	token := batchDedupeToken("crowsnest-traces", captured[0].Offset, captured)
	w2 := NewSpoolWriter(sp2, svc, nil)
	rows := []TraceRecord{{
		Timestamp: now, TraceID: "aaaaaaaaaaaaaaaaaaaaaaaaaaaaaaaa", SpanID: "1111111111111111",
		SpanName: "GET /dedupe", SpanKind: "server", EffectiveKind: "server", ServiceName: "api",
		Duration: 1000000, StatusCode: "ok", ProjectID: project,
	}}
	// First insert simulates ClickHouse accepting the batch right before process kill.
	if err := w2.Svc.InsertTraces(ctx, rows, token); err != nil {
		t.Fatalf("first insert: %v", err)
	}
	// Second flush replays the uncommitted spool record with the exact same token.
	if err := w2.Flush(ctx); err != nil {
		t.Fatalf("replay flush: %v", err)
	}
	var count uint64
	if err := svc.Writer().QueryRow(ctx, `SELECT count() FROM otel_traces WHERE ProjectId = ?`, project).Scan(&count); err != nil {
		t.Fatal(err)
	}
	if count != 1 {
		t.Fatalf("deduped row count = %d, want 1", count)
	}
	// Verify a fresh spool at offset (1,0) with a DIFFERENT project does NOT collide!
	otherProject := project + "_other"
	sp3, err := spool.Open(t.TempDir(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp3.Close()
	w3 := NewSpoolWriter(sp3, svc, nil)
	if err := w3.AppendTraces(SpanEnvelope{ProjectID: otherProject, Spans: []TraceRecord{{
		Timestamp: now, TraceID: "bbbbbbbbbbbbbbbbbbbbbbbbbbbbbbbb", SpanID: "2222222222222222",
		SpanName: "GET /other", SpanKind: "server", EffectiveKind: "server", ServiceName: "api",
		Duration: 1000000, StatusCode: "ok", ProjectID: otherProject,
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := w3.Flush(ctx); err != nil {
		t.Fatalf("other spool flush: %v", err)
	}
	var otherCount uint64
	if err := svc.Writer().QueryRow(ctx, `SELECT count() FROM otel_traces WHERE ProjectId = ?`, otherProject).Scan(&otherCount); err != nil {
		t.Fatal(err)
	}
	if otherCount != 1 {
		t.Fatalf("other project row count = %d, want 1 (token collision across spools)", otherCount)
	}
}

func TestClickHouseReadOnlySQLUserEnforcesRestrictions(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	admin, err := Open(ctx, Config{URL: raw})
	if err != nil || admin == nil || !admin.Available(ctx) {
		t.Fatalf("clickhouse unavailable: %v", err)
	}
	defer admin.Close()
	if _, err := admin.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	// Create a real ClickHouse read-only user restricted by server-side grants + readonly=1.
	_ = admin.Writer().Exec(ctx, `DROP USER IF EXISTS crowsnest_ro_test`)
	if err := admin.Writer().Exec(ctx, `CREATE USER crowsnest_ro_test IDENTIFIED BY 'ro_test_pw' SETTINGS readonly = 1, max_execution_time = 10, max_result_rows = 100, result_overflow_mode = 'break'`); err != nil {
		t.Fatalf("create readonly user: %v", err)
	}
	defer admin.Writer().Exec(ctx, `DROP USER IF EXISTS crowsnest_ro_test`)
	if err := admin.Writer().Exec(ctx, `GRANT SELECT ON crowsnest.* TO crowsnest_ro_test`); err != nil {
		t.Fatalf("grant select: %v", err)
	}
	roURL := strings.Replace(raw, "crowsnest:crowsnest@", "crowsnest_ro_test:ro_test_pw@", 1)
	svc, err := Open(ctx, Config{URL: raw, ReadURL: roURL})
	if err != nil || !svc.Available(ctx) || !svc.ReadOnlyUserConfigured() {
		t.Fatalf("open with ro user failed: err=%v ro=%v", err, svc.ReadOnlyUserConfigured())
	}
	defer svc.Close()

	// 1. Direct write refused by ClickHouse itself.
	if err := svc.Reader().Exec(ctx, `INSERT INTO otel_logs (Timestamp, ServiceName, Body, ProjectId) VALUES (now64(9), 'x', 'bad', 'p')`); err == nil {
		t.Fatal("readonly user was allowed to INSERT into otel_logs")
	}
	// 2. SETTINGS override refused by ClickHouse readonly=1.
	if _, err := svc.ExecuteReadOnlySQL(ctx, `SELECT 1 SETTINGS max_execution_time = 999`, 10, 5*time.Second); err == nil {
		t.Fatal("readonly user was allowed to override SETTINGS")
	}
	// 3. Other database/system.users access refused by ClickHouse grants.
	if _, err := svc.ExecuteReadOnlySQL(ctx, `SELECT name FROM system.users`, 10, 5*time.Second); err == nil {
		t.Fatal("readonly user was allowed to read system.users")
	}
	// 4. Legitimate SELECT and all telemetry read APIs work cleanly through readonly=1 user.
	res, err := svc.ExecuteReadOnlySQL(ctx, `SELECT ServiceName, count() AS n FROM otel_traces GROUP BY ServiceName LIMIT 5`, 10, 5*time.Second)
	if err != nil {
		t.Fatalf("valid SELECT failed: %v", err)
	}
	if !res.ReadOnlyUserConfigured || len(res.Columns) != 2 {
		t.Fatalf("unexpected console result: %+v", res)
	}
	now := time.Now().UTC()
	if _, err := svc.ListTraces(ctx, TraceListOptions{ProjectID: "proj_a", Start: now.Add(-time.Hour), End: now.Add(time.Hour), Limit: 10}); err != nil {
		t.Fatalf("ListTraces via readonly user failed: %v", err)
	}
	if _, err := svc.QueryLogs(ctx, "proj_a", "", now.Add(-time.Hour), now.Add(time.Hour), 10, 5*time.Second); err != nil {
		t.Fatalf("QueryLogs via readonly user failed: %v", err)
	}
	if _, err := svc.SearchTraces(ctx, "proj_a", "", now.Add(-time.Hour), now.Add(time.Hour), 10, 5*time.Second); err != nil {
		t.Fatalf("SearchTraces via readonly user failed: %v", err)
	}
	if _, err := svc.CountQuery(ctx, "proj_a", "logs", "", now.Add(-time.Hour), now.Add(time.Hour), 5*time.Second); err != nil {
		t.Fatalf("CountQuery via readonly user failed: %v", err)
	}
	// 5. StoreStats works even when read-only user lacks system.parts grant.
	stats, err := svc.StoreStats(ctx)
	if err != nil || len(stats) != 8 {
		t.Fatalf("store stats = %+v err=%v", stats, err)
	}
}

func TestClickHouseTracesAndLogsReadAPIs(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc, err := Open(ctx, Config{URL: raw})
	if err != nil || !svc.Available(ctx) {
		t.Fatalf("clickhouse unavailable: %v", err)
	}
	defer svc.Close()
	if _, err := svc.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	project := "proj_read_" + strings.ReplaceAll(time.Now().UTC().Format("150405.000000000"), ".", "_")
	now := time.Now().UTC().Truncate(time.Second)
	sp, err := spool.Open(t.TempDir(), 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	w := NewSpoolWriter(sp, svc, nil)
	if err := w.AppendTraces(SpanEnvelope{ProjectID: project, Spans: []TraceRecord{
		{
			Timestamp: now, TraceID: "cccccccccccccccccccccccccccccccc", SpanID: "1111111111111111",
			SpanName: "POST /checkout", SpanKind: "server", EffectiveKind: "server", ServiceName: "api",
			Duration: 1_200_000_000, StatusCode: "error", ProjectID: project,
			Events: []SpanEvent{{Name: "exception", TimeUnixNano: uint64(now.UnixNano()), Attributes: map[string]string{"exception.type": "TimeoutError"}}},
			Links:  []SpanLink{{TraceID: "dddddddddddddddddddddddddddddddd", SpanID: "2222222222222222"}},
		},
		{
			Timestamp: now.Add(5 * time.Millisecond), TraceID: "cccccccccccccccccccccccccccccccc", SpanID: "3333333333333333",
			ParentSpanID: "1111111111111111", SpanName: "SELECT orders", SpanKind: "client", EffectiveKind: "client", ServiceName: "api",
			Duration: 900_000_000, StatusCode: "ok", ProjectID: project, DependencyType: "database", DependencySystem: "postgresql", DependencyTarget: "shop",
		},
	}}); err != nil {
		t.Fatal(err)
	}
	if err := w.AppendLogs(LogEnvelope{ProjectID: project, Logs: []LogRecord{{
		Timestamp: now, TraceID: "cccccccccccccccccccccccccccccccc", SpanID: "1111111111111111",
		SeverityText: "ERROR", SeverityNumber: 17, ServiceName: "api", Body: "order query timeout",
		ResourceAttributes: map[string]string{"host.name": "app-1", "container.name": "api-1", "deployment.environment": "prod"},
		ProjectID:          project,
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	list, err := svc.ListTraces(ctx, TraceListOptions{
		ProjectID: project, Query: "service:api", Start: now.Add(-time.Hour), End: now.Add(time.Hour), Sort: "slow", Limit: 20,
	})
	if err != nil || len(list.Traces) != 1 || list.Traces[0].SpanCount != 2 || list.Traces[0].ErrorCount != 1 || len(list.Histogram) != TraceHistBuckets {
		t.Fatalf("list traces = %+v err=%v", list, err)
	}
	detail, err := svc.GetTrace(ctx, project, "cccccccccccccccccccccccccccccccc", 100)
	if err != nil || len(detail.Spans) != 2 || detail.LogCount != 1 || len(detail.Spans[0].Events) != 1 || len(detail.Spans[0].Links) != 1 {
		t.Fatalf("get trace = %+v err=%v", detail, err)
	}
	logsRes, err := svc.QueryLogs(ctx, project, `service:api level:error host:app-1`, now.Add(-time.Hour), now.Add(time.Hour), 50, 5*time.Second)
	if err != nil || logsRes.Total != 1 || len(logsRes.Logs) != 1 || len(logsRes.Histogram) != LogHistBins || len(logsRes.Facets["host"]) != 1 {
		t.Fatalf("query logs = %+v err=%v", logsRes, err)
	}
	cnt, err := svc.CountQuery(ctx, project, "logs", `level:error`, now.Add(-time.Hour), now.Add(time.Hour), 5*time.Second)
	if err != nil || cnt != 1 {
		t.Fatalf("count query = %d err=%v", cnt, err)
	}
}

var errSentinelStop = &sentinelErr{}

type sentinelErr struct{}

func (*sentinelErr) Error() string { return "stop before commit" }

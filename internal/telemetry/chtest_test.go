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

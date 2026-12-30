//go:build chtest

package api

import (
	"bytes"
	"context"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"strings"
	"testing"
	"time"

	"google.golang.org/protobuf/proto"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"

	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func clickHouseTestURL() string {
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	return raw
}

func chE2EPost(ts testServer, path, contentType, token string, body []byte) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodPost, path, bytes.NewReader(body))
	req.Header.Set("Content-Type", contentType)
	if token != "" {
		req.Header.Set("Authorization", "Bearer "+token)
	}
	w := httptest.NewRecorder()
	ts.engine.ServeHTTP(w, req)
	return w
}

func chE2EOTLPTraceBody(t *testing.T, now time.Time) ([]byte, string) {
	t.Helper()
	traceID := []byte{9, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15}
	spanID := []byte{8, 1, 2, 3, 4, 5, 6, 7}
	req := &collectortracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "ch-e2e-api"}}},
			}},
			ScopeSpans: []*tracepb.ScopeSpans{{
				Scope: &commonpb.InstrumentationScope{Name: "ch-e2e-test", Version: "1.0"},
				Spans: []*tracepb.Span{{
					TraceId: traceID, SpanId: spanID, Name: "GET /ch-e2e", Kind: tracepb.Span_SPAN_KIND_SERVER,
					StartTimeUnixNano: uint64(now.Add(-120 * time.Millisecond).UnixNano()), EndTimeUnixNano: uint64(now.UnixNano()),
					Attributes: []*commonpb.KeyValue{
						{Key: "http.route", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "/ch-e2e"}}},
					},
				}},
			}},
		}},
	}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return raw, fmt.Sprintf("%x", traceID)
}

func chE2EOTLPLogBody(t *testing.T, now time.Time) []byte {
	t.Helper()
	req := &collectorlogspb.ExportLogsServiceRequest{
		ResourceLogs: []*logspb.ResourceLogs{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "ch-e2e-api"}}},
			}},
			ScopeLogs: []*logspb.ScopeLogs{{
				Scope: &commonpb.InstrumentationScope{Name: "ch-e2e-test", Version: "1.0"},
				LogRecords: []*logspb.LogRecord{{
					TimeUnixNano: uint64(now.UnixNano()), SeverityText: "ERROR", SeverityNumber: 17,
					Body: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "ch-e2e otlp log marker deadline exceeded"}},
				}},
			}},
		}},
	}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

// TestClickHouseAPIE2EIngestQueryCopyPruneStatus exercises the real HTTP
// surface against a live single-node ClickHouse: OTLP traces/logs and Loki
// push through the spool, log/trace read APIs, the PostgreSQL -> ClickHouse
// copy with batched checkpoint resume and idempotence, retention prune, and
// /telemetry/status reporting the ClickHouse backend.
func TestClickHouseAPIE2EIngestQueryCopyPruneStatus(t *testing.T) {
	ctx, cancel := context.WithTimeout(context.Background(), 120*time.Second)
	defer cancel()
	svc, err := telemetry.Open(ctx, telemetry.Config{URL: clickHouseTestURL()})
	if err != nil || svc == nil || !svc.Available(ctx) {
		t.Fatalf("clickhouse unavailable: %v", err)
	}
	defer svc.Close()
	if _, err := svc.Migrate(ctx); err != nil {
		t.Fatalf("clickhouse migrate: %v", err)
	}
	// Repeatable runs: clear only the default project's rows in every table.
	for _, table := range []string{"otel_traces", "otel_logs", "product_events", "session_replay_events", "persons", "person_distinct_ids"} {
		if err := svc.Writer().Exec(ctx, `ALTER TABLE `+table+` DELETE WHERE ProjectId = 'proj_default' SETTINGS mutations_sync = 2`); err != nil {
			t.Fatalf("clear %s: %v", table, err)
		}
	}

	loginLimiter.reset()
	pool := testdb.New(t)
	st := store.New(pool)
	sp, err := spool.Open(t.TempDir(), 16<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	writer := telemetry.NewSpoolWriter(sp, svc, nil)
	engine, closeEngine := NewWithClose(Deps{DB: pool, Store: st, PublicURL: "http://localhost", Telemetry: svc, TelemetryWriter: writer})
	t.Cleanup(closeEngine)
	ts := testServer{t: t, engine: engine, pool: pool}
	cookies := setupOwner(t, ts)
	write := hostsMutationHeaders(cookies, "proj_default")

	for _, module := range []string{"traces", "logs"} {
		if w, _ := ts.do(http.MethodPatch, "/api/v1/project-modules/"+module, `{"enabled":true}`, write, cookies); w.Code != http.StatusOK {
			t.Fatalf("enable %s module = %d %s", module, w.Code, w.Body.String())
		}
	}
	w, keyBody := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"ch-e2e","protocols":["traces","logs"]}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key = %d %s", w.Code, w.Body.String())
	}
	secret := keyBody["secret"].(string)

	now := time.Now().UTC().Truncate(time.Second)
	traceBody, traceID := chE2EOTLPTraceBody(t, now)
	if rec := chE2EPost(ts, "/otlp/v1/traces", "application/x-protobuf", secret, traceBody); rec.Code != http.StatusOK {
		t.Fatalf("otlp traces = %d %s", rec.Code, rec.Body.String())
	}
	if rec := chE2EPost(ts, "/otlp/v1/logs", "application/x-protobuf", secret, chE2EOTLPLogBody(t, now)); rec.Code != http.StatusOK {
		t.Fatalf("otlp logs = %d %s", rec.Code, rec.Body.String())
	}
	lokiBody := fmt.Sprintf(`{"streams":[{"stream":{"service_name":"ch-e2e-api","level":"error"},"values":[["%d","ch-e2e loki marker order timeout"]]}]}`, now.UnixNano())
	if rec := chE2EPost(ts, "/loki/api/v1/push", "application/json", secret, []byte(lokiBody)); rec.Code != http.StatusNoContent {
		t.Fatalf("loki push = %d %s", rec.Code, rec.Body.String())
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatalf("flush spool: %v", err)
	}

	// Read APIs query the real ClickHouse store.
	w, logResp := ts.do(http.MethodGet, "/api/v1/logs?range=1h&q="+urlQuery("service:ch-e2e-api"), "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("logs API = %d %s", w.Code, w.Body.String())
	}
	logs, _ := logResp["logs"].([]any)
	if len(logs) < 2 || int(logResp["total"].(float64)) < 2 {
		t.Fatalf("logs API rows = %d total=%v want >=2", len(logs), logResp["total"])
	}
	if !strings.Contains(w.Body.String(), "ch-e2e loki marker") || !strings.Contains(w.Body.String(), "ch-e2e otlp log marker") {
		t.Fatalf("logs API missing ingested markers: %s", w.Body.String())
	}
	w, traceResp := ts.do(http.MethodGet, "/api/v1/traces?range=1h&q="+urlQuery("service:ch-e2e-api"), "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("traces API = %d %s", w.Code, w.Body.String())
	}
	traces, _ := traceResp["traces"].([]any)
	if len(traces) != 1 {
		t.Fatalf("traces API = %#v", traceResp)
	}
	w, detailResp := ts.do(http.MethodGet, "/api/v1/traces/"+traceID, "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("trace detail = %d %s", w.Code, w.Body.String())
	}
	if spans, _ := detailResp["spans"].([]any); len(spans) != 1 {
		t.Fatalf("trace detail spans = %#v", detailResp)
	}
	if count := clickHouseCount(t, ctx, svc, `SELECT count() FROM otel_logs WHERE ProjectId = 'proj_default' AND ServiceName = 'ch-e2e-api'`); count < 2 {
		t.Fatalf("clickhouse otel_logs ch-e2e-api count = %d, want >=2", count)
	}

	// PostgreSQL -> ClickHouse copy: seed 5 logs/traces/events and a session in
	// PostgreSQL, then copy with batchSize 2 and limitBatches 1 to prove
	// checkpoint resume and idempotence.
	pgStore, err := telemetry.OpenPostgres(ctx, pool)
	if err != nil {
		t.Fatal(err)
	}
	copyTraces := make([]telemetry.TraceRecord, 0, 5)
	for i := 0; i < 5; i++ {
		tsRow := now.Add(-time.Minute + time.Duration(i)*time.Millisecond)
		if err := pgStore.InsertLogs(ctx, []telemetry.LogRecord{{
			Timestamp: tsRow, ServiceName: "ch-e2e-copy-log", SeverityText: "WARN", Body: fmt.Sprintf("pg copy log %d", i), ProjectID: "proj_default",
		}}, fmt.Sprintf("pg-copy-log-%d", i)); err != nil {
			t.Fatalf("seed pg log: %v", err)
		}
		copyTraces = append(copyTraces, telemetry.TraceRecord{
			Timestamp: tsRow, TraceID: fmt.Sprintf("e2e%029d", i), SpanID: fmt.Sprintf("%016d", i+1),
			SpanName: "GET /ch-e2e-copy", SpanKind: "server", EffectiveKind: "server", ServiceName: "ch-e2e-copy-trace",
			Duration: 10_000_000, StatusCode: "ok", ProjectID: "proj_default",
		})
		if err := pgStore.InsertProductEvents(ctx, []telemetry.ProductEvent{{
			EventID: fmt.Sprintf("ch-e2e-copy-ev-%d", i), ProjectID: "proj_default", WorkspaceID: "ws_default",
			Event: "ch_e2e_copy", DistinctID: "ch-e2e-copy-user", Timestamp: tsRow,
		}}); err != nil {
			t.Fatalf("seed pg event: %v", err)
		}
	}
	if err := pgStore.InsertTraces(ctx, copyTraces, "pg-copy-traces"); err != nil {
		t.Fatalf("seed pg traces: %v", err)
	}
	if err := pgStore.UpsertReplaySession(ctx, telemetry.ReplaySessionSummary{
		ProjectID: "proj_default", SessionID: "ch-e2e-copy-sess", DistinctID: "ch-e2e-copy-user",
		StartedAt: now.Add(-time.Minute), EndedAt: now.Add(-30 * time.Second), DurationMs: 30000, ChunkCount: 1,
	}); err != nil {
		t.Fatalf("seed pg session: %v", err)
	}

	// Dry run counts without writing.
	w, dryBody := ts.do(http.MethodPost, "/api/v1/telemetry/copy", `{"dryRun":true}`, write, cookies)
	if w.Code != http.StatusOK || dryBody["dryRun"] != true {
		t.Fatalf("copy dry run = %d %s", w.Code, w.Body.String())
	}
	if dryRows := dryBody["totalRows"].(float64); dryRows < 16 {
		t.Fatalf("copy dry run totalRows = %v, want >=16 (5 logs+5 traces+5 events+1 session)", dryRows)
	}
	if count := clickHouseCount(t, ctx, svc, `SELECT count() FROM otel_logs WHERE ProjectId = 'proj_default' AND ServiceName = 'ch-e2e-copy-log'`); count != 0 {
		t.Fatalf("dry run wrote %d CH rows", count)
	}

	sawPartial := false
	for attempt := 0; attempt < 20; attempt++ {
		w, copyBody := ts.do(http.MethodPost, "/api/v1/telemetry/copy", `{"batchSize":2,"limitBatches":1}`, write, cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("copy attempt %d = %d %s", attempt, w.Code, w.Body.String())
		}
		remaining := 0.0
		for _, rawSignal := range copyBody["signals"].([]any) {
			sig := rawSignal.(map[string]any)
			if sig["signal"] == "logs" && sig["remaining"].(float64) > 0 {
				sawPartial = true
			}
			remaining += sig["remaining"].(float64)
		}
		if remaining == 0 {
			break
		}
	}
	if !sawPartial {
		t.Fatal("copy never reported remaining rows; checkpoint resume was not exercised")
	}
	if count := clickHouseCount(t, ctx, svc, `SELECT count() FROM otel_logs WHERE ProjectId = 'proj_default' AND ServiceName = 'ch-e2e-copy-log'`); count != 5 {
		t.Fatalf("copied CH logs = %d, want 5", count)
	}
	if count := clickHouseCount(t, ctx, svc, `SELECT count() FROM otel_traces WHERE ProjectId = 'proj_default' AND ServiceName = 'ch-e2e-copy-trace'`); count != 5 {
		t.Fatalf("copied CH traces = %d, want 5", count)
	}
	// Re-running after completion copies nothing and duplicates nothing.
	w, rerun := ts.do(http.MethodPost, "/api/v1/telemetry/copy", `{}`, write, cookies)
	if w.Code != http.StatusOK || rerun["totalRows"].(float64) != 0 {
		t.Fatalf("copy rerun = %d %s", w.Code, w.Body.String())
	}
	if count := clickHouseCount(t, ctx, svc, `SELECT count() FROM otel_logs WHERE ProjectId = 'proj_default' AND ServiceName = 'ch-e2e-copy-log'`); count != 5 {
		t.Fatalf("copy rerun duplicated logs: %d", count)
	}
	pgTraces, err := svc.ListTraces(ctx, telemetry.TraceListOptions{ProjectID: "proj_default", Query: "service:ch-e2e-copy-trace", Start: now.Add(-time.Hour), End: now.Add(time.Hour), Limit: 20, Timeout: 5 * time.Second})
	if err != nil || len(pgTraces.Traces) != 5 {
		t.Fatalf("copied traces list = %+v err=%v, want 5 trace rows", pgTraces.Traces, err)
	}

	// Retention prune removes rows older than the cutoff (and keeps recent ones).
	old := now.Add(-72 * time.Hour)
	if err := svc.InsertLogs(ctx, []telemetry.LogRecord{{
		Timestamp: old, ServiceName: "ch-e2e-old", SeverityText: "INFO", Body: "ch-e2e-old-prune-marker", ProjectID: "proj_default",
	}}, "e2e-prune-old"); err != nil {
		t.Fatalf("insert old log: %v", err)
	}
	w, pruneBody := ts.do(http.MethodPost, "/api/v1/telemetry/prune", `{"before":"`+now.Add(-24*time.Hour).Format(time.RFC3339)+`"}`, write, cookies)
	if w.Code != http.StatusOK || pruneBody["deleted"].(float64) < 1 {
		t.Fatalf("prune = %d %s", w.Code, w.Body.String())
	}
	if count := clickHouseCount(t, ctx, svc, `SELECT count() FROM otel_logs WHERE ProjectId = 'proj_default' AND ServiceName = 'ch-e2e-old'`); count != 0 {
		t.Fatalf("old log survived prune: %d", count)
	}
	if count := clickHouseCount(t, ctx, svc, `SELECT count() FROM otel_logs WHERE ProjectId = 'proj_default' AND ServiceName = 'ch-e2e-api'`); count < 2 {
		t.Fatalf("prune removed recent logs: %d", count)
	}

	// Telemetry status reports the ClickHouse backend and its tables.
	w, statusBody := ts.do(http.MethodGet, "/api/v1/telemetry/status", "", hostsMutationHeaders(cookies, "proj_default"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("telemetry status = %d %s", w.Code, w.Body.String())
	}
	storeBlock := statusBody["store"].(map[string]any)
	if storeBlock["backend"] != "clickhouse" || storeBlock["configured"] != true || storeBlock["available"] != true {
		t.Fatalf("status store block = %#v", storeBlock)
	}
	if statusBody["clickhouse"].(map[string]any)["configured"] != true {
		t.Fatalf("status clickhouse block = %#v", statusBody["clickhouse"])
	}
	if tables, _ := storeBlock["tables"].([]any); len(tables) == 0 {
		t.Fatalf("status tables empty: %#v", storeBlock)
	}
}

func clickHouseCount(t *testing.T, ctx context.Context, svc *telemetry.Service, query string) uint64 {
	t.Helper()
	var count uint64
	if err := svc.Writer().QueryRow(ctx, query).Scan(&count); err != nil {
		t.Fatalf("clickhouse count query %q: %v", query, err)
	}
	return count
}

func urlQuery(q string) string {
	r := strings.NewReplacer(" ", "+", ":", "%3A", "\"", "%22", "@", "%40")
	return r.Replace(q)
}

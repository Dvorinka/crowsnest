package api

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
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
)

func otlpNanoTraceRequest(t *testing.T, now time.Time) ([]byte, string) {
	t.Helper()
	traceID := []byte{0xaa, 0xbb, 0xcc, 0xdd, 1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12}
	spanID := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	start := uint64(now.Add(-50 * time.Millisecond).UnixNano())
	end := uint64(now.UnixNano())
	req := &collectortracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "checkout"}}},
			}},
			ScopeSpans: []*tracepb.ScopeSpans{{
				Scope: &commonpb.InstrumentationScope{Name: "checkout-test"},
				Spans: []*tracepb.Span{{
					TraceId: traceID, SpanId: spanID, Name: "POST /pay",
					Kind: tracepb.Span_SPAN_KIND_SERVER, StartTimeUnixNano: start, EndTimeUnixNano: end,
					Attributes: []*commonpb.KeyValue{
						{Key: "http.request.method", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "POST"}}},
						{Key: "http.route", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "/pay"}}},
					},
				}},
			}},
		}},
	}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return raw, "aabbccdd0102030405060708090a0b0c"
}

func otlpNanoLogRequest(t *testing.T, now time.Time) []byte {
	t.Helper()
	req := &collectorlogspb.ExportLogsServiceRequest{
		ResourceLogs: []*logspb.ResourceLogs{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "checkout"}}},
			}},
			ScopeLogs: []*logspb.ScopeLogs{{
				Scope: &commonpb.InstrumentationScope{Name: "otlp"},
				LogRecords: []*logspb.LogRecord{{
					TimeUnixNano:   uint64(now.UnixNano()),
					SeverityText:   "ERROR",
					SeverityNumber: 17,
					Body:           &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "pg telemetry deadline exceeded"}},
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

func TestTelemetryPostgresBackendIngestAndReadPages(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ctx := context.Background()
	now := time.Now().UTC()
	for _, mod := range []string{"logs", "traces", "analytics", "sessions"} {
		if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
			VALUES ('proj_default', $1, true, '{}'::jsonb, 90)
			ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`, mod); err != nil {
			t.Fatal(err)
		}
	}
	// A second project gets the same modules to test isolation.
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ('proj_b', 'logs', true, '{}'::jsonb, 90), ('proj_b', 'traces', true, '{}'::jsonb, 90), ('proj_b', 'analytics', true, '{}'::jsonb, 90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`); err != nil {
		t.Fatal(err)
	}
	write := hostsMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"pg telemetry","protocols":["logs","traces","events"]}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key: %d %s", w.Code, w.Body.String())
	}
	secret := body["secret"].(string)

	pgStore, err := telemetry.OpenPostgres(ctx, pool)
	if err != nil {
		t.Fatalf("open postgres telemetry store: %v", err)
	}
	if !pgStore.Available(ctx) {
		t.Fatalf("postgres store unavailable: %v", pgStore.Err())
	}
	evSp, err := spool.Open(t.TempDir(), 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer evSp.Close()
	telSp, err := spool.Open(t.TempDir(), 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer telSp.Close()
	eventSpooler := NewEventSpooler(evSp, st, slog.New(slog.NewTextHandler(io.Discard, nil)))
	eventSpooler.SetTelemetry(pgStore, nil, "")
	telWriter := telemetry.NewSpoolWriter(telSp, pgStore, slog.New(slog.NewTextHandler(io.Discard, nil)))
	ts.engine = New(Deps{
		DB: pool, Store: st, Spooler: eventSpooler, Telemetry: pgStore, TelemetryWriter: telWriter,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})

	// Send a trace and a log over the real OTLP endpoints.
	traceRaw, traceID := otlpNanoTraceRequest(t, now)
	treq, _ := http.NewRequest(http.MethodPost, "/otlp/v1/traces", bytes.NewReader(traceRaw))
	treq.Header.Set("Content-Type", "application/x-protobuf")
	treq.Header.Set("Authorization", "Bearer "+secret)
	trec := httptest.NewRecorder()
	ts.engine.ServeHTTP(trec, treq)
	if trec.Code != http.StatusOK {
		t.Fatalf("otlp traces = %d body=%s", trec.Code, trec.Body.String())
	}
	logRaw := otlpNanoLogRequest(t, now)
	lreq, _ := http.NewRequest(http.MethodPost, "/otlp/v1/logs", bytes.NewReader(logRaw))
	lreq.Header.Set("Content-Type", "application/x-protobuf")
	lreq.Header.Set("Authorization", "Bearer "+secret)
	lrec := httptest.NewRecorder()
	ts.engine.ServeHTTP(lrec, lreq)
	if lrec.Code != http.StatusOK {
		t.Fatalf("otlp logs = %d body=%s", lrec.Code, lrec.Body.String())
	}

	// Send a page view over the PostHog capture endpoint.
	capture := fmt.Sprintf(`{"api_key":%q,"event":"$pageview","uuid":"pg-pageview-1","distinct_id":"visitor-pg","properties":{"$pathname":"/pricing","$current_url":"https://shop.example/pricing","$session_id":"pg-sess-1","$device":"desktop"}}`, secret)
	cw, cbody := ts.do(http.MethodPost, "/capture", capture, map[string]string{"Content-Type": "application/json"}, nil)
	if cw.Code != http.StatusOK {
		t.Fatalf("capture = %d body=%s", cw.Code, cw.Body.String())
	}
	if cbody["accepted"] != float64(1) {
		t.Fatalf("capture body = %#v", cbody)
	}

	// Drain both spools into PostgreSQL.
	if err := telWriter.Flush(ctx); err != nil {
		t.Fatalf("flush telemetry spool: %v", err)
	}
	if err := eventSpooler.Flush(ctx); err != nil {
		t.Fatalf("flush event spool: %v", err)
	}

	// Read pages/APIs through the existing routes.
	auth := tenancyProjectHeader("proj_default")
	gw, logsBody := ts.do(http.MethodGet, "/api/v1/logs?range=1h", "", auth, cookies)
	if gw.Code != http.StatusOK {
		t.Fatalf("GET /logs = %d body=%s", gw.Code, gw.Body.String())
	}
	if logsBody["total"] != float64(1) {
		t.Fatalf("logs total = %v body=%s", logsBody["total"], gw.Body.String())
	}
	items, _ := logsBody["logs"].([]any)
	if len(items) != 1 {
		t.Fatalf("logs items = %d", len(items))
	}

	tw, tracesBody := ts.do(http.MethodGet, "/api/v1/traces?range=1h", "", auth, cookies)
	if tw.Code != http.StatusOK {
		t.Fatalf("GET /traces = %d body=%s", tw.Code, tw.Body.String())
	}
	traceItems, _ := tracesBody["traces"].([]any)
	if len(traceItems) != 1 {
		t.Fatalf("traces = %#v", tracesBody)
	}
	dw, detailBody := ts.do(http.MethodGet, "/api/v1/traces/"+traceID, "", auth, cookies)
	if dw.Code != http.StatusOK {
		t.Fatalf("GET /traces/id = %d body=%s", dw.Code, dw.Body.String())
	}
	spans, _ := detailBody["spans"].([]any)
	if len(spans) != 1 {
		t.Fatalf("trace detail spans = %d body=%s", len(spans), dw.Body.String())
	}

	aw, overviewBody := ts.do(http.MethodGet, "/api/v1/analytics/overview?range=24h", "", auth, cookies)
	if aw.Code != http.StatusOK {
		t.Fatalf("GET /analytics/overview = %d body=%s", aw.Code, aw.Body.String())
	}
	if overviewBody["visitors"] != float64(1) || overviewBody["pageviews"] != float64(1) {
		t.Fatalf("overview = %s", aw.Body.String())
	}
	topPages, _ := overviewBody["topPages"].([]any)
	if len(topPages) == 0 || topPages[0].(map[string]any)["label"] != "/pricing" {
		t.Fatalf("top pages = %#v", topPages)
	}

	sw, sessionsBody := ts.do(http.MethodGet, "/api/v1/sessions?range=24h", "", auth, cookies)
	if sw.Code != http.StatusOK {
		t.Fatalf("GET /sessions = %d body=%s", sw.Code, sw.Body.String())
	}
	if list, _ := sessionsBody["sessions"].([]any); list == nil {
		t.Fatalf("sessions body = %s", sw.Body.String())
	}

	// Status reports PostgreSQL as the store and does not require ClickHouse.
	stW, statusBody := ts.do(http.MethodGet, "/api/v1/telemetry/status", "", auth, cookies)
	if stW.Code != http.StatusOK {
		t.Fatalf("GET /telemetry/status = %d body=%s", stW.Code, stW.Body.String())
	}
	storeInfo, _ := statusBody["store"].(map[string]any)
	if storeInfo["backend"] != "postgres" || storeInfo["available"] != true {
		t.Fatalf("store status = %#v", statusBody["store"])
	}
	chInfo, _ := statusBody["clickhouse"].(map[string]any)
	if chInfo["configured"] != false {
		t.Fatalf("clickhouse status = %#v, want not configured", chInfo)
	}
	if bytes.Contains(stW.Body.Bytes(), []byte("CROWSNEST_CLICKHOUSE_URL")) {
		t.Fatalf("status mentions ClickHouse env: %s", stW.Body.String())
	}

	// Prune route removes old telemetry rows for the caller's project.
	old := now.Add(-40 * 24 * time.Hour)
	if err := pgStore.InsertLogs(ctx, []telemetry.LogRecord{{Timestamp: old, ServiceName: "old-svc", SeverityText: "INFO", Body: "old row", ProjectID: "proj_default"}}, ""); err != nil {
		t.Fatal(err)
	}
	pw, pbody := ts.do(http.MethodPost, "/api/v1/telemetry/prune", `{"before":"`+now.Add(-24*time.Hour).Format(time.RFC3339)+`"}`, write, cookies)
	if pw.Code != http.StatusOK {
		t.Fatalf("POST /telemetry/prune = %d body=%s", pw.Code, pw.Body.String())
	}
	if pbody["deleted"] == float64(0) {
		t.Fatalf("prune deleted = %v body=%s", pbody["deleted"], pw.Body.String())
	}
	if pW, pb := ts.do(http.MethodPost, "/api/v1/telemetry/prune", `{}`, write, cookies); pW.Code != http.StatusOK || pb["deleted"] == float64(0) {
		// Second prune uses the default retention (90d), so the old row is already gone;
		// the response may be zero, but must still be a clean 200.
		if pW.Code != http.StatusOK {
			t.Fatalf("second POST /telemetry/prune = %d body=%s", pW.Code, pW.Body.String())
		}
	}

	// Project isolation on reads.
	bw, _ := ts.do(http.MethodGet, "/api/v1/logs?range=1h", "", tenancyProjectHeader("proj_b"), cookies)
	if bw.Code != http.StatusOK {
		t.Fatalf("GET /logs proj_b = %d body=%s", bw.Code, bw.Body.String())
	}
	var bbody map[string]any
	_ = json.Unmarshal(bw.Body.Bytes(), &bbody)
	if bbody["total"] != float64(0) {
		t.Fatalf("proj_b logs leaked: %s", bw.Body.String())
	}
	if _, err := pool.Exec(ctx, `SELECT 1`); err != nil {
		t.Fatal(err)
	}
	_ = store.DefaultProjectID
}

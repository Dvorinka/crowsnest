package api

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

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

func otlpTraceRequest(t *testing.T) []byte {
	t.Helper()
	traceID := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	req := &collectortracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "checkout"}}},
			}},
			ScopeSpans: []*tracepb.ScopeSpans{{
				Scope: &commonpb.InstrumentationScope{Name: "checkout-test", Version: "1.0"},
				Spans: []*tracepb.Span{
					{
						TraceId: traceID, SpanId: spanID, Name: "POST /pay",
						Kind: tracepb.Span_SPAN_KIND_SERVER, StartTimeUnixNano: 1000, EndTimeUnixNano: 5001000,
						Attributes: []*commonpb.KeyValue{
							{Key: "http.request.method", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "POST"}}},
							{Key: "http.route", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "/pay"}}},
							{Key: "gen_ai.system", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "openai"}}},
							{Key: "gen_ai.request.model", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "gpt-4o"}}},
							{Key: "gen_ai.usage.input_tokens", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 42}}},
						},
					},
					{Name: "invalid without ids"},
				},
			}},
		}},
	}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	return raw
}

func TestOTLPTracesRequiresKeyAndModuleAndSpools(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ctx := context.Background()
	// Create a traces ingest key via API.
	write := hostsMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"OTLP traces","protocols":["traces"]}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create traces key: %d %s", w.Code, w.Body.String())
	}
	secret := body["secret"].(string)
	raw := otlpTraceRequest(t)
	post := func(path, token string) (*http.Response, []byte) {
		req, _ := http.NewRequest(http.MethodPost, path, bytes.NewReader(raw))
		req.Header.Set("Content-Type", "application/x-protobuf")
		if token != "" {
			req.Header.Set("Authorization", "Bearer "+token)
		}
		w := httptest.NewRecorder()
		ts.engine.ServeHTTP(w, req)
		resp := w.Result()
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return resp, b
	}
	// Unknown key is 401.
	resp, _ := post("/otlp/v1/traces", "cni_unknown_key_000000000000")
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unknown key status = %d", resp.StatusCode)
	}
	// Module disabled by default: 202 and dropped counted.
	resp, _ = post("/otlp/v1/traces", secret)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("module disabled status = %d body=%s", resp.StatusCode, string(raw[:0]))
	}
	// Enable traces module; with no ClickHouse configured still 202 dropped.
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'traces',true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	ts.engine = New(Deps{DB: pool, Store: st, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	resp, respBody := post("/otlp/v1/traces", secret)
	if resp.StatusCode != http.StatusAccepted || !bytes.Contains(respBody, []byte("not configured")) {
		t.Fatalf("disabled telemetry status=%d body=%s", resp.StatusCode, respBody)
	}
	// Configured (unreachable) ClickHouse spools and acks with partial success count.
	sp, err := spool.Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	tel, err := telemetry.Open(ctx, telemetry.Config{URL: "clickhouse://u:p@127.0.0.1:1/crowsnest"})
	if err != nil {
		t.Fatal(err)
	}
	tw := telemetry.NewSpoolWriter(sp, tel, nil)
	ts.engine = New(Deps{DB: pool, Store: st, Spooler: NewEventSpooler(sp, st, nil), Telemetry: tel, TelemetryWriter: tw, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	resp, respBody = post("/otlp/v1/traces", secret)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("spooled status=%d body=%s", resp.StatusCode, respBody)
	}
	var out collectortracepb.ExportTraceServiceResponse
	if err := proto.Unmarshal(respBody, &out); err != nil {
		t.Fatalf("decode OTLP response: %v body=%s", err, respBody)
	}
	if out.GetPartialSuccess().GetRejectedSpans() != 1 {
		t.Fatalf("rejected spans = %d, want 1", out.GetPartialSuccess().GetRejectedSpans())
	}
	if stats := sp.Stats(); stats.Accepted == 0 || stats.PendingBytes == 0 {
		t.Fatalf("spool stats = %+v", stats)
	}
	// GenAI attributes copied into custom events.
	var eventsCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM app_events WHERE source = 'otlp' AND name = 'gen_ai.turn'`).Scan(&eventsCount); err != nil {
		t.Fatal(err)
	}
	if eventsCount == 0 {
		t.Fatal("gen_ai.turn event not stored")
	}
	// Invalid payload is 400, oversize cap path covered by decoder.
	req, _ := http.NewRequest(http.MethodPost, "/otlp/v1/traces", bytes.NewReader([]byte("not-protobuf")))
	req.Header.Set("Content-Type", "application/x-protobuf")
	req.Header.Set("Authorization", "Bearer "+secret)
	w2 := httptest.NewRecorder()
	ts.engine.ServeHTTP(w2, req)
	if w2.Code != http.StatusBadRequest {
		t.Fatalf("invalid payload status = %d", w2.Code)
	}
	_ = cookies
	_ = tw
	_ = tel.Close()
	_ = sp.Close()
}

func TestOTLPTracesResolveDependenciesAndCapEntities(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,'traces',true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
	write := hostsMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"deps","protocols":["traces"]}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", w.Code, w.Body.String())
	}
	secret := body["secret"].(string)
	sp, err := spool.Open(t.TempDir(), 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	tel, err := telemetry.Open(ctx, telemetry.Config{URL: "clickhouse://u:p@127.0.0.1:1/db"})
	if err != nil {
		t.Fatal(err)
	}
	defer tel.Close()
	tw := telemetry.NewSpoolWriter(sp, tel, nil)
	ts.engine = New(Deps{DB: pool, Store: st, Spooler: NewEventSpooler(sp, st, nil), Telemetry: tel, TelemetryWriter: tw, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	mkSpan := func(traceByte, spanByte byte, name string, attrs ...*commonpb.KeyValue) *tracepb.Span {
		tid := make([]byte, 16)
		sid := make([]byte, 8)
		for i := range tid {
			tid[i] = traceByte
		}
		for i := range sid {
			sid[i] = spanByte
		}
		return &tracepb.Span{
			TraceId: tid, SpanId: sid, Name: name, Kind: tracepb.Span_SPAN_KIND_CLIENT,
			StartTimeUnixNano: 1000, EndTimeUnixNano: 2000, Attributes: attrs,
		}
	}
	req := &collectortracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "api"}}}}},
			ScopeSpans: []*tracepb.ScopeSpans{{
				Scope: &commonpb.InstrumentationScope{Name: "deps"},
				Spans: []*tracepb.Span{
					mkSpan(1, 1, "SELECT", &commonpb.KeyValue{Key: "db.system", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "postgresql"}}}, &commonpb.KeyValue{Key: "db.namespace", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "shop"}}}),
					mkSpan(2, 2, "publish", &commonpb.KeyValue{Key: "messaging.system", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "kafka"}}}, &commonpb.KeyValue{Key: "messaging.destination.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "orders"}}}),
					mkSpan(3, 3, "POST", &commonpb.KeyValue{Key: "http.request.method", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "POST"}}}, &commonpb.KeyValue{Key: "url.full", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "https://user:secret@pay.example/v1/charge?token=leak"}}}),
				},
			}},
		}},
	}
	raw, _ := proto.Marshal(req)
	httpReq, _ := http.NewRequest(http.MethodPost, "/otlp/v1/traces", bytes.NewReader(raw))
	httpReq.Header.Set("Content-Type", "application/x-protobuf")
	httpReq.Header.Set("Authorization", "Bearer "+secret)
	rec := httptest.NewRecorder()
	ts.engine.ServeHTTP(rec, httpReq)
	if rec.Code != http.StatusOK {
		t.Fatalf("ingest status = %d body=%s", rec.Code, rec.Body.String())
	}
	type entRow struct{ kind, key, name string }
	rows, err := pool.Query(ctx, `SELECT kind, key, name FROM entities WHERE project_id = $1 ORDER BY kind, key`, store.DefaultProjectID)
	if err != nil {
		t.Fatal(err)
	}
	defer rows.Close()
	got := map[string]entRow{}
	for rows.Next() {
		var r entRow
		if err := rows.Scan(&r.kind, &r.key, &r.name); err != nil {
			t.Fatal(err)
		}
		got[r.kind+":"+r.key] = r
		for _, bad := range []string{"secret", "token=leak", "/v1/charge"} {
			if bytes.Contains([]byte(r.key), []byte(bad)) || bytes.Contains([]byte(r.name), []byte(bad)) {
				t.Fatalf("dependency entity leaked sensitive URL part: %+v", r)
			}
		}
	}
	for _, want := range []string{"service:api", "database:postgresql:shop", "queue:kafka:orders", "http:http:pay.example"} {
		if _, ok := got[want]; !ok {
			t.Fatalf("missing entity %s in %+v", want, got)
		}
	}
	var links int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM entity_links l JOIN entities s ON s.id = l.from_id AND s.kind = 'service' AND s.key = 'api' WHERE l.kind = 'calls' AND l.source = 'otlp'`).Scan(&links); err != nil {
		t.Fatal(err)
	}
	if links != 3 {
		t.Fatalf("calls links = %d, want 3", links)
	}
	// Stored span carries the dependency entity id and scrubbed target.
	var depKey string
	if err := pool.QueryRow(ctx, `SELECT key FROM entities WHERE project_id = $1 AND kind = 'http'`, store.DefaultProjectID).Scan(&depKey); err != nil {
		t.Fatal(err)
	}
	if depKey != "http:pay.example" {
		t.Fatalf("http dependency key = %q", depKey)
	}
}

func TestServiceMapEndpointRequiresTelemetryAndModule(t *testing.T) {
	_, _, ts, cookies := newTenancyIsolationServer(t)
	w, body := ts.do(http.MethodGet, "/api/v1/service-map", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusForbidden {
		t.Fatalf("disabled module status = %d body=%s", w.Code, w.Body.String())
	}
	_ = body
}

func TestOTLPJSONGzipAndLogsMixedBatchContract(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ctx := context.Background()
	for _, mod := range []string{"traces", "logs"} {
		if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,$2,true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`, store.DefaultProjectID, mod); err != nil {
			t.Fatal(err)
		}
	}
	write := hostsMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"otlp-both","protocols":["traces","logs"]}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", w.Code, w.Body.String())
	}
	secret := body["secret"].(string)
	sp, err := spool.Open(t.TempDir(), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	tel, err := telemetry.Open(ctx, telemetry.Config{URL: "clickhouse://u:p@127.0.0.1:1/db"})
	if err != nil {
		t.Fatal(err)
	}
	defer tel.Close()
	tw := telemetry.NewSpoolWriter(sp, tel, nil)
	ts.engine = NewIngestOnly(Deps{DB: pool, Store: st, Spooler: NewEventSpooler(sp, st, nil), Telemetry: tel, TelemetryWriter: tw, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})

	// Gzip JSON mixed trace batch: 1 valid + 1 missing ids -> partialSuccess.rejectedSpans == 1.
	jsonPayload, _ := json.Marshal(map[string]any{
		"resourceSpans": []any{map[string]any{
			"resource": map[string]any{"attributes": []any{map[string]any{"key": "service.name", "value": map[string]any{"stringValue": "edge"}}}},
			"scopeSpans": []any{map[string]any{
				"scope": map[string]any{"name": "otlphttp"},
				"spans": []any{
					map[string]any{"traceId": "0102030405060708090a0b0c0d0e0f10", "spanId": "0102030405060708", "name": "GET /health", "startTimeUnixNano": "1000", "endTimeUnixNano": "5000"},
					map[string]any{"name": "bad-span"},
				},
			}},
		}},
	})
	var gz bytes.Buffer
	gw := gzip.NewWriter(&gz)
	_, _ = gw.Write(jsonPayload)
	_ = gw.Close()
	req, _ := http.NewRequest(http.MethodPost, "/otlp/v1/traces", &gz)
	req.Header.Set("Content-Type", "application/json")
	req.Header.Set("Content-Encoding", "gzip")
	req.Header.Set("Authorization", "Bearer "+secret)
	rec := httptest.NewRecorder()
	ts.engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusOK {
		t.Fatalf("otlp json gzip traces status=%d body=%s", rec.Code, rec.Body.String())
	}
	var traceResp map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &traceResp); err != nil {
		t.Fatal(err)
	}
	ps := traceResp["partialSuccess"].(map[string]any)
	if int(ps["rejectedSpans"].(float64)) != 1 {
		t.Fatalf("rejectedSpans = %v, want 1", ps)
	}

	// Protobuf mixed log batch: 1 valid + 1 nil/empty scope group rejected.
	logReq := &collectorlogspb.ExportLogsServiceRequest{
		ResourceLogs: []*logspb.ResourceLogs{
			{
				Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{{Key: "service.name", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "edge"}}}}},
				ScopeLogs: []*logspb.ScopeLogs{
					{Scope: &commonpb.InstrumentationScope{Name: "otlp"}, LogRecords: []*logspb.LogRecord{{Body: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "ok"}}}}},
					{Scope: nil, LogRecords: []*logspb.LogRecord{{Body: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "drop"}}}}},
				},
			},
		},
	}
	logRaw, _ := proto.Marshal(logReq)
	lreq, _ := http.NewRequest(http.MethodPost, "/otlp/v1/logs", bytes.NewReader(logRaw))
	lreq.Header.Set("Content-Type", "application/x-protobuf")
	lreq.Header.Set("Authorization", "Bearer "+secret)
	lrec := httptest.NewRecorder()
	ts.engine.ServeHTTP(lrec, lreq)
	if lrec.Code != http.StatusOK {
		t.Fatalf("otlp logs status=%d body=%s", lrec.Code, lrec.Body.String())
	}
	var outLogs collectorlogspb.ExportLogsServiceResponse
	if err := proto.Unmarshal(lrec.Body.Bytes(), &outLogs); err != nil {
		t.Fatal(err)
	}
	if outLogs.GetPartialSuccess().GetRejectedLogRecords() != 1 {
		t.Fatalf("rejectedLogRecords = %d, want 1", outLogs.GetPartialSuccess().GetRejectedLogRecords())
	}
}

func TestCombinedSpoolStatsAndIsolatedSpools(t *testing.T) {
	evSp, err := spool.Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer evSp.Close()
	telSp, err := spool.Open(t.TempDir(), 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer telSp.Close()

	ev := NewEventSpooler(evSp, nil, nil)
	tw := telemetry.NewSpoolWriter(telSp, nil, nil)
	if _, err := evSp.Append("events", []byte(`{}`)); err != nil {
		t.Fatal(err)
	}
	if err := tw.AppendTraces(telemetry.SpanEnvelope{ProjectID: store.DefaultProjectID, Source: "otlp_traces"}); err != nil {
		t.Fatal(err)
	}
	if err := tw.AppendLogs(telemetry.LogEnvelope{ProjectID: store.DefaultProjectID, Source: "otlp_logs"}); err != nil {
		t.Fatal(err)
	}

	// Flushing EventSpooler must leave the dedicated telemetry spool untouched.
	if err := ev.Flush(context.Background()); err != nil {
		t.Fatal(err)
	}
	if got := tw.Stats(); got.Accepted != 2 || got.Drained != 0 || got.PendingBytes == 0 {
		t.Fatalf("telemetry spool disturbed by EventSpooler.Flush: %+v", got)
	}

	h := &handlers{spooler: ev, telemetryWriter: tw}
	st, ok := h.combinedSpoolStats()
	if !ok || st.Accepted != 3 || st.Drained != 1 || st.PendingBytes == 0 {
		t.Fatalf("combined distinct spool stats = %+v ok=%v, want accepted=3 drained=1 pending>0", st, ok)
	}

	// When a unit test shares one spool pointer, stats must not double-count.
	shared := &handlers{spooler: ev, telemetryWriter: telemetry.NewSpoolWriter(evSp, nil, nil)}
	ss, ok := shared.combinedSpoolStats()
	if !ok || ss.Accepted != 1 || ss.Drained != 1 {
		t.Fatalf("shared spool stats double-counted: %+v ok=%v", ss, ok)
	}
}

func TestIngestStatsCoalescingAndModuleCacheInvalidation(t *testing.T) {
	_, st, ts, cookies := newTenancyIsolationServer(t)
	ctx := store.WithProject(store.WithWorkspace(context.Background(), store.DefaultWorkspaceID), store.DefaultProjectID)
	perf := newIngestPerf(st)
	defer close(perf.stop)
	perf.record(store.DefaultProjectID, store.DefaultWorkspaceID, "otlp_traces", 10, 0, "")
	perf.record(store.DefaultProjectID, store.DefaultWorkspaceID, "otlp_traces", 15, 2, "sample_drop")
	perf.flush(ctx)
	sources, err := st.ForProject(store.DefaultProjectID).ListIngestSourceStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	found := false
	for _, s := range sources {
		if s.Source == "otlp_traces" {
			found = true
			if s.AcceptedCount != 25 || s.DroppedCount != 2 {
				t.Fatalf("coalesced stats = %+v, want accepted=25 dropped=2", s)
			}
		}
	}
	if !found {
		t.Fatalf("otlp_traces stats not flushed: %+v", sources)
	}

	// Verify module cache reflects PATCH immediately via invalidation.
	write := hostsMutationHeaders(cookies, store.DefaultProjectID)
	if w, _ := ts.do(http.MethodPatch, "/api/v1/project-modules/traces", `{"enabled":true}`, write, cookies); w.Code != http.StatusOK {
		t.Fatalf("enable traces: %d", w.Code)
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/service-map", "", write, cookies); w.Code != http.StatusServiceUnavailable {
		t.Fatalf("enabled traces should return 503 telemetry_unavailable, got %d", w.Code)
	}
	if w, _ := ts.do(http.MethodPatch, "/api/v1/project-modules/traces", `{"enabled":false}`, write, cookies); w.Code != http.StatusOK {
		t.Fatalf("disable traces: %d", w.Code)
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/service-map", "", write, cookies); w.Code != http.StatusForbidden {
		t.Fatalf("disabled traces must immediately return 403 after invalidation, got %d", w.Code)
	}
}

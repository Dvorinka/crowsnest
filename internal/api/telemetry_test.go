package api

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/protobuf/proto"

	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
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

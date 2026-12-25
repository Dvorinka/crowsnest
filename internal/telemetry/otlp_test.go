package telemetry

import (
	"bytes"
	"compress/gzip"
	"context"
	"encoding/json"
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
)

func kvString(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
}

func kvInt(k string, v int64) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: v}}}
}

func TestDecodeOTLPTracesProtobufGzipJSONAndRejected(t *testing.T) {
	traceID := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	req := &collectortracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				kvString("service.name", "api"), kvString("host.name", "app-2"),
			}},
			ScopeSpans: []*tracepb.ScopeSpans{{
				Scope: &commonpb.InstrumentationScope{Name: "test", Version: "1.0"},
				Spans: []*tracepb.Span{
					{
						TraceId: traceID, SpanId: spanID, Name: "GET /orders",
						Kind: tracepb.Span_SPAN_KIND_SERVER, StartTimeUnixNano: 1000, EndTimeUnixNano: 2500001000,
						Status: &tracepb.Status{Code: tracepb.Status_STATUS_CODE_OK},
						Attributes: []*commonpb.KeyValue{
							kvString("http.request.method", "GET"), kvString("http.route", "/orders"),
							kvString("gen_ai.system", "openai"), kvString("gen_ai.request.model", "gpt-4o"),
							kvInt("gen_ai.usage.input_tokens", 120), kvInt("gen_ai.usage.output_tokens", 30),
						},
					},
					{Name: "bad missing ids"},
					{TraceId: traceID, SpanId: spanID, Name: ""},
				},
			}},
		}},
	}
	raw, err := proto.Marshal(req)
	if err != nil {
		t.Fatal(err)
	}
	rows, rejected, err := DecodeOTLPTraces(bytes.NewReader(raw), "application/x-protobuf", "", "proj_a", "ws_a")
	if err != nil || rejected != 2 || len(rows) != 1 {
		t.Fatalf("protobuf decode rows=%d rejected=%d err=%v", len(rows), rejected, err)
	}
	row := rows[0]
	if row.ServiceName != "api" || row.TraceID != "0102030405060708090a0b0c0d0e0f10" || row.SpanID != "0102030405060708" ||
		row.Duration != 2500000000 || row.ProjectID != "proj_a" || row.SpanKind != "server" || row.EffectiveKind != "server" ||
		row.SpanAttributes["http.route"] != "/orders" || row.ResourceAttributes["host.name"] != "app-2" {
		t.Fatalf("row = %+v", row)
	}
	// Gzip protobuf round trip.
	var gz bytes.Buffer
	w := gzip.NewWriter(&gz)
	_, _ = w.Write(raw)
	_ = w.Close()
	rows, _, err = DecodeOTLPTraces(&gz, "application/x-protobuf", "gzip", "proj_a", "ws_a")
	if err != nil || len(rows) != 1 || rows[0].SpanName != "GET /orders" {
		t.Fatalf("gzip decode rows=%d err=%v", len(rows), err)
	}
	// JSON payload.
	jsonRaw, _ := json.Marshal(map[string]any{
		"resourceSpans": []any{map[string]any{
			"resource": map[string]any{"attributes": []any{map[string]any{"key": "service.name", "value": map[string]any{"stringValue": "worker"}}}},
			"scopeSpans": []any{map[string]any{
				"scope": map[string]any{"name": "json"},
				"spans": []any{map[string]any{
					"traceId": "0102030405060708090a0b0c0d0e0f10", "spanId": "0102030405060708",
					"name": "job", "startTimeUnixNano": "1000", "endTimeUnixNano": "2000",
				}},
			}},
		}},
	})
	rows, rejected, err = DecodeOTLPTraces(bytes.NewReader(jsonRaw), "application/json", "", "proj_a", "ws_a")
	if err != nil || rejected != 0 || len(rows) != 1 || rows[0].ServiceName != "worker" {
		t.Fatalf("json decode rows=%v rejected=%d err=%v", rows, rejected, err)
	}
	if _, _, err := DecodeOTLPTraces(bytes.NewReader([]byte("{bad")), "application/json", "", "p", "w"); err == nil {
		t.Fatal("malformed json accepted")
	}
	ev := GenAIEvents(rows[:0])
	if len(ev) != 0 {
		t.Fatalf("no genai events expected: %v", ev)
	}
}

func TestDecodeOTLPLogsAndGenAIEvents(t *testing.T) {
	req := &collectorlogspb.ExportLogsServiceRequest{
		ResourceLogs: []*logspb.ResourceLogs{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{kvString("service.name", "api")}},
			ScopeLogs: []*logspb.ScopeLogs{{
				Scope: &commonpb.InstrumentationScope{Name: "test"},
				LogRecords: []*logspb.LogRecord{
					{
						TimeUnixNano: 1000000000, TraceId: []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}, SpanId: []byte{1, 2, 3, 4, 5, 6, 7, 8},
						SeverityText: "ERROR", SeverityNumber: logspb.SeverityNumber_SEVERITY_NUMBER_ERROR,
						Body:       &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "deadline exceeded"}},
						Attributes: []*commonpb.KeyValue{kvString("http.route", "/orders")},
					},
					{Body: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "second"}}},
				},
			}},
		}},
	}
	raw, _ := proto.Marshal(req)
	rows, rejected, err := DecodeOTLPLogs(bytes.NewReader(raw), "application/x-protobuf", "", "proj_a", "")
	if err != nil || rejected != 0 || len(rows) != 2 {
		t.Fatalf("logs rows=%d rejected=%d err=%v", len(rows), rejected, err)
	}
	if rows[0].ServiceName != "api" || rows[0].SeverityText != "ERROR" || rows[0].Body != "deadline exceeded" ||
		rows[0].TraceID != "0102030405060708090a0b0c0d0e0f10" || rows[0].LogAttributes["http.route"] != "/orders" {
		t.Fatalf("log row = %+v", rows[0])
	}
	spans := []TraceRecord{{
		TraceID: "abc", SpanID: "def", Timestamp: time.Unix(10, 0).UTC(),
		SpanAttributes: map[string]string{
			"gen_ai.system": "anthropic", "gen_ai.request.model": "claude",
			"gen_ai.usage.input_tokens": "100", "gen_ai.usage.output_tokens": "20",
		},
	}}
	events := GenAIEvents(spans)
	if len(events) != 1 || events[0].Name != "gen_ai.turn" || events[0].DedupeID != "abc:def" || events[0].Props["model"] != "claude" {
		t.Fatalf("genai events = %+v", events)
	}
}

func TestEffectiveKindDerivation(t *testing.T) {
	cases := []struct {
		written string
		attrs   map[string]string
		root    bool
		want    string
	}{
		{"client", map[string]string{"http.route": "/"}, false, "client"},
		{"unspecified", map[string]string{"http.route": "/x"}, false, "server"},
		{"unspecified", map[string]string{"db.system": "postgresql"}, false, "client"},
		{"unspecified", map[string]string{"rpc.system": "grpc"}, false, "client"},
		{"unspecified", map[string]string{"messaging.system": "kafka", "messaging.operation": "publish"}, true, "producer"},
		{"unspecified", map[string]string{"messaging.system": "kafka", "messaging.operation": "receive"}, false, "consumer"},
		{"unspecified", map[string]string{"http.request.method": "GET"}, true, "server"},
		{"unspecified", map[string]string{"http.request.method": "GET", "url.full": "https://x"}, false, "client"},
		{"unspecified", map[string]string{"gen_ai.provider.name": "openai"}, false, "client"},
		{"unspecified", map[string]string{}, true, "server"},
		{"unspecified", map[string]string{}, false, "internal"},
	}
	for _, tc := range cases {
		if got := EffectiveKind(tc.written, tc.attrs, tc.root); got != tc.want {
			t.Fatalf("EffectiveKind(%s,%v,%v) = %s, want %s", tc.written, tc.attrs, tc.root, got, tc.want)
		}
	}
}

func TestSpoolWriterKeepsOffsetsWhenClickHouseUnavailable(t *testing.T) {
	dir := t.TempDir()
	sp, err := spool.Open(dir, 1<<20)
	if err != nil {
		t.Fatal(err)
	}
	svc, err := Open(context.Background(), Config{URL: "clickhouse://u:p@127.0.0.1:1/db"})
	if err != nil {
		t.Fatal(err)
	}
	w := NewSpoolWriter(sp, svc, nil)
	env := SpanEnvelope{ProjectID: "proj_a", Spans: []TraceRecord{{Timestamp: time.Now().UTC(), TraceID: "aa", SpanID: "bb", SpanName: "x"}}}
	if err := w.AppendTraces(env); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(context.Background()); err == nil {
		t.Fatal("flush with unavailable ClickHouse succeeded")
	}
	if stats := sp.Stats(); stats.PendingBytes == 0 || stats.Drained != 0 {
		t.Fatalf("spool stats = %+v, offsets must not advance", stats)
	}
	_ = svc.Close()
	_ = sp.Close()
}

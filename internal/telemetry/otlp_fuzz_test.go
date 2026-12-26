package telemetry

import (
	"bytes"
	"compress/gzip"
	"strings"
	"testing"

	"google.golang.org/protobuf/proto"

	collectorlogspb "go.opentelemetry.io/proto/otlp/collector/logs/v1"
	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	logspb "go.opentelemetry.io/proto/otlp/logs/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
)

func fuzzTelemetryGzip(t testing.TB, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fuzzTelemetryKVString(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
}

func FuzzDecodeOTLPTraces(f *testing.F) {
	traceID := []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16}
	spanID := []byte{1, 2, 3, 4, 5, 6, 7, 8}
	req := &collectortracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				fuzzTelemetryKVString("service.name", "api"), fuzzTelemetryKVString("host.name", "app-2"),
			}},
			ScopeSpans: []*tracepb.ScopeSpans{{
				Scope: &commonpb.InstrumentationScope{Name: "test", Version: "1.0"},
				Spans: []*tracepb.Span{
					{
						TraceId: traceID, SpanId: spanID, Name: "GET /orders",
						Kind: tracepb.Span_SPAN_KIND_SERVER, StartTimeUnixNano: 1000, EndTimeUnixNano: 2500001000,
						Status: &tracepb.Status{Code: tracepb.Status_STATUS_CODE_OK},
						Attributes: []*commonpb.KeyValue{
							fuzzTelemetryKVString("http.request.method", "GET"),
							fuzzTelemetryKVString("gen_ai.system", "openai"),
							fuzzTelemetryKVString("gen_ai.request.model", "gpt-4o"),
							{Key: "gen_ai.usage.input_tokens", Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_IntValue{IntValue: 120}}},
						},
						Events: []*tracepb.Span_Event{{Name: "exception", TimeUnixNano: 2000, Attributes: []*commonpb.KeyValue{fuzzTelemetryKVString("k", "v")}}},
						Links:  []*tracepb.Span_Link{{TraceId: traceID, SpanId: spanID, TraceState: "s", Attributes: []*commonpb.KeyValue{fuzzTelemetryKVString("lk", "lv")}}},
					},
					{Name: "bad missing ids"},
					{TraceId: traceID, SpanId: spanID, Name: ""},
				},
			}},
		}},
	}
	rawProto, err := proto.Marshal(req)
	if err != nil {
		f.Fatal(err)
	}
	jsonBody := []byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"worker"}}]},"scopeSpans":[{"scope":{"name":"json"},"spans":[{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708","name":"job","startTimeUnixNano":"1000","endTimeUnixNano":"2000"}]}]}]}`)

	type seed struct {
		body []byte
		ct   string
		enc  string
	}
	seeds := []seed{
		{rawProto, "application/x-protobuf", ""},
		{fuzzTelemetryGzip(f, rawProto), "application/x-protobuf", "gzip"},
		{jsonBody, "application/json", ""},
		{fuzzTelemetryGzip(f, jsonBody), "application/json", "gzip"},
		{jsonBody, "", ""},
		{[]byte(`{"resourceSpans":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"ünï✓"}}]},"scopeSpans":[{"scope":{"name":"json"},"spans":[{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708","name":"日本語","startTimeUnixNano":"1000","endTimeUnixNano":"999"}]}]}]}`), "application/json", ""},
		{[]byte(`{"resourceSpans":[]}`), "application/json", ""},
		{[]byte(`{"resourceSpans":[{"scopeSpans":[{"spans":[{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708","name":"` + strings.Repeat("s", 700) + `"}]}]}]}`), "application/json", ""},
		{[]byte(`{bad`), "application/json", ""},
		{[]byte("not protobuf"), "application/x-protobuf", ""},
		{[]byte{0x00, 0xff, 0xfe}, "application/x-protobuf", ""},
		{[]byte("not gzip"), "application/x-protobuf", "gzip"},
		{[]byte{}, "", ""},
	}
	for _, s := range seeds {
		f.Add(s.body, s.ct, s.enc)
	}

	f.Fuzz(func(t *testing.T, body []byte, contentType, contentEncoding string) {
		if len(body) > 1<<19 || len(contentType) > 128 || len(contentEncoding) > 32 {
			return
		}
		_, _, _ = DecodeOTLPTraces(bytes.NewReader(body), contentType, contentEncoding, "proj_fuzz", "ws_fuzz")
	})
}

func FuzzDecodeOTLPLogs(f *testing.F) {
	req := &collectorlogspb.ExportLogsServiceRequest{
		ResourceLogs: []*logspb.ResourceLogs{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				fuzzTelemetryKVString("service.name", "api"),
				fuzzTelemetryKVString("host.name", "app-2"),
			}},
			ScopeLogs: []*logspb.ScopeLogs{{
				Scope: &commonpb.InstrumentationScope{Name: "test"},
				LogRecords: []*logspb.LogRecord{
					{
						TimeUnixNano: 1000000000,
						TraceId:      []byte{1, 2, 3, 4, 5, 6, 7, 8, 9, 10, 11, 12, 13, 14, 15, 16},
						SpanId:       []byte{1, 2, 3, 4, 5, 6, 7, 8},
						SeverityText: "ERROR", SeverityNumber: logspb.SeverityNumber_SEVERITY_NUMBER_ERROR,
						Body:       &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "deadline exceeded"}},
						Attributes: []*commonpb.KeyValue{fuzzTelemetryKVString("http.route", "/orders")},
					},
					{Body: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: "second"}}},
				},
			}},
		}},
	}
	rawProto, err := proto.Marshal(req)
	if err != nil {
		f.Fatal(err)
	}
	jsonBody := []byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"api"}}]},"scopeLogs":[{"scope":{"name":"json"},"logRecords":[{"timeUnixNano":"1000000000","severityText":"WARN","severityNumber":"SEVERITY_NUMBER_WARN","body":{"stringValue":"hello"}}]}]}]}`)

	type seed struct {
		body []byte
		ct   string
		enc  string
	}
	seeds := []seed{
		{rawProto, "application/x-protobuf", ""},
		{fuzzTelemetryGzip(f, rawProto), "application/x-protobuf", "gzip"},
		{jsonBody, "application/json", ""},
		{fuzzTelemetryGzip(f, jsonBody), "application/json", "gzip"},
		{jsonBody, "", ""},
		{[]byte(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"ünï✓"}}]},"scopeLogs":[{"scope":{"name":"json"},"logRecords":[{"timeUnixNano":"1000","body":{"stringValue":"日本語✓"},"attributes":[{"key":"k","value":{"intValue":"1"}}]}]}]}]}`), "application/json", ""},
		{[]byte(`{"resourceLogs":[]}`), "application/json", ""},
		{[]byte(`{"resourceLogs":[{"scopeLogs":[{"logRecords":[{"body":{"stringValue":"` + strings.Repeat("l", 1200) + `"}}]}]}]}`), "application/json", ""},
		{[]byte(`{bad`), "application/json", ""},
		{[]byte("not protobuf"), "application/x-protobuf", ""},
		{[]byte{0x00, 0xff, 0xfe}, "application/x-protobuf", ""},
		{[]byte("not gzip"), "application/x-protobuf", "gzip"},
		{[]byte{}, "", ""},
	}
	for _, s := range seeds {
		f.Add(s.body, s.ct, s.enc)
	}

	f.Fuzz(func(t *testing.T, body []byte, contentType, contentEncoding string) {
		if len(body) > 1<<19 || len(contentType) > 128 || len(contentEncoding) > 32 {
			return
		}
		rows, rejected, err := DecodeOTLPLogs(bytes.NewReader(body), contentType, contentEncoding, "proj_fuzz", "ws_fuzz")
		if err == nil && rejected < 0 {
			t.Fatalf("negative rejected count %d for %d rows", rejected, len(rows))
		}
	})
}

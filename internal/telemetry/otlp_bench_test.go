package telemetry

import (
	"bytes"
	"compress/gzip"
	"testing"

	collectortracepb "go.opentelemetry.io/proto/otlp/collector/trace/v1"
	commonpb "go.opentelemetry.io/proto/otlp/common/v1"
	resourcepb "go.opentelemetry.io/proto/otlp/resource/v1"
	tracepb "go.opentelemetry.io/proto/otlp/trace/v1"
	"google.golang.org/protobuf/proto"
)

func benchKVString(k, v string) *commonpb.KeyValue {
	return &commonpb.KeyValue{Key: k, Value: &commonpb.AnyValue{Value: &commonpb.AnyValue_StringValue{StringValue: v}}}
}

func benchTraceRequest() *collectortracepb.ExportTraceServiceRequest {
	spans := make([]*tracepb.Span, 0, 20)
	for i := 0; i < 20; i++ {
		traceID := make([]byte, 16)
		spanID := make([]byte, 8)
		traceID[0] = 1
		traceID[15] = byte(i + 1)
		spanID[7] = byte(i + 1)
		start := uint64(1_700_000_000_000_000_000 + i*1_000_000)
		spans = append(spans, &tracepb.Span{
			TraceId:           traceID,
			SpanId:            spanID,
			Name:              "GET /api/orders",
			Kind:              tracepb.Span_SPAN_KIND_SERVER,
			StartTimeUnixNano: start,
			EndTimeUnixNano:   start + 25_000_000,
			Status:            &tracepb.Status{Code: tracepb.Status_STATUS_CODE_OK},
			Attributes: []*commonpb.KeyValue{
				benchKVString("http.request.method", "GET"),
				benchKVString("http.route", "/api/orders"),
				benchKVString("service.name", "api"),
			},
		})
	}
	return &collectortracepb.ExportTraceServiceRequest{
		ResourceSpans: []*tracepb.ResourceSpans{{
			Resource: &resourcepb.Resource{Attributes: []*commonpb.KeyValue{
				benchKVString("service.name", "api"),
				benchKVString("host.name", "bench-host"),
				benchKVString("deployment.environment", "test"),
			}},
			ScopeSpans: []*tracepb.ScopeSpans{{
				Scope: &commonpb.InstrumentationScope{Name: "bench", Version: "1.0"},
				Spans: spans,
			}},
		}},
	}
}

func BenchmarkDecodeOTLPTracesGzip(b *testing.B) {
	raw, err := proto.Marshal(benchTraceRequest())
	if err != nil {
		b.Fatal(err)
	}
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(raw); err != nil {
		b.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		b.Fatal(err)
	}
	compressed := gz.Bytes()
	if rows, rejected, err := DecodeOTLPTraces(bytes.NewReader(compressed), "application/x-protobuf", "gzip", "proj_bench", "ws_bench"); err != nil || len(rows) != 20 || rejected != 0 {
		b.Fatalf("decode check rows=%d rejected=%d err=%v", len(rows), rejected, err)
	}

	b.ReportAllocs()
	b.SetBytes(int64(len(compressed)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, rejected, err := DecodeOTLPTraces(bytes.NewReader(compressed), "application/x-protobuf", "gzip", "proj_bench", "ws_bench")
		if err != nil || len(rows) != 20 || rejected != 0 {
			b.Fatalf("rows=%d rejected=%d err=%v", len(rows), rejected, err)
		}
	}
}

func BenchmarkDecodeOTLPLogsJSONGzip(b *testing.B) {
	raw := benchmarkOTLPLogJSON(25)
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	if _, err := zw.Write(raw); err != nil {
		b.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		b.Fatal(err)
	}
	compressed := gz.Bytes()
	if rows, rejected, err := DecodeOTLPLogs(bytes.NewReader(compressed), "application/json", "gzip", "proj_bench", "ws_bench"); err != nil || len(rows) != 25 || rejected != 0 {
		b.Fatalf("decode check rows=%d rejected=%d err=%v", len(rows), rejected, err)
	}
	b.ReportAllocs()
	b.SetBytes(int64(len(compressed)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		rows, rejected, err := DecodeOTLPLogs(bytes.NewReader(compressed), "application/json", "gzip", "proj_bench", "ws_bench")
		if err != nil || len(rows) != 25 || rejected != 0 {
			b.Fatalf("rows=%d rejected=%d err=%v", len(rows), rejected, err)
		}
	}
}

package events

import (
	"bytes"
	"compress/gzip"
	"testing"
	"time"
)

const benchPostHogBatch = `{
  "api_key": "cn_bench_key",
  "batch": [
    {"uuid": "0b7c4c1e-6f5e-4a51-9d0a-1f1b5a2c9e01", "event": "turn completed", "distinct_id": "install-bench",
     "properties": {"provider": "anthropic", "model": "claude-opus-5-5", "inputTokens": 18234, "outputTokens": 912,
                    "outcome": "completed", "durationMs": 48211, "$process_person_profile": false},
     "timestamp": "2026-12-20T11:59:58.120Z"},
    {"uuid": "0b7c4c1e-6f5e-4a51-9d0a-1f1b5a2c9e02", "event": "turn completed", "distinct_id": "install-bench",
     "properties": {"provider": "openai", "model": "gpt-5.5", "inputTokens": 4021, "outputTokens": 388},
     "timestamp": "2026-12-20T11:59:59Z"},
    {"uuid": "0b7c4c1e-6f5e-4a51-9d0a-1f1b5a2c9e03", "event": "$pageview", "distinct_id": "install-bench",
     "properties": {"$current_url": "https://app.example.test/settings"}, "timestamp": "2026-12-20T11:59:59.500Z"}
  ]
}`

func benchGzipBytes(b *testing.B, raw []byte) []byte {
	b.Helper()
	var buf bytes.Buffer
	zw := gzip.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		b.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		b.Fatal(err)
	}
	return buf.Bytes()
}

func BenchmarkPostHogBatch(b *testing.B) {
	raw := []byte(benchPostHogBatch)
	ts := time.Date(2026, 12, 20, 12, 0, 0, 0, time.UTC)
	b.ReportAllocs()
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		res, err := PostHog(raw, ts)
		if err != nil || len(res.Events) == 0 {
			b.Fatalf("PostHog events=%d err=%v", len(res.Events), err)
		}
	}
}

func BenchmarkDecodeGzipJSON(b *testing.B) {
	raw := []byte(benchPostHogBatch)
	gz := benchGzipBytes(b, raw)
	b.ReportAllocs()
	b.SetBytes(int64(len(gz)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		out, err := Decode(bytes.NewReader(gz), "application/json", "gzip", nil)
		if err != nil || len(out) == 0 {
			b.Fatalf("Decode len=%d err=%v", len(out), err)
		}
	}
}

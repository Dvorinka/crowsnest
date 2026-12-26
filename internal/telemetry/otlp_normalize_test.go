package telemetry

import (
	"encoding/base64"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"reflect"
	"strings"
	"testing"
)

// oldNormalizeOTLPJSONIDs is the previous unmarshal-walk-marshal implementation
// kept here as an oracle for semantic equivalence and benchmarks.
func oldNormalizeOTLPJSONIDs(raw []byte) []byte {
	var root any
	if err := json.Unmarshal(raw, &root); err != nil {
		return raw
	}
	var walk func(any)
	walk = func(v any) {
		switch node := v.(type) {
		case map[string]any:
			for key, val := range node {
				if str, ok := val.(string); ok && (key == "traceId" || key == "spanId" || key == "parentSpanId") {
					if b, err := hex.DecodeString(str); err == nil && (len(b) == 16 || len(b) == 8) {
						node[key] = base64.StdEncoding.EncodeToString(b)
					}
				} else {
					walk(val)
				}
			}
		case []any:
			for _, item := range node {
				walk(item)
			}
		}
	}
	walk(root)
	out, err := json.Marshal(root)
	if err != nil {
		return raw
	}
	return out
}

func canonicalJSON(t *testing.T, raw []byte) any {
	t.Helper()
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		t.Fatalf("invalid normalized JSON %q: %v", raw, err)
	}
	return v
}

func TestNormalizeOTLPJSONIDsMatchesOldSemantics(t *testing.T) {
	cases := []string{
		`{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708","name":"GET"}`,
		`{"parentSpanId":"0102030405060708","traceId":"not-hex","spanId":"short"}`,
		`{"traceId":"0102030405060708090a0b0c0d0e0f10","body":{"stringValue":"quoted \"value\" and traceId"}}`,
		`{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708","parentSpanId":"0102030405060708"}`,
		`{"traceId": "0102030405060708090a0b0c0d0e0f10" , "spanId" : "0102030405060708" }`,
		`{"already":"AQIDBAUGBwgJCgsMDQ4PEA==","traceId":"AQIDBAUGBwgJCgsMDQ4PEA=="}`,
		`{"traceId":"0102030405060708090a0b0c0d0e0f10","traceId":"0102030405060708"}`,
		`{"nested":[{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708"}]}`,
		`{"unterminated":"traceId`,
		`not json at all`,
	}
	for _, raw := range cases {
		got := normalizeOTLPJSONIDs([]byte(raw))
		want := oldNormalizeOTLPJSONIDs([]byte(raw))
		if !json.Valid([]byte(raw)) {
			if string(got) != raw || string(want) != raw {
				t.Errorf("invalid JSON changed for %s\ngot  %s\nwant %s", raw, got, want)
			}
			continue
		}
		if !reflect.DeepEqual(canonicalJSON(t, got), canonicalJSON(t, want)) {
			t.Errorf("normalize mismatch for %s\ngot  %s\nwant %s", raw, got, want)
		}
	}
	// Verify actual base64 conversion and key with absent parentSpanId.
	raw := []byte(`{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708","parentSpanId":}`)
	if string(normalizeOTLPJSONIDs(raw)) != string(raw) {
		t.Fatalf("invalid parentSpanId should leave payload unchanged: %s", normalizeOTLPJSONIDs(raw))
	}
	raw = []byte(`{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708"}`)
	out := string(normalizeOTLPJSONIDs(raw))
	if !strings.Contains(out, `"traceId":"AQIDBAUGBwgJCgsMDQ4PEA=="`) || !strings.Contains(out, `"spanId":"AQIDBAUGBwg="`) {
		t.Fatalf("normalized = %s", out)
	}
}

func FuzzNormalizeOTLPJSONIDsMatchesOld(f *testing.F) {
	f.Add([]byte(`{"traceId":"0102030405060708090a0b0c0d0e0f10","spanId":"0102030405060708"}`))
	f.Add([]byte(`{"traceId":"0102030405060708090a0b0c0d0e0f10","body":{"stringValue":"quoted \"value\""}}`))
	f.Fuzz(func(t *testing.T, raw []byte) {
		got := normalizeOTLPJSONIDs(raw)
		want := oldNormalizeOTLPJSONIDs(raw)
		if !json.Valid(raw) {
			if string(got) != string(raw) || string(want) != string(raw) {
				t.Fatalf("invalid JSON changed: got %q want %q raw %q", got, want, raw)
			}
			return
		}
		gv := canonicalJSON(t, got)
		wv := canonicalJSON(t, want)
		if !reflect.DeepEqual(gv, wv) {
			t.Fatalf("normalize mismatch for %q\ngot  %s\nwant %s", raw, got, want)
		}
	})
}

func benchmarkOTLPLogJSON(records int) []byte {
	now := int64(1700000000000000000)
	var b strings.Builder
	b.Grow(records * 300)
	b.WriteString(`{"resourceLogs":[{"resource":{"attributes":[{"key":"service.name","value":{"stringValue":"loadtest-api"}}]},"scopeLogs":[{"scope":{"name":"loadtest"},"logRecords":[`)
	for i := 0; i < records; i++ {
		if i > 0 {
			b.WriteByte(',')
		}
		fmt.Fprintf(&b, `{"timeUnixNano":"%d","severityNumber":9,"severityText":"INFO","body":{"stringValue":"loadtest log line seq=%d idx=%d"},"traceId":"%016x%016x","spanId":"%016x","attributes":[{"key":"seq","value":{"intValue":"%d"}}]}`,
			now+int64(i), i/25, i%25, uint64(i/25), uint64(i%25), uint64(i%25)+1, i)
	}
	b.WriteString(`]}]}]}`)
	return []byte(b.String())
}

func BenchmarkNormalizeOTLPJSONIDs1000Records(b *testing.B) {
	raw := benchmarkOTLPLogJSON(1000)
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = normalizeOTLPJSONIDs(raw)
	}
}

func BenchmarkNormalizeOTLPJSONIDs8000Records(b *testing.B) {
	raw := benchmarkOTLPLogJSON(8000)
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = normalizeOTLPJSONIDs(raw)
	}
}

func BenchmarkOldNormalizeOTLPJSONIDs1000Records(b *testing.B) {
	raw := benchmarkOTLPLogJSON(1000)
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = oldNormalizeOTLPJSONIDs(raw)
	}
}

func BenchmarkOldNormalizeOTLPJSONIDs8000Records(b *testing.B) {
	raw := benchmarkOTLPLogJSON(8000)
	b.SetBytes(int64(len(raw)))
	b.ResetTimer()
	for i := 0; i < b.N; i++ {
		_ = oldNormalizeOTLPJSONIDs(raw)
	}
}

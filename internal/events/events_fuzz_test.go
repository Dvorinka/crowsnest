package events

import (
	"bytes"
	"compress/gzip"
	"compress/zlib"
	"encoding/base64"
	"net/url"
	"strings"
	"testing"
	"time"

	"github.com/klauspost/compress/zstd"
)

var fuzzNow = time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)

const (
	fuzzLZ64Capture = "N4IghgDglg+g1gUwJ4gFwgMYDsYBcEDOuIANCAgG4JbHoAkEYA5pVAgO6kgAmURUWDLhhRuaEACMATgHt2BBFIC0ARhABfIA"
	fuzzLZ64Unicode = "N4IgFgpgNlD2IC4QHdYCcoBMQBoQB+A7Ae4GMAPzAS8REGRyAAkFPTQGnNA8qJAF8g=="
)

func fuzzGzip(t testing.TB, raw []byte) []byte {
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

func fuzzZlib(t testing.TB, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw := zlib.NewWriter(&buf)
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func fuzzZstd(t testing.TB, raw []byte) []byte {
	t.Helper()
	var buf bytes.Buffer
	zw, err := zstd.NewWriter(&buf)
	if err != nil {
		t.Fatal(err)
	}
	if _, err := zw.Write(raw); err != nil {
		t.Fatal(err)
	}
	if err := zw.Close(); err != nil {
		t.Fatal(err)
	}
	return buf.Bytes()
}

func FuzzDecode(f *testing.F) {
	valid := []byte(`{"api_key":"cn_fuzz","batch":[{"event":"turn completed","distinct_id":"d-1","properties":{"model":"claude","tokens":12},"timestamp":"2026-12-25T11:59:59Z"}]}`)
	lzJSON := []byte(`{"api_key":"cn_test","event":"$pageview","distinct_id":"browser-1"}`)
	form := "data=" + url.QueryEscape(base64.StdEncoding.EncodeToString([]byte(`{"event":"b"}`)))
	type seed struct {
		body        []byte
		contentType string
		contentEnc  string
		query       string
	}
	seeds := []seed{
		{valid, "application/json", "", ""},
		{fuzzGzip(f, valid), "application/json", "gzip", ""},
		{fuzzZlib(f, valid), "application/json", "deflate", ""},
		{fuzzZstd(f, valid), "application/json", "zstd", ""},
		{[]byte(form), "application/x-www-form-urlencoded", "", ""},
		{[]byte(base64.StdEncoding.EncodeToString(valid)), "text/plain", "", "compression=base64"},
		{[]byte(fuzzLZ64Capture), "text/plain", "", "compression=lz64"},
		{[]byte(fuzzLZ64Unicode), "text/plain", "", "compression=lz64"},
		{[]byte(base64.StdEncoding.EncodeToString(lzJSON)), "text/plain", "", "compression=lz64"},
		{[]byte("not compressed"), "application/json", "gzip", ""},
		{[]byte("data=%ZZ"), "application/x-www-form-urlencoded", "", ""},
		{[]byte("{\"event\":\"ünïcødé\"}"), "application/json", "", "compression=identity"},
		{[]byte{0x00, 0xff, 0x00}, "application/json", "", ""},
		{[]byte{}, "application/json", "", ""},
		{bytes.Repeat([]byte("a"), 1<<20+1), "application/json", "", ""},
	}
	for _, s := range seeds {
		f.Add(s.body, s.contentType, s.contentEnc, s.query)
	}

	f.Fuzz(func(t *testing.T, body []byte, contentType, contentEncoding, query string) {
		if len(body) > 1<<20 || len(contentType) > 128 || len(contentEncoding) > 64 || len(query) > 1024 {
			return
		}
		q, _ := url.ParseQuery(query)
		got, err := Decode(bytes.NewReader(body), contentType, contentEncoding, q)
		if err == nil && len(got) > MaxBody {
			t.Fatalf("decoded body over MaxBody: %d", len(got))
		}
	})
}

func FuzzPostHog(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"api_key":"cn_test_key","batch":[{"uuid":"0b7c4c1e-6f5e-4a51-9d0a-1f1b5a2c9e01","event":"turn completed","distinct_id":"install-hash","properties":{"provider":"anthropic","inputTokens":18234},"timestamp":"2026-12-25T11:59:58Z"}]}`),
		[]byte(`[{"event":"$pageview","properties":{"token":"cn_browser","distinct_id":"d-1","$current_url":"https://shop.example/cart"}}]`),
		[]byte(`{"created_at":"2026-12-25T11:59:59Z","batch":[{"event":"turn completed","uuid":"v1-ok","distinct_id":"install-1","timestamp":"2026-12-25T11:59:58Z","session_id":"s-1","options":{"process_person_profile":false},"properties":{"provider":"anthropic"}},{"event":"","uuid":"v1-bad","options":{},"properties":{}}]}`),
		[]byte(`{"api_key":"cn_x","event":"signup","distinct_id":42,"properties":{"plan":"pro\u00e9"}}`),
		[]byte(`{"event":"x","properties":{"deep":{"nested":[1,2,{"a":null}]}}}`),
		[]byte(`{"api_key":"k","batch":[{"event":""},{"event":"ok"},{"event":"later","timestamp":"yesterday"}]}`),
		[]byte("{\"event\":\"zero\u0000byte\",\"properties\":{\"k\":\"v\u0000\"}}"),
		[]byte(`not json`),
		[]byte(`{`),
		[]byte(""),
		[]byte{0x00, 0xff, 0xfe},
		[]byte("{\"event\":\"" + strings.Repeat("a", 300) + "\"}"),
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<20 {
			return
		}
		_, _ = PostHog(raw, fuzzNow)
		_, _, _ = PostHogV1(raw, fuzzNow)
	})
}

func FuzzSegment(f *testing.F) {
	type seed struct {
		raw      []byte
		typeHint string
	}
	seeds := []seed{
		{[]byte(`{"writeKey":"cn_seg","batch":[{"type":"track","event":"Order Completed","userId":"u-7","messageId":"m-1","properties":{"revenue":42.5},"context":{"library":{"name":"analytics-node"}}},{"type":"page","name":"Pricing","anonymousId":"a-1","messageId":"m-2"},{"type":"identify","userId":"u-7","traits":{"plan":"team"}},{"type":"teleport"}]}`), ""},
		{[]byte(`{"event":"Clicked","userId":"u"}`), "track"},
		{[]byte(`{"name":"Screen","anonymousId":"a"}`), "screen"},
		{[]byte(`{"type":"alias","userId":"u","traits":{"x":"y"}}`), "alias"},
		{[]byte(`{"type":"identify","traits":{"plan":"t\u00e9am"}}`), ""},
		{[]byte(`{"batch":[]}`), ""},
		{[]byte(`not json`), "track"},
		{[]byte{0x00, 0xff}, "page"},
		{[]byte(""), ""},
		{[]byte(`{"event":"` + strings.Repeat("x", 300) + `"}`), strings.Repeat("t", 100)},
	}
	for _, s := range seeds {
		f.Add(s.raw, s.typeHint)
	}

	f.Fuzz(func(t *testing.T, raw []byte, typeHint string) {
		if len(raw) > 1<<20 || len(typeHint) > 64 {
			return
		}
		_, _ = Segment(raw, typeHint, fuzzNow)
	})
}

func FuzzNative(f *testing.F) {
	seeds := [][]byte{
		[]byte(`{"events":[{"id":"e1","name":"llm.call","properties":{"tokens":120,"provider":"google"}}]}`),
		[]byte(`{"name":"x","time":"2027-06-01T00:00:00Z"}`),
		[]byte(`{"events":[{"id":"bad\u0000","name":"x"},{"name":"x","distinctId":"` + strings.Repeat("a", MaxIDLen-1) + `\u00e9"}]}`),
		[]byte(`{"events":[{"id":"e2","name":"unicode","distinctId":"üser","properties":{"emotion":"✓ 日本語"}}]}`),
		[]byte(`{"name":"` + strings.Repeat("n", 300) + `"}`),
		[]byte(`{"events":[` + strings.Repeat(`{"name":"x"},`, MaxBatch) + `{"name":"x"}]}`),
		[]byte(`{"name":"x","properties":{"blob":"` + strings.Repeat("a", MaxEventBytes) + `"}}`),
		[]byte(`{"events":[]}`),
		[]byte(`not json`),
		[]byte(""),
		[]byte{0x00, 0xff},
	}
	for _, raw := range seeds {
		f.Add(raw)
	}

	f.Fuzz(func(t *testing.T, raw []byte) {
		if len(raw) > 1<<20 {
			return
		}
		_, _ = Native(raw, fuzzNow)
	})
}

func FuzzDecompressLZ64(f *testing.F) {
	seeds := []string{
		fuzzLZ64Capture,
		fuzzLZ64Unicode,
		"NobwRApgbhB2AuYBcYAkAHAhgc2gSwgHcwAaMdAJwHt0IL4CBnZceKgazmTAGNYB9AEbVCjOqTAATPIwawe8fnkndJAWgCME1DwCuFCnEX6ANtwAW8eOkZIA9HcbmaAOggAPTAFt0JiHZ5MejAAXxCAXSA==",
		base64.StdEncoding.EncodeToString([]byte(`{"event":"fallback"}`)),
		"",
		"A",
		"N4IgFg",
		"not base64!",
		"AAAA\x00unicode✓",
		strings.Repeat("A", 4096),
		strings.Repeat("=", 256),
	}
	for _, s := range seeds {
		f.Add(s)
	}

	f.Fuzz(func(t *testing.T, input string) {
		if len(input) > 1<<16 {
			return
		}
		out, err := decompressLZ64(input, MaxBody)
		if err == nil && len(out) > MaxBody {
			t.Fatalf("decompressed output over MaxBody: %d", len(out))
		}
		_, _ = decompressLZ64(input, 64)
	})
}

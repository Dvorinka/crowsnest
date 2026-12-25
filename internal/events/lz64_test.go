package events

import (
	"bytes"
	"compress/gzip"
	"encoding/base64"
	"errors"
	"net/url"
	"strings"
	"testing"
)

// Fixtures produced by lz-string 1.4.4 compressToBase64 in Node.
const (
	lz64CaptureJSON = `{"api_key":"cn_test","event":"$pageview","distinct_id":"browser-1"}`
	lz64Capture     = "N4IghgDglg+g1gUwJ4gFwgMYDsYBcEDOuIANCAgG4JbHoAkEYA5pVAgO6kgAmURUWDLhhRuaEACMATgHt2BBFIC0ARhABfIA"
	lz64ArrayJSON   = `[{"event":"$pageview","properties":{"token":"cn_browser","distinct_id":"d-1","$current_url":"https://shop.example/cart"}}]`
	lz64Array       = "NobwRApgbhB2AuYBcYAkAHAhgc2gSwgHcwAaMdAJwHt0IL4CBnZceKgazmTAGNYB9AEbVCjOqTAATPIwawe8fnkndJAWgCME1DwCuFCnEX6ANtwAW8eOkZIA9HcbmaAOggAPTAFt0JiHZ5MejAAXxCAXSA=="
	lz64UnicodeJSON = `{"hello":"world","ünïcødé":"✓ 日本語"}`
	lz64Unicode     = "N4IgFgpgNlD2IC4QHdYCcoBMQBoQB+A7Ae4GMAPzAS8REGRyAAkFPTQGnNA8qJAF8g=="
)

func TestDecompressLZ64Fixtures(t *testing.T) {
	for _, tc := range []struct{ in, want string }{
		{lz64Capture, lz64CaptureJSON},
		{lz64Array, lz64ArrayJSON},
		{lz64Unicode, lz64UnicodeJSON},
	} {
		out, err := decompressLZ64(tc.in, MaxBody)
		if err != nil {
			t.Fatalf("decompress %q: %v", tc.in, err)
		}
		if string(out) != tc.want {
			t.Fatalf("decompress = %q, want %q", out, tc.want)
		}
	}
}

func TestDecompressLZ64RejectsMalformedAndOversize(t *testing.T) {
	for _, in := range []string{"", "not base64!", "N4IgFg", "A"} {
		if _, err := decompressLZ64(in, MaxBody); err == nil {
			t.Fatalf("expected malformed lz64 error for %q", in)
		}
	}
	if _, err := decompressLZ64(lz64Unicode, 4); !errors.Is(err, ErrTooLarge) {
		t.Fatalf("oversize err = %v, want ErrTooLarge", err)
	}
}

func TestDecodeLZ64CapturePayloads(t *testing.T) {
	raw, err := Decode(strings.NewReader(lz64Capture), "text/plain", "", url.Values{"compression": {"lz64"}})
	if err != nil {
		t.Fatal(err)
	}
	res, err := PostHog(raw, now)
	if err != nil || len(res.Events) != 1 || res.Key != "cn_test" || res.Events[0].Name != "$pageview" || res.Events[0].DistinctID != "browser-1" {
		t.Fatalf("posthog lz64: %+v err %v", res, err)
	}

	// Plain base64 JSON sent with compression=lz64 still decodes.
	b64 := base64.StdEncoding.EncodeToString([]byte(lz64CaptureJSON))
	raw, err = Decode(strings.NewReader(b64), "text/plain", "", url.Values{"compression": {"lz64"}})
	if err != nil || string(raw) != lz64CaptureJSON {
		t.Fatalf("base64 lz64 fallback = %q, %v", raw, err)
	}

	// Malformed lz64 and plain garbage are refused, base64 of non-JSON too.
	for _, bad := range []string{"", "!!!!", base64.StdEncoding.EncodeToString([]byte("not json"))} {
		if _, err := Decode(strings.NewReader(bad), "text/plain", "", url.Values{"compression": {"lz64"}}); !errors.Is(err, ErrFormat) {
			t.Fatalf("Decode(%q) err = %v, want ErrFormat", bad, err)
		}
	}

	// gzip body with lz64 query still uses Content-Encoding first, as before.
	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = zw.Write([]byte(lz64CaptureJSON))
	_ = zw.Close()
	raw, err = Decode(&gz, "text/plain", "gzip", nil)
	if err != nil || string(raw) != lz64CaptureJSON {
		t.Fatalf("gzip regression = %q, %v", raw, err)
	}
}

package api

import (
	"bytes"
	"compress/gzip"
	"fmt"
	"net/http"
	"strings"
	"testing"
)

// lz-string compressToBase64 of [{"event":"root.lz64","uuid":"root-3","distinct_id":"d3","properties":{"source":"browser"}}].
const rootLZ64Body = "NobwRApgbhB2AuYBcYBOB7d8B0AbAXgGwAsYANGAK6UCWAJsmpvALQDM5YdNAzvDbADG8APr1GdDhQAOGaRFT8IPZOB7pKqQREYAjDAHceCsAF9TAXSA"

func TestPageviewScriptIsCookieLessAndTargetsRootCapture(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{"/script.js", "/p.js", "/script.js?key=cn_demo"} {
		w, _ := ts.do(http.MethodGet, path, "", nil, nil)
		if w.Code != http.StatusOK {
			t.Fatalf("%s status %d", path, w.Code)
		}
		if ct := w.Header().Get("Content-Type"); !strings.HasPrefix(ct, "application/javascript") {
			t.Fatalf("%s content type %q", path, ct)
		}
		if len(w.Result().Cookies()) != 0 {
			t.Fatalf("%s must not set cookies", path)
		}
		body := w.Body.String()
		for _, banned := range []string{"document.cookie", "localStorage", "sessionStorage", "Set-Cookie"} {
			if strings.Contains(body, banned) {
				t.Fatalf("%s body contains %q", path, banned)
			}
		}
		for _, want := range []string{`"/e/"`, "data-key", "searchParams.get(\"key\")", "sendBeacon", "$pageview", "$web_vitals", "PerformanceObserver", "pagehide", "getRandomValues"} {
			if !strings.Contains(body, want) {
				t.Fatalf("%s body missing %q", path, want)
			}
		}
	}
}

func TestPostHogDecidePrivacyDefaults(t *testing.T) {
	ts := newTestServer(t)
	for _, path := range []string{"/decide", "/decide/", "/flags", "/flags/", "/ingest/posthog/decide", "/ingest/posthog/flags/"} {
		for _, method := range []string{http.MethodGet, http.MethodPost} {
			w, body := ts.do(method, path, "", nil, nil)
			if w.Code != http.StatusOK {
				t.Fatalf("%s %s status %d %s", method, path, w.Code, w.Body.String())
			}
			if body["sessionRecording"] != true || body["autocapture_opt_out"] != true {
				t.Fatalf("%s %s decision %#v", method, path, body)
			}
			cfg, ok := body["sessionRecordingConfig"].(map[string]any)
			if !ok || cfg["maskAllInputs"] != true || cfg["maskTextSelector"] != "*" || cfg["blockSelector"] != "[data-sensitive]" {
				t.Fatalf("%s %s recording config %#v", method, path, body["sessionRecordingConfig"])
			}
			compression, _ := body["supportedCompression"].([]any)
			joined := fmt.Sprint(compression)
			for _, enc := range []string{"gzip", "gzip-js", "lz64"} {
				if !strings.Contains(joined, enc) {
					t.Fatalf("%s %s supportedCompression %v missing %s", method, path, compression, enc)
				}
			}
		}
	}
}

func TestRootCaptureRoutesJSONGzipLZ64AndCORS(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	writer := createScopedKey(t, ts, cookies, "root-capture", "events:write")

	w, body := ts.do(http.MethodPost, "/capture", fmt.Sprintf(`{"api_key":%q,"event":"root.capture","uuid":"root-1","distinct_id":"d1","properties":{"plan":"pro"}}`, writer), nil, nil)
	if w.Code != http.StatusOK || body["accepted"] != float64(1) || body["status"] != float64(1) {
		t.Fatalf("root capture: %d %s", w.Code, w.Body.String())
	}

	var gz bytes.Buffer
	zw := gzip.NewWriter(&gz)
	_, _ = fmt.Fprintf(zw, `[{"event":"root.batch","uuid":"root-2","distinct_id":"d2","properties":{"token":%q,"source":"gzip"}}]`, writer)
	_ = zw.Close()
	w, body = ts.do(http.MethodPost, "/batch/?compression=gzip-js", gz.String(), map[string]string{"Content-Type": "text/plain"}, nil)
	if w.Code != http.StatusOK || body["accepted"] != float64(1) {
		t.Fatalf("root batch gzip: %d %s", w.Code, w.Body.String())
	}

	w, body = ts.do(http.MethodPost, "/e/?compression=lz64", rootLZ64Body, map[string]string{
		"Content-Type": "text/plain", "Authorization": "Bearer " + writer,
	}, nil)
	if w.Code != http.StatusOK || body["accepted"] != float64(1) {
		t.Fatalf("root e lz64: %d %s", w.Code, w.Body.String())
	}

	for _, path := range []string{"/track", "/engage", "/capture/", "/e/"} {
		payload := fmt.Sprintf(`{"api_key":%q,"event":"root.capture","distinct_id":"d4","properties":{"path":%q}}`, writer, path)
		if w, _ := ts.do(http.MethodPost, path, payload, nil, nil); w.Code != http.StatusOK {
			t.Fatalf("root route %s: %d %s", path, w.Code, w.Body.String())
		}
	}

	w, _ = ts.do(http.MethodOptions, "/e/", "", map[string]string{
		"Origin": "https://shop.example", "Access-Control-Request-Method": "POST",
	}, nil)
	if w.Code != http.StatusNoContent || w.Header().Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("root preflight: %d %v", w.Code, w.Header())
	}

	for _, name := range []string{"root.capture", "root.batch", "root.lz64"} {
		var count int
		if err := pool.QueryRow(t.Context(), `SELECT count(*) FROM app_events WHERE project_id = 'proj_default' AND name = $1`, name).Scan(&count); err != nil {
			t.Fatal(err)
		}
		if count == 0 {
			t.Fatalf("root capture stored 0 %s events", name)
		}
	}
}

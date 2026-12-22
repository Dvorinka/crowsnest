package api

import (
	"bytes"
	"compress/gzip"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"reflect"
	"testing"
	"testing/fstest"
	"time"
)

func TestSecurityHeadersAndGzipMiddleware(t *testing.T) {
	files := fstest.MapFS{
		"index.html":    {Data: []byte("<html><body>crowsnest shell content for gzip check</body></html>")},
		"favicon.svg":   {Data: []byte(`<svg xmlns="http://www.w3.org/2000/svg"><rect width="10" height="10"/></svg>`)},
		"assets/app.js": {Data: []byte("console.log('crowsnest dashboard bundle payload');")},
		"img/logo.png":  {Data: []byte{0x89, 0x50, 0x4e, 0x47, 0x0d, 0x0a, 0x1a, 0x0a}},
	}
	ts := httptest.NewServer(New(Deps{WebFS: files}))
	defer ts.Close()

	// Disable automatic Transport gzip so we inspect Content-Encoding directly.
	client := &http.Client{Transport: &http.Transport{DisableCompression: true}}

	// 1. Gzip compresses embedded JS asset and HTML shell, and sets security headers.
	for _, path := range []string{"/assets/app.js", "/domains/example.com", "/healthz"} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+path, nil)
		req.Header.Set("Accept-Encoding", "gzip")
		if path == "/domains/example.com" {
			req.Header.Set("Accept", "text/html")
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatalf("%s: %v", path, err)
		}
		raw, _ := io.ReadAll(resp.Body)
		resp.Body.Close()

		if resp.Header.Get("X-Content-Type-Options") != "nosniff" {
			t.Errorf("%s: missing X-Content-Type-Options: nosniff", path)
		}
		if resp.Header.Get("Referrer-Policy") != "strict-origin-when-cross-origin" {
			t.Errorf("%s: missing Referrer-Policy", path)
		}
		if resp.Header.Get("X-Frame-Options") != "DENY" {
			t.Errorf("%s: missing X-Frame-Options: DENY", path)
		}
		if resp.Header.Get("Content-Encoding") != "gzip" {
			t.Fatalf("%s: got Content-Encoding %q, want gzip (ct=%q)", path, resp.Header.Get("Content-Encoding"), resp.Header.Get("Content-Type"))
		}
		zr, err := gzip.NewReader(bytes.NewReader(raw))
		if err != nil {
			t.Fatalf("%s: invalid gzip payload: %v", path, err)
		}
		plain, err := io.ReadAll(zr)
		_ = zr.Close()
		if err != nil || len(plain) == 0 {
			t.Fatalf("%s: decompress failed: %v (len=%d)", path, err, len(plain))
		}
	}

	// 2. Without Accept-Encoding: gzip (or q=0), response stays uncompressed.
	for _, enc := range []string{"", "gzip;q=0"} {
		req, _ := http.NewRequest(http.MethodGet, ts.URL+"/healthz", nil)
		if enc != "" {
			req.Header.Set("Accept-Encoding", enc)
		}
		resp, err := client.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		body, _ := io.ReadAll(resp.Body)
		resp.Body.Close()
		if resp.Header.Get("Content-Encoding") != "" {
			t.Errorf("enc=%q: expected uncompressed, got %q", enc, resp.Header.Get("Content-Encoding"))
		}
		if !contains(string(body), `"ok"`) {
			t.Errorf("enc=%q: unexpected body %q", enc, string(body))
		}
	}

	// 3. HEAD and binary PNG stay uncompressed.
	reqHead, _ := http.NewRequest(http.MethodHead, ts.URL+"/assets/app.js", nil)
	reqHead.Header.Set("Accept-Encoding", "gzip")
	respHead, err := client.Do(reqHead)
	if err != nil {
		t.Fatal(err)
	}
	respHead.Body.Close()
	if respHead.Header.Get("Content-Encoding") != "" {
		t.Errorf("HEAD: expected uncompressed, got %q", respHead.Header.Get("Content-Encoding"))
	}

	reqPNG, _ := http.NewRequest(http.MethodGet, ts.URL+"/img/logo.png", nil)
	reqPNG.Header.Set("Accept-Encoding", "gzip")
	respPNG, err := client.Do(reqPNG)
	if err != nil {
		t.Fatal(err)
	}
	respPNG.Body.Close()
	if respPNG.Header.Get("Content-Encoding") != "" {
		t.Errorf("PNG: expected uncompressed, got %q", respPNG.Header.Get("Content-Encoding"))
	}
}

func TestBatchedListMatchesSingleAndStaysScoped(t *testing.T) {
	pool, _, ts, cookies := newTenancyIsolationServer(t)
	ctx := t.Context()

	// Seed snapshots, subdomains, check results, and rollups for both projects.
	t1 := time.Now().Add(-10 * time.Minute)
	t2 := time.Now().Add(-5 * time.Minute)
	today := time.Now().UTC().Format("2006-01-02")
	stmts := []struct {
		sql  string
		args []any
	}{
		{`INSERT INTO domain_snapshots (domain_id, section, state, data, hash, project_id) VALUES
			('dom_a', 'dns', 'confirmed', '{"records":[{"type":"A","name":"@","value":"1.1.1.1"}]}'::jsonb, 'h1', 'proj_default'),
			('dom_a', 'tls', 'error', '{}'::jsonb, 'h2', 'proj_default'),
			('dom_b', 'dns', 'confirmed', '{"records":[{"type":"A","name":"@","value":"2.2.2.2"}]}'::jsonb, 'h3', 'proj_b')`, nil},
		{`INSERT INTO subdomains (id, domain_id, subdomain, source, ip, project_id) VALUES
			('sub_a', 'dom_a', 'www.a.example', 'dns', '1.1.1.1', 'proj_default'),
			('sub_b', 'dom_b', 'secret.b.example', 'dns', '2.2.2.2', 'proj_b')`, nil},
		{`UPDATE monitors SET domain_id = 'dom_a' WHERE id = 'mon_a'`, nil},
		{`UPDATE monitors SET domain_id = 'dom_b' WHERE id = 'mon_b'`, nil},
		{`INSERT INTO check_results (monitor_id, status, latency_ms, details, project_id, created_at) VALUES
			('mon_a', 'up', 120, '{}'::jsonb, 'proj_default', $1),
			('mon_a', 'degraded', 450, '{}'::jsonb, 'proj_default', $2),
			('mon_b', 'down', 999, '{}'::jsonb, 'proj_b', $2)`, []any{t1, t2}},
		{`INSERT INTO check_rollups (monitor_id, day, total, up, degraded, down, latency_sum, latency_n, avg_ms, min_ms, max_ms, project_id) VALUES
			('mon_a', $1::date, 2, 1, 1, 0, 570, 2, 285, 120, 450, 'proj_default'),
			('mon_b', $1::date, 1, 0, 0, 1, 999, 1, 999, 999, 999, 'proj_b')`, []any{today}},
	}
	for _, st := range stmts {
		if _, err := pool.Exec(ctx, st.sql, st.args...); err != nil {
			t.Fatal(err)
		}
	}

	// Compare batched /domains against single /domains/a.example.
	wList, listBody := ts.do(http.MethodGet, "/api/v1/domains", "", tenancyProjectHeader("proj_default"), cookies)
	if wList.Code != http.StatusOK {
		t.Fatalf("GET /domains: %d %s", wList.Code, wList.Body.String())
	}
	wOne, oneBody := ts.do(http.MethodGet, "/api/v1/domains/a.example", "", tenancyProjectHeader("proj_default"), cookies)
	if wOne.Code != http.StatusOK {
		t.Fatalf("GET /domains/a.example: %d %s", wOne.Code, wOne.Body.String())
	}
	listedDomains := listBody["domains"].([]any)
	if len(listedDomains) != 1 {
		t.Fatalf("expected 1 domain in proj_default, got %d", len(listedDomains))
	}
	gotDom := listedDomains[0].(map[string]any)
	for _, k := range []string{"health", "providers", "snapshots", "subdomains", "expiry", "certExpiry"} {
		if !reflect.DeepEqual(gotDom[k], oneBody[k]) {
			a, _ := json.Marshal(gotDom[k])
			b, _ := json.Marshal(oneBody[k])
			t.Errorf("domain field %s mismatch: list=%s single=%s", k, a, b)
		}
	}

	// Ensure proj_b subdomain/domain never leaked.
	if contains(wList.Body.String(), "secret.b.example") || contains(wList.Body.String(), "b.example") {
		t.Fatalf("cross-project domain leak in listDomains: %s", wList.Body.String())
	}

	// Compare batched /monitors against single /monitors/mon_a.
	wMList, mListBody := ts.do(http.MethodGet, "/api/v1/monitors", "", tenancyProjectHeader("proj_default"), cookies)
	if wMList.Code != http.StatusOK {
		t.Fatalf("GET /monitors: %d %s", wMList.Code, wMList.Body.String())
	}
	wMOne, mOneBody := ts.do(http.MethodGet, "/api/v1/monitors/mon_a", "", tenancyProjectHeader("proj_default"), cookies)
	if wMOne.Code != http.StatusOK {
		t.Fatalf("GET /monitors/mon_a: %d %s", wMOne.Code, wMOne.Body.String())
	}
	listedMonitors := mListBody["monitors"].([]any)
	if len(listedMonitors) != 1 {
		t.Fatalf("expected 1 monitor in proj_default, got %d", len(listedMonitors))
	}
	gotMon := listedMonitors[0].(map[string]any)
	wantMon := mOneBody["monitor"].(map[string]any)
	for _, k := range []string{"domainName", "uptime", "recent", "history", "latency", "avgMs"} {
		if !reflect.DeepEqual(gotMon[k], wantMon[k]) {
			a, _ := json.Marshal(gotMon[k])
			b, _ := json.Marshal(wantMon[k])
			t.Errorf("monitor field %s mismatch: list=%s single=%s", k, a, b)
		}
	}
	if contains(wMList.Body.String(), "mon_b") || contains(wMList.Body.String(), "b.example") {
		t.Fatalf("cross-project monitor leak in listMonitors: %s", wMList.Body.String())
	}
}

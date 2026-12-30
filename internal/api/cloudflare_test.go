package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/cloudflare"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type fakeCFAPI struct {
	mu    sync.Mutex
	zones []cloudflare.Zone
	calls []string
}

func (f *fakeCFAPI) handler(t *testing.T) http.HandlerFunc {
	t.Helper()
	return func(w http.ResponseWriter, r *http.Request) {
		f.mu.Lock()
		f.calls = append(f.calls, r.Method+" "+r.URL.Path)
		zones := append([]cloudflare.Zone(nil), f.zones...)
		f.mu.Unlock()
		if r.Header.Get("Authorization") != "Bearer cf-secret-token-123456" {
			w.Header().Set("Content-Type", "application/json")
			_ = json.NewEncoder(w).Encode(map[string]any{
				"success": false, "errors": []map[string]any{{"code": 1000, "message": "invalid token"}},
			})
			return
		}
		w.Header().Set("Content-Type", "application/json")
		switch {
		case r.Method == http.MethodGet && r.URL.Path == "/zones":
			_ = json.NewEncoder(w).Encode(map[string]any{"success": true, "result": zones})
		default:
			http.NotFound(w, r)
		}
	}
}

func TestCloudflareConnectionZonesImportAndIdempotency(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ctx := context.Background()
	fake := &fakeCFAPI{zones: []cloudflare.Zone{
		{ID: "z1", Name: "example.com", Status: "active", NameServers: []string{"ns1.example.net"}},
		{ID: "z2", Name: "shop.example.com", Status: "pending"},
		{ID: "z3", Name: "other.example.net", Status: "active"},
	}}
	srv := httptest.NewServer(fake.handler(t))
	defer srv.Close()
	secret := "0123456789abcdef0123456789abcdef"
	ts.engine = New(Deps{
		DB: pool, Store: st, Queue: jobs.NewQueue(pool), SecretKey: secret, AllowPrivate: true,
		Log: slog.New(slog.NewTextHandler(io.Discard, nil)),
	})
	write := hostsMutationHeaders(cookies, "proj_default")
	read := tenancyProjectHeader("proj_default")

	// Store the token; response reports only a hint and never the token.
	w, body := ts.do(http.MethodPut, "/api/v1/cloudflare/connection",
		`{"token":"cf-secret-token-123456","apiBase":"`+srv.URL+`"}`, write, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("PUT connection = %d body=%s", w.Code, w.Body.String())
	}
	if body["configured"] != true || !strings.Contains(w.Body.String(), "3456") || strings.Contains(w.Body.String(), "cf-secret-token-123456") {
		t.Fatalf("PUT response = %s", w.Body.String())
	}
	var cipher []byte
	if err := pool.QueryRow(ctx, `SELECT token_cipher FROM cloudflare_credentials WHERE project_id = 'proj_default'`).Scan(&cipher); err != nil {
		t.Fatal(err)
	}
	if len(cipher) == 0 || bytes.Contains(cipher, []byte("cf-secret-token-123456")) {
		t.Fatalf("token stored unencrypted: %x", cipher)
	}
	gw, gbody := ts.do(http.MethodGet, "/api/v1/cloudflare/connection", "", read, cookies)
	if gw.Code != http.StatusOK || gbody["configured"] != true || gbody["hint"] == "" {
		t.Fatalf("GET connection = %d %s", gw.Code, gw.Body.String())
	}
	if strings.Contains(gw.Body.String(), "cf-secret-token-123456") {
		t.Fatalf("GET connection leaked token: %s", gw.Body.String())
	}

	// List zones from the stored token.
	zw, zbody := ts.do(http.MethodGet, "/api/v1/cloudflare/zones", "", read, cookies)
	if zw.Code != http.StatusOK {
		t.Fatalf("GET zones = %d body=%s", zw.Code, zw.Body.String())
	}
	zones, _ := zbody["zones"].([]any)
	if len(zones) != 3 {
		t.Fatalf("zones = %s", zw.Body.String())
	}
	for _, item := range zones {
		if item.(map[string]any)["imported"] != false {
			t.Fatalf("zone unexpectedly imported: %#v", item)
		}
	}

	// Import selected zones: creates two tracked domains and skips duplicates on repeat.
	iw, ibody := ts.do(http.MethodPost, "/api/v1/cloudflare/import", `{"zoneIds":["z1","z2","missing-zone"]}`, write, cookies)
	if iw.Code != http.StatusOK {
		t.Fatalf("import = %d body=%s", iw.Code, iw.Body.String())
	}
	imported, _ := ibody["imported"].([]any)
	skipped, _ := ibody["skipped"].([]any)
	if len(imported) != 2 || len(skipped) != 1 {
		t.Fatalf("import body = %s", iw.Body.String())
	}
	if strings.Contains(iw.Body.String(), "cf-secret-token-123456") {
		t.Fatalf("import response leaked token: %s", iw.Body.String())
	}
	for _, item := range imported {
		if item.(map[string]any)["created"] != true {
			t.Fatalf("first import created=false: %#v", item)
		}
	}
	var domainCount, zoneCount int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM domains WHERE project_id='proj_default' AND source='cloudflare'`).Scan(&domainCount); err != nil {
		t.Fatal(err)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM cloudflare_zones WHERE project_id='proj_default' AND tracked`).Scan(&zoneCount); err != nil {
		t.Fatal(err)
	}
	if domainCount != 2 || zoneCount != 2 {
		t.Fatalf("domains=%d zones=%d, want 2/2", domainCount, zoneCount)
	}
	// Repeat is idempotent.
	iw2, ibody2 := ts.do(http.MethodPost, "/api/v1/cloudflare/import", `{"zoneIds":["z1","z2"]}`, write, cookies)
	if iw2.Code != http.StatusOK {
		t.Fatalf("repeat import = %d body=%s", iw2.Code, iw2.Body.String())
	}
	imported2, _ := ibody2["imported"].([]any)
	if len(imported2) != 2 {
		t.Fatalf("repeat import = %s", iw2.Body.String())
	}
	for _, item := range imported2 {
		if item.(map[string]any)["created"] != false {
			t.Fatalf("repeat import created=true: %#v", item)
		}
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM domains WHERE project_id='proj_default' AND source='cloudflare'`).Scan(&domainCount); err != nil {
		t.Fatal(err)
	}
	if domainCount != 2 {
		t.Fatalf("domains after repeat = %d, want 2", domainCount)
	}
	// Listed zones now show imported and linked domain IDs.
	zw2, zbody2 := ts.do(http.MethodGet, "/api/v1/cloudflare/zones", "", read, cookies)
	if zw2.Code != http.StatusOK {
		t.Fatalf("GET zones after import = %d", zw2.Code)
	}
	for _, item := range zbody2["zones"].([]any) {
		m := item.(map[string]any)
		if (m["id"] == "z1" || m["id"] == "z2") && (m["imported"] != true || m["domainId"] == "") {
			t.Fatalf("zone after import = %#v", m)
		}
	}
	// Other project has no Cloudflare connection.
	ow, obody := ts.do(http.MethodGet, "/api/v1/cloudflare/connection", "", tenancyProjectHeader("proj_b"), cookies)
	if ow.Code != http.StatusOK || obody["configured"] != false {
		t.Fatalf("proj_b connection = %d %s", ow.Code, ow.Body.String())
	}
	// Delete removes token and zone registry, keeps domains.
	dw, _ := ts.do(http.MethodDelete, "/api/v1/cloudflare/connection", "", write, cookies)
	if dw.Code != http.StatusOK {
		t.Fatalf("DELETE connection = %d body=%s", dw.Code, dw.Body.String())
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM cloudflare_credentials WHERE project_id='proj_default'`).Scan(&zoneCount); err != nil {
		t.Fatal(err)
	}
	if zoneCount != 0 {
		t.Fatalf("credential rows after delete = %d", zoneCount)
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM domains WHERE project_id='proj_default' AND source='cloudflare'`).Scan(&domainCount); err != nil {
		t.Fatal(err)
	}
	if domainCount != 2 {
		t.Fatalf("domains after disconnect = %d, want 2", domainCount)
	}
	_ = store.DefaultProjectID
}

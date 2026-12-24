package api

import (
	"bytes"
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/ingest/sentry"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func newSentryTestServer(t *testing.T, rateLimit int) (*httptest.Server, *store.Store, string, string) {
	t.Helper()
	resetSentrySpoolsForTest()
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'issues'`); err != nil {
		t.Fatal(err)
	}
	key, err := st.CreateErrorKey(ctx, "test-public-key", rateLimit)
	if err != nil {
		t.Fatal(err)
	}
	dir := t.TempDir()
	engine := New(Deps{DB: pool, Store: st, DataDir: dir, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})
	srv := httptest.NewServer(engine)
	t.Cleanup(func() {
		srv.Close()
		resetSentrySpoolsForTest()
	})
	return srv, st, key.PublicKey, dir
}

func postSentry(t *testing.T, srv *httptest.Server, path, body string, headers map[string]string) (*http.Response, []byte) {
	t.Helper()
	req, err := http.NewRequest(http.MethodPost, srv.URL+path, strings.NewReader(body))
	if err != nil {
		t.Fatal(err)
	}
	for k, v := range headers {
		req.Header.Set(k, v)
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	defer resp.Body.Close()
	raw, _ := io.ReadAll(resp.Body)
	return resp, raw
}

func TestSentryEnvelopeAcceptsScrubsAndCountsDrops(t *testing.T) {
	srv, st, _, dir := newSentryTestServer(t, 100)
	ctx := context.Background()
	ids, err := st.ListErrorKeys(ctx)
	if err != nil || len(ids) != 1 {
		t.Fatalf("keys = %+v (%v)", ids, err)
	}
	dsnID := ids[0].DSNProjectID
	event := `{"event_id":"abcdef0123456789abcdef0123456789","message":"Checkout failed","level":"error","request":{"headers":{"Authorization":"Bearer secret-token-value","Cookie":"sid=secret-cookie"}},"extra":{"password":"hunter2"}}`
	body := `{"event_id":"abcdef0123456789abcdef0123456789","dsn":"https://test-public-key@errors.example.test/` + formatInt(dsnID) + `"}` + "\n" +
		`{"type":"event"}` + "\n" + event + "\n" +
		`{"type":"profile"}` + "\n" + `{"ok":true}` + "\n"
	path := "/api/" + formatInt(dsnID) + "/envelope/"
	resp, raw := postSentry(t, srv, path, body, map[string]string{
		"Content-Type":  "application/x-sentry-envelope",
		"X-Sentry-Auth": "Sentry sentry_version=7, sentry_key=test-public-key, sentry_client=test/1.0",
	})
	if resp.StatusCode != http.StatusOK || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("envelope status=%d cors=%q body=%s", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"), raw)
	}
	var out map[string]any
	if err := json.Unmarshal(raw, &out); err != nil || out["id"] != "abcdef0123456789abcdef0123456789" {
		t.Fatalf("response = %s", raw)
	}
	stats, err := st.ListIngestSourceStats(ctx)
	if err != nil || len(stats) != 1 || stats[0].AcceptedCount != 1 || stats[0].DroppedCount != 1 {
		t.Fatalf("stats = %+v (%v)", stats, err)
	}
	if stats[0].LastDropReason != "unsupported_item:profile" {
		t.Fatalf("drop reason = %q", stats[0].LastDropReason)
	}
	// Scrubbed before spool write: secrets never hit disk.
	var found bool
	err = filepath.Walk(dir, func(path string, info os.FileInfo, err error) error {
		if err != nil || info.IsDir() {
			return err
		}
		b, err := os.ReadFile(path)
		if err != nil {
			return err
		}
		found = true
		for _, secret := range []string{"secret-token-value", "secret-cookie", "hunter2"} {
			if strings.Contains(string(b), secret) {
				t.Errorf("%s leaked secret %q", path, secret)
			}
		}
		return nil
	})
	if err != nil || !found {
		t.Fatalf("spool files found=%v err=%v", found, err)
	}
	// DSN header alone authenticates too.
	resp, raw = postSentry(t, srv, path, `{"dsn":"https://test-public-key@errors.example.test/`+formatInt(dsnID)+`"}`+"\n"+`{"type":"event"}`+"\n"+event+"\n", nil)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("dsn-only auth status=%d body=%s", resp.StatusCode, raw)
	}
	// Unknown key and other project id are rejected.
	resp, _ = postSentry(t, srv, path, body, map[string]string{"X-Sentry-Auth": "Sentry sentry_key=wrong"})
	if resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unknown key status=%d", resp.StatusCode)
	}
	resp, _ = postSentry(t, srv, "/api/"+formatInt(dsnID+1)+"/envelope/", body, map[string]string{"X-Sentry-Auth": "Sentry sentry_key=test-public-key"})
	if resp.StatusCode != http.StatusUnauthorized && resp.StatusCode != http.StatusNotFound {
		t.Fatalf("wrong project status=%d", resp.StatusCode)
	}
}

func TestSentryOversizeModuleDisabledRateLimitAndSpoolFull(t *testing.T) {
	srv, st, _, _ := newSentryTestServer(t, 5)
	ctx := context.Background()
	ids, _ := st.ListErrorKeys(ctx)
	dsnID := ids[0].DSNProjectID
	path := "/api/" + formatInt(dsnID) + "/envelope/"
	event := `{"event_id":"abcdef0123456789abcdef0123456789","message":"x"}`
	auth := map[string]string{"X-Sentry-Auth": "Sentry sentry_key=test-public-key"}

	// Preflight.
	req, _ := http.NewRequest(http.MethodOptions, srv.URL+path, nil)
	req.Header.Set("Origin", "https://shop.example")
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusNoContent || resp.Header.Get("Access-Control-Allow-Origin") != "*" {
		t.Fatalf("preflight status=%d allow=%q", resp.StatusCode, resp.Header.Get("Access-Control-Allow-Origin"))
	}

	// Oversize body.
	big := bytes.NewReader(make([]byte, sentry.MaxCompressedBody+1))
	req, _ = http.NewRequest(http.MethodPost, srv.URL+path, big)
	req.Header.Set("X-Sentry-Auth", "Sentry sentry_key=test-public-key")
	resp, err = http.DefaultClient.Do(req)
	if err != nil {
		t.Fatal(err)
	}
	resp.Body.Close()
	if resp.StatusCode != http.StatusRequestEntityTooLarge {
		t.Fatalf("oversize status=%d", resp.StatusCode)
	}

	// Module disabled returns 202 and counts a drop.
	if _, err := st.UpdateProjectModule(ctx, "issues", boolPtr(false), nil, nil); err != nil {
		t.Fatal(err)
	}
	envBody := "{}\n" + `{"type":"event"}` + "\n" + event + "\n"
	resp, raw := postSentry(t, srv, path, envBody, auth)
	if resp.StatusCode != http.StatusAccepted {
		t.Fatalf("module disabled status=%d body=%s", resp.StatusCode, raw)
	}
	if _, err := st.UpdateProjectModule(ctx, "issues", boolPtr(true), nil, nil); err != nil {
		t.Fatal(err)
	}

	// Rate limit (2 items against limit 1 on a new key).
	limited, err := st.CreateErrorKey(ctx, "limited-key", 1)
	if err != nil {
		t.Fatal(err)
	}
	two := "{}\n" + `{"type":"event"}` + "\n" + event + "\n" + `{"type":"event"}` + "\n" + event + "\n"
	resp, _ = postSentry(t, srv, "/api/"+formatInt(limited.DSNProjectID)+"/envelope/", two, map[string]string{"X-Sentry-Auth": "Sentry sentry_key=limited-key"})
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("rate limit status=%d retry=%q", resp.StatusCode, resp.Header.Get("Retry-After"))
	}

	// Spool full.
	oldCap := sentrySpoolMaxBytes
	sentrySpoolMaxBytes = 32
	defer func() { sentrySpoolMaxBytes = oldCap }()
	srv2, st2, _, _ := newSentryTestServer(t, 100)
	ids2, _ := st2.ListErrorKeys(ctx)
	resp, raw = postSentry(t, srv2, "/api/"+formatInt(ids2[0].DSNProjectID)+"/envelope/", envBody, auth)
	if resp.StatusCode != http.StatusTooManyRequests || resp.Header.Get("Retry-After") == "" {
		t.Fatalf("spool full status=%d retry=%q body=%s", resp.StatusCode, resp.Header.Get("Retry-After"), raw)
	}
}

func TestSentryStoreAndSecurityEndpoints(t *testing.T) {
	srv, st, _, _ := newSentryTestServer(t, 100)
	ids, _ := st.ListErrorKeys(context.Background())
	dsnID := ids[0].DSNProjectID
	auth := map[string]string{"X-Sentry-Auth": "Sentry sentry_key=test-public-key"}
	event := `{"event_id":"11111111111111111111111111111111","message":"legacy store","level":"error","user":{"id":"u1"}}`
	resp, raw := postSentry(t, srv, "/api/"+formatInt(dsnID)+"/store/", event, auth)
	if resp.StatusCode != http.StatusOK || !strings.Contains(string(raw), "11111111111111111111111111111111") {
		t.Fatalf("store status=%d body=%s", resp.StatusCode, raw)
	}
	csp := `{"csp-report":{"document-uri":"https://app.example/pay","blocked-uri":"https://evil.example","effective-directive":"script-src"}}`
	resp, raw = postSentry(t, srv, "/api/"+formatInt(dsnID)+"/security/", csp, auth)
	if resp.StatusCode != http.StatusOK {
		t.Fatalf("security status=%d body=%s", resp.StatusCode, raw)
	}
	stats, _ := st.ListIngestSourceStats(context.Background())
	if len(stats) != 1 || stats[0].AcceptedCount < 2 {
		t.Fatalf("stats = %+v", stats)
	}
}

func boolPtr(v bool) *bool     { return &v }
func formatInt(v int64) string { return strings.TrimSpace(json.Number(jsonInt(v)).String()) }
func jsonInt(v int64) string   { b, _ := json.Marshal(v); return string(b) }

var _ = time.Second

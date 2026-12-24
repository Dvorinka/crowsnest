package api

import (
	"bytes"
	"log/slog"
	"net/http"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

// A process without a metrics store (for example an ingest role without remote
// metrics) refuses metric writes with 503 and logs the reason, instead of
// accepting them into an invisible local TSDB.
func TestMetricsIngestRefusedWithoutStoreAndLogsWhy(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	var logs bytes.Buffer
	log := slog.New(slog.NewTextHandler(&logs, &slog.HandlerOptions{Level: slog.LevelDebug}))
	engine := New(Deps{
		Log:       log,
		DB:        pool,
		Store:     st,
		Queue:     jobs.NewQueue(pool),
		PublicURL: "http://127.0.0.1:8080",
		SecretKey: strings.Repeat("k", 40),
		Version:   "test",
	})
	ts := testServer{t: t, engine: engine}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	w, body := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"Metrics","protocols":["metrics"]}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create ingest key: %d %s", w.Code, w.Body.String())
	}
	secret := body["secret"].(string)

	for _, path := range []string{"/api/v1/write", "/otlp/v1/metrics"} {
		rec := ts.doRaw(http.MethodPost, path, []byte{}, map[string]string{
			"Authorization": "Bearer " + secret,
			"Content-Type":  "application/x-protobuf",
		}, nil)
		if rec.Code != http.StatusServiceUnavailable {
			t.Fatalf("POST %s without metrics store = %d, want 503; body = %s", path, rec.Code, rec.Body.String())
		}
		if !strings.Contains(rec.Body.String(), "does not own the embedded TSDB") {
			t.Fatalf("POST %s refusal = %s, want explanation", path, rec.Body.String())
		}
	}
	if !strings.Contains(logs.String(), "metrics ingest refused") || !strings.Contains(logs.String(), "does not own the embedded TSDB") {
		t.Fatalf("refusal was not logged with reason:\n%s", logs.String())
	}
}

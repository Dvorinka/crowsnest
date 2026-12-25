package api

import (
	"bytes"
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
)

func TestLokiPushAndTelemetryReadGates(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ctx := context.Background()
	write := hostsMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/ingest-keys", `{"name":"loki-key","protocols":["logs"]}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key: %d %s", w.Code, w.Body.String())
	}
	secret := body["secret"].(string)

	// Enable logs and traces modules.
	for _, mod := range []string{"logs", "traces"} {
		if _, err := pool.Exec(ctx, `INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ($1,$2,true,'{}'::jsonb,90) ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`, store.DefaultProjectID, mod); err != nil {
			t.Fatal(err)
		}
	}

	// With ClickHouse unset: read endpoints return 503 telemetry_unavailable; Loki returns 202.
	for _, path := range []string{"/api/v1/traces", "/api/v1/traces/abc", "/api/v1/logs", "/api/v1/logs/tail"} {
		gw, _ := ts.do(http.MethodGet, path, "", tenancyProjectHeader("proj_default"), cookies)
		if gw.Code != http.StatusServiceUnavailable {
			t.Fatalf("%s without ClickHouse = %d, want 503", path, gw.Code)
		}
	}

	// Configure unreachable ClickHouse + spool so Loki push spools and returns 204.
	sp, err := spool.Open(t.TempDir(), 2<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	tel, err := telemetry.Open(ctx, telemetry.Config{URL: "clickhouse://u:p@127.0.0.1:1/db"})
	if err != nil {
		t.Fatal(err)
	}
	defer tel.Close()
	tw := telemetry.NewSpoolWriter(sp, tel, nil)
	ts.engine = New(Deps{DB: pool, Store: st, Spooler: NewEventSpooler(sp, st, nil), Telemetry: tel, TelemetryWriter: tw, Log: slog.New(slog.NewTextHandler(io.Discard, nil))})

	lokiBody := `{"streams":[{"stream":{"app":"web"},"values":[["1700000000000000000","ERROR failed request"]]}]}`
	// Unknown key rejected with 401.
	badReq, _ := http.NewRequest(http.MethodPost, "/loki/api/v1/push", bytes.NewBufferString(lokiBody))
	badReq.Header.Set("Content-Type", "application/json")
	badReq.Header.Set("Authorization", "Bearer cni_invalid_0000000000000")
	badRec := httptest.NewRecorder()
	ts.engine.ServeHTTP(badRec, badReq)
	if badRec.Code != http.StatusUnauthorized {
		t.Fatalf("loki unknown key = %d, want 401", badRec.Code)
	}

	// Valid Basic auth push accepted durably with 204.
	req, _ := http.NewRequest(http.MethodPost, "/loki/api/v1/push", bytes.NewBufferString(lokiBody))
	req.Header.Set("Content-Type", "application/json")
	req.SetBasicAuth(secret, "")
	rec := httptest.NewRecorder()
	ts.engine.ServeHTTP(rec, req)
	if rec.Code != http.StatusNoContent {
		t.Fatalf("loki push = %d body=%s", rec.Code, rec.Body.String())
	}
	if stats := sp.Stats(); stats.Accepted != 1 || stats.PendingBytes == 0 {
		t.Fatalf("spool stats after loki push = %+v", stats)
	}
}

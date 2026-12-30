package api

import (
	"context"
	"net/http"
	"testing"
)

func TestTelemetryCopyRequiresClickHouseAndAdmin(t *testing.T) {
	pool, st, ts, cookies := newTenancyIsolationServer(t)
	ctx := context.Background()
	// Ensure the copy target is PostgreSQL-first (no ClickHouse configured).
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true
		WHERE project_id = 'proj_default' AND module IN ('logs', 'traces', 'analytics', 'sessions')`); err != nil {
		t.Fatal(err)
	}

	headers := hostsMutationHeaders(cookies, "proj_default")
	w, body := ts.do(http.MethodPost, "/api/v1/telemetry/copy", `{"dryRun":true}`, headers, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("copy without ClickHouse = %d %s, want 400", w.Code, w.Body.String())
	}
	if errorString(body) != "clickhouse_not_configured" {
		t.Fatalf("copy without ClickHouse code = %q, want clickhouse_not_configured", errorString(body))
	}

	viewerCookies := createTenancyUser(t, pool, st, ts, "copy-viewer@example.com", "viewer")
	vw, vbody := ts.do(http.MethodPost, "/api/v1/telemetry/copy", `{}`, hostsMutationHeaders(viewerCookies, "proj_default"), viewerCookies)
	if vw.Code != http.StatusForbidden {
		t.Fatalf("viewer copy = %d %s, want 403", vw.Code, vw.Body.String())
	}
	if errorString(vbody) == "" {
		t.Fatalf("viewer copy body = %s, want an error code", vw.Body.String())
	}

	// Invalid batch size is rejected before touching ClickHouse.
	badW, badBody := ts.do(http.MethodPost, "/api/v1/telemetry/copy", `{"batchSize":99999}`, headers, cookies)
	if badW.Code != http.StatusBadRequest {
		t.Fatalf("bad batch size = %d %s, want 400", badW.Code, badW.Body.String())
	}
	if errorString(badBody) != "invalid_batch_size" {
		t.Fatalf("bad batch size code = %q", errorString(badBody))
	}
}

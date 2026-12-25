package api

import (
	"net/http"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func TestTelemetryAdminStatusQueryRulesAndRBAC(t *testing.T) {
	_, st, ts, cookies := newTenancyIsolationServer(t)
	// Core without ClickHouse reports configured=false cleanly.
	w, body := ts.do(http.MethodGet, "/api/v1/telemetry/status", "", tenancyProjectHeader("proj_default"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("telemetry status = %d body=%s", w.Code, w.Body.String())
	}
	ch := body["clickhouse"].(map[string]any)
	if ch["configured"].(bool) {
		t.Fatalf("expected clickhouse configured=false: %+v", ch)
	}

	// Query rule CRUD validates search syntax and enforces project isolation.
	write := hostsMutationHeaders(cookies, "proj_default")
	badW, _ := ts.do(http.MethodPost, "/api/v1/query-rules", `{"name":"bad","signal":"logs","queryText":"unknown_col:x","condition":"count_above","threshold":1}`, write, cookies)
	if badW.Code != http.StatusBadRequest {
		t.Fatalf("invalid query rule status = %d, want 400", badW.Code)
	}
	cw, cbody := ts.do(http.MethodPost, "/api/v1/query-rules", `{"name":"no logs","signal":"logs","queryText":"service:api","condition":"absence","windowSeconds":300,"severity":"warn"}`, write, cookies)
	if cw.Code != http.StatusCreated {
		t.Fatalf("create query rule = %d body=%s", cw.Code, cw.Body.String())
	}
	ruleID := cbody["rule"].(map[string]any)["id"].(string)

	lw, lbody := ts.do(http.MethodGet, "/api/v1/query-rules", "", tenancyProjectHeader("proj_default"), cookies)
	if lw.Code != http.StatusOK || len(lbody["rules"].([]any)) != 1 {
		t.Fatalf("list query rules = %d body=%s", lw.Code, lw.Body.String())
	}
	dw, _ := ts.do(http.MethodDelete, "/api/v1/query-rules/"+ruleID, "", write, cookies)
	if dw.Code != http.StatusNoContent {
		t.Fatalf("delete query rule = %d", dw.Code)
	}

	// SQL console refuses unconfigured ClickHouse cleanly with 503.
	sw, _ := ts.do(http.MethodPost, "/api/v1/telemetry/sql", `{"sql":"SELECT 1"}`, write, cookies)
	if sw.Code != http.StatusServiceUnavailable {
		t.Fatalf("sql without CH = %d, want 503", sw.Code)
	}

	// Audit list works and starts empty.
	aw, abody := ts.do(http.MethodGet, "/api/v1/telemetry/sql/audit", "", tenancyProjectHeader("proj_default"), cookies)
	if aw.Code != http.StatusOK || abody["entries"] == nil {
		t.Fatalf("sql audit = %d body=%s", aw.Code, aw.Body.String())
	}

	// Viewer cannot run SQL or read SQL audit history.
	if vw, _ := ts.do(http.MethodPost, "/api/v1/users", `{"name":"Viewer","email":"viewer-sql@example.com","password":"viewer-password-123","role":"viewer"}`, write, cookies); vw.Code != http.StatusCreated {
		t.Fatalf("create viewer = %d", vw.Code)
	}
	lw2, _ := ts.do(http.MethodPost, "/api/v1/auth/login", `{"email":"viewer-sql@example.com","password":"viewer-password-123"}`, nil, nil)
	if lw2.Code != http.StatusOK {
		t.Fatalf("viewer login = %d", lw2.Code)
	}
	viewerCookies := lw2.Result().Cookies()
	viewerWrite := hostsMutationHeaders(viewerCookies, "proj_default")
	if vsw, _ := ts.do(http.MethodPost, "/api/v1/telemetry/sql", `{"sql":"SELECT 1"}`, viewerWrite, viewerCookies); vsw.Code != http.StatusForbidden {
		t.Fatalf("viewer sql post = %d, want 403", vsw.Code)
	}
	if vaw, _ := ts.do(http.MethodGet, "/api/v1/telemetry/sql/audit", "", tenancyProjectHeader("proj_default"), viewerCookies); vaw.Code != http.StatusForbidden {
		t.Fatalf("viewer sql audit = %d, want 403", vaw.Code)
	}
	_ = st
	_ = store.DefaultProjectID
}

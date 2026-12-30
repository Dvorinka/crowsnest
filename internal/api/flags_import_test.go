package api

import (
	"context"
	"net/http"
	"strings"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
)

const postHogExportFixture = `{
  "flags": [
    {
      "id": 1, "key": "new-checkout", "name": "New checkout", "active": true, "deleted": false,
      "filters": {"groups": [{"rollout_percentage": 50, "properties": [
        {"key": "plan", "operator": "exact", "value": "pro", "type": "person"}
      ]}]}
    },
    {
      "id": 2, "key": "pricing", "name": "Pricing", "active": true,
      "filters": {
        "groups": [{"rollout_percentage": 100, "properties": []}],
        "multivariate": {"variants": [
          {"key": "control", "rollout_percentage": 30},
          {"key": "test", "rollout_percentage": 70}
        ]},
        "payloads": {"control": {"price": 10}, "test": {"price": 12}}
      }
    },
    {"id": 3, "key": "old-removed", "active": true, "deleted": true},
    {"id": 4, "key": "Bad Key", "active": true},
    {"id": 5, "key": "date-rule", "active": true, "filters": {"groups": [{"rollout_percentage": 100, "properties": [
      {"key": "created_at", "operator": "is_date_after", "value": "2026-01-01", "type": "person"}
    ]}]}}
  ]
}`

func enableFlagsImportTestProject(t *testing.T, ts testServer, cookies []*http.Cookie, csrf string) {
	t.Helper()
	enableFlagsModule(t, ts, cookies, csrf)
}

func TestFlagsImportDryRunUpsertIdempotenceAndReporting(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	enableFlagsImportTestProject(t, ts, cookies, csrf)
	headers := map[string]string{"X-Crowsnest-CSRF": csrf}

	// Dry run reports the plan and writes nothing.
	w, dry := ts.do(http.MethodPost, "/api/v1/flags/import", `{"flags":`+postHogExportFixtureFlags(t)+`,"dryRun":true}`, headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("dry run import = %d %s", w.Code, w.Body.String())
	}
	if dry["dryRun"] != true || int(dry["created"].(float64)) != 2 || int(dry["skipped"].(float64)) != 3 {
		t.Fatalf("dry run summary = %#v", dry)
	}
	if w, list := ts.do(http.MethodGet, "/api/v1/flags", "", nil, cookies); w.Code != http.StatusOK || len(list["flags"].([]any)) != 0 {
		t.Fatalf("dry run wrote flags: %d %s", w.Code, w.Body.String())
	}

	// Real import creates both supported flags and reports skips with reasons.
	w, imported := ts.do(http.MethodPost, "/api/v1/flags/import", `{"flags":`+postHogExportFixtureFlags(t)+`}`, headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("import = %d %s", w.Code, w.Body.String())
	}
	if imported["dryRun"] != false || int(imported["created"].(float64)) != 2 || int(imported["skipped"].(float64)) != 3 || int(imported["total"].(float64)) != 5 {
		t.Fatalf("import summary = %#v", imported)
	}
	skips := map[string]string{}
	for _, item := range imported["results"].([]any) {
		row := item.(map[string]any)
		if row["action"] == "skipped" {
			skips[row["key"].(string)] = row["skipReason"].(string)
		}
	}
	if skips["old-removed"] != "deleted" || skips["Bad Key"] != "invalid_key" || skips["date-rule"] != "unsupported_condition" {
		t.Fatalf("skip reasons = %#v", skips)
	}

	// Imported flags have the mapped shape and evaluate through decide.
	w, list := ts.do(http.MethodGet, "/api/v1/flags", "", nil, cookies)
	if w.Code != http.StatusOK || len(list["flags"].([]any)) != 2 {
		t.Fatalf("list after import = %d %#v", w.Code, list)
	}
	w, flagResp := ts.do(http.MethodGet, "/api/v1/flags/pricing", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("get pricing = %d %s", w.Code, w.Body.String())
	}
	pricing := flagResp["flag"].(map[string]any)
	if pricing["type"] != "multivariate" || pricing["defaultVariant"] != "control" {
		t.Fatalf("pricing flag = %#v", pricing)
	}
	variants := pricing["variants"].([]any)
	if len(variants) != 2 {
		t.Fatalf("pricing variants = %#v", variants)
	}
	v0 := variants[0].(map[string]any)
	if v0["key"] != "control" || v0["rolloutPercent"] != float64(30) {
		t.Fatalf("control variant = %#v", v0)
	}
	if _, ok := v0["payload"].(map[string]any); !ok {
		t.Fatalf("control payload missing: %#v", v0)
	}
	w, checkoutResp := ts.do(http.MethodGet, "/api/v1/flags/new-checkout", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("get new-checkout = %d", w.Code)
	}
	checkout := checkoutResp["flag"].(map[string]any)
	if checkout["enabled"] != true || checkout["rolloutPercent"] != float64(50) {
		t.Fatalf("new-checkout = %#v", checkout)
	}
	conds := checkout["conditions"].([]any)
	if len(conds) != 1 || conds[0].(map[string]any)["operator"] != "equals" {
		t.Fatalf("new-checkout conditions = %#v", conds)
	}
	// Change events were recorded for created flags.
	w, _ = ts.do(http.MethodGet, "/api/v1/change-events", "", nil, cookies)
	if w.Code != http.StatusOK || !strings.Contains(w.Body.String(), "Flag new-checkout created") {
		t.Fatalf("change events missing created marker: %d %s", w.Code, w.Body.String())
	}

	// Repeat import is idempotent: both unchanged.
	w, again := ts.do(http.MethodPost, "/api/v1/flags/import", `{"flags":`+postHogExportFixtureFlags(t)+`}`, headers, cookies)
	if w.Code != http.StatusOK || int(again["unchanged"].(float64)) != 2 || int(again["created"].(float64)) != 0 || int(again["updated"].(float64)) != 0 {
		t.Fatalf("repeat import = %d %#v", w.Code, again)
	}

	// Preserve operator-managed environments and description when the export
	// has no description; a changed rollout updates the flag.
	w, _ = ts.do(http.MethodPatch, "/api/v1/flags/new-checkout", `{"description":"operator note","environments":{"staging":{"enabled":false}}}`, headers, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("patch = %d %s", w.Code, w.Body.String())
	}
	w, preserve := ts.do(http.MethodPost, "/api/v1/flags/import", `{"flags":`+postHogExportFixtureFlags(t)+`}`, headers, cookies)
	if w.Code != http.StatusOK || int(preserve["unchanged"].(float64)) != 2 {
		t.Fatalf("import after operator edit = %d %#v", w.Code, preserve)
	}
	changedExport := strings.Replace(postHogExportFixtureFlags(t), `"rollout_percentage": 50`, `"rollout_percentage": 75`, 1)
	w, updatedResp := ts.do(http.MethodPost, "/api/v1/flags/import", `{"flags":`+changedExport+`}`, headers, cookies)
	if w.Code != http.StatusOK || int(updatedResp["updated"].(float64)) != 1 || int(updatedResp["unchanged"].(float64)) != 1 {
		t.Fatalf("update import = %d %#v", w.Code, updatedResp)
	}
	w, afterUpdate := ts.do(http.MethodGet, "/api/v1/flags/new-checkout", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("get after update = %d", w.Code)
	}
	updatedFlag := afterUpdate["flag"].(map[string]any)
	if updatedFlag["rolloutPercent"] != float64(75) || updatedFlag["description"] != "operator note" {
		t.Fatalf("updated flag = %#v", updatedFlag)
	}
	envs, _ := updatedFlag["environments"].(map[string]any)
	if envs["staging"] == nil {
		t.Fatalf("environments were wiped: %#v", updatedFlag)
	}

	// Malformed or unsupported request bodies are rejected.
	for _, bad := range []string{``, `{}`, `{"flags":"nope"}`, `{"flags":[`} {
		if w, _ := ts.do(http.MethodPost, "/api/v1/flags/import", bad, headers, cookies); w.Code != http.StatusBadRequest {
			t.Errorf("bad import body %q = %d", bad, w.Code)
		}
	}
}

// postHogExportFixtureFlags returns the flags array from postHogExportFixture.
func postHogExportFixtureFlags(t *testing.T) string {
	t.Helper()
	start := strings.Index(postHogExportFixture, "[")
	end := strings.LastIndex(postHogExportFixture, "]")
	if start < 0 || end < start {
		t.Fatal("invalid fixture")
	}
	return postHogExportFixture[start : end+1]
}

func TestFlagsImportModuleGateScopeRoleAndIsolation(t *testing.T) {
	ts := newTestServer(t)
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	body := `{"flags":[{"key":"gated-flag","active":true}]}`

	// Module disabled fails closed before any write.
	if w, errBody := ts.do(http.MethodPost, "/api/v1/flags/import", body, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusForbidden || errorString(errBody) != "module_disabled" {
		t.Fatalf("disabled module import = %d %s", w.Code, w.Body.String())
	}
	enableFlagsImportTestProject(t, ts, cookies, csrf)

	// Read-only API key cannot import.
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	ownerID := "usr_owner"
	if err := ts.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE email = $1`, "owner@example.com").Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	readToken := "cn_flags_import_read_1234567890"
	if _, err := store.New(ts.pool).CreateAPIKey(ctx, ownerID, store.DefaultWorkspaceID, ptrStr(store.DefaultProjectID), "flags-import-read", "cn_flags_imr", tokenHash(readToken), []string{"flags:read"}); err != nil {
		t.Fatal(err)
	}
	if w, errBody := ts.do(http.MethodPost, "/api/v1/flags/import", body, map[string]string{"Authorization": "Bearer " + readToken}, nil); w.Code != http.StatusForbidden || errorString(errBody) != "missing_scope" {
		t.Fatalf("read key import = %d %s", w.Code, w.Body.String())
	}

	// Viewer workspace role with flags:write is still denied.
	viewer, err := store.New(ts.pool).CreateUser(t.Context(), "flags-import-viewer@example.com", "Viewer", dummyPasswordHash, "viewer")
	if err != nil {
		t.Fatal(err)
	}
	viewerToken := "cn_flags_import_viewer_1234567890"
	if _, err := store.New(ts.pool).CreateAPIKey(ctx, viewer.ID, store.DefaultWorkspaceID, ptrStr(store.DefaultProjectID), "flags-import-viewer", "cn_flags_imv", tokenHash(viewerToken), []string{"flags:read", "flags:write"}); err != nil {
		t.Fatal(err)
	}
	if w, _ := ts.do(http.MethodPost, "/api/v1/flags/import", body, map[string]string{"Authorization": "Bearer " + viewerToken}, nil); w.Code != http.StatusForbidden {
		t.Fatalf("viewer import = %d %s", w.Code, w.Body.String())
	}

	// A write-capable API key imports only into its resolved project.
	if _, err := ts.pool.Exec(t.Context(), `INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_other_import','ws_default','Other','other-import') ON CONFLICT DO NOTHING; INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ('proj_other_import','flags',true,'{}'::jsonb,90) ON CONFLICT DO NOTHING`); err != nil {
		t.Fatal(err)
	}
	w, _ := ts.do(http.MethodPost, "/api/v1/flags/import", body, map[string]string{"Authorization": "Bearer " + readToken}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read key expected 403, got %d", w.Code)
	}
	w, created := ts.do(http.MethodPost, "/api/v1/flags/import", body, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK || int(created["created"].(float64)) != 1 {
		t.Fatalf("owner import = %d %#v", w.Code, created)
	}
	var otherFlags int
	if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM feature_flags WHERE project_id = 'proj_other_import'`).Scan(&otherFlags); err != nil {
		t.Fatal(err)
	}
	if otherFlags != 0 {
		t.Fatalf("import leaked into another project: %d", otherFlags)
	}
}

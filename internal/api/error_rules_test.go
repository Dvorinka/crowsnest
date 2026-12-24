package api

import (
	"context"
	"net/http"
	"testing"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestErrorRulesAPIWorkflow(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'issues'`); err != nil {
		t.Fatal(err)
	}
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st}), pool: pool}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	write := map[string]string{"X-Crowsnest-CSRF": csrf}

	// Create a notification channel for channel validation tests.
	wsCtx := store.WithWorkspace(ctx, store.DefaultWorkspaceID)
	ch, err := st.CreateNotificationChannel(wsCtx, store.NotificationChannel{
		Name: "api-hook", Kind: "webhook", Target: "https://hooks.example.test/api",
		Events: []string{"down"}, Enabled: true,
	})
	if err != nil {
		t.Fatal(err)
	}

	// Create a rule.
	w, body := ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"My Rule","kind":"new_issue","severity":"critical"}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	rule := body["rule"].(map[string]any)
	ruleID := rule["id"].(string)
	if rule["name"] != "My Rule" || rule["kind"] != "new_issue" || rule["severity"] != "critical" ||
		rule["enabled"] != true || rule["state"] != "inactive" || rule["threshold"].(float64) != 0 ||
		rule["windowMinutes"].(float64) != 60 {
		t.Fatalf("created rule = %#v", rule)
	}

	// List rules.
	w, body = ts.do(http.MethodGet, "/api/v1/error-rules", "", nil, cookies)
	if w.Code != 200 || len(body["rules"].([]any)) != 1 {
		t.Fatalf("list: %d %s", w.Code, w.Body.String())
	}

	// Create a frequency rule with channel.
	w, body = ts.do(http.MethodPost, "/api/v1/error-rules",
		`{"name":"Freq","kind":"frequency","threshold":5,"windowMinutes":30,"channelId":"`+ch.ID+`"}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create frequency: %d %s", w.Code, w.Body.String())
	}
	freqRule := body["rule"].(map[string]any)
	if freqRule["threshold"].(float64) != 5 || freqRule["windowMinutes"].(float64) != 30 ||
		freqRule["channelId"] != ch.ID {
		t.Fatalf("frequency rule = %#v", freqRule)
	}

	// Duplicate name -> 409.
	w, _ = ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"My Rule","kind":"new_issue"}`, write, cookies)
	if w.Code != http.StatusConflict {
		t.Fatalf("duplicate name: %d, want 409", w.Code)
	}

	// Invalid kind -> 400.
	w, _ = ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"Bad","kind":"nope"}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid kind: %d, want 400", w.Code)
	}

	// Invalid severity -> 400.
	w, _ = ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"Bad","kind":"new_issue","severity":"urgent"}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid severity: %d, want 400", w.Code)
	}

	// Frequency threshold too low -> 400.
	w, _ = ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"Bad","kind":"frequency","threshold":0.5}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid threshold: %d, want 400", w.Code)
	}

	// Crash-free threshold over 100 -> 400.
	w, _ = ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"Bad","kind":"crash_free","threshold":101}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("invalid crash_free threshold: %d, want 400", w.Code)
	}

	// Unknown channel -> 400 unknown_channel.
	w, body = ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"Bad","kind":"new_issue","channelId":"chn_missing"}`, write, cookies)
	errObj := body["error"].(map[string]any)
	if w.Code != http.StatusBadRequest || errObj["code"] != "unknown_channel" {
		t.Fatalf("unknown channel: %d %s", w.Code, w.Body.String())
	}

	// Empty name -> 400.
	w, _ = ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"","kind":"new_issue"}`, write, cookies)
	if w.Code != http.StatusBadRequest {
		t.Fatalf("empty name: %d, want 400", w.Code)
	}

	// Patch: update name and severity.
	w, body = ts.do(http.MethodPatch, "/api/v1/error-rules/"+ruleID, `{"name":"Renamed","severity":"info"}`, write, cookies)
	if w.Code != 200 {
		t.Fatalf("patch: %d %s", w.Code, w.Body.String())
	}
	patched := body["rule"].(map[string]any)
	if patched["name"] != "Renamed" || patched["severity"] != "info" || patched["kind"] != "new_issue" {
		t.Fatalf("patched = %#v", patched)
	}

	// Patch: clear channel.
	freqID := freqRule["id"].(string)
	w, body = ts.do(http.MethodPatch, "/api/v1/error-rules/"+freqID, `{"clearChannel":true}`, write, cookies)
	if w.Code != 200 {
		t.Fatalf("patch clear channel: %d %s", w.Code, w.Body.String())
	}
	if body["rule"].(map[string]any)["channelId"] != nil {
		t.Fatalf("channel not cleared: %s", w.Body.String())
	}

	// Patch nonexistent -> 404.
	w, _ = ts.do(http.MethodPatch, "/api/v1/error-rules/erul_missing", `{"name":"x"}`, write, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("patch missing: %d, want 404", w.Code)
	}

	// Patch to duplicate name -> 409.
	w, _ = ts.do(http.MethodPatch, "/api/v1/error-rules/"+freqID, `{"name":"Renamed"}`, write, cookies)
	if w.Code != http.StatusConflict {
		t.Fatalf("patch duplicate: %d, want 409", w.Code)
	}

	// Delete.
	w, _ = ts.do(http.MethodDelete, "/api/v1/error-rules/"+freqID, "", write, cookies)
	if w.Code != http.StatusNoContent {
		t.Fatalf("delete: %d, want 204", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/error-rules/"+freqID, "", write, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("delete missing: %d, want 404", w.Code)
	}

	// Read-only API key cannot create rules.
	_, keyResp := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"reader","scopes":["monitors:read"]}`, write, cookies)
	reader := keyResp["token"].(string)
	w, _ = ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"Reader","kind":"new_issue"}`,
		map[string]string{"Authorization": "Bearer " + reader}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only key create: %d, want 403", w.Code)
	}
	// Read-only key CAN list rules.
	w, _ = ts.do(http.MethodGet, "/api/v1/error-rules", "",
		map[string]string{"Authorization": "Bearer " + reader}, nil)
	if w.Code != 200 {
		t.Fatalf("read-only key list: %d, want 200", w.Code)
	}
}

func TestErrorRulesAPIModuleDisabled(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	// Ensure issues module is disabled.
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = false WHERE project_id = 'proj_default' AND module = 'issues'`); err != nil {
		t.Fatal(err)
	}
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st}), pool: pool}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	write := map[string]string{"X-Crowsnest-CSRF": csrf}

	for _, tc := range []struct{ method, path, body string }{
		{http.MethodGet, "/api/v1/error-rules", ""},
		{http.MethodPost, "/api/v1/error-rules", `{"name":"x","kind":"new_issue"}`},
		{http.MethodPatch, "/api/v1/error-rules/erul_x", `{"name":"x"}`},
		{http.MethodDelete, "/api/v1/error-rules/erul_x", ""},
	} {
		w, body := ts.do(tc.method, tc.path, tc.body, write, cookies)
		errObj, _ := body["error"].(map[string]any)
		code, _ := errObj["code"].(string)
		if w.Code != http.StatusForbidden || code != "module_disabled" {
			t.Errorf("%s %s: %d %s, want 403 module_disabled", tc.method, tc.path, w.Code, w.Body.String())
		}
	}
}

func TestErrorRulesAPIProjectIsolation(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := context.Background()
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module = 'issues'`); err != nil {
		t.Fatal(err)
	}
	ts := testServer{t: t, engine: New(Deps{DB: pool, Store: st}), pool: pool}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	write := map[string]string{"X-Crowsnest-CSRF": csrf}

	// Find the owner user ID and add them to a second workspace.
	var ownerID string
	if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE email = 'owner@example.com'`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_er_api', 'Other', 'er-api');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_er_api', 'ws_er_api', 'Other', 'er-api');
		INSERT INTO project_module (project_id, module, enabled) VALUES ('proj_er_api', 'issues', true);
	`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_er_api', $1, 'owner')`, ownerID); err != nil {
		t.Fatal(err)
	}

	// Create a rule in the default project.
	w, body := ts.do(http.MethodPost, "/api/v1/error-rules", `{"name":"DefaultRule","kind":"new_issue"}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create: %d %s", w.Code, w.Body.String())
	}
	ruleID := body["rule"].(map[string]any)["id"].(string)

	// Switch to the other project via header.
	otherWrite := map[string]string{"X-Crowsnest-CSRF": csrf, "X-Crowsnest-Project": "proj_er_api"}
	otherRead := map[string]string{"X-Crowsnest-Project": "proj_er_api"}

	// List from other project: empty.
	w, body = ts.do(http.MethodGet, "/api/v1/error-rules", "", otherRead, cookies)
	if w.Code != 200 || len(body["rules"].([]any)) != 0 {
		t.Fatalf("other project list: %d %s", w.Code, w.Body.String())
	}

	// Get/update/delete from other project: 404.
	w, _ = ts.do(http.MethodPatch, "/api/v1/error-rules/"+ruleID, `{"name":"Hijack"}`, otherWrite, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project patch: %d, want 404", w.Code)
	}
	w, _ = ts.do(http.MethodDelete, "/api/v1/error-rules/"+ruleID, "", otherWrite, cookies)
	if w.Code != http.StatusNotFound {
		t.Fatalf("cross-project delete: %d, want 404", w.Code)
	}

	// Original is untouched.
	w, body = ts.do(http.MethodGet, "/api/v1/error-rules", "", nil, cookies)
	if w.Code != 200 || len(body["rules"].([]any)) != 1 {
		t.Fatalf("default project list after isolation: %d %s", w.Code, w.Body.String())
	}
	if body["rules"].([]any)[0].(map[string]any)["name"] != "DefaultRule" {
		t.Fatalf("rule was modified: %s", w.Body.String())
	}
}

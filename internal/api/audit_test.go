package api

import (
	"context"
	"fmt"
	"net/http"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func auditEntries(t *testing.T, body map[string]any) []map[string]any {
	t.Helper()
	items, ok := body["entries"].([]any)
	if !ok {
		t.Fatalf("entries = %#v", body["entries"])
	}
	out := make([]map[string]any, 0, len(items))
	for _, item := range items {
		m, ok := item.(map[string]any)
		if !ok {
			t.Fatalf("audit entry = %#v", item)
		}
		out = append(out, m)
	}
	return out
}

func findAuditEntry(entries []map[string]any, match func(map[string]any) bool) map[string]any {
	for _, entry := range entries {
		if match(entry) {
			return entry
		}
	}
	return nil
}

func TestAdminAuditSourcesIsolationFiltersAndSecrets(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := t.Context()
	base, ts, cookies := newPrivacyAuditTestEngine(t, pool, st, privacyAuditFeatureDeps{dataDir: t.TempDir()})
	csrf := cookieNamed(cookies, csrfCookieName).Value
	write := hostsMutationHeaders(cookies, "proj_default")
	wsCtx := store.WithWorkspace(store.WithProject(context.Background(), "proj_default"), "ws_default")

	// Seed event-backed audit rows through QueueEvent, including credentials in
	// fields that the audit mapper must never copy into its output.
	if err := st.QueueEvent(wsCtx, "telemetry.sql", "project", "proj_default", map[string]any{
		"actorUserId": "usr_sql", "actorEmail": "sql@example.com", "projectId": "proj_default",
		"sql":    "SELECT token FROM api_keys WHERE token = 'super-secret-token'",
		"status": "error", "rowCount": 0, "elapsedMs": 12, "error": "denied for super-secret-token",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.QueueEvent(wsCtx, "mcp.write", "monitor", "mon_1", map[string]any{
		"actorType": "api_key", "actorId": "key_mcp", "userId": "usr_mcp",
		"tool": "pause_monitor", "password": "hunter2", "idempotencyKey": "idem-1",
	}); err != nil {
		t.Fatal(err)
	}
	if err := st.QueueEvent(wsCtx, "config.apply", "project", "proj_default", map[string]any{
		"actorUserId": "usr_cfg", "actorEmail": "cfg@example.com", "projectId": "proj_default",
		"config": map[string]any{"apiKey": "config-secret"}, "secret": "config-secret",
	}); err != nil {
		t.Fatal(err)
	}

	// Settings save queues its own audit event without secrets.
	settingsBody := `{"orgName":"Acme Audit","publicUrl":"https://watch.example.test","domainRecheckSeconds":3600,"retentionDays":30,"quietHours":{"enabled":true,"start":"22:00","end":"07:00","timezone":"UTC"}}`
	w, _ := base.do(http.MethodPut, "/api/v1/settings", settingsBody, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("update settings = %d %s", w.Code, w.Body.String())
	}

	// Proxmox task history is another audit source.
	for _, stmt := range []string{
		`INSERT INTO proxmox_connections (id, project_id, name, origin, monitor_token_env, action_token_env, actions_enabled)
		 VALUES ('pxc_audit', 'proj_default', 'PVE Audit', 'https://pve.example.test:8006', 'PVE_MONITOR_TOKEN', 'PVE_ACTION_TOKEN', true)`,
		`INSERT INTO proxmox_guests (id, project_id, connection_id, kind, vmid, name, node, status)
		 VALUES ('pxg_audit', 'proj_default', 'pxc_audit', 'lxc', 101, 'web-audit', 'node-audit', 'running')`,
		`INSERT INTO proxmox_tasks (id, project_id, connection_id, guest_id, actor_id, actor_email, action, task_node, state, outcome, created_at)
		 VALUES ('pxt_audit', 'proj_default', 'pxc_audit', 'pxg_audit', 'usr_px', 'px@example.com', 'start', 'node-audit', 'succeeded', 'started container', now())`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}

	// Deletion through the API queues privacy.delete and is represented once.
	w, deletionBody := ts.do(http.MethodPost, "/api/v1/privacy/deletions", `{"distinctId":"audit-victim"}`, write, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create audit deletion = %d %s", w.Code, w.Body.String())
	}
	deletionID, _ := deletionBody["id"].(string)
	if deletionID == "" {
		t.Fatalf("deletion response missing id: %#v", deletionBody)
	}
	// A deletion row without an event is included from deletion_requests as a
	// fallback and must not duplicate the event-backed request.
	if _, err := pool.Exec(ctx, `
		INSERT INTO deletion_requests (id, project_id, workspace_id, distinct_id, status, requested_by, stores, completed_at)
		VALUES ('del_fallback', 'proj_default', 'ws_default', 'fallback-user', 'failed', 'fallback@example.com', '[]'::jsonb, now())`); err != nil {
		t.Fatal(err)
	}

	// A second workspace has its own audit rows that must stay isolated.
	var ownerID string
	if err := pool.QueryRow(ctx, `SELECT id FROM users WHERE email = 'owner@example.com'`).Scan(&ownerID); err != nil {
		t.Fatal(err)
	}
	for _, stmt := range []string{
		`INSERT INTO workspace (id, name, slug) VALUES ('ws_b', 'Workspace B', 'workspace-b')`,
		`INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_b', 'ws_b', 'Project B', 'project-b')`,
	} {
		if _, err := pool.Exec(ctx, stmt); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_b', $1, 'owner')`, ownerID); err != nil {
		t.Fatal(err)
	}
	wsBCtx := store.WithWorkspace(store.WithProject(context.Background(), "proj_b"), "ws_b")
	if err := st.QueueEvent(wsBCtx, "telemetry.sql", "project", "proj_b", map[string]any{
		"actorUserId": "usr_b", "actorEmail": "b@example.com", "projectId": "proj_b",
		"sql": "SELECT 'ws-b-secret-token'", "status": "ok", "rowCount": 1, "elapsedMs": 2,
	}); err != nil {
		t.Fatal(err)
	}

	w, body := ts.do(http.MethodGet, "/api/v1/admin/audit", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("admin audit = %d %s", w.Code, w.Body.String())
	}
	entries := auditEntries(t, body)
	if len(entries) != 7 {
		t.Fatalf("audit entry count = %d, want 7: %#v", len(entries), entries)
	}
	sqlEntry := findAuditEntry(entries, func(e map[string]any) bool { return e["kind"] == "sql_console" })
	if sqlEntry == nil || sqlEntry["action"] != "telemetry.sql" || sqlEntry["actor"] != "usr_sql" ||
		sqlEntry["actorEmail"] != "sql@example.com" || sqlEntry["projectId"] != "proj_default" || sqlEntry["status"] != "error" {
		t.Fatalf("sql audit entry = %#v", sqlEntry)
	}
	mcpEntry := findAuditEntry(entries, func(e map[string]any) bool { return e["kind"] == "mcp_write" })
	if mcpEntry == nil || mcpEntry["action"] != "pause_monitor" || mcpEntry["actor"] != "usr_mcp" ||
		mcpEntry["target"] != "monitor:mon_1" || mcpEntry["status"] != "ok" {
		t.Fatalf("mcp audit entry = %#v", mcpEntry)
	}
	configApply := findAuditEntry(entries, func(e map[string]any) bool { return e["action"] == "config.apply" })
	if configApply == nil || configApply["kind"] != "config" || configApply["actor"] != "usr_cfg" {
		t.Fatalf("config.apply audit entry = %#v", configApply)
	}
	settingsEntry := findAuditEntry(entries, func(e map[string]any) bool { return e["action"] == "settings.update" })
	if settingsEntry == nil || settingsEntry["kind"] != "config" || settingsEntry["actor"] != ownerID ||
		settingsEntry["actorEmail"] != "owner@example.com" {
		t.Fatalf("settings audit entry = %#v", settingsEntry)
	}
	settingsMeta, _ := settingsEntry["metadata"].(map[string]any)
	if settingsMeta["orgName"] != "Acme Audit" || settingsMeta["retentionDays"] != float64(30) || settingsMeta["quietHoursChanged"] != true {
		t.Fatalf("settings audit metadata = %#v", settingsMeta)
	}
	pxEntry := findAuditEntry(entries, func(e map[string]any) bool { return e["kind"] == "proxmox" })
	if pxEntry == nil || pxEntry["action"] != "start" || pxEntry["actor"] != "usr_px" ||
		pxEntry["actorEmail"] != "px@example.com" || pxEntry["target"] != "guest:pxg_audit" ||
		pxEntry["status"] != "succeeded" || pxEntry["detail"] != "started container" ||
		pxEntry["projectId"] != "proj_default" {
		t.Fatalf("proxmox audit entry = %#v", pxEntry)
	}
	deletions := []map[string]any{}
	for _, entry := range entries {
		if entry["kind"] == "deletion" {
			deletions = append(deletions, entry)
		}
	}
	if len(deletions) != 2 {
		t.Fatalf("deletion audit entries = %d, want 2: %#v", len(deletions), deletions)
	}
	apiDeletion := findAuditEntry(deletions, func(e map[string]any) bool {
		meta, _ := e["metadata"].(map[string]any)
		return meta["requestId"] == deletionID
	})
	if apiDeletion == nil || apiDeletion["status"] != "ok" || apiDeletion["actorEmail"] != "owner@example.com" {
		t.Fatalf("api deletion audit entry = %#v", apiDeletion)
	}
	fallbackDeletion := findAuditEntry(deletions, func(e map[string]any) bool {
		meta, _ := e["metadata"].(map[string]any)
		return meta["requestId"] == "del_fallback"
	})
	if fallbackDeletion == nil || fallbackDeletion["status"] != "error" || fallbackDeletion["actor"] != "fallback@example.com" {
		t.Fatalf("fallback deletion audit entry = %#v", fallbackDeletion)
	}
	// No credential or SQL text leaks through any mapped field.
	raw := w.Body.String()
	for _, secret := range []string{"super-secret-token", "SELECT token", "hunter2", "config-secret", "ws-b-secret-token"} {
		if strings.Contains(raw, secret) {
			t.Fatalf("audit response leaked %q: %s", secret, raw)
		}
	}
	for i := 1; i < len(entries); i++ {
		prev, errPrev := time.Parse(time.RFC3339Nano, fmt.Sprint(entries[i-1]["at"]))
		cur, errCur := time.Parse(time.RFC3339Nano, fmt.Sprint(entries[i]["at"]))
		if errPrev != nil || errCur != nil {
			t.Fatalf("at timestamps not RFC3339: %v %v", entries[i-1]["at"], entries[i]["at"])
		}
		if cur.After(prev) {
			t.Fatalf("audit entries not newest first: %v before %v", entries[i-1]["at"], entries[i]["at"])
		}
	}

	// Kind filters and limits.
	for _, tc := range []struct {
		query string
		want  int
		kind  string
	}{
		{"?kind=sql_console", 1, "sql_console"},
		{"?kind=mcp_write", 1, "mcp_write"},
		{"?kind=proxmox", 1, "proxmox"},
		{"?kind=deletion", 2, "deletion"},
		{"?kind=config", 2, "config"},
	} {
		w, filtered := ts.do(http.MethodGet, "/api/v1/admin/audit"+tc.query, "", nil, cookies)
		if w.Code != http.StatusOK {
			t.Fatalf("audit %s = %d %s", tc.query, w.Code, w.Body.String())
		}
		list := auditEntries(t, filtered)
		if len(list) != tc.want {
			t.Fatalf("audit %s count = %d, want %d: %#v", tc.query, len(list), tc.want, list)
		}
		for _, entry := range list {
			if entry["kind"] != tc.kind {
				t.Fatalf("audit %s returned kind %v", tc.query, entry["kind"])
			}
		}
	}
	w, limited := ts.do(http.MethodGet, "/api/v1/admin/audit?limit=1", "", nil, cookies)
	if w.Code != http.StatusOK || len(auditEntries(t, limited)) != 1 {
		t.Fatalf("limited audit = %d %s", w.Code, w.Body.String())
	}
	for _, bad := range []string{"?limit=0", "?limit=201", "?limit=nope", "?kind=" + strings.Repeat("k", 65)} {
		if w, _ := ts.do(http.MethodGet, "/api/v1/admin/audit"+bad, "", nil, cookies); w.Code != http.StatusBadRequest {
			t.Fatalf("invalid audit query %s status = %d, want 400", bad, w.Code)
		}
	}

	// Workspace isolation: default workspace excludes B, B header excludes A.
	w, bBody := ts.do(http.MethodGet, "/api/v1/admin/audit", "", hostsMutationHeaders(cookies, "proj_b"), cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("workspace B audit = %d %s", w.Code, w.Body.String())
	}
	bEntries := auditEntries(t, bBody)
	if len(bEntries) != 1 || bEntries[0]["projectId"] != "proj_b" || bEntries[0]["actor"] != "usr_b" {
		t.Fatalf("workspace B audit entries = %#v", bEntries)
	}

	// Viewer cannot read the admin audit log; missing API-key scope is denied.
	w, _ = base.do(http.MethodPost, "/api/v1/users", `{"name":"Viewer","email":"viewer-audit@example.com","password":"viewer-password-123","role":"viewer"}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create viewer = %d %s", w.Code, w.Body.String())
	}
	w, _ = base.do(http.MethodPost, "/api/v1/auth/login", `{"email":"viewer-audit@example.com","password":"viewer-password-123"}`, nil, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("viewer login = %d", w.Code)
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/admin/audit", "", nil, w.Result().Cookies()); w.Code != http.StatusForbidden {
		t.Fatalf("viewer audit = %d, want 403", w.Code)
	}
	w, keyBody := base.do(http.MethodPost, "/api/v1/api-keys", `{"name":"audit-key","scopes":["events:read"]}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusCreated {
		t.Fatalf("create key = %d %s", w.Code, w.Body.String())
	}
	token := keyBody["token"].(string)
	if w, _ := ts.do(http.MethodGet, "/api/v1/admin/audit", "", map[string]string{"Authorization": "Bearer " + token}, nil); w.Code != http.StatusForbidden {
		t.Fatalf("unscoped key audit = %d, want 403", w.Code)
	}

	// Direct store query also filters by workspace, limit and kind.
	directEntries, err := st.ListAdminAudit(wsBCtx, 0, "")
	if err != nil {
		t.Fatal(err)
	}
	if len(directEntries) != 1 || directEntries[0].ProjectID != "proj_b" {
		t.Fatalf("workspace B direct audit entries = %#v", directEntries)
	}
	directEntries, err = st.ListAdminAudit(wsCtx, 200, "proxmox")
	if err != nil {
		t.Fatal(err)
	}
	if len(directEntries) != 1 || directEntries[0].Kind != "proxmox" {
		t.Fatalf("workspace A proxmox audit entries = %#v", directEntries)
	}
}

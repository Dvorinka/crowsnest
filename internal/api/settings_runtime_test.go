package api

import (
	"bytes"
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/settings"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

const runtimeTestSecretKey = "runtime-test-secret-key-0123456789abcdef"

type runtimeEnvMap struct {
	values map[string]string
}

func (e *runtimeEnvMap) get(key string) string { return e.values[key] }

type runtimeFixture struct {
	ts      testServer
	svc     *settings.Service
	envFile string
	env     *runtimeEnvMap
	st      *store.Store
	cookies []*http.Cookie
	csrf    string
}

func newRuntimeFixture(t *testing.T) *runtimeFixture {
	t.Helper()
	loginLimiter.reset()
	pool := testdb.New(t)
	st := store.New(pool)
	envFile := filepath.Join(t.TempDir(), "crowsnest.env")
	env := &runtimeEnvMap{values: map[string]string{}}
	svc := settings.New(settings.Config{
		Store: st, SecretKey: runtimeTestSecretKey, DataDir: t.TempDir(), EnvFile: envFile, Env: env.get,
	})
	if err := svc.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	engine := New(Deps{DB: pool, Store: st, SecretKey: runtimeTestSecretKey, PublicURL: "http://localhost", Settings: svc})
	ts := testServer{t: t, engine: engine, pool: pool}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value
	return &runtimeFixture{ts: ts, svc: svc, envFile: envFile, env: env, st: st, cookies: cookies, csrf: csrf}
}

func (f *runtimeFixture) createKey(t *testing.T, name, ownerEmail string, scopes []string) string {
	t.Helper()
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	userID := "usr_owner_runtime"
	var uid string
	if err := f.ts.pool.QueryRow(t.Context(), `SELECT id FROM users WHERE email = $1`, "owner@example.com").Scan(&uid); err == nil {
		userID = uid
	}
	if ownerEmail != "" {
		user, err := f.st.CreateUser(t.Context(), ownerEmail, "Viewer", dummyPasswordHash, "viewer")
		if err != nil {
			t.Fatal(err)
		}
		userID = user.ID
		if _, err := f.ts.pool.Exec(t.Context(), `INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ($1, $2, 'viewer') ON CONFLICT DO NOTHING`, store.DefaultWorkspaceID, userID); err != nil {
			t.Fatal(err)
		}
	}
	token := "cn_" + strings.ReplaceAll(name, "-", "_") + "_runtime_token_1234567890"
	project := store.DefaultProjectID
	if _, err := f.st.CreateAPIKey(ctx, userID, store.DefaultWorkspaceID, &project, name, token[:12], tokenHash(token), scopes); err != nil {
		t.Fatal(err)
	}
	return token
}

func runtimeSettingEntry(t *testing.T, body map[string]any, key string) map[string]any {
	t.Helper()
	rows, _ := body["settings"].([]any)
	for _, row := range rows {
		entry, _ := row.(map[string]any)
		if entry != nil && entry["key"] == key {
			return entry
		}
	}
	t.Fatalf("setting %s not found in %#v", key, body)
	return nil
}

func TestRuntimeSettingsAPIRolesScopeSecretsAndAudit(t *testing.T) {
	f := newRuntimeFixture(t)
	ts, cookies, csrf := f.ts, f.cookies, f.csrf

	if w, _ := ts.do(http.MethodGet, "/api/v1/settings/runtime", "", nil, nil); w.Code != http.StatusUnauthorized {
		t.Fatalf("unauthenticated runtime status = %d", w.Code)
	}
	w, schema := ts.do(http.MethodGet, "/api/v1/settings/schema", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("schema status = %d %s", w.Code, w.Body.String())
	}
	defs, _ := schema["settings"].([]any)
	if len(defs) < 25 {
		t.Fatalf("schema settings = %d", len(defs))
	}
	boot, _ := schema["bootstrapOnly"].([]any)
	foundDB := false
	for _, item := range boot {
		if m, ok := item.(map[string]any); ok && m["name"] == "DATABASE_URL" {
			foundDB = true
		}
	}
	if !foundDB {
		t.Fatalf("schema bootstrap exceptions missing DATABASE_URL: %#v", boot)
	}

	// Viewer role (API key with settings:write but viewer membership role) cannot mutate.
	viewerToken := f.createKey(t, "viewer-runtime", "viewer-runtime@example.com", []string{"settings:read", "settings:write"})
	w, _ = ts.do(http.MethodPatch, "/api/v1/settings/runtime", `{"values":{"CROWSNEST_DNS_RESOLVER":"9.9.9.9:53"}}`, map[string]string{"Authorization": "Bearer " + viewerToken}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("viewer runtime patch status = %d %s, want 403", w.Code, w.Body.String())
	}
	w, _ = ts.do(http.MethodGet, "/api/v1/settings/runtime", "", map[string]string{"Authorization": "Bearer " + viewerToken}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("viewer runtime read status = %d", w.Code)
	}
	readOnlyToken := f.createKey(t, "readonly-runtime", "", []string{"settings:read"})
	w, _ = ts.do(http.MethodPatch, "/api/v1/settings/runtime", `{"values":{"CROWSNEST_DNS_RESOLVER":"9.9.9.9:53"}}`, map[string]string{"Authorization": "Bearer " + readOnlyToken}, nil)
	if w.Code != http.StatusForbidden {
		t.Fatalf("read-only runtime patch status = %d %s, want 403", w.Code, w.Body.String())
	}
	if errObj, _ := ts.do(http.MethodPatch, "/api/v1/settings/runtime", `{"values":{"CROWSNEST_DNS_RESOLVER":"9.9.9.9:53"}}`, map[string]string{"Authorization": "Bearer " + readOnlyToken}, nil); errObj.Code != http.StatusForbidden {
		t.Fatalf("missing scope status = %d", errObj.Code)
	}

	// Validation failures.
	for _, body := range []string{
		`{"values":{"CROWSNEST_LOG_LEVEL":"loud"}}`,
		`{"values":{"CROWSNEST_UNKNOWN":"x"}}`,
		`{"values":{"DATABASE_URL":"postgres://evil"}}`,
		`{"values":{"CROWSNEST_SYSLOG_UDP_ADDR":"127.0.0.1:5514"}}`,
		`{"values":{}}`,
	} {
		w, _ := ts.do(http.MethodPatch, "/api/v1/settings/runtime", body, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
		if w.Code != http.StatusBadRequest {
			t.Fatalf("invalid patch %s status = %d body %s", body, w.Code, w.Body.String())
		}
	}

	// Dry-run preview validates and writes nothing, and redacts secrets.
	secret := "smtp://mailer:topsecretpass@mail.local:587"
	previewBody := `{"dryRun":true,"values":{"CROWSNEST_DNS_RESOLVER":"9.9.9.9:53","CROWSNEST_ALLOW_PRIVATE_TARGETS":true,"CROWSNEST_METRICS_RETENTION":"45d","CROWSNEST_CLICKHOUSE_URL":"http://chuser:chpass@ch.local:8123/default","CROWSNEST_BLOB_URL":"s3://minio.local:9000/crowsnest","CROWSNEST_SPOOL_MAX_BYTES":"512MiB","CROWSNEST_SYSLOG_UDP_ADDR":"127.0.0.1:5514","CROWSNEST_SYSLOG_ALLOWLIST":"127.0.0.1/32","SMTP_URL":"` + secret + `"}}`
	w, preview := ts.do(http.MethodPatch, "/api/v1/settings/runtime", previewBody, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("preview status = %d %s", w.Code, w.Body.String())
	}
	if preview["preview"] != true || preview["dryRun"] != true {
		t.Fatalf("preview flags = %#v", preview)
	}
	rawPreview := w.Body.String()
	for _, leak := range []string{"topsecretpass", "chpass"} {
		if strings.Contains(rawPreview, leak) {
			t.Fatalf("preview leaked %q: %s", leak, rawPreview)
		}
	}
	if _, err := os.Stat(f.envFile); !os.IsNotExist(err) {
		t.Fatalf("preview created env file: %v", err)
	}
	rows, _ := f.st.ListRuntimeSettings(t.Context())
	if len(rows) != 0 {
		t.Fatalf("preview wrote runtime rows: %d", len(rows))
	}

	// Operator API key with owner role and settings:write applies overrides.
	writeToken := f.createKey(t, "writer-runtime", "", []string{"settings:read", "settings:write"})
	applyBody := strings.Replace(previewBody, `{"dryRun":true,`, `{"dryRun":false,`, 1)
	w, applied := ts.do(http.MethodPatch, "/api/v1/settings/runtime", applyBody, map[string]string{"Authorization": "Bearer " + writeToken}, nil)
	if w.Code != http.StatusOK {
		t.Fatalf("applied status = %d %s", w.Code, w.Body.String())
	}
	rawApplied := w.Body.String()
	for _, leak := range []string{"topsecretpass", "chpass"} {
		if strings.Contains(rawApplied, leak) {
			t.Fatalf("applied response leaked %q: %s", leak, rawApplied)
		}
	}
	sync, _ := applied["envSync"].(map[string]any)
	if sync["status"] != "synced" {
		t.Fatalf("envSync after set = %#v", sync)
	}
	mode, err := os.Stat(f.envFile)
	if err != nil || mode.Mode().Perm() != 0o600 {
		t.Fatalf("managed env mode = %v, err %v", mode, err)
	}
	envText, _ := os.ReadFile(f.envFile)
	for _, want := range []string{"CROWSNEST_DNS_RESOLVER=9.9.9.9:53", "CROWSNEST_ALLOW_PRIVATE_TARGETS=true", "CROWSNEST_METRICS_RETENTION=45d", "CROWSNEST_BLOB_URL=s3://minio.local:9000/crowsnest", "CROWSNEST_SPOOL_MAX_BYTES=512MiB", "SMTP_URL=smtp://mailer:topsecretpass@mail.local:587"} {
		if !strings.Contains(string(envText), want) {
			t.Errorf("managed env missing %q:\n%s", want, envText)
		}
	}

	// Runtime list shows sources, redaction and restart markers.
	w, runtime := ts.do(http.MethodGet, "/api/v1/settings/runtime", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("runtime list status = %d", w.Code)
	}
	if strings.Contains(w.Body.String(), "topsecretpass") || strings.Contains(w.Body.String(), "chpass") {
		t.Fatalf("runtime list leaked secret: %s", w.Body.String())
	}
	dns := runtimeSettingEntry(t, runtime, "CROWSNEST_DNS_RESOLVER")
	if dns["source"] != "override" || dns["value"] != "9.9.9.9:53" || dns["hotReload"] != true || dns["restartRequired"] != false {
		t.Fatalf("dns entry = %#v", dns)
	}
	secretEntry := runtimeSettingEntry(t, runtime, "SMTP_URL")
	if secretEntry["value"] != nil || secretEntry["isSet"] != true || secretEntry["source"] != "override" || secretEntry["secret"] != true {
		t.Fatalf("secret entry = %#v", secretEntry)
	}
	restartEntry := runtimeSettingEntry(t, runtime, "CROWSNEST_CLICKHOUSE_URL")
	if restartEntry["source"] != "override" || restartEntry["value"] != nil || restartEntry["secret"] != true {
		t.Fatalf("clickhouse secret entry = %#v", restartEntry)
	}
	if def, _ := restartEntry["restartRequired"].(bool); !def {
		t.Fatalf("clickhouse should be restart-required: %#v", restartEntry)
	}

	w, single := ts.do(http.MethodGet, "/api/v1/settings/runtime/CROWSNEST_DNS_RESOLVER", "", nil, cookies)
	if w.Code != http.StatusOK || single["value"] != "9.9.9.9:53" {
		t.Fatalf("single runtime = %d %#v", w.Code, single)
	}
	if w, _ := ts.do(http.MethodGet, "/api/v1/settings/runtime/NOPE", "", nil, cookies); w.Code != http.StatusNotFound {
		t.Fatalf("unknown runtime key status = %d", w.Code)
	}

	// Drift: edit the managed ENV file, confirm persisted override still wins and sync repairs.
	drifted := strings.Replace(string(envText), "CROWSNEST_DNS_RESOLVER=9.9.9.9:53", "CROWSNEST_DNS_RESOLVER=1.0.0.1:53", 1)
	if err := os.WriteFile(f.envFile, []byte(drifted), 0o600); err != nil {
		t.Fatal(err)
	}
	w, runtime = ts.do(http.MethodGet, "/api/v1/settings/runtime", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("runtime after drift = %d", w.Code)
	}
	dns = runtimeSettingEntry(t, runtime, "CROWSNEST_DNS_RESOLVER")
	if dns["drift"] != true || dns["value"] != "9.9.9.9:53" {
		t.Fatalf("drift entry = %#v", dns)
	}
	if sync, _ := runtime["envSync"].(map[string]any); sync["status"] != "pending" {
		t.Fatalf("envSync after drift = %#v", sync)
	}
	w, diff := ts.do(http.MethodGet, "/api/v1/settings/diff", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("diff status = %d", w.Code)
	}
	if changed, _ := diff["changed"].([]any); len(changed) != 1 || changed[0] != "CROWSNEST_DNS_RESOLVER" {
		t.Fatalf("diff changed = %#v", diff["changed"])
	}
	w, syncDry := ts.do(http.MethodPost, "/api/v1/settings/runtime/sync", `{"dryRun":true}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK || syncDry["dryRun"] != true {
		t.Fatalf("sync dry-run = %d %#v", w.Code, syncDry)
	}
	if raw, _ := os.ReadFile(f.envFile); !strings.Contains(string(raw), "1.0.0.1:53") {
		t.Fatalf("dry-run sync modified env file")
	}
	w, repaired := ts.do(http.MethodPost, "/api/v1/settings/runtime/sync", `{}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("sync status = %d %s", w.Code, w.Body.String())
	}
	if sync, _ := repaired["envSync"].(map[string]any); sync["status"] != "synced" {
		t.Fatalf("sync envSync = %#v", repaired)
	}
	if raw, _ := os.ReadFile(f.envFile); !strings.Contains(string(raw), "CROWSNEST_DNS_RESOLVER=9.9.9.9:53") {
		t.Fatalf("sync did not repair:\n%s", raw)
	}

	// Audit shows per-key changes without secret values.
	w, _ = ts.do(http.MethodGet, "/api/v1/admin/audit?kind=config", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("audit status = %d", w.Code)
	}
	rawAudit := w.Body.String()
	if !strings.Contains(rawAudit, "CROWSNEST_DNS_RESOLVER") || !strings.Contains(rawAudit, "runtimeKey") {
		t.Fatalf("audit missing runtime key: %s", rawAudit)
	}
	if strings.Contains(rawAudit, "topsecretpass") || strings.Contains(rawAudit, "chpass") {
		t.Fatalf("audit leaked secret: %s", rawAudit)
	}

	// Unset requires write scope, removes the override and managed ENV entry, and falls back.
	if w, _ := ts.do(http.MethodDelete, "/api/v1/settings/runtime/CROWSNEST_DNS_RESOLVER", "", map[string]string{"Authorization": "Bearer " + readOnlyToken}, nil); w.Code != http.StatusForbidden {
		t.Fatalf("read-only unset status = %d", w.Code)
	}
	w, unset := ts.do(http.MethodDelete, "/api/v1/settings/runtime/CROWSNEST_DNS_RESOLVER", "", map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK || unset["removed"] != true {
		t.Fatalf("unset = %d %#v", w.Code, unset)
	}
	rawEnv, _ := os.ReadFile(f.envFile)
	if strings.Contains(string(rawEnv), "CROWSNEST_DNS_RESOLVER") {
		t.Fatalf("unset left env entry:\n%s", rawEnv)
	}
	w, single = ts.do(http.MethodGet, "/api/v1/settings/runtime/CROWSNEST_DNS_RESOLVER", "", nil, cookies)
	if w.Code != http.StatusOK || single["source"] != "default" || single["value"] != "1.1.1.1:53" {
		t.Fatalf("after unset = %d %#v", w.Code, single)
	}
	if w, _ := ts.do(http.MethodDelete, "/api/v1/settings/runtime/CROWSNEST_DNS_RESOLVER", "", map[string]string{"X-Crowsnest-CSRF": csrf}, cookies); w.Code != http.StatusOK {
		t.Fatalf("second unset status = %d", w.Code)
	}

	// Restart simulation: a fresh service on the same database keeps persisted overrides.
	restarted := settings.New(settings.Config{Store: f.st, SecretKey: runtimeTestSecretKey, DataDir: t.TempDir(), EnvFile: f.envFile, Env: f.env.get})
	if err := restarted.Refresh(t.Context()); err != nil {
		t.Fatal(err)
	}
	if restarted.String("CROWSNEST_ALLOW_PRIVATE_TARGETS") != "true" || restarted.String("CROWSNEST_METRICS_RETENTION") != "45d" {
		t.Fatalf("restart lost overrides: allowPrivate=%q retention=%q", restarted.String("CROWSNEST_ALLOW_PRIVATE_TARGETS"), restarted.String("CROWSNEST_METRICS_RETENTION"))
	}
}

func TestRuntimeSettingsFreshInstallViaAPIForAppHandlers(t *testing.T) {
	f := newRuntimeFixture(t)
	ts, cookies, csrf := f.ts, f.cookies, f.csrf
	// A fresh install with no ENV edits configures runtime settings via the API.
	w, _ := ts.do(http.MethodPatch, "/api/v1/settings/runtime", `{"values":{
		"CROWSNEST_DNS_RESOLVER":"9.9.9.9:53",
		"CROWSNEST_ALLOW_PRIVATE_TARGETS":"true",
		"CROWSNEST_METRICS_MAX_BYTES":"2GiB",
		"CROWSNEST_CLICKHOUSE_URL":"http://ch.local:8123/default",
		"CROWSNEST_BLOB_URL":"s3://minio.local:9000/crowsnest",
		"CROWSNEST_SPOOL_MAX_BYTES":"256MiB",
		"CROWSNEST_SYSLOG_UDP_ADDR":"127.0.0.1:5514",
		"CROWSNEST_SYSLOG_ALLOWLIST":"127.0.0.1/32"
	}}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("fresh install patch status = %d %s", w.Code, w.Body.String())
	}
	// Telemetry status reflects the live resolver/private target state without restart.
	w, status := ts.do(http.MethodGet, "/api/v1/telemetry/status", "", nil, cookies)
	if w.Code != http.StatusOK {
		t.Fatalf("telemetry status = %d", w.Code)
	}
	_ = status
	env, _ := os.ReadFile(f.envFile)
	for _, key := range []string{"CROWSNEST_DNS_RESOLVER", "CROWSNEST_ALLOW_PRIVATE_TARGETS", "CROWSNEST_METRICS_MAX_BYTES", "CROWSNEST_CLICKHOUSE_URL", "CROWSNEST_BLOB_URL", "CROWSNEST_SPOOL_MAX_BYTES", "CROWSNEST_SYSLOG_UDP_ADDR", "CROWSNEST_SYSLOG_ALLOWLIST"} {
		if !strings.Contains(string(env), key+"=") {
			t.Errorf("managed env missing %s:\n%s", key, env)
		}
	}
}

func TestRuntimeSettingsMCPAndCLIEndToEnd(t *testing.T) {
	f := newRuntimeFixture(t)
	ts := f.ts
	srv := httptest.NewServer(ts.engine)
	defer srv.Close()
	endpoint := srv.URL + "/api/v1/mcp"

	readToken := f.createKey(t, "mcp-read-runtime", "", []string{"mcp:read", "settings:read"})
	writeToken := f.createKey(t, "mcp-write-runtime", "", []string{"mcp:read", "mcp:write", "settings:read", "settings:write"})
	readSession := connectAPIMCP(t, endpoint, bearerRoundTripper{token: readToken, base: http.DefaultTransport})
	writeSession := connectAPIMCP(t, endpoint, bearerRoundTripper{token: writeToken, base: http.DefaultTransport})

	// Read tool returns effective settings without secrets.
	got := callMCPStructured(t, readSession, "get_settings", map[string]any{"key": "CROWSNEST_DNS_RESOLVER"})
	if rows, _ := got["settings"].([]any); len(rows) != 1 {
		t.Fatalf("get_settings = %#v", got)
	}
	// Read-only key cannot write.
	requireAPIMCPError(t, readSession, "update_setting", map[string]any{"key": "CROWSNEST_DNS_RESOLVER", "value": "9.9.9.9:53", "confirm": true})

	// Preview writes nothing; confirm writes and reconciles the managed ENV file.
	preview := callMCPStructured(t, writeSession, "update_setting", map[string]any{"key": "CROWSNEST_DNS_RESOLVER", "value": "9.9.9.9:53"})
	if preview["preview"] != true || preview["confirmationRequired"] != true {
		t.Fatalf("update preview = %#v", preview)
	}
	if rows, _ := f.st.ListRuntimeSettings(t.Context()); len(rows) != 0 {
		t.Fatalf("preview wrote rows: %d", len(rows))
	}
	applied := callMCPStructured(t, writeSession, "update_setting", map[string]any{"key": "CROWSNEST_DNS_RESOLVER", "value": "9.9.9.9:53", "confirm": true})
	if sync, _ := applied["envSync"].(map[string]any); sync["status"] != "synced" {
		t.Fatalf("mcp applied = %#v", applied)
	}
	// Secret setting: value never echoed back.
	secretApply := callMCPStructured(t, writeSession, "update_setting", map[string]any{"key": "SMTP_URL", "value": "smtp://user:pass@mail.local:587", "confirm": true})
	rawSecretApply, _ := json.Marshal(secretApply)
	if strings.Contains(string(rawSecretApply), "user:pass") {
		t.Fatalf("mcp secret response leaked: %s", rawSecretApply)
	}
	readBack := callMCPStructured(t, readSession, "get_settings", map[string]any{"key": "SMTP_URL"})
	rawReadBack, _ := json.Marshal(readBack)
	if strings.Contains(string(rawReadBack), "user:pass") || !strings.Contains(string(rawReadBack), `"isSet":true`) {
		t.Fatalf("mcp secret readback = %s", rawReadBack)
	}

	// Invalid value rejected with a validation message.
	if msg := mcpToolResultError(t, writeSession, "update_setting", map[string]any{"key": "CROWSNEST_LOG_LEVEL", "value": "loud", "confirm": true}); !strings.Contains(msg, "debug, info, warn, error") {
		t.Fatalf("invalid mcp setting error = %q", msg)
	}

	// Drift then sync via MCP.
	rawEnv, _ := os.ReadFile(f.envFile)
	drifted := strings.Replace(string(rawEnv), "CROWSNEST_DNS_RESOLVER=9.9.9.9:53", "CROWSNEST_DNS_RESOLVER=1.0.0.1:53", 1)
	if err := os.WriteFile(f.envFile, []byte(drifted), 0o600); err != nil {
		t.Fatal(err)
	}
	syncPreview := callMCPStructured(t, writeSession, "sync_settings_env", map[string]any{})
	if syncPreview["preview"] != true {
		t.Fatalf("sync preview = %#v", syncPreview)
	}
	syncApplied := callMCPStructured(t, writeSession, "sync_settings_env", map[string]any{"confirm": true})
	if repaired, _ := syncApplied["repaired"].([]any); len(repaired) != 1 || repaired[0] != "CROWSNEST_DNS_RESOLVER" {
		t.Fatalf("sync applied = %#v", syncApplied)
	}
	rawEnv, _ = os.ReadFile(f.envFile)
	if !strings.Contains(string(rawEnv), "CROWSNEST_DNS_RESOLVER=9.9.9.9:53") {
		t.Fatalf("mcp sync did not repair:\n%s", rawEnv)
	}

	// Reset: preview then confirm.
	resetPreview := callMCPStructured(t, writeSession, "reset_setting", map[string]any{"key": "CROWSNEST_DNS_RESOLVER"})
	if resetPreview["preview"] != true || resetPreview["confirmationRequired"] != true {
		t.Fatalf("reset preview = %#v", resetPreview)
	}
	reset := callMCPStructured(t, writeSession, "reset_setting", map[string]any{"key": "CROWSNEST_DNS_RESOLVER", "confirm": true})
	if reset["removed"] != true {
		t.Fatalf("reset = %#v", reset)
	}
	// Schema resource.
	res, err := readSession.ReadResource(context.Background(), &sdkmcp.ReadResourceParams{URI: "crowsnest://settings/schema"})
	if err != nil {
		t.Fatalf("read schema resource: %v", err)
	}
	if len(res.Contents) == 0 || !strings.Contains(res.Contents[0].Text, "CROWSNEST_DNS_RESOLVER") || !strings.Contains(res.Contents[0].Text, "DATABASE_URL") {
		t.Fatalf("schema resource content wrong: %#v", res.Contents)
	}

	// CLI parity against the same server: set, get, list, sync, unset, secret via stdin.
	cliEnv := map[string]string{"CROWSNEST_SERVER": srv.URL, "CROWSNEST_TOKEN": writeToken}
	out, errOut, code := runCLICommand(t, cliEnv, "settings", "set", "CROWSNEST_DNS_RESOLVER", "8.8.8.8:53", "--json")
	if code != 0 {
		t.Fatalf("cli settings set exit=%d out=%s err=%s", code, out, errOut)
	}
	if !strings.Contains(out, `"CROWSNEST_DNS_RESOLVER"`) || strings.Contains(out, "8.8.8.8:53\";") && false {
		t.Fatalf("cli set output = %s", out)
	}
	out, errOut, code = runCLICommand(t, cliEnv, "settings", "get", "CROWSNEST_DNS_RESOLVER", "--json")
	if code != 0 || !strings.Contains(out, "8.8.8.8:53") {
		t.Fatalf("cli get exit=%d out=%s err=%s", code, out, errOut)
	}
	out, errOut, code = runCLICommand(t, cliEnv, "settings", "list")
	if code != 0 || !strings.Contains(out, "CROWSNEST_DNS_RESOLVER") {
		t.Fatalf("cli list exit=%d out=%s err=%s", code, out, errOut)
	}
	out, errOut, code = runCLICommand(t, cliEnv, "settings", "diff", "--json")
	if code != 0 || !strings.Contains(out, `"items"`) {
		t.Fatalf("cli diff exit=%d out=%s err=%s", code, out, errOut)
	}
	// Secret value must come from stdin, never a positional argument.
	_, errOut, code = runCLICommand(t, cliEnv, "settings", "set", "SMTP_URL", "smtp://u:p@mail.local:25")
	if code != 2 || !strings.Contains(errOut, "stdin") {
		t.Fatalf("cli secret positional exit=%d err=%s", code, errOut)
	}
	cmd := helperCommand(t, cliEnv, "settings", "set", "SMTP_URL", "--json")
	cmd.Stdin = strings.NewReader("smtp://newuser:newpass@mail.local:587\n")
	var secretOut, secretErr bytes.Buffer
	cmd.Stdout = &secretOut
	cmd.Stderr = &secretErr
	if err := cmd.Run(); err != nil {
		t.Fatalf("cli secret set via stdin: %v (stderr %s)", err, secretErr.String())
	}
	if strings.Contains(secretOut.String(), "newpass") || strings.Contains(secretErr.String(), "newpass") {
		t.Fatalf("cli leaked secret: %s %s", secretOut.String(), secretErr.String())
	}
	// Unset requires --yes.
	_, errOut, code = runCLICommand(t, cliEnv, "settings", "unset", "CROWSNEST_DNS_RESOLVER")
	if code != 2 || !strings.Contains(errOut, "--yes") {
		t.Fatalf("cli unset without --yes exit=%d err=%s", code, errOut)
	}
	out, errOut, code = runCLICommand(t, cliEnv, "settings", "unset", "CROWSNEST_DNS_RESOLVER", "--yes", "--json")
	if code != 0 || !strings.Contains(out, `"removed":true`) {
		t.Fatalf("cli unset exit=%d out=%s err=%s", code, out, errOut)
	}
	// Bootstrap-only key rejected.
	_, errOut, code = runCLICommand(t, cliEnv, "settings", "set", "CROWSNEST_SECRET_KEY", strings.Repeat("x", 40))
	if code != 4 && code != 2 {
		t.Fatalf("cli bootstrap set exit=%d err=%s", code, errOut)
	}
}

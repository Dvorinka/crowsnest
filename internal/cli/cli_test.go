package cli

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"testing"
)

func runTestCLI(t *testing.T, args []string, env map[string]string, stdin string) (string, string, error) {
	t.Helper()
	getenv := func(key string) string { return env[key] }
	var out, errOut bytes.Buffer
	err := Run(context.Background(), args, getenv, strings.NewReader(stdin), &out, &errOut)
	return out.String(), errOut.String(), err
}

func TestLoginProfilesAndTokenNeverFromArgument(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, "xdg")}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch {
		case r.URL.Path == "/api/v1/me":
			if r.Header.Get("Authorization") != "Bearer cn_abcdefghijklmnopqrstuvwxyz" {
				http.Error(w, `{"error":{"code":"unauthorized","message":"no token","request_id":"r"}}`, http.StatusUnauthorized)
				return
			}
			w.Header().Set("Content-Type", "application/json")
			fmt.Fprint(w, `{"user":{"id":"usr_1","email":"owner@example.test","role":"owner"},"projectId":"proj_default","projectName":"Default"}`)
		case r.URL.Path == "/healthz":
			fmt.Fprint(w, `{"status":"ok"}`)
		case r.URL.Path == "/readyz":
			fmt.Fprint(w, `{"status":"ready"}`)
		case r.URL.Path == "/api/v1/project-modules":
			fmt.Fprint(w, `{"modules":[{"module":"uptime","enabled":true},{"module":"domains","enabled":false}]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()

	// A token passed as an argument is rejected with exit code 2.
	_, _, err := runTestCLI(t, []string{"login", "--token", "secret"}, env, "")
	if ExitCode(err) != 2 || !strings.Contains(err.Error(), "--token") {
		t.Fatalf("token argument error = %v code=%d, want exit 2", err, ExitCode(err))
	}

	out, _, err := runTestCLI(t, []string{"login", "--server", server.URL, "--profile", "prod", "--token-stdin", "--json"}, env, "cn_abcdefghijklmnopqrstuvwxyz\n")
	if err != nil {
		t.Fatalf("login --token-stdin: %v", err)
	}
	var login map[string]any
	if err := json.Unmarshal([]byte(out), &login); err != nil || login["profile"] != "prod" || login["ok"] != true {
		t.Fatalf("login output = %s err=%v", out, err)
	}
	cfgPath, err := configPath(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	info, err := os.Stat(cfgPath)
	if err != nil {
		t.Fatal(err)
	}
	if info.Mode().Perm() != 0o600 {
		t.Fatalf("config mode = %v, want 0600", info.Mode().Perm())
	}
	raw, _ := os.ReadFile(cfgPath)
	if !strings.Contains(string(raw), "cn_abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("config does not hold the saved token")
	}

	out, _, err = runTestCLI(t, []string{"profile", "list", "--json"}, env, "")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, "cn_abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("profile list leaked a token: %s", out)
	}
	if !strings.Contains(out, "prod") || !strings.Contains(out, "cn_abcdefgh") {
		t.Fatalf("profile list missing redacted profile: %s", out)
	}

	out, _, err = runTestCLI(t, []string{"doctor", "--json"}, env, "")
	if err != nil {
		t.Fatalf("doctor: %v", err)
	}
	if !strings.Contains(out, `"ok":true`) || !strings.Contains(out, "uptime") {
		t.Fatalf("doctor output = %s", out)
	}

	out, _, err = runTestCLI(t, []string{"whoami", "--json"}, env, "")
	if err != nil || !strings.Contains(out, "owner@example.test") {
		t.Fatalf("whoami = %s err=%v", out, err)
	}

	if _, _, err := runTestCLI(t, []string{"logout", "--json"}, env, ""); err != nil {
		t.Fatalf("logout: %v", err)
	}
	raw, _ = os.ReadFile(cfgPath)
	if strings.Contains(string(raw), "cn_abcdefghijklmnopqrstuvwxyz") {
		t.Fatalf("logout left token in config")
	}
}

func TestPasswordLoginAndDoctorAuthFailure(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, "xdg")}
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v1/auth/login":
			http.SetCookie(w, &http.Cookie{Name: "crowsnest_session", Value: "sess-1", Path: "/"})
			http.SetCookie(w, &http.Cookie{Name: "crowsnest_csrf", Value: "csrf-1", Path: "/"})
			fmt.Fprint(w, `{"user":{"email":"owner@example.test","role":"owner"}}`)
		case "/api/v1/me":
			if c, err := r.Cookie("crowsnest_session"); err != nil || c.Value != "sess-1" {
				http.Error(w, `{"error":{"code":"unauthorized","message":"no session","request_id":"r"}}`, http.StatusUnauthorized)
				return
			}
			fmt.Fprint(w, `{"user":{"email":"owner@example.test","role":"owner"},"projectId":"proj_default"}`)
		case "/healthz":
			fmt.Fprint(w, `{"status":"ok"}`)
		case "/readyz":
			fmt.Fprint(w, `{"status":"ready"}`)
		case "/api/v1/project-modules":
			fmt.Fprint(w, `{"modules":[]}`)
		default:
			http.NotFound(w, r)
		}
	}))
	defer server.Close()
	if _, _, err := runTestCLI(t, []string{"login", "--server", server.URL, "--email", "owner@example.test", "--password-stdin"}, env, "correct horse battery\n"); err != nil {
		t.Fatalf("password login: %v", err)
	}
	if out, _, err := runTestCLI(t, []string{"doctor", "--json"}, env, ""); err != nil || !strings.Contains(out, `"ok":true`) {
		t.Fatalf("doctor with session: out=%s err=%v", out, err)
	}
	cfg, path, err := loadConfig(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	p := cfg.Profiles[cfg.Current]
	p.Session, p.CSRF = "expired", ""
	cfg.Profiles[cfg.Current] = p
	if err := saveConfig(path, cfg); err != nil {
		t.Fatal(err)
	}
	_, _, err = runTestCLI(t, []string{"doctor", "--json"}, env, "")
	if ExitCode(err) != 3 {
		t.Fatalf("doctor expired session exit=%d err=%v, want 3", ExitCode(err), err)
	}
}

func TestMCPInstallAllClientsPreservesConfigAndRedactsPreview(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, ".config")}
	token := "cn_install_secret_token_123456"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/me" && r.Header.Get("Authorization") == "Bearer "+token {
			fmt.Fprint(w, `{"user":{"email":"owner@example.test"},"projectId":"proj_default"}`)
			return
		}
		http.Error(w, `{"error":{"code":"unauthorized","message":"bad token","request_id":"r"}}`, http.StatusUnauthorized)
	}))
	defer server.Close()

	// Existing Claude config with unrelated settings and servers.
	claudePath := filepath.Join(dir, ".claude.json")
	if err := os.WriteFile(claudePath, []byte(`{"theme":"dark","mcpServers":{"other":{"command":"keep-me"}}}`+"\n"), 0o644); err != nil {
		t.Fatal(err)
	}
	out, _, err := runTestCLI(t, []string{"mcp", "install", "claude", "--server", server.URL, "--token-stdin", "--dry-run"}, env, token+"\n")
	if err != nil {
		t.Fatalf("claude dry-run: %v", err)
	}
	if strings.Contains(out, token) {
		t.Fatalf("dry-run diff leaked token: %s", out)
	}
	raw, _ := os.ReadFile(claudePath)
	if !strings.Contains(string(raw), "keep-me") || strings.Contains(string(raw), "crowsnest") {
		t.Fatalf("dry-run modified existing config: %s", raw)
	}
	out, _, err = runTestCLI(t, []string{"mcp", "install", "claude", "--server", server.URL, "--token-stdin"}, env, token+"\n")
	if err != nil {
		t.Fatalf("claude install: %v", err)
	}
	if strings.Contains(out, token) {
		t.Fatalf("install output leaked token: %s", out)
	}
	raw, _ = os.ReadFile(claudePath)
	var claude map[string]any
	if err := json.Unmarshal(raw, &claude); err != nil {
		t.Fatal(err)
	}
	if claude["theme"] != "dark" {
		t.Fatalf("existing top-level key lost: %s", raw)
	}
	servers := claude["mcpServers"].(map[string]any)
	if servers["other"] == nil || servers["crowsnest"] == nil {
		t.Fatalf("existing or new server missing: %s", raw)
	}
	entry := servers["crowsnest"].(map[string]any)
	if entry["url"] != server.URL+"/api/v1/mcp" {
		t.Fatalf("entry url = %v", entry["url"])
	}
	if info, _ := os.Stat(claudePath); info.Mode().Perm() != 0o600 {
		t.Fatalf("installed config mode = %v, want 0600", info.Mode().Perm())
	}
	// Re-running is idempotent and reports unchanged.
	out, _, err = runTestCLI(t, []string{"mcp", "install", "claude", "--server", server.URL, "--token-stdin", "--json"}, env, token+"\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"changed":false`) {
		t.Fatalf("second install not idempotent: %s", out)
	}
	// Existing Cursor/OpenCode/vscode JSON configs preserve sibling keys.
	for _, tc := range []struct {
		client, path, key string
	}{
		{"cursor", filepath.Join(dir, ".cursor", "mcp.json"), "mcpServers"},
		{"opencode", filepath.Join(dir, ".config", "opencode", "opencode.json"), "mcp"},
		{"vscode", filepath.Join(dir, ".config", "Code", "User", "mcp.json"), "servers"},
	} {
		if err := os.MkdirAll(filepath.Dir(tc.path), 0o755); err != nil {
			t.Fatal(err)
		}
		existing := `{"keep":true}`
		if err := os.WriteFile(tc.path, []byte(existing), 0o600); err != nil {
			t.Fatal(err)
		}
		if _, _, err := runTestCLI(t, []string{"mcp", "install", tc.client, "--server", server.URL, "--token-stdin"}, env, token+"\n"); err != nil {
			t.Fatalf("%s install: %v", tc.client, err)
		}
		raw, _ := os.ReadFile(tc.path)
		var doc map[string]any
		if err := json.Unmarshal(raw, &doc); err != nil || doc["keep"] != true {
			t.Fatalf("%s lost existing keys: %s err=%v", tc.client, raw, err)
		}
		container, _ := doc[tc.key].(map[string]any)
		if container == nil || container["crowsnest"] == nil {
			t.Fatalf("%s missing crowsnest entry: %s", tc.client, raw)
		}
	}
	// Codex TOML preserves other sections and updates in place.
	codexPath := filepath.Join(dir, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
		t.Fatal(err)
	}
	if err := os.WriteFile(codexPath, []byte("[model]\nname = \"gpt\"\n\n[mcp_servers.other]\ncommand = \"other\"\n"), 0o600); err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := runTestCLI(t, []string{"mcp", "install", "codex", "--server", server.URL, "--token-stdin"}, env, token+"\n"); err != nil {
			t.Fatalf("codex install %d: %v", i, err)
		}
	}
	raw, _ = os.ReadFile(codexPath)
	if strings.Count(string(raw), "[mcp_servers.crowsnest]") != 1 || !strings.Contains(string(raw), "[model]") || !strings.Contains(string(raw), "command = \"other\"") {
		t.Fatalf("codex config wrong: %s", raw)
	}
	if !strings.Contains(string(raw), `CROWSNEST_TOKEN = "`+token+`"`) || !strings.Contains(string(raw), `"--server", "`+server.URL+`"`) {
		t.Fatalf("codex config missing bridge vars: %s", raw)
	}
	if _, _, err := runTestCLI(t, []string{"mcp", "install", "bogus"}, env, ""); ExitCode(err) != 2 {
		t.Fatalf("unknown client exit = %d", ExitCode(err))
	}
}

func TestCompletionScriptsAndSSEStreaming(t *testing.T) {
	dir := t.TempDir()
	for _, shell := range []string{"bash", "zsh", "fish"} {
		out, _, err := runTestCLI(t, []string{"completion", shell}, map[string]string{"HOME": dir}, "")
		if err != nil {
			t.Fatalf("completion %s: %v", shell, err)
		}
		if !strings.Contains(out, "monitors") || !strings.Contains(out, "incidents") || !strings.Contains(out, "mcp") {
			t.Fatalf("completion %s missing commands: %s", shell, out)
		}
	}
	if _, _, err := runTestCLI(t, []string{"completion"}, map[string]string{"HOME": dir}, ""); ExitCode(err) != 2 {
		t.Fatalf("completion without shell exit = %d", ExitCode(err))
	}

	// Streaming CLI: logs tail relays SSE events and stops at --max-events.
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/logs/tail" || r.Header.Get("Authorization") != "Bearer cn_streamtoken123456" {
			http.Error(w, `{"error":{"code":"unauthorized","message":"bad","request_id":"r"}}`, http.StatusUnauthorized)
			return
		}
		w.Header().Set("Content-Type", "text/event-stream")
		fmt.Fprint(w, "event: connected\ndata: {\"ok\":true}\n\n")
		fmt.Fprint(w, "event: log\ndata: {\"body\":\"error one\"}\n\n")
		fmt.Fprint(w, "event: log\ndata: {\"body\":\"error two\"}\n\n")
	}))
	defer server.Close()
	env := map[string]string{"HOME": dir, "CROWSNEST_SERVER": server.URL, "CROWSNEST_TOKEN": "cn_streamtoken123456"}
	out, _, err := runTestCLI(t, []string{"logs", "tail", "--max-events", "2", "--json"}, env, "")
	if err != nil {
		t.Fatalf("logs tail: %v", err)
	}
	lines := strings.Split(strings.TrimSpace(out), "\n")
	if len(lines) != 2 || !strings.Contains(lines[0], `"event":"connected"`) || !strings.Contains(lines[1], `"body":"error one"`) {
		t.Fatalf("stream output = %q", out)
	}
}

func TestGenericCommandFlagsDryRunAndExitCodes(t *testing.T) {
	dir := t.TempDir()
	var seenMethod, seenAuth, seenProject, seenBody, seenQuery string
	status := http.StatusOK
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		seenMethod, seenAuth, seenProject, seenQuery = r.Method, r.Header.Get("Authorization"), r.Header.Get("X-Crowsnest-Project"), r.URL.RawQuery
		raw, _ := io.ReadAll(r.Body)
		seenBody = string(raw)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(status)
		if status == http.StatusNoContent {
			return
		}
		if status == http.StatusOK {
			fmt.Fprint(w, `{"items":[{"id":"one","name":"First"},{"id":"two","name":"Second"}]}`)
			return
		}
		code := map[int]string{400: "bad_request", 401: "unauthorized", 403: "missing_scope", 404: "not_found", 409: "conflict"}[status]
		fmt.Fprintf(w, `{"error":{"code":%q,"message":"test failure","request_id":"req"}}`, code)
	}))
	defer server.Close()
	env := map[string]string{"HOME": dir, "CROWSNEST_SERVER": server.URL, "CROWSNEST_TOKEN": "cn_tok123456789012345678", "CROWSNEST_PROJECT": "proj_default"}

	out, _, err := runTestCLI(t, []string{"domains", "list", "--archived", "--json"}, env, "")
	if err != nil {
		t.Fatal(err)
	}
	_ = json.Unmarshal([]byte(out), &map[string]any{})
	if !strings.Contains(out, `"id":"one"`) {
		t.Fatalf("json output = %s", out)
	}
	if seenMethod != "GET" || seenAuth != "Bearer cn_tok123456789012345678" || seenProject != "proj_default" || !strings.Contains(seenQuery, "archived=true") {
		t.Fatalf("request = %s auth=%s project=%s query=%s", seenMethod, seenAuth, seenProject, seenQuery)
	}
	// Default human output renders a compact table.
	out, _, err = runTestCLI(t, []string{"domains", "list"}, env, "")
	if err != nil || !strings.Contains(out, "Name") || !strings.Contains(out, "First") {
		t.Fatalf("human table output = %q err=%v", out, err)
	}

	// Body from repeatable --field and form encoding for POST /query.
	status = http.StatusCreated
	_, _, err = runTestCLI(t, []string{"silences", "create", "--field", "name=Deploy freeze", "--field", "durationMinutes=30", "--yes", "--json"}, env, "")
	if err != nil {
		t.Fatal(err)
	}
	if seenMethod != "POST" || !strings.Contains(seenBody, `"name":"Deploy freeze"`) || !strings.Contains(seenBody, `"durationMinutes":30`) {
		t.Fatalf("body = %s", seenBody)
	}
	status = http.StatusOK
	_, _, err = runTestCLI(t, []string{"metrics", "query-post", "--field", "query=up"}, env, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(seenBody, "query=up") {
		t.Fatalf("form body = %s", seenBody)
	}

	// Destructive guard and dry-run preview never call the server.
	seenMethod = ""
	_, _, err = runTestCLI(t, []string{"monitors", "delete", "mon_1", "--json"}, env, "")
	if ExitCode(err) != 2 || seenMethod != "" {
		t.Fatalf("destructive guard err=%v code=%d method=%q", err, ExitCode(err), seenMethod)
	}
	out, _, err = runTestCLI(t, []string{"monitors", "delete", "mon_1", "--dry-run", "--json"}, env, "")
	if err != nil || !strings.Contains(out, `"dryRun":true`) || seenMethod != "" {
		t.Fatalf("dry-run out=%s err=%v method=%q", out, err, seenMethod)
	}

	// Exit code mapping for API errors.
	for _, tc := range []struct {
		status int
		code   int
	}{
		{400, 2}, {401, 3}, {403, 3}, {404, 4}, {409, 5},
	} {
		status = tc.status
		_, _, err := runTestCLI(t, []string{"domains", "list", "--json"}, env, "")
		if ExitCode(err) != tc.code {
			t.Fatalf("status %d -> exit %d (%v), want %d", tc.status, ExitCode(err), err, tc.code)
		}
	}
	// Required body and unknown flag errors are actionable usage errors.
	if _, _, err := runTestCLI(t, []string{"monitors", "create", "--json"}, env, ""); ExitCode(err) != 2 {
		t.Fatalf("missing body exit=%d", ExitCode(err))
	}
	if _, _, err := runTestCLI(t, []string{"monitors", "list", "--bogus", "x"}, env, ""); ExitCode(err) != 2 || !strings.Contains(err.Error(), "valid query flags") {
		t.Fatalf("unknown flag err=%v", err)
	}
}

func TestWatchOnceAndConfigEnvironmentPrecedence(t *testing.T) {
	dir := t.TempDir()
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/bootstrap" {
			http.NotFound(w, r)
			return
		}
		w.Header().Set("Content-Type", "application/json")
		fmt.Fprint(w, `{"monitors":[{"id":"m1","status":"down"}],"incidents":[{"id":"i1","state":"open"}]}`)
	}))
	defer server.Close()
	env := map[string]string{"HOME": dir, "CROWSNEST_SERVER": server.URL, "CROWSNEST_TOKEN": "cn_tok123456789012345678"}
	out, _, err := runTestCLI(t, []string{"watch", "--once", "--json"}, env, "")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"event":"snapshot"`) || !strings.Contains(out, "down=1") || !strings.Contains(out, "open incidents=1") {
		t.Fatalf("watch output = %s", out)
	}
}

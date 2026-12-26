package cli

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/http/httptest"
	"os"
	"path/filepath"
	"strings"
	"sync"
	"sync/atomic"
	"testing"
	"time"
)

type signalWriter struct {
	mu    sync.Mutex
	buf   strings.Builder
	once  sync.Once
	wrote chan struct{}
}

func (w *signalWriter) Write(p []byte) (int, error) {
	w.mu.Lock()
	_, _ = w.buf.Write(p)
	w.mu.Unlock()
	w.once.Do(func() { close(w.wrote) })
	return len(p), nil
}

func (w *signalWriter) String() string {
	w.mu.Lock()
	defer w.mu.Unlock()
	return w.buf.String()
}

func TestMCPInstallSafeSummaryProjectPrecedenceAndRotation(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, ".config")}
	token1 := "cn_first_install_secret_123456"
	token2 := "cn_rotated_install_secret_7890"
	token3 := "cn_stdin_precedence_secret_2468"
	tokenOld := "cn_old_saved_secret_000000"
	unrelated := "UNRELATED_CONFIG_SECRET_VALUE"
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/me" {
			http.NotFound(w, r)
			return
		}
		auth := r.Header.Get("Authorization")
		if auth != "Bearer "+token1 && auth != "Bearer "+token2 && auth != "Bearer "+token3 {
			http.Error(w, `{"error":{"code":"unauthorized","message":"bad token","request_id":"r"}}`, http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"user":{"id":"usr_1","email":"owner@example.test","role":"owner"},"projectId":"proj_default"}`)
	}))
	defer server.Close()

	claudePath := filepath.Join(dir, ".claude.json")
	existing := `{"theme":"dark","unrelatedCredential":"` + unrelated + `","mcpServers":{"other":{"command":"keep-me","env":{"API_KEY":"` + unrelated + `"}}}}` + "\n"
	if err := os.WriteFile(claudePath, []byte(existing), 0o644); err != nil {
		t.Fatal(err)
	}
	// Explicit --project wins over the environment and the saved profile.
	envWithNoise := map[string]string{
		"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, ".config"),
		"CROWSNEST_SERVER": server.URL, "CROWSNEST_PROJECT": "proj_env", "CROWSNEST_TOKEN": tokenOld,
	}
	out, _, err := runTestCLI(t, []string{"mcp", "install", "claude", "--token-stdin", "--project", "proj_flag", "--dry-run"}, envWithNoise, token1+"\n")
	if err != nil {
		t.Fatalf("claude dry-run: %v", err)
	}
	for _, secret := range []string{unrelated, token1, token2, token3, tokenOld, "keep-me", existing} {
		if strings.Contains(out, secret) {
			t.Fatalf("dry-run summary leaked %q: %s", secret, out)
		}
	}
	for _, want := range []string{"entry: mcpServers.crowsnest", "action: add", "project: proj_flag", "credential: Authorization: Bearer = cn_REDACTED (new)"} {
		if !strings.Contains(out, want) {
			t.Fatalf("dry-run summary missing %q: %s", want, out)
		}
	}
	if raw, _ := os.ReadFile(claudePath); string(raw) != existing {
		t.Fatalf("dry-run modified config: %s", raw)
	}
	// JSON dry-run has a safe summary and no unrelated/config echo.
	stdout, _, err := runTestCLI(t, []string{"mcp", "install", "claude", "--token-stdin", "--project", "proj_flag", "--dry-run", "--json"}, envWithNoise, token1+"\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(stdout, unrelated) || strings.Contains(stdout, token1) || strings.Contains(stdout, `"diff"`) {
		t.Fatalf("JSON dry-run leaked or kept whole-file diff: %s", stdout)
	}
	var dry map[string]any
	if err := json.Unmarshal([]byte(stdout), &dry); err != nil || dry["dryRun"] != true || dry["changed"] != true || !strings.Contains(fmt.Sprint(dry["summary"]), "action: add") {
		t.Fatalf("JSON dry-run payload = %s err=%v", stdout, err)
	}

	// Normal install preserves unrelated config and writes the explicit project header.
	out, _, err = runTestCLI(t, []string{"mcp", "install", "claude", "--token-stdin", "--project", "proj_flag"}, envWithNoise, token1+"\n")
	if err != nil {
		t.Fatalf("claude install: %v", err)
	}
	if strings.Contains(out, unrelated) || strings.Contains(out, token1) {
		t.Fatalf("install output leaked: %s", out)
	}
	raw, _ := os.ReadFile(claudePath)
	var doc map[string]any
	if err := json.Unmarshal(raw, &doc); err != nil {
		t.Fatal(err)
	}
	if doc["theme"] != "dark" || doc["unrelatedCredential"] != unrelated {
		t.Fatalf("existing top-level config lost: %s", raw)
	}
	entry := doc["mcpServers"].(map[string]any)["crowsnest"].(map[string]any)
	headers := entry["headers"].(map[string]any)
	if entry["url"] != server.URL+"/api/v1/mcp" || headers["Authorization"] != "Bearer "+token1 || headers["X-Crowsnest-Project"] != "proj_flag" {
		t.Fatalf("entry wrong: %#v", entry)
	}
	if info, _ := os.Stat(claudePath); info.Mode().Perm() != 0o600 {
		t.Fatalf("installed config mode = %v, want 0600", info.Mode().Perm())
	}

	// Repeat install is a no-op with the same summary and no credential leak.
	before := string(raw)
	out, _, err = runTestCLI(t, []string{"mcp", "install", "claude", "--token-stdin", "--project", "proj_flag", "--json"}, envWithNoise, token1+"\n")
	if err != nil {
		t.Fatal(err)
	}
	if !strings.Contains(out, `"changed":false`) || !strings.Contains(out, "action: unchanged") || strings.Contains(out, token1) {
		t.Fatalf("repeat install output = %s", out)
	}
	if after, _ := os.ReadFile(claudePath); string(after) != before {
		t.Fatalf("repeat install rewrote config")
	}

	// Rotation updates the credential without echoing either token.
	out, _, err = runTestCLI(t, []string{"mcp", "install", "claude", "--token-stdin", "--project", "proj_flag"}, envWithNoise, token2+"\n")
	if err != nil {
		t.Fatalf("rotation install: %v", err)
	}
	if strings.Contains(out, token1) || strings.Contains(out, token2) || !strings.Contains(out, "(rotated)") {
		t.Fatalf("rotation output not safe: %s", out)
	}
	raw, _ = os.ReadFile(claudePath)
	if !strings.Contains(string(raw), token2) || strings.Contains(string(raw), token1) {
		t.Fatalf("rotation did not replace token: %s", raw)
	}

	// Saved profile supplies server/project when --token-stdin has no flags, and stdin wins over environment token.
	cfg, cfgPath, err := loadConfig(func(k string) string { return env[k] })
	if err != nil {
		t.Fatal(err)
	}
	cfg.Profiles["prod"] = Profile{Server: server.URL, Token: tokenOld, Project: "proj_saved"}
	cfg.Current = "prod"
	if err := saveConfig(cfgPath, cfg); err != nil {
		t.Fatal(err)
	}
	profileEnv := map[string]string{"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, ".config"), "CROWSNEST_TOKEN": tokenOld}
	out, _, err = runTestCLI(t, []string{"mcp", "install", "cursor", "--profile", "prod", "--token-stdin"}, profileEnv, token3+"\n")
	if err != nil {
		t.Fatalf("profile token-stdin install: %v", err)
	}
	if strings.Contains(out, tokenOld) || strings.Contains(out, token3) || !strings.Contains(out, "project: proj_saved") || !strings.Contains(out, "endpoint: "+server.URL+"/api/v1/mcp") {
		t.Fatalf("profile precedence output = %s", out)
	}
	cursorRaw, _ := os.ReadFile(filepath.Join(dir, ".cursor", "mcp.json"))
	var cursorDoc map[string]any
	if err := json.Unmarshal(cursorRaw, &cursorDoc); err != nil {
		t.Fatal(err)
	}
	cursorEntry := cursorDoc["mcpServers"].(map[string]any)["crowsnest"].(map[string]any)
	cursorHeaders := cursorEntry["headers"].(map[string]any)
	if cursorHeaders["Authorization"] != "Bearer "+token3 || cursorHeaders["X-Crowsnest-Project"] != "proj_saved" {
		t.Fatalf("saved profile project/token precedence wrong: %#v", cursorEntry)
	}

	// Codex TOML uses a CLI flag for project, preserves unrelated TOML secrets, and redacts the summary.
	codexPath := filepath.Join(dir, ".codex", "config.toml")
	if err := os.MkdirAll(filepath.Dir(codexPath), 0o755); err != nil {
		t.Fatal(err)
	}
	codexExisting := "[model]\nname = \"gpt\"\napi_key = \"" + unrelated + "\"\n\n[mcp_servers.other]\ncommand = \"other\"\n"
	if err := os.WriteFile(codexPath, []byte(codexExisting), 0o600); err != nil {
		t.Fatal(err)
	}
	out, _, err = runTestCLI(t, []string{"mcp", "install", "codex", "--server", server.URL, "--token-stdin", "--project", "proj_codex", "--dry-run", "--json"}, env, token1+"\n")
	if err != nil {
		t.Fatalf("codex dry-run: %v", err)
	}
	if strings.Contains(out, unrelated) || strings.Contains(out, token1) || strings.Contains(out, `"diff"`) {
		t.Fatalf("codex JSON dry-run leaked: %s", out)
	}
	for i := 0; i < 2; i++ {
		if _, _, err := runTestCLI(t, []string{"mcp", "install", "codex", "--server", server.URL, "--token-stdin", "--project", "proj_codex"}, env, token1+"\n"); err != nil {
			t.Fatalf("codex install %d: %v", i, err)
		}
	}
	codexRaw, _ := os.ReadFile(codexPath)
	codexText := string(codexRaw)
	if strings.Count(codexText, "[mcp_servers.crowsnest]") != 1 || !strings.Contains(codexText, unrelated) || !strings.Contains(codexText, `"--project", "proj_codex"`) || !strings.Contains(codexText, `CROWSNEST_TOKEN = "`+token1+`"`) {
		t.Fatalf("codex config wrong: %s", codexText)
	}
	out, _, err = runTestCLI(t, []string{"mcp", "install", "codex", "--server", server.URL, "--token-stdin", "--project", "proj_codex"}, env, token2+"\n")
	if err != nil {
		t.Fatal(err)
	}
	if strings.Contains(out, token1) || strings.Contains(out, token2) || strings.Contains(out, unrelated) || !strings.Contains(out, "entry: [mcp_servers.crowsnest]") || !strings.Contains(out, "(rotated)") {
		t.Fatalf("codex rotation summary = %s", out)
	}

	// Invalid existing config errors without echoing its contents or replacing the file.
	badPath := filepath.Join(dir, ".cursor", "mcp.json")
	badContent := `{"secret":"` + unrelated + `",` + "\n"
	if err := os.WriteFile(badPath, []byte(badContent), 0o600); err != nil {
		t.Fatal(err)
	}
	out, errOut, err := runTestCLI(t, []string{"mcp", "install", "cursor", "--server", server.URL, "--token-stdin", "--project", "proj_flag"}, env, token1+"\n")
	if ExitCode(err) != 1 {
		t.Fatalf("invalid config exit=%d err=%v", ExitCode(err), err)
	}
	combined := out + errOut + err.Error()
	if strings.Contains(combined, unrelated) || strings.Contains(combined, token1) {
		t.Fatalf("invalid config error leaked content: %s", combined)
	}
	if raw, _ := os.ReadFile(badPath); string(raw) != badContent {
		t.Fatalf("invalid config was modified: %s", raw)
	}
}

func TestTokenArgumentsRejectedBeforeSpecialDispatchAndNoProfileChanges(t *testing.T) {
	dir := t.TempDir()
	env := map[string]string{"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, ".config")}
	synthetic := "cn_synthetic_token_value_should_never_echo"
	for _, args := range [][]string{
		{"help", "--token", synthetic},
		{"help", "domains", "--token=" + synthetic},
		{"profile", "list", "--token", synthetic},
		{"profile", "use", synthetic, "--token", synthetic},
		{"mcp", "install", "claude", "--token", synthetic},
		{"mcp", "--token=" + synthetic},
		{"completion", "bash", "--token", synthetic},
	} {
		out, errOut, err := runTestCLI(t, args, env, "")
		if ExitCode(err) != 2 || err == nil || !strings.Contains(err.Error(), "--token") {
			t.Fatalf("args %v exit=%d err=%v", args, ExitCode(err), err)
		}
		if strings.Contains(out+errOut+err.Error(), synthetic) {
			t.Fatalf("args %v echoed synthetic token: out=%s err=%s", args, out, errOut+err.Error())
		}
	}
	cfgDir := filepath.Join(dir, ".config", "crowsnest")
	if _, err := os.Stat(cfgDir); !errors.Is(err, os.ErrNotExist) {
		t.Fatalf("rejected token args created profile config dir: %v", err)
	}
	// Existing profile config stays byte-for-byte unchanged.
	if err := os.MkdirAll(cfgDir, 0o700); err != nil {
		t.Fatal(err)
	}
	cfgPath := filepath.Join(cfgDir, "config.json")
	sentinel := `{"currentProfile":"prod","profiles":{"prod":{"server":"https://example.test","token":"cn_existing_profile_token_1234"}}}` + "\n"
	if err := os.WriteFile(cfgPath, []byte(sentinel), 0o600); err != nil {
		t.Fatal(err)
	}
	for _, args := range [][]string{
		{"profile", "use", "prod", "--token", synthetic},
		{"profile", "remove", "prod", "--token", synthetic},
		{"mcp", "install", "codex", "--token", synthetic},
	} {
		_, _, err := runTestCLI(t, args, env, "")
		if ExitCode(err) != 2 || strings.Contains(err.Error(), synthetic) {
			t.Fatalf("args %v err=%v", args, err)
		}
	}
	if raw, _ := os.ReadFile(cfgPath); string(raw) != sentinel {
		t.Fatalf("profile config changed: %s", raw)
	}
	// --token-stdin is still accepted by the guard and by mcp install.
	if err := rejectTokenArgs([]string{"login", "--token-stdin"}); err != nil {
		t.Fatalf("--token-stdin rejected: %v", err)
	}
	if err := rejectTokenArgs([]string{"--token=" + synthetic}); err == nil {
		t.Fatalf("--token= synthetic was not rejected")
	}
}

func TestLoginRejectsInvalidMePayloadWithoutPersisting(t *testing.T) {
	token := "cn_login_invalid_payload_secret_1234"
	for _, body := range []string{"null", "[]", `{}`, `{"user":null}`, `{"user":[]}`, `not-json`} {
		t.Run(body, func(t *testing.T) {
			dir := t.TempDir()
			env := map[string]string{"HOME": dir, "XDG_CONFIG_HOME": filepath.Join(dir, ".config")}
			server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
				w.Header().Set("Content-Type", "application/json")
				fmt.Fprint(w, body)
			}))
			defer server.Close()
			out, errOut, err := runTestCLI(t, []string{"login", "--server", server.URL, "--profile", "prod", "--token-stdin", "--json"}, env, token+"\n")
			if err == nil || !strings.Contains(err.Error(), "invalid identity response") {
				t.Fatalf("body %s login err=%v out=%s", body, err, out)
			}
			if strings.Contains(out+errOut+err.Error(), token) {
				t.Fatalf("invalid login echoed token")
			}
			cfgPath, _ := configPath(func(k string) string { return env[k] })
			if _, statErr := os.Stat(cfgPath); !errors.Is(statErr, os.ErrNotExist) {
				raw, _ := os.ReadFile(cfgPath)
				t.Fatalf("invalid /me persisted credentials: %v %s", statErr, raw)
			}
		})
	}
}

func TestClientRedirectGuardTimeoutsAndCancellation(t *testing.T) {
	var targetHits atomic.Int32
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		targetHits.Add(1)
		fmt.Fprint(w, `{"user":{"id":"usr_1","email":"owner@example.test","role":"owner"},"projectId":"proj_default"}`)
	}))
	defer target.Close()
	redirector := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if strings.HasPrefix(r.URL.Path, "/api/v1/auth/login") {
			http.Redirect(w, r, target.URL+"/api/v1/auth/login", http.StatusFound)
			return
		}
		http.Redirect(w, r, target.URL+r.URL.Path, http.StatusFound)
	}))
	defer redirector.Close()
	dir := t.TempDir()
	env := map[string]string{"HOME": dir, "CROWSNEST_SERVER": redirector.URL, "CROWSNEST_TOKEN": "cn_redirect_secret_123456789"}
	_, _, err := runTestCLI(t, []string{"whoami", "--json"}, env, "")
	if err == nil || !strings.Contains(err.Error(), "cross-origin redirect") {
		t.Fatalf("HTTP redirect error = %v", err)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("cross-origin redirect leaked %d requests", targetHits.Load())
	}
	if _, err := LoginPassword(context.Background(), redirector.URL, "owner@example.test", "password"); err == nil || !strings.Contains(err.Error(), "cross-origin redirect") {
		t.Fatalf("login redirect error = %v", err)
	}
	if targetHits.Load() != 0 {
		t.Fatalf("login cross-origin redirect leaked %d requests", targetHits.Load())
	}

	// Same-origin redirects still work and keep credentials on the same host.
	sameOrigin := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path == "/api/v1/me" {
			http.Redirect(w, r, "/me-final", http.StatusFound)
			return
		}
		if r.URL.Path != "/me-final" || r.Header.Get("Authorization") != "Bearer cn_redirect_secret_123456789" {
			http.Error(w, `{"error":{"code":"unauthorized","message":"bad","request_id":"r"}}`, http.StatusUnauthorized)
			return
		}
		fmt.Fprint(w, `{"user":{"id":"usr_1","email":"owner@example.test","role":"owner"},"projectId":"proj_default"}`)
	}))
	defer sameOrigin.Close()
	if out, _, err := runTestCLI(t, []string{"whoami", "--json"}, map[string]string{"HOME": dir, "CROWSNEST_SERVER": sameOrigin.URL, "CROWSNEST_TOKEN": "cn_redirect_secret_123456789"}, ""); err != nil || !strings.Contains(out, "owner@example.test") {
		t.Fatalf("same-origin redirect failed: %v out=%s", err, out)
	}

	// Timeouts are explicit and cancellation returns exit 130 promptly.
	normal := newClient(Profile{Server: "https://example.test"})
	stream := newStreamClient(Profile{Server: "https://example.test"})
	if normal.HTTPClient.Timeout != cliRequestTimeout || normal.HTTPClient.CheckRedirect == nil {
		t.Fatalf("normal client timeout/redirect not configured: %+v", normal.HTTPClient)
	}
	if stream.HTTPClient.Timeout != 0 || stream.HTTPClient.CheckRedirect == nil {
		t.Fatalf("stream client lost long-lived timeout or redirect guard: %+v", stream.HTTPClient)
	}
	tr, ok := stream.HTTPClient.Transport.(*http.Transport)
	if !ok || tr.ResponseHeaderTimeout <= 0 || tr.TLSHandshakeTimeout <= 0 {
		t.Fatalf("stream transport lacks bounded connection/header timeouts: %#v", stream.HTTPClient.Transport)
	}
	slow := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		time.Sleep(5 * time.Second)
	}))
	defer slow.Close()
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Millisecond)
	defer cancel()
	start := time.Now()
	_, err = LoginPassword(ctx, slow.URL, "owner@example.test", "password")
	if err == nil || ExitCode(err) != 130 || time.Since(start) > 2*time.Second {
		t.Fatalf("login cancellation err=%v code=%d elapsed=%v", err, ExitCode(err), time.Since(start))
	}

	// The stdio bridge's stdin read is cancellable and does not block shutdown.
	pr, pw := io.Pipe()
	defer pw.Close()
	stdctx, stdCancel := context.WithCancel(context.Background())
	done := make(chan error, 1)
	go func() {
		done <- runMCPStdio(stdctx, nil, globals{}, func(key string) string {
			if key == "CROWSNEST_SERVER" {
				return sameOrigin.URL
			}
			if key == "CROWSNEST_TOKEN" {
				return "cn_redirect_secret_123456789"
			}
			return ""
		}, pr, io.Discard, io.Discard)
	}()
	time.Sleep(30 * time.Millisecond)
	stdCancel()
	select {
	case err := <-done:
		if err != nil {
			t.Fatalf("cancelled stdio bridge returned error: %v", err)
		}
	case <-time.After(2 * time.Second):
		t.Fatal("stdio bridge did not observe context cancellation")
	}
}

func TestStreamingCancellationAfterSSEReturns130(t *testing.T) {
	requestDone := make(chan struct{})
	server := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != "/api/v1/logs/tail" {
			http.NotFound(w, r)
			return
		}
		defer close(requestDone)
		w.Header().Set("Content-Type", "text/event-stream")
		w.WriteHeader(http.StatusOK)
		flusher, ok := w.(http.Flusher)
		if !ok {
			return
		}
		fmt.Fprint(w, "event: log\ndata: {\"body\":\"first event\"}\n\n")
		flusher.Flush()
		<-r.Context().Done()
	}))
	defer server.Close()
	ctx, cancel := context.WithCancel(context.Background())
	defer cancel()
	env := map[string]string{"HOME": t.TempDir(), "CROWSNEST_SERVER": server.URL, "CROWSNEST_TOKEN": "cn_stream_cancel_token_1234567890"}
	out := &signalWriter{wrote: make(chan struct{})}
	errOut := &signalWriter{wrote: make(chan struct{})}
	done := make(chan error, 1)
	go func() {
		done <- Run(ctx, []string{"logs", "tail", "--json"}, func(k string) string { return env[k] }, strings.NewReader(""), out, errOut)
	}()
	select {
	case <-out.wrote:
	case <-time.After(3 * time.Second):
		t.Fatal("first SSE event was not written before cancellation")
	}
	cancel()
	select {
	case err := <-done:
		if ExitCode(err) != 130 {
			t.Fatalf("streaming cancellation exit=%d err=%v, want 130", ExitCode(err), err)
		}
		if err != nil && strings.Contains(strings.ToLower(err.Error()), "context canceled") {
			t.Fatalf("streaming cancellation exposed raw context error: %v", err)
		}
	case <-time.After(3 * time.Second):
		t.Fatal("streaming command did not stop after context cancellation")
	}
	if !strings.Contains(out.String(), "first event") {
		t.Fatalf("first SSE event missing from output: %q", out.String())
	}
	select {
	case <-requestDone:
	case <-time.After(2 * time.Second):
		t.Fatal("SSE request context was not cancelled")
	}
}

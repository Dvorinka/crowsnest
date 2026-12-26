package api

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/cli"
	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// TestCLIHelperProcess re-executes this test binary as the crowsnest CLI for
// real subprocess tests of exit codes and the stdio MCP bridge.
func TestCLIHelperProcess(t *testing.T) {
	if os.Getenv("CROWSNEST_HELPER") != "1" {
		return
	}
	var args []string
	for i, arg := range os.Args {
		if arg == "--" {
			args = os.Args[i+1:]
			break
		}
	}
	if err := cli.Run(context.Background(), args, os.Getenv, os.Stdin, os.Stdout, os.Stderr); err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(cli.ExitCode(err))
	}
	os.Exit(0)
}

func helperCommand(t *testing.T, env map[string]string, args ...string) *exec.Cmd {
	t.Helper()
	allArgs := append([]string{"-test.run=^TestCLIHelperProcess$", "--"}, args...)
	cmd := exec.Command(os.Args[0], allArgs...)
	base := os.Environ()
	base = append(base, "CROWSNEST_HELPER=1", "CROWSNEST_CONFIG="+filepath.Join(t.TempDir(), "config.json"))
	for k, v := range env {
		base = append(base, k+"="+v)
	}
	cmd.Env = base
	return cmd
}

func runCLICommand(t *testing.T, env map[string]string, args ...string) (string, string, int) {
	t.Helper()
	cmd := helperCommand(t, env, args...)
	var out, errBuf bytes.Buffer
	cmd.Stdout = &out
	cmd.Stderr = &errBuf
	err := cmd.Run()
	code := 0
	if err != nil {
		var exitErr *exec.ExitError
		if errors.As(err, &exitErr) {
			code = exitErr.ExitCode()
		} else {
			t.Fatalf("run helper: %v (stderr: %s)", err, errBuf.String())
		}
	}
	return out.String(), errBuf.String(), code
}

func seedCheckoutIncident(t *testing.T, ts testServer) (store.Monitor, store.Incident) {
	t.Helper()
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	st := store.New(ts.pool)
	monitor, err := st.CreateMonitor(ctx, store.Monitor{
		ID: "mon_e2e_checkout", Name: "Checkout API", Type: "http", Target: "https://checkout.example.test/health",
		IntervalSeconds: 60, TimeoutSeconds: 5, Config: json.RawMessage(`{"note":"secret-config"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := ts.pool.Exec(t.Context(), `UPDATE monitors SET status = 'down' WHERE id = $1`, monitor.ID); err != nil {
		t.Fatal(err)
	}
	latency := 250
	checkErr := "dial checkout.example.test:443: connection refused"
	if _, err := st.InsertCheckResult(ctx, store.CheckResult{
		MonitorID: monitor.ID, Status: "down", LatencyMS: &latency,
		Error:   &checkErr,
		Details: json.RawMessage(`{"statusCode":0,"region":"local"}`), ProbeRegion: "",
	}); err != nil {
		t.Fatal(err)
	}
	incident, err := st.OpenIncident(ctx, monitor.ID, "Checkout API is down", "connection refused on health endpoint")
	if err != nil {
		t.Fatal(err)
	}
	es := entity.New(ts.pool)
	if _, err := es.RecordChangeEvent(ctx, entity.ChangeInput{
		Kind: "deploy", Title: "Checkout deploy 2026.12.25", Version: "2026.12.25", Environment: "production",
		OccurredAt: ptrTime(time.Now().UTC().Add(-2 * time.Minute)),
	}); err != nil {
		t.Fatalf("record change event: %v", err)
	}
	return monitor, incident
}

func ptrTime(t time.Time) *time.Time { return &t }

type headerInjectTransport struct {
	token   string
	project string
	base    http.RoundTripper
}

func (t headerInjectTransport) RoundTrip(req *http.Request) (*http.Response, error) {
	clone := req.Clone(req.Context())
	clone.Header.Set("Authorization", "Bearer "+t.token)
	if t.project != "" {
		clone.Header.Set("X-Crowsnest-Project", t.project)
	}
	return t.base.RoundTrip(clone)
}

func connectE2EMCPHTTP(t *testing.T, endpoint, token, project string) (*sdkmcp.ClientSession, error) {
	t.Helper()
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "e2e-client", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	session, err := client.Connect(ctx, &sdkmcp.StreamableClientTransport{
		Endpoint:             endpoint,
		HTTPClient:           &http.Client{Transport: headerInjectTransport{token: token, project: project, base: http.DefaultTransport}},
		DisableStandaloneSSE: true, MaxRetries: -1,
	}, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, nil
}

func connectE2EMCPStdio(t *testing.T, serverURL, token, project string) (*sdkmcp.ClientSession, error) {
	t.Helper()
	env := map[string]string{
		"CROWSNEST_TOKEN":  token,
		"CROWSNEST_SERVER": serverURL,
	}
	if project != "" {
		env["CROWSNEST_PROJECT"] = project
	}
	cmd := helperCommand(t, env, "mcp", "stdio", "--server", serverURL)
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "e2e-stdio-client", Version: "1"}, nil)
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	t.Cleanup(cancel)
	session, err := client.Connect(ctx, &sdkmcp.CommandTransport{Command: cmd}, nil)
	if err != nil {
		return nil, err
	}
	t.Cleanup(func() { _ = session.Close() })
	return session, nil
}

func callE2ETool(t *testing.T, session *sdkmcp.ClientSession, name string, args map[string]any) map[string]any {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	if result.IsError {
		text := ""
		for _, c := range result.Content {
			if tc, ok := c.(*sdkmcp.TextContent); ok {
				text += tc.Text + " "
			}
		}
		t.Fatalf("tool %s returned error: %s", name, text)
	}
	out, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("tool %s structured content = %T", name, result.StructuredContent)
	}
	return out
}

func callE2EToolExpectError(t *testing.T, session *sdkmcp.ClientSession, name string, args map[string]any) {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: name, Arguments: args})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatalf("tool %s unexpectedly succeeded: %#v", name, result)
	}
}

func e2eToolNames(t *testing.T, session *sdkmcp.ClientSession) []string {
	t.Helper()
	ctx, cancel := context.WithTimeout(context.Background(), 20*time.Second)
	defer cancel()
	res, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(res.Tools))
	for _, tool := range res.Tools {
		names = append(names, tool.Name)
	}
	return names
}

func runE2EWithMCP(t *testing.T, session *sdkmcp.ClientSession, incidentID, monitorID, suffix string) string {
	t.Helper()
	// 1. Find the failing service.
	monitors := callE2ETool(t, session, "search_monitors", map[string]any{"status": "down"})
	monitorList, _ := monitors["monitors"].([]any)
	foundMonitor := false
	for _, item := range monitorList {
		if m, ok := item.(map[string]any); ok && m["id"] == monitorID {
			foundMonitor = true
		}
	}
	if !foundMonitor {
		t.Fatalf("search_monitors did not return failing monitor %s: %#v", monitorID, monitors)
	}
	// 2. See why: incident detail, timeline, Sightline root cause and monitor context.
	incident := callE2ETool(t, session, "get_incident", map[string]any{"id": incidentID})
	if inc, _ := incident["incident"].(map[string]any); inc == nil || inc["id"] != incidentID {
		t.Fatalf("get_incident did not return incident %s: %#v", incidentID, incident)
	}
	if events, _ := incident["events"].([]any); len(events) == 0 {
		t.Fatalf("get_incident returned no timeline events: %#v", incident)
	}
	if incident["eventsTruncated"] == true && incident["eventsNextCursor"] == nil {
		t.Fatalf("truncated incident events lack a continuation cursor: %#v", incident)
	}
	sightline := callE2ETool(t, session, "get_sightline", map[string]any{"id": incidentID})
	if summary, _ := sightline["summaryEn"].(string); strings.TrimSpace(summary) == "" {
		t.Fatalf("get_sightline returned no summary: %#v", sightline)
	}
	detail := callE2ETool(t, session, "get_monitor", map[string]any{"id": monitorID})
	if results, _ := detail["results"].([]any); len(results) == 0 {
		t.Fatalf("get_monitor returned no check results: %#v", detail)
	}
	// 3. Acknowledge.
	ack := callE2ETool(t, session, "acknowledge_incident", map[string]any{"id": incidentID, "idempotencyKey": "ack-" + suffix})
	if ack["changed"] != true || ack["incidentId"] != incidentID {
		t.Fatalf("acknowledge_incident result: %#v", ack)
	}
	// 4. Silence: preview first, then explicit confirm.
	preview := callE2ETool(t, session, "create_silence", map[string]any{
		"name": "Maintenance " + suffix, "matchers": map[string]any{"monitor": monitorID},
		"comment": "operator silence " + suffix, "durationMinutes": 30, "idempotencyKey": "silence-" + suffix,
	})
	if preview["preview"] != true || preview["confirmationRequired"] != true {
		t.Fatalf("create_silence without confirm did not preview: %#v", preview)
	}
	created := callE2ETool(t, session, "create_silence", map[string]any{
		"name": "Maintenance " + suffix, "matchers": map[string]any{"monitor": monitorID},
		"comment": "operator silence " + suffix, "durationMinutes": 30, "idempotencyKey": "silence-" + suffix, "confirm": true,
	})
	if created["changed"] != true || created["silenceId"] == nil || created["replayed"] != false {
		t.Fatalf("create_silence result: %#v", created)
	}
	return fmt.Sprint(created["silenceId"])
}

func TestCLIAndMCPAgentWorkflowsWithRealServer(t *testing.T) {
	ts := newTestServer(t)
	srv := httptest.NewServer(ts.engine)
	defer srv.Close()
	monitor, incident := seedCheckoutIncident(t, ts)
	if _, err := ts.pool.Exec(t.Context(), `
		INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id) VALUES
			('dom_e2e_default', 'default.example', 'default.example', 'default.example', 'token-default', 'proj_default')`); err != nil {
		t.Fatal(err)
	}
	cookies := setupOwner(t, ts)
	csrf := cookieNamed(cookies, csrfCookieName).Value

	cliToken, cliKeyID := createMCPTestKey(t, ts, cookies, csrf, "cli-agent", []string{
		"monitors:read", "incidents:read", "incidents:write", "notifications:read", "notifications:write", "settings:read",
	})
	mcpToken, mcpKeyID := createMCPTestKey(t, ts, cookies, csrf, "mcp-agent", []string{"mcp:read", "mcp:write", "monitors:read", "incidents:read", "monitors:write", "incidents:write", "notifications:write"})
	readToken, readKeyID := createMCPTestKey(t, ts, cookies, csrf, "read-agent", []string{"mcp:read"})
	_ = readKeyID

	cliEnv := map[string]string{"CROWSNEST_SERVER": srv.URL, "CROWSNEST_TOKEN": cliToken, "CROWSNEST_PROJECT": store.DefaultProjectID}

	t.Run("CLI-only operator workflow", func(t *testing.T) {
		out, stderr, code := runCLICommand(t, cliEnv, "monitors", "list", "--json")
		if code != 0 {
			t.Fatalf("monitors list exit %d stderr=%s", code, stderr)
		}
		var monitors struct {
			Monitors []map[string]any `json:"monitors"`
		}
		if err := json.Unmarshal([]byte(out), &monitors); err != nil {
			t.Fatalf("decode monitors: %v output=%s", err, out)
		}
		found := false
		for _, m := range monitors.Monitors {
			if m["id"] == monitor.ID && m["status"] == "down" {
				found = true
			}
		}
		if !found {
			t.Fatalf("CLI monitors list did not find failing monitor %s: %s", monitor.ID, out)
		}
		out, stderr, code = runCLICommand(t, cliEnv, "incidents", "list", "--json")
		if code != 0 {
			t.Fatalf("incidents list exit %d stderr=%s", code, stderr)
		}
		var incidents struct {
			Incidents []map[string]any `json:"incidents"`
		}
		if err := json.Unmarshal([]byte(out), &incidents); err != nil {
			t.Fatalf("decode incidents: %v output=%s", err, out)
		}
		found = false
		for _, inc := range incidents.Incidents {
			if inc["id"] == incident.ID && inc["state"] == "open" {
				found = true
			}
		}
		if !found {
			t.Fatalf("CLI incidents list did not find incident %s: %s", incident.ID, out)
		}

		out, stderr, code = runCLICommand(t, cliEnv, "incidents", "get", incident.ID, "--json")
		if code != 0 || !strings.Contains(out, "connection refused") && !strings.Contains(out, incident.ID) {
			t.Fatalf("incidents get exit %d stderr=%s out=%s", code, stderr, out)
		}
		out, stderr, code = runCLICommand(t, cliEnv, "monitors", "get", monitor.ID, "--json")
		if code != 0 || !strings.Contains(out, "connection refused") {
			t.Fatalf("monitors get did not show the failing check reason: exit %d stderr=%s out=%s", code, stderr, out)
		}
		if strings.Contains(out, "secret-config") || !strings.Contains(out, "(withheld)") {
			t.Fatalf("monitors get did not withhold monitor config: %s", out)
		}
		out, stderr, code = runCLICommand(t, cliEnv, "incidents", "sightline", incident.ID, "--json")
		if code != 0 {
			t.Fatalf("incidents sightline exit %d stderr=%s", code, stderr)
		}
		var sight map[string]any
		if err := json.Unmarshal([]byte(out), &sight); err != nil {
			t.Fatalf("decode sightline: %v out=%s", err, out)
		}
		if summary, _ := sight["summaryEn"].(string); strings.TrimSpace(summary) == "" {
			t.Fatalf("sightline summary empty: %s", out)
		}

		out, stderr, code = runCLICommand(t, cliEnv, "incidents", "acknowledge", incident.ID, "--json")
		if code != 0 || !strings.Contains(out, incident.ID) {
			t.Fatalf("incidents acknowledge exit %d stderr=%s out=%s", code, stderr, out)
		}
		var ackedAt *time.Time
		if err := ts.pool.QueryRow(t.Context(), `SELECT acknowledged_at FROM incidents WHERE id = $1`, incident.ID).Scan(&ackedAt); err != nil {
			t.Fatal(err)
		}
		if ackedAt == nil {
			t.Fatalf("CLI acknowledge did not persist acknowledged_at")
		}

		silenceBody := fmt.Sprintf(`{"name":"CLI maintenance","matchers":{"monitor":"%s"},"durationMinutes":30}`, monitor.ID)
		_, stderr, code = runCLICommand(t, cliEnv, "silences", "create", "--data", silenceBody, "--json")
		if code != 2 || !strings.Contains(strings.ToLower(stderr), "destructive") {
			t.Fatalf("silences create without --yes exit=%d stderr=%s, want exit 2 destructive guard", code, stderr)
		}
		out, stderr, code = runCLICommand(t, cliEnv, "silences", "create", "--data", silenceBody, "--dry-run", "--json")
		if code != 0 {
			t.Fatalf("silences create --dry-run exit=%d stderr=%s", code, stderr)
		}
		var preview map[string]any
		if err := json.Unmarshal([]byte(out), &preview); err != nil || preview["dryRun"] != true {
			t.Fatalf("dry-run preview wrong: %v %s", err, out)
		}
		var silences int
		if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM alert_silences WHERE name = 'CLI maintenance'`).Scan(&silences); err != nil {
			t.Fatal(err)
		}
		if silences != 0 {
			t.Fatalf("destructive dry-run or rejected call created %d silences", silences)
		}
		out, stderr, code = runCLICommand(t, cliEnv, "silences", "create", "--data", silenceBody, "--yes", "--json")
		if code != 0 {
			t.Fatalf("silences create --yes exit=%d stderr=%s", code, stderr)
		}
		var created map[string]any
		if err := json.Unmarshal([]byte(out), &created); err != nil || created["id"] == nil {
			t.Fatalf("silence create response: %v %s", err, out)
		}
		if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM alert_silences WHERE name = 'CLI maintenance'`).Scan(&silences); err != nil {
			t.Fatal(err)
		}
		if silences != 1 {
			t.Fatalf("CLI silence count = %d, want 1", silences)
		}
		var auditRows int
		if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM events WHERE type = 'agent.write' AND data->>'actorId' = $1 AND data->>'route' = '/api/v1/silences'`, cliKeyID).Scan(&auditRows); err != nil {
			t.Fatal(err)
		}
		if auditRows != 1 {
			t.Fatalf("CLI silence audit rows for key %s = %d, want 1", cliKeyID, auditRows)
		}
	})

	t.Run("streamable HTTP MCP workflow", func(t *testing.T) {
		session, err := connectE2EMCPHTTP(t, srv.URL+"/api/v1/mcp", mcpToken, "")
		if err != nil {
			t.Fatalf("connect HTTP MCP: %v", err)
		}
		silenceID := runE2EWithMCP(t, session, incident.ID, monitor.ID, "http")
		var createdBy string
		if err := ts.pool.QueryRow(t.Context(), `SELECT created_by FROM alert_silences WHERE id = $1`, silenceID).Scan(&createdBy); err != nil {
			t.Fatal(err)
		}
		if createdBy != "api_key:"+mcpKeyID {
			t.Fatalf("HTTP MCP silence created_by = %q, want actor identity api_key:%s", createdBy, mcpKeyID)
		}
	})

	t.Run("stdio MCP workflow", func(t *testing.T) {
		session, err := connectE2EMCPStdio(t, srv.URL, mcpToken, "")
		if err != nil {
			t.Fatalf("connect stdio MCP: %v", err)
		}
		silenceID := runE2EWithMCP(t, session, incident.ID, monitor.ID, "stdio")
		var createdBy string
		if err := ts.pool.QueryRow(t.Context(), `SELECT created_by FROM alert_silences WHERE id = $1`, silenceID).Scan(&createdBy); err != nil {
			t.Fatal(err)
		}
		if createdBy != "api_key:"+mcpKeyID {
			t.Fatalf("stdio MCP silence created_by = %q, want actor identity api_key:%s", createdBy, mcpKeyID)
		}
	})

	t.Run("MCP writes are audited with token identity", func(t *testing.T) {
		var mcpAudit, receipts int
		if err := ts.pool.QueryRow(t.Context(), `SELECT
			(SELECT count(*) FROM events WHERE type = 'mcp.write' AND data->>'actorId' = $1),
			(SELECT count(*) FROM mcp_write_receipts WHERE actor_id = $1)`, mcpKeyID).Scan(&mcpAudit, &receipts); err != nil {
			t.Fatal(err)
		}
		if mcpAudit < 4 || receipts < 4 {
			t.Fatalf("MCP audit/receipts = %d/%d, want at least 4/4", mcpAudit, receipts)
		}
		var payload string
		if err := ts.pool.QueryRow(t.Context(), `SELECT data::text FROM events WHERE type = 'mcp.write' AND data->>'actorId' = $1 ORDER BY id DESC LIMIT 1`, mcpKeyID).Scan(&payload); err != nil {
			t.Fatal(err)
		}
		if !strings.Contains(payload, "api_key") || !strings.Contains(payload, mcpKeyID) {
			t.Fatalf("mcp.write audit lacks actor identity: %s", payload)
		}
	})

	t.Run("read-only token cannot write through CLI or MCP", func(t *testing.T) {
		readEnv := map[string]string{"CROWSNEST_SERVER": srv.URL, "CROWSNEST_TOKEN": readToken, "CROWSNEST_PROJECT": store.DefaultProjectID}
		_, stderr, code := runCLICommand(t, readEnv, "incidents", "acknowledge", incident.ID, "--json")
		if code != 3 || !strings.Contains(stderr, "missing_scope") {
			t.Fatalf("read-only CLI write exit=%d stderr=%s, want exit 3 missing_scope", code, stderr)
		}
		for _, transport := range []struct {
			name string
			open func(*testing.T) (*sdkmcp.ClientSession, error)
		}{
			{"http", func(t *testing.T) (*sdkmcp.ClientSession, error) {
				return connectE2EMCPHTTP(t, srv.URL+"/api/v1/mcp", readToken, "")
			}},
			{"stdio", func(t *testing.T) (*sdkmcp.ClientSession, error) {
				return connectE2EMCPStdio(t, srv.URL, readToken, "")
			}},
		} {
			t.Run(transport.name, func(t *testing.T) {
				session, err := transport.open(t)
				if err != nil {
					t.Fatalf("connect read-only MCP: %v", err)
				}
				names := e2eToolNames(t, session)
				for _, name := range names {
					switch name {
					case "pause_monitor", "resume_monitor", "resolve_incident", "acknowledge_incident", "add_incident_event", "create_silence":
						t.Fatalf("read-only MCP advertised write tool %q: %v", name, names)
					}
				}
				callE2EToolExpectError(t, session, "create_silence", map[string]any{"name": "nope", "idempotencyKey": "nope", "confirm": true})
			})
		}
		var silences int
		if err := ts.pool.QueryRow(t.Context(), `SELECT count(*) FROM alert_silences WHERE name = 'nope'`).Scan(&silences); err != nil {
			t.Fatal(err)
		}
		if silences != 0 {
			t.Fatalf("read-only token created %d silences", silences)
		}
	})

	t.Run("one workspace cannot reach another through CLI or MCP", func(t *testing.T) {
		if _, err := ts.pool.Exec(t.Context(), `
			INSERT INTO workspace (id, name, slug) VALUES ('ws_e2e_other', 'Other workspace', 'e2e-other');
			INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_e2e_other', 'ws_e2e_other', 'Other project', 'e2e-other');
			INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ('proj_e2e_other', 'domains', true, '{}'::jsonb, 90);
			INSERT INTO domains (id, name, unicode_name, registrable, verification_token, project_id) VALUES
				('dom_e2e_other', 'secret-other.example', 'secret-other.example', 'secret-other.example', 'token-other', 'proj_e2e_other')`); err != nil {
			t.Fatal(err)
		}
		// Workspace-wide key for the default workspace only.
		w, body := ts.do(http.MethodPost, "/api/v1/api-keys", `{"name":"ws-default-wide","scopes":["mcp:read","domains:read","monitors:read","incidents:read"],"projectId":null}`, map[string]string{"X-Crowsnest-CSRF": csrf}, cookies)
		if w.Code != http.StatusCreated {
			t.Fatalf("create workspace-wide key: %d %s", w.Code, w.Body.String())
		}
		wsToken := body["token"].(string)
		wsEnv := map[string]string{"CROWSNEST_SERVER": srv.URL, "CROWSNEST_TOKEN": wsToken}
		out, stderr, code := runCLICommand(t, wsEnv, "domains", "list", "--project", "proj_e2e_other", "--json")
		if code != 4 || !strings.Contains(stderr, "not_found") && !strings.Contains(stderr, "does not exist") {
			t.Fatalf("CLI cross-workspace read exit=%d stderr=%s out=%s, want exit 4", code, stderr, out)
		}
		out, stderr, code = runCLICommand(t, wsEnv, "domains", "list", "--json")
		if code != 0 || !strings.Contains(out, "default.example") || strings.Contains(out, "secret-other.example") {
			t.Fatalf("CLI default workspace domains wrong: exit=%d out=%s stderr=%s", code, out, stderr)
		}
		// HTTP MCP with a project header pointing at the other workspace must fail.
		if session, err := connectE2EMCPHTTP(t, srv.URL+"/api/v1/mcp", wsToken, "proj_e2e_other"); err == nil {
			callE2EToolExpectError(t, session, "search_domains", map[string]any{})
		}
		// stdio MCP with a project header pointing at the other workspace must fail.
		if session, err := connectE2EMCPStdio(t, srv.URL, wsToken, "proj_e2e_other"); err == nil {
			callE2EToolExpectError(t, session, "search_domains", map[string]any{})
		}
		// Normal MCP session sees only the default workspace domain.
		session, err := connectE2EMCPHTTP(t, srv.URL+"/api/v1/mcp", wsToken, "")
		if err != nil {
			t.Fatalf("connect workspace MCP: %v", err)
		}
		domains := callE2ETool(t, session, "search_domains", map[string]any{})
		raw, _ := json.Marshal(domains)
		if strings.Contains(string(raw), "secret-other.example") || !strings.Contains(string(raw), "default.example") {
			t.Fatalf("MCP domain isolation violated: %s", raw)
		}
	})
}

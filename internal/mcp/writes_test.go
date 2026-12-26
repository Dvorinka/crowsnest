package mcp

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"slices"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func enableProjectModules(t *testing.T, st *store.Store, modules ...string) {
	t.Helper()
	if len(modules) == 0 {
		modules = []string{"uptime", "domains", "status_pages", "hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox"}
	}
	if _, err := st.DB().Exec(context.Background(), `UPDATE project_module SET enabled = true WHERE project_id = $1 AND module = ANY($2)`, store.DefaultProjectID, modules); err != nil {
		t.Fatalf("enable project modules: %v", err)
	}
}

func connectAccessTestClient(t *testing.T, st *store.Store, access Access) *sdkmcp.ClientSession {
	t.Helper()
	if access.ProjectID == "" {
		access.ProjectID = store.DefaultProjectID
	}
	if access.WorkspaceID == "" {
		access.WorkspaceID = store.DefaultWorkspaceID
	}
	if access.WorkspaceRole == "" {
		access.WorkspaceRole = "owner"
	}
	ctx := context.Background()
	server := NewWithAccess(st, "test", access)
	clientTransport, serverTransport := sdkmcp.NewInMemoryTransports()
	serverSession, err := server.Connect(ctx, serverTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	client := sdkmcp.NewClient(&sdkmcp.Implementation{Name: "test-client", Version: "test"}, nil)
	session, err := client.Connect(ctx, clientTransport, nil)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() {
		_ = session.Close()
		if err := serverSession.Wait(); err != nil {
			t.Errorf("server session: %v", err)
		}
	})
	return session
}

func requirePreview(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any) map[string]any {
	t.Helper()
	result := callStructured(t, session, name, arguments)
	if result["preview"] != true || result["confirmationRequired"] != true {
		t.Fatalf("tool %s did not return a confirmation preview: %#v", name, result)
	}
	return result
}

func requireToolError(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any) {
	t.Helper()
	result, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: arguments})
	if err == nil && (result == nil || !result.IsError) {
		t.Fatalf("tool %s unexpectedly succeeded: %#v", name, result)
	}
}

func TestMCPWriteToolsAnnotationsAndIdempotentOperations(t *testing.T) {
	st := store.New(testdb.New(t))
	enableProjectModules(t, st)
	_, monitor := seedInventory(t, st)
	ctx := context.Background()
	incidents, err := st.IncidentsByMonitor(ctx, monitor.ID, 1)
	if err != nil || len(incidents) != 1 {
		t.Fatalf("incidents: %+v, %v", incidents, err)
	}
	incidentID := incidents[0].ID
	access := Access{Write: true, WorkspaceRole: "owner", Actor: store.MCPWriteActor{Type: "api_key", ID: "key-test", UserID: "usr-test"}}
	session := connectAccessTestClient(t, st, access)

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || tool.Annotations.ReadOnlyHint || !tool.Annotations.IdempotentHint {
			t.Errorf("write tool %s has incorrect annotations: %+v", tool.Name, tool.Annotations)
		}
		if tool.Annotations.OpenWorldHint == nil || *tool.Annotations.OpenWorldHint {
			t.Errorf("write tool %s can access an open world", tool.Name)
		}
		wantDestructive := tool.Name == store.MCPWritePauseMonitor || tool.Name == store.MCPWriteResolveIncident || tool.Name == "create_silence"
		if tool.Annotations.DestructiveHint == nil || *tool.Annotations.DestructiveHint != wantDestructive {
			t.Errorf("write tool %s destructive hint = %+v, want %v", tool.Name, tool.Annotations.DestructiveHint, wantDestructive)
		}
	}
	slices.Sort(names)
	wantNames := []string{store.MCPWriteAcknowledgeIncident, store.MCPWriteAddIncidentEvent, "create_silence", store.MCPWritePauseMonitor, store.MCPWriteResolveIncident, store.MCPWriteResumeMonitor}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("write tools = %v, want %v", names, wantNames)
	}

	pauseArgs := map[string]any{"id": monitor.ID, "idempotencyKey": "pause-1", "confirm": true}
	paused := callStructured(t, session, store.MCPWritePauseMonitor, pauseArgs)
	if paused["status"] != "paused" || paused["changed"] != true || paused["replayed"] != false {
		t.Fatalf("pause result: %#v", paused)
	}
	pausedMonitor, err := st.MonitorByID(ctx, monitor.ID)
	if err != nil || pausedMonitor.Status != "paused" || pausedMonitor.PausedAt == nil {
		t.Fatalf("monitor was not paused: %+v, %v", pausedMonitor, err)
	}
	replayed := callStructured(t, session, store.MCPWritePauseMonitor, pauseArgs)
	if replayed["replayed"] != true {
		t.Fatalf("pause retry was not identified as a replay: %#v", replayed)
	}
	afterReplay, err := st.MonitorByID(ctx, monitor.ID)
	if err != nil || !afterReplay.PausedAt.Equal(*pausedMonitor.PausedAt) {
		t.Fatalf("pause retry changed paused_at: before=%v after=%v", pausedMonitor.PausedAt, afterReplay.PausedAt)
	}
	requireToolError(t, session, store.MCPWriteResumeMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "pause-1"})

	resumed := callStructured(t, session, store.MCPWriteResumeMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "resume-1"})
	if resumed["status"] != "up" || resumed["changed"] != true {
		t.Fatalf("resume result: %#v", resumed)
	}
	resumedMonitor, err := st.MonitorByID(ctx, monitor.ID)
	if err != nil {
		t.Fatal(err)
	}
	resumeReplay := callStructured(t, session, store.MCPWriteResumeMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "resume-1"})
	if resumeReplay["replayed"] != true {
		t.Fatalf("resume retry was not a replay: %#v", resumeReplay)
	}
	afterResumeReplay, err := st.MonitorByID(ctx, monitor.ID)
	if err != nil || !afterResumeReplay.NextRunAt.Equal(resumedMonitor.NextRunAt) {
		t.Fatalf("resume retry changed next_run_at: before=%v after=%v", resumedMonitor.NextRunAt, afterResumeReplay.NextRunAt)
	}

	resolveArgs := map[string]any{"id": incidentID, "text": "Resolved by agent", "idempotencyKey": "resolve-1", "confirm": true}
	resolved := callStructured(t, session, store.MCPWriteResolveIncident, resolveArgs)
	if resolved["state"] != "resolved" || resolved["changed"] != true {
		t.Fatalf("resolve result: %#v", resolved)
	}
	eventsAfterResolve, err := st.IncidentEvents(ctx, incidentID)
	if err != nil || len(eventsAfterResolve) != 2 {
		t.Fatalf("resolve timeline: %+v, %v", eventsAfterResolve, err)
	}
	resolveReplay := callStructured(t, session, store.MCPWriteResolveIncident, resolveArgs)
	if resolveReplay["replayed"] != true {
		t.Fatalf("resolve retry was not a replay: %#v", resolveReplay)
	}
	eventsAfterReplay, err := st.IncidentEvents(ctx, incidentID)
	if err != nil || len(eventsAfterReplay) != 2 {
		t.Fatalf("resolve retry duplicated timeline: %+v, %v", eventsAfterReplay, err)
	}
	requireToolError(t, session, store.MCPWriteResolveIncident, map[string]any{"id": incidentID, "text": "again", "idempotencyKey": "resolve-2", "confirm": true})

	noteArgs := map[string]any{"id": incidentID, "text": "Investigating", "idempotencyKey": "note-1"}
	note := callStructured(t, session, store.MCPWriteAddIncidentEvent, noteArgs)
	if note["eventId"] == nil || note["changed"] != true {
		t.Fatalf("timeline note result: %#v", note)
	}
	noteReplay := callStructured(t, session, store.MCPWriteAddIncidentEvent, noteArgs)
	if noteReplay["replayed"] != true || noteReplay["eventId"] != note["eventId"] {
		t.Fatalf("timeline retry was not idempotent: first=%#v replay=%#v", note, noteReplay)
	}
	eventsAfterNote, err := st.IncidentEvents(ctx, incidentID)
	if err != nil || len(eventsAfterNote) != 3 {
		t.Fatalf("timeline retry duplicated note: %+v, %v", eventsAfterNote, err)
	}

	var receipts, audit int
	if err := st.DB().QueryRow(ctx, `SELECT (SELECT count(*) FROM mcp_write_receipts), (SELECT count(*) FROM events WHERE type = 'mcp.write')`).Scan(&receipts, &audit); err != nil {
		t.Fatal(err)
	}
	if receipts != 4 || audit != 4 {
		t.Fatalf("receipts/audit = %d/%d, want 4/4", receipts, audit)
	}
	var auditData json.RawMessage
	if err := st.DB().QueryRow(ctx, `SELECT data FROM events WHERE type = 'mcp.write' ORDER BY id DESC LIMIT 1`).Scan(&auditData); err != nil {
		t.Fatal(err)
	}
	if strings.Contains(string(auditData), "Investigating") || !strings.Contains(string(auditData), "key-test") {
		t.Fatalf("audit data contains note text or lacks actor: %s", auditData)
	}
	for _, secret := range []string{"push-secret", "auth-secret", "password", "target-secret", "fragment-secret"} {
		encoded, _ := json.Marshal(noteReplay)
		if strings.Contains(string(encoded), secret) {
			t.Errorf("write result leaked %q: %s", secret, encoded)
		}
	}
}

func TestMCPWriteValidationAndReadOnlyBoundary(t *testing.T) {
	st := store.New(testdb.New(t))
	enableProjectModules(t, st)
	_, monitor := seedInventory(t, st)
	ctx := context.Background()
	incidents, err := st.IncidentsByMonitor(ctx, monitor.ID, 1)
	if err != nil || len(incidents) != 1 {
		t.Fatalf("incidents: %+v, %v", incidents, err)
	}
	incidentID := incidents[0].ID
	writeSession := connectAccessTestClient(t, st, Access{Write: true, WorkspaceRole: "owner", Actor: store.MCPWriteActor{Type: "api_key", ID: "key-test", UserID: "usr-test"}})

	requirePreview(t, writeSession, store.MCPWritePauseMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "missing-confirm"})
	requireToolError(t, writeSession, store.MCPWritePauseMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "bad key", "confirm": true})
	requireToolError(t, writeSession, store.MCPWritePauseMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "unknown-field", "confirm": true, "config": map[string]any{"pushToken": "not-allowed"}})
	requireToolError(t, writeSession, store.MCPWriteResumeMonitor, map[string]any{"id": monitor.ID})
	requirePreview(t, writeSession, store.MCPWriteResolveIncident, map[string]any{"id": incidentID, "text": "note", "idempotencyKey": "missing-confirm"})
	requirePreview(t, writeSession, "create_silence", map[string]any{"name": "Maintenance", "idempotencyKey": "silence-preview"})
	requireToolError(t, writeSession, "create_silence", map[string]any{"name": "Maintenance", "idempotencyKey": "bad key", "confirm": true})
	requireToolError(t, writeSession, store.MCPWriteAddIncidentEvent, map[string]any{"id": incidentID, "text": "", "idempotencyKey": "empty-note"})
	requireToolError(t, writeSession, store.MCPWriteAddIncidentEvent, map[string]any{"id": incidentID, "text": strings.Repeat("x", 2001), "idempotencyKey": "long-note"})
	requireToolError(t, writeSession, "delete_monitor", map[string]any{"id": monitor.ID, "idempotencyKey": "unknown"})

	readSession := connectTestClient(t, st)
	requireToolError(t, readSession, store.MCPWritePauseMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "read-only", "confirm": true})

	monitorAfter, err := st.MonitorByID(ctx, monitor.ID)
	if err != nil || monitorAfter.Status != "up" {
		t.Fatalf("invalid/read-only calls changed monitor: %+v, %v", monitorAfter, err)
	}
	incidentAfter, err := st.IncidentByID(ctx, incidentID)
	if err != nil || incidentAfter.State != "open" {
		t.Fatalf("invalid/read-only calls changed incident: %+v, %v", incidentAfter, err)
	}
	var receipts, audit int
	if err := st.DB().QueryRow(ctx, `SELECT (SELECT count(*) FROM mcp_write_receipts), (SELECT count(*) FROM events WHERE type = 'mcp.write')`).Scan(&receipts, &audit); err != nil {
		t.Fatal(err)
	}
	if receipts != 0 || audit != 0 {
		t.Fatalf("invalid/read-only calls wrote receipts/audit: %d/%d", receipts, audit)
	}

	_, err = st.ApplyMCPWrite(ctx, store.MCPWriteInput{
		Actor: store.MCPWriteActor{Type: "session", ID: "session-test", UserID: "usr-test"},
		Tool:  store.MCPWriteResumeMonitor, IdempotencyKey: "cookie-write", MonitorID: monitor.ID,
	})
	if !errors.Is(err, store.ErrInvalid) {
		t.Fatalf("cookie actor was not rejected: %v", err)
	}
}

func TestMCPWriteIdempotencyConflictDoesNotMutate(t *testing.T) {
	st := store.New(testdb.New(t))
	enableProjectModules(t, st, "uptime")
	_, monitor := seedInventory(t, st)
	ctx := context.Background()
	session := connectAccessTestClient(t, st, Access{Write: true, WorkspaceRole: "owner", Actor: store.MCPWriteActor{Type: "api_key", ID: "key-test", UserID: "usr-test"}})
	args := map[string]any{"id": monitor.ID, "idempotencyKey": "same-key", "confirm": true}
	callStructured(t, session, store.MCPWritePauseMonitor, args)
	requirePreview(t, session, store.MCPWritePauseMonitor, map[string]any{"id": monitor.ID, "idempotencyKey": "same-key", "confirm": false})
	var receipts int
	if err := st.DB().QueryRow(ctx, `SELECT count(*) FROM mcp_write_receipts`).Scan(&receipts); err != nil {
		t.Fatal(err)
	}
	if receipts != 1 {
		t.Fatalf("conflicting retry created a receipt: %d", receipts)
	}
}

func TestMCPWriteTextLimitUsesRunes(t *testing.T) {
	st := store.New(testdb.New(t))
	enableProjectModules(t, st, "uptime")
	_, monitor := seedInventory(t, st)
	ctx := context.Background()
	incidents, err := st.IncidentsByMonitor(ctx, monitor.ID, 1)
	if err != nil || len(incidents) != 1 {
		t.Fatalf("incidents: %+v, %v", incidents, err)
	}
	session := connectAccessTestClient(t, st, Access{Write: true, WorkspaceRole: "owner", Actor: store.MCPWriteActor{Type: "api_key", ID: "key-test", UserID: "usr-test"}})
	text := strings.Repeat("界", 2000)
	result := callStructured(t, session, store.MCPWriteAddIncidentEvent, map[string]any{"id": incidents[0].ID, "text": text, "idempotencyKey": fmt.Sprintf("unicode-%d", len(text))})
	if result["changed"] != true {
		t.Fatalf("2000-rune note was rejected: %#v", result)
	}
}

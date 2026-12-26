package mcp

import (
	"context"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
	"testing"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func connectTestClient(t *testing.T, st *store.Store) *sdkmcp.ClientSession {
	t.Helper()
	ctx := context.Background()
	access := Access{
		Read: true, ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID,
		WorkspaceRole: "owner", UserRole: "owner",
	}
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

func structured(t *testing.T, result *sdkmcp.CallToolResult) map[string]any {
	t.Helper()
	if result.IsError {
		t.Fatalf("tool returned an error: %#v", result.Content)
	}
	data, ok := result.StructuredContent.(map[string]any)
	if !ok {
		t.Fatalf("structured content is %[1]T, want map[string]any", result.StructuredContent)
	}
	return data
}

func callStructured(t *testing.T, session *sdkmcp.ClientSession, name string, arguments map[string]any) map[string]any {
	t.Helper()
	result, err := session.CallTool(context.Background(), &sdkmcp.CallToolParams{Name: name, Arguments: arguments})
	if err != nil {
		t.Fatalf("call %s: %v", name, err)
	}
	return structured(t, result)
}

func seedInventory(t *testing.T, st *store.Store) (store.Domain, store.Monitor) {
	t.Helper()
	ctx := context.Background()
	domain, err := st.CreateDomain(ctx, "example.com", "example.com", "example.com", "verification-secret", []string{"production"})
	if err != nil {
		t.Fatal(err)
	}
	monitor, err := st.CreateMonitor(ctx, store.Monitor{
		Name: "Homepage", Type: "http", Target: "https://user:password@example.com/path?token=target-secret#fragment-secret", DomainID: &domain.ID,
		IntervalSeconds: 60, TimeoutSeconds: 5, Config: json.RawMessage(`{"pushToken":"push-secret","authorization":"auth-secret"}`),
		Region: "east,west", MinRegions: 2, RequiredRegions: 2,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertSnapshot(ctx, domain.ID, "seo", "confirmed", json.RawMessage(`{"title":"Homepage"}`), "hash", ""); err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertSnapshot(ctx, domain.ID, "seo", "pending", json.RawMessage(`{"title":"Unconfirmed"}`), "pending-hash", ""); err != nil {
		t.Fatal(err)
	}
	check, err := st.InsertCheckResult(ctx, store.CheckResult{MonitorID: monitor.ID, Status: "up", Details: json.RawMessage(`{"statusCode":200}`)})
	if err != nil {
		t.Fatal(err)
	}
	if err := st.AddCheckRollup(ctx, check); err != nil {
		t.Fatal(err)
	}
	for _, region := range []string{"east", "west"} {
		if _, err := st.InsertCheckResult(ctx, store.CheckResult{MonitorID: monitor.ID, Status: "up", ProbeRegion: region, Details: json.RawMessage(`{"statusCode":200}`)}); err != nil {
			t.Fatal(err)
		}
	}
	if _, err := st.OpenIncident(ctx, monitor.ID, "Homepage down", "first failure"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertStatusPage(ctx, "public", "Public status", json.RawMessage(`[{"name":"Core","monitorIds":["`+monitor.ID+`"]}]`)); err != nil {
		t.Fatal(err)
	}
	return domain, monitor
}

func TestToolsAreReadOnlyAndInventoryRoundTrips(t *testing.T) {
	st := store.New(testdb.New(t))
	enableProjectModules(t, st)
	domain, monitor := seedInventory(t, st)
	session := connectTestClient(t, st)
	ctx := context.Background()

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	names := make([]string, 0, len(tools.Tools))
	for _, tool := range tools.Tools {
		names = append(names, tool.Name)
		if tool.Annotations == nil || !tool.Annotations.ReadOnlyHint {
			t.Errorf("tool %s is not annotated read-only", tool.Name)
		}
	}
	slices.Sort(names)
	wantNames := []string{"get_calendar", "get_domain", "get_entity", "get_host", "get_incident", "get_issue", "get_monitor", "get_overview", "get_platform_status", "get_sightline", "get_status_page", "list_domains", "list_incidents", "list_issues", "list_monitors", "query_events", "search_alerts", "search_analytics", "search_dashboards", "search_domains", "search_entities", "search_hosts", "search_inbox", "search_incidents", "search_issues", "search_metrics", "search_monitors", "search_sessions", "search_status_pages"}
	if !slices.Equal(names, wantNames) {
		t.Fatalf("tools = %v, want %v", names, wantNames)
	}

	overview := callStructured(t, session, "get_overview", nil)
	if got := overview["openIncidents"]; got != json.Number("1") {
		t.Errorf("openIncidents = %#v, want 1", got)
	}
	monitors := overview["monitors"].(map[string]any)
	if got := monitors["up"]; got != json.Number("1") {
		t.Errorf("up monitors = %#v, want 1", got)
	}

	countsBefore := inventoryCounts(t, st)
	report := callStructured(t, session, "get_domain", map[string]any{"name": "https://EXAMPLE.com/path"})
	reportJSON, err := json.Marshal(report)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"verification-secret", "push-secret", "auth-secret", "password", "target-secret", "fragment-secret"} {
		if strings.Contains(string(reportJSON), secret) {
			t.Errorf("domain report leaks %q: %s", secret, reportJSON)
		}
	}
	if report["domain"].(map[string]any)["id"] != domain.ID {
		t.Errorf("domain id mismatch in %#v", report["domain"])
	}
	snapshots := report["snapshots"].(map[string]any)
	seo := snapshots["seo"].(map[string]any)
	if seo["state"] != "confirmed" || seo["hash"] != "hash" {
		t.Errorf("seo snapshot is not the latest confirmed snapshot: %#v", seo)
	}

	monitorReport := callStructured(t, session, "get_monitor", map[string]any{"id": monitor.ID})
	monitorJSON, err := json.Marshal(monitorReport)
	if err != nil {
		t.Fatal(err)
	}
	for _, secret := range []string{"push-secret", "auth-secret", "password", "target-secret", "fragment-secret"} {
		if strings.Contains(string(monitorJSON), secret) {
			t.Errorf("monitor report leaks %q: %s", secret, monitorJSON)
		}
	}
	if got := monitorReport["monitor"].(map[string]any)["target"]; got != "https://example.com/path" {
		t.Errorf("target = %#v, want credentials redacted", got)
	}
	if got := len(monitorReport["results"].([]any)); got != 1 {
		t.Errorf("result count = %d, want 1", got)
	}
	firstResult := monitorReport["results"].([]any)[0].(map[string]any)
	if _, exists := firstResult["details"]; exists {
		t.Errorf("check details exposed: %#v", firstResult)
	}
	if got := len(monitorReport["rollups"].([]any)); got != 1 {
		t.Errorf("rollup count = %d, want 1", got)
	}
	if got := len(monitorReport["regionalResults"].([]any)); got != 2 {
		t.Errorf("regional result count = %d, want 2", got)
	} else if _, exists := monitorReport["regionalResults"].([]any)[0].(map[string]any)["details"]; exists {
		t.Errorf("regional check details exposed")
	}
	if _, exists := firstResult["error"]; exists {
		t.Errorf("raw check error exposed: %#v", firstResult)
	}

	incidents := callStructured(t, session, "list_incidents", map[string]any{"monitorId": monitor.ID, "state": "open"})
	if incidents["count"] != json.Number("1") {
		t.Errorf("incident count = %#v, want 1", incidents["count"])
	}
	incidentID := incidents["incidents"].([]any)[0].(map[string]any)["id"].(string)
	incident := callStructured(t, session, "get_incident", map[string]any{"id": incidentID})
	if got := len(incident["events"].([]any)); got != 1 {
		t.Errorf("incident event count = %d, want 1", got)
	}
	page := callStructured(t, session, "get_status_page", map[string]any{"slug": "public"})
	groups := page["groups"].([]any)
	if len(groups) != 1 || len(groups[0].(map[string]any)["monitors"].([]any)) != 1 {
		t.Errorf("status page monitor was not resolved: %#v", groups)
	}
	if countsAfter := inventoryCounts(t, st); countsAfter != countsBefore {
		t.Errorf("read-only tools changed inventory counts from %s to %s", countsBefore, countsAfter)
	}
}

func inventoryCounts(t *testing.T, st *store.Store) string {
	t.Helper()
	var domains, snapshots, monitors, results, incidents, pages int
	err := st.DB().QueryRow(context.Background(), `SELECT
		(SELECT count(*) FROM domains), (SELECT count(*) FROM domain_snapshots),
		(SELECT count(*) FROM monitors), (SELECT count(*) FROM check_results),
		(SELECT count(*) FROM incidents), (SELECT count(*) FROM status_pages)`).
		Scan(&domains, &snapshots, &monitors, &results, &incidents, &pages)
	if err != nil {
		t.Fatal(err)
	}
	return fmt.Sprintf("%d/%d/%d/%d/%d/%d", domains, snapshots, monitors, results, incidents, pages)
}

func TestIncidentTimelineOutputIsBounded(t *testing.T) {
	st := store.New(testdb.New(t))
	enableProjectModules(t, st, "uptime")
	_, monitor := seedInventory(t, st)
	session := connectTestClient(t, st)
	incidents, err := st.IncidentsByMonitor(context.Background(), monitor.ID, 1)
	if err != nil {
		t.Fatal(err)
	}
	for i := 0; i < 100; i++ {
		if err := st.AddIncidentEvent(context.Background(), incidents[0].ID, fmt.Sprintf("note %d", i)); err != nil {
			t.Fatal(err)
		}
	}
	out := callStructured(t, session, "get_incident", map[string]any{"id": incidents[0].ID})
	if got := len(out["events"].([]any)); got != 100 {
		t.Errorf("timeline events = %d, want bounded 100", got)
	}
	if out["eventCount"] != json.Number("101") || out["eventsTruncated"] != true {
		t.Errorf("timeline truncation metadata wrong: %#v", out)
	}
}

func TestToolInputValidationAndNegativeCases(t *testing.T) {
	st := store.New(testdb.New(t))
	_, monitor := seedInventory(t, st)
	session := connectTestClient(t, st)
	ctx := context.Background()

	for _, tc := range []struct {
		name      string
		tool      string
		arguments map[string]any
	}{
		{"both monitor selectors", "get_monitor", map[string]any{"id": monitor.ID, "name": monitor.Name}},
		{"no monitor selector", "get_monitor", map[string]any{}},
		{"result limit too high", "get_monitor", map[string]any{"id": monitor.ID, "resultLimit": 101}},
		{"unknown domain", "get_domain", map[string]any{"name": "missing.example"}},
		{"invalid incident state", "list_incidents", map[string]any{"state": "sometimes"}},
		{"missing incident", "get_incident", map[string]any{"id": "inc_missing"}},
		{"missing status page", "get_status_page", map[string]any{"slug": "missing"}},
	} {
		t.Run(tc.name, func(t *testing.T) {
			result, err := session.CallTool(ctx, &sdkmcp.CallToolParams{Name: tc.tool, Arguments: tc.arguments})
			if err != nil {
				return // schema-level rejections are also valid negative enforcement
			}
			if !result.IsError {
				t.Fatalf("expected tool error, got success: %#v", result.StructuredContent)
			}
		})
	}
}

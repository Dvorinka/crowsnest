package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type taskMetricsStub struct{}

func (taskMetricsStub) InstantQueryPayload(context.Context, string, string, time.Time) (metrics.QueryPayload, error) {
	return metrics.QueryPayload{}, nil
}
func (taskMetricsStub) RangeQueryPayload(context.Context, string, string, time.Time, time.Time, time.Duration) (metrics.QueryPayload, error) {
	return metrics.QueryPayload{}, nil
}
func (taskMetricsStub) Series(context.Context, string, []string, time.Time, time.Time) ([]map[string]string, error) {
	return []map[string]string{}, nil
}
func (taskMetricsStub) LabelNames(context.Context, string, []string, time.Time, time.Time) ([]string, error) {
	return []string{"__name__", "service"}, nil
}
func (taskMetricsStub) LabelValues(context.Context, string, string, []string, time.Time, time.Time) ([]string, error) {
	return []string{"api"}, nil
}
func (taskMetricsStub) Metadata(string, string, int) map[string][]map[string]string {
	return map[string][]map[string]string{}
}
func (taskMetricsStub) Cardinality(context.Context, string, int) (metrics.CardinalityReport, error) {
	return metrics.CardinalityReport{}, nil
}

func taskSchemaMap(t *testing.T, schema any) map[string]any {
	t.Helper()
	if m, ok := schema.(map[string]any); ok {
		return m
	}
	raw, err := json.Marshal(schema)
	if err != nil {
		t.Fatal(err)
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		t.Fatal(err)
	}
	return m
}

func TestTaskToolsResourcesPromptsAndPagination(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	if _, err := pool.Exec(ctx, `UPDATE project_module SET enabled = true WHERE project_id = 'proj_default' AND module IN ('uptime','domains','status_pages','metrics','analytics','sessions','hosts','inbox','traces','logs','issues')`); err != nil {
		t.Fatal(err)
	}
	_, monitor := seedInventory(t, st)
	if _, err := st.CreateDomain(ctx, "second.example", "second.example", "second.example", "verification-second", []string{"production"}); err != nil {
		t.Fatal(err)
	}
	incidents, err := st.IncidentsByMonitor(ctx, monitor.ID, 1)
	if err != nil || len(incidents) != 1 {
		t.Fatalf("incidents: %v %v", incidents, err)
	}
	incidentID := incidents[0].ID
	if err := st.AddIncidentEvent(ctx, incidentID, "second timeline note"); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAlertSilence(ctx, store.AlertSilence{
		Name: "Operator maintenance", Matchers: map[string]string{"monitor": monitor.ID}, Comment: "deploy window",
		StartsAt: time.Now().UTC(), EndsAt: time.Now().UTC().Add(time.Hour), CreatedBy: "owner@example.test",
	}); err != nil {
		t.Fatal(err)
	}
	host, agentToken, err := st.CreateHost(ctx, store.DefaultProjectID, store.HostInput{Name: "node-1", Hostname: "node-1.example", Role: "web"})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.UpsertHostContainer(ctx, host.ID, store.HostContainerInput{ContainerID: "c1", Name: "api", Image: "nginx:latest", State: "running", Health: "healthy"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateDashboard(ctx, store.DashboardInput{Name: "Operator board", Description: "board description"}); err != nil {
		t.Fatal(err)
	}
	now := time.Now().UTC()
	if _, err := st.CreateMaintenanceWindow(ctx, store.MaintenanceWindow{Title: "Deploy window", StartsAt: now.Add(-time.Hour), EndsAt: now.Add(time.Hour)}); err != nil {
		t.Fatal(err)
	}
	es := entity.New(pool)
	if _, err := es.UpsertEntity(ctx, "ent_task_test", "host", "node-1", "node-1", json.RawMessage(`{"role":"web"}`)); err != nil {
		t.Fatal(err)
	}
	entityID := "ent_task_test"
	if _, err := es.RecordChangeEvent(ctx, entity.ChangeInput{EntityID: &entityID, Kind: "deploy", Title: "Deploy 1", Version: "1"}); err != nil {
		t.Fatal(err)
	}
	access := Access{
		Read: true, Write: true, Metrics: taskMetricsStub{}, WorkspaceRole: "owner", UserRole: "owner",
		Actor: store.MCPWriteActor{Type: "api_key", ID: "key_task", UserID: "usr_task"}, PublicURL: "http://localhost", UserID: "usr_task",
		WorkspaceID: store.DefaultWorkspaceID, ProjectID: store.DefaultProjectID,
	}
	session := connectAccessTestClient(t, st, access)

	tools, err := session.ListTools(ctx, nil)
	if err != nil {
		t.Fatal(err)
	}
	byName := map[string]*sdkmcp.Tool{}
	for _, tool := range tools.Tools {
		byName[tool.Name] = tool
		if tool.Annotations == nil {
			t.Errorf("tool %s has no annotations", tool.Name)
		}
	}
	if len(byName) != 36 {
		t.Fatalf("task tool count = %d, want 36: %v", len(byName), len(byName))
	}
	for _, alias := range []string{"list_domains", "list_monitors", "list_incidents", "list_issues"} {
		if byName[alias] == nil {
			t.Errorf("alias %s is not registered", alias)
		}
	}
	alertTool := byName["search_alerts"]
	if alertTool == nil {
		t.Fatal("search_alerts missing")
	}
	alertSchema := taskSchemaMap(t, alertTool.InputSchema)
	props := alertSchema["properties"].(map[string]any)
	resourceProp := props["resource"].(map[string]any)
	enumVals := resourceProp["enum"].([]any)
	foundSilences := false
	for _, v := range enumVals {
		if v == "silences" {
			foundSilences = true
		}
	}
	if !foundSilences {
		t.Fatalf("search_alerts schema lacks resource enum silences: %#v", resourceProp)
	}
	if examples, ok := alertSchema["examples"].([]any); !ok || len(examples) == 0 {
		t.Fatalf("search_alerts schema lacks examples: %#v", alertSchema)
	}
	createSilenceTool := byName["create_silence"]
	if createSilenceTool == nil || createSilenceTool.Annotations == nil || createSilenceTool.Annotations.DestructiveHint == nil || !*createSilenceTool.Annotations.DestructiveHint {
		t.Fatalf("create_silence annotation is not destructive: %#v", createSilenceTool)
	}

	// Paginated domain search with continuation cursor.
	first := callStructured(t, session, "search_domains", map[string]any{"limit": 1})
	if first["count"] != json.Number("1") || first["nextCursor"] == nil || first["total"] != json.Number("2") {
		t.Fatalf("search_domains page 1 = %#v", first)
	}
	second := callStructured(t, session, "search_domains", map[string]any{"limit": 1, "cursor": first["nextCursor"]})
	if second["count"] != json.Number("1") || second["nextCursor"] != nil {
		t.Fatalf("search_domains page 2 = %#v", second)
	}
	if alias := callStructured(t, session, "list_domains", map[string]any{}); alias["count"] != json.Number("2") {
		t.Fatalf("list_domains alias = %#v", alias)
	}
	if monitors := callStructured(t, session, "search_monitors", map[string]any{"status": "up"}); monitors["count"] != json.Number("1") {
		t.Fatalf("search_monitors = %#v", monitors)
	}
	if incidentsOut := callStructured(t, session, "search_incidents", map[string]any{"state": "open"}); incidentsOut["count"] != json.Number("1") {
		t.Fatalf("search_incidents = %#v", incidentsOut)
	}

	// Incident timeline pagination and untrusted markers.
	incidentPage := callStructured(t, session, "get_incident", map[string]any{"id": incidentID, "eventLimit": 1})
	if incidentPage["eventsTruncated"] != true || incidentPage["eventsNextCursor"] == nil {
		t.Fatalf("get_incident page 1 = %#v", incidentPage)
	}
	if untrusted, _ := incidentPage["untrustedFields"].([]any); len(untrusted) == 0 {
		t.Fatalf("get_incident did not mark untrusted data: %#v", incidentPage)
	}
	older := callStructured(t, session, "get_incident", map[string]any{"id": incidentID, "eventLimit": 1, "eventCursor": incidentPage["eventsNextCursor"]})
	if older["eventsTruncated"] != false || len(older["events"].([]any)) != 1 {
		t.Fatalf("get_incident page 2 = %#v", older)
	}

	if alerts := callStructured(t, session, "search_alerts", map[string]any{"resource": "silences"}); alerts["count"] != json.Number("1") || alerts["untrustedFields"] == nil {
		t.Fatalf("search_alerts silences = %#v", alerts)
	}
	if oncall := callStructured(t, session, "search_alerts", map[string]any{"resource": "oncall-current"}); oncall["count"] != json.Number("0") {
		t.Fatalf("search_alerts oncall-current = %#v", oncall)
	}

	// Hosts and Proxmox summaries must not expose the agent token.
	hosts := callStructured(t, session, "search_hosts", map[string]any{"resource": "hosts"})
	hostJSON, _ := json.Marshal(hosts)
	if !strings.Contains(string(hostJSON), "node-1") || strings.Contains(string(hostJSON), agentToken) || strings.Contains(string(hostJSON), "tokenHash") {
		t.Fatalf("search_hosts leaked token or missed host: %s", hostJSON)
	}
	if containers := callStructured(t, session, "search_hosts", map[string]any{"resource": "containers", "hostId": host.ID}); containers["count"] != json.Number("1") {
		t.Fatalf("search_hosts containers = %#v", containers)
	}
	hostDetail := callStructured(t, session, "get_host", map[string]any{"id": host.ID})
	if hostDetail["uiUrl"] == nil || len(hostDetail["containers"].([]any)) != 1 {
		t.Fatalf("get_host = %#v", hostDetail)
	}

	if entitiesOut := callStructured(t, session, "search_entities", map[string]any{"resource": "entities"}); entitiesOut["count"] == json.Number("0") {
		t.Fatalf("search_entities = %#v", entitiesOut)
	}
	if entityDetail := callStructured(t, session, "get_entity", map[string]any{"id": "ent_task_test"}); entityDetail["entity"] == nil || entityDetail["untrustedFields"] == nil {
		t.Fatalf("get_entity = %#v", entityDetail)
	}
	if dashboards := callStructured(t, session, "search_dashboards", map[string]any{"resource": "dashboards"}); dashboards["count"] != json.Number("1") {
		t.Fatalf("search_dashboards = %#v", dashboards)
	}
	if builtins := callStructured(t, session, "search_dashboards", map[string]any{"resource": "builtins"}); builtins["count"] == json.Number("0") {
		t.Fatalf("search_dashboards builtins = %#v", builtins)
	}
	if pages := callStructured(t, session, "search_status_pages", map[string]any{}); pages["count"] != json.Number("1") {
		t.Fatalf("search_status_pages = %#v", pages)
	}
	page := callStructured(t, session, "get_status_page", map[string]any{"slug": "public"})
	if page["uiUrl"] == nil {
		t.Fatalf("get_status_page lacks uiUrl: %#v", page)
	}

	if metricLabels := callStructured(t, session, "search_metrics", map[string]any{"resource": "labels"}); metricLabels["available"] != true || len(metricLabels["data"].([]any)) != 2 {
		t.Fatalf("search_metrics labels = %#v", metricLabels)
	}
	if events := callStructured(t, session, "query_events", map[string]any{"resource": "schema"}); events["sampled"] == nil {
		t.Fatalf("query_events schema = %#v", events)
	}
	if analytics := callStructured(t, session, "search_analytics", map[string]any{"resource": "overview"}); analytics["available"] != false {
		t.Fatalf("search_analytics without ClickHouse should degrade: %#v", analytics)
	}
	if sessionsOut := callStructured(t, session, "search_sessions", map[string]any{"resource": "sessions"}); sessionsOut["available"] != false {
		t.Fatalf("search_sessions without ClickHouse should degrade: %#v", sessionsOut)
	}
	if inboxOut := callStructured(t, session, "search_inbox", map[string]any{"resource": "address"}); inboxOut["found"] != false {
		t.Fatalf("search_inbox address = %#v", inboxOut)
	}
	if calendarOut := callStructured(t, session, "get_calendar", map[string]any{"resource": "maintenance"}); calendarOut["count"] != json.Number("1") {
		t.Fatalf("get_calendar maintenance = %#v", calendarOut)
	}
	if calendarOut := callStructured(t, session, "get_calendar", map[string]any{"resource": "calendar", "limit": 1}); calendarOut["nextCursor"] == nil {
		t.Fatalf("get_calendar pagination = %#v", calendarOut)
	}

	for _, resource := range []string{"settings", "modules", "telemetry", "audit", "channels", "notification-rules", "ingest", "error-keys", "me"} {
		out := callStructured(t, session, "get_platform_status", map[string]any{"resource": resource})
		if out["resource"] != resource {
			t.Fatalf("get_platform_status %s = %#v", resource, out)
		}
		if resource == "channels" {
			raw, _ := json.Marshal(out)
			if strings.Contains(string(raw), `"target"`) || strings.Contains(string(raw), `"config"`) {
				t.Fatalf("get_platform_status channels leaked target/config: %s", raw)
			}
		}
	}

	// Resources, paged large-object template and prompts.
	res, err := session.ListResources(ctx, nil)
	if err != nil || len(res.Resources) != 3 {
		t.Fatalf("resources = %#v err=%v", res, err)
	}
	docsRes, err := session.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: "crowsnest://docs/mcp"})
	if err != nil || len(docsRes.Contents) != 1 || !strings.Contains(docsRes.Contents[0].Text, "crowsnest MCP") {
		t.Fatalf("docs resource = %#v err=%v", docsRes, err)
	}
	templates, err := session.ListResourceTemplates(ctx, nil)
	if err != nil || len(templates.ResourceTemplates) != 3 {
		t.Fatalf("resource templates = %#v err=%v", templates, err)
	}
	incidentRes, err := session.ReadResource(ctx, &sdkmcp.ReadResourceParams{URI: "crowsnest://incident/" + incidentID + "/events?limit=1"})
	if err != nil || len(incidentRes.Contents) != 1 || !strings.Contains(incidentRes.Contents[0].Text, "untrustedFields") {
		t.Fatalf("incident events resource = %#v err=%v", incidentRes, err)
	}
	prompts, err := session.ListPrompts(ctx, nil)
	if err != nil || len(prompts.Prompts) != 3 {
		t.Fatalf("prompts = %#v err=%v", prompts, err)
	}
	prompt, err := session.GetPrompt(ctx, &sdkmcp.GetPromptParams{Name: "triage_incident", Arguments: map[string]string{"incidentId": incidentID}})
	if err != nil || len(prompt.Messages) != 1 || !strings.Contains(prompt.Messages[0].Content.(*sdkmcp.TextContent).Text, incidentID) {
		t.Fatalf("triage prompt = %#v err=%v", prompt, err)
	}

	// Preview and confirmed create_silence writes keep receipts and audit consistent.
	preview := callStructured(t, session, "create_silence", map[string]any{"name": "Task silence", "idempotencyKey": "task-sil-1"})
	if preview["preview"] != true {
		t.Fatalf("create_silence preview = %#v", preview)
	}
	created := callStructured(t, session, "create_silence", map[string]any{"name": "Task silence", "matchers": map[string]any{"monitor": monitor.ID}, "durationMinutes": 15, "idempotencyKey": "task-sil-1", "confirm": true})
	if created["changed"] != true || created["silenceId"] == nil {
		t.Fatalf("create_silence confirm = %#v", created)
	}
	replay := callStructured(t, session, "create_silence", map[string]any{"name": "Task silence", "matchers": map[string]any{"monitor": monitor.ID}, "durationMinutes": 15, "idempotencyKey": "task-sil-1", "confirm": true})
	if replay["replayed"] != true || replay["silenceId"] != created["silenceId"] {
		t.Fatalf("create_silence replay = %#v", replay)
	}
}

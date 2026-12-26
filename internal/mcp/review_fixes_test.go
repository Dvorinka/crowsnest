package mcp

import (
	"context"
	"encoding/json"
	"strings"
	"testing"
	"time"

	sdkmcp "github.com/modelcontextprotocol/go-sdk/mcp"

	eventpkg "github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestQueryEventsCursorEmptySingletonAndScrubbing(t *testing.T) {
	st := store.New(testdb.New(t))
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	session := connectTestClient(t, st)

	empty := callStructured(t, session, "query_events", map[string]any{"resource": "events", "name": "absent"})
	if empty["count"] != json.Number("0") || len(empty["items"].([]any)) != 0 {
		t.Fatalf("empty events = %#v", empty)
	}
	if empty["nextBefore"] != json.Number("0") {
		t.Fatalf("empty nextBefore = %#v, want 0", empty["nextBefore"])
	}

	props := map[string]any{
		"safe": 1, "email": "person@example.test", "nested": map[string]any{"password": "hunter2", "count": 2},
		"list": []any{map[string]any{"phone": "+420123456789", "ok": true}},
	}
	if _, err := st.InsertEvents(ctx, "http", "", "scope", []eventpkg.Event{
		{DedupeID: "d1", Name: "click", Time: time.Now().UTC().Add(-2 * time.Minute), DistinctID: "person@example.test", Props: props},
		{DedupeID: "d2", Name: "click", Time: time.Now().UTC().Add(-time.Minute), DistinctID: "person@example.test", Props: props},
		{DedupeID: "d3", Name: "click", Time: time.Now().UTC(), DistinctID: "person@example.test", Props: props},
	}); err != nil {
		t.Fatal(err)
	}
	rows, err := st.DB().Query(ctx, `SELECT id FROM app_events ORDER BY id`)
	if err != nil {
		t.Fatal(err)
	}
	var ids []int64
	for rows.Next() {
		var id int64
		if err := rows.Scan(&id); err != nil {
			t.Fatal(err)
		}
		ids = append(ids, id)
	}
	rows.Close()
	if len(ids) != 3 || ids[1] != ids[0]+1 || ids[2] != ids[1]+1 {
		t.Fatalf("event ids not consecutive: %v", ids)
	}

	page := callStructured(t, session, "query_events", map[string]any{"resource": "events", "limit": 2})
	if page["count"] != json.Number("2") {
		t.Fatalf("page count = %#v", page)
	}
	if page["nextBefore"] != json.Number(itoa(ids[1])) {
		t.Fatalf("nextBefore = %#v, want last returned id %d", page["nextBefore"], ids[1])
	}
	raw, _ := json.Marshal(page)
	for _, secret := range []string{"person@example.test", "hunter2", "+420123456789"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("event projection leaked %q: %s", secret, raw)
		}
	}
	for _, want := range []string{`"safe":1`, `"email":"(hidden)"`, `"password":"(hidden)"`, `"phone":"(hidden)"`} {
		if !strings.Contains(string(raw), want) {
			t.Fatalf("event projection missing %q: %s", want, raw)
		}
	}
	older := callStructured(t, session, "query_events", map[string]any{"resource": "events", "limit": 2, "before": page["nextBefore"]})
	if older["count"] != json.Number("1") || older["nextBefore"] != json.Number(itoa(ids[0])) {
		t.Fatalf("older page = %#v, want remaining id %d", older, ids[0])
	}
	singleton := callStructured(t, session, "query_events", map[string]any{"resource": "events", "limit": 1})
	if singleton["count"] != json.Number("1") || singleton["nextBefore"] != json.Number(itoa(ids[2])) {
		t.Fatalf("singleton page = %#v", singleton)
	}
	done := callStructured(t, session, "query_events", map[string]any{"resource": "events", "limit": 2, "before": older["nextBefore"]})
	if done["count"] != json.Number("0") || done["nextBefore"] != older["nextBefore"] {
		t.Fatalf("end of pagination = %#v", done)
	}

	if _, err := st.InsertEvents(ctx, "http", "", "scope", []eventpkg.Event{
		{DedupeID: "bad-array", Name: "bad-payload", Time: time.Now().UTC(), Props: map[string]any{"k": "v"}},
		{DedupeID: "bad-scalar", Name: "bad-payload", Time: time.Now().UTC(), Props: map[string]any{"k": "v"}},
	}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(ctx, `UPDATE app_events SET props = '["array-secret"]'::jsonb WHERE dedupe_id = 'bad-array'`); err != nil {
		t.Fatal(err)
	}
	if _, err := st.DB().Exec(ctx, `UPDATE app_events SET props = '"scalar-secret"'::jsonb WHERE dedupe_id = 'bad-scalar'`); err != nil {
		t.Fatal(err)
	}
	bad := callStructured(t, session, "query_events", map[string]any{"resource": "events", "name": "bad-payload"})
	badRaw, _ := json.Marshal(bad)
	if strings.Contains(string(badRaw), "array-secret") || strings.Contains(string(badRaw), "scalar-secret") {
		t.Fatalf("malformed payload leaked: %s", badRaw)
	}
	for _, item := range bad["items"].([]any) {
		if item.(map[string]any)["properties"] != "(hidden)" {
			t.Fatalf("malformed payload not hidden: %#v", item)
		}
	}
}

func itoa(v int64) string {
	raw, _ := json.Marshal(v)
	return string(raw)
}

func TestReviewUntrustedProjectionsAndMinimalIssueEvents(t *testing.T) {
	st := store.New(testdb.New(t))
	enableProjectModules(t, st)
	_, monitor := seedInventory(t, st)
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	incidents, err := st.IncidentsByMonitor(ctx, monitor.ID, 1)
	if err != nil || len(incidents) != 1 {
		t.Fatalf("incidents: %v %v", incidents, err)
	}
	issue, _, err := st.InsertErrorEvent(ctx, store.ErrorEventInput{
		EventID: "evt-review-1", GroupKey: "grp-review", Title: "Error <script>alert(1)</script>", Culprit: "checkout.handler",
		Message: "boom customer-visible", ExceptionType: "TypeError", ExceptionValue: "undefined is not a function",
		Stacktrace: json.RawMessage(`[{"file":"secret-stack.ts"}]`), Breadcrumbs: json.RawMessage(`[{"message":"secret-crumb"}]`),
		Request: json.RawMessage(`{"headers":{"authorization":"request-secret"}}`), UserContext: json.RawMessage(`{"email":"user-secret@example.test"}`),
		Payload: json.RawMessage(`{"raw":"payload-secret"}`),
		Level:   "error", Environment: "production", Release: "1.2.3", OccurredAt: time.Now().UTC(),
	})
	if err != nil {
		t.Fatal(err)
	}
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "api", Subject: "Need help <b>now</b>", Body: "Customer message body", Email: "cust@example.test",
		Name: "Cust Name", Company: "Cust Co", Context: json.RawMessage(`{"plan":"context-plan","email":"ctx@example.test"}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	session := connectTestClient(t, st)

	// Issue events are a minimal projection with every external text field
	// labeled untrusted; raw request/user/payload/stack data is not returned.
	issueOut := callStructured(t, session, "get_issue", map[string]any{"id": issue.ID})
	issueRaw, _ := json.Marshal(issueOut)
	for _, secret := range []string{"request-secret", "user-secret@example.test", "payload-secret", "secret-stack.ts", "secret-crumb"} {
		if strings.Contains(string(issueRaw), secret) {
			t.Fatalf("get_issue leaked %q: %s", secret, issueRaw)
		}
	}
	fields := stringSlice(issueOut["untrustedFields"])
	for _, want := range []string{"issue.title", "issue.culprit", "events[].message", "events[].culprit", "events[].exceptionType", "events[].exceptionValue"} {
		if !contains(fields, want) {
			t.Errorf("get_issue untrustedFields missing %q: %v", want, fields)
		}
	}
	if out, err := session.ReadResource(ctx, readResourceParams("crowsnest://issue/"+issue.ID+"/events")); err != nil {
		t.Fatalf("read issue resource: %v", err)
	} else if !strings.Contains(out.Contents[0].Text, `"events[].message"`) {
		t.Fatalf("issue resource missing untrusted marker: %s", out.Contents[0].Text)
	}

	// Incident, monitor and status page untrusted fields cover titles/names/targets.
	incidentOut := callStructured(t, session, "get_incident", map[string]any{"id": incidents[0].ID})
	for _, want := range []string{"incident.title", "incident.monitorName", "events[].text", "sightline.leadingTitle"} {
		if !contains(stringSlice(incidentOut["untrustedFields"]), want) {
			t.Errorf("get_incident untrustedFields missing %q: %v", want, incidentOut["untrustedFields"])
		}
	}
	monitorOut := callStructured(t, session, "get_monitor", map[string]any{"id": monitor.ID})
	for _, want := range []string{"monitor.name", "monitor.target", "incidents[].title", "incidents[].monitorName"} {
		if !contains(stringSlice(monitorOut["untrustedFields"]), want) {
			t.Errorf("get_monitor untrustedFields missing %q: %v", want, monitorOut["untrustedFields"])
		}
	}
	pagesOut := callStructured(t, session, "search_status_pages", map[string]any{})
	for _, want := range []string{"statusPages[].title", "statusPages[].slug"} {
		if !contains(stringSlice(pagesOut["untrustedFields"]), want) {
			t.Errorf("search_status_pages untrustedFields missing %q: %v", want, pagesOut["untrustedFields"])
		}
	}

	// Inbox authors and context are marked untrusted in list, detail and resource.
	convs := callStructured(t, session, "search_inbox", map[string]any{"resource": "conversations"})
	for _, want := range []string{"items[].subject", "items[].context", "items[].customer.name", "items[].customer.email"} {
		if !contains(stringSlice(convs["untrustedFields"]), want) {
			t.Errorf("search_inbox conversations missing %q: %v", want, convs["untrustedFields"])
		}
	}
	detail := callStructured(t, session, "search_inbox", map[string]any{"conversationId": conv.ID})
	for _, want := range []string{"conversation.subject", "conversation.context", "conversation.messages[].authorName", "conversation.messages[].body", "customer.name", "customer.email"} {
		if !contains(stringSlice(detail["untrustedFields"]), want) {
			t.Errorf("search_inbox detail missing %q: %v", want, detail["untrustedFields"])
		}
	}
	msgRes, err := session.ReadResource(ctx, readResourceParams("crowsnest://conversation/"+conv.ID+"/messages"))
	if err != nil {
		t.Fatalf("read conversation resource: %v", err)
	}
	if !strings.Contains(msgRes.Contents[0].Text, `"messages[].authorName"`) {
		t.Fatalf("conversation resource missing author marker: %s", msgRes.Contents[0].Text)
	}
}

func stringSlice(v any) []string {
	switch x := v.(type) {
	case []string:
		return x
	case []any:
		out := make([]string, 0, len(x))
		for _, item := range x {
			if s, ok := item.(string); ok {
				out = append(out, s)
			}
		}
		return out
	}
	return nil
}

func contains(items []string, want string) bool {
	for _, item := range items {
		if item == want {
			return true
		}
	}
	return false
}

func TestAnalyticsAndSessionOutputsMaskPersonalIdentifiers(t *testing.T) {
	rawDistinct := "distinct-user@example.test"
	rawPerson := "person-raw-identifier-123"
	rawEvent := "raw-click-event-name"
	roles := map[string]string{"email": "personal"}
	detail := scrubAnalyticsPersonDetail(telemetry.AnalyticsPersonDetail{
		Person: telemetry.AnalyticsPerson{
			ID: "person_profile_1", DistinctIDs: []string{rawDistinct},
			Properties: map[string]any{"email": "owner@example.test", "plan": "pro", "nested": map[string]any{"phone": "+420123456789"}},
			LastEvent:  rawEvent,
		},
		Events: []telemetry.AnalyticsPersonEvent{{
			ID: "evt_1", Event: rawEvent, Properties: map[string]any{"email": "owner@example.test", "safe": true},
		}},
		Sessions: []telemetry.ReplaySessionSummary{{
			ProjectID: "proj_default", SessionID: "sess_1", DistinctID: rawDistinct, PersonID: rawPerson,
			Browser: "Chrome", Device: "desktop", Country: "CZ",
		}},
	}, roles)
	analyticsOut := markUntrusted(map[string]any{"available": true, "resource": "person", "person": detail}, analyticsUntrustedFields()...)
	raw, _ := json.Marshal(analyticsOut)
	for _, secret := range []string{rawDistinct, rawPerson, "owner@example.test", "+420123456789"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("analytics person output leaked %q: %s", secret, raw)
		}
	}
	session := detail.Sessions[0]
	if session.ProjectID != "" || session.DistinctID != "(hidden)" || session.PersonID != "(hidden)" {
		t.Fatalf("person session identifiers not masked: %+v", session)
	}
	if detail.Person.DistinctIDs[0] != "(hidden)" || detail.Person.Properties["email"] != "(hidden)" {
		t.Fatalf("person identifiers/properties not masked: %+v", detail.Person)
	}
	for _, want := range []string{
		"person.events[].event", "person.events[].properties", "person.distinctIds",
		"person.sessions[].distinctId", "person.sessions[].personId",
		"person.sessions[].browser", "person.sessions[].device", "person.sessions[].country",
	} {
		if !contains(stringSlice(analyticsOut["untrustedFields"]), want) {
			t.Errorf("analytics untrustedFields missing %q: %v", want, analyticsOut["untrustedFields"])
		}
	}

	sessions := scrubReplaySessions([]telemetry.ReplaySessionSummary{{
		ProjectID: "proj_default", SessionID: "sess_2", DistinctID: rawDistinct, PersonID: rawPerson,
		Browser: "Firefox", Device: "mobile", Country: "CZ",
	}})
	sessionsOut := markUntrusted(map[string]any{"available": true, "resource": "sessions", "sessions": sessions}, sessionsUntrustedFields()...)
	sessionRaw, _ := json.Marshal(sessionsOut)
	for _, secret := range []string{rawDistinct, rawPerson, "proj_default"} {
		if strings.Contains(string(sessionRaw), secret) {
			t.Fatalf("search_sessions output leaked %q: %s", secret, sessionRaw)
		}
	}
	if sessions[0].DistinctID != "(hidden)" || sessions[0].PersonID != "(hidden)" || sessions[0].ProjectID != "" {
		t.Fatalf("replay session identifiers not masked: %+v", sessions[0])
	}
	for _, want := range []string{"sessions[].distinctId", "sessions[].personId"} {
		if !contains(stringSlice(sessionsOut["untrustedFields"]), want) {
			t.Errorf("search_sessions untrustedFields missing %q: %v", want, sessionsOut["untrustedFields"])
		}
	}
	single := telemetry.ReplaySessionSummary{ProjectID: "proj_default", DistinctID: rawDistinct, PersonID: rawPerson}
	maskReplaySession(&single)
	if single.ProjectID != "" || single.DistinctID != "(hidden)" || single.PersonID != "(hidden)" {
		t.Fatalf("single replay session not masked: %+v", single)
	}
}

func TestAcknowledgeIncidentPersistsAcknowledgedAtAndReplays(t *testing.T) {
	st := store.New(testdb.New(t))
	enableProjectModules(t, st, "uptime")
	_, monitor := seedInventory(t, st)
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	incidents, err := st.IncidentsByMonitor(ctx, monitor.ID, 1)
	if err != nil || len(incidents) != 1 {
		t.Fatalf("incidents: %v %v", incidents, err)
	}
	incidentID := incidents[0].ID
	open, err := st.OpenUnacknowledgedIncidents(ctx)
	if err != nil || len(open) != 1 || open[0].ID != incidentID {
		t.Fatalf("unacknowledged before ack = %+v err=%v", open, err)
	}
	session := connectAccessTestClient(t, st, Access{Write: true, WorkspaceRole: "owner", Actor: store.MCPWriteActor{Type: "api_key", ID: "key-ack", UserID: "usr-ack"}})
	args := map[string]any{"id": incidentID, "idempotencyKey": "ack-fix-1"}
	first := callStructured(t, session, store.MCPWriteAcknowledgeIncident, args)
	if first["changed"] != true || first["acknowledgedAt"] == nil || first["replayed"] != false {
		t.Fatalf("ack first = %#v", first)
	}
	var ackedAt, escalatedAt *time.Time
	if err := st.DB().QueryRow(ctx, `SELECT acknowledged_at, escalated_at FROM incidents WHERE id = $1`, incidentID).Scan(&ackedAt, &escalatedAt); err != nil {
		t.Fatal(err)
	}
	if ackedAt == nil || escalatedAt == nil {
		t.Fatalf("ack did not persist acknowledged_at/escalated_at: acked=%v escalated=%v", ackedAt, escalatedAt)
	}
	open, err = st.OpenUnacknowledgedIncidents(ctx)
	if err != nil || len(open) != 0 {
		t.Fatalf("unacknowledged after ack = %+v err=%v", open, err)
	}
	eventsBefore, err := st.IncidentEvents(ctx, incidentID)
	if err != nil {
		t.Fatal(err)
	}
	replay := callStructured(t, session, store.MCPWriteAcknowledgeIncident, args)
	if replay["replayed"] != true || replay["acknowledgedAt"] != first["acknowledgedAt"] {
		t.Fatalf("ack replay = %#v first=%#v", replay, first)
	}
	eventsAfter, err := st.IncidentEvents(ctx, incidentID)
	if err != nil || len(eventsAfter) != len(eventsBefore) {
		t.Fatalf("ack replay duplicated timeline: before=%d after=%d err=%v", len(eventsBefore), len(eventsAfter), err)
	}
}

func TestScrapeTargetURLSanitizedInMCPOutputOnly(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	enableProjectModules(t, st, "metrics")
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	rawURL := "https://user:userpass@metrics.example.test/path?token=query-secret#frag-secret"
	if _, err := st.CreateScrapeTarget(ctx, store.ScrapeTarget{Name: "node", Job: "node", URL: rawURL, IntervalSeconds: 30, TimeoutSeconds: 10}); err != nil {
		t.Fatal(err)
	}
	access := Access{Read: true, Metrics: taskMetricsStub{}, WorkspaceRole: "owner", ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID}
	session := connectAccessTestClient(t, st, access)
	out := callStructured(t, session, "search_metrics", map[string]any{"resource": "targets"})
	raw, _ := json.Marshal(out)
	for _, secret := range []string{"userpass", "query-secret", "frag-secret"} {
		if strings.Contains(string(raw), secret) {
			t.Fatalf("search_metrics targets leaked %q: %s", secret, raw)
		}
	}
	data, ok := out["data"].([]any)
	if !ok || len(data) != 1 {
		t.Fatalf("targets data = %#v", out["data"])
	}
	item := data[0].(map[string]any)
	if item["url"] != "https://metrics.example.test/path" {
		t.Fatalf("sanitized url = %v", item["url"])
	}
	stored, err := st.ListScrapeTargets(ctx)
	if err != nil || len(stored) != 1 || stored[0].URL != rawURL {
		t.Fatalf("stored scrape target changed: %+v err=%v", stored, err)
	}
}

func TestGetPlatformStatusPropagatesListProjectsErrors(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	if _, err := pool.Exec(ctx, `INSERT INTO users (id, email, name, password_hash, role) VALUES ('usr_list_err', 'list-err@example.test', 'List Err', 'x', 'owner')`); err != nil {
		t.Fatal(err)
	}
	// A malformed workspace id passes the workspace listing query but fails
	// ListProjects validation, so the error must propagate instead of being
	// silently replaced with an empty project list.
	if _, err := pool.Exec(ctx, `INSERT INTO workspace (id, name, slug) VALUES ('bad workspace id', 'Bad', 'bad-ws')`); err != nil {
		t.Fatal(err)
	}
	if _, err := pool.Exec(ctx, `INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('bad workspace id', 'usr_list_err', 'owner')`); err != nil {
		t.Fatal(err)
	}
	s := &server{
		store: st,
		access: Access{
			Read: true, UserID: "usr_list_err", WorkspaceID: store.DefaultWorkspaceID,
			ProjectID: store.DefaultProjectID, WorkspaceRole: "owner",
		},
	}
	if _, _, err := s.getPlatformStatus(ctx, nil, platformStatusInput{Resource: "workspaces"}); err == nil {
		t.Fatal("get_platform_status workspaces swallowed ListProjects error")
	}
}

func readResourceParams(uri string) *sdkmcp.ReadResourceParams {
	return &sdkmcp.ReadResourceParams{URI: uri}
}

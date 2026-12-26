package work

import (
	"context"
	"encoding/json"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/events"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func enableInboxModule(t *testing.T, ctx context.Context, st *store.Store) {
	t.Helper()
	if _, err := st.DB().Exec(ctx, `
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days)
		VALUES ($1,'inbox',true,'{}'::jsonb,90)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true`, store.DefaultProjectID); err != nil {
		t.Fatal(err)
	}
}

func TestInboxContextWithoutTelemetryKeepsLiteContext(t *testing.T) {
	ctx := context.Background()
	pool := testdb.New(t)
	st := store.New(pool)
	enableInboxModule(t, ctx, st)
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "api", Subject: "Checkout broken", Body: "The pay button fails",
		Email: "alice@example.test", ExternalID: "alice",
		Context: json.RawMessage(`{"url":"https://shop.example/checkout","sessionId":"s-1","consoleErrors":["TypeError: x"],"failedRequests":[{"url":"/pay","status":500}]}`),
	})
	if err != nil {
		t.Fatal(err)
	}
	before, err := st.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	job := inboxJob(t, "inbox.context", map[string]any{
		"workspace_id": store.DefaultWorkspaceID, "project_id": store.DefaultProjectID, "conversation_id": conv.ID,
	})

	// Locally ingested projects boot without ClickHouse.
	if err := (Deps{Store: st}).inboxContext(ctx, job); err != nil {
		t.Fatal(err)
	}
	after, err := st.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(after.Context) != string(before.Context) {
		t.Fatalf("Lite context changed without telemetry:\nbefore=%s\nafter=%s", before.Context, after.Context)
	}
	if _, ok := inboxFullContextValueForTest(t, after.Context); ok {
		t.Fatal("fullContext was stored without telemetry")
	}

	// Configured but unreachable ClickHouse also leaves Lite untouched.
	tel, err := telemetry.Open(ctx, telemetry.Config{URL: "clickhouse://u:p@127.0.0.1:1/db"})
	if err != nil {
		t.Fatal(err)
	}
	defer tel.Close()
	if err := (Deps{Store: st, Telemetry: tel}).inboxContext(ctx, job); err != nil {
		t.Fatal(err)
	}
	after, err = st.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	if string(after.Context) != string(before.Context) {
		t.Fatalf("Lite context changed with unavailable ClickHouse:\nbefore=%s\nafter=%s", before.Context, after.Context)
	}
}

func inboxFullContextValueForTest(t *testing.T, raw json.RawMessage) (map[string]any, bool) {
	t.Helper()
	ctxMap := map[string]any{}
	if err := json.Unmarshal(raw, &ctxMap); err != nil {
		t.Fatal(err)
	}
	full, ok := ctxMap["fullContext"].(map[string]any)
	return full, ok
}

type fakeInboxTelemetry struct {
	logs       []telemetry.LogRow
	traces     []telemetry.TraceRow
	logsErr    error
	tracesErr  error
	logQuery   string
	traceQuery string
	logStart   time.Time
	logEnd     time.Time
	traceStart time.Time
	traceEnd   time.Time
	logLimit   int
	logTimeout time.Duration
}

func (f *fakeInboxTelemetry) SearchLogs(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]telemetry.LogRow, error) {
	f.logQuery, f.logStart, f.logEnd, f.logLimit, f.logTimeout = input, start, end, limit, timeout
	return f.logs, f.logsErr
}

func (f *fakeInboxTelemetry) SearchTraces(ctx context.Context, projectID, input string, start, end time.Time, limit int, timeout time.Duration) ([]telemetry.TraceRow, error) {
	f.traceQuery, f.traceStart, f.traceEnd = input, start, end
	return f.traces, f.tracesErr
}

func TestBuildInboxFullContextBoundsWindowAndRows(t *testing.T) {
	created := time.Date(2026, 12, 25, 12, 0, 0, 0, time.UTC)
	conv := store.Conversation{
		ID:        "conv_1",
		Context:   json.RawMessage(`{"url":"https://shop.example/checkout","sessionId":"s-1"}`),
		CreatedAt: created,
		Customer:  &store.Customer{ExternalID: "ext-alice", Email: "alice@example.test"},
	}
	logs := make([]telemetry.LogRow, 0, 30)
	for i := 0; i < 30; i++ {
		body := "failed request"
		if i == 0 {
			body = strings.Repeat("boom ", 200)
		}
		logs = append(logs, telemetry.LogRow{
			Timestamp: created.Add(-time.Minute), TraceID: "trace-1", SpanID: "span-1",
			SeverityText: "ERROR", ServiceName: "web", Body: body,
		})
	}
	traces := []telemetry.TraceRow{
		{Timestamp: created.Add(-time.Minute), TraceID: "trace-1", SpanID: "span-1", SpanName: "POST /pay", ServiceName: "api", Duration: 250_000_000, StatusCode: "error", StatusMessage: "payment declined"},
		{Timestamp: created.Add(-2 * time.Minute), TraceID: "trace-2", SpanID: "span-2", SpanName: "GET /cart", ServiceName: "api", Duration: 10_000_000, StatusCode: "ok"},
	}
	fake := &fakeInboxTelemetry{logs: logs, traces: traces}
	full, ok := buildInboxFullContext(context.Background(), fake, nil, store.DefaultProjectID, conv)
	if !ok {
		t.Fatal("expected full context when telemetry queries succeed")
	}
	if !full.WindowEnd.Equal(created) || !full.WindowStart.Equal(created.Add(-5*time.Minute)) {
		t.Fatalf("window = %v .. %v, want %v .. %v", full.WindowStart, full.WindowEnd, created.Add(-5*time.Minute), created)
	}
	if fake.logLimit != inboxFullContextLimit || fake.logTimeout != inboxFullContextTimeout {
		t.Fatalf("log bounds limit=%d timeout=%v", fake.logLimit, fake.logTimeout)
	}
	if !strings.Contains(fake.logQuery, `"s-1"`) || !strings.Contains(fake.logQuery, `"https://shop.example/checkout"`) || !strings.Contains(fake.logQuery, `"ext-alice"`) {
		t.Fatalf("query = %q", fake.logQuery)
	}
	if len(full.Logs) != inboxFullContextLimit {
		t.Fatalf("bounded logs = %d, want %d", len(full.Logs), inboxFullContextLimit)
	}
	if len([]rune(full.Logs[0].Body)) > inboxFullContextBodyRunes {
		t.Fatalf("log body not truncated: %d runes", len([]rune(full.Logs[0].Body)))
	}
	if len(full.Traces) != 2 || !full.Traces[0].Error || full.Traces[1].Error {
		t.Fatalf("traces = %+v", full.Traces)
	}
	if len(full.Issues) == 0 || len(full.Issues) > inboxFullContextIssueLimit {
		t.Fatalf("issues = %d", len(full.Issues))
	}
	if full.Issues[0].TraceID == "" || full.Issues[0].Message == "" {
		t.Fatalf("issue = %+v", full.Issues[0])
	}
	if full.Events == nil || len(full.Events) != 0 {
		t.Fatalf("events should be an empty array without a store: %#v", full.Events)
	}
}

func TestBuildInboxFullContextSkipsWhenBothQueriesFail(t *testing.T) {
	fake := &fakeInboxTelemetry{logsErr: context.DeadlineExceeded, tracesErr: context.DeadlineExceeded}
	if _, ok := buildInboxFullContext(context.Background(), fake, nil, store.DefaultProjectID, store.Conversation{CreatedAt: time.Now().UTC()}); ok {
		t.Fatal("both failed ClickHouse queries must not overwrite Lite context")
	}
	// One failing query still stores the other side bounded.
	fake = &fakeInboxTelemetry{logsErr: context.DeadlineExceeded, traces: []telemetry.TraceRow{{TraceID: "t1", StatusCode: "ok"}}}
	full, ok := buildInboxFullContext(context.Background(), fake, nil, store.DefaultProjectID, store.Conversation{CreatedAt: time.Now().UTC()})
	if !ok || len(full.Logs) != 0 || len(full.Traces) != 1 {
		t.Fatalf("partial full context = %+v ok=%v", full, ok)
	}
}

func TestCompactInboxEventPropsBoundsAndRedacts(t *testing.T) {
	raw := json.RawMessage(`{"step":1,"email":"alice@example.test","api_token":"secret","url":"https://shop.example/cart","long":"` + strings.Repeat("x", 500) + `","nested":{"a":1}}`)
	props := compactInboxEventProps(raw)
	if _, ok := props["email"]; ok {
		t.Fatal("email should be omitted")
	}
	if _, ok := props["api_token"]; ok {
		t.Fatal("token should be omitted")
	}
	if _, ok := props["nested"]; ok {
		t.Fatal("nested values should be omitted to keep context bounded")
	}
	if props["step"] != float64(1) || props["url"] != "https://shop.example/cart" {
		t.Fatalf("props = %#v", props)
	}
	if len([]rune(props["long"].(string))) > inboxFullContextPropRunes {
		t.Fatalf("long prop not truncated: %d", len([]rune(props["long"].(string))))
	}
}

func TestInboxContextFullContextWithClickHouse(t *testing.T) {
	rawURL := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if rawURL == "" {
		t.Skip("CROWSNEST_TEST_CLICKHOUSE_URL is not set")
	}
	ctx, cancel := context.WithTimeout(context.Background(), 45*time.Second)
	defer cancel()
	tel, err := telemetry.Open(ctx, telemetry.Config{URL: rawURL})
	if err != nil {
		t.Fatal(err)
	}
	if tel == nil || !tel.Available(ctx) {
		t.Skipf("ClickHouse unavailable: %v", err)
	}
	defer tel.Close()
	if _, err := tel.Migrate(ctx); err != nil {
		t.Fatal(err)
	}
	st := store.New(testdb.New(t))
	enableInboxModule(t, ctx, st)
	suffix := "fullctx-" + time.Now().UTC().Format("150405.000000000")
	reportAt := time.Now().UTC().Truncate(time.Second)
	conv, _, _, err := st.IngestInboxReport(ctx, store.InboxReportInput{
		Channel: "api", Subject: "Full context", Body: "Checkout fails",
		Email: "full@example.test", ExternalID: suffix,
		Context:    json.RawMessage(fmt.Sprintf(`{"url":"https://shop.example/checkout","sessionId":%q}`, suffix)),
		OccurredAt: reportAt,
	})
	if err != nil {
		t.Fatal(err)
	}
	if _, err := st.InsertEvents(ctx, "posthog", "", "fullctx", []events.Event{{
		Name: "checkout_failed", DistinctID: suffix, Time: reportAt.Add(-time.Minute),
		Props: map[string]any{"$session_id": suffix, "reason": "card"},
	}}); err != nil {
		t.Fatal(err)
	}
	sp, err := spool.Open(t.TempDir(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	writer := telemetry.NewSpoolWriter(sp, tel, nil)
	logTime := reportAt.Add(-time.Minute)
	if err := writer.AppendLogs(telemetry.LogEnvelope{ProjectID: store.DefaultProjectID, Logs: []telemetry.LogRecord{{
		Timestamp: logTime, TraceID: "trace-" + suffix, ServiceName: "web", SeverityText: "ERROR",
		Body: "checkout failed " + suffix, ProjectID: store.DefaultProjectID,
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.AppendTraces(telemetry.SpanEnvelope{ProjectID: store.DefaultProjectID, Spans: []telemetry.TraceRecord{{
		Timestamp: logTime, TraceID: "trace-" + suffix, SpanID: "span-" + suffix,
		SpanName: "POST /checkout " + suffix, SpanKind: "server", EffectiveKind: "server",
		ServiceName: "api", Duration: 250_000_000, StatusCode: "error", StatusMessage: "payment declined " + suffix,
		ProjectID: store.DefaultProjectID,
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := writer.Flush(ctx); err != nil {
		t.Fatal(err)
	}
	if err := (Deps{Store: st, Telemetry: tel}).inboxContext(ctx, inboxJob(t, "inbox.context", map[string]any{
		"workspace_id": store.DefaultWorkspaceID, "project_id": store.DefaultProjectID, "conversation_id": conv.ID,
	})); err != nil {
		t.Fatal(err)
	}
	loaded, err := st.GetConversation(ctx, conv.ID)
	if err != nil {
		t.Fatal(err)
	}
	full, ok := inboxFullContextValueForTest(t, loaded.Context)
	if !ok {
		t.Fatalf("fullContext missing after worker: %s", loaded.Context)
	}
	logs, _ := full["logs"].([]any)
	traces, _ := full["traces"].([]any)
	issues, _ := full["issues"].([]any)
	evRows, _ := full["events"].([]any)
	if len(logs) == 0 || len(traces) == 0 || len(issues) == 0 {
		t.Fatalf("fullContext logs=%d traces=%d issues=%d", len(logs), len(traces), len(issues))
	}
	if len(evRows) == 0 {
		t.Fatalf("fullContext events missing product event: %#v", full)
	}
}

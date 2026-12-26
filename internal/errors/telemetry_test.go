package errors

import (
	"context"
	"encoding/json"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/spool"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestDrainerSentryTransactionAndLogTelemetry(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool).RequireProject()
	ctx := store.WithWorkspace(store.WithProject(context.Background(), store.DefaultProjectID), store.DefaultWorkspaceID)
	scoped := st.ForProject(store.DefaultProjectID).ForWorkspace(store.DefaultWorkspaceID)

	// Without ClickHouse configured, transaction and log items are clean no-ops.
	noop := &Drainer{Store: st}
	txPayload := `{
		"event_id":"evt123",
		"transaction":"POST /checkout",
		"platform":"go",
		"environment":"prod",
		"release":"api@2.0.0",
		"start_timestamp":1700000000.1,
		"timestamp":1700000000.6,
		"tags":{"service":"api"},
		"contexts":{"trace":{"trace_id":"0102030405060708090a0b0c0d0e0f10","span_id":"0102030405060708","op":"http.server","status":"ok"}},
		"spans":[
			{"span_id":"1112131415161718","op":"db.postgresql","description":"SELECT * FROM orders","start_timestamp":1700000000.12,"timestamp":1700000000.42,"status":"ok","data":{"db.system":"postgresql","db.namespace":"shop"}},
			{"span_id":"2122232425262728","op":"http.client","description":"POST https://u:pw@api.stripe.com/v1/charges?secret=1","start_timestamp":1700000000.43,"timestamp":1700000000.55,"status":"internal_error","data":{"url.full":"https://u:pw@api.stripe.com/v1/charges?secret=1"}}
		]
	}`
	if err := noop.Process(ctx, SentryRecord{Kind: "transaction", ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, EventID: "evt123", ReceivedAt: time.Now().UTC(), Payload: json.RawMessage(txPayload)}); err != nil {
		t.Fatalf("noop transaction: %v", err)
	}
	if err := noop.Process(ctx, SentryRecord{Kind: "log", ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, EventID: "log1", ReceivedAt: time.Now().UTC(), Payload: json.RawMessage(`{"level":"error","body":"boom"}`)}); err != nil {
		t.Fatalf("noop log: %v", err)
	}

	// With telemetry enabled (pointing at an unreachable ClickHouse so it spools locally),
	// transactions convert to root+child spans with entities and scrubbed dependencies.
	sp, err := spool.Open(t.TempDir(), 4<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	tel, err := telemetry.Open(ctx, telemetry.Config{URL: "clickhouse://u:p@127.0.0.1:1/db"})
	if err != nil {
		t.Fatal(err)
	}
	defer tel.Close()
	tw := telemetry.NewSpoolWriter(sp, tel, nil)
	d := &Drainer{Store: st, Entities: entity.New(pool), Telemetry: tel, TelemetryWriter: tw}
	if err := d.Process(ctx, SentryRecord{Kind: "transaction", ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, EventID: "evt123", ReceivedAt: time.Now().UTC(), Payload: json.RawMessage(txPayload)}); err != nil {
		t.Fatalf("process transaction: %v", err)
	}
	logPayload := `{"items":[{"timestamp":1700000000.2,"level":"error","body":"payment timeout","trace_id":"0102030405060708090a0b0c0d0e0f10","span_id":"2122232425262728","service":"api","attributes":{"attempt":2}}]}`
	if err := d.Process(ctx, SentryRecord{Kind: "log", ProjectID: store.DefaultProjectID, WorkspaceID: store.DefaultWorkspaceID, EventID: "log1", ReceivedAt: time.Now().UTC(), Payload: json.RawMessage(logPayload)}); err != nil {
		t.Fatalf("process log: %v", err)
	}
	var gotSpans []telemetry.TraceRecord
	var gotLogs []telemetry.LogRecord
	_, err = sp.Drain(ctx, func(rec spool.Record) error {
		switch rec.Stream {
		case telemetry.TraceStream:
			var env telemetry.SpanEnvelope
			if err := json.Unmarshal(rec.Payload, &env); err != nil {
				return err
			}
			gotSpans = append(gotSpans, env.Spans...)
		case telemetry.LogStream:
			var env telemetry.LogEnvelope
			if err := json.Unmarshal(rec.Payload, &env); err != nil {
				return err
			}
			gotLogs = append(gotLogs, env.Logs...)
		}
		return nil
	})
	if err != nil {
		t.Fatal(err)
	}
	if len(gotSpans) != 3 {
		t.Fatalf("got %d spans, want 3: %+v", len(gotSpans), gotSpans)
	}
	if gotSpans[0].SpanKind != "server" || gotSpans[0].ServiceName != "api" || gotSpans[0].Duration != 500_000_000 {
		t.Fatalf("root span = %+v", gotSpans[0])
	}
	if gotSpans[1].DependencyType != "database" || gotSpans[1].DependencyTarget != "shop" || gotSpans[1].DependencyEntityID == "" {
		t.Fatalf("db child span = %+v", gotSpans[1])
	}
	if gotSpans[2].DependencyType != "http" || gotSpans[2].DependencyTarget != "api.stripe.com" || gotSpans[2].StatusCode != "error" {
		t.Fatalf("http child span = %+v", gotSpans[2])
	}
	if len(gotLogs) != 1 || gotLogs[0].SeverityText != "ERROR" || gotLogs[0].TraceID != "0102030405060708090a0b0c0d0e0f10" || gotLogs[0].Body != "payment timeout" {
		t.Fatalf("got logs = %+v", gotLogs)
	}
	stats, err := scoped.ListIngestSourceStats(ctx)
	if err != nil {
		t.Fatal(err)
	}
	foundTrace, foundLog := false, false
	for _, s := range stats {
		if s.Source == "sentry_traces" && s.AcceptedCount == 3 {
			foundTrace = true
		}
		if s.Source == "sentry_logs" && s.AcceptedCount == 1 {
			foundLog = true
		}
	}
	if !foundTrace || !foundLog {
		t.Fatalf("source stats missing sentry telemetry: %+v", stats)
	}
}

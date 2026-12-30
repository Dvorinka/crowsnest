package telemetry

import (
	"context"
	"errors"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type fakeCopyTarget struct {
	logs     []LogRecord
	traces   []TraceRecord
	events   []ProductEvent
	sessions []ReplaySessionSummary
	persons  []PersonRecord
	distinct []PersonDistinctRecord
	failOn   string
}

func (f *fakeCopyTarget) InsertLogs(_ context.Context, rows []LogRecord, _ string) error {
	if f.failOn == "logs" {
		return errors.New("fake clickhouse logs unavailable")
	}
	f.logs = append(f.logs, rows...)
	return nil
}

func (f *fakeCopyTarget) InsertTraces(_ context.Context, rows []TraceRecord, _ string) error {
	if f.failOn == "traces" {
		return errors.New("fake clickhouse traces unavailable")
	}
	f.traces = append(f.traces, rows...)
	return nil
}

func (f *fakeCopyTarget) InsertProductEvents(_ context.Context, events []ProductEvent) error {
	if f.failOn == "events" {
		return errors.New("fake clickhouse events unavailable")
	}
	f.events = append(f.events, events...)
	return nil
}

func (f *fakeCopyTarget) UpsertReplaySession(_ context.Context, rec ReplaySessionSummary) error {
	if f.failOn == "sessions" {
		return errors.New("fake clickhouse sessions unavailable")
	}
	f.sessions = append(f.sessions, rec)
	return nil
}

func (f *fakeCopyTarget) insertCopyPersons(_ context.Context, persons []PersonRecord, distincts []PersonDistinctRecord) error {
	if f.failOn == "persons" {
		return errors.New("fake clickhouse persons unavailable")
	}
	f.persons = append(f.persons, persons...)
	f.distinct = append(f.distinct, distincts...)
	return nil
}

func seedCopySource(t *testing.T, st *PGStore, projectID string, now time.Time) {
	t.Helper()
	ctx := context.Background()
	logs := []LogRecord{
		{Timestamp: now.Add(-3 * time.Minute), ServiceName: "api", SeverityText: "ERROR", SeverityNumber: 17, Body: "copy log one", ProjectID: projectID, WorkspaceID: "ws_default", TraceID: "trace-copy-1", LogAttributes: map[string]string{"http.route": "/copy"}},
		{Timestamp: now.Add(-2 * time.Minute), ServiceName: "api", SeverityText: "INFO", SeverityNumber: 9, Body: "copy log two", ProjectID: projectID, WorkspaceID: "ws_default"},
		{Timestamp: now.Add(-1 * time.Minute), ServiceName: "worker", SeverityText: "WARN", SeverityNumber: 13, Body: "copy log three", ProjectID: projectID, WorkspaceID: "ws_default"},
	}
	if err := st.InsertLogs(ctx, logs, "copy-seed-logs"); err != nil {
		t.Fatalf("seed logs: %v", err)
	}
	traces := []TraceRecord{
		{Timestamp: now.Add(-3 * time.Minute), TraceID: "trace-copy-1", SpanID: "span-1", SpanName: "GET /copy", SpanKind: "server", EffectiveKind: "server", ServiceName: "api", Duration: 50_000_000, StatusCode: "ok", ProjectID: projectID, WorkspaceID: "ws_default", SpanAttributes: map[string]string{"http.route": "/copy"}},
		{Timestamp: now.Add(-2 * time.Minute), TraceID: "trace-copy-1", SpanID: "span-2", ParentSpanID: "span-1", SpanName: "SELECT copy", SpanKind: "client", EffectiveKind: "client", ServiceName: "api", Duration: 10_000_000, StatusCode: "error", ProjectID: projectID, WorkspaceID: "ws_default", DependencyType: "db", DependencyTarget: "postgres"},
	}
	if err := st.InsertTraces(ctx, traces, "copy-seed-traces"); err != nil {
		t.Fatalf("seed traces: %v", err)
	}
	events := []ProductEvent{
		{EventID: "evt-copy-1", ProjectID: projectID, WorkspaceID: "ws_default", Event: "$pageview", DistinctID: "person-a", PersonID: PersonID(projectID, "person-a"), Timestamp: now.Add(-3 * time.Minute), Properties: map[string]string{"$pathname": "/copy"}},
		{EventID: "evt-copy-2", ProjectID: projectID, WorkspaceID: "ws_default", Event: "checkout", DistinctID: "person-b", PersonID: PersonID(projectID, "person-b"), Timestamp: now.Add(-2 * time.Minute), Properties: map[string]string{"amount": "42"}},
	}
	if err := st.InsertProductEvents(ctx, events); err != nil {
		t.Fatalf("seed events: %v", err)
	}
	sessions := []ReplaySessionSummary{
		{ProjectID: projectID, SessionID: "sess-copy-1", DistinctID: "person-a", StartedAt: now.Add(-3 * time.Minute), EndedAt: now.Add(-2 * time.Minute), DurationMs: 60000, PageCount: 2, Browser: "Chrome", Device: "desktop"},
		{ProjectID: projectID, SessionID: "sess-copy-2", DistinctID: "person-b", StartedAt: now.Add(-2 * time.Minute), EndedAt: now.Add(-1 * time.Minute), DurationMs: 30000, PageCount: 1, Browser: "Firefox", Device: "mobile"},
	}
	for _, s := range sessions {
		if err := st.UpsertReplaySession(ctx, s); err != nil {
			t.Fatalf("seed session: %v", err)
		}
	}
}

func copySignalRows(t *testing.T, pool *pgxpool.Pool, projectID string) map[string]int {
	t.Helper()
	ctx := context.Background()
	out := map[string]int{}
	for _, table := range []struct{ signal, sql string }{
		{"logs", `SELECT count(*) FROM telemetry_logs WHERE project_id = $1`},
		{"traces", `SELECT count(*) FROM telemetry_traces WHERE project_id = $1`},
		{"events", `SELECT count(*) FROM telemetry_product_events WHERE project_id = $1`},
		{"persons", `SELECT count(*) FROM telemetry_persons WHERE project_id = $1`},
		{"distinct_ids", `SELECT count(*) FROM telemetry_person_distinct_ids WHERE project_id = $1`},
		{"sessions", `SELECT count(*) FROM telemetry_sessions WHERE project_id = $1`},
	} {
		var n int
		if err := pool.QueryRow(ctx, table.sql, projectID).Scan(&n); err != nil {
			t.Fatalf("count %s: %v", table.signal, err)
		}
		out[table.signal] = n
	}
	return out
}

func TestCopyPostgresToClickHouseDryRunAndResume(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	source, err := OpenPostgres(ctx, pool)
	if err != nil {
		t.Fatalf("open postgres store: %v", err)
	}
	projectA, projectB := contractProjects(t, pool)
	now := time.Now().UTC().Truncate(time.Millisecond)
	seedCopySource(t, source, projectA, now)
	seedCopySource(t, source, projectB, now.Add(-time.Hour))
	want := copySignalRows(t, pool, projectA)

	// Not configured must fail clearly, not silently no-op.
	if _, err := CopyPostgresToClickHouse(ctx, pool, source, nil, CopyOptions{ProjectID: projectA}); err == nil {
		t.Fatal("expected an error when ClickHouse is not configured")
	}
	// Empty project fails closed.
	if _, err := copyFromPostgres(ctx, pool, source, &fakeCopyTarget{}, CopyOptions{ProjectID: "  "}); !errors.Is(err, ErrBadQuery) {
		t.Fatalf("empty project error = %v, want ErrBadQuery", err)
	}

	// Dry-run preview counts rows (for project A only) and writes nothing.
	fake := &fakeCopyTarget{}
	preview, err := copyFromPostgres(ctx, pool, source, fake, CopyOptions{ProjectID: projectA, DryRun: true})
	if err != nil {
		t.Fatalf("dry-run copy: %v", err)
	}
	if !preview.DryRun || len(preview.Signals) != len(CopySignals) {
		t.Fatalf("dry-run result = %+v", preview)
	}
	for _, sig := range preview.Signals {
		if int(sig.Rows) != want[sig.Signal] {
			t.Fatalf("dry-run %s rows = %d, want %d", sig.Signal, sig.Rows, want[sig.Signal])
		}
		if sig.Remaining != int64(want[sig.Signal]) {
			t.Fatalf("dry-run %s remaining = %d, want %d", sig.Signal, sig.Remaining, want[sig.Signal])
		}
	}
	if len(fake.logs)+len(fake.traces)+len(fake.events)+len(fake.sessions)+len(fake.persons)+len(fake.distinct) != 0 {
		t.Fatal("dry-run must not write to the target")
	}
	var checkpoints int
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM telemetry_copy_checkpoints WHERE project_id = $1`, projectA).Scan(&checkpoints); err != nil {
		t.Fatal(err)
	}
	if checkpoints != 0 {
		t.Fatalf("dry-run wrote %d checkpoints, want 0", checkpoints)
	}

	// First limited run copies one batch per signal and stores checkpoints.
	first, err := copyFromPostgres(ctx, pool, source, fake, CopyOptions{ProjectID: projectA, BatchSize: 1, LimitBatches: 1})
	if err != nil {
		t.Fatalf("limited copy: %v", err)
	}
	if first.TotalRows != int64(len(CopySignals)) {
		t.Fatalf("first limited run total = %d, want %d (one row per signal)", first.TotalRows, len(CopySignals))
	}
	if err := pool.QueryRow(ctx, `SELECT count(*) FROM telemetry_copy_checkpoints WHERE project_id = $1`, projectA).Scan(&checkpoints); err != nil {
		t.Fatal(err)
	}
	if checkpoints != len(CopySignals) {
		t.Fatalf("checkpoints = %d, want %d", checkpoints, len(CopySignals))
	}
	// Resume and copy the remainder.
	second, err := copyFromPostgres(ctx, pool, source, fake, CopyOptions{ProjectID: projectA, BatchSize: 1})
	if err != nil {
		t.Fatalf("resume copy: %v", err)
	}
	if got := int(second.TotalRows) + int(first.TotalRows); got != want["logs"]+want["traces"]+want["events"]+want["persons"]+want["distinct_ids"]+want["sessions"] {
		t.Fatalf("copied total = %d, want %d", got, want["logs"]+want["traces"]+want["events"]+want["persons"]+want["distinct_ids"]+want["sessions"])
	}
	if len(fake.logs) != want["logs"] || len(fake.traces) != want["traces"] || len(fake.events) != want["events"] || len(fake.sessions) != want["sessions"] || len(fake.persons) != want["persons"] || len(fake.distinct) != want["distinct_ids"] {
		t.Fatalf("copied target counts logs=%d traces=%d events=%d sessions=%d persons=%d distinct=%d, want %v",
			len(fake.logs), len(fake.traces), len(fake.events), len(fake.sessions), len(fake.persons), len(fake.distinct), want)
	}
	for _, rec := range fake.logs {
		if rec.ProjectID != projectA {
			t.Fatalf("copied log from another project: %+v", rec)
		}
	}
	for _, ev := range fake.events {
		if ev.ProjectID != projectA {
			t.Fatalf("copied event from another project: %+v", ev)
		}
	}

	// Third run is a no-op (checkpoint already at the end).
	third, err := copyFromPostgres(ctx, pool, source, fake, CopyOptions{ProjectID: projectA, BatchSize: 10})
	if err != nil {
		t.Fatalf("third copy: %v", err)
	}
	if third.TotalRows != 0 {
		t.Fatalf("third copy rows = %d, want 0", third.TotalRows)
	}
}

func TestCopyPostgresToClickHouseRecordsErrorWithoutAdvancing(t *testing.T) {
	pool := testdb.New(t)
	ctx := context.Background()
	source, err := OpenPostgres(ctx, pool)
	if err != nil {
		t.Fatalf("open postgres store: %v", err)
	}
	projectID, _ := contractProjects(t, pool)
	seedCopySource(t, source, projectID, time.Now().UTC().Add(-5*time.Minute))
	fake := &fakeCopyTarget{failOn: "traces"}
	if _, err := copyFromPostgres(ctx, pool, source, fake, CopyOptions{ProjectID: projectID, BatchSize: 1}); err == nil {
		t.Fatal("expected copy error when trace target fails")
	}
	var cursorTS time.Time
	var rows int
	var lastErr string
	if err := pool.QueryRow(ctx, `SELECT cursor_ts, rows_copied, last_error FROM telemetry_copy_checkpoints
		WHERE target = $1 AND project_id = $2 AND signal = 'traces'`, copyTargetClickHouse, projectID).Scan(&cursorTS, &rows, &lastErr); err != nil {
		t.Fatalf("read trace checkpoint: %v", err)
	}
	if rows != 0 {
		t.Fatalf("failed signal advanced rows = %d, want 0", rows)
	}
	if lastErr == "" {
		t.Fatal("failed signal did not record last_error")
	}
	// Logs were copied before the trace failure and kept their checkpoint.
	var logRows int
	if err := pool.QueryRow(ctx, `SELECT rows_copied FROM telemetry_copy_checkpoints
		WHERE target = $1 AND project_id = $2 AND signal = 'logs'`, copyTargetClickHouse, projectID).Scan(&logRows); err != nil {
		t.Fatalf("read log checkpoint: %v", err)
	}
	if logRows != len(fake.logs) || logRows == 0 {
		t.Fatalf("log checkpoint rows = %d, copied logs = %d", logRows, len(fake.logs))
	}
}

func TestCopyPostgresToClickHouseRejectsUnknownSignal(t *testing.T) {
	pool := testdb.New(t)
	source, err := OpenPostgres(context.Background(), pool)
	if err != nil {
		t.Fatal(err)
	}
	projectID, _ := contractProjects(t, pool)
	if _, _, err := source.countCopyRows(context.Background(), projectID, "bogus", copyCursor{}); !errors.Is(err, ErrBadQuery) {
		t.Fatalf("count unknown signal error = %v, want ErrBadQuery", err)
	}
	if _, _, err := copyOneBatch(context.Background(), source, &fakeCopyTarget{}, projectID, "bogus", copyCursor{}, 10); !errors.Is(err, ErrBadQuery) {
		t.Fatalf("copy unknown signal error = %v, want ErrBadQuery", err)
	}
}

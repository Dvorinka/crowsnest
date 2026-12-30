package telemetry

import (
	"context"
	"errors"
	"fmt"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/jackc/pgx/v5/pgxpool"

	"github.com/Dvorinka/crowsnest/internal/testdb"
)

type contractStore struct {
	name  string
	store TelemetryStore
}

func openContractStores(t *testing.T) ([]contractStore, *pgxpool.Pool) {
	t.Helper()
	pool := testdb.New(t)
	pg, err := OpenPostgres(context.Background(), pool)
	if err != nil {
		t.Fatalf("open postgres store: %v", err)
	}
	if !pg.Available(context.Background()) {
		t.Fatalf("postgres store unavailable: %v", pg.Err())
	}
	out := []contractStore{{name: "postgres", store: pg}}
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 3*time.Second)
	defer cancel()
	if ch, err := Open(ctx, Config{URL: raw}); err == nil && ch != nil && ch.Available(ctx) {
		if _, err := ch.Migrate(ctx); err == nil {
			t.Cleanup(func() { _ = ch.Close() })
			out = append(out, contractStore{name: "clickhouse", store: ch})
		}
	}
	return out, pool
}

func contractProjects(t *testing.T, pool *pgxpool.Pool) (string, string) {
	t.Helper()
	suffix := fmt.Sprintf("%d", time.Now().UnixNano())
	a, b := "proj_contract_a_"+suffix, "proj_contract_b_"+suffix
	ctx := context.Background()
	for i, p := range []string{a, b} {
		if _, err := pool.Exec(ctx, `INSERT INTO project (id, workspace_id, name, slug) VALUES ($1, 'ws_default', $2, $3)`, p, p, fmt.Sprintf("c-%s-%d", suffix, i)); err != nil {
			t.Fatalf("insert project %s: %v", p, err)
		}
	}
	return a, b
}

func TestTelemetryStoreContractIngestQueryIsolation(t *testing.T) {
	stores, pool := openContractStores(t)
	for _, entry := range stores {
		entry := entry
		t.Run(entry.name, func(t *testing.T) {
			ctx := context.Background()
			st := entry.store
			projA, projB := contractProjects(t, pool)
			now := time.Now().UTC().Truncate(time.Millisecond)
			ts := now.Add(-2 * time.Minute)

			// --- logs: insert, query, search, histogram, facets, limits ---
			logsA := []LogRecord{
				{Timestamp: ts, ServiceName: "api", SeverityText: "ERROR", SeverityNumber: 17, Body: "deadline exceeded", ProjectID: projA, WorkspaceID: "ws_default", LogAttributes: map[string]string{"http.route": "/orders"}},
				{Timestamp: ts.Add(time.Second), ServiceName: "api", SeverityText: "INFO", Body: "served order", ProjectID: projA, WorkspaceID: "ws_default"},
				{Timestamp: ts.Add(2 * time.Second), ServiceName: "worker", SeverityText: "WARN", Body: "slow queue", ProjectID: projA},
				{Timestamp: ts.Add(3 * time.Second), ServiceName: "worker", SeverityText: "DEBUG", Body: "queue tick", ProjectID: projA},
				{Timestamp: ts.Add(4 * time.Second), ServiceName: "web", SeverityText: "ERROR", Body: "render failed", ProjectID: projA},
			}
			if err := st.InsertLogs(ctx, logsA, "tok-contract-a"); err != nil {
				t.Fatalf("insert logs A: %v", err)
			}
			// Retry with the same token must be idempotent.
			if err := st.InsertLogs(ctx, logsA, "tok-contract-a"); err != nil {
				t.Fatalf("retry insert logs A: %v", err)
			}
			if err := st.InsertLogs(ctx, []LogRecord{{Timestamp: ts, ServiceName: "api", SeverityText: "ERROR", Body: "other project only", ProjectID: projB}}, "tok-contract-b"); err != nil {
				t.Fatalf("insert logs B: %v", err)
			}
			start, end := ts.Add(-time.Minute), ts.Add(10*time.Minute)
			got, err := st.QueryLogs(ctx, projA, "", start, end, 200, 5*time.Second)
			if err != nil {
				t.Fatalf("query logs A: %v", err)
			}
			if got.Total != 5 || len(got.Logs) != 5 {
				t.Fatalf("logs A total=%d len=%d, want 5/5", got.Total, len(got.Logs))
			}
			var histTotal uint64
			for _, b := range got.Histogram {
				histTotal += b.Error + b.Warn + b.Info + b.Debug
			}
			if histTotal != 5 {
				t.Fatalf("log histogram total = %d, want 5", histTotal)
			}
			if len(got.Facets["service"]) == 0 || len(got.Facets["level"]) == 0 {
				t.Fatalf("log facets missing: %+v", got.Facets)
			}
			// Pagination / limit.
			limited, err := st.QueryLogs(ctx, projA, "", start, end, 2, 5*time.Second)
			if err != nil || len(limited.Logs) != 2 || limited.Total != 5 {
				t.Fatalf("limited logs len=%d total=%d err=%v", len(limited.Logs), limited.Total, err)
			}
			// Structured search.
			found, err := st.SearchLogs(ctx, projA, `service:api level:error "deadline"`, start, end, 10, 5*time.Second)
			if err != nil || len(found) != 1 || found[0].Body != "deadline exceeded" {
				t.Fatalf("search logs = %+v err=%v", found, err)
			}
			// Project isolation.
			other, err := st.SearchLogs(ctx, projB, `service:api`, start, end, 10, 5*time.Second)
			if err != nil || len(other) != 1 || other[0].Body != "other project only" {
				t.Fatalf("search logs B = %+v err=%v", other, err)
			}
			cross, err := st.SearchLogs(ctx, projB, `"deadline"`, start, end, 10, 5*time.Second)
			if err != nil || len(cross) != 0 {
				t.Fatalf("cross-project logs = %+v err=%v", cross, err)
			}
			// Empty result vs error.
			empty, err := st.QueryLogs(ctx, projB, "", start, end, 10, 5*time.Second)
			if err != nil || empty.Total != 1 {
				t.Fatalf("logs B query = %+v err=%v", empty, err)
			}
			if _, err := st.SearchLogs(ctx, projA, `unknownfield:value`, start, end, 10, 5*time.Second); err == nil {
				t.Fatal("invalid log query did not error")
			}
			count, err := st.CountQuery(ctx, projA, "logs", `level:error`, start, end, 5*time.Second)
			if err != nil || count != 2 {
				t.Fatalf("count query = %d err=%v, want 2", count, err)
			}
			if buckets, err := st.BucketCounts(ctx, projA, "logs_error", start, end, time.Minute, 5*time.Second); err != nil || len(buckets) == 0 {
				t.Fatalf("bucket counts = %+v err=%v", buckets, err)
			}

			// --- traces: insert, list, detail, search, service metrics, isolation ---
			traceID := "0102030405060708090a0b0c0d0e0f10"
			tracesA := []TraceRecord{
				{Timestamp: ts, TraceID: traceID, SpanID: "0000000000000001", SpanName: "POST /pay", SpanKind: "server", EffectiveKind: "server", ServiceName: "api", Duration: 100_000_000, StatusCode: "ok", ProjectID: projA, WorkspaceID: "ws_default", ResourceAttributes: map[string]string{"service.name": "api"}, SpanAttributes: map[string]string{"http.route": "/pay"}},
				{Timestamp: ts.Add(10 * time.Millisecond), TraceID: traceID, SpanID: "0000000000000002", ParentSpanID: "0000000000000001", SpanName: "SELECT orders", SpanKind: "client", EffectiveKind: "client", ServiceName: "api", Duration: 30_000_000, StatusCode: "ok", ProjectID: projA, DependencyType: "database", DependencySystem: "postgresql", DependencyTarget: "shop", DependencyEntityID: "ent_pg"},
				{Timestamp: ts.Add(time.Second), TraceID: "11111111111111111111111111111111", SpanID: "0000000000000003", SpanName: "GET /fail", SpanKind: "server", EffectiveKind: "server", ServiceName: "web", Duration: 20_000_000, StatusCode: "error", ProjectID: projA},
			}
			if err := st.InsertTraces(ctx, tracesA, "tok-traces-a"); err != nil {
				t.Fatalf("insert traces A: %v", err)
			}
			if err := st.InsertTraces(ctx, []TraceRecord{{Timestamp: ts, TraceID: traceID, SpanID: "0000000000000009", SpanName: "B only", SpanKind: "server", EffectiveKind: "server", ServiceName: "api", Duration: 1_000_000, StatusCode: "ok", ProjectID: projB}}, "tok-traces-b"); err != nil {
				t.Fatalf("insert traces B: %v", err)
			}
			list, err := st.ListTraces(ctx, TraceListOptions{ProjectID: projA, Start: start, End: end, Limit: 10, Sort: "slow", Timeout: 5 * time.Second})
			if err != nil {
				t.Fatalf("list traces: %v", err)
			}
			if len(list.Traces) != 2 || list.Total != 2 {
				t.Fatalf("traces A len=%d total=%d, want 2/2", len(list.Traces), list.Total)
			}
			if list.Traces[0].TraceID != traceID || list.Traces[0].DurationNS != 100_000_000 {
				t.Fatalf("slowest trace = %+v", list.Traces[0])
			}
			limitedTraces, err := st.ListTraces(ctx, TraceListOptions{ProjectID: projA, Start: start, End: end, Limit: 1, Timeout: 5 * time.Second})
			if err != nil || len(limitedTraces.Traces) != 1 {
				t.Fatalf("limited traces len=%d err=%v", len(limitedTraces.Traces), err)
			}
			detail, err := st.GetTrace(ctx, projA, traceID, 0)
			if err != nil || len(detail.Spans) != 2 {
				t.Fatalf("get trace A spans=%d err=%v", len(detail.Spans), err)
			}
			crossDetail, err := st.GetTrace(ctx, projB, traceID, 0)
			if err != nil || len(crossDetail.Spans) != 1 || crossDetail.Spans[0].SpanName != "B only" {
				t.Fatalf("get trace B spans=%+v err=%v", crossDetail.Spans, err)
			}
			searchTraces, err := st.SearchTraces(ctx, projA, `service:api duration>=50ms`, start, end, 10, 5*time.Second)
			if err != nil || len(searchTraces) != 1 {
				t.Fatalf("search traces = %+v err=%v", searchTraces, err)
			}
			services, err := st.ServiceMetrics(ctx, projA, start, end)
			if err != nil || len(services) == 0 || services[0].ServiceName != "api" {
				t.Fatalf("service metrics = %+v err=%v", services, err)
			}
			deps, err := st.DependencyMetrics(ctx, projA, start, end)
			if err != nil || len(deps) == 0 || deps[0].DependencyTarget != "shop" {
				t.Fatalf("dependency metrics = %+v err=%v", deps, err)
			}

			// --- product events / analytics ---
			eventsA := []ProductEvent{
				{EventID: "ev-1", ProjectID: projA, WorkspaceID: "ws_default", Event: "$pageview", DistinctID: "u-1", Timestamp: ts, Properties: map[string]string{"$pathname": "/pricing", "$current_url": "https://shop.example/pricing", "$session_id": "sess-1", "country": "CZ", "device": "desktop"}},
				{EventID: "ev-2", ProjectID: projA, WorkspaceID: "ws_default", Event: "$click", DistinctID: "u-1", Timestamp: ts.Add(time.Second), Properties: map[string]string{"$pathname": "/pricing", "$session_id": "sess-1"}},
				{EventID: "ev-3", ProjectID: projA, WorkspaceID: "ws_default", Event: "$pageview", DistinctID: "u-2", Timestamp: ts.Add(2 * time.Second), Properties: map[string]string{"$pathname": "/docs", "$session_id": "sess-2"}, SetProperties: map[string]string{"plan": "pro"}},
			}
			if err := st.InsertProductEvents(ctx, eventsA); err != nil {
				t.Fatalf("insert product events A: %v", err)
			}
			if err := st.InsertProductEvents(ctx, []ProductEvent{{EventID: "ev-b", ProjectID: projB, Event: "$pageview", DistinctID: "ub", Timestamp: ts, Properties: map[string]string{"$pathname": "/b-only"}}}); err != nil {
				t.Fatalf("insert product events B: %v", err)
			}
			eStart, eEnd := ts.Add(-time.Hour), ts.Add(time.Hour)
			overview, err := st.AnalyticsOverview(ctx, ProductAnalyticsFilter{ProjectID: projA, Start: eStart, End: eEnd})
			if err != nil {
				t.Fatalf("analytics overview: %v", err)
			}
			if overview.Visitors != 2 || overview.Pageviews != 2 || overview.Sessions < 1 {
				t.Fatalf("overview = %+v", overview)
			}
			hasPricing := false
			for _, item := range overview.TopPages {
				if item.Label == "/pricing" {
					hasPricing = true
				}
			}
			if !hasPricing {
				t.Fatalf("top pages = %+v, want /pricing", overview.TopPages)
			}
			otherOverview, err := st.AnalyticsOverview(ctx, ProductAnalyticsFilter{ProjectID: projB, Start: eStart, End: eEnd})
			if err != nil || otherOverview.Visitors != 1 || otherOverview.Pageviews != 1 {
				t.Fatalf("overview B = %+v err=%v", otherOverview, err)
			}
			trends, err := st.AnalyticsTrends(ctx, ProductAnalyticsFilter{ProjectID: projA, Event: "$pageview", Start: eStart, End: eEnd})
			if err != nil || len(trends.Series) == 0 {
				t.Fatalf("trends = %+v err=%v", trends, err)
			}
			funnels, err := st.AnalyticsFunnels(ctx, projA, []string{"$pageview", "$click"}, eStart, eEnd)
			if err != nil || len(funnels.Steps) != 2 || funnels.Steps[0].Count < 1 {
				t.Fatalf("funnels = %+v err=%v", funnels, err)
			}
			persons, err := st.AnalyticsPersons(ctx, projA, "", 20)
			if err != nil || len(persons) < 2 {
				t.Fatalf("persons = %+v err=%v", persons, err)
			}
			personDetail, err := st.AnalyticsPersonDetail(ctx, projA, "u-1", 10)
			if err != nil || personDetail.Person.ID == "" || len(personDetail.Events) != 2 {
				t.Fatalf("person detail = %+v err=%v", personDetail, err)
			}
			if _, err := st.AnalyticsPersonDetail(ctx, projB, "missing", 10); !errors.Is(err, ErrPersonNotFound) {
				t.Fatalf("missing person err = %v, want ErrPersonNotFound", err)
			}
			if _, err := st.ProductBucketCounts(ctx, projA, "$pageview", eStart, eEnd, time.Hour, 5*time.Second); err != nil {
				t.Fatalf("product bucket counts: %v", err)
			}
			deletedCounts, err := st.DeleteProductPerson(ctx, projB, "ub")
			if err != nil || deletedCounts.Events != 1 {
				t.Fatalf("delete product person = %+v err=%v", deletedCounts, err)
			}
			stillA, err := st.AnalyticsOverview(ctx, ProductAnalyticsFilter{ProjectID: projA, Start: eStart, End: eEnd})
			if err != nil || stillA.Visitors != 2 {
				t.Fatalf("project A affected by B delete: %+v err=%v", stillA, err)
			}

			// --- sessions ---
			sessionA := ReplaySessionSummary{ProjectID: projA, SessionID: "sess-1", DistinctID: "u-1", StartedAt: ts, EndedAt: ts.Add(time.Minute), DurationMs: 60000, PageCount: 2, ClickCount: 1, Browser: "Chrome", Device: "desktop", Country: "CZ", ChunkCount: 1}
			if err := st.UpsertReplaySession(ctx, sessionA); err != nil {
				t.Fatalf("upsert session A: %v", err)
			}
			// Newer version updates the row.
			sessionA.EndedAt = ts.Add(2 * time.Minute)
			sessionA.ClickCount = 3
			if err := st.UpsertReplaySession(ctx, sessionA); err != nil {
				t.Fatalf("update session A: %v", err)
			}
			if err := st.UpsertReplaySession(ctx, ReplaySessionSummary{ProjectID: projB, SessionID: "sess-b", DistinctID: "ub", StartedAt: ts, EndedAt: ts.Add(time.Minute)}); err != nil {
				t.Fatalf("upsert session B: %v", err)
			}
			sessions, err := st.ListReplaySessions(ctx, projA, eStart, eEnd, false, 10)
			if err != nil || len(sessions) != 1 || sessions[0].ClickCount != 3 {
				t.Fatalf("list sessions = %+v err=%v", sessions, err)
			}
			if _, err := st.GetReplaySession(ctx, projB, "sess-1"); !errors.Is(err, ErrPersonNotFound) {
				t.Fatalf("cross-project session err = %v, want ErrPersonNotFound", err)
			}
			byDistinct, err := st.ReplaySessionsByDistinctID(ctx, projA, "u-1", 10)
			if err != nil || len(byDistinct) != 1 {
				t.Fatalf("sessions by distinct = %+v err=%v", byDistinct, err)
			}
			if removed, err := st.DeleteReplaySessionsByDistinctID(ctx, projA, "u-1"); err != nil || removed != 1 {
				t.Fatalf("delete sessions removed=%d err=%v", removed, err)
			}
			if left, err := st.ListReplaySessions(ctx, projA, eStart, eEnd, false, 10); err != nil || len(left) != 0 {
				t.Fatalf("sessions after delete = %+v err=%v", left, err)
			}

			// --- retention and disk usage ---
			// 72h is older than the 24h cutoff but inside ClickHouse's 14-day
			// table TTL, so DropBefore is what removes it on both backends.
			old := now.Add(-72 * time.Hour)
			if err := st.InsertLogs(ctx, []LogRecord{{Timestamp: old, ServiceName: "old", SeverityText: "INFO", Body: "old log", ProjectID: projA}}, ""); err != nil {
				t.Fatalf("insert old log: %v", err)
			}
			if err := st.InsertTraces(ctx, []TraceRecord{{Timestamp: old, TraceID: "22222222222222222222222222222222", SpanID: "0000000000000001", SpanName: "old", ServiceName: "old", EffectiveKind: "server", ProjectID: projA}}, ""); err != nil {
				t.Fatalf("insert old trace: %v", err)
			}
			if err := st.InsertProductEvents(ctx, []ProductEvent{{EventID: "ev-old", ProjectID: projA, Event: "$pageview", DistinctID: "old", Timestamp: old}}); err != nil {
				t.Fatalf("insert old event: %v", err)
			}
			if err := st.UpsertReplaySession(ctx, ReplaySessionSummary{ProjectID: projA, SessionID: "old-sess", DistinctID: "old", StartedAt: old, EndedAt: old}); err != nil {
				t.Fatalf("insert old session: %v", err)
			}
			pruned, err := st.DropBefore(ctx, now.Add(-24*time.Hour))
			if err != nil {
				t.Fatalf("drop before: %v", err)
			}
			if pruned.Logs < 1 || pruned.Traces < 1 || pruned.Events < 1 || pruned.Sessions < 1 {
				t.Fatalf("pruned counts = %+v", pruned)
			}
			// Recent rows remain, old row is gone from search.
			afterOld, err := st.SearchLogs(ctx, projA, `service:old`, now.Add(-40*24*time.Hour), now, 10, 5*time.Second)
			if err != nil || len(afterOld) != 0 {
				t.Fatalf("old log survived prune: %+v err=%v", afterOld, err)
			}
			recent, err := st.QueryLogs(ctx, projA, "", start, end, 10, 5*time.Second)
			if err != nil || len(recent.Logs) == 0 {
				t.Fatalf("recent logs after prune = %+v err=%v", recent, err)
			}
			usage, err := st.DiskUsage(ctx)
			if err != nil || len(usage.Tables) == 0 || usage.TotalBytes <= 0 {
				t.Fatalf("disk usage = %+v err=%v", usage, err)
			}
		})
	}
}

//go:build chtest

package telemetry

import (
	"context"
	"os"
	"strings"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/spool"
)

func TestBucketCountsForSightline(t *testing.T) {
	raw := strings.TrimSpace(os.Getenv("CROWSNEST_TEST_CLICKHOUSE_URL"))
	if raw == "" {
		raw = "clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest"
	}
	ctx, cancel := context.WithTimeout(context.Background(), 60*time.Second)
	defer cancel()
	svc, err := Open(ctx, Config{URL: raw})
	if err != nil || svc == nil || !svc.Available(ctx) {
		t.Fatalf("clickhouse unavailable: %v %v", err, svc.Err())
	}
	defer svc.Close()
	if _, err := svc.Migrate(ctx); err != nil {
		t.Fatalf("migrate: %v", err)
	}
	sp, err := spool.Open(t.TempDir(), 8<<20)
	if err != nil {
		t.Fatal(err)
	}
	defer sp.Close()
	w := NewSpoolWriter(sp, svc, nil)
	now := time.Now().UTC().Truncate(time.Minute)
	project := "proj_sightline_bucket_test"
	span := TraceRecord{
		Timestamp: now, TraceID: "11111111111111111111111111111111", SpanID: "1111111111111111",
		SpanName: "GET /slow", SpanKind: "server", EffectiveKind: "server", ServiceName: "checkout",
		Duration: 500000000, StatusCode: "error", ProjectID: project, WorkspaceID: "ws_test",
	}
	if err := w.AppendTraces(SpanEnvelope{ProjectID: project, Spans: []TraceRecord{span}}); err != nil {
		t.Fatal(err)
	}
	if err := w.AppendLogs(LogEnvelope{ProjectID: project, Logs: []LogRecord{{
		Timestamp: now, ServiceName: "checkout", SeverityText: "ERROR", SeverityNumber: 17,
		Body: "sightline bucket test error", ProjectID: project, WorkspaceID: "ws_test",
	}}}); err != nil {
		t.Fatal(err)
	}
	if err := w.Flush(ctx); err != nil {
		t.Fatalf("flush: %v", err)
	}
	start, end := now.Add(-5*time.Minute), now.Add(5*time.Minute)
	for _, signal := range []string{"logs_error", "traces_error"} {
		buckets, err := svc.BucketCounts(ctx, project, signal, start, end, time.Minute, 5*time.Second)
		if err != nil {
			t.Fatalf("%s buckets: %v", signal, err)
		}
		var total uint64
		for _, b := range buckets {
			total += b.Count
		}
		if total == 0 {
			t.Fatalf("%s buckets returned no rows: %+v", signal, buckets)
		}
	}
}

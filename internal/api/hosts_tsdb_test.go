package api

import (
	"net/http"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/metrics"
)

func TestHostDetailAndHeatmapUseRealTSDBBuckets(t *testing.T) {
	pool, st, ts, owner := newHostsIsolationServer(t)
	ms, err := metrics.Open(metrics.Config{Dir: t.TempDir(), MaxSeriesPerMetric: 100})
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = ms.Close() })
	ts.engine = New(Deps{DB: pool, Store: st, PublicURL: "https://watch.example.test", Metrics: ms})
	hostID := postHostForProject(t, ts, owner, "proj_default", "metrics-host")

	now := time.Now().UTC().Truncate(time.Minute)
	if _, err := pool.Exec(t.Context(), `UPDATE hosts SET status = 'up' WHERE id = $1`, hostID); err != nil {
		t.Fatal(err)
	}
	labels := []metrics.Label{{Name: "__name__", Value: "node_cpu_usage_percent"}, {Name: "host", Value: "metrics-host"}, {Name: "host_id", Value: hostID}}
	if _, err := ms.WriteSamples(t.Context(), "proj_default", []metrics.Sample{
		{Labels: labels, TimestampMS: now.Add(-30 * time.Minute).UnixMilli(), Value: 21},
		{Labels: labels, TimestampMS: now.Add(-10 * time.Minute).UnixMilli(), Value: 64},
	}, nil); err != nil {
		t.Fatal(err)
	}

	w, body := ts.do(http.MethodGet, "/api/v1/hosts/heatmap?metric=cpu&hours=1", "", tenancyProjectHeader("proj_default"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("heatmap: %d %s", w.Code, w.Body.String())
	}
	row := heatmapRow(t, body)
	values, _ := row["values"].([]any)
	if len(values) != 12 {
		t.Fatalf("heatmap buckets = %d, want 12", len(values))
	}
	nonNull := 0
	for _, v := range values {
		if v != nil {
			nonNull++
		}
	}
	if nonNull < 2 {
		t.Fatalf("heatmap did not use TSDB buckets: %#v", values)
	}
	if row["now"] != float64(64) {
		t.Fatalf("heatmap now = %#v, want 64", row["now"])
	}

	w, body = ts.do(http.MethodGet, "/api/v1/hosts/"+hostID, "", tenancyProjectHeader("proj_default"), owner)
	if w.Code != http.StatusOK {
		t.Fatalf("host detail: %d %s", w.Code, w.Body.String())
	}
	series, _ := body["series"].(map[string]any)
	cpu, _ := series["cpu"].([]any)
	hasValue := false
	for _, raw := range cpu {
		if point, ok := raw.(map[string]any); ok && point["value"] != nil {
			hasValue = true
			break
		}
	}
	if !hasValue {
		t.Fatalf("host detail CPU series has no values: %#v", series["cpu"])
	}
}

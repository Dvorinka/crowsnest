package work

import (
	"context"
	"time"

	metrics "github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func spanMetricSample(tsMS int64, name string, value float64, base []metrics.Label, extra ...[2]string) metrics.Sample {
	labels := make([]metrics.Label, 0, 1+len(base)+len(extra))
	labels = append(labels, metrics.Label{Name: "__name__", Value: name})
	labels = append(labels, base...)
	for _, kv := range extra {
		if kv[0] != "" && kv[1] != "" {
			labels = append(labels, metrics.Label{Name: kv[0], Value: kv[1]})
		}
	}
	return metrics.Sample{Labels: labels, TimestampMS: tsMS, Value: value}
}

var spanMetricMetadata = []metrics.MetricMetadata{
	{MetricFamilyName: "crowsnest_span_requests_total", Type: "gauge", Help: "Entry-span requests in the span metrics mirror window."},
	{MetricFamilyName: "crowsnest_span_errors_total", Type: "gauge", Help: "Entry-span errors in the span metrics mirror window."},
	{MetricFamilyName: "crowsnest_span_duration_seconds_sum", Type: "gauge", Help: "Entry-span duration sum in seconds."},
	{MetricFamilyName: "crowsnest_span_duration_seconds_p95", Type: "gauge", Help: "Entry-span p95 duration in seconds."},
	{MetricFamilyName: "crowsnest_span_dependency_calls_total", Type: "gauge", Help: "Dependency calls in the span metrics mirror window."},
	{MetricFamilyName: "crowsnest_span_dependency_errors_total", Type: "gauge", Help: "Dependency errors in the span metrics mirror window."},
	{MetricFamilyName: "crowsnest_span_dependency_duration_seconds_p95", Type: "gauge", Help: "Dependency p95 duration in seconds."},
}

// syncSpanMetrics writes the ClickHouse span_metrics_1m and
// dependency_metrics_1m rollups into the TSDB as crowsnest_span_* series.
// The TSDB series are an alert mirror only; ClickHouse remains the authority.
func syncSpanMetrics(ctx context.Context, d Deps, now time.Time) {
	if d.Telemetry == nil || !d.Telemetry.Enabled() || d.Metrics == nil || d.Store == nil {
		return
	}
	if !d.Telemetry.Available(ctx) {
		return
	}
	projects, err := d.Store.ProjectsWithModuleEnabled(ctx, "traces")
	if err != nil {
		if d.Log != nil {
			d.Log.Warn("list trace projects for span metrics", "error", err)
		}
		return
	}
	start := now.Add(-2 * time.Minute)
	tsMS := now.UnixMilli()
	for _, p := range projects {
		pctx := store.WithProject(store.WithWorkspace(ctx, p.WorkspaceID), p.ID)
		serviceRows, err := d.Telemetry.ServiceMetrics(pctx, p.ID, start, now)
		if err != nil {
			continue
		}
		depRows, err := d.Telemetry.DependencyMetrics(pctx, p.ID, start, now)
		if err != nil {
			continue
		}
		var samples []metrics.Sample
		for _, row := range serviceRows {
			base := []metrics.Label{{Name: "service", Value: row.ServiceName}}
			samples = append(samples,
				spanMetricSample(tsMS, "crowsnest_span_requests_total", float64(row.RequestCount), base),
				spanMetricSample(tsMS, "crowsnest_span_errors_total", float64(row.ErrorCount), base),
				spanMetricSample(tsMS, "crowsnest_span_duration_seconds_sum", float64(row.DurationSum)/1e9, base),
				spanMetricSample(tsMS, "crowsnest_span_duration_seconds_p95", row.P95/1e9, base),
			)
		}
		for _, row := range depRows {
			base := []metrics.Label{
				{Name: "service", Value: row.ServiceName},
				{Name: "dependency_type", Value: row.DependencyType},
				{Name: "dependency_system", Value: row.DependencySystem},
				{Name: "dependency_target", Value: row.DependencyTarget},
				{Name: "dependency_entity_id", Value: row.DependencyEntity},
			}
			samples = append(samples,
				spanMetricSample(tsMS, "crowsnest_span_dependency_calls_total", float64(row.CallCount), base),
				spanMetricSample(tsMS, "crowsnest_span_dependency_errors_total", float64(row.ErrorCount), base),
				spanMetricSample(tsMS, "crowsnest_span_dependency_duration_seconds_p95", row.P95/1e9, base),
			)
		}
		if len(samples) > 0 {
			_, _ = d.Metrics.WriteSamples(pctx, p.ID, samples, spanMetricMetadata)
		}
	}
}

package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strconv"
	"time"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/sightline"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type metricBaselineSpec struct {
	layer  string
	metric string
	query  string
}

var internalMetricBaselines = []metricBaselineSpec{
	{layer: "metrics", metric: "monitors_down", query: "sum(crowsnest_monitors_down)"},
	{layer: "metrics", metric: "incidents_open", query: "sum(crowsnest_incidents_open)"},
	{layer: "metrics", metric: "span_requests", query: "sum(crowsnest_span_requests_total)"},
}

type timedValue struct {
	t time.Time
	v float64
}

func parseQueryPayloadPoints(payload metrics.QueryPayload) []timedValue {
	raw, err := json.Marshal(payload.Result)
	if err != nil {
		return nil
	}
	var series []struct {
		Values [][]any `json:"values"`
	}
	if err := json.Unmarshal(raw, &series); err != nil {
		return nil
	}
	var out []timedValue
	for _, ser := range series {
		for _, pair := range ser.Values {
			if len(pair) < 2 {
				continue
			}
			var ts float64
			switch v := pair[0].(type) {
			case float64:
				ts = v
			case string:
				ts, _ = strconv.ParseFloat(v, 64)
			default:
				continue
			}
			sec, frac := math.Modf(ts)
			val, err := strconv.ParseFloat(fmt.Sprint(pair[1]), 64)
			if err != nil || math.IsNaN(val) || math.IsInf(val, 0) {
				continue
			}
			out = append(out, timedValue{t: time.Unix(int64(sec), int64(frac*1e9)).UTC(), v: val})
		}
	}
	return out
}

func (h *handlers) queryMetricBaselineRange(ctx context.Context, projectID, query string, start, end time.Time, step time.Duration) []timedValue {
	if h.metrics == nil || !end.After(start) {
		return nil
	}
	payload, err := h.metrics.RangeQueryPayload(ctx, projectID, query, start, end, step)
	if err != nil {
		return nil
	}
	return parseQueryPayloadPoints(payload)
}

func (h *handlers) collectMetricBaselines(ctx context.Context, projectID string, incident store.Incident, windowStart, windowEnd time.Time) ([]sightline.Baseline, []sightline.LayerEvidence, []sightline.TimelineSeries) {
	if h.metrics == nil {
		return nil, nil, nil
	}
	baselineStart := windowStart.Add(-7 * 24 * time.Hour)
	baselineEnd := windowStart
	now := time.Now().UTC()
	observedEnd := windowEnd
	if observedEnd.After(now) {
		observedEnd = now
	}
	if observedEnd.Before(windowStart) {
		observedEnd = windowStart.Add(time.Minute)
	}
	var baselines []sightline.Baseline
	var evidence []sightline.LayerEvidence
	var series []sightline.TimelineSeries
	for _, spec := range internalMetricBaselines {
		basePts := h.queryMetricBaselineRange(ctx, projectID, spec.query, baselineStart, baselineEnd, time.Hour)
		if len(basePts) < 2 {
			continue
		}
		samples := make([]float64, 0, len(basePts))
		var mean float64
		for _, p := range basePts {
			samples = append(samples, p.v)
			mean += p.v
		}
		mean /= float64(len(samples))
		winPts := h.queryMetricBaselineRange(ctx, projectID, spec.query, windowStart, observedEnd, 5*time.Minute)
		if len(winPts) == 0 {
			continue
		}
		observed := winPts[0].v
		best := -1.0
		for _, p := range winPts {
			if d := math.Abs(p.v - mean); d > best {
				best = d
				observed = p.v
			}
		}
		b := sightline.ComputeBaseline(spec.layer, spec.metric, observed, samples, 7)
		baselines = append(baselines, b)
		if b.OK && math.Abs(b.ZScore) >= 3 {
			sev := "warn"
			if math.Abs(b.ZScore) >= 5 {
				sev = "critical"
			}
			evidence = append(evidence, sightline.LayerEvidence{
				Layer:       spec.layer,
				Title:       fmt.Sprintf("Metric %s z=%+.1f", spec.metric, b.ZScore),
				Detail:      fmt.Sprintf("Observed %.3g vs 7-day mean %.3g (sigma %.3g)", b.Observed, b.BaselineMean, b.BaselineStddev),
				Onset:       incident.StartedAt,
				Severity:    sev,
				Href:        "/metrics",
				Observed:    1,
				BaselineAvg: b.BaselineMean,
			})
		}
		if len(winPts) > 0 {
			pts := make([]sightline.TimelinePoint, 0, len(winPts))
			for _, p := range winPts {
				pts = append(pts, sightline.TimelinePoint{T: p.t, Value: p.v})
			}
			series = append(series, sightline.TimelineSeries{Layer: spec.layer, Label: spec.metric, Points: pts})
		}
	}
	return baselines, evidence, series
}

func (h *handlers) collectTelemetryBaselines(ctx context.Context, projectID string, incident store.Incident, windowStart, windowEnd time.Time) ([]sightline.Baseline, []sightline.LayerEvidence, []sightline.TimelineSeries) {
	if h.telemetry == nil || !h.telemetry.Enabled() || !h.telemetry.Available(ctx) {
		return nil, nil, nil
	}
	baselineStart := windowStart.Add(-7 * 24 * time.Hour)
	baselineEnd := windowStart
	specs := []struct {
		layer   string
		metric  string
		signal  string
		label   string
		checked bool
	}{
		{"logs", "error_logs_per_hour", "logs_error", "Error logs (5m)", true},
		{"traces", "error_spans_per_hour", "traces_error", "Error spans (5m)", true},
	}
	var baselines []sightline.Baseline
	var logEv, traceEv []sightline.LayerEvidence
	var series []sightline.TimelineSeries
	windowHours := windowEnd.Sub(windowStart).Hours()
	if windowHours < 0.25 {
		windowHours = 0.25
	}
	for _, spec := range specs {
		base, err := h.telemetry.BucketCounts(ctx, projectID, spec.signal, baselineStart, baselineEnd, time.Hour, 5*time.Second)
		if err != nil || len(base) < 2 {
			continue
		}
		samples := make([]float64, 0, len(base))
		for _, b := range base {
			samples = append(samples, float64(b.Count))
		}
		win, err := h.telemetry.BucketCounts(ctx, projectID, spec.signal, windowStart, windowEnd, 5*time.Minute, 5*time.Second)
		if err != nil {
			continue
		}
		var total uint64
		pts := make([]sightline.TimelinePoint, 0, len(win))
		for _, b := range win {
			total += b.Count
			pts = append(pts, sightline.TimelinePoint{T: b.Time, Value: float64(b.Count)})
		}
		observed := float64(total) / windowHours
		b := sightline.ComputeBaseline(spec.layer, spec.metric, observed, samples, 7)
		baselines = append(baselines, b)
		if b.OK && math.Abs(b.ZScore) >= 3 {
			sev := "warn"
			if math.Abs(b.ZScore) >= 5 {
				sev = "critical"
			}
			ev := sightline.LayerEvidence{
				Layer:       spec.layer,
				Title:       fmt.Sprintf("%s z=%+.1f", spec.metric, b.ZScore),
				Detail:      fmt.Sprintf("Observed %.3g/h vs 7-day mean %.3g/h (sigma %.3g)", b.Observed, b.BaselineMean, b.BaselineStddev),
				Onset:       incident.StartedAt,
				Severity:    sev,
				Href:        "/logs",
				Observed:    int(total),
				BaselineAvg: b.BaselineMean,
			}
			if spec.layer == "logs" {
				logEv = append(logEv, ev)
			} else {
				ev.Href = "/traces"
				traceEv = append(traceEv, ev)
			}
		}
		if len(pts) > 0 {
			series = append(series, sightline.TimelineSeries{Layer: spec.layer, Label: spec.label, Points: pts})
		}
	}
	return baselines, append(logEv, traceEv...), series
}

func (h *handlers) collectProductBaselines(ctx context.Context, projectID string, incident store.Incident, windowStart, windowEnd time.Time) ([]sightline.Baseline, []sightline.LayerEvidence, []sightline.TimelineSeries) {
	if h.telemetry == nil || !h.telemetry.Enabled() || !h.telemetry.Available(ctx) {
		return nil, nil, nil
	}
	baselineStart := windowStart.Add(-7 * 24 * time.Hour)
	baselineEnd := windowStart
	specs := []struct {
		metric string
		event  string
		label  string
	}{
		{metric: "pageviews_per_hour", event: "$pageview", label: "Pageviews (5m)"},
		{metric: "exceptions_per_hour", event: "$exception", label: "Exceptions (5m)"},
	}
	var baselines []sightline.Baseline
	var evidence []sightline.LayerEvidence
	var series []sightline.TimelineSeries
	windowHours := windowEnd.Sub(windowStart).Hours()
	if windowHours < 0.25 {
		windowHours = 0.25
	}
	for _, spec := range specs {
		base, err := h.telemetry.ProductBucketCounts(ctx, projectID, spec.event, baselineStart, baselineEnd, time.Hour, 5*time.Second)
		if err != nil || len(base) < 2 {
			continue
		}
		samples := make([]float64, 0, len(base))
		for _, b := range base {
			samples = append(samples, float64(b.Count))
		}
		win, err := h.telemetry.ProductBucketCounts(ctx, projectID, spec.event, windowStart, windowEnd, 5*time.Minute, 5*time.Second)
		if err != nil {
			continue
		}
		var total uint64
		pts := make([]sightline.TimelinePoint, 0, len(win))
		for _, b := range win {
			total += b.Count
			pts = append(pts, sightline.TimelinePoint{T: b.Time, Value: float64(b.Count)})
		}
		observed := float64(total) / windowHours
		b := sightline.ComputeBaseline("product", spec.metric, observed, samples, 7)
		baselines = append(baselines, b)
		if b.OK && math.Abs(b.ZScore) >= 3 {
			sev := "warn"
			if math.Abs(b.ZScore) >= 5 {
				sev = "critical"
			}
			evidence = append(evidence, sightline.LayerEvidence{
				Layer:       "product",
				Title:       fmt.Sprintf("Product %s z=%+.1f", spec.metric, b.ZScore),
				Detail:      fmt.Sprintf("Observed %.3g/h vs 7-day mean %.3g/h (sigma %.3g)", b.Observed, b.BaselineMean, b.BaselineStddev),
				Onset:       incident.StartedAt,
				Severity:    sev,
				Href:        "/analytics",
				Observed:    int(total),
				BaselineAvg: b.BaselineMean,
			})
		}
		if len(pts) > 0 {
			series = append(series, sightline.TimelineSeries{Layer: "product", Label: spec.label, Points: pts})
		}
	}
	return baselines, evidence, series
}

func (h *handlers) attachSightlineAnalytics(ctx context.Context, projectID string, incident store.Incident, in *sightline.Input, rep *sightline.Report, windowStart, windowEnd time.Time) {
	baselines, metricEv, series := h.collectMetricBaselines(ctx, projectID, incident, windowStart, windowEnd)
	in.Metrics = append(in.Metrics, metricEv...)
	// Re-analyze only when baseline evidence was added so the deterministic
	// summary still reflects every correlated layer.
	if len(metricEv) > 0 {
		*rep = sightline.Analyze(*in)
	}
	if h.telemetry != nil && h.telemetry.Enabled() && h.telemetry.Available(ctx) {
		telBase, telEv, telSeries := h.collectTelemetryBaselines(ctx, projectID, incident, windowStart, windowEnd)
		baselines = append(baselines, telBase...)
		for _, ev := range telEv {
			if ev.Layer == "logs" {
				in.Logs = append(in.Logs, ev)
			} else {
				in.Traces = append(in.Traces, ev)
			}
		}
		series = append(series, telSeries...)
		productBase, productEv, productSeries := h.collectProductBaselines(ctx, projectID, incident, windowStart, windowEnd)
		baselines = append(baselines, productBase...)
		in.Product = append(in.Product, productEv...)
		series = append(series, productSeries...)
		if len(telEv) > 0 || len(productEv) > 0 {
			*rep = sightline.Analyze(*in)
		}
	}
	rep.Baselines = baselines
	tl := sightline.BuildEvidenceTimeline(windowStart, windowEnd, incident.StartedAt, in.CheckedLayers, rep.Layers)
	if h.store != nil {
		if buckets, err := h.store.SightlineErrorBuckets(ctx, windowStart, windowEnd, 5*time.Minute); err == nil && len(buckets) > 0 {
			pts := make([]sightline.TimelinePoint, 0, len(buckets))
			for _, b := range buckets {
				pts = append(pts, sightline.TimelinePoint{T: b.Time, Value: b.Count})
			}
			tl.Series = append(tl.Series, sightline.TimelineSeries{Layer: "errors", Label: "Error events (5m)", Points: pts})
		}
	}
	tl.Series = append(tl.Series, series...)
	rep.Timeline = &tl
}

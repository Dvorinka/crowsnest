package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"sort"
	"strings"
	"sync"
	"time"

	"github.com/prometheus/prometheus/promql"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type metricSeriesMatch struct {
	fingerprint string
	labels      map[string]string
	value       float64
	hasValue    bool
}

func metricSeriesFingerprint(labels map[string]string) string {
	if labels == nil {
		labels = map[string]string{}
	}
	raw, _ := json.Marshal(labels)
	return string(raw)
}

func metricSeriesLabelsText(labels map[string]string) string {
	if len(labels) == 0 {
		return ""
	}
	keys := make([]string, 0, len(labels))
	for k := range labels {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, fmt.Sprintf("%s=%q", k, labels[k]))
	}
	return strings.Join(parts, ", ")
}

type metricRuleEmission struct {
	firing   bool
	resolved bool
	series   store.MetricAlertSeriesState
	value    *float64
}

func metricRuleNotification(rule store.MetricAlertRule, series store.MetricAlertSeriesState, firing bool, value *float64, publicURL string) (string, string, json.RawMessage) {
	action := "resolved"
	if firing {
		action = "firing"
	}
	subject := fmt.Sprintf("[%s] %s %s", rule.Severity, rule.Name, action)
	summary := rule.Annotations["summary"]
	if summary == "" {
		if firing {
			summary = "PromQL expression matched: " + rule.Expr
		} else {
			summary = "PromQL expression resolved: " + rule.Expr
		}
	}
	if value != nil {
		summary += fmt.Sprintf(" (value %.4g)", *value)
	}
	if labels := metricSeriesLabelsText(series.Labels); labels != "" {
		summary += "\n" + labels
	}
	body := summary
	if publicURL != "" {
		body += "\n\n" + publicURL + "/metrics"
	}
	payload, _ := json.Marshal(map[string]any{
		"ruleId": rule.ID, "name": rule.Name, "expr": rule.Expr, "severity": rule.Severity,
		"state": action, "value": value, "labels": series.Labels, "fingerprint": series.Fingerprint,
	})
	return subject, body, payload
}

func (d Deps) queueMetricRuleNotification(ctx context.Context, channelID *string, subject, body string, payload json.RawMessage, target notificationTarget) error {
	if d.silenced(ctx, "down", target, time.Now().UTC()) {
		return nil
	}
	channels, err := d.Store.ListNotificationChannels(ctx)
	if err != nil {
		return err
	}
	rules, err := d.Store.ListNotificationRules(ctx)
	if err != nil {
		return err
	}
	routed := map[string]bool{}
	matched := false
	for _, rule := range rules {
		if !notificationRuleMatches(rule, "down", target) {
			continue
		}
		matched = true
		routed[rule.ChannelID] = true
	}
	queued := false
	for _, ch := range channels {
		if !ch.Enabled || (!channelSubscribed(ch.Events, "down") && !channelSubscribed(ch.Events, "metric")) {
			continue
		}
		if matched {
			if !routed[ch.ID] {
				continue
			}
		} else if channelID != nil && *channelID != "" && ch.ID != *channelID {
			continue
		}
		if err := d.Store.QueueNotification(ctx, ch.ID, subject, body, payload); err != nil {
			return err
		}
		queued = true
	}
	if queued && d.Queue != nil {
		return d.enqueueNotifyDrain(ctx)
	}
	return nil
}

// EvaluateMetricRule evaluates one PromQL alert rule, persists rule and
// per-series state transitions (inactive -> pending -> firing -> inactive),
// and queues firing/resolved notifications through the workspace routing
// rules. Maintenance windows suppress notifications but never state.
func EvaluateMetricRule(ctx context.Context, st *store.Store, queue *jobs.Queue, ms *metrics.Store, publicURL string, rule store.MetricAlertRule, now time.Time) (store.MetricAlertRule, error) {
	scoped := st.ForProject(rule.ProjectID)
	evalCtx := store.WithProject(ctx, rule.ProjectID)
	if rule.WorkspaceID != "" {
		scoped = scoped.ForWorkspace(rule.WorkspaceID)
		evalCtx = store.WithWorkspace(evalCtx, rule.WorkspaceID)
	}
	nowEval := now.UTC()
	res, queryErr := ms.InstantQuery(ctx, rule.ProjectID, rule.Expr, nowEval)
	errMsg := ""
	var matches []metricSeriesMatch
	if queryErr != nil {
		errMsg = queryErr.Error()
	} else if res.Err != nil {
		errMsg = res.Err.Error()
	} else {
		switch v := res.Value.(type) {
		case promql.Vector:
			for _, sample := range v {
				labels := map[string]string{}
				if value := sample.Metric.Map(); value != nil {
					labels = value
				}
				hasValue := !math.IsNaN(sample.F) && !math.IsInf(sample.F, 0)
				matches = append(matches, metricSeriesMatch{
					fingerprint: metricSeriesFingerprint(labels), labels: labels, value: sample.F, hasValue: hasValue,
				})
			}
			sort.Slice(matches, func(i, j int) bool { return matches[i].fingerprint < matches[j].fingerprint })
		case promql.Scalar:
			if v.V != 0 && !math.IsNaN(v.V) {
				hasValue := !math.IsInf(v.V, 0)
				matches = []metricSeriesMatch{{fingerprint: "{}", labels: map[string]string{}, value: v.V, hasValue: hasValue}}
			}
		}
	}

	previous, err := scoped.ListMetricAlertRuleSeries(evalCtx, rule.ID)
	if err != nil {
		return rule, err
	}
	if errMsg != "" {
		// Keep state unchanged on a query error; record the error on rule and series.
		for _, series := range previous {
			series.LastEvalAt = &nowEval
			series.LastError = errMsg
		}
		if err := scoped.ReplaceMetricAlertRuleSeries(evalCtx, rule.ID, previous); err != nil {
			return rule, err
		}
		if err := scoped.UpdateMetricAlertRuleState(evalCtx, rule.ID, rule.State, rule.PendingSince, rule.FiringSince, nowEval, rule.LastValue, errMsg); err != nil {
			return rule, err
		}
		evalTime := nowEval
		rule.LastEvalAt = &evalTime
		rule.LastError = errMsg
		return rule, nil
	}

	matchByFP := map[string]metricSeriesMatch{}
	fpSet := map[string]bool{}
	for _, m := range matches {
		matchByFP[m.fingerprint] = m
		fpSet[m.fingerprint] = true
	}
	prevByFP := map[string]store.MetricAlertSeriesState{}
	for _, series := range previous {
		prevByFP[series.Fingerprint] = series
		fpSet[series.Fingerprint] = true
	}
	fingerprints := make([]string, 0, len(fpSet))
	for fp := range fpSet {
		fingerprints = append(fingerprints, fp)
	}
	sort.Strings(fingerprints)

	states := make([]store.MetricAlertSeriesState, 0, len(fingerprints))
	var emissions []metricRuleEmission
	for _, fp := range fingerprints {
		old, hadOld := prevByFP[fp]
		m, matched := matchByFP[fp]
		next := store.MetricAlertSeriesState{Fingerprint: fp, State: "inactive", LastEvalAt: &nowEval, Labels: map[string]string{}}
		if matched {
			next.Labels = m.labels
			if m.hasValue {
				v := m.value
				next.LastValue = &v
			}
		} else if hadOld {
			next.Labels = old.Labels
		}
		wasFiring := hadOld && old.State == "firing"
		if matched {
			switch {
			case rule.ForSeconds == 0:
				next.State = "firing"
				if old.FiringSince != nil {
					firingSince := *old.FiringSince
					next.FiringSince = &firingSince
				} else {
					firingSince := nowEval
					next.FiringSince = &firingSince
				}
				if old.PendingSince != nil {
					pendingSince := *old.PendingSince
					next.PendingSince = &pendingSince
				}
			case old.State == "firing":
				next.State = "firing"
				if old.FiringSince != nil {
					firingSince := *old.FiringSince
					next.FiringSince = &firingSince
				}
				if old.PendingSince != nil {
					pendingSince := *old.PendingSince
					next.PendingSince = &pendingSince
				}
			case old.PendingSince != nil:
				pendingSince := *old.PendingSince
				next.PendingSince = &pendingSince
				if nowEval.Sub(pendingSince) >= time.Duration(rule.ForSeconds)*time.Second {
					next.State = "firing"
					firingSince := nowEval
					next.FiringSince = &firingSince
				} else {
					next.State = "pending"
				}
			default:
				next.State = "pending"
				pendingSince := nowEval
				next.PendingSince = &pendingSince
			}
		}
		if next.State == "firing" && !wasFiring {
			emissions = append(emissions, metricRuleEmission{firing: true, series: next, value: next.LastValue})
		}
		if wasFiring && next.State == "inactive" {
			emissions = append(emissions, metricRuleEmission{resolved: true, series: next, value: old.LastValue})
		}
		states = append(states, next)
	}

	if err := scoped.ReplaceMetricAlertRuleSeries(evalCtx, rule.ID, states); err != nil {
		return rule, err
	}
	nextState := "inactive"
	var lastVal *float64
	var aggregatedPending, aggregatedFiring *time.Time
	for _, series := range states {
		if series.LastValue != nil && lastVal == nil {
			v := *series.LastValue
			lastVal = &v
		}
		if series.PendingSince != nil && (aggregatedPending == nil || series.PendingSince.Before(*aggregatedPending)) {
			v := *series.PendingSince
			aggregatedPending = &v
		}
		switch series.State {
		case "firing":
			nextState = "firing"
			if series.FiringSince != nil && (aggregatedFiring == nil || series.FiringSince.Before(*aggregatedFiring)) {
				v := *series.FiringSince
				aggregatedFiring = &v
			}
		case "pending":
			if nextState == "inactive" {
				nextState = "pending"
			}
		}
	}
	pending := aggregatedPending
	firing := aggregatedFiring
	if nextState == "inactive" {
		pending, firing = nil, nil
	}
	if nextState == "pending" {
		firing = nil
	}
	if err := scoped.UpdateMetricAlertRuleState(evalCtx, rule.ID, nextState, pending, firing, nowEval, lastVal, ""); err != nil {
		return rule, err
	}
	evalTime := nowEval
	rule.State = nextState
	rule.PendingSince = pending
	rule.FiringSince = firing
	rule.LastEvalAt = &evalTime
	rule.LastValue = lastVal
	rule.LastError = ""

	if len(emissions) == 0 {
		return rule, nil
	}
	inMaintenance, err := scoped.ProjectInMaintenance(evalCtx, nowEval)
	if err != nil {
		return rule, err
	}
	if inMaintenance {
		return rule, nil
	}
	deps := Deps{Store: scoped, Queue: queue}
	var notifyErrs []error
	for _, emission := range emissions {
		subject, body, payload := metricRuleNotification(rule, emission.series, emission.firing, emission.value, publicURL)
		metricLabels := map[string]string{}
		for k, v := range rule.Labels {
			metricLabels[k] = v
		}
		for k, v := range emission.series.Labels {
			if k == "__name__" {
				continue
			}
			metricLabels[k] = v
		}
		if _, ok := metricLabels["alertname"]; !ok {
			metricLabels["alertname"] = rule.Name
		}
		if _, ok := metricLabels["severity"]; !ok {
			metricLabels["severity"] = rule.Severity
		}
		target := notificationTarget{IsMetricRule: true, MetricLabels: metricLabels}
		for _, v := range metricLabels {
			if v != "" {
				target.Tags = append(target.Tags, v)
			}
		}
		if err := deps.queueMetricRuleNotification(evalCtx, rule.ChannelID, subject, body, payload, target); err != nil {
			notifyErrs = append(notifyErrs, err)
		}
	}
	if len(notifyErrs) > 0 {
		return rule, errors.Join(notifyErrs...)
	}
	return rule, nil
}

// SpoolStatsSource supplies live spool counters for internal TSDB series.
type SpoolStatsSource interface {
	PendingBytes() int64
	Accepted() int64
	Dropped() int64
	Drained() int64
}

// StartMetricsLoops runs background scraping, PromQL alert evaluation, and
// internal self-metrics emission when Metrics is configured.
func StartMetricsLoops(ctx context.Context, d Deps, spoolFn func() (accepted, dropped, drained, pendingBytes int64)) {
	if d.Metrics == nil || d.Store == nil {
		return
	}
	go func() {
		proxmoxPoller := NewProxmoxPoller()
		scrapeTick := time.NewTicker(10 * time.Second)
		evalTick := time.NewTicker(30 * time.Second)
		selfTick := time.NewTicker(30 * time.Second)
		proxmoxTick := time.NewTicker(5 * time.Second)
		spanTick := time.NewTicker(30 * time.Second)
		defer scrapeTick.Stop()
		defer evalTick.Stop()
		defer selfTick.Stop()
		defer proxmoxTick.Stop()
		defer spanTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-scrapeTick.C:
				refreshDueScrapes(ctx, d, now.UTC())
				runDueScrapes(ctx, d, now.UTC())
			case now := <-evalTick.C:
				runMetricAlertRules(ctx, d, now.UTC())
				runQueryRules(ctx, d, now.UTC())
			case now := <-selfTick.C:
				emitInternalSeries(ctx, d, now.UTC(), spoolFn)
			case now := <-proxmoxTick.C:
				proxmoxPoller.Tick(ctx, d, now.UTC())
			case now := <-spanTick.C:
				syncSpanMetrics(ctx, d, now.UTC())
			}
		}
	}()
}

const scrapeConcurrency = 4

func runDueScrapes(ctx context.Context, d Deps, now time.Time) {
	targets, err := d.Store.ListDueScrapeTargets(ctx, now)
	if err != nil {
		d.Log.Warn("list due scrape targets", "error", err)
		return
	}
	if len(targets) == 0 {
		return
	}
	sem := make(chan struct{}, scrapeConcurrency)
	var wg sync.WaitGroup
	for _, target := range targets {
		if ctx.Err() != nil {
			break
		}
		select {
		case sem <- struct{}{}:
		case <-ctx.Done():
			// Break out of the target loop, not just this select.
			return
		}
		if ctx.Err() != nil {
			break
		}
		wg.Add(1)
		go func(t store.ScrapeTarget) {
			defer wg.Done()
			defer func() { <-sem }()
			if ctx.Err() != nil {
				return
			}
			timeout := time.Duration(t.TimeoutSeconds) * time.Second
			if timeout <= 0 {
				timeout = 10 * time.Second
			}
			scrapeCtx, cancel := context.WithTimeout(ctx, timeout+2*time.Second)
			defer cancel()
			res := metrics.ScrapeOnce(scrapeCtx, safenet.HTTPClient(d.AllowPrivate, timeout), metrics.ScrapeSpec{
				Job: t.Job, URL: t.URL, Labels: t.Labels, BearerToken: t.BearerToken,
			})
			wr, _ := d.Metrics.WriteSamples(ctx, t.ProjectID, res.Samples, res.Metadata)
			status := "down"
			if res.Up {
				status = "up"
			}
			scoped := d.Store.ForProject(t.ProjectID).ForWorkspace(t.WorkspaceID)
			pCtx := store.WithProject(store.WithWorkspace(ctx, t.WorkspaceID), t.ProjectID)
			_ = scoped.RecordScrapeOutcome(pCtx, t.ID, status, res.Error, res.DurationMS, wr.Accepted, now)
			_ = scoped.RecordIngestSourceStats(pCtx, "scrape", int64(wr.Accepted), int64(wr.DroppedSeries), res.Error)
		}(target)
	}
	wg.Wait()
}

func runMetricAlertRules(ctx context.Context, d Deps, now time.Time) {
	rules, err := d.Store.ListEnabledMetricAlertRules(ctx)
	if err != nil {
		d.Log.Warn("list metric alert rules", "error", err)
		return
	}
	for _, r := range rules {
		if ctx.Err() != nil {
			return
		}
		if _, err := EvaluateMetricRule(ctx, d.Store, d.Queue, d.Metrics, d.PublicURL, r, now); err != nil {
			d.Log.Warn("evaluate metric alert rule", "rule", r.ID, "error", err)
		}
	}
}

func emitInternalSeries(ctx context.Context, d Deps, now time.Time, spoolFn func() (accepted, dropped, drained, pendingBytes int64)) {
	projects, err := d.Store.ListProjectsWithMetricsEnabled(ctx)
	if err != nil {
		return
	}
	nowMS := now.UnixMilli()
	var spAcc, spDrop, spDrain, spPending int64
	if spoolFn != nil {
		spAcc, spDrop, spDrain, spPending = spoolFn()
	}
	for _, p := range projects {
		if ctx.Err() != nil {
			return
		}
		pCtx := store.WithProject(store.WithWorkspace(ctx, p.WorkspaceID), p.ProjectID)
		scoped := d.Store.ForProject(p.ProjectID).ForWorkspace(p.WorkspaceID)
		m, err := scoped.Metrics(pCtx)
		if err != nil {
			continue
		}
		samples := []metrics.Sample{
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_jobs_pending"}}, TimestampMS: nowMS, Value: float64(m.JobsPending)},
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_jobs_exhausted"}}, TimestampMS: nowMS, Value: float64(m.JobsFailed)},
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_monitors_up"}}, TimestampMS: nowMS, Value: float64(m.MonitorsUp)},
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_monitors_down"}}, TimestampMS: nowMS, Value: float64(m.MonitorsDown)},
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_incidents_open"}}, TimestampMS: nowMS, Value: float64(m.IncidentsOpen)},
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_spool_accepted_total"}}, TimestampMS: nowMS, Value: float64(spAcc)},
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_spool_dropped_total"}}, TimestampMS: nowMS, Value: float64(spDrop)},
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_spool_drained_total"}}, TimestampMS: nowMS, Value: float64(spDrain)},
			{Labels: []metrics.Label{{Name: "__name__", Value: "crowsnest_spool_pending_bytes"}}, TimestampMS: nowMS, Value: float64(spPending)},
		}
		if stats, err := scoped.ListIngestSourceStats(pCtx); err == nil {
			for _, st := range stats {
				samples = append(samples,
					metrics.Sample{
						Labels:      []metrics.Label{{Name: "__name__", Value: "crowsnest_ingest_accepted_total"}, {Name: "source", Value: st.Source}},
						TimestampMS: nowMS, Value: float64(st.AcceptedCount),
					},
					metrics.Sample{
						Labels:      []metrics.Label{{Name: "__name__", Value: "crowsnest_ingest_dropped_total"}, {Name: "source", Value: st.Source}},
						TimestampMS: nowMS, Value: float64(st.DroppedCount),
					},
				)
			}
		}
		if hosts, err := scoped.ListHosts(pCtx, ""); err == nil {
			for _, h := range hosts {
				up := 0.0
				if h.Status == "up" || h.Status == "warn" {
					up = 1.0
				}
				lbls := []metrics.Label{
					{Name: "__name__", Value: "crowsnest_host_up"},
					{Name: "host", Value: h.Name},
					{Name: "host_id", Value: h.ID},
				}
				samples = append(samples, metrics.Sample{Labels: lbls, TimestampMS: nowMS, Value: up})
				if h.LastSeenAt.Valid {
					lastLbls := []metrics.Label{
						{Name: "__name__", Value: "crowsnest_host_last_seen_timestamp_seconds"},
						{Name: "host", Value: h.Name},
						{Name: "host_id", Value: h.ID},
					}
					samples = append(samples, metrics.Sample{Labels: lastLbls, TimestampMS: nowMS, Value: float64(h.LastSeenAt.Time.Unix())})
				}
			}
		}
		_, _ = d.Metrics.WriteSamples(ctx, p.ProjectID, samples, nil)
	}
}

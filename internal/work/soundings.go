package work

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"time"

	"github.com/prometheus/prometheus/promql"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// EvaluateMetricRule evaluates one PromQL alert rule, persists state transitions
// (inactive -> pending -> firing), and queues notifications on firing transition.
func EvaluateMetricRule(ctx context.Context, st *store.Store, queue *jobs.Queue, ms *metrics.Store, publicURL string, rule store.MetricAlertRule, now time.Time) (store.MetricAlertRule, error) {
	scoped := st.ForProject(rule.ProjectID)
	evalCtx := store.WithProject(ctx, rule.ProjectID)
	if rule.WorkspaceID != "" {
		scoped = scoped.ForWorkspace(rule.WorkspaceID)
		evalCtx = store.WithWorkspace(evalCtx, rule.WorkspaceID)
	}
	res, err := ms.InstantQuery(ctx, rule.ProjectID, rule.Expr, now)
	errMsg := ""
	matched := false
	var valPtr *float64
	if err != nil {
		errMsg = err.Error()
	} else if res.Err != nil {
		errMsg = res.Err.Error()
	} else {
		switch v := res.Value.(type) {
		case promql.Vector:
			if len(v) > 0 {
				matched = true
				f := v[0].F
				if !math.IsNaN(f) && !math.IsInf(f, 0) {
					valPtr = &f
				}
			}
		case promql.Scalar:
			if v.V != 0 && !math.IsNaN(v.V) {
				matched = true
				f := v.V
				if !math.IsInf(f, 0) {
					valPtr = &f
				}
			}
		}
	}

	nextState := "inactive"
	var pendingSince, firingSince *time.Time
	wasFiring := rule.State == "firing"
	if errMsg != "" {
		nextState = rule.State
		pendingSince = rule.PendingSince
		firingSince = rule.FiringSince
	} else if matched {
		if rule.ForSeconds == 0 {
			nextState = "firing"
			if rule.FiringSince != nil {
				firingSince = rule.FiringSince
			} else {
				t := now.UTC()
				firingSince = &t
			}
		} else if rule.State == "firing" {
			nextState = "firing"
			firingSince = rule.FiringSince
			pendingSince = rule.PendingSince
		} else if rule.PendingSince != nil {
			pendingSince = rule.PendingSince
			if now.Sub(*rule.PendingSince) >= time.Duration(rule.ForSeconds)*time.Second {
				nextState = "firing"
				t := now.UTC()
				firingSince = &t
			} else {
				nextState = "pending"
			}
		} else {
			nextState = "pending"
			t := now.UTC()
			pendingSince = &t
		}
	}

	if err := scoped.UpdateMetricAlertRuleState(evalCtx, rule.ID, nextState, pendingSince, firingSince, now, valPtr, errMsg); err != nil {
		return rule, err
	}
	if nextState == "firing" && !wasFiring {
		subject := fmt.Sprintf("[%s] %s firing", rule.Severity, rule.Name)
		summary := rule.Annotations["summary"]
		if summary == "" {
			summary = "PromQL expression matched: " + rule.Expr
		}
		if valPtr != nil {
			summary += fmt.Sprintf(" (value %.4g)", *valPtr)
		}
		body := summary
		if publicURL != "" {
			body += "\n\n" + publicURL + "/metrics"
		}
		payload, _ := json.Marshal(map[string]any{
			"ruleId": rule.ID, "name": rule.Name, "expr": rule.Expr, "severity": rule.Severity, "value": valPtr,
		})
		queued := false
		if rule.ChannelID != nil && *rule.ChannelID != "" {
			if err := scoped.QueueNotification(evalCtx, *rule.ChannelID, subject, body, payload); err == nil {
				queued = true
			}
		} else {
			channels, err := scoped.ListNotificationChannels(evalCtx)
			if err == nil {
				for _, ch := range channels {
					if !ch.Enabled || !channelSubscribed(ch.Events, "down") {
						continue
					}
					if err := scoped.QueueNotification(evalCtx, ch.ID, subject, body, payload); err == nil {
						queued = true
					}
				}
			}
		}
		if queued && queue != nil {
			wsID := rule.WorkspaceID
			if wsID == "" {
				// Legacy rules created before workspace propagation keep ws_default; new rules store their workspace.
				wsID = store.DefaultWorkspaceID
			}
			_ = queue.EnqueueForWorkspace(evalCtx, wsID, "notify.drain", map[string]any{"workspace_id": wsID}, now, 3)
		}
	}
	rule.State = nextState
	rule.PendingSince = pendingSince
	rule.FiringSince = firingSince
	evalTime := now.UTC()
	rule.LastEvalAt = &evalTime
	rule.LastValue = valPtr
	rule.LastError = errMsg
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
		scrapeTick := time.NewTicker(10 * time.Second)
		evalTick := time.NewTicker(30 * time.Second)
		selfTick := time.NewTicker(30 * time.Second)
		defer scrapeTick.Stop()
		defer evalTick.Stop()
		defer selfTick.Stop()
		for {
			select {
			case <-ctx.Done():
				return
			case now := <-scrapeTick.C:
				runDueScrapes(ctx, d, now.UTC())
			case now := <-evalTick.C:
				runMetricAlertRules(ctx, d, now.UTC())
			case now := <-selfTick.C:
				emitInternalSeries(ctx, d, now.UTC(), spoolFn)
			}
		}
	}()
}

func runDueScrapes(ctx context.Context, d Deps, now time.Time) {
	targets, err := d.Store.ListDueScrapeTargets(ctx, now)
	if err != nil {
		d.Log.Warn("list due scrape targets", "error", err)
		return
	}
	for _, t := range targets {
		if ctx.Err() != nil {
			return
		}
		timeout := time.Duration(t.TimeoutSeconds) * time.Second
		if timeout <= 0 {
			timeout = 10 * time.Second
		}
		res := metrics.ScrapeOnce(ctx, safenet.HTTPClient(d.AllowPrivate, timeout), metrics.ScrapeSpec{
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
	}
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
		_, _ = d.Metrics.WriteSamples(ctx, p.ProjectID, samples, nil)
	}
}

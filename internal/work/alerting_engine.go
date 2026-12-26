package work

import (
	"context"
	"encoding/json"
	"fmt"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/alerting"
	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func alertSources(d Deps, st *store.Store) alerting.Sources {
	src := alerting.Sources{Store: st}
	if d.Metrics != nil {
		src.Metrics = d.Metrics
	}
	if d.Telemetry != nil {
		src.Telemetry = d.Telemetry
	}
	return src
}

// EvaluateAlertRule evaluates one unified rule, persists its state machine
// and alert row, and queues one notification for each firing or resolved
// transition. Active maintenance windows and silences suppress delivery only.
func EvaluateAlertRule(ctx context.Context, d Deps, rule store.AlertRule, now time.Time) (store.AlertRule, error) {
	if d.Store == nil {
		return rule, store.ErrInvalid
	}
	scoped := d.Store.ForProject(rule.ProjectID)
	evalCtx := store.WithProject(ctx, rule.ProjectID)
	if rule.WorkspaceID != "" {
		scoped = scoped.ForWorkspace(rule.WorkspaceID)
		evalCtx = store.WithWorkspace(evalCtx, rule.WorkspaceID)
	}
	nowEval := now.UTC()
	src := alertSources(d, scoped)
	sample := alerting.EvaluateAt(evalCtx, rule.ProjectID, rule, src, nowEval)

	if !sample.OK || sample.Error != "" {
		msg := sample.Error
		if msg == "" {
			msg = "evaluation unavailable"
		}
		if err := scoped.UpdateAlertRuleState(evalCtx, rule.ID, rule.State, rule.PendingSince, rule.FiringSince, nowEval, rule.LastValue, msg); err != nil {
			return rule, err
		}
		evalAt := nowEval
		rule.LastEvalAt = &evalAt
		rule.LastError = msg
		return rule, nil
	}

	prev := alerting.StateOf(rule)
	matched := alerting.SampleMatches(rule, sample)
	next, event := alerting.Advance(prev, matched, nowEval, rule.ForSeconds)
	value := sample.Value
	if err := scoped.UpdateAlertRuleState(evalCtx, rule.ID, next.State, next.PendingSince, next.FiringSince, nowEval, &value, ""); err != nil {
		return rule, err
	}
	alerting.ApplyState(&rule, next)
	evalAt := nowEval
	rule.LastEvalAt = &evalAt
	rule.LastValue = &value
	rule.LastError = ""

	if next.State == alerting.StateFiring {
		if _, err := scoped.UpsertFiringAlert(evalCtx, buildAlert(rule, sample, nowEval)); err != nil {
			return rule, err
		}
	} else if event == "resolved" {
		if _, err := scoped.ResolveRuleAlerts(evalCtx, rule.ID, nowEval); err != nil {
			return rule, err
		}
	}

	if event == "" {
		return rule, nil
	}

	// Maintenance and silences suppress delivery independently of state and
	// alert rows, which were already persisted above.
	target := alertTarget(rule, sample)
	if d.alertInMaintenance(evalCtx, scoped, rule, target, nowEval) {
		return rule, nil
	}
	deps := d
	deps.Store = scoped
	if deps.silenced(evalCtx, "down", target, nowEval) {
		return rule, nil
	}
	subject, body, payload := alertNotification(rule, sample, event, d.PublicURL)
	if err := deps.queueAlertNotification(evalCtx, scoped, rule, target, subject, body, payload); err != nil {
		return rule, err
	}
	return rule, nil
}

func buildAlert(rule store.AlertRule, sample alerting.Sample, at time.Time) store.Alert {
	labels := map[string]any{}
	for k, v := range rule.Labels {
		labels[k] = v
	}
	for k, v := range sample.Labels {
		if k == "__name__" {
			continue
		}
		labels[k] = v
	}
	labels["alertname"] = rule.Name
	labels["severity"] = rule.Severity
	title := rule.Name
	if s, ok := rule.Annotations["title"].(string); ok && strings.TrimSpace(s) != "" {
		title = strings.TrimSpace(s)
	}
	summary := fmt.Sprintf("Value %.4g vs condition %s %.4g (kind %s, window %ds).",
		sample.Value, rule.Condition, rule.Threshold, rule.Kind, rule.WindowSeconds)
	if s, ok := rule.Annotations["summary"].(string); ok && strings.TrimSpace(s) != "" {
		summary = strings.TrimSpace(s) + fmt.Sprintf(" (value %.4g)", sample.Value)
	}
	fp := sample.Fingerprint
	if fp == "" {
		fp = "default"
	}
	value := sample.Value
	return store.Alert{
		ProjectID:   rule.ProjectID,
		RuleID:      rule.ID,
		Fingerprint: fp,
		State:       "firing",
		Severity:    rule.Severity,
		Title:       title,
		Summary:     summary,
		Value:       &value,
		Labels:      labels,
		FiredAt:     at,
	}
}

func alertNotification(rule store.AlertRule, sample alerting.Sample, event, publicURL string) (string, string, json.RawMessage) {
	subject := fmt.Sprintf("[%s] %s %s", rule.Severity, rule.Name, event)
	var body string
	if event == "resolved" {
		body = fmt.Sprintf("%s is resolved: value %.4g no longer matches condition %s %.4g (kind %s, window %ds).",
			rule.Name, sample.Value, rule.Condition, rule.Threshold, rule.Kind, rule.WindowSeconds)
	} else {
		body = fmt.Sprintf("%s is firing: value %.4g matches condition %s %.4g (kind %s, window %ds).",
			rule.Name, sample.Value, rule.Condition, rule.Threshold, rule.Kind, rule.WindowSeconds)
	}
	if s, ok := rule.Annotations["description"].(string); ok && strings.TrimSpace(s) != "" {
		body = strings.TrimSpace(s) + "\n" + body
	}
	if publicURL != "" {
		body += "\n\n" + strings.TrimRight(publicURL, "/") + "/alerts"
	}
	payload, _ := json.Marshal(map[string]any{
		"ruleId": rule.ID, "ruleName": rule.Name, "kind": rule.Kind,
		"severity": rule.Severity, "state": event, "value": sample.Value,
		"fingerprint": sample.Fingerprint, "labels": rule.Labels,
	})
	return subject, body, payload
}

func alertTarget(rule store.AlertRule, sample alerting.Sample) notificationTarget {
	target := notificationTarget{IsMetricRule: true, MetricLabels: map[string]string{}}
	add := func(k, v string) {
		k = strings.TrimSpace(k)
		v = strings.TrimSpace(v)
		if k != "" && v != "" {
			target.MetricLabels[k] = v
		}
	}
	for k, v := range rule.Labels {
		add(fmt.Sprint(k), fmt.Sprint(v))
	}
	for k, v := range sample.Labels {
		if k == "__name__" {
			continue
		}
		add(k, v)
	}
	add("alertname", rule.Name)
	add("name", rule.Name)
	add("rule", rule.ID)
	add("rule_id", rule.ID)
	add("kind", rule.Kind)
	add("severity", rule.Severity)
	for _, key := range []string{"monitor", "monitorId", "monitor_id"} {
		if v := target.MetricLabels[key]; v != "" && target.MonitorID == "" {
			target.MonitorID = v
		}
	}
	for _, key := range []string{"domain", "domainId", "domain_id"} {
		if v := target.MetricLabels[key]; v != "" && target.DomainID == "" {
			target.DomainID = v
		}
	}
	for _, v := range target.MetricLabels {
		if v != "" {
			target.Tags = append(target.Tags, v)
		}
	}
	return target
}

func (d Deps) alertInMaintenance(ctx context.Context, scoped *store.Store, rule store.AlertRule, target notificationTarget, at time.Time) bool {
	if scoped == nil {
		return false
	}
	if ok, err := scoped.ProjectInMaintenance(ctx, at); err == nil && ok {
		return true
	}
	if target.MonitorID != "" {
		if ok, err := scoped.MonitorInMaintenance(ctx, target.MonitorID, at); err == nil && ok {
			return true
		}
	}
	if target.DomainID == "" && target.MonitorID == "" {
		return false
	}
	windows, err := scoped.ListMaintenanceWindows(ctx)
	if err != nil {
		return false
	}
	for _, w := range windows {
		if !w.Active {
			continue
		}
		matched := false
		if w.MonitorID != nil && *w.MonitorID == target.MonitorID && target.MonitorID != "" {
			matched = true
		}
		if w.DomainID != nil && *w.DomainID == target.DomainID && target.DomainID != "" {
			matched = true
		}
		for _, mid := range w.MonitorIDs {
			if mid == target.MonitorID && target.MonitorID != "" {
				matched = true
			}
		}
		if !matched {
			continue
		}
		for _, occ := range w.Occurrences(at.Add(-time.Hour), at) {
			if !at.Before(occ.Start) && at.Before(occ.End) {
				return true
			}
		}
	}
	return false
}

// queueAlertNotification honors an explicit rule channel first; otherwise it
// applies the existing notification routing rules and falls back to all
// enabled subscribed channels when no routing rule matches.
func (d Deps) queueAlertNotification(ctx context.Context, scoped *store.Store, rule store.AlertRule, target notificationTarget, subject, body string, payload json.RawMessage) error {
	channels, err := scoped.ListNotificationChannels(ctx)
	if err != nil {
		return err
	}
	var selected []store.NotificationChannel
	if rule.ChannelID != nil && strings.TrimSpace(*rule.ChannelID) != "" {
		for _, ch := range channels {
			if ch.ID == *rule.ChannelID {
				selected = append(selected, ch)
				break
			}
		}
	} else {
		rules, err := scoped.ListNotificationRules(ctx)
		if err != nil {
			return err
		}
		matched := false
		routed := map[string]bool{}
		for _, nr := range rules {
			if notificationRuleMatches(nr, "down", target) {
				matched = true
				routed[nr.ChannelID] = true
			}
		}
		for _, ch := range channels {
			if matched && !routed[ch.ID] {
				continue
			}
			selected = append(selected, ch)
		}
	}
	queued := false
	for _, ch := range selected {
		if !ch.Enabled {
			continue
		}
		if !channelSubscribed(ch.Events, "down") && !channelSubscribed(ch.Events, "metric") && !channelSubscribed(ch.Events, "alert") {
			continue
		}
		if err := scoped.QueueNotification(ctx, ch.ID, subject, body, payload); err != nil {
			return err
		}
		queued = true
	}
	if queued && d.Queue != nil {
		return d.enqueueNotifyDrain(ctx)
	}
	return nil
}

// PreviewAlertRule runs the same evaluator over the last 24 hours without
// writing rule state or alert rows.
func PreviewAlertRule(ctx context.Context, d Deps, projectID string, rule store.AlertRule) (alerting.Preview, error) {
	if d.Store == nil {
		return alerting.Preview{}, store.ErrInvalid
	}
	scoped := d.Store.ForProject(projectID)
	evalCtx := store.WithProject(ctx, projectID)
	if rule.WorkspaceID != "" {
		scoped = scoped.ForWorkspace(rule.WorkspaceID)
		evalCtx = store.WithWorkspace(evalCtx, rule.WorkspaceID)
	}
	src := alertSources(d, scoped)
	return alerting.PreviewRule(evalCtx, projectID, rule, src, time.Now().UTC()), nil
}

// alertingEvaluate is the worker handler: it evaluates enabled rules for one
// workspace on the scheduler cadence.
func (d Deps) alertingEvaluate(ctx context.Context, j jobs.Job) error {
	if d.Store == nil {
		return nil
	}
	workspaceID := j.WorkspaceID
	if len(j.Payload) > 0 {
		var p struct {
			WorkspaceID string `json:"workspace_id"`
		}
		if err := payloadOf(j, &p); err != nil {
			return err
		}
		if p.WorkspaceID != "" {
			workspaceID = p.WorkspaceID
		}
	}
	if workspaceID == "" {
		workspaceID = store.DefaultWorkspaceID
	}
	ctx = store.WithWorkspace(ctx, workspaceID)
	rules, err := d.Store.ListEnabledAlertRulesForWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	now := time.Now().UTC()
	for _, rule := range rules {
		if ctx.Err() != nil {
			return ctx.Err()
		}
		scopedDeps := d
		scopedDeps.Store = d.Store.ForProject(rule.ProjectID).ForWorkspace(rule.WorkspaceID)
		if _, err := EvaluateAlertRule(ctx, scopedDeps, rule, now); err != nil && d.Log != nil {
			d.Log.Warn("evaluate alert rule", "rule", rule.ID, "error", err)
		}
	}
	return nil
}

package errors

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// errorRuleChannelSubscribed reports whether a channel accepts down or metric
// events, matching the metric-rule routing subscription check.
func errorRuleChannelSubscribed(events []string) bool {
	for _, e := range events {
		if e == "down" || e == "metric" || e == "all" {
			return true
		}
	}
	return false
}

// errorRuleRoutingMatch reports whether a notification rule routes error-rule
// notifications for the given target labels. Rules match on event "down" with
// match type "all", or match type "metric" whose JSON label map is a subset of
// the target labels.
func errorRuleRoutingMatch(nr store.NotificationRule, target map[string]string) bool {
	if !nr.Enabled || nr.Event != "down" {
		return false
	}
	switch nr.MatchType {
	case "all":
		return true
	case "metric":
		want := map[string]string{}
		if strings.TrimSpace(nr.MatchValue) != "" {
			if err := json.Unmarshal([]byte(nr.MatchValue), &want); err != nil {
				return false
			}
		}
		for k, v := range want {
			if target[k] != v {
				return false
			}
		}
		return true
	}
	return false
}

// routeErrorRuleNotification queues a notification for one error rule through
// the workspace routing rules, following the same pattern as metric rules.
// Queue failures are logged and skipped so one bad channel never stalls event
// processing.
func (d *Drainer) routeErrorRuleNotification(ctx context.Context, scoped *store.Store, rule store.ErrorRule, subject, body string, payload json.RawMessage) {
	channels, err := scoped.ListNotificationChannels(ctx)
	if err != nil {
		d.log().Warn("error rule list channels", "error", err, "rule", rule.ID)
		return
	}
	notifyRules, err := scoped.ListNotificationRules(ctx)
	if err != nil {
		d.log().Warn("error rule list notification rules", "error", err, "rule", rule.ID)
		return
	}
	target := map[string]string{"kind": "error_" + rule.Kind}
	routed := map[string]bool{}
	matched := false
	for _, nr := range notifyRules {
		if !errorRuleRoutingMatch(nr, target) {
			continue
		}
		matched = true
		routed[nr.ChannelID] = true
	}
	for _, ch := range channels {
		if !ch.Enabled || !errorRuleChannelSubscribed(ch.Events) {
			continue
		}
		if matched {
			if !routed[ch.ID] {
				continue
			}
		} else if rule.ChannelID != nil && *rule.ChannelID != "" && ch.ID != *rule.ChannelID {
			continue
		}
		if err := scoped.QueueNotification(ctx, ch.ID, subject, body, payload); err != nil {
			d.log().Warn("error rule queue notification", "error", err, "rule", rule.ID, "channel", ch.ID)
			continue
		}
	}
}

// errorRuleNotification builds the subject, body and payload for one rule
// firing or resolving.
func errorRuleNotification(rule store.ErrorRule, action string, detail map[string]any) (string, string, json.RawMessage) {
	subject := fmt.Sprintf("[%s] %s %s", rule.Severity, rule.Name, action)
	bodyLines := []string{fmt.Sprintf("Error rule %q (%s) is %s.", rule.Name, rule.Kind, action)}
	payloadMap := map[string]any{
		"ruleId":    rule.ID,
		"ruleName":  rule.Name,
		"kind":      rule.Kind,
		"action":    action,
		"errorKind": rule.Kind,
	}
	for k, v := range detail {
		payloadMap[k] = v
		switch val := v.(type) {
		case string:
			if val != "" {
				bodyLines = append(bodyLines, fmt.Sprintf("%s: %s", k, val))
			}
		case float64:
			bodyLines = append(bodyLines, fmt.Sprintf("%s: %v", k, val))
		case int64:
			bodyLines = append(bodyLines, fmt.Sprintf("%s: %d", k, val))
		}
	}
	payload, _ := json.Marshal(payloadMap)
	return subject, strings.Join(bodyLines, "\n"), payload
}

// evaluateErrorRulesForEvent runs new_issue, regression and frequency rules
// after a new error event was stored. created reports whether the event
// created a new issue row; issue is the post-insert issue state.
func (d *Drainer) evaluateErrorRulesForEvent(ctx context.Context, scoped *store.Store, in store.ErrorEventInput, issue store.Issue, created bool) {
	// new_issue: fire once per newly created issue.
	if created {
		rules, err := scoped.ListEnabledErrorRules(ctx, "new_issue")
		if err != nil {
			d.log().Warn("error rule list new_issue", "error", err, "project", issue.ProjectID)
		} else {
			for _, rule := range rules {
				detail := map[string]any{
					"issueId":    issue.ID,
					"issueTitle": issue.Title,
				}
				if in.Release != "" {
					detail["release"] = in.Release
				}
				subject, body, payload := errorRuleNotification(rule, "firing", detail)
				d.routeErrorRuleNotification(ctx, scoped, rule, subject, body, payload)
				if err := scoped.RecordErrorRuleFired(ctx, rule.ID); err != nil {
					d.log().Warn("error rule record fired", "error", err, "rule", rule.ID)
				}
			}
		}
	}

	// regression: fire once when an issue transitions resolved -> regressed.
	// The store preserves RegressedAt on repeated regressed events, so
	// RegressedAt == OccurredAt identifies the transition event exactly.
	if issue.Status == "regressed" && issue.RegressedAt != nil &&
		issue.RegressedAt.UTC().Equal(in.OccurredAt.UTC()) {
		rules, err := scoped.ListEnabledErrorRules(ctx, "regression")
		if err != nil {
			d.log().Warn("error rule list regression", "error", err, "project", issue.ProjectID)
		} else {
			for _, rule := range rules {
				detail := map[string]any{
					"issueId":    issue.ID,
					"issueTitle": issue.Title,
				}
				if in.Release != "" {
					detail["release"] = in.Release
				}
				subject, body, payload := errorRuleNotification(rule, "firing", detail)
				d.routeErrorRuleNotification(ctx, scoped, rule, subject, body, payload)
				if err := scoped.RecordErrorRuleFired(ctx, rule.ID); err != nil {
					d.log().Warn("error rule record fired", "error", err, "rule", rule.ID)
				}
			}
		}
	}

	// frequency: count events in the rolling window and transition state.
	rules, err := scoped.ListEnabledErrorRules(ctx, "frequency")
	if err != nil {
		d.log().Warn("error rule list frequency", "error", err, "project", issue.ProjectID)
		return
	}
	if len(rules) == 0 {
		return
	}
	receivedAt := in.ReceivedAt.UTC()
	if receivedAt.IsZero() {
		receivedAt = time.Now().UTC()
	}
	for _, rule := range rules {
		window := time.Duration(rule.WindowMinutes) * time.Minute
		since := receivedAt.Add(-window)
		count, err := scoped.CountErrorEventsBetween(ctx, since, receivedAt)
		if err != nil {
			d.log().Warn("error rule count events", "error", err, "rule", rule.ID)
			continue
		}
		threshold := int64(math.Ceil(rule.Threshold))
		if threshold < 1 {
			threshold = 1
		}
		firing := count >= threshold
		if firing && rule.State != "firing" {
			detail := map[string]any{"count": count}
			subject, body, payload := errorRuleNotification(rule, "firing", detail)
			d.routeErrorRuleNotification(ctx, scoped, rule, subject, body, payload)
			if _, err := scoped.SetErrorRuleState(ctx, rule.ID, "firing"); err != nil {
				d.log().Warn("error rule set state", "error", err, "rule", rule.ID)
			}
		} else if !firing && rule.State == "firing" {
			detail := map[string]any{"count": count}
			subject, body, payload := errorRuleNotification(rule, "resolved", detail)
			d.routeErrorRuleNotification(ctx, scoped, rule, subject, body, payload)
			if _, err := scoped.SetErrorRuleState(ctx, rule.ID, "inactive"); err != nil {
				d.log().Warn("error rule set state", "error", err, "rule", rule.ID)
			}
		}
	}
}

// evaluateErrorRulesForSession runs crash_free rules after a release session
// was upserted. Rules fire when the crash-free session percentage drops
// strictly below the configured threshold.
func (d *Drainer) evaluateErrorRulesForSession(ctx context.Context, scoped *store.Store, release string) {
	if strings.TrimSpace(release) == "" {
		return
	}
	rules, err := scoped.ListEnabledErrorRules(ctx, "crash_free")
	if err != nil {
		d.log().Warn("error rule list crash_free", "error", err, "release", release)
		return
	}
	if len(rules) == 0 {
		return
	}
	health, err := scoped.ReleaseHealth(ctx, release)
	if err != nil {
		d.log().Warn("error rule release health", "error", err, "release", release)
		return
	}
	if health.Sessions == 0 {
		return
	}
	crashFreePercent := health.CrashFreeSessions * 100
	for _, rule := range rules {
		firing := crashFreePercent < rule.Threshold
		detail := map[string]any{
			"release":           release,
			"crashFreeSessions": math.Round(crashFreePercent*100) / 100,
		}
		if firing && rule.State != "firing" {
			subject, body, payload := errorRuleNotification(rule, "firing", detail)
			d.routeErrorRuleNotification(ctx, scoped, rule, subject, body, payload)
			if _, err := scoped.SetErrorRuleState(ctx, rule.ID, "firing"); err != nil {
				d.log().Warn("error rule set state", "error", err, "rule", rule.ID)
			}
		} else if !firing && rule.State == "firing" {
			subject, body, payload := errorRuleNotification(rule, "resolved", detail)
			d.routeErrorRuleNotification(ctx, scoped, rule, subject, body, payload)
			if _, err := scoped.SetErrorRuleState(ctx, rule.ID, "inactive"); err != nil {
				d.log().Warn("error rule set state", "error", err, "rule", rule.ID)
			}
		}
	}
}

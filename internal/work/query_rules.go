package work

import (
	"context"
	"encoding/json"
	"fmt"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func queryRuleTriggered(condition string, threshold float64, count int64) bool {
	switch condition {
	case "count_above":
		return float64(count) > threshold
	case "count_below":
		return float64(count) < threshold
	case "absence":
		return count == 0
	default:
		return false
	}
}

// EvaluateQueryRule evaluates one logs/traces query rule against ClickHouse,
// updates its state machine (inactive -> pending -> firing -> inactive), and
// queues notifications through existing routing rules (suppressed during
// maintenance windows without suppressing state transitions).
func EvaluateQueryRule(ctx context.Context, d Deps, rule store.QueryRule, now time.Time) (store.QueryRule, error) {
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
	if d.Telemetry == nil || !d.Telemetry.Enabled() || !d.Telemetry.Available(evalCtx) {
		msg := "ClickHouse telemetry plane is unavailable"
		_ = scoped.UpdateQueryRuleState(evalCtx, rule.ID, rule.State, rule.PendingSince, rule.FiringSince, nowEval, rule.LastCount, msg)
		rule.LastEvalAt = &nowEval
		rule.LastError = msg
		return rule, nil
	}
	window := time.Duration(rule.WindowSeconds) * time.Second
	if window < time.Minute {
		window = 5 * time.Minute
	}
	count, err := d.Telemetry.CountQuery(evalCtx, rule.ProjectID, rule.Signal, rule.QueryText, nowEval.Add(-window), nowEval, 10*time.Second)
	if err != nil {
		msg := err.Error()
		_ = scoped.UpdateQueryRuleState(evalCtx, rule.ID, rule.State, rule.PendingSince, rule.FiringSince, nowEval, rule.LastCount, msg)
		rule.LastEvalAt = &nowEval
		rule.LastError = msg
		return rule, err
	}
	matched := queryRuleTriggered(rule.Condition, rule.Threshold, count)
	prevState := rule.State
	nextState := "inactive"
	var pendingSince, firingSince *time.Time
	emitFiring, emitResolved := false, false
	if matched {
		if rule.ForSeconds == 0 || prevState == "firing" {
			nextState = "firing"
			if rule.FiringSince != nil {
				t := *rule.FiringSince
				firingSince = &t
			} else {
				t := nowEval
				firingSince = &t
			}
			if rule.PendingSince != nil {
				t := *rule.PendingSince
				pendingSince = &t
			}
			if prevState != "firing" {
				emitFiring = true
			}
		} else {
			start := nowEval
			if rule.PendingSince != nil {
				start = *rule.PendingSince
			}
			pendingSince = &start
			if nowEval.Sub(start) >= time.Duration(rule.ForSeconds)*time.Second {
				nextState = "firing"
				t := nowEval
				firingSince = &t
				emitFiring = true
			} else {
				nextState = "pending"
			}
		}
	} else if prevState == "firing" {
		emitResolved = true
	}

	if err := scoped.UpdateQueryRuleState(evalCtx, rule.ID, nextState, pendingSince, firingSince, nowEval, &count, ""); err != nil {
		return rule, err
	}
	rule.State = nextState
	rule.PendingSince = pendingSince
	rule.FiringSince = firingSince
	rule.LastEvalAt = &nowEval
	rule.LastCount = &count
	rule.LastError = ""

	if !emitFiring && !emitResolved {
		return rule, nil
	}
	// Maintenance windows suppress delivery, never state.
	if inMaintenance, _ := scoped.ProjectInMaintenance(evalCtx, nowEval); inMaintenance {
		return rule, nil
	}
	action := "resolved"
	if emitFiring {
		action = "firing"
	}
	subject := fmt.Sprintf("[%s] %s %s", rule.Severity, rule.Name, action)
	body := fmt.Sprintf("Query rule %s on %s is %s (count=%d, condition=%s, threshold=%.4g, query=%q).",
		rule.Name, rule.Signal, action, count, rule.Condition, rule.Threshold, rule.QueryText)
	if d.PublicURL != "" {
		path := "/logs"
		if rule.Signal == "traces" {
			path = "/traces"
		}
		body += "\n\n" + d.PublicURL + path
	}
	payload, _ := json.Marshal(map[string]any{
		"ruleId": rule.ID, "name": rule.Name, "signal": rule.Signal, "query": rule.QueryText,
		"condition": rule.Condition, "threshold": rule.Threshold, "count": count, "state": action, "severity": rule.Severity,
	})
	dScoped := d
	dScoped.Store = scoped
	_ = dScoped.queueMetricRuleNotification(evalCtx, rule.ChannelID, subject, body, payload, notificationTarget{
		IsMetricRule: true,
		MetricLabels: map[string]string{"signal": rule.Signal, "severity": rule.Severity, "kind": "query_" + rule.Condition, "name": rule.Name},
	})
	return rule, nil
}

func runQueryRules(ctx context.Context, d Deps, now time.Time) {
	if d.Store == nil || d.Telemetry == nil || !d.Telemetry.Enabled() {
		return
	}
	rules, err := d.Store.ListEnabledQueryRules(ctx)
	if err != nil {
		if d.Log != nil {
			d.Log.Warn("list query rules", "error", err)
		}
		return
	}
	for _, r := range rules {
		if ctx.Err() != nil {
			return
		}
		if _, err := EvaluateQueryRule(ctx, d, r, now); err != nil && d.Log != nil {
			d.Log.Warn("evaluate query rule", "rule", r.ID, "error", err)
		}
	}
}

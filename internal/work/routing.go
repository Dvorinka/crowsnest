package work

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"strings"
	"time"

	"github.com/Dvorinka/crowsnest/internal/jobs"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type notificationTarget struct {
	MonitorID    string
	DomainID     string
	Tags         []string
	IsMetricRule bool
	MetricLabels map[string]string
}

func domainNotificationTarget(domain store.Domain) notificationTarget {
	return notificationTarget{DomainID: domain.ID, Tags: domain.Tags}
}

func (d Deps) monitorNotificationTarget(ctx context.Context, m store.Monitor) (notificationTarget, error) {
	target := notificationTarget{MonitorID: m.ID}
	if m.DomainID == nil {
		return target, nil
	}
	target.DomainID = *m.DomainID
	domain, err := d.Store.DomainByID(ctx, *m.DomainID)
	if err != nil {
		return target, err
	}
	target.Tags = domain.Tags
	return target, nil
}

func notificationRuleMatches(rule store.NotificationRule, event string, target notificationTarget) bool {
	if !rule.Enabled || rule.Event != event {
		return false
	}
	switch rule.MatchType {
	case "all":
		return true
	case "tag":
		for _, tag := range target.Tags {
			if tag == rule.MatchValue {
				return true
			}
		}
	case "domain":
		return target.DomainID != "" && target.DomainID == rule.MatchValue
	case "monitor":
		return target.MonitorID != "" && target.MonitorID == rule.MatchValue
	case "metric":
		if !target.IsMetricRule {
			return false
		}
		want := map[string]string{}
		if strings.TrimSpace(rule.MatchValue) != "" {
			if err := json.Unmarshal([]byte(rule.MatchValue), &want); err != nil {
				return false
			}
		}
		for k, v := range want {
			if target.MetricLabels[k] != v {
				return false
			}
		}
		return true
	}
	return false
}

func escalationRuleMatches(rule store.NotificationRule, target notificationTarget) bool {
	if !rule.Enabled || rule.EscalationMinutes <= 0 {
		return false
	}
	switch rule.MatchType {
	case "all":
		return true
	case "tag":
		for _, tag := range target.Tags {
			if tag == rule.MatchValue {
				return true
			}
		}
	case "domain":
		return target.DomainID != "" && target.DomainID == rule.MatchValue
	case "monitor":
		return target.MonitorID != "" && target.MonitorID == rule.MatchValue
	}
	return false
}

func (d Deps) enqueueNotifyDrain(ctx context.Context) error {
	if d.Queue == nil {
		return nil
	}
	// Legacy callers without a workspace keep ws_default; API and worker paths set the workspace in ctx.
	workspaceID := store.DefaultWorkspaceID
	if resolved, ok := store.WorkspaceFromContext(ctx); ok {
		workspaceID = resolved
	}
	return d.Queue.EnqueueForWorkspace(ctx, workspaceID, "notify.drain", map[string]any{
		"workspace_id": workspaceID,
	}, time.Now(), 3)
}

// queueImportedKumaNotifications uses the imported monitor/channel allowlist
// only after the corresponding SQLite notification import completed. It never
// delivers directly; it writes the same outbox rows as the existing router.
func (d Deps) queueImportedKumaNotifications(ctx context.Context, event, subject, body string, payload json.RawMessage, target notificationTarget) (bool, error) {
	if target.MonitorID == "" {
		return false, nil
	}
	monitor, err := d.Store.MonitorByID(ctx, target.MonitorID)
	if err != nil || monitor.Source != "uptime-kuma" {
		return false, nil
	}
	imported, err := d.Store.NotificationRoutingImported(ctx, "uptime-kuma")
	if err != nil || !imported {
		return false, err
	}
	links, err := d.Store.MonitorNotificationLinksForMonitor(ctx, monitor.ID)
	if err != nil {
		return true, err
	}
	queued := false
	for _, link := range links {
		channel, err := d.Store.NotificationChannelByID(ctx, link.ChannelID)
		if err != nil {
			return true, err
		}
		if !channel.Enabled || !channelSubscribed(channel.Events, event) {
			continue
		}
		if err := d.Store.QueueNotification(ctx, channel.ID, subject, body, payload); err != nil {
			return true, err
		}
		queued = true
	}
	if queued && d.Queue != nil {
		if err := d.enqueueNotifyDrain(ctx); err != nil {
			return true, err
		}
	}
	return true, nil
}

func silenceMatches(s store.AlertSilence, event string, target notificationTarget) bool {
	if len(s.Matchers) == 0 {
		return true
	}
	for k, v := range s.Matchers {
		switch strings.ToLower(strings.TrimSpace(k)) {
		case "event":
			if event != v {
				return false
			}
		case "monitor", "monitor_id", "monitorid":
			if target.MonitorID == "" || target.MonitorID != v {
				return false
			}
		case "domain", "domain_id", "domainid":
			if target.DomainID == "" || target.DomainID != v {
				return false
			}
		case "tag":
			matched := false
			for _, t := range target.Tags {
				if t == v {
					matched = true
					break
				}
			}
			if !matched {
				return false
			}
		default:
			if target.MetricLabels[k] != v {
				return false
			}
		}
	}
	return true
}

func (d Deps) silenced(ctx context.Context, event string, target notificationTarget, at time.Time) bool {
	if d.Store == nil {
		return false
	}
	silences, err := d.Store.ActiveAlertSilences(ctx, at)
	if err != nil {
		return false
	}
	for _, s := range silences {
		if silenceMatches(s, event, target) {
			return true
		}
	}
	return false
}

func (d Deps) queueEventNotifications(ctx context.Context, event, subject, body string, payload json.RawMessage, target notificationTarget) error {
	// Active silences suppress delivery independently of monitor/incident state.
	if d.silenced(ctx, event, target, time.Now().UTC()) {
		return nil
	}
	// Dependency suppression: a down parent host hides redundant service/monitor alerts.
	if event == "down" && target.MonitorID != "" && d.Store != nil {
		if down, err := d.Store.MonitorHostDown(ctx, target.MonitorID); err == nil && down {
			return nil
		}
	}
	handled, err := d.queueImportedKumaNotifications(ctx, event, subject, body, payload, target)
	if err != nil {
		return err
	}
	if handled {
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
	matched := false
	routed := map[string]bool{}
	for _, rule := range rules {
		if !notificationRuleMatches(rule, event, target) {
			continue
		}
		matched = true
		routed[rule.ChannelID] = true
	}
	queued := false
	for _, ch := range channels {
		if !ch.Enabled || !channelSubscribed(ch.Events, event) {
			continue
		}
		if matched && !routed[ch.ID] {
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

func (d Deps) queueEscalationNotification(ctx context.Context, target notificationTarget, subject, body string, payload json.RawMessage) error {
	channels, err := d.Store.ListNotificationChannels(ctx)
	if err != nil {
		return err
	}
	rules, err := d.Store.ListNotificationRules(ctx)
	if err != nil {
		return err
	}
	routed := map[string]bool{}
	for _, rule := range rules {
		if !escalationRuleMatches(rule, target) {
			continue
		}
		routed[rule.ChannelID] = true
	}
	queued := false
	for _, ch := range channels {
		if !ch.Enabled {
			continue
		}
		if !routed[ch.ID] {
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

// escalationCheck opens any open incidents whose escalation_minutes have
// elapsed without being escalated, marks them escalated, and queues an
// escalation notification to the matching rule channels. It then advances the
// runtime escalation_policies stepper for every open unacknowledged incident.
func (d Deps) escalationCheck(ctx context.Context, j jobs.Job) error {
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
	d, ctx, err := d.forWorkspace(ctx, workspaceID)
	if err != nil {
		return err
	}
	if err := d.legacyEscalationCheck(ctx); err != nil {
		return err
	}
	return d.runEscalationPolicies(ctx)
}

func (d Deps) legacyEscalationCheck(ctx context.Context) error {
	candidates, err := d.Store.OpenIncidentsNeedingEscalation(ctx)
	if err != nil {
		return err
	}
	now := time.Now()
	for _, c := range candidates {
		candidateDeps, candidateCtx, err := d.forJobProject(ctx, c.ProjectID, "")
		if err != nil {
			return err
		}
		rules, err := candidateDeps.Store.ListNotificationRules(candidateCtx)
		if err != nil {
			return err
		}
		target := notificationTarget{MonitorID: c.MonitorID, DomainID: c.DomainID, Tags: c.Tags}
		if candidateDeps.silenced(candidateCtx, "down", target, now) {
			continue
		}
		var escalatedRules []store.NotificationRule
		for _, rule := range rules {
			if !escalationRuleMatches(rule, target) {
				continue
			}
			if now.Sub(c.StartedAt) >= time.Duration(rule.EscalationMinutes)*time.Minute {
				escalatedRules = append(escalatedRules, rule)
			}
		}
		if len(escalatedRules) == 0 {
			continue
		}
		if err := candidateDeps.Store.MarkIncidentEscalated(candidateCtx, c.ID); err != nil {
			return err
		}
		payloadMap := map[string]any{"monitorId": c.MonitorID, "incidentId": c.ID, "title": c.Title, "escalated": true}
		body := "Incident " + c.ID + " (" + c.Title + ") has been open for more than the configured escalation window and has not been resolved."
		if d.PublicURL != "" && candidateDeps.Store != nil {
			if tok, err := candidateDeps.Store.CreateAckToken(candidateCtx, c.ID, "", 24*time.Hour); err == nil && tok != "" {
				ackURL := strings.TrimRight(d.PublicURL, "/") + "/ack/" + tok
				payloadMap["ackUrl"] = ackURL
				body += "\n\nAcknowledge: " + ackURL
			}
		}
		payload, _ := json.Marshal(payloadMap)
		if err := candidateDeps.queueEscalationNotification(candidateCtx, target, "Escalated: "+c.Title, body, payload); err != nil {
			return err
		}
	}
	return nil
}

type resolvedOnCallSchedule struct {
	recipient string
	ok        bool
}

func resolveOnCallRecipient(ctx context.Context, st *store.Store, scheduleID string, at time.Time, cache map[string]resolvedOnCallSchedule) (string, bool, error) {
	if cached, ok := cache[scheduleID]; ok {
		return cached.recipient, cached.ok, nil
	}
	res, err := st.ResolveOnCallSchedule(ctx, scheduleID, at)
	if errors.Is(err, store.ErrNotFound) {
		cache[scheduleID] = resolvedOnCallSchedule{}
		return "", false, nil
	}
	if err != nil {
		return "", false, err
	}
	recipient := ""
	if res.Primary != nil {
		recipient = strings.TrimSpace(res.Primary.UserEmail)
	}
	ok := recipient != ""
	cache[scheduleID] = resolvedOnCallSchedule{recipient: recipient, ok: ok}
	return recipient, ok, nil
}

func selectEmailChannel(channels []store.NotificationChannel, recipient string) (store.NotificationChannel, bool) {
	var fallback store.NotificationChannel
	hasFallback := false
	for _, ch := range channels {
		if !ch.Enabled || ch.Kind != "email" {
			continue
		}
		if strings.EqualFold(strings.TrimSpace(ch.Target), strings.TrimSpace(recipient)) {
			return ch, true
		}
		if !hasFallback {
			fallback = ch
			hasFallback = true
		}
	}
	return fallback, hasFallback
}

func (d Deps) queueEscalationStepNotification(ctx context.Context, channel store.NotificationChannel, subject, body string, payload json.RawMessage) error {
	if !channel.Enabled {
		return nil
	}
	if err := d.Store.QueueNotification(ctx, channel.ID, subject, body, payload); err != nil {
		return err
	}
	if d.Queue != nil {
		return d.enqueueNotifyDrain(ctx)
	}
	return nil
}

// runEscalationPolicies fires due escalation_policies steps at
// incident.started_at + cumulative delay_minutes for repeatCount rounds,
// resolving schedule steps live and recording every fired step uniquely.
func (d Deps) runEscalationPolicies(ctx context.Context) error {
	incidents, err := d.Store.OpenUnacknowledgedIncidents(ctx)
	if err != nil {
		return err
	}
	if len(incidents) == 0 {
		return nil
	}
	channels, err := d.Store.ListNotificationChannels(ctx)
	if err != nil {
		return err
	}
	channelByID := make(map[string]store.NotificationChannel, len(channels))
	for _, ch := range channels {
		channelByID[ch.ID] = ch
	}
	type scopedProject struct {
		deps Deps
		ctx  context.Context
	}
	projectCache := map[string]scopedProject{}
	policyCache := map[string]store.EscalationPolicy{}
	missingPolicy := map[string]bool{}
	scheduleCache := map[string]resolvedOnCallSchedule{}
	now := time.Now()
	for _, inc := range incidents {
		scoped, ok := projectCache[inc.ProjectID]
		if !ok {
			sp, sctx, err := d.forJobProject(ctx, inc.ProjectID, "")
			if errors.Is(err, store.ErrNotFound) {
				continue
			}
			if err != nil {
				return err
			}
			scoped = scopedProject{deps: sp, ctx: sctx}
			projectCache[inc.ProjectID] = scoped
		}
		policy, ok := policyCache[inc.ProjectID]
		if !ok {
			if missingPolicy[inc.ProjectID] {
				continue
			}
			p, err := scoped.deps.Store.FirstEscalationPolicy(scoped.ctx)
			if errors.Is(err, store.ErrNotFound) {
				missingPolicy[inc.ProjectID] = true
				continue
			}
			if err != nil {
				return err
			}
			policy = p
			policyCache[inc.ProjectID] = p
		}
		if len(policy.Steps) == 0 {
			continue
		}
		firedKeys, err := scoped.deps.Store.IncidentEscalationSteps(scoped.ctx, inc.ID)
		if err != nil {
			return err
		}
		rounds := policy.RepeatCount
		if rounds <= 0 {
			rounds = 1
		}
		roundSpan := 0
		for _, step := range policy.Steps {
			roundSpan += step.DelayMinutes
		}
		for repeat := 0; repeat < rounds; repeat++ {
			offset := 0
			for _, step := range policy.Steps {
				offset += step.DelayMinutes
				key := store.FiredEscalationStep{PolicyID: policy.ID, StepOrder: step.StepOrder, RepeatIndex: repeat}
				if firedKeys[key] {
					continue
				}
				due := inc.StartedAt.Add(time.Duration(repeat*roundSpan+offset) * time.Minute)
				if due.After(now) {
					break
				}
				var recipient string
				var channel store.NotificationChannel
				switch step.TargetType {
				case "channel":
					ch, found := channelByID[step.TargetID]
					if !found || !ch.Enabled {
						continue
					}
					channel = ch
					recipient = strings.TrimSpace(ch.Target)
					if recipient == "" {
						recipient = ch.ID
					}
				case "email":
					recipient = strings.TrimSpace(step.TargetID)
					if recipient == "" {
						continue
					}
					ch, found := selectEmailChannel(channels, recipient)
					if !found {
						continue
					}
					channel = ch
				case "schedule":
					schedRecipient, found, err := resolveOnCallRecipient(scoped.ctx, scoped.deps.Store, step.TargetID, now, scheduleCache)
					if err != nil {
						return err
					}
					if !found {
						continue
					}
					recipient = schedRecipient
					ch, found := selectEmailChannel(channels, recipient)
					if !found {
						continue
					}
					channel = ch
				default:
					continue
				}
				rawToken, err := scoped.deps.Store.CreateAckToken(scoped.ctx, inc.ID, recipient, 24*time.Hour)
				if errors.Is(err, store.ErrNotFound) {
					continue
				}
				if err != nil {
					return err
				}
				claimed, err := scoped.deps.Store.ClaimIncidentEscalation(scoped.ctx, store.IncidentEscalationClaim{
					IncidentID:  inc.ID,
					PolicyID:    policy.ID,
					StepID:      step.ID,
					StepOrder:   step.StepOrder,
					RepeatIndex: repeat,
					Recipient:   recipient,
					RawToken:    rawToken,
				})
				if err != nil {
					_ = scoped.deps.Store.DeleteUnusedAckToken(scoped.ctx, rawToken)
					if errors.Is(err, store.ErrNotFound) {
						continue
					}
					return err
				}
				if !claimed {
					_ = scoped.deps.Store.DeleteUnusedAckToken(scoped.ctx, rawToken)
					continue
				}
				firedKeys[key] = true
				ackURL := strings.TrimRight(d.PublicURL, "/") + "/ack/" + rawToken
				payloadMap := map[string]any{
					"monitorId":   inc.MonitorID,
					"incidentId":  inc.ID,
					"title":       inc.Title,
					"ackUrl":      ackURL,
					"stepOrder":   step.StepOrder,
					"repeatIndex": repeat,
					"recipient":   recipient,
				}
				payload, err := json.Marshal(payloadMap)
				if err != nil {
					return err
				}
				subject := "Escalated: " + inc.Title
				body := fmt.Sprintf("Incident %s (%s) escalated to %s.", inc.ID, inc.Title, recipient)
				body += "\n\nAcknowledge: " + ackURL
				if err := scoped.deps.queueEscalationStepNotification(scoped.ctx, channel, subject, body, payload); err != nil {
					return err
				}
			}
		}
	}
	return nil
}

func channelSubscribed(events []string, event string) bool {
	for _, e := range events {
		if e == event || e == "all" {
			return true
		}
	}
	return false
}

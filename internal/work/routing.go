package work

import (
	"context"
	"encoding/json"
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
// escalation notification to the matching rule channels.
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

func channelSubscribed(events []string, event string) bool {
	for _, e := range events {
		if e == event || e == "all" {
			return true
		}
	}
	return false
}

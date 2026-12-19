package work

import (
	"context"
	"encoding/json"
	"time"

	"github.com/Dvorinka/crowsnest/internal/store"
)

type notificationTarget struct {
	MonitorID string
	DomainID  string
	Tags      []string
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
	}
	return false
}

func (d Deps) queueEventNotifications(ctx context.Context, event, subject, body string, payload json.RawMessage, target notificationTarget) error {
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
		return d.Queue.Enqueue(ctx, "notify.drain", map[string]any{}, time.Now(), 3)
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

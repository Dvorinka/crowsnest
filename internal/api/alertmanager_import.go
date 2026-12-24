package api

import (
	"context"
	"encoding/json"
	"fmt"
	"sort"
	"strings"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
)

// AlertmanagerImportResult reports what an Alertmanager import created,
// found already present, or failed to write.
type AlertmanagerImportResult struct {
	ReceiversCreated  int      `json:"receiversCreated"`
	ReceiversExisting int      `json:"receiversExisting"`
	RulesCreated      int      `json:"rulesCreated"`
	RulesExisting     int      `json:"rulesExisting"`
	Failed            int      `json:"failed"`
	Failures          []string `json:"failures"`
	Warnings          []string `json:"warnings"`
}

func alertmanagerChannelKey(name, kind, target string) string {
	return name + "\x00" + kind + "\x00" + target
}

func alertmanagerMatchValue(match map[string]string) string {
	if len(match) == 0 {
		return "{}"
	}
	raw, err := json.Marshal(match)
	if err != nil {
		return "{}"
	}
	return string(raw)
}

func alertmanagerRuleSignature(event, matchType, matchValue, channelID string) string {
	return strings.Join([]string{event, matchType, matchValue, channelID}, "\x00")
}

func alertmanagerRuleName(receiver string, match map[string]string) string {
	name := "Imported Alertmanager: " + receiver
	if len(match) == 0 {
		return name
	}
	keys := make([]string, 0, len(match))
	for k := range match {
		keys = append(keys, k)
	}
	sort.Strings(keys)
	parts := make([]string, 0, len(keys))
	for _, k := range keys {
		parts = append(parts, k+"="+match[k])
	}
	return name + " (" + strings.Join(parts, ", ") + ")"
}

// ImportAlertmanagerYAML creates workspace notification channels for supported
// Alertmanager receivers and metric-only routing rules for its routes. The
// import is repeatable: matching existing channels and rules are counted as
// existing and left untouched. dryRun computes the same counts without writes.
func ImportAlertmanagerYAML(ctx context.Context, st *store.Store, raw []byte, dryRun bool) (AlertmanagerImportResult, error) {
	recs, routes, warns, err := metrics.ParseAlertmanagerYAML(raw)
	result := AlertmanagerImportResult{Failures: []string{}, Warnings: warns}
	if err != nil {
		return result, err
	}

	existingChannels, err := st.ListNotificationChannels(ctx)
	if err != nil {
		return result, err
	}
	byKey := make(map[string]store.NotificationChannel, len(existingChannels))
	for _, ch := range existingChannels {
		byKey[alertmanagerChannelKey(ch.Name, ch.Kind, ch.Target)] = ch
	}
	receiverChannels := map[string][]string{}
	seenReceiver := map[string]bool{}
	receiverFailed := map[string]bool{}
	for _, rec := range recs {
		key := alertmanagerChannelKey(rec.Name, rec.Kind, rec.Target)
		if seenReceiver[key] {
			continue
		}
		seenReceiver[key] = true
		if ch, ok := byKey[key]; ok {
			result.ReceiversExisting++
			receiverChannels[rec.Name] = append(receiverChannels[rec.Name], ch.ID)
			continue
		}
		if dryRun {
			result.ReceiversCreated++
			receiverChannels[rec.Name] = append(receiverChannels[rec.Name], "")
			continue
		}
		rawConfig := []byte("{}")
		if len(rec.Config) > 0 {
			if b, err := json.Marshal(rec.Config); err == nil {
				rawConfig = b
			}
		}
		ch, err := st.CreateNotificationChannel(ctx, store.NotificationChannel{
			Name: rec.Name, Kind: rec.Kind, Target: rec.Target,
			Events: []string{"metric"}, Enabled: true, Config: rawConfig,
		})
		if err != nil {
			result.Failed++
			receiverFailed[rec.Name] = true
			result.Failures = append(result.Failures, fmt.Sprintf("receiver %q: %v", rec.Name, err))
			continue
		}
		result.ReceiversCreated++
		byKey[key] = ch
		receiverChannels[rec.Name] = append(receiverChannels[rec.Name], ch.ID)
	}

	existingRules, err := st.ListNotificationRules(ctx)
	if err != nil {
		return result, err
	}
	ruleSigs := map[string]bool{}
	for _, r := range existingRules {
		ruleSigs[alertmanagerRuleSignature(r.Event, r.MatchType, r.MatchValue, r.ChannelID)] = true
	}
	seenPlannedRule := map[string]bool{}
	for _, rt := range routes {
		chIDs := receiverChannels[rt.Receiver]
		if len(chIDs) == 0 {
			if receiverFailed[rt.Receiver] {
				continue
			}
			result.Failed++
			result.Failures = append(result.Failures, fmt.Sprintf("route receiver %q has no supported receiver destination", rt.Receiver))
			continue
		}
		matchValue := alertmanagerMatchValue(rt.Match)
		name := alertmanagerRuleName(rt.Receiver, rt.Match)
		for _, chID := range chIDs {
			sig := alertmanagerRuleSignature("down", "metric", matchValue, chID)
			if chID != "" && ruleSigs[sig] {
				result.RulesExisting++
				continue
			}
			if dryRun {
				if chID != "" {
					if seenPlannedRule[sig] {
						result.RulesExisting++
						continue
					}
					seenPlannedRule[sig] = true
				}
				result.RulesCreated++
				continue
			}
			if seenPlannedRule[sig] {
				result.RulesExisting++
				continue
			}
			if _, err := st.CreateNotificationRule(ctx, store.NotificationRule{
				Name: name, Event: "down", MatchType: "metric", MatchValue: matchValue, ChannelID: chID, Enabled: true,
			}); err != nil {
				result.Failed++
				result.Failures = append(result.Failures, fmt.Sprintf("rule %q: %v", name, err))
				continue
			}
			seenPlannedRule[sig] = true
			ruleSigs[sig] = true
			result.RulesCreated++
		}
	}
	return result, nil
}

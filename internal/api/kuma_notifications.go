package api

// Uptime Kuma notification import support. Kuma notification definitions are
// translated to crowsnest channel kinds and targets, matched by source ID or
// name, and linked to imported monitors. Secrets already stored on a channel
// are retained when a later import omits the corresponding field.

import (
	"context"
	"encoding/base64"
	"encoding/json"
	"fmt"
	"net/url"
	"slices"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

type kumaNotificationPlan struct {
	Name       string
	Kind       string
	Target     string
	Config     map[string]any
	Enabled    bool
	SkipReason string
}

func importKumaNotifications(ctx context.Context, st *store.Store, objects *kumaSQLiteObjects, result *KumaImportResult, dryRun bool) error {
	if !objects.NotificationsPresent {
		if objects.MonitorNotificationsPresent {
			result.Warnings = append(result.Warnings, "Kuma monitor_notification table exists without notification settings; associations were not changed")
		}
		return nil
	}
	monitorIDs, activeMonitors, err := kumaMonitorImportIDs(ctx, st, objects.Monitors, result, dryRun)
	if err != nil {
		return err
	}

	existingChannels, err := st.ListNotificationChannels(ctx)
	if err != nil {
		return err
	}
	channelsBySource := map[string]store.NotificationChannel{}
	channelsByName := map[string]store.NotificationChannel{}
	for _, channel := range existingChannels {
		if channel.Source != "" && channel.SourceID != "" {
			channelsBySource[kumaSourceKey(channel.Source, channel.SourceID)] = channel
		}
		channelsByName[strings.ToLower(channel.Name)] = channel
	}

	channelIDs := map[string]string{}
	channelsComplete := true
	channelSkipStart := len(result.Skipped)
	for _, raw := range objects.Notifications {
		sourceID := kumaIDString(raw["id"])
		label := "notification"
		if sourceID != "" {
			label = "notification:" + sourceID
		}
		plan, warnings := mapKumaNotification(raw, label)
		result.Warnings = append(result.Warnings, warnings...)
		if sourceID == "" {
			plan.SkipReason = "notification requires an id"
		}
		if plan.SkipReason != "" {
			channelsComplete = false
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: label, Reason: plan.SkipReason})
			result.Warnings = append(result.Warnings, "Kuma "+label+" skipped: "+plan.SkipReason)
			continue
		}
		desired := store.NotificationChannel{
			Source: kumaImportSource, SourceID: sourceID,
			Name: plan.Name, Kind: plan.Kind, Target: plan.Target,
			Events: []string{"down", "test"}, Enabled: plan.Enabled,
		}
		desired.Config, _ = json.Marshal(plan.Config)
		current, found := channelsBySource[kumaSourceKey(kumaImportSource, sourceID)]
		action := "created"
		if found {
			desired.ID = current.ID
			desired = mergeKumaChannelSecrets(current, desired)
			if kumaNotificationChannelEqual(current, desired) {
				channelIDs[sourceID] = current.ID
				continue
			}
			action = "updated"
		} else if candidate, exists := channelsByName[strings.ToLower(plan.Name)]; exists {
			if candidate.SourceID != "" || (candidate.Source != "" && candidate.Source != kumaImportSource) {
				channelsComplete = false
				result.Skipped = append(result.Skipped, KumaImportSkipped{Name: label, Reason: "a channel with this name already exists"})
				continue
			}
			desired.ID = candidate.ID
			desired = mergeKumaChannelSecrets(candidate, desired)
			action = "adopted"
		}
		if dryRun {
			if desired.ID == "" {
				desired.ID = "dry-run:channel:" + sourceID
			}
			channelIDs[sourceID] = desired.ID
			channelsBySource[kumaSourceKey(kumaImportSource, sourceID)] = desired
			channelsByName[strings.ToLower(desired.Name)] = desired
			result.NotificationChannels++
			continue
		}
		var saved store.NotificationChannel
		if action == "created" {
			saved, err = st.CreateNotificationChannel(ctx, desired)
		} else {
			err = st.UpdateNotificationChannel(ctx, desired)
			if err == nil {
				saved, err = st.NotificationChannelByID(ctx, desired.ID)
			}
		}
		if err != nil {
			return fmt.Errorf("import Kuma notification %s: %w", label, err)
		}
		channelIDs[sourceID] = saved.ID
		channelsBySource[kumaSourceKey(kumaImportSource, sourceID)] = saved
		channelsByName[strings.ToLower(saved.Name)] = saved
		result.NotificationChannels++
	}
	if len(result.Skipped) != channelSkipStart {
		channelsComplete = false
	}

	if !objects.MonitorNotificationsPresent {
		result.Warnings = append(result.Warnings, "Kuma monitor_notification table is missing; associations were not changed")
		return nil
	}
	existingLinks, err := st.ListMonitorNotificationLinks(ctx)
	if err != nil {
		return err
	}
	linksBySource := map[string]store.MonitorNotificationLink{}
	linksByKey := map[string]store.MonitorNotificationLink{}
	for _, link := range existingLinks {
		if link.Source != "" && link.SourceID != "" {
			linksBySource[kumaSourceKey(link.Source, link.SourceID)] = link
		}
		linksByKey[kumaMonitorNotificationLinkKey(link.MonitorID, link.ChannelID)] = link
	}

	matched := map[int64]bool{}
	linksComplete := true
	linkSkipStart := len(result.Skipped)
	for _, raw := range objects.MonitorNotifications {
		monitorSourceID := kumaIDString(raw["monitor_id"])
		notificationSourceID := kumaIDString(raw["notification_id"])
		monitorID := monitorIDs["source:"+monitorSourceID]
		channelID := channelIDs[notificationSourceID]
		label := "monitor_notification:" + kumaIDString(raw["id"])
		if monitorID == "" || channelID == "" {
			linksComplete = false
			result.Skipped = append(result.Skipped, KumaImportSkipped{Name: label, Reason: "monitor or notification was not imported"})
			result.Warnings = append(result.Warnings, "Kuma "+label+" skipped: monitor or notification was not imported")
			continue
		}
		desired := store.MonitorNotificationLink{
			MonitorID: monitorID, ChannelID: channelID,
			Source: kumaImportSource, SourceID: kumaIDString(raw["id"]),
		}
		key := kumaMonitorNotificationLinkKey(monitorID, channelID)
		current, found := linksByKey[key]
		if sourceID := desired.SourceID; sourceID != "" {
			if candidate, ok := linksBySource[kumaSourceKey(kumaImportSource, sourceID)]; ok {
				if other, occupied := linksByKey[key]; occupied && other.ID != candidate.ID {
					linksComplete = false
					result.Skipped = append(result.Skipped, KumaImportSkipped{Name: label, Reason: "association conflicts with an existing row"})
					continue
				}
				current, found = candidate, true
			}
		}
		action := "created"
		if found {
			desired.ID = current.ID
			matched[current.ID] = true
			if kumaMonitorNotificationLinkEqual(current, desired) {
				continue
			}
			action = "updated"
		}
		saved := desired
		if !dryRun {
			if action == "created" {
				saved, err = st.UpsertMonitorNotificationLink(ctx, desired)
			} else {
				saved, err = st.UpdateMonitorNotificationLink(ctx, desired)
			}
			if err != nil {
				return fmt.Errorf("import Kuma monitor notification association %s: %w", label, err)
			}
			matched[saved.ID] = true
		}
		linksByKey[key] = saved
		if saved.SourceID != "" {
			linksBySource[kumaSourceKey(saved.Source, saved.SourceID)] = saved
		}
		result.NotificationAssociations++
	}
	if len(result.Skipped) != linkSkipStart {
		linksComplete = false
	}

	if dryRun {
		return nil
	}
	if channelsComplete && linksComplete {
		links, err := st.ListMonitorNotificationLinks(ctx)
		if err != nil {
			return err
		}
		for _, link := range links {
			if !activeMonitors[link.MonitorID] || matched[link.ID] || (link.Source != "" && link.Source != kumaImportSource) {
				continue
			}
			if err := st.DeleteMonitorNotificationLink(ctx, link.ID); err != nil {
				return err
			}
			result.NotificationAssociationsRemoved++
		}
		if len(activeMonitors) > 0 {
			if err := st.MarkNotificationRoutingImported(ctx, kumaImportSource); err != nil {
				return err
			}
		}
	}
	return nil
}

func kumaMonitorNotificationLinkKey(monitorID, channelID string) string {
	return monitorID + "\x00" + channelID
}

func kumaMonitorNotificationLinkEqual(a, b store.MonitorNotificationLink) bool {
	return a.MonitorID == b.MonitorID && a.ChannelID == b.ChannelID && a.Source == b.Source && a.SourceID == b.SourceID
}

func kumaNotificationChannelEqual(a, b store.NotificationChannel) bool {
	return a.Source == b.Source && a.SourceID == b.SourceID &&
		a.Name == b.Name && a.Kind == b.Kind && a.Target == b.Target &&
		a.Enabled == b.Enabled && slices.Equal(a.Events, b.Events) &&
		kumaJSONEqual(a.Config, b.Config)
}

func mergeKumaChannelSecrets(existing, desired store.NotificationChannel) store.NotificationChannel {
	if existing.Kind != desired.Kind {
		return desired
	}
	var oldConfig, newConfig map[string]any
	if json.Unmarshal(existing.Config, &oldConfig) != nil || json.Unmarshal(desired.Config, &newConfig) != nil {
		return desired
	}
	if oldConfig == nil || newConfig == nil || oldConfig["provider"] != newConfig["provider"] {
		return desired
	}
	for _, key := range []string{"accessToken", "token", "secret", "password", "headers", "Authorization", "user"} {
		if _, supplied := newConfig[key]; supplied {
			continue
		}
		if value, ok := oldConfig[key]; ok {
			newConfig[key] = value
		}
	}
	desired.Config, _ = json.Marshal(newConfig)
	return desired
}

type kumaChannelMapping struct {
	kind     string
	target   string
	config   map[string]any
	accepted map[string]bool
	notes    []string
	reject   string
}

func commonKumaNotificationFields() map[string]bool {
	return map[string]bool{
		"name": true, "type": true, "isDefault": true, "active": true, "applyExisting": true,
	}
}

func mapKumaNotification(raw map[string]any, label string) (kumaNotificationPlan, []string) {
	plan := kumaNotificationPlan{Enabled: true}
	warnings := []string{}
	configText := kumaString(raw, "config")
	var config map[string]any
	if configText == "" || json.Unmarshal([]byte(configText), &config) != nil || config == nil {
		plan.SkipReason = "invalid or missing config JSON"
		return plan, append(warnings, "Kuma "+label+" has invalid or missing config JSON")
	}
	plan.SkipReason = ""
	provider := strings.ToLower(kumaString(config, "type"))
	if provider == "" {
		provider = strings.ToLower(kumaString(raw, "type"))
	}
	if provider == "" {
		plan.SkipReason = "notification type is missing"
		return plan, warnings
	}
	name := kumaString(raw, "name")
	if name == "" {
		name = kumaString(config, "name")
	}
	if name == "" {
		name = label
	}
	if utf8.RuneCountInString(name) > 120 {
		plan.SkipReason = "notification name exceeds 120 characters"
		return plan, warnings
	}
	plan.Name = name
	if raw["active"] != nil {
		plan.Enabled = kumaBool(raw, "active")
	} else if config["active"] != nil {
		plan.Enabled = kumaBool(config, "active")
	}
	if kumaBool(config, "isDefault") || kumaBool(raw, "is_default") {
		warnings = append(warnings, "Kuma "+label+" default notification selection is not imported")
	}
	if kumaBool(config, "applyExisting") {
		warnings = append(warnings, "Kuma "+label+" applyExisting is a one-time action and was not imported")
	}
	if userID := kumaIDString(raw["user_id"]); userID != "" && userID != "0" {
		warnings = append(warnings, "Kuma "+label+" user_id is not imported because crowsnest uses one organisation")
	}

	mapping := mapKumaProvider(provider, config, label)
	warnings = append(warnings, mapping.notes...)
	plan.Kind = mapping.kind
	plan.Target = mapping.target
	plan.Config = mapping.config
	if mapping.reject != "" {
		plan.SkipReason = mapping.reject
		return plan, warnings
	}
	if plan.Target == "" {
		plan.SkipReason = "mapped notification target is missing"
		return plan, warnings
	}
	if !validate.ChannelTarget(plan.Kind, plan.Target) {
		plan.SkipReason = "mapped notification target is invalid"
		return plan, warnings
	}
	rawConfig, _ := json.Marshal(plan.Config)
	if err := notify.ValidateChannelConfig(plan.Kind, rawConfig); err != nil {
		plan.SkipReason = "mapped notification configuration is incomplete"
		return plan, warnings
	}
	allowed := commonKumaNotificationFields()
	for key := range mapping.accepted {
		allowed[key] = true
	}
	keys := make([]string, 0, len(config))
	for key := range config {
		keys = append(keys, key)
	}
	sort.Strings(keys)
	for _, key := range keys {
		if allowed[key] || !kumaConfigValuePresent(config[key]) {
			continue
		}
		warnings = append(warnings, "Kuma "+label+" field "+key+" is not imported")
	}
	return plan, warnings
}

func mapKumaProvider(provider string, config map[string]any, label string) kumaChannelMapping {
	switch provider {
	case "matrix":
		return kumaChannelMapping{
			kind: "matrix", target: kumaString(config, "homeserverUrl"),
			config: map[string]any{
				"roomId":      kumaString(config, "internalRoomId"),
				"accessToken": kumaString(config, "accessToken"),
			},
			accepted: map[string]bool{"homeserverUrl": true, "internalRoomId": true, "accessToken": true},
		}
	case "webhook":
		return mapKumaWebhook(config, label)
	case "discord":
		if channelType := kumaString(config, "discordChannelType"); channelType == "postToThread" || channelType == "createNewForumPost" {
			return kumaChannelMapping{reject: "Discord thread and forum delivery are not supported"}
		}
		if kumaBool(config, "discordUseMessageTemplate") {
			return kumaChannelMapping{reject: "Discord custom message templates are not supported"}
		}
		return kumaChannelMapping{
			kind: "webhook", target: kumaString(config, "discordWebhookUrl"),
			config:   map[string]any{"provider": "discord"},
			accepted: map[string]bool{"discordWebhookUrl": true},
		}
	case "slack":
		if kumaBool(config, "slackUseTemplate") || kumaString(config, "slackTemplate") != "" {
			return kumaChannelMapping{reject: "Slack custom templates are not supported"}
		}
		return kumaChannelMapping{
			kind: "webhook", target: kumaString(config, "slackwebhookURL"),
			config:   map[string]any{"provider": "slack"},
			accepted: map[string]bool{"slackwebhookURL": true},
		}
	case "telegram":
		if kumaBool(config, "telegramUseTemplate") {
			return kumaChannelMapping{reject: "Telegram custom templates are not supported"}
		}
		server := kumaString(config, "telegramServerUrl")
		if server == "" {
			server = "https://api.telegram.org"
		}
		token := kumaString(config, "telegramBotToken")
		if token == "" {
			return kumaChannelMapping{reject: "telegramBotToken is missing"}
		}
		return kumaChannelMapping{
			kind:   "webhook",
			target: strings.TrimRight(server, "/") + "/bot" + url.PathEscape(token) + "/sendMessage",
			config: map[string]any{"provider": "telegram", "chatId": kumaString(config, "telegramChatID")},
			accepted: map[string]bool{
				"telegramServerUrl": true, "telegramBotToken": true, "telegramChatID": true,
			},
		}
	case "gotify":
		server := kumaString(config, "gotifyserverurl")
		token := kumaString(config, "gotifyapplicationToken")
		if token == "" {
			return kumaChannelMapping{reject: "gotifyapplicationToken is missing"}
		}
		return kumaChannelMapping{
			kind:   "webhook",
			target: strings.TrimRight(server, "/") + "/message?token=" + url.QueryEscape(token),
			config: map[string]any{"provider": "gotify"},
			accepted: map[string]bool{
				"gotifyserverurl": true, "gotifyapplicationToken": true,
			},
		}
	case "ntfy":
		return mapKumaNtfy(config)
	case "pushover":
		return kumaChannelMapping{
			kind: "webhook", target: "https://api.pushover.net/1/messages.json",
			config: map[string]any{
				"provider": "pushover",
				"token":    kumaString(config, "pushoverapptoken"),
				"user":     kumaString(config, "pushoveruserkey"),
			},
			accepted: map[string]bool{"pushoverapptoken": true, "pushoveruserkey": true},
		}
	case "teams":
		return kumaChannelMapping{
			kind: "webhook", target: kumaString(config, "webhookUrl"),
			config:   map[string]any{"provider": "teams"},
			accepted: map[string]bool{"webhookUrl": true},
		}
	default:
		return kumaChannelMapping{reject: "provider " + provider + " is not supported"}
	}
}

func mapKumaWebhook(config map[string]any, label string) kumaChannelMapping {
	method := strings.ToLower(kumaString(config, "httpMethod"))
	if method != "" && method != "post" {
		return kumaChannelMapping{reject: "webhook httpMethod other than post is not supported"}
	}
	contentType := kumaString(config, "webhookContentType")
	if contentType != "" && contentType != "json" {
		return kumaChannelMapping{reject: "webhook content type other than json is not supported"}
	}
	mapping := kumaChannelMapping{
		kind: "webhook", target: kumaString(config, "webhookURL"),
		config: map[string]any{"provider": ""},
		accepted: map[string]bool{
			"webhookURL": true, "httpMethod": true,
			"webhookContentType": true, "webhookAdditionalHeaders": true,
		},
	}
	if headersText := kumaString(config, "webhookAdditionalHeaders"); headersText != "" {
		var headers map[string]string
		if json.Unmarshal([]byte(headersText), &headers) != nil {
			mapping.reject = "webhookAdditionalHeaders is not a JSON string map"
			return mapping
		}
		mapping.config["headers"] = headers
	}
	mapping.notes = []string{"Kuma " + label + " uses the crowsnest signed webhook envelope rather than the Kuma payload"}
	return mapping
}

func mapKumaNtfy(config map[string]any) kumaChannelMapping {
	server := kumaString(config, "ntfyserverurl")
	topic := kumaString(config, "ntfytopic")
	if topic == "" {
		return kumaChannelMapping{reject: "ntfytopic is missing"}
	}
	mapping := kumaChannelMapping{
		kind:   "webhook",
		target: strings.TrimRight(server, "/") + "/" + url.PathEscape(topic),
		config: map[string]any{"provider": "ntfy"},
		accepted: map[string]bool{
			"ntfyserverurl": true, "ntfytopic": true, "ntfyAuthenticationMethod": true,
		},
	}
	switch kumaString(config, "ntfyAuthenticationMethod") {
	case "", "none":
	case "usernamePassword":
		username := kumaString(config, "ntfyusername")
		password := kumaString(config, "ntfypassword")
		if username == "" || password == "" {
			mapping.reject = "ntfy usernamePassword requires both fields"
			return mapping
		}
		credentials := base64.StdEncoding.EncodeToString([]byte(username + ":" + password))
		mapping.config["headers"] = map[string]string{"Authorization": "Basic " + credentials}
		mapping.accepted["ntfyusername"] = true
		mapping.accepted["ntfypassword"] = true
	case "accessToken":
		token := kumaString(config, "ntfyaccesstoken")
		if token == "" {
			mapping.reject = "ntfy accessToken requires a token"
			return mapping
		}
		mapping.config["headers"] = map[string]string{"Authorization": "Bearer " + token}
		mapping.accepted["ntfyaccesstoken"] = true
	default:
		mapping.reject = "ntfy authentication method is not supported"
		return mapping
	}
	return mapping
}

func kumaConfigValuePresent(value any) bool {
	switch typed := value.(type) {
	case nil:
		return false
	case string:
		return strings.TrimSpace(typed) != ""
	case bool:
		return typed
	case float64:
		return typed != 0
	case int:
		return typed != 0
	case int64:
		return typed != 0
	case []any:
		return len(typed) > 0
	case map[string]any:
		return len(typed) > 0
	default:
		return true
	}
}

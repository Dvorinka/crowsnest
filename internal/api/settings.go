package api

import (
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/safenet"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

func sameQuietHoursJSON(a, b json.RawMessage) bool {
	var av, bv any
	if json.Unmarshal(a, &av) != nil || json.Unmarshal(b, &bv) != nil {
		return false
	}
	ab, errA := json.Marshal(av)
	bb, errB := json.Marshal(bv)
	return errA == nil && errB == nil && string(ab) == string(bb)
}

func settingsJSON(s store.Settings) gin.H {
	var quiet any
	_ = json.Unmarshal(s.QuietHours, &quiet)
	if quiet == nil {
		quiet = map[string]any{}
	}
	return gin.H{"orgName": s.OrgName, "publicUrl": s.PublicURL, "domainRecheckSeconds": s.DomainRecheckSeconds, "retentionDays": s.RetentionDays, "quietHours": quiet, "updatedAt": s.UpdatedAt}
}

func (h *handlers) getSettings(c *gin.Context) {
	settings, err := h.store.Settings(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load settings.")
		return
	}
	c.JSON(http.StatusOK, settingsJSON(settings))
}

type settingsInput struct {
	OrgName              string          `json:"orgName"`
	PublicURL            string          `json:"publicUrl"`
	DomainRecheckSeconds int             `json:"domainRecheckSeconds"`
	RetentionDays        int             `json:"retentionDays"`
	QuietHours           json.RawMessage `json:"quietHours"`
}

func (h *handlers) updateSettings(c *gin.Context) {
	if !requireRole(c, "owner") {
		return
	}
	var req settingsInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the complete settings object.")
		return
	}
	if strings.TrimSpace(req.OrgName) == "" || utf8.RuneCountInString(req.OrgName) > 120 {
		fail(c, http.StatusBadRequest, "invalid_org_name", "Enter an organisation name up to 120 characters.")
		return
	}
	u, err := url.Parse(strings.TrimRight(req.PublicURL, "/"))
	if err != nil || (u.Scheme != "http" && u.Scheme != "https") || u.Host == "" {
		fail(c, http.StatusBadRequest, "invalid_public_url", "Use an absolute http(s) public URL.")
		return
	}
	if req.DomainRecheckSeconds < 300 || req.DomainRecheckSeconds > 7*86400 {
		fail(c, http.StatusBadRequest, "invalid_recheck", "Use a domain recheck cadence between 5 minutes and 7 days.")
		return
	}
	if req.RetentionDays < 1 || req.RetentionDays > 3650 {
		fail(c, http.StatusBadRequest, "invalid_retention", "Use retention between 1 and 3650 days.")
		return
	}
	var quiet any
	if len(req.QuietHours) == 0 {
		req.QuietHours = json.RawMessage(`{}`)
	}
	if err := json.Unmarshal(req.QuietHours, &quiet); err != nil {
		fail(c, http.StatusBadRequest, "invalid_quiet_hours", "Quiet hours must be a JSON object.")
		return
	}
	if _, ok := quiet.(map[string]any); !ok {
		fail(c, http.StatusBadRequest, "invalid_quiet_hours", "Quiet hours must be a JSON object.")
		return
	}
	if err := notify.ValidateQuietHours(req.QuietHours); err != nil {
		fail(c, http.StatusBadRequest, "invalid_quiet_hours", err.Error()+".")
		return
	}
	in := store.Settings{OrgName: strings.TrimSpace(req.OrgName), PublicURL: strings.TrimRight(req.PublicURL, "/"), DomainRecheckSeconds: req.DomainRecheckSeconds, RetentionDays: req.RetentionDays, QuietHours: req.QuietHours}
	prior, priorErr := h.store.Settings(c.Request.Context())
	if err := h.store.UpdateSettings(c.Request.Context(), in); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save settings.")
		return
	}
	quietHoursChanged := priorErr == nil && !sameQuietHoursJSON(prior.QuietHours, in.QuietHours)
	actor := userOf(c)
	_ = h.store.QueueEvent(c.Request.Context(), "settings.update", "project", projectOf(c), map[string]any{
		"actorUserId":       actor.ID,
		"actorEmail":        actor.Email,
		"orgName":           in.OrgName,
		"retentionDays":     in.RetentionDays,
		"quietHoursChanged": quietHoursChanged,
	})
	settings, err := h.store.Settings(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Settings saved but could not be reloaded.")
		return
	}
	c.JSON(http.StatusOK, settingsJSON(settings))
}

func channelJSON(ch store.NotificationChannel) gin.H {
	config := map[string]any{}
	_ = json.Unmarshal(ch.Config, &config)
	if ch.Kind == "matrix" {
		delete(config, "accessToken")
	}
	if ch.Kind == "herald" {
		delete(config, "apiKey")
	}
	target := ch.Target
	if ch.Source == "uptime-kuma" {
		// Imported webhook URLs, bot tokens, and provider credentials are
		// write-only secrets. Keep safe routing metadata without exposing them.
		target = "[redacted]"
		safe := map[string]any{}
		for _, key := range []string{"provider", "roomId"} {
			if value, ok := config[key]; ok {
				safe[key] = value
			}
		}
		config = safe
	}
	return gin.H{"id": ch.ID, "name": ch.Name, "kind": ch.Kind, "target": target, "events": ch.Events, "enabled": ch.Enabled, "config": config, "createdAt": ch.CreatedAt}
}

type channelInput struct {
	Name    string          `json:"name"`
	Kind    string          `json:"kind"`
	Target  string          `json:"target"`
	Events  []string        `json:"events"`
	Enabled *bool           `json:"enabled"`
	Config  json.RawMessage `json:"config"`
}

func inheritSecretField(raw, existing json.RawMessage, field string) json.RawMessage {
	var desired map[string]any
	if err := json.Unmarshal(raw, &desired); err != nil {
		return raw
	}
	if _, present := desired[field]; present {
		return raw
	}
	var prior map[string]any
	if err := json.Unmarshal(existing, &prior); err != nil {
		return raw
	}
	secret, ok := prior[field].(string)
	if !ok || strings.TrimSpace(secret) == "" {
		return raw
	}
	desired[field] = secret
	merged, err := json.Marshal(desired)
	if err != nil {
		return raw
	}
	return merged
}

func parseChannelConfig(kind string, raw, existing json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 || string(raw) == "null" {
		raw = json.RawMessage(`{}`)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil, false
	}
	if _, ok := v.(map[string]any); !ok {
		return nil, false
	}
	if kind == "matrix" && len(existing) > 0 {
		raw = inheritSecretField(raw, existing, "accessToken")
	}
	if kind == "herald" && len(existing) > 0 {
		raw = inheritSecretField(raw, existing, "apiKey")
	}
	if err := notify.ValidateChannelConfig(kind, raw); err != nil {
		return nil, false
	}
	return raw, true
}

func (h *handlers) listNotificationChannels(c *gin.Context) {
	channels, err := h.store.ListNotificationChannels(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list notification channels.")
		return
	}
	out := []gin.H{}
	for _, ch := range channels {
		out = append(out, channelJSON(ch))
	}
	c.JSON(http.StatusOK, gin.H{"channels": out})
}

func (h *handlers) createNotificationChannel(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	var req channelInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the channel fields as JSON.")
		return
	}
	req.Kind = strings.ToLower(strings.TrimSpace(req.Kind))
	if strings.TrimSpace(req.Name) == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a channel name up to 120 characters.")
		return
	}
	switch req.Kind {
	case "email", "webhook", "matrix", "herald", "webpush", "mattermost", "googlechat":
	default:
		fail(c, http.StatusBadRequest, "invalid_kind", "Use email, webhook, matrix, herald, webpush, mattermost or googlechat.")
		return
	}
	if !validate.ChannelTarget(req.Kind, strings.TrimSpace(req.Target)) {
		fail(c, http.StatusBadRequest, "invalid_target", "Enter a valid email address or webhook URL.")
		return
	}
	if !validate.ChannelEvents(req.Events) {
		fail(c, http.StatusBadRequest, "invalid_events", "Use down, expiry, change and test events.")
		return
	}
	config, ok := parseChannelConfig(req.Kind, req.Config, nil)
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_config", "Channel config is invalid: use a JSON object with the required fields for this channel kind.")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	ch, err := h.store.CreateNotificationChannel(c.Request.Context(), store.NotificationChannel{Name: strings.TrimSpace(req.Name), Kind: req.Kind, Target: strings.TrimSpace(req.Target), Events: req.Events, Enabled: enabled, Config: config})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the channel.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"channel": channelJSON(ch)})
}

func (h *handlers) channelByParam(c *gin.Context) (store.NotificationChannel, bool) {
	ch, err := h.store.NotificationChannelByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That notification channel does not exist.")
		return store.NotificationChannel{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the channel.")
		return store.NotificationChannel{}, false
	}
	return ch, true
}

type channelPatch struct {
	Name    *string          `json:"name"`
	Target  *string          `json:"target"`
	Events  *[]string        `json:"events"`
	Enabled *bool            `json:"enabled"`
	Config  *json.RawMessage `json:"config"`
}

func (h *handlers) updateNotificationChannel(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	ch, ok := h.channelByParam(c)
	if !ok {
		return
	}
	var req channelPatch
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the channel fields to change.")
		return
	}
	if req.Name != nil {
		if strings.TrimSpace(*req.Name) == "" || utf8.RuneCountInString(*req.Name) > 120 {
			fail(c, http.StatusBadRequest, "invalid_name", "Enter a channel name up to 120 characters.")
			return
		}
		ch.Name = strings.TrimSpace(*req.Name)
	}
	if req.Target != nil {
		if !validate.ChannelTarget(ch.Kind, strings.TrimSpace(*req.Target)) {
			fail(c, http.StatusBadRequest, "invalid_target", "Enter a valid email address or webhook URL.")
			return
		}
		ch.Target = strings.TrimSpace(*req.Target)
	}
	if req.Events != nil {
		if !validate.ChannelEvents(*req.Events) {
			fail(c, http.StatusBadRequest, "invalid_events", "Use down, expiry, change and test events.")
			return
		}
		ch.Events = *req.Events
	}
	if req.Enabled != nil {
		ch.Enabled = *req.Enabled
	}
	if req.Config != nil {
		config, ok := parseChannelConfig(ch.Kind, *req.Config, ch.Config)
		if !ok {
			fail(c, http.StatusBadRequest, "invalid_config", "Channel config is invalid: use a JSON object with the required fields for this channel kind.")
			return
		}
		ch.Config = config
	}
	if err := h.store.UpdateNotificationChannel(c.Request.Context(), ch); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the channel.")
		return
	}
	ch, _ = h.store.NotificationChannelByID(c.Request.Context(), ch.ID)
	c.JSON(http.StatusOK, gin.H{"channel": channelJSON(ch)})
}

func (h *handlers) deleteNotificationChannel(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	ch, ok := h.channelByParam(c)
	if !ok {
		return
	}
	if err := h.store.DeleteNotificationChannel(c.Request.Context(), ch.ID); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the channel.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handlers) testNotificationChannel(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	ch, ok := h.channelByParam(c)
	if !ok {
		return
	}
	var req struct {
		Confirm bool `json:"confirm"`
	}
	if c.Request.Body != nil {
		if err := c.ShouldBindJSON(&req); err != nil && !errors.Is(err, io.EOF) {
			fail(c, http.StatusBadRequest, "invalid_json", "Send {\"confirm\":true} or an empty body.")
			return
		}
	}
	confirm := req.Confirm || c.Query("confirm") == "true" || c.Query("confirm") == "1"
	payload, _ := json.Marshal(map[string]any{"test": true, "channel": ch.Name, "at": time.Now()})
	if confirm {
		if ch.Kind == "webpush" {
			c.JSON(http.StatusOK, gin.H{
				"ok": false, "delivered": false, "confirmed": false, "channelId": ch.ID, "channel": ch.Name,
				"error": "Web Push test needs an active browser subscription; use the queued test.",
			})
			return
		}
		sender := notify.New(h.settingString("SMTP_URL", h.smtpURL), h.secretKey, safenet.HTTPClient(h.settingBool("CROWSNEST_ALLOW_PRIVATE_TARGETS", h.allowPrivate), 15*time.Second))
		err := sender.Send(c.Request.Context(), notify.Channel{
			Kind: ch.Kind, Target: ch.Target, Config: ch.Config,
			IdempotencyKey: fmt.Sprintf("crowsnest-channel-test-%s-%d", ch.ID, time.Now().UnixNano()),
		}, "crowsnest test notification", "This is the test message from the channel test button.\n\n"+h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL), payload)
		if err != nil {
			msg := err.Error()
			if len(msg) > 300 {
				msg = msg[:300]
			}
			c.JSON(http.StatusOK, gin.H{
				"ok": false, "delivered": false, "confirmed": false, "channelId": ch.ID, "channel": ch.Name, "error": msg,
			})
			return
		}
		c.JSON(http.StatusOK, gin.H{
			"ok": true, "delivered": true, "confirmed": true, "channelId": ch.ID, "channel": ch.Name,
		})
		return
	}
	if err := h.store.QueueNotification(c.Request.Context(), ch.ID, "crowsnest test notification", "This is the test message from the channel test button.\n\n"+h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL), payload); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not queue the test notification.")
		return
	}
	if h.queue != nil {
		workspaceID := workspaceOf(c)
		_ = h.queue.EnqueueForWorkspace(c.Request.Context(), workspaceID, "notify.drain", map[string]any{"workspace_id": workspaceID}, time.Now(), 3)
	}
	c.JSON(http.StatusAccepted, gin.H{"ok": true, "queued": true})
}

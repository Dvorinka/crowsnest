package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

func notificationRuleJSON(r store.NotificationRule) gin.H {
	return gin.H{
		"id": r.ID, "name": r.Name, "event": r.Event, "matchType": r.MatchType, "matchValue": r.MatchValue,
		"channelId": r.ChannelID, "enabled": r.Enabled, "escalationMinutes": r.EscalationMinutes, "createdAt": r.CreatedAt, "updatedAt": r.UpdatedAt,
	}
}

type notificationRuleInput struct {
	Name              string `json:"name"`
	Event             string `json:"event"`
	MatchType         string `json:"matchType"`
	MatchValue        string `json:"matchValue"`
	ChannelID         string `json:"channelId"`
	Enabled           *bool  `json:"enabled"`
	EscalationMinutes int    `json:"escalationMinutes"`
}

func validRuleEvent(event string) bool {
	return event == "down" || event == "expiry" || event == "change"
}

func (h *handlers) validateNotificationRule(c *gin.Context, r *store.NotificationRule) bool {
	ctx := c.Request.Context()
	r.Name = strings.TrimSpace(r.Name)
	r.Event = strings.ToLower(strings.TrimSpace(r.Event))
	r.MatchType = strings.ToLower(strings.TrimSpace(r.MatchType))
	r.MatchValue = strings.TrimSpace(r.MatchValue)
	r.ChannelID = strings.TrimSpace(r.ChannelID)
	if r.EscalationMinutes < 0 {
		fail(c, http.StatusBadRequest, "invalid_escalation", "Escalation minutes must be zero or greater.")
		return false
	}
	if r.Name == "" || utf8.RuneCountInString(r.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a rule name up to 120 characters.")
		return false
	}
	if !validRuleEvent(r.Event) {
		fail(c, http.StatusBadRequest, "invalid_event", "Use down, expiry or change.")
		return false
	}
	if r.MatchType != "all" && r.MatchType != "tag" && r.MatchType != "domain" && r.MatchType != "monitor" && r.MatchType != "metric" {
		fail(c, http.StatusBadRequest, "invalid_match_type", "Use all, tag, domain, monitor or metric.")
		return false
	}
	if _, err := h.store.NotificationChannelByID(ctx, r.ChannelID); errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusBadRequest, "unknown_channel", "Choose an existing notification channel.")
		return false
	} else if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the notification channel.")
		return false
	}
	switch r.MatchType {
	case "all":
		if r.MatchValue != "" {
			fail(c, http.StatusBadRequest, "invalid_match_value", "Rules matching all events must not have a match value.")
			return false
		}
	case "tag":
		tags, ok := validate.Tags([]string{r.MatchValue})
		if !ok || len(tags) != 1 {
			fail(c, http.StatusBadRequest, "invalid_match_value", "Use one lowercase tag up to 40 characters, without commas or semicolons.")
			return false
		}
		r.MatchValue = tags[0]
	case "domain":
		if r.MatchValue == "" {
			fail(c, http.StatusBadRequest, "invalid_match_value", "Choose a domain for this rule.")
			return false
		}
		if _, err := h.store.DomainByID(ctx, r.MatchValue); errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusBadRequest, "unknown_domain", "Choose an existing domain for this rule.")
			return false
		} else if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the domain.")
			return false
		}
	case "monitor":
		if r.MatchValue == "" {
			fail(c, http.StatusBadRequest, "invalid_match_value", "Choose a monitor for this rule.")
			return false
		}
		if _, err := h.store.MonitorByID(ctx, r.MatchValue); errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusBadRequest, "unknown_monitor", "Choose an existing monitor for this rule.")
			return false
		} else if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the monitor.")
			return false
		}
	case "metric":
		if r.MatchValue == "" {
			r.MatchValue = "{}"
		}
		var matchers map[string]string
		if err := json.Unmarshal([]byte(r.MatchValue), &matchers); err != nil || matchers == nil {
			fail(c, http.StatusBadRequest, "invalid_match_value", "Use a JSON object of metric label matchers, for example {\"severity\":\"critical\"}.")
			return false
		}
	}
	return true
}

func (h *handlers) listNotificationRules(c *gin.Context) {
	rules, err := h.store.ListNotificationRules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list notification rules.")
		return
	}
	out := make([]gin.H, 0, len(rules))
	for _, r := range rules {
		out = append(out, notificationRuleJSON(r))
	}
	c.JSON(http.StatusOK, gin.H{"rules": out})
}

func (h *handlers) createNotificationRule(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	var req notificationRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the rule fields as JSON.")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	rule := store.NotificationRule{Name: req.Name, Event: req.Event, MatchType: req.MatchType, MatchValue: req.MatchValue, ChannelID: req.ChannelID, Enabled: enabled, EscalationMinutes: req.EscalationMinutes}
	if !h.validateNotificationRule(c, &rule) {
		return
	}
	rule, err := h.store.CreateNotificationRule(c.Request.Context(), rule)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the notification rule.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"rule": notificationRuleJSON(rule)})
}

func (h *handlers) notificationRuleByParam(c *gin.Context) (store.NotificationRule, bool) {
	r, err := h.store.NotificationRuleByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That notification rule does not exist.")
		return store.NotificationRule{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the notification rule.")
		return store.NotificationRule{}, false
	}
	return r, true
}

type notificationRulePatch struct {
	Name              *string `json:"name"`
	Event             *string `json:"event"`
	MatchType         *string `json:"matchType"`
	MatchValue        *string `json:"matchValue"`
	ChannelID         *string `json:"channelId"`
	Enabled           *bool   `json:"enabled"`
	EscalationMinutes *int    `json:"escalationMinutes"`
}

func (h *handlers) updateNotificationRule(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	rule, ok := h.notificationRuleByParam(c)
	if !ok {
		return
	}
	var req notificationRulePatch
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the rule fields to change.")
		return
	}
	if req.Name != nil {
		rule.Name = *req.Name
	}
	if req.Event != nil {
		rule.Event = *req.Event
	}
	if req.MatchType != nil {
		rule.MatchType = *req.MatchType
	}
	if req.MatchValue != nil {
		rule.MatchValue = *req.MatchValue
	}
	if req.ChannelID != nil {
		rule.ChannelID = *req.ChannelID
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.EscalationMinutes != nil {
		rule.EscalationMinutes = *req.EscalationMinutes
	}
	if !h.validateNotificationRule(c, &rule) {
		return
	}
	if err := h.store.UpdateNotificationRule(c.Request.Context(), rule); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the notification rule.")
		return
	}
	rule, _ = h.store.NotificationRuleByID(c.Request.Context(), rule.ID)
	c.JSON(http.StatusOK, gin.H{"rule": notificationRuleJSON(rule)})
}

func (h *handlers) deleteNotificationRule(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	rule, ok := h.notificationRuleByParam(c)
	if !ok {
		return
	}
	if err := h.store.DeleteNotificationRule(c.Request.Context(), rule.ID); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the notification rule.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

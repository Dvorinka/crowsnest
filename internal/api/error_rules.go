package api

import (
	"errors"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) listErrorRules(c *gin.Context) {
	rules, err := h.store.ListErrorRules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list error rules.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"rules": rules})
}

type errorRuleInput struct {
	Name          string   `json:"name"`
	Kind          string   `json:"kind"`
	Enabled       *bool    `json:"enabled"`
	Severity      string   `json:"severity"`
	Threshold     *float64 `json:"threshold"`
	WindowMinutes *int     `json:"windowMinutes"`
	ChannelID     *string  `json:"channelId"`
}

func (h *handlers) createErrorRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req errorRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name and kind.")
		return
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	threshold := 0.0
	if req.Threshold != nil {
		threshold = *req.Threshold
	}
	windowMinutes := 60
	if req.WindowMinutes != nil {
		windowMinutes = *req.WindowMinutes
	}
	rule, err := h.store.CreateErrorRule(c.Request.Context(), store.ErrorRule{
		Name:          req.Name,
		Kind:          req.Kind,
		Enabled:       enabled,
		Severity:      req.Severity,
		Threshold:     threshold,
		WindowMinutes: windowMinutes,
		ChannelID:     req.ChannelID,
	})
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_rule", "Check the rule name, kind, severity, threshold and window.")
		return
	}
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusBadRequest, "unknown_channel", "Choose an existing notification channel in this workspace.")
		return
	}
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "name_exists", "A rule with that name already exists in this project.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the error rule.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"rule": rule})
}

type errorRulePatchInput struct {
	Name          *string  `json:"name"`
	Kind          *string  `json:"kind"`
	Enabled       *bool    `json:"enabled"`
	Severity      *string  `json:"severity"`
	Threshold     *float64 `json:"threshold"`
	WindowMinutes *int     `json:"windowMinutes"`
	ChannelID     *string  `json:"channelId"`
	ClearChannel  bool     `json:"clearChannel"`
}

func (h *handlers) updateErrorRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req errorRulePatchInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the rule fields to change.")
		return
	}
	patch := store.ErrorRulePatch{
		Name:          req.Name,
		Enabled:       req.Enabled,
		Threshold:     req.Threshold,
		WindowMinutes: req.WindowMinutes,
	}
	if req.Kind != nil {
		kind := strings.ToLower(strings.TrimSpace(*req.Kind))
		patch.Kind = &kind
	}
	if req.Severity != nil {
		sev := strings.ToLower(strings.TrimSpace(*req.Severity))
		patch.Severity = &sev
	}
	if req.ChannelID != nil || req.ClearChannel {
		patch.HasChannelID = true
		patch.ChannelID = req.ChannelID
	}
	rule, err := h.store.UpdateErrorRule(c.Request.Context(), c.Param("id"), patch)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That error rule or notification channel does not exist.")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_rule", "Check the rule name, kind, severity, threshold and window.")
		return
	}
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "name_exists", "A rule with that name already exists in this project.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the error rule.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"rule": rule})
}

func (h *handlers) deleteErrorRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteErrorRule(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That error rule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the error rule.")
		return
	}
	c.Status(http.StatusNoContent)
}

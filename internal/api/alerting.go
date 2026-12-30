package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/alerting"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

type optionalNullableString struct {
	Set   bool
	Value *string
}

func (o *optionalNullableString) UnmarshalJSON(raw []byte) error {
	o.Set = true
	if strings.TrimSpace(string(raw)) == "null" {
		o.Value = nil
		return nil
	}
	var s string
	if err := json.Unmarshal(raw, &s); err != nil {
		return err
	}
	o.Value = &s
	return nil
}

type optionalJSONMap struct {
	Set   bool
	Value map[string]any
}

func (o *optionalJSONMap) UnmarshalJSON(raw []byte) error {
	o.Set = true
	if strings.TrimSpace(string(raw)) == "null" {
		o.Value = map[string]any{}
		return nil
	}
	var m map[string]any
	if err := json.Unmarshal(raw, &m); err != nil {
		return err
	}
	if m == nil {
		m = map[string]any{}
	}
	o.Value = m
	return nil
}

type alertRuleInput struct {
	Name          *string                `json:"name"`
	Kind          *string                `json:"kind"`
	Expr          *string                `json:"expr"`
	Condition     *string                `json:"condition"`
	Threshold     *float64               `json:"threshold"`
	ForSeconds    *int                   `json:"forSeconds"`
	WindowSeconds *int                   `json:"windowSeconds"`
	Severity      *string                `json:"severity"`
	Enabled       *bool                  `json:"enabled"`
	ChannelID     optionalNullableString `json:"channelId"`
	Labels        optionalJSONMap        `json:"labels"`
	Annotations   optionalJSONMap        `json:"annotations"`
}

func newAlertRuleFromInput(req alertRuleInput, projectID, workspaceID string) store.AlertRule {
	rule := store.AlertRule{
		ProjectID:   projectID,
		WorkspaceID: workspaceID,
		Enabled:     true,
		Severity:    alerting.SeverityWarn,
		Labels:      map[string]any{},
		Annotations: map[string]any{},
	}
	if req.Name != nil {
		rule.Name = *req.Name
	}
	if req.Kind != nil {
		rule.Kind = *req.Kind
	}
	if req.Expr != nil {
		rule.Expr = *req.Expr
	}
	if req.Condition != nil {
		rule.Condition = *req.Condition
	}
	if req.Threshold != nil {
		rule.Threshold = *req.Threshold
	}
	if req.ForSeconds != nil {
		rule.ForSeconds = *req.ForSeconds
	}
	if req.WindowSeconds != nil {
		rule.WindowSeconds = *req.WindowSeconds
	}
	if req.Severity != nil {
		rule.Severity = *req.Severity
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.ChannelID.Set {
		rule.ChannelID = req.ChannelID.Value
	}
	if req.Labels.Set {
		rule.Labels = req.Labels.Value
	}
	if req.Annotations.Set {
		rule.Annotations = req.Annotations.Value
	}
	return rule
}

func applyAlertRulePatch(rule *store.AlertRule, req alertRuleInput) {
	oldKind := strings.ToLower(strings.TrimSpace(rule.Kind))
	if req.Name != nil {
		rule.Name = *req.Name
	}
	if req.Kind != nil {
		rule.Kind = *req.Kind
		newKind := strings.ToLower(strings.TrimSpace(*req.Kind))
		if req.Condition == nil && newKind != oldKind {
			rule.Condition = ""
		}
	}
	if req.Expr != nil {
		rule.Expr = *req.Expr
	}
	if req.Condition != nil {
		rule.Condition = *req.Condition
	}
	if req.Threshold != nil {
		rule.Threshold = *req.Threshold
	}
	if req.ForSeconds != nil {
		rule.ForSeconds = *req.ForSeconds
	}
	if req.WindowSeconds != nil {
		rule.WindowSeconds = *req.WindowSeconds
	}
	if req.Severity != nil {
		rule.Severity = *req.Severity
	}
	if req.Enabled != nil {
		rule.Enabled = *req.Enabled
	}
	if req.ChannelID.Set {
		rule.ChannelID = req.ChannelID.Value
	}
	if req.Labels.Set {
		rule.Labels = req.Labels.Value
	}
	if req.Annotations.Set {
		rule.Annotations = req.Annotations.Value
	}
}

func failAlertValidation(c *gin.Context, err error) {
	var rerr *alerting.RuleError
	if errors.As(err, &rerr) {
		fail(c, http.StatusBadRequest, rerr.Code, rerr.Message)
		return
	}
	fail(c, http.StatusBadRequest, "invalid_rule", "Check the alert rule fields.")
}

func failAlertStoreError(c *gin.Context, err error, channelContext bool) {
	switch {
	case errors.Is(err, store.ErrInvalid):
		fail(c, http.StatusBadRequest, "invalid_rule", "Check the alert rule name, kind, expression, condition, threshold, window and severity.")
	case errors.Is(err, store.ErrExists):
		fail(c, http.StatusConflict, "name_exists", "A rule with that name already exists in this project.")
	case errors.Is(err, store.ErrNotFound):
		if channelContext {
			fail(c, http.StatusBadRequest, "unknown_channel", "Choose an existing notification channel in this workspace.")
			return
		}
		fail(c, http.StatusNotFound, "not_found", "That alert rule does not exist.")
	default:
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the alert rule.")
	}
}

func (h *handlers) listAlertRules(c *gin.Context) {
	rules, err := h.store.ListAlertRules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list alert rules.")
		return
	}
	if rules == nil {
		rules = []store.AlertRule{}
	}
	c.JSON(http.StatusOK, gin.H{"rules": rules})
}

func (h *handlers) createAlertRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req alertRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send alert rule fields as JSON.")
		return
	}
	rule := newAlertRuleFromInput(req, projectOf(c), workspaceOf(c))
	if err := alerting.NormalizeRule(&rule); err != nil {
		failAlertValidation(c, err)
		return
	}
	created, err := h.store.CreateAlertRule(c.Request.Context(), rule)
	if err != nil {
		failAlertStoreError(c, err, true)
		return
	}
	c.JSON(http.StatusCreated, created)
}

func (h *handlers) previewAlertRule(c *gin.Context) {
	var req alertRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send alert rule fields as JSON.")
		return
	}
	rule := newAlertRuleFromInput(req, projectOf(c), workspaceOf(c))
	if err := alerting.NormalizeRule(&rule); err != nil {
		failAlertValidation(c, err)
		return
	}
	preview, err := work.PreviewAlertRule(c.Request.Context(), work.Deps{
		Log: h.log, Store: h.store, Metrics: h.metrics, Telemetry: h.telemetry,
		PublicURL: h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL),
	}, projectOf(c), rule)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not preview the alert rule.")
		return
	}
	c.JSON(http.StatusOK, preview)
}

func (h *handlers) updateAlertRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	existing, err := h.store.AlertRuleByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That alert rule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the alert rule.")
		return
	}
	var req alertRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send alert rule fields to change.")
		return
	}
	next := existing
	applyAlertRulePatch(&next, req)
	if err := alerting.NormalizeRule(&next); err != nil {
		failAlertValidation(c, err)
		return
	}
	updated, err := h.store.UpdateAlertRule(c.Request.Context(), existing.ID, next)
	if err != nil {
		channelContext := next.ChannelID != nil && strings.TrimSpace(*next.ChannelID) != ""
		failAlertStoreError(c, err, channelContext)
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *handlers) deleteAlertRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteAlertRule(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That alert rule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the alert rule.")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) evaluateAlertRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	rule, err := h.store.AlertRuleByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That alert rule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the alert rule.")
		return
	}
	if rule.WorkspaceID == "" {
		rule.WorkspaceID = workspaceOf(c)
	}
	updated, err := work.EvaluateAlertRule(c.Request.Context(), work.Deps{
		Log: h.log, Store: h.store, Queue: h.queue, Metrics: h.metrics,
		Telemetry: h.telemetry, PublicURL: h.settingString("CROWSNEST_PUBLIC_URL", h.publicURL), AllowPrivate: h.settingBool("CROWSNEST_ALLOW_PRIVATE_TARGETS", h.allowPrivate),
		SecretKey: h.secretKey,
	}, rule, time.Now().UTC())
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That alert rule does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not evaluate the alert rule.")
		return
	}
	c.JSON(http.StatusOK, updated)
}

func (h *handlers) listAlerts(c *gin.Context) {
	state := strings.ToLower(strings.TrimSpace(c.Query("state")))
	if state != "" && state != "firing" && state != "resolved" {
		fail(c, http.StatusBadRequest, "invalid_state", "Use firing or resolved.")
		return
	}
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			fail(c, http.StatusBadRequest, "invalid_limit", "Use a limit between 1 and 200.")
			return
		}
		limit = n
	}
	alerts, err := h.store.ListAlerts(c.Request.Context(), state, limit)
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_state", "Use firing or resolved.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list alerts.")
		return
	}
	if alerts == nil {
		alerts = []store.Alert{}
	}
	c.JSON(http.StatusOK, gin.H{"alerts": alerts})
}

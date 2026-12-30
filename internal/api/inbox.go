package api

import (
	"context"
	"encoding/json"
	"errors"
	"io"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/notify"
	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) requirePathProject(c *gin.Context) bool {
	want := strings.TrimSpace(c.Param("id"))
	if want == "" || want != projectOf(c) {
		fail(c, http.StatusNotFound, "not_found", "That project does not match the selected project.")
		return false
	}
	return true
}

func (h *handlers) inboxModuleEnabled(c *gin.Context, projectID string) bool {
	pm, err := h.store.ForProject(projectID).ProjectModuleByModule(c.Request.Context(), "inbox")
	if err != nil || !pm.Enabled {
		fail(c, http.StatusForbidden, "module_disabled", "The inbox module is not enabled for project "+projectID+".")
		return false
	}
	return true
}

type inboxReportBody struct {
	Message        string            `json:"message"`
	Body           string            `json:"body"`
	Comments       string            `json:"comments"`
	Subject        string            `json:"subject"`
	ExternalID     string            `json:"externalId"`
	Email          string            `json:"email"`
	Name           string            `json:"name"`
	Company        string            `json:"company"`
	Tier           string            `json:"tier"`
	SessionID      string            `json:"sessionId"`
	URL            string            `json:"url"`
	Screenshot     string            `json:"screenshot"`
	ConsoleErrors  []string          `json:"consoleErrors"`
	FailedRequests []json.RawMessage `json:"failedRequests"`
	Release        string            `json:"release"`
	Device         string            `json:"device"`
	RequestKey     string            `json:"requestKey"`
}

func inboxInputFromBody(c *gin.Context, raw inboxReportBody, channel string) (store.InboxReportInput, bool) {
	body := strings.TrimSpace(raw.Message)
	if body == "" {
		body = strings.TrimSpace(raw.Body)
	}
	if body == "" {
		body = strings.TrimSpace(raw.Comments)
	}
	if body == "" {
		fail(c, http.StatusBadRequest, "invalid_report", "Send a message or body.")
		return store.InboxReportInput{}, false
	}
	if len(raw.Message) > 20000 || len(raw.Body) > 20000 || len(raw.Comments) > 20000 {
		fail(c, http.StatusBadRequest, "invalid_report", "The report message is too long.")
		return store.InboxReportInput{}, false
	}
	if len(raw.Screenshot) > 2_000_000 {
		fail(c, http.StatusRequestEntityTooLarge, "screenshot_too_large", "Screenshots are limited to 2 MB.")
		return store.InboxReportInput{}, false
	}
	contextMap := map[string]any{}
	if raw.SessionID != "" {
		contextMap["sessionId"] = strings.TrimSpace(raw.SessionID)
	}
	if raw.URL != "" {
		contextMap["url"] = strings.TrimSpace(raw.URL)
	}
	if raw.Release != "" {
		contextMap["release"] = strings.TrimSpace(raw.Release)
	}
	if raw.Device != "" {
		contextMap["device"] = strings.TrimSpace(raw.Device)
	}
	if len(raw.ConsoleErrors) > 0 {
		if len(raw.ConsoleErrors) > 20 {
			raw.ConsoleErrors = raw.ConsoleErrors[:20]
		}
		contextMap["consoleErrors"] = raw.ConsoleErrors
	}
	if len(raw.FailedRequests) > 0 {
		if len(raw.FailedRequests) > 20 {
			raw.FailedRequests = raw.FailedRequests[:20]
		}
		contextMap["failedRequests"] = raw.FailedRequests
	}
	if raw.Screenshot != "" {
		contextMap["screenshot"] = raw.Screenshot
	}
	ctxRaw, _ := json.Marshal(contextMap)
	requestKey := strings.TrimSpace(raw.RequestKey)
	if requestKey == "" {
		requestKey = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	}
	externalID := strings.TrimSpace(raw.ExternalID)
	name := strings.TrimSpace(raw.Name)
	if externalID == "" && strings.TrimSpace(raw.Email) == "" && name == "" {
		if sid := strings.TrimSpace(raw.SessionID); sid != "" {
			externalID = "session:" + sid
		} else {
			externalID = "anonymous:" + strings.TrimSpace(c.ClientIP())
			name = "Anonymous customer"
		}
	}
	return store.InboxReportInput{
		Channel: channel, ChannelMessageID: requestKey, Subject: raw.Subject, Body: body,
		Context: ctxRaw, ExternalID: externalID, Email: raw.Email, Name: name,
		Company: raw.Company, Tier: raw.Tier, URL: raw.URL,
	}, true
}

func (h *handlers) ingestInboxReportForProject(c *gin.Context, projectID, channel string, raw inboxReportBody) {
	if !h.inboxModuleEnabled(c, projectID) {
		return
	}
	in, ok := inboxInputFromBody(c, raw, channel)
	if !ok {
		return
	}
	scoped := h.store.ForProject(projectID)
	writeCtx := store.WithProject(c.Request.Context(), projectID)
	conv, msg, duplicate, err := scoped.IngestInboxReport(writeCtx, in)
	if err != nil {
		if errors.Is(err, store.ErrInvalid) {
			fail(c, http.StatusBadRequest, "invalid_report", "Check the report fields.")
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the customer report.")
		return
	}
	if !duplicate && conv.AssigneeUserID != nil && h.queue != nil {
		if project, perr := h.store.Project(writeCtx, projectID); perr == nil {
			_ = h.queue.EnqueueForWorkspace(writeCtx, project.WorkspaceID, "inbox.notify", map[string]any{
				"workspace_id": project.WorkspaceID, "project_id": projectID, "conversation_id": conv.ID,
			}, time.Now(), 3)
		}
	}
	if !duplicate {
		h.enqueueInboxContext(writeCtx, projectID, conv.ID)
	}
	c.JSON(http.StatusCreated, gin.H{"conversation": conv, "message": msg, "duplicate": duplicate})
}

func (h *handlers) enqueueInboxContext(ctx context.Context, projectID, conversationID string) {
	if h.queue == nil || h.telemetry == nil || !h.telemetry.Enabled() || strings.TrimSpace(projectID) == "" || strings.TrimSpace(conversationID) == "" {
		return
	}
	project, err := h.store.Project(ctx, projectID)
	if err != nil {
		return
	}
	_ = h.queue.EnqueueForWorkspace(ctx, project.WorkspaceID, "inbox.context", map[string]any{
		"workspace_id": project.WorkspaceID, "project_id": projectID, "conversation_id": conversationID,
	}, time.Now(), 3)
}

func (h *handlers) listInboxConversations(c *gin.Context) {
	if !h.requirePathProject(c) || !h.inboxModuleEnabled(c, projectOf(c)) {
		return
	}
	limit := 100
	if raw := strings.TrimSpace(c.Query("limit")); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 200 {
			fail(c, http.StatusBadRequest, "invalid_limit", "Use a limit between 1 and 200.")
			return
		}
		limit = n
	}
	assignee := strings.TrimSpace(c.Query("assignee"))
	if strings.EqualFold(assignee, "me") {
		assignee = userOf(c).ID
	}
	conversations, err := h.store.ListConversations(c.Request.Context(), c.Query("status"), assignee, c.Query("channel"), c.Query("search"), limit)
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_filter", "Use open, waiting or resolved for status.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list conversations.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"conversations": conversations})
}

func (h *handlers) createInboxConversation(c *gin.Context) {
	if !h.requirePathProject(c) || !requireProjectWrite(c) {
		return
	}
	var raw inboxReportBody
	if err := c.ShouldBindJSON(&raw); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the report fields as JSON.")
		return
	}
	h.ingestInboxReportForProject(c, projectOf(c), "api", raw)
}

func (h *handlers) submitInboxReport(c *gin.Context) {
	if !h.requirePathProject(c) || !requireProjectWrite(c) {
		return
	}
	var raw inboxReportBody
	if err := c.ShouldBindJSON(&raw); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the report fields as JSON.")
		return
	}
	h.ingestInboxReportForProject(c, projectOf(c), "api", raw)
}

func (h *handlers) getInboxConversation(c *gin.Context) {
	conv, err := h.store.GetConversation(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That conversation does not exist in this project.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the conversation.")
		return
	}
	resp := gin.H{"conversation": conv}
	if full, ok := inboxFullContextValue(conv.Context); ok {
		conv.FullContext = full
		resp["conversation"] = conv
		resp["fullContext"] = full
	}
	c.JSON(http.StatusOK, resp)
}

func inboxFullContextValue(raw json.RawMessage) (json.RawMessage, bool) {
	if len(raw) == 0 {
		return nil, false
	}
	contextMap := map[string]json.RawMessage{}
	if err := json.Unmarshal(raw, &contextMap); err != nil {
		return nil, false
	}
	full, ok := contextMap["fullContext"]
	if !ok || len(full) == 0 || string(full) == "null" {
		return nil, false
	}
	return full, true
}

type inboxConversationPatch struct {
	Status         *string   `json:"status"`
	Priority       *string   `json:"priority"`
	AssigneeUserID *string   `json:"assigneeUserId"`
	ClearAssignee  bool      `json:"clearAssignee"`
	Team           *string   `json:"team"`
	Labels         *[]string `json:"labels"`
}

func (h *handlers) updateInboxConversation(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req inboxConversationPatch
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send status, priority, assignee, team or labels.")
		return
	}
	if _, err := h.store.UpdateConversation(c.Request.Context(), c.Param("id"), req.Status, req.Priority, req.AssigneeUserID, req.ClearAssignee, req.Team, req.Labels); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			fail(c, http.StatusNotFound, "not_found", "That conversation does not exist.")
		case errors.Is(err, store.ErrInvalid):
			fail(c, http.StatusBadRequest, "invalid_patch", "Check the status, priority or labels.")
		default:
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the conversation.")
		}
		return
	}
	conv, err := h.store.GetConversation(c.Request.Context(), c.Param("id"))
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the updated conversation.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"conversation": conv})
}

type inboxMessageInput struct {
	Body        string          `json:"body"`
	RequestKey  string          `json:"requestKey"`
	Attachments json.RawMessage `json:"attachments"`
}

func (h *handlers) sendInboxMessage(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req inboxMessageInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the reply body as JSON.")
		return
	}
	key := strings.TrimSpace(req.RequestKey)
	if key == "" {
		key = strings.TrimSpace(c.GetHeader("Idempotency-Key"))
	}
	user := userOf(c)
	conv, msg, outbox, duplicate, err := h.store.AddInboxMessage(c.Request.Context(), c.Param("id"), "member", user.ID, user.Name, req.Body, req.Attachments, key)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That conversation does not exist.")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_message", "Send a non-empty reply message.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the reply.")
		return
	}
	delivered := conv.Channel != "email"
	deliveryError := ""
	if outbox.ID != "" && !duplicate {
		if outbox.Status == "sent" {
			delivered = true
			outbox, _ = h.store.GetInboxOutboxItem(c.Request.Context(), outbox.ID)
		} else {
			if strings.TrimSpace(h.settingString("SMTP_URL", h.smtpURL)) == "" {
				deliveryError = "SMTP_URL is not configured"
			} else if strings.TrimSpace(outbox.Recipient) == "" {
				deliveryError = "The customer has no email address"
			} else {
				sender := notify.New(h.settingString("SMTP_URL", h.smtpURL), h.secretKey, nil)
				if err := sender.Send(c.Request.Context(), notify.Channel{Kind: "email", Target: outbox.Recipient}, outbox.Subject, outbox.Body, nil); err != nil {
					deliveryError = err.Error()
				} else {
					delivered = true
				}
			}
			status := "failed"
			if delivered {
				status = "sent"
			}
			if updated, merr := h.store.MarkInboxOutbox(c.Request.Context(), outbox.ID, status, deliveryError); merr == nil {
				outbox = updated
			}
		}
	} else if outbox.ID != "" && outbox.Status == "sent" {
		delivered = true
	}
	loaded, err := h.store.GetConversation(c.Request.Context(), conv.ID)
	if err == nil {
		conv = loaded
	}
	resp := gin.H{"conversation": conv, "message": msg, "duplicate": duplicate, "delivered": delivered}
	if outbox.ID != "" {
		resp["outbox"] = outbox
	}
	if deliveryError != "" {
		resp["deliveryError"] = deliveryError
	}
	c.JSON(http.StatusCreated, resp)
}

type inboxLinksInput struct {
	IssueID       *string `json:"issueId"`
	IncidentID    *string `json:"incidentId"`
	ClearIssue    bool    `json:"clearIssue"`
	ClearIncident bool    `json:"clearIncident"`
}

func (h *handlers) linkInboxConversation(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req inboxLinksInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send an issueId or incidentId to link.")
		return
	}
	if _, err := h.store.LinkConversation(c.Request.Context(), c.Param("id"), req.IssueID, req.ClearIssue, req.IncidentID, req.ClearIncident); err != nil {
		switch {
		case errors.Is(err, store.ErrNotFound):
			fail(c, http.StatusNotFound, "not_found", "That conversation, issue or incident does not exist in this project.")
		default:
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not link the conversation.")
		}
		return
	}
	conv, err := h.store.GetConversation(c.Request.Context(), c.Param("id"))
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the updated conversation.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"conversation": conv})
}

func (h *handlers) getInboxConversationContext(c *gin.Context) {
	conv, err := h.store.GetConversation(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That conversation does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the conversation context.")
		return
	}
	contextMap := map[string]any{}
	_ = json.Unmarshal(conv.Context, &contextMap)
	linkedIssues := []any{}
	if conv.LinkedIssueID != nil && *conv.LinkedIssueID != "" {
		if issue, ierr := h.store.GetIssue(c.Request.Context(), *conv.LinkedIssueID); ierr == nil {
			linkedIssues = append(linkedIssues, issue)
		}
	}
	var linkedIncident any
	if conv.LinkedIncidentID != nil && *conv.LinkedIncidentID != "" {
		if inc, ierr := h.store.IncidentByID(c.Request.Context(), *conv.LinkedIncidentID); ierr == nil {
			linkedIncident = inc
		}
	}
	resp := gin.H{
		"conversation": conv, "context": contextMap, "customer": conv.Customer,
		"linkedIssues": linkedIssues, "linkedIncident": linkedIncident, "preparedReply": conv.PreparedReply,
	}
	if full, ok := inboxFullContextValue(conv.Context); ok {
		conv.FullContext = full
		resp["conversation"] = conv
		resp["fullContext"] = full
	}
	c.JSON(http.StatusOK, resp)
}

func (h *handlers) listInboxMisses(c *gin.Context) {
	if !h.requirePathProject(c) || !h.inboxModuleEnabled(c, projectOf(c)) {
		return
	}
	misses, err := h.store.InboxMisses(c.Request.Context(), time.Now().UTC())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not compute inbox target misses.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"misses": misses})
}

type inboxRuleInput struct {
	Name       string          `json:"name"`
	Position   *int            `json:"position"`
	Conditions json.RawMessage `json:"conditions"`
	Action     json.RawMessage `json:"action"`
	Enabled    *bool           `json:"enabled"`
}

func (h *handlers) listInboxRoutingRules(c *gin.Context) {
	if !h.requirePathProject(c) || !h.inboxModuleEnabled(c, projectOf(c)) {
		return
	}
	rules, err := h.store.ListRoutingRules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list routing rules.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"rules": rules})
}

func (h *handlers) createInboxRoutingRule(c *gin.Context) {
	if !h.requirePathProject(c) || !h.inboxModuleEnabled(c, projectOf(c)) || !requireProjectWrite(c) {
		return
	}
	var req inboxRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name, conditions and action.")
		return
	}
	pos := 0
	if req.Position != nil {
		pos = *req.Position
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	rule, err := h.store.CreateRoutingRule(c.Request.Context(), req.Name, pos, req.Conditions, req.Action, enabled)
	if err != nil {
		inboxRuleError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"rule": rule})
}

func inboxRuleError(c *gin.Context, err error) {
	switch {
	case errors.Is(err, store.ErrInvalid):
		fail(c, http.StatusBadRequest, "invalid_rule", "Check the rule name, conditions, action and position.")
	case errors.Is(err, store.ErrExists):
		fail(c, http.StatusConflict, "name_exists", "A routing rule with that name already exists.")
	case errors.Is(err, store.ErrNotFound):
		fail(c, http.StatusNotFound, "not_found", "That rule does not exist.")
	default:
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the routing rule.")
	}
}

func (h *handlers) updateInboxRoutingRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req inboxRuleInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the rule fields to change.")
		return
	}
	var name *string
	if strings.TrimSpace(req.Name) != "" {
		name = &req.Name
	}
	var cond *json.RawMessage
	if len(req.Conditions) > 0 {
		cond = &req.Conditions
	}
	var act *json.RawMessage
	if len(req.Action) > 0 {
		act = &req.Action
	}
	rule, err := h.store.UpdateRoutingRule(c.Request.Context(), c.Param("id"), name, req.Position, cond, act, req.Enabled)
	if err != nil {
		inboxRuleError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"rule": rule})
}

func (h *handlers) deleteInboxRoutingRule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if err := h.store.DeleteRoutingRule(c.Request.Context(), c.Param("id")); err != nil {
		inboxRuleError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

type inboxTargetInput struct {
	Name             string          `json:"name"`
	Priority         string          `json:"priority"`
	MinutesToReply   *int            `json:"minutesToReply"`
	MinutesToResolve *int            `json:"minutesToResolve"`
	BusinessHours    json.RawMessage `json:"businessHours"`
	Enabled          *bool           `json:"enabled"`
}

func (h *handlers) listInboxReplyTargets(c *gin.Context) {
	if !h.requirePathProject(c) || !h.inboxModuleEnabled(c, projectOf(c)) {
		return
	}
	targets, err := h.store.ListReplyTargets(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list reply targets.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"targets": targets})
}

func (h *handlers) createInboxReplyTarget(c *gin.Context) {
	if !h.requirePathProject(c) || !h.inboxModuleEnabled(c, projectOf(c)) || !requireProjectWrite(c) {
		return
	}
	var req inboxTargetInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send target name, priority and minutes.")
		return
	}
	reply, resolve := 0, 0
	if req.MinutesToReply != nil {
		reply = *req.MinutesToReply
	}
	if req.MinutesToResolve != nil {
		resolve = *req.MinutesToResolve
	}
	enabled := true
	if req.Enabled != nil {
		enabled = *req.Enabled
	}
	target, err := h.store.CreateReplyTarget(c.Request.Context(), req.Name, req.Priority, reply, resolve, req.BusinessHours, enabled)
	if err != nil {
		inboxRuleError(c, err)
		return
	}
	c.JSON(http.StatusCreated, gin.H{"target": target})
}

func (h *handlers) updateInboxReplyTarget(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req inboxTargetInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the target fields to change.")
		return
	}
	var name, priority *string
	if strings.TrimSpace(req.Name) != "" {
		name = &req.Name
	}
	if strings.TrimSpace(req.Priority) != "" {
		priority = &req.Priority
	}
	var bh *json.RawMessage
	if len(req.BusinessHours) > 0 {
		bh = &req.BusinessHours
	}
	target, err := h.store.UpdateReplyTarget(c.Request.Context(), c.Param("id"), name, priority, req.MinutesToReply, req.MinutesToResolve, bh, req.Enabled)
	if err != nil {
		inboxRuleError(c, err)
		return
	}
	c.JSON(http.StatusOK, gin.H{"target": target})
}

func (h *handlers) deleteInboxReplyTarget(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	if err := h.store.DeleteReplyTarget(c.Request.Context(), c.Param("id")); err != nil {
		inboxRuleError(c, err)
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) getInboxCustomer(c *gin.Context) {
	customer, err := h.store.GetCustomer(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That customer does not exist in this workspace.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the customer.")
		return
	}
	convs, err := h.store.ListConversationsByCustomer(c.Request.Context(), customer.ID, 25)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the customer conversations.")
		return
	}
	issues := []any{}
	seen := map[string]bool{}
	for _, conv := range convs {
		if conv.LinkedIssueID == nil || *conv.LinkedIssueID == "" || seen[*conv.LinkedIssueID] {
			continue
		}
		seen[*conv.LinkedIssueID] = true
		if issue, ierr := h.store.GetIssue(c.Request.Context(), *conv.LinkedIssueID); ierr == nil {
			issues = append(issues, issue)
		}
	}
	c.JSON(http.StatusOK, gin.H{"customer": customer, "conversations": convs, "sessions": []any{}, "issues": issues})
}

func (h *handlers) getInboxAddress(c *gin.Context) {
	addr, err := h.store.GetInboxAddress(c.Request.Context())
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "No inbound email address exists for this project yet.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the inbound address.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"address": addr.Address})
}

func (h *handlers) createInboxAddress(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	addr, token, err := h.store.CreateOrRotateInboxAddress(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the inbound email address.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"address": addr.Address, "token": token,
		"webhookPath": "/api/v1/ingest/email/generic",
	})
}

func (h *handlers) inboxSnippet(c *gin.Context) {
	c.Header("Content-Type", "application/javascript; charset=utf-8")
	c.Header("Cache-Control", "public, max-age=300")
	c.String(http.StatusOK, inboxSnippetJS)
}

func (h *handlers) ingestInboxReport(c *gin.Context) {
	c.Header("Access-Control-Allow-Origin", "*")
	c.Header("Access-Control-Allow-Headers", "Authorization, Content-Type, X-Crowsnest-Ingest-Key")
	c.Header("Access-Control-Allow-Methods", "POST, OPTIONS")
	token := strings.TrimSpace(c.Query("token"))
	if token == "" {
		token = strings.TrimSpace(c.GetHeader("X-Crowsnest-Ingest-Key"))
	}
	if token == "" {
		auth := strings.TrimSpace(c.GetHeader("Authorization"))
		if strings.HasPrefix(strings.ToLower(auth), "bearer ") {
			token = strings.TrimSpace(auth[7:])
		}
	}
	if token == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", "Send an ingest key as Bearer token or the token query parameter.")
		return
	}
	// Ingest keys need the reports protocol; API keys use events:write.
	resolved, ok := h.ingestKey(c, token, "reports")
	if !ok {
		return
	}
	if resolved.IsIngestKey {
		key, err := h.store.AuthenticateIngestKey(c.Request.Context(), tokenHash(token))
		if err != nil {
			fail(c, http.StatusUnauthorized, "unauthorized", "That ingest key is unknown or revoked.")
			return
		}
		allowed := false
		for _, p := range key.Protocols {
			if p == "reports" || p == "events" {
				allowed = true
			}
		}
		if !allowed {
			fail(c, http.StatusForbidden, "missing_scope", "This ingest key does not allow reports.")
			return
		}
		_ = h.store.TouchIngestKey(c.Request.Context(), key.ID)
	}
	var raw inboxReportBody
	if err := c.ShouldBindJSON(&raw); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the report fields as JSON.")
		return
	}
	h.ingestInboxReportForProject(c, resolved.ProjectID, "snippet", raw)
}

type inboxEmailBody struct {
	To         string   `json:"to"`
	From       string   `json:"from"`
	Subject    string   `json:"subject"`
	Text       string   `json:"text"`
	Plain      string   `json:"plain"`
	HTML       string   `json:"html"`
	MessageID  string   `json:"messageId"`
	InReplyTo  string   `json:"inReplyTo"`
	References []string `json:"references"`
}

func (h *handlers) ingestInboxEmail(c *gin.Context) {
	var raw inboxEmailBody
	if err := c.ShouldBindJSON(&raw); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the inbound email fields as JSON.")
		return
	}
	toName, toAddr := store.ParseEmailAddress(raw.To)
	_ = toName
	if toAddr == "" {
		fail(c, http.StatusBadRequest, "invalid_email", "The email needs a recipient address.")
		return
	}
	projectID, tokenHashBytes, err := h.store.ResolveInboxAddressByAddress(c.Request.Context(), toAddr)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "No project inbox uses that address.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not resolve the inbox address.")
		return
	}
	token := strings.TrimSpace(c.GetHeader("X-Crowsnest-Inbox-Token"))
	if token == "" {
		token = strings.TrimSpace(c.Query("token"))
	}
	if !store.VerifyInboxAddressToken(token, tokenHashBytes) {
		fail(c, http.StatusUnauthorized, "unauthorized", "The inbox webhook token is missing or invalid.")
		return
	}
	if !h.inboxModuleEnabled(c, projectID) {
		return
	}
	fromName, fromAddr := store.ParseEmailAddress(raw.From)
	if fromAddr == "" {
		fail(c, http.StatusBadRequest, "invalid_email", "The email needs a valid sender address.")
		return
	}
	body := strings.TrimSpace(raw.Text)
	if body == "" {
		body = strings.TrimSpace(raw.Plain)
	}
	if body == "" {
		body = raw.HTML
	}
	if body == "" {
		fail(c, http.StatusBadRequest, "invalid_email", "The email has no text body.")
		return
	}
	ctxRaw, _ := json.Marshal(map[string]any{"sessionId": "", "url": ""})
	scoped := h.store.ForProject(projectID)
	writeCtx := store.WithProject(c.Request.Context(), projectID)
	in := store.InboxReportInput{
		Channel: "email", ChannelMessageID: strings.TrimSpace(raw.MessageID),
		Subject: raw.Subject, Body: body, Context: ctxRaw,
		Email: fromAddr, Name: fromName, InReplyTo: raw.InReplyTo, References: raw.References,
	}
	if in.ChannelMessageID == "" {
		in.ChannelMessageID = "email:" + strings.TrimSpace(raw.Subject) + ":" + fromAddr + ":" + time.Now().UTC().Format(time.RFC3339Nano)
	}
	conv, msg, duplicate, err := scoped.IngestInboxReport(writeCtx, in)
	if err != nil {
		if errors.Is(err, store.ErrInvalid) {
			fail(c, http.StatusBadRequest, "invalid_email", "Check the inbound email fields.")
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not store the inbound email.")
		return
	}
	if !duplicate {
		h.enqueueInboxContext(writeCtx, projectID, conv.ID)
	}
	c.JSON(http.StatusCreated, gin.H{"conversation": conv, "message": msg, "duplicate": duplicate})
}

var _ = io.EOF

const inboxSnippetJS = `(function () {
  var script = document.currentScript;
  if (!script) return;
  var token = script.getAttribute("data-token") || "";
  var api = script.getAttribute("data-api") || (script.src ? new URL(script.src).origin : "");
  if (!token) return;
  var errors = [];
  var failed = [];
  var sessionId = "";
  try {
    sessionId = localStorage.getItem("crowsnest_session") || "";
    if (!sessionId) { sessionId = "s_" + Math.random().toString(36).slice(2) + Date.now().toString(36); localStorage.setItem("crowsnest_session", sessionId); }
  } catch (e) {}
  window.addEventListener("error", function (e) { errors.push(String(e.message || "error")); if (errors.length > 20) errors.shift(); });
  var origFetch = window.fetch;
  if (origFetch) {
    window.fetch = function (input, init) {
      var url = typeof input === "string" ? input : (input && input.url) || "";
      return origFetch.apply(this, arguments).then(function (res) {
        if (!res.ok) { failed.push({ url: url, status: res.status }); if (failed.length > 20) failed.shift(); }
        return res;
      });
    };
  }
  var btn = document.createElement("button");
  btn.type = "button";
  btn.textContent = "Report a problem";
  btn.setAttribute("aria-label", "Report a problem");
  btn.style.cssText = "position:fixed;right:16px;bottom:16px;z-index:2147483647;padding:10px 14px;border-radius:8px;border:1px solid #22c55e;background:#0a0d0b;color:#eef3ef;font:13px system-ui,sans-serif;cursor:pointer;";
  var panel = null;
  function close() { if (panel) { panel.remove(); panel = null; } }
  function open() {
    if (panel) return;
    panel = document.createElement("form");
    panel.setAttribute("role", "dialog");
    panel.setAttribute("aria-label", "Report a problem");
    panel.style.cssText = "position:fixed;right:16px;bottom:64px;z-index:2147483647;width:min(320px,calc(100vw - 32px));padding:14px;border-radius:10px;border:1px solid #252d27;background:#101411;color:#eef3ef;font:13px system-ui,sans-serif;display:grid;gap:8px;";
    var title = document.createElement("strong");
    title.textContent = "Report a problem";
    var area = document.createElement("textarea");
    area.required = true;
    area.maxLength = 4000;
    area.rows = 4;
    area.placeholder = "What went wrong?";
    area.setAttribute("aria-label", "What went wrong?");
    area.style.cssText = "width:100%;border-radius:6px;border:1px solid #252d27;background:#0a0d0b;color:#eef3ef;padding:8px;font:inherit;";
    var row = document.createElement("div");
    row.style.cssText = "display:flex;gap:8px;justify-content:flex-end;";
    var cancel = document.createElement("button");
    cancel.type = "button"; cancel.textContent = "Cancel";
    var send = document.createElement("button");
    send.type = "submit"; send.textContent = "Send report";
    send.style.cssText = "padding:6px 10px;border-radius:6px;border:0;background:#22c55e;color:#03140a;font-weight:600;cursor:pointer;";
    row.appendChild(cancel); row.appendChild(send);
    panel.appendChild(title); panel.appendChild(area); panel.appendChild(row);
    cancel.addEventListener("click", close);
    panel.addEventListener("submit", function (e) {
      e.preventDefault();
      var text = area.value.trim();
      if (!text) return;
      send.disabled = true;
      fetch(api + "/api/v1/ingest/reports", {
        method: "POST",
        headers: { "Content-Type": "application/json", "Authorization": "Bearer " + token },
        body: JSON.stringify({
          message: text, url: location.href, sessionId: sessionId,
          consoleErrors: errors, failedRequests: failed,
          device: navigator.userAgent, screenshot: ""
        })
      }).then(function (res) {
        if (!res.ok) throw new Error("report failed");
        close();
      }).catch(function () { send.disabled = false; send.textContent = "Retry"; });
    });
    document.body.appendChild(panel);
    area.focus();
  }
  btn.addEventListener("click", open);
  if (document.body) document.body.appendChild(btn); else window.addEventListener("DOMContentLoaded", function () { document.body.appendChild(btn); });
})();`

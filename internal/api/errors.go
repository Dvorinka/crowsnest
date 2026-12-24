package api

import (
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) listErrorKeys(c *gin.Context) {
	keys, err := h.store.ListErrorKeys(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list error DSN keys.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"keys": keys})
}

type errorKeyInput struct {
	PublicKey       string `json:"publicKey"`
	RateLimitPerMin int    `json:"rateLimitPerMin"`
	Enabled         *bool  `json:"enabled"`
}

func (h *handlers) createErrorKey(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req errorKeyInput
	if c.Request.Body != nil {
		_ = c.ShouldBindJSON(&req)
	}
	key, err := h.store.CreateErrorKey(c.Request.Context(), req.PublicKey, req.RateLimitPerMin)
	if errors.Is(err, store.ErrExists) {
		fail(c, http.StatusConflict, "key_exists", "That public key is already in use.")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_key", "Provide a public key up to 128 characters without spaces or slashes.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the error DSN key.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"key": key})
}

func (h *handlers) rotateErrorKey(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	key, err := h.store.RotateErrorKey(c.Request.Context(), c.Param("id"), "")
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Error DSN key not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not rotate the error DSN key.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"key": key})
}

func (h *handlers) updateErrorKey(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req errorKeyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send enabled and/or rateLimitPerMin.")
		return
	}
	var rate *int
	if req.RateLimitPerMin > 0 {
		rate = &req.RateLimitPerMin
	}
	key, err := h.store.UpdateErrorKey(c.Request.Context(), c.Param("id"), req.Enabled, rate)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Error DSN key not found.")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_rate_limit", "Use a rate limit between 1 and 1,000,000 error items per minute.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the error DSN key.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"key": key})
}

func (h *handlers) deleteErrorKey(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	err := h.store.DeleteErrorKey(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Error DSN key not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the error DSN key.")
		return
	}
	c.Status(http.StatusNoContent)
}

func (h *handlers) listIssues(c *gin.Context) {
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		n, err := strconv.Atoi(raw)
		if err != nil || n < 1 || n > 100 {
			fail(c, http.StatusBadRequest, "invalid_limit", "Use a limit between 1 and 100.")
			return
		}
		limit = n
	}
	issues, next, err := h.store.ListIssues(c.Request.Context(), store.IssueFilter{
		Status: c.Query("status"), Environment: c.Query("environment"), Release: c.Query("release"),
		Level: c.Query("level"), Search: c.Query("search"), AssignedUserID: c.Query("assignedUserId"),
		Cursor: c.Query("cursor"), Limit: limit,
	})
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_cursor", "The pagination cursor is invalid.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list issues.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"issues": issues, "nextCursor": next})
}

func (h *handlers) getIssue(c *gin.Context) {
	issue, err := h.store.GetIssue(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Issue not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the issue.")
		return
	}
	events, err := h.store.ListErrorEvents(c.Request.Context(), issue.ID, 50)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load issue events.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"issue": issue, "events": events})
}

func (h *handlers) listIssueEvents(c *gin.Context) {
	issue, err := h.store.GetIssue(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Issue not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the issue.")
		return
	}
	limit := 50
	if raw := c.Query("limit"); raw != "" {
		if n, err := strconv.Atoi(raw); err == nil && n >= 1 && n <= 100 {
			limit = n
		}
	}
	events, err := h.store.ListErrorEvents(c.Request.Context(), issue.ID, limit)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list issue events.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"events": events})
}

type issueUpdateInput struct {
	Status               *string    `json:"status"`
	ResolvedInRelease    *string    `json:"resolvedInRelease"`
	ResolveInNextRelease *bool      `json:"resolveInNextRelease"`
	IgnoreUntil          *time.Time `json:"ignoreUntil"`
	ClearIgnoreUntil     bool       `json:"clearIgnoreUntil"`
	AssignedUserID       *string    `json:"assignedUserId"`
	ClearAssignee        bool       `json:"clearAssignee"`
}

func (h *handlers) updateIssue(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	var req issueUpdateInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send an issue status, assignee or ignore deadline.")
		return
	}
	if req.Status != nil {
		status := strings.TrimSpace(strings.ToLower(*req.Status))
		switch status {
		case "unresolved", "resolved", "ignored", "regressed":
			req.Status = &status
		default:
			fail(c, http.StatusBadRequest, "invalid_status", "Use unresolved, resolved, ignored or regressed.")
			return
		}
	}
	if req.AssignedUserID != nil && utf8.RuneCountInString(strings.TrimSpace(*req.AssignedUserID)) > 100 {
		fail(c, http.StatusBadRequest, "invalid_assignee", "That assignee id is too long.")
		return
	}
	update := store.IssueUpdate{
		Status: req.Status, ResolvedInRelease: req.ResolvedInRelease, ResolveInNextRelease: req.ResolveInNextRelease,
		IgnoreUntil: req.IgnoreUntil, ClearIgnoreUntil: req.ClearIgnoreUntil,
		AssignedUserID: req.AssignedUserID, ClearAssignee: req.ClearAssignee,
	}
	if update.Status == nil && update.IgnoreUntil != nil {
		ignored := "ignored"
		update.Status = &ignored
	}
	if update.Status != nil && *update.Status == "resolved" && update.ResolveInNextRelease == nil && update.ResolvedInRelease == nil {
		// plain resolve
	}
	issue, err := h.store.UpdateIssue(c.Request.Context(), c.Param("id"), update)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Issue not found.")
		return
	}
	if errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusBadRequest, "invalid_update", "Check the issue status, root cause deadline and assignee.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the issue.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"issue": issue})
}

func (h *handlers) listReleases(c *gin.Context) {
	releases, err := h.store.ListReleases(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list releases.")
		return
	}
	out := make([]gin.H, 0, len(releases))
	for _, rel := range releases {
		health, err := h.store.ReleaseHealth(c.Request.Context(), rel.Version)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load release health.")
			return
		}
		out = append(out, gin.H{"release": rel, "health": health})
	}
	c.JSON(http.StatusOK, gin.H{"releases": out})
}

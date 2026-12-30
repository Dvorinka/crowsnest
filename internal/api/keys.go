package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

var validScopes = map[string]bool{
	"domains:read": true, "domains:write": true,
	"monitors:read": true, "monitors:write": true,
	"incidents:read": true, "incidents:write": true,
	"calendar:read": true, "maintenance:read": true, "maintenance:write": true,
	"settings:read": true, "settings:write": true,
	"notifications:read": true, "notifications:write": true,
	"keys:read": true, "keys:write": true,
	"status:read": true, "status:write": true,
	"mcp:read": true, "mcp:write": true, "metrics:read": true, "metrics:write": true,
	"events:read": true, "events:write": true, "probes:write": true,
	"logs:read": true, "logs:write": true, "traces:read": true, "traces:write": true,
	"hosts:read": true, "hosts:write": true,
	"flags:read": true, "flags:write": true,
}

func apiKeyJSON(k store.APIKey) gin.H {
	var projectID any
	if k.ProjectID != "" {
		projectID = k.ProjectID
	}
	return gin.H{"id": k.ID, "name": k.Name, "prefix": k.Prefix, "scopes": k.Scopes, "projectId": projectID, "createdAt": k.CreatedAt, "lastUsedAt": k.LastUsedAt, "revokedAt": k.RevokedAt}
}

func (h *handlers) listAPIKeys(c *gin.Context) {
	keys, err := h.store.ListAPIKeys(c.Request.Context(), userOf(c).ID, workspaceOf(c))
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list API keys.")
		return
	}
	out := []gin.H{}
	for _, key := range keys {
		out = append(out, apiKeyJSON(key))
	}
	c.JSON(http.StatusOK, gin.H{"keys": out})
}

type apiKeyInput struct {
	Name      string          `json:"name"`
	Scopes    []string        `json:"scopes"`
	ProjectID json.RawMessage `json:"projectId"`
}

func (h *handlers) createAPIKey(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	var req apiKeyInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send name and scopes.")
		return
	}
	if strings.TrimSpace(req.Name) == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a key name up to 120 characters.")
		return
	}
	if len(req.Scopes) == 0 || len(req.Scopes) > len(validScopes) {
		fail(c, http.StatusBadRequest, "invalid_scopes", "Choose at least one valid scope.")
		return
	}
	seen := map[string]bool{}
	for _, scope := range req.Scopes {
		if !validScopes[scope] || seen[scope] {
			fail(c, http.StatusBadRequest, "invalid_scopes", "Choose valid, unique scopes.")
			return
		}
		seen[scope] = true
	}
	token, err := randomToken()
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the API key.")
		return
	}
	token = "cn_" + token
	prefix := token[:min(len(token), 12)]
	projectID := projectOf(c)
	var project *string
	if len(req.ProjectID) == 0 {
		// Existing clients omit projectId and retain the selected-project default.
		if projectID != "" {
			project = &projectID
		}
	} else {
		var requested string
		if err := json.Unmarshal(req.ProjectID, &requested); err != nil {
			fail(c, http.StatusBadRequest, "invalid_project", "Choose a project in your workspace, or null for a workspace-wide key.")
			return
		}
		requested = strings.TrimSpace(requested)
		if requested != "" {
			projectID = requested
			project = &projectID
		}
		// An explicit null or empty string creates a workspace-wide key.
	}
	key, err := h.store.CreateAPIKey(c.Request.Context(), userOf(c).ID, workspaceOf(c), project, strings.TrimSpace(req.Name), prefix, tokenHash(token), req.Scopes)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusBadRequest, "invalid_project", "Choose a project in your workspace.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the API key.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"key": apiKeyJSON(key), "token": token})
}

func (h *handlers) revokeAPIKey(c *gin.Context) {
	if !requireWorkspaceRole(c, "owner", "admin") {
		return
	}
	err := h.store.RevokeAPIKey(c.Request.Context(), userOf(c).ID, workspaceOf(c), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That API key does not exist or is already revoked.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not revoke the API key.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

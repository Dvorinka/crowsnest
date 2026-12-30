package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func projectModuleJSON(m store.ProjectModule) gin.H {
	out := gin.H{"module": m.Module, "enabled": m.Enabled, "settings": m.Settings}
	if m.RetentionDays != nil {
		out["retentionDays"] = *m.RetentionDays
	}
	return out
}

func (h *handlers) listProjectModules(c *gin.Context) {
	modules, err := h.store.ListProjectModules(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list project modules.")
		return
	}
	out := []gin.H{}
	for _, m := range modules {
		out = append(out, projectModuleJSON(m))
	}
	c.JSON(http.StatusOK, gin.H{"modules": out})
}

type projectModulePatch struct {
	Enabled       *bool            `json:"enabled"`
	Settings      *json.RawMessage `json:"settings"`
	RetentionDays *int             `json:"retentionDays"`
}

func validModule(module string) bool {
	switch module {
	case "uptime", "domains", "status_pages", "hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox", "flags":
		return true
	}
	return false
}

func (h *handlers) updateProjectModule(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	module := c.Param("module")
	if !validModule(module) {
		fail(c, http.StatusNotFound, "not_found", "That module does not exist.")
		return
	}
	_, err := h.store.ProjectModuleByModule(c.Request.Context(), module)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That module does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the module.")
		return
	}
	var req projectModulePatch
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the module fields to change.")
		return
	}
	if req.RetentionDays != nil && (*req.RetentionDays < 1 || *req.RetentionDays > 3650) {
		fail(c, http.StatusBadRequest, "invalid_retention", "Use retention between 1 and 3650 days.")
		return
	}
	if req.Settings != nil {
		if utf8.RuneCountInString(string(*req.Settings)) == 0 {
			fail(c, http.StatusBadRequest, "invalid_settings", "Settings must be a JSON object.")
			return
		}
		var v any
		if err := json.Unmarshal(*req.Settings, &v); err != nil {
			fail(c, http.StatusBadRequest, "invalid_settings", "Settings must be a JSON object.")
			return
		}
		if _, ok := v.(map[string]any); !ok {
			fail(c, http.StatusBadRequest, "invalid_settings", "Settings must be a JSON object.")
			return
		}
	}
	var settings json.RawMessage
	if req.Settings != nil {
		settings = *req.Settings
	}
	m, err := h.store.UpdateProjectModule(c.Request.Context(), module, req.Enabled, settings, req.RetentionDays)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the module.")
		return
	}
	h.ingestPerf.invalidateModule(projectOf(c), module)
	c.JSON(http.StatusOK, projectModuleJSON(m))
}

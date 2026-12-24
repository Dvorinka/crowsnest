package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/validate"
)

func statusPageJSON(p store.StatusPage) gin.H {
	var groups any
	_ = json.Unmarshal(p.Groups, &groups)
	if groups == nil {
		groups = []any{}
	}
	return gin.H{"id": p.ID, "slug": p.Slug, "title": p.Title, "groups": groups, "createdAt": p.CreatedAt, "updatedAt": p.UpdatedAt}
}

func (h *handlers) listStatusPages(c *gin.Context) {
	pages, err := h.store.ListStatusPages(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list status pages.")
		return
	}
	out := make([]gin.H, 0, len(pages))
	for _, p := range pages {
		out = append(out, statusPageJSON(p))
	}
	c.JSON(http.StatusOK, gin.H{"pages": out})
}

func (h *handlers) getStatusPageConfig(c *gin.Context) {
	p, err := h.store.StatusPageBySlug(c.Request.Context(), c.Param("slug"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return
	}
	c.JSON(http.StatusOK, statusPageJSON(p))
}

type statusPageInput struct {
	Title  string          `json:"title"`
	Groups json.RawMessage `json:"groups"`
}

func validStatusGroups(raw json.RawMessage) bool {
	var groups []struct {
		Name       string   `json:"name"`
		MonitorIDs []string `json:"monitorIds"`
	}
	if len(raw) == 0 {
		return false
	}
	if err := json.Unmarshal(raw, &groups); err != nil {
		return false
	}
	if len(groups) == 0 || len(groups) > 20 {
		return false
	}
	for _, group := range groups {
		if strings.TrimSpace(group.Name) == "" || len(group.MonitorIDs) == 0 || len(group.MonitorIDs) > 100 {
			return false
		}
	}
	return true
}

func (h *handlers) statusPageMonitorsInProject(c *gin.Context, raw json.RawMessage) bool {
	var groups []struct {
		MonitorIDs []string `json:"monitorIds"`
	}
	if err := json.Unmarshal(raw, &groups); err != nil {
		return false
	}
	for _, group := range groups {
		for _, monitorID := range group.MonitorIDs {
			if _, err := h.store.MonitorByID(c.Request.Context(), monitorID); err != nil {
				return false
			}
		}
	}
	return true
}

func (h *handlers) putStatusPageConfig(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	slug := c.Param("slug")
	if !validate.StatusSlug(slug) {
		fail(c, http.StatusBadRequest, "invalid_slug", "Use lowercase letters, digits and dashes, up to 63 characters.")
		return
	}
	var req statusPageInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send title and groups.")
		return
	}
	if strings.TrimSpace(req.Title) == "" || utf8.RuneCountInString(req.Title) > 160 {
		fail(c, http.StatusBadRequest, "invalid_title", "Enter a title up to 160 characters.")
		return
	}
	if !validStatusGroups(req.Groups) || !h.statusPageMonitorsInProject(c, req.Groups) {
		fail(c, http.StatusBadRequest, "invalid_groups", "Use groups with a name and at least one monitor id from this project.")
		return
	}
	p, err := h.store.UpsertStatusPage(c.Request.Context(), slug, strings.TrimSpace(req.Title), req.Groups)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not save the status page.")
		return
	}
	c.JSON(http.StatusOK, statusPageJSON(p))
}

func (h *handlers) publicStatusPage(c *gin.Context) {
	slug := c.Param("slug")
	projectID, err := h.store.ProjectIDForStatusPage(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return
	}
	if err := h.attachProjectByID(c, projectID); err != nil {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	enabled, err := h.moduleEnabled(c.Request.Context(), "status_pages")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return
	}
	if !enabled {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	p, err := h.store.StatusPageBySlug(c.Request.Context(), slug)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return
	}
	if !p.Published {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	allMonitors, err := h.store.ListMonitors(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load monitors.")
		return
	}
	monitorItems, err := h.monitorsJSON(c.Request.Context(), allMonitors)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble monitor data.")
		return
	}
	byID := make(map[string]store.Monitor, len(allMonitors))
	itemByID := make(map[string]gin.H, len(allMonitors))
	names := make(map[string]string, len(allMonitors))
	for i, m := range allMonitors {
		byID[m.ID] = m
		itemByID[m.ID] = monitorItems[i]
		names[m.ID] = m.Name
	}
	now := time.Now()
	var groups []struct {
		Name       string   `json:"name"`
		MonitorIDs []string `json:"monitorIds"`
	}
	_ = json.Unmarshal(p.Groups, &groups)
	outGroups := []gin.H{}
	for _, group := range groups {
		monitors := []gin.H{}
		for _, monitorID := range group.MonitorIDs {
			m, ok := byID[monitorID]
			if !ok {
				continue
			}
			item := itemByID[monitorID]
			inMaintenance, _ := h.store.MonitorInMaintenanceForStatusPage(c.Request.Context(), m.ID, p.ID, now)
			monitors = append(monitors, gin.H{
				"id": m.ID, "name": m.Name, "type": m.Type, "status": m.Status,
				"uptime": item["uptime"], "history": item["history"], "avgMs": item["avgMs"], "lastCheckAt": m.LastCheckAt,
				"maintenance": inMaintenance,
			})
		}
		outGroups = append(outGroups, gin.H{"name": group.Name, "monitors": monitors})
	}
	incidents, err := h.store.ListIncidents(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load incidents.")
		return
	}
	incidentOut := []gin.H{}
	for _, incident := range incidents {
		incidentOut = append(incidentOut, incidentJSON(incident, names[incident.MonitorID]))
	}
	c.JSON(http.StatusOK, gin.H{"slug": p.Slug, "title": p.Title, "groups": outGroups, "incidents": incidentOut, "updatedAt": p.UpdatedAt})
}

package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

var statusSlugPattern = regexp.MustCompile(`^[a-z0-9-]{1,63}$`)

func statusPageJSON(p store.StatusPage) gin.H {
	var groups any
	_ = json.Unmarshal(p.Groups, &groups)
	if groups == nil {
		groups = []any{}
	}
	return gin.H{"id": p.ID, "slug": p.Slug, "title": p.Title, "groups": groups, "createdAt": p.CreatedAt, "updatedAt": p.UpdatedAt}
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

func (h *handlers) putStatusPageConfig(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	slug := c.Param("slug")
	if !statusSlugPattern.MatchString(slug) {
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
	if !validStatusGroups(req.Groups) {
		fail(c, http.StatusBadRequest, "invalid_groups", "Use groups with a name and at least one monitor id.")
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
	p, err := h.store.StatusPageBySlug(c.Request.Context(), c.Param("slug"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That status page does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the status page.")
		return
	}
	var groups []struct {
		Name       string   `json:"name"`
		MonitorIDs []string `json:"monitorIds"`
	}
	_ = json.Unmarshal(p.Groups, &groups)
	outGroups := []gin.H{}
	for _, group := range groups {
		monitors := []gin.H{}
		for _, monitorID := range group.MonitorIDs {
			m, err := h.store.MonitorByID(c.Request.Context(), monitorID)
			if err != nil {
				continue
			}
			item, err := h.monitorJSON(c.Request.Context(), m)
			if err != nil {
				continue
			}
			inMaintenance, _ := h.store.MonitorInMaintenance(c.Request.Context(), m.ID, time.Now())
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
	monitors, _ := h.store.ListMonitors(c.Request.Context())
	names := map[string]string{}
	for _, m := range monitors {
		names[m.ID] = m.Name
	}
	incidentOut := []gin.H{}
	for _, incident := range incidents {
		incidentOut = append(incidentOut, incidentJSON(incident, names[incident.MonitorID]))
	}
	c.JSON(http.StatusOK, gin.H{"slug": p.Slug, "title": p.Title, "groups": outGroups, "incidents": incidentOut, "updatedAt": p.UpdatedAt})
}

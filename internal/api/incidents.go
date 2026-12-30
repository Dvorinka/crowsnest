package api

import (
	"errors"
	"net/http"
	"strings"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

func (h *handlers) listIncidents(c *gin.Context) {
	incidents, err := h.store.ListIncidents(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list incidents.")
		return
	}
	monitors, err := h.store.ListMonitors(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load monitors.")
		return
	}
	names := map[string]string{}
	for _, m := range monitors {
		names[m.ID] = m.Name
	}
	out := []gin.H{}
	for _, incident := range incidents {
		out = append(out, incidentJSON(incident, names[incident.MonitorID]))
	}
	c.JSON(http.StatusOK, gin.H{"incidents": out})
}

func (h *handlers) incidentByParam(c *gin.Context) (store.Incident, bool) {
	incident, err := h.store.IncidentByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That incident does not exist.")
		return store.Incident{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the incident.")
		return store.Incident{}, false
	}
	return incident, true
}

func (h *handlers) getIncident(c *gin.Context) {
	incident, ok := h.incidentByParam(c)
	if !ok {
		return
	}
	monitor, _ := h.store.MonitorByID(c.Request.Context(), incident.MonitorID)
	events, err := h.store.IncidentEvents(c.Request.Context(), incident.ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the incident timeline.")
		return
	}
	out := []gin.H{}
	for _, event := range events {
		out = append(out, gin.H{"id": event.ID, "text": event.Text, "createdAt": event.CreatedAt})
	}
	c.JSON(http.StatusOK, gin.H{"incident": incidentJSON(incident, monitor.Name), "events": out})
}

type incidentEventInput struct {
	Text string `json:"text"`
}

func (h *handlers) addIncidentEvent(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	incident, ok := h.incidentByParam(c)
	if !ok {
		return
	}
	var req incidentEventInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send text for the timeline note.")
		return
	}
	req.Text = strings.TrimSpace(req.Text)
	if req.Text == "" || utf8.RuneCountInString(req.Text) > 2000 {
		fail(c, http.StatusBadRequest, "invalid_text", "Enter a note up to 2000 characters.")
		return
	}
	if err := h.store.AddIncidentEvent(c.Request.Context(), incident.ID, req.Text); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not add the note.")
		return
	}
	_ = statusPageNotifierFor(h).NotifyIncident(c.Request.Context(), incident.MonitorID, incident.ID,
		"incident_update", incident.Title, req.Text)
	c.JSON(http.StatusCreated, gin.H{"ok": true})
}

package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

func (h *handlers) bootstrap(c *gin.Context) {
	settings, err := h.store.Settings(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load settings.")
		return
	}
	domains, err := h.store.ListDomains(c.Request.Context(), false)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list domains.")
		return
	}
	domainOut := make([]gin.H, 0, len(domains))
	for _, d := range domains {
		item, err := h.domainSummary(c.Request.Context(), d)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble domain data.")
			return
		}
		domainOut = append(domainOut, item)
	}
	monitors, err := h.store.ListMonitors(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list monitors.")
		return
	}
	monitorOut := make([]gin.H, 0, len(monitors))
	for _, m := range monitors {
		item, err := h.monitorJSON(c.Request.Context(), m)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble monitor data.")
			return
		}
		monitorOut = append(monitorOut, item)
	}
	incidents, err := h.store.ListIncidents(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list incidents.")
		return
	}
	names := map[string]string{}
	for _, m := range monitors {
		names[m.ID] = m.Name
	}
	incidentOut := []gin.H{}
	for _, incident := range incidents {
		incidentOut = append(incidentOut, incidentJSON(incident, names[incident.MonitorID]))
	}
	events, err := h.calendarEvents(c)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble calendar events.")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"user": publicUser(userOf(c)), "settings": settingsJSON(settings), "domains": domainOut,
		"monitors": monitorOut, "incidents": incidentOut, "events": events,
	})
}

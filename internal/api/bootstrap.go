package api

import (
	"net/http"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/health"
)

func (h *handlers) bootstrap(c *gin.Context) {
	ctx := c.Request.Context()
	settings, err := h.store.Settings(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load settings.")
		return
	}
	domains, err := h.store.ListDomains(ctx, false)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list domains.")
		return
	}
	domainOut := make([]gin.H, 0, len(domains))
	for _, d := range domains {
		item, err := h.domainSummary(ctx, d)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble domain data.")
			return
		}
		domainOut = append(domainOut, item)
	}
	monitors, err := h.store.ListMonitors(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list monitors.")
		return
	}
	monitorOut := make([]gin.H, 0, len(monitors))
	for _, m := range monitors {
		item, err := h.monitorJSON(ctx, m)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble monitor data.")
			return
		}
		monitorOut = append(monitorOut, item)
	}
	incidents, err := h.store.ListIncidents(ctx)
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
	modules, err := h.store.ListProjectModules(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list project modules.")
		return
	}
	moduleOut := make([]gin.H, 0, len(modules))
	for _, m := range modules {
		moduleOut = append(moduleOut, projectModuleJSON(m))
	}
	hosts, err := h.store.ListHosts(ctx, "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list hosts.")
		return
	}
	counts, err := h.store.HostContainerCounts(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not count host containers.")
		return
	}
	hostOut := make([]gin.H, 0, len(hosts))
	for _, host := range hosts {
		hostOut = append(hostOut, hostJSONWithContainerCount(host, counts[host.ID]))
	}
	preferences, err := h.loadPreferences(ctx, userOf(c).ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load preferences.")
		return
	}
	healthSummary, err := health.Collect(ctx, h.store.ForProject(projectOf(c)), projectOf(c), time.Now())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not compute project health.")
		return
	}
	c.JSON(http.StatusOK, gin.H{
		"user": publicUser(userOf(c)), "settings": settingsJSON(settings), "domains": domainOut,
		"monitors": monitorOut, "incidents": incidentOut, "events": events,
		"hosts": hostOut, "projectModules": moduleOut, "preferences": preferences, "health": healthSummary,
	})
}

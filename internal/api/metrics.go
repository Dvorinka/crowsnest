package api

import (
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"
)

// metricsHandler serves Prometheus text at /metrics. It sits outside the
// JSON API: scrapers authenticate with an API key (settings:read scope) as a
// Bearer token, so counts are never public.
func (h *handlers) metricsHandler(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	if !strings.HasPrefix(auth, "Bearer cn_") {
		c.Data(http.StatusUnauthorized, "text/plain; charset=utf-8", []byte("metrics requires an API key with the settings:read scope\n"))
		return
	}
	key, err := h.store.AuthenticateAPIKey(c.Request.Context(), tokenHash(strings.TrimPrefix(auth, "Bearer ")))
	if err != nil || !scopeAllowed(key.Scopes, "settings:read") {
		c.Data(http.StatusUnauthorized, "text/plain; charset=utf-8", []byte("metrics requires an API key with the settings:read scope\n"))
		return
	}
	m, err := h.store.Metrics(c.Request.Context())
	if err != nil {
		c.Data(http.StatusServiceUnavailable, "text/plain; charset=utf-8", []byte("metrics unavailable\n"))
		return
	}
	var b strings.Builder
	gauge := func(name, help string, value int) {
		fmt.Fprintf(&b, "# HELP %s %s\n# TYPE %s gauge\n%s %d\n", name, help, name, name, value)
	}
	fmt.Fprintf(&b, "# HELP crowsnest_info Build and version info\n# TYPE crowsnest_info gauge\ncrowsnest_info{version=%q} 1\n", h.version)
	gauge("crowsnest_domains_tracked", "Domains under tracking (not archived)", m.Domains)
	gauge("crowsnest_domains_archived", "Archived domains", m.DomainsArchived)
	gauge("crowsnest_monitors_up", "Monitors currently up", m.MonitorsUp)
	gauge("crowsnest_monitors_down", "Monitors currently down", m.MonitorsDown)
	gauge("crowsnest_monitors_degraded", "Monitors currently degraded", m.MonitorsDegraded)
	gauge("crowsnest_monitors_paused", "Monitors paused", m.MonitorsPaused)
	gauge("crowsnest_incidents_open", "Open incidents", m.IncidentsOpen)
	gauge("crowsnest_jobs_pending", "Jobs waiting to run", m.JobsPending)
	gauge("crowsnest_jobs_exhausted", "Jobs that used all attempts without completing", m.JobsFailed)
	gauge("crowsnest_notifications_pending", "Queued notifications", m.NotificationsPending)
	gauge("crowsnest_checks_24h", "Monitor checks in the last 24 hours", m.Checks24h)
	gauge("crowsnest_users", "User accounts", m.Users)
	c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(b.String()))
}

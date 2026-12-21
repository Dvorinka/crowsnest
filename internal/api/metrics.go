package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// metricsHandler serves Prometheus text at /metrics. It sits outside the
// JSON API: scrapers authenticate with an API key (metrics:read scope) as a
// Bearer token, so counts are never public.
func (h *handlers) metricsHandler(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	if !strings.HasPrefix(auth, "Bearer cn_") {
		c.Data(http.StatusUnauthorized, "text/plain; charset=utf-8", []byte("metrics requires an API key with the metrics:read scope\n"))
		return
	}
	key, err := h.store.AuthenticateAPIKey(c.Request.Context(), tokenHash(strings.TrimPrefix(auth, "Bearer ")))
	if errors.Is(err, store.ErrNotFound) {
		c.Data(http.StatusUnauthorized, "text/plain; charset=utf-8", []byte("metrics requires a valid API key\n"))
		return
	}
	if err != nil {
		c.Data(http.StatusServiceUnavailable, "text/plain; charset=utf-8", []byte("metrics authentication unavailable\n"))
		return
	}
	if !scopeAllowed(key.Scopes, "metrics:read") {
		c.Data(http.StatusForbidden, "text/plain; charset=utf-8", []byte("metrics requires the metrics:read scope\n"))
		return
	}
	u, err := h.store.UserByID(c.Request.Context(), key.UserID)
	if err != nil {
		c.Data(http.StatusUnauthorized, "text/plain; charset=utf-8", []byte("metrics requires a valid API key\n"))
		return
	}
	project, err := h.store.ResolveProject(c.Request.Context(), u, "", &key)
	if err != nil {
		c.Data(http.StatusForbidden, "text/plain; charset=utf-8", []byte("metrics project is not accessible\n"))
		return
	}
	setResolvedProject(c, project)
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
	gauge("crowsnest_jobs_exhausted", "Jobs that exhausted all attempts", m.JobsFailed)
	gauge("crowsnest_notifications_pending", "Queued notifications", m.NotificationsPending)
	gauge("crowsnest_checks_24h", "Monitor checks in the last 24 hours", m.Checks24h)
	gauge("crowsnest_users", "User accounts", m.Users)
	c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(b.String()))
}

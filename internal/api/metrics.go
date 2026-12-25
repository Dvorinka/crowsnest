package api

import (
	"errors"
	"fmt"
	"net/http"
	"strings"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/store"
)

// metricsHandler serves Prometheus text at /metrics for scrapers (Bearer cn_
// token with metrics:read scope), or the embedded SPA HTML shell when a browser
// navigates directly to /metrics without an Authorization header.
func (h *handlers) metricsHandler(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	if auth == "" && strings.Contains(c.GetHeader("Accept"), "text/html") && h.webFS != nil {
		serveIndex(c, h.webFS)
		return
	}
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
	if enabled, err := h.moduleEnabled(c.Request.Context(), "metrics"); err != nil || !enabled {
		c.Data(http.StatusForbidden, "text/plain; charset=utf-8", []byte("metrics module is disabled for this project\n"))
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
	gauge("crowsnest_jobs_exhausted", "Jobs that exhausted all attempts", m.JobsFailed)
	gauge("crowsnest_notifications_pending", "Queued notifications", m.NotificationsPending)
	gauge("crowsnest_checks_24h", "Monitor checks in the last 24 hours", m.Checks24h)
	gauge("crowsnest_users", "User accounts", m.Users)
	if st, ok := h.combinedSpoolStats(); ok {
		fmt.Fprintf(&b, "# HELP crowsnest_spool_accepted_total Batches accepted into the local spool\n# TYPE crowsnest_spool_accepted_total counter\ncrowsnest_spool_accepted_total %d\n", st.Accepted)
		fmt.Fprintf(&b, "# HELP crowsnest_spool_dropped_total Batches rejected or dropped by the local spool\n# TYPE crowsnest_spool_dropped_total counter\ncrowsnest_spool_dropped_total %d\n", st.Dropped)
		fmt.Fprintf(&b, "# HELP crowsnest_spool_drained_total Batches drained from the local spool into Postgres\n# TYPE crowsnest_spool_drained_total counter\ncrowsnest_spool_drained_total %d\n", st.Drained)
		gauge("crowsnest_spool_pending_bytes", "Pending bytes in the local spool", int(st.PendingBytes))
		gauge("crowsnest_spool_segments", "Active spool segment files", st.Segments)
	}
	if h.metrics != nil {
		ms := h.metrics.Stats()
		gauge("crowsnest_metrics_active_series", "Active series in the embedded TSDB", int(ms.ActiveSeries))
		fmt.Fprintf(&b, "# HELP crowsnest_metrics_dropped_series_total Series dropped due to per-metric cardinality limit\n# TYPE crowsnest_metrics_dropped_series_total counter\ncrowsnest_metrics_dropped_series_total %d\n", ms.DroppedSeries)
	}
	h.flushIngestStats(c.Request.Context())
	if stats, err := h.store.ListIngestSourceStats(c.Request.Context()); err == nil && len(stats) > 0 {
		fmt.Fprintf(&b, "# HELP crowsnest_ingest_accepted_total Accepted ingest events by source\n# TYPE crowsnest_ingest_accepted_total counter\n")
		for _, s := range stats {
			fmt.Fprintf(&b, "crowsnest_ingest_accepted_total{source=%q} %d\n", s.Source, s.AcceptedCount)
		}
		fmt.Fprintf(&b, "# HELP crowsnest_ingest_dropped_total Dropped ingest events by source\n# TYPE crowsnest_ingest_dropped_total counter\n")
		for _, s := range stats {
			fmt.Fprintf(&b, "crowsnest_ingest_dropped_total{source=%q} %d\n", s.Source, s.DroppedCount)
		}
	}
	c.Data(http.StatusOK, "text/plain; version=0.0.4; charset=utf-8", []byte(b.String()))
}

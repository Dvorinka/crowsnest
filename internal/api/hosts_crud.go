package api

import (
	"encoding/json"
	"errors"
	"net/http"
	"strconv"
	"strings"
	"time"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

// listHosts returns hosts for the current project.
func (h *handlers) listHosts(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(projectOf(c))
	source := c.Query("source")
	hosts, err := st.ListHosts(ctx, source)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list hosts.")
		return
	}
	counts, err := st.HostContainerCounts(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not count host containers.")
		return
	}
	out := make([]gin.H, 0, len(hosts))
	for _, host := range hosts {
		out = append(out, hostJSONWithContainerCount(host, counts[host.ID]))
	}
	c.JSON(http.StatusOK, gin.H{"hosts": out, "summary": gin.H{}})
}

// createHost registers a host and returns a one-time agent token.
func (h *handlers) createHost(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	ctx := c.Request.Context()
	var in store.HostInput
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send a host name.")
		return
	}
	if in.Name == "" {
		fail(c, http.StatusBadRequest, "invalid_json", "Host name is required.")
		return
	}
	st := h.store.ForProject(projectOf(c))
	host, token, err := st.CreateHost(ctx, "", in)
	if err != nil {
		if strings.Contains(err.Error(), "already exists") {
			fail(c, http.StatusConflict, "already_exists", "A host with that name already exists in this project.")
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create host.")
		return
	}
	if h.entities != nil {
		attrs, _ := json.Marshal(map[string]any{"hostname": host.Hostname, "role": host.Role, "source": in.Source})
		if _, err := h.entities.UpsertEntity(ctx, host.EntityID, "host", host.Name, host.Name, attrs); err != nil {
			h.log.Warn("host entity upsert failed", "host", host.ID, "error", err)
		}
	}
	c.JSON(http.StatusCreated, gin.H{
		"host":           hostJSON(ctx, st, h.entities, host),
		"token":          token,
		"installCommand": h.installCommand(c, token),
	})
}

// getHost returns one host by id.
func (h *handlers) getHost(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(projectOf(c))
	host, err := st.GetHost(ctx, c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That host does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the host.")
		return
	}
	containers, err := st.ListHostContainers(ctx, host.ID)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load host containers.")
		return
	}
	containerItems := make([]gin.H, 0, len(containers))
	for _, container := range containers {
		containerItems = append(containerItems, containerJSON(container))
	}
	series := map[string][]hostSeriesPoint{
		"cpu": {}, "mem": {}, "io": {}, "disk": {},
	}
	if h.metrics != nil {
		if host.Source == "proxmox" {
			guests, _ := st.ListProxmoxGuests(ctx, "")
			for _, g := range guests {
				if g.HostID == nil || *g.HostID != host.ID {
					continue
				}
				for _, metric := range []string{"cpu", "mem", "io", "disk"} {
					expr, ok := proxmoxGuestMetricExpr(metric, g.ConnectionID, g.VMID)
					if !ok {
						continue
					}
					series[metric] = h.queryExprSeries(ctx, host.ProjectID, expr, "", 6*time.Hour, 5*time.Minute)
				}
				break
			}
		} else {
			for _, metric := range []string{"cpu", "mem", "io", "disk"} {
				series[metric] = h.queryHostSeries(ctx, host.ProjectID, host.ID, metric, 6*time.Hour, 5*time.Minute)
			}
		}
	}
	c.JSON(http.StatusOK, gin.H{
		"host":       hostJSON(ctx, st, h.entities, host),
		"containers": containerItems,
		"series":     series,
	})
}

// updateHost updates mutable fields on a host.
func (h *handlers) updateHost(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	ctx := c.Request.Context()
	var in store.HostPatch
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send valid host fields.")
		return
	}
	st := h.store.ForProject(projectOf(c))
	host, err := st.UpdateHost(ctx, c.Param("id"), in)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That host does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the host.")
		return
	}
	c.JSON(http.StatusOK, hostJSON(ctx, st, h.entities, host))
}

// deleteHost removes a host registration.
func (h *handlers) deleteHost(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	ctx := c.Request.Context()
	st := h.store.ForProject(projectOf(c))
	if err := st.DeleteHost(ctx, c.Param("id")); errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That host does not exist.")
		return
	} else if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the host.")
		return
	}
	h.closeAgentSessions(c.Param("id"))
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// rotateHostToken rotates a host agent token and returns updated install commands.
func (h *handlers) rotateHostToken(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	ctx := c.Request.Context()
	st := h.store.ForProject(projectOf(c))
	host, token, err := st.RotateHostToken(ctx, c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That host does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not rotate host token.")
		return
	}
	h.closeAgentSessions(host.ID)
	c.JSON(http.StatusOK, gin.H{
		"host":           hostJSON(ctx, st, h.entities, host),
		"token":          token,
		"installCommand": h.installCommand(c, token),
	})
}

// listHostContainers returns containers reported by hosts.
func (h *handlers) listHostContainers(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(projectOf(c))
	hostID := c.Query("hostId")
	var containers []*store.HostContainer
	var err error
	if hostID == "" {
		hosts, hErr := st.ListHosts(ctx, "")
		if hErr != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list hosts.")
			return
		}
		for _, host := range hosts {
			cs, cErr := st.ListHostContainers(ctx, host.ID)
			if cErr != nil {
				err = cErr
				break
			}
			containers = append(containers, cs...)
		}
	} else {
		if _, getErr := st.GetHost(ctx, hostID); errors.Is(getErr, store.ErrNotFound) {
			fail(c, http.StatusNotFound, "not_found", "That host does not exist.")
			return
		} else if getErr != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the host.")
			return
		}
		containers, err = st.ListHostContainers(ctx, hostID)
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list containers.")
		return
	}
	out := make([]gin.H, 0, len(containers))
	for _, ctr := range containers {
		out = append(out, containerJSON(ctr))
	}
	c.JSON(http.StatusOK, gin.H{"containers": out})
}

// getHostsHeatmap returns real host points only. Before TSDB history lands
// (A4), the latest stored metric is the single real point at the newest bucket
// and every earlier bucket is null, so the chart shows gaps rather than copies.
func (h *handlers) getHostsHeatmap(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(projectOf(c))
	hosts, err := st.ListHosts(ctx, "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list hosts.")
		return
	}
	metric := c.DefaultQuery("metric", "cpu")
	metricKey, ok := map[string]string{"cpu": "cpuPct", "mem": "memPct", "io": "cpuIOWaitPct"}[metric]
	if !ok {
		fail(c, http.StatusBadRequest, "invalid_metric", "Metric must be cpu, mem or io.")
		return
	}
	hours := 6
	if raw := c.Query("hours"); raw != "" {
		parsed, err := strconv.Atoi(raw)
		if err != nil || parsed < 1 || parsed > 168 {
			fail(c, http.StatusBadRequest, "invalid_hours", "hours must be between 1 and 168.")
			return
		}
		hours = parsed
	}
	const stepSeconds = 300
	buckets := hours * 3600 / stepSeconds
	now := time.Now().UTC().Truncate(time.Second)
	start := now.Add(-time.Duration(hours) * time.Hour)
	tsdbValues := map[string][]*float64{}
	if h.metrics != nil && buckets > 0 {
		if expr, ok := hostMetricExpr(metric, ""); ok {
			if payload, err := h.metrics.RangeQueryPayload(ctx, projectOf(c), expr, start, now, time.Duration(stepSeconds)*time.Second); err == nil {
				tsdbValues = parseSeriesGrid(payload.Result, start.Unix(), stepSeconds, buckets)
			}
		}
	}
	rows := make([]gin.H, 0, len(hosts))
	for _, host := range hosts {
		var value *float64
		if len(host.LatestMetrics) > 0 {
			var m map[string]any
			if err := json.Unmarshal(host.LatestMetrics, &m); err == nil {
				if v, ok := m[metricKey].(float64); ok {
					value = &v
				}
			}
		}
		values := tsdbValues[host.ID]
		if values == nil {
			values = make([]*float64, buckets)
			if value != nil && buckets > 0 {
				values[buckets-1] = value
			}
		} else {
			for i := len(values) - 1; i >= 0; i-- {
				if values[i] != nil {
					value = values[i]
					break
				}
			}
		}
		status := host.Status
		if status == "" {
			status = "pending"
		}
		rows = append(rows, gin.H{
			"id":     host.ID,
			"name":   host.Name,
			"role":   host.Role,
			"status": status,
			"values": values,
			"now":    value,
		})
	}
	c.JSON(http.StatusOK, gin.H{
		"metric":      metric,
		"hours":       hours,
		"stepSeconds": stepSeconds,
		"start":       start.Unix(),
		"rows":        rows,
	})
}

var defaultHostAlertRules = work.DefaultHostAlertRules()

func (h *handlers) installDefaultHostAlerts(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	ctx := c.Request.Context()
	existing, err := h.store.ListMetricAlertRules(ctx)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load metric alert rules.")
		return
	}
	byName := make(map[string]bool, len(existing))
	for _, rule := range existing {
		byName[rule.Name] = true
	}
	created := 0
	existingCount := 0
	rules := make([]store.MetricAlertRule, 0, len(defaultHostAlertRules))
	for _, def := range defaultHostAlertRules {
		if byName[def.Name] {
			existingCount++
			for _, rule := range existing {
				if rule.Name == def.Name {
					rules = append(rules, rule)
					break
				}
			}
			continue
		}
		if _, err := metrics.ParseExpr(def.Expr); err != nil {
			fail(c, http.StatusInternalServerError, "invalid_default", "A default host rule is invalid: "+err.Error())
			return
		}
		def.Enabled = true
		rule, err := h.store.CreateMetricAlertRule(ctx, def)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not install default host alert rules.")
			return
		}
		created++
		rules = append(rules, rule)
	}
	c.JSON(http.StatusOK, gin.H{"created": created, "existing": existingCount, "rules": rules})
}

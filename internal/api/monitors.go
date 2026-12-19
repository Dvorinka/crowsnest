package api

import (
	"encoding/json"
	"errors"
	"net"
	"net/http"
	"net/netip"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/gin-gonic/gin"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/probe"
	"github.com/Dvorinka/crowsnest/internal/store"
)

type monitorInput struct {
	Regions         []string `json:"regions"`
	MinRegions      int      `json:"minRegions"`
	RequiredRegions int      `json:"requiredRegions"`

	Name            string          `json:"name"`
	Type            string          `json:"type"`
	Target          string          `json:"target"`
	DomainName      string          `json:"domainName"`
	IntervalSeconds int             `json:"intervalSeconds"`
	TimeoutSeconds  int             `json:"timeoutSeconds"`
	Retries         int             `json:"retries"`
	Config          json.RawMessage `json:"config"`
}

func validMonitorType(t string) bool {
	switch t {
	case "http", "keyword", "json", "tcp", "ping", "dns", "tls", "push", "websocket", "smtp", "postgres", "mysql", "redis", "grpc", "mqtt":
		return true
	default:
		return false
	}
}

func validateMonitorTarget(typ, target string) bool {
	target = strings.TrimSpace(target)
	if target == "" || utf8.RuneCountInString(target) > 2048 || strings.ContainsAny(target, "\r\n") {
		return false
	}
	switch typ {
	case "http", "keyword", "json":
		u, err := url.Parse(target)
		return err == nil && (u.Scheme == "http" || u.Scheme == "https") && u.Hostname() != ""
	case "postgres", "mysql", "redis", "mqtt":
		return check.ValidProfileName(target)
	case "grpc":
		return check.ValidGRPCTarget(target)
	case "websocket":
		u, err := url.Parse(target)
		return err == nil && (u.Scheme == "ws" || u.Scheme == "wss") && u.Hostname() != "" && u.User == nil && u.Fragment == ""
	case "smtp":
		if strings.ContainsAny(target, " /?#@\t") {
			return false
		}
		if host, rawPort, err := net.SplitHostPort(target); err == nil {
			port, err := strconv.Atoi(rawPort)
			return host != "" && err == nil && port > 0 && port <= 65535
		}
		if strings.ContainsAny(target, ":[]") {
			_, err := netip.ParseAddr(strings.Trim(target, "[]"))
			return err == nil
		}
		return true
	case "push":
		return true
	default:
		return !strings.ContainsAny(target, " \t")
	}
}

func regionSettings(c *gin.Context, monitorType string, regions []string, minRegions, required int) (string, bool) {
	seen := make(map[string]bool, len(regions))
	for _, region := range regions {
		if !probe.ValidLabel(region) || seen[region] {
			fail(c, http.StatusBadRequest, "invalid_regions", "Choose distinct region labels using lowercase letters, digits and hyphens.")
			return "", false
		}
		seen[region] = true
	}
	if len(regions) == 0 {
		if minRegions == 1 && required == 1 {
			return "", true
		}
		fail(c, http.StatusBadRequest, "invalid_regions", "Local checks use a quorum of one.")
		return "", false
	}
	if monitorType == "push" || len(regions) > 16 || minRegions < 1 || minRegions > len(regions) || required < 1 || required > len(regions) {
		fail(c, http.StatusBadRequest, "invalid_regions", "Choose up to 16 regions for a non-push monitor and quorum settings within that count.")
		return "", false
	}
	regions = slices.Clone(regions)
	slices.Sort(regions)
	return strings.Join(regions, ","), true
}

func monitorConfig(raw json.RawMessage) json.RawMessage {
	if len(raw) == 0 || string(raw) == "null" {
		return json.RawMessage(`{}`)
	}
	var v any
	if err := json.Unmarshal(raw, &v); err != nil {
		return nil
	}
	if _, ok := v.(map[string]any); !ok {
		return nil
	}
	return raw
}

func (h *handlers) monitorByParam(c *gin.Context) (store.Monitor, bool) {
	m, err := h.store.MonitorByID(c.Request.Context(), c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That monitor does not exist.")
		return store.Monitor{}, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the monitor.")
		return store.Monitor{}, false
	}
	return m, true
}

func (h *handlers) domainIDForName(c *gin.Context, name string) (*string, bool) {
	if strings.TrimSpace(name) == "" {
		return nil, true
	}
	d, err := h.store.DomainByName(c.Request.Context(), strings.ToLower(strings.TrimSpace(name)))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusBadRequest, "unknown_domain", "Linked domainName must already be tracked.")
		return nil, false
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the linked domain.")
		return nil, false
	}
	return &d.ID, true
}

func (h *handlers) listMonitors(c *gin.Context) {
	monitors, err := h.store.ListMonitors(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list monitors.")
		return
	}
	out := make([]gin.H, 0, len(monitors))
	for _, m := range monitors {
		item, err := h.monitorJSON(c.Request.Context(), m)
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble monitor data.")
			return
		}
		out = append(out, item)
	}
	c.JSON(http.StatusOK, gin.H{"monitors": out})
}

func (h *handlers) createMonitor(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	var req monitorInput
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the monitor fields as JSON.")
		return
	}
	req.Type = strings.ToLower(strings.TrimSpace(req.Type))
	if strings.TrimSpace(req.Name) == "" || utf8.RuneCountInString(req.Name) > 120 {
		fail(c, http.StatusBadRequest, "invalid_name", "Enter a monitor name up to 120 characters.")
		return
	}
	if !validMonitorType(req.Type) {
		fail(c, http.StatusBadRequest, "invalid_type", "Use a supported monitor type.")
		return
	}
	if !validateMonitorTarget(req.Type, req.Target) {
		fail(c, http.StatusBadRequest, "invalid_target", "Enter a valid target for this monitor type.")
		return
	}
	if req.IntervalSeconds < 5 || req.IntervalSeconds > 86400 {
		fail(c, http.StatusBadRequest, "invalid_interval", "Use an interval between 5 seconds and 24 hours.")
		return
	}
	if req.TimeoutSeconds == 0 {
		req.TimeoutSeconds = 10
	}
	if req.TimeoutSeconds < 1 || req.TimeoutSeconds > 120 {
		fail(c, http.StatusBadRequest, "invalid_timeout", "Use a timeout between 1 and 120 seconds.")
		return
	}
	if req.Retries < 0 || req.Retries > 10 {
		fail(c, http.StatusBadRequest, "invalid_retries", "Use between 0 and 10 retries.")
		return
	}
	config := monitorConfig(req.Config)
	if config == nil {
		fail(c, http.StatusBadRequest, "invalid_config", "Monitor config must be a JSON object.")
		return
	}
	if req.Type == "push" {
		var obj map[string]any
		_ = json.Unmarshal(config, &obj)
		if obj == nil {
			obj = map[string]any{}
		}
		if obj["pushToken"] == nil || obj["pushToken"] == "" {
			token, err := randomToken()
			if err != nil {
				fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the push token.")
				return
			}
			obj["pushToken"] = token
			config, _ = json.Marshal(obj)
		}
	}
	domainID, ok := h.domainIDForName(c, req.DomainName)
	if !ok {
		return
	}
	if req.MinRegions == 0 {
		req.MinRegions = 1
	}
	if req.RequiredRegions == 0 {
		req.RequiredRegions = 1
	}
	region, ok := regionSettings(c, req.Type, req.Regions, req.MinRegions, req.RequiredRegions)
	if !ok {
		return
	}
	m, err := h.store.CreateMonitor(c.Request.Context(), store.Monitor{
		Name: strings.TrimSpace(req.Name), Type: req.Type, Target: strings.TrimSpace(req.Target), DomainID: domainID,
		IntervalSeconds: req.IntervalSeconds, TimeoutSeconds: req.TimeoutSeconds, Retries: req.Retries, Config: config,
		Region: region, MinRegions: req.MinRegions, RequiredRegions: req.RequiredRegions,
	})
	if err != nil {
		h.log.ErrorContext(c.Request.Context(), "create monitor", "error", err)
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create the monitor.")
		return
	}
	if h.queue != nil && m.Region == "" {
		_ = h.queue.Enqueue(c.Request.Context(), "monitor.check", map[string]string{"monitor_id": m.ID}, time.Now(), 3)
	}
	item, err := h.monitorJSON(c.Request.Context(), m)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Monitor created but could not be assembled.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{"monitor": item})
}

func (h *handlers) getMonitor(c *gin.Context) {
	m, ok := h.monitorByParam(c)
	if !ok {
		return
	}
	item, err := h.monitorJSON(c.Request.Context(), m)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not assemble monitor data.")
		return
	}
	results, err := h.store.RecentCheckResults(c.Request.Context(), m.ID, 100)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load check results.")
		return
	}
	resultOut := []gin.H{}
	for _, r := range results {
		resultOut = append(resultOut, checkResultJSON(r))
	}
	incidents, err := h.store.IncidentsByMonitor(c.Request.Context(), m.ID, 20)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load incidents.")
		return
	}
	incidentOut := []gin.H{}
	for _, i := range incidents {
		incidentOut = append(incidentOut, incidentJSON(i, m.Name))
	}
	var regional []store.CheckResult
	if m.Region != "" {
		regional, err = h.store.LatestRegionalResults(c.Request.Context(), m.ID, strings.Split(m.Region, ","))
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load regional results.")
			return
		}
	}
	regionalOut := make([]gin.H, 0, len(regional))
	for _, r := range regional {
		regionalOut = append(regionalOut, checkResultJSON(r))
	}
	c.JSON(http.StatusOK, gin.H{"monitor": item, "results": resultOut, "incidents": incidentOut, "regionalResults": regionalOut})
}

type monitorPatchRequest struct {
	Regions         *[]string `json:"regions"`
	MinRegions      *int      `json:"minRegions"`
	RequiredRegions *int      `json:"requiredRegions"`

	Name            *string          `json:"name"`
	IntervalSeconds *int             `json:"intervalSeconds"`
	TimeoutSeconds  *int             `json:"timeoutSeconds"`
	Retries         *int             `json:"retries"`
	Config          *json.RawMessage `json:"config"`
}

func (h *handlers) updateMonitor(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	m, ok := h.monitorByParam(c)
	if !ok {
		return
	}
	var req monitorPatchRequest
	if err := c.ShouldBindJSON(&req); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send the monitor fields to change.")
		return
	}
	if req.Name != nil {
		if strings.TrimSpace(*req.Name) == "" || utf8.RuneCountInString(*req.Name) > 120 {
			fail(c, http.StatusBadRequest, "invalid_name", "Enter a monitor name up to 120 characters.")
			return
		}
		m.Name = strings.TrimSpace(*req.Name)
	}
	if req.IntervalSeconds != nil {
		if *req.IntervalSeconds < 5 || *req.IntervalSeconds > 86400 {
			fail(c, http.StatusBadRequest, "invalid_interval", "Use an interval between 5 seconds and 24 hours.")
			return
		}
		m.IntervalSeconds = *req.IntervalSeconds
	}
	if req.TimeoutSeconds != nil {
		if *req.TimeoutSeconds < 1 || *req.TimeoutSeconds > 120 {
			fail(c, http.StatusBadRequest, "invalid_timeout", "Use a timeout between 1 and 120 seconds.")
			return
		}
		m.TimeoutSeconds = *req.TimeoutSeconds
	}
	if req.Retries != nil {
		if *req.Retries < 0 || *req.Retries > 10 {
			fail(c, http.StatusBadRequest, "invalid_retries", "Use between 0 and 10 retries.")
			return
		}
		m.Retries = *req.Retries
	}
	if req.Config != nil {
		config := monitorConfig(*req.Config)
		if config == nil {
			fail(c, http.StatusBadRequest, "invalid_config", "Monitor config must be a JSON object.")
			return
		}
		m.Config = config
	}
	if req.Regions != nil || req.MinRegions != nil || req.RequiredRegions != nil {
		var regions []string
		if m.Region != "" {
			regions = strings.Split(m.Region, ",")
		}
		if req.Regions != nil {
			regions = *req.Regions
			if len(regions) == 0 {
				m.MinRegions, m.RequiredRegions = 1, 1
			}
		}
		if req.MinRegions != nil {
			m.MinRegions = *req.MinRegions
		}
		if req.RequiredRegions != nil {
			m.RequiredRegions = *req.RequiredRegions
		}
		region, valid := regionSettings(c, m.Type, regions, m.MinRegions, m.RequiredRegions)
		if !valid {
			return
		}
		m.Region = region
	}
	if err := h.store.UpdateMonitor(c.Request.Context(), m); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the monitor.")
		return
	}
	m, _ = h.store.MonitorByID(c.Request.Context(), m.ID)
	item, err := h.monitorJSON(c.Request.Context(), m)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Monitor updated but could not be assembled.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"monitor": item})
}

func (h *handlers) deleteMonitor(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	m, ok := h.monitorByParam(c)
	if !ok {
		return
	}
	if err := h.store.DeleteMonitor(c.Request.Context(), m.ID); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the monitor.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

func (h *handlers) checkMonitorNow(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	m, ok := h.monitorByParam(c)
	if !ok {
		return
	}
	if m.PausedAt != nil {
		fail(c, http.StatusConflict, "paused", "Resume the monitor before checking it.")
		return
	}
	if m.Region != "" {
		if err := h.probes.EnqueueCheck(m); err != nil {
			fail(c, http.StatusServiceUnavailable, "probe_unavailable", "No assigned probe is available.")
			return
		}
		c.JSON(http.StatusAccepted, gin.H{"ok": true})
		return
	}
	if h.queue == nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "The check queue is unavailable.")
		return
	}
	if err := h.queue.Enqueue(c.Request.Context(), "monitor.check", map[string]string{"monitor_id": m.ID}, time.Now(), 3); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not queue the check.")
		return
	}
	c.JSON(http.StatusAccepted, gin.H{"ok": true})
}

func (h *handlers) setMonitorPaused(c *gin.Context, paused bool) {
	if !requireWrite(c) {
		return
	}
	m, ok := h.monitorByParam(c)
	if !ok {
		return
	}
	if err := h.store.SetMonitorPaused(c.Request.Context(), m.ID, paused); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not change the monitor state.")
		return
	}
	m, _ = h.store.MonitorByID(c.Request.Context(), m.ID)
	item, err := h.monitorJSON(c.Request.Context(), m)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Monitor changed but could not be assembled.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"monitor": item})
}

func (h *handlers) pauseMonitor(c *gin.Context)  { h.setMonitorPaused(c, true) }
func (h *handlers) resumeMonitor(c *gin.Context) { h.setMonitorPaused(c, false) }

func (h *handlers) pushHeartbeat(c *gin.Context) {
	token := c.Param("token")
	if len(token) < 20 {
		fail(c, http.StatusNotFound, "not_found", "That push endpoint does not exist.")
		return
	}
	m, err := h.store.MonitorByPushToken(c.Request.Context(), token)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That push endpoint does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not record the heartbeat.")
		return
	}
	if m.PausedAt != nil {
		c.JSON(http.StatusOK, gin.H{"ok": true, "paused": true})
		return
	}
	ms, _ := strconv.Atoi(c.DefaultQuery("ms", "0"))
	if ms < 0 || ms > 3600000 {
		ms = 0
	}
	details, _ := json.Marshal(map[string]any{"heartbeat": true, "remote": c.ClientIP()})
	result, err := h.store.InsertCheckResult(c.Request.Context(), store.CheckResult{MonitorID: m.ID, Status: "up", LatencyMS: &ms, Details: details})
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not record the heartbeat.")
		return
	}
	_ = h.store.AddCheckRollup(c.Request.Context(), result)
	_ = h.store.UpdateMonitorStatus(c.Request.Context(), m.ID, "up", result.CreatedAt)
	_ = h.store.ResolveIncident(c.Request.Context(), m.ID, "Heartbeat received. Incident resolved")
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

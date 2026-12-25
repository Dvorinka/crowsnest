package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/entity"
	"github.com/Dvorinka/crowsnest/internal/metrics"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/telemetry"
	"github.com/Dvorinka/crowsnest/internal/work"
)

var agentUpgrader = websocket.Upgrader{
	HandshakeTimeout: 10 * time.Second,
	CheckOrigin:      func(r *http.Request) bool { return r.Header.Get("Origin") == "" },
}

// agentHub tracks open host agent sockets so a token rotation or host delete
// closes them immediately in this process. Writes also re-check the token and
// module state, which covers sessions held by another server process.
type agentHub struct {
	mu       sync.Mutex
	sessions map[string]map[*websocket.Conn]struct{}
}

func newAgentHub() *agentHub {
	return &agentHub{sessions: make(map[string]map[*websocket.Conn]struct{})}
}

func (hub *agentHub) register(hostID string, conn *websocket.Conn) func() {
	hub.mu.Lock()
	if hub.sessions[hostID] == nil {
		hub.sessions[hostID] = make(map[*websocket.Conn]struct{})
	}
	hub.sessions[hostID][conn] = struct{}{}
	hub.mu.Unlock()
	return func() {
		hub.mu.Lock()
		delete(hub.sessions[hostID], conn)
		if len(hub.sessions[hostID]) == 0 {
			delete(hub.sessions, hostID)
		}
		hub.mu.Unlock()
	}
}

func (hub *agentHub) closeHost(hostID string) {
	if hub == nil {
		return
	}
	hub.mu.Lock()
	conns := make([]*websocket.Conn, 0, len(hub.sessions[hostID]))
	for conn := range hub.sessions[hostID] {
		conns = append(conns, conn)
	}
	hub.mu.Unlock()
	for _, conn := range conns {
		_ = conn.Close()
	}
}

func (h *handlers) closeAgentSessions(hostID string) {
	if h.agentHub != nil {
		h.agentHub.closeHost(hostID)
	}
}

func hostModuleEnabled(ctx context.Context, st *store.Store) (bool, error) {
	m, err := st.ProjectModuleByModule(ctx, "hosts")
	if errors.Is(err, store.ErrNotFound) {
		return false, nil
	}
	if err != nil {
		return false, err
	}
	return m.Enabled, nil
}

// connectAgent is the outbound CBOR WebSocket endpoint for the crowsnest host
// agent. The host token returned by POST /hosts identifies the host, project
// and workspace; the name in hello is not used for identity. The hosts module
// is checked at connect and again on every frame write, together with the
// stored token hash so rotation in another process revokes open sessions.
func (h *handlers) connectAgent(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	token, ok := strings.CutPrefix(auth, "Bearer ")
	token = strings.TrimSpace(token)
	if !ok || token == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", "Send the host agent token as Authorization: Bearer <token>.")
		return
	}
	reqCtx := c.Request.Context()
	host, err := h.store.FindHostByToken(reqCtx, token)
	if errors.Is(err, store.ErrNotFound) || errors.Is(err, store.ErrInvalid) {
		fail(c, http.StatusUnauthorized, "unauthorized", "Invalid agent token.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not verify the agent token.")
		return
	}
	project, err := h.store.ProjectByID(reqCtx, host.ProjectID)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusUnauthorized, "unauthorized", "Invalid agent token.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not resolve the host project.")
		return
	}
	ctx := store.WithProject(reqCtx, host.ProjectID)
	ctx = store.WithWorkspace(ctx, project.WorkspaceID)
	st := h.store.ForProject(host.ProjectID).ForWorkspace(project.WorkspaceID)
	enabled, err := hostModuleEnabled(ctx, st)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not check module enablement.")
		return
	}
	if !enabled {
		fail(c, http.StatusForbidden, "module_disabled", "The hosts module is not enabled for this project.")
		return
	}

	conn, err := agentUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.log.Warn("agent websocket upgrade failed", "error", err)
		return
	}
	defer conn.Close()
	conn.SetReadLimit(proto.MaxFrameBytes)
	if h.agentHub != nil {
		unregister := h.agentHub.register(host.ID, conn)
		defer unregister()
	}

	// Read hello. Identity is already fixed by the token; the reported name is
	// ignored so one project's token can never claim another host.
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	_, raw, err := conn.ReadMessage()
	if err != nil {
		h.log.Warn("agent hello read failed", "error", err)
		return
	}
	hello, err := proto.Decode(raw)
	if err != nil || hello.Type != "hello" {
		h.log.Warn("agent bad hello", "error", err)
		return
	}

	interval := time.Duration(hello.IntervalSec) * time.Second
	if interval <= 0 {
		interval = proto.DefaultIntervalSec * time.Second
	}
	if err := st.SetHostInterval(ctx, host.ID, int(interval/time.Second)); err != nil {
		h.log.Warn("agent interval store failed", "host", host.ID, "error", err)
	}

	// Ensure a host entity exists so containers reported by this host can be
	// linked with a runs_on edge.
	if h.entities != nil {
		attrs, _ := json.Marshal(map[string]any{
			"hostname": host.Hostname, "role": host.Role, "source": host.Source,
			"region": hello.Region, "agentVersion": hello.Version,
		})
		if _, err := h.entities.UpsertEntity(ctx, host.EntityID, "host", host.Name, host.Name, attrs); err != nil {
			h.log.Warn("agent host entity upsert failed", "host", host.ID, "error", err)
		}
	}

	// Welcome.
	welcome := proto.Frame{Type: "welcome", Name: host.Name, Region: hello.Region, Version: h.version}
	welcomeRaw, err := proto.Encode(welcome)
	if err != nil {
		return
	}
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, welcomeRaw); err != nil {
		return
	}
	h.log.Info("agent connected", "host", host.Name, "id", host.ID, "region", hello.Region, "checksOnly", hello.ChecksOnly)

	readDeadline := func() {
		conn.SetReadDeadline(time.Now().Add(max(45*time.Second, interval*3)))
	}
	readDeadline()

	canWrite := func() bool {
		valid, err := st.HostTokenValid(ctx, host.ID, token)
		if err != nil {
			h.log.Warn("agent token check failed", "host", host.ID, "error", err)
			return false
		}
		if !valid {
			h.log.Warn("agent token revoked", "host", host.ID)
			return false
		}
		enabled, err := hostModuleEnabled(ctx, st)
		if err != nil {
			h.log.Warn("agent module check failed", "host", host.ID, "error", err)
			return false
		}
		if !enabled {
			h.log.Warn("agent write rejected: hosts module disabled", "host", host.ID)
			return false
		}
		return true
	}

	for {
		_, data, err := conn.ReadMessage()
		if err != nil {
			return
		}
		f, err := proto.Decode(data)
		if err != nil {
			h.log.Warn("agent bad frame", "error", err)
			return
		}
		if !canWrite() {
			return
		}
		switch f.Type {
		case "heartbeat":
			if err := st.HeartbeatHost(ctx, host.ID); err != nil {
				h.log.Warn("agent heartbeat failed", "host", host.ID, "error", err)
			}
			reply, err := proto.Encode(proto.Frame{Type: "heartbeat"})
			if err != nil {
				return
			}
			_ = conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := conn.WriteMessage(websocket.BinaryMessage, reply); err != nil {
				return
			}
		case "metrics":
			if f.Metrics != nil {
				m, err := json.Marshal(f.Metrics)
				if err != nil {
					h.log.Warn("agent metrics encode failed", "host", host.ID, "error", err)
				} else {
					facts := store.HostFacts{
						Hostname:      f.Metrics.Hostname,
						OS:            f.Metrics.OS,
						Arch:          f.Metrics.Arch,
						Kernel:        f.Metrics.Kernel,
						Cores:         f.Metrics.Cores,
						MemoryBytes:   int64(f.Metrics.MemoryBytes),
						UptimeSeconds: int64(f.Metrics.UptimeSeconds),
						AgentVersion:  f.Metrics.AgentVersion,
					}
					if err := st.StoreHostMetrics(ctx, host.ID, facts, m); err != nil {
						h.log.Warn("agent metrics store failed", "host", host.ID, "error", err)
					}
				}
				storeHostContainers(ctx, st, h.entities, host, f.Metrics)
				cutoff := time.Now().Add(-max(3*interval, time.Minute))
				if _, err := st.ExpireHostContainers(ctx, host.ID, cutoff); err != nil {
					h.log.Warn("agent container expiry failed", "host", host.ID, "error", err)
				}
				if h.metrics != nil && h.metricsEnabled(ctx, host.ProjectID) {
					if _, err := h.metrics.WriteSamples(ctx, host.ProjectID, work.HostSampleMetrics(*host, f.Metrics), nil); err != nil {
						h.log.Warn("agent TSDB metrics write failed", "host", host.ID, "error", err)
					}
				}
			}
		case "remote_write":
			if h.metrics == nil {
				break
			}
			if !h.metricsEnabled(ctx, host.ProjectID) {
				h.log.Warn("agent remote_write rejected: metrics module disabled", "host", host.ID)
				break
			}
			samples := work.RemoteWriteFrameSamples(f.Samples)
			if len(samples) == 0 {
				break
			}
			if _, err := h.metrics.WriteSamples(ctx, host.ProjectID, samples, nil); err != nil {
				h.log.Warn("agent remote_write TSDB write failed", "host", host.ID, "error", err)
			}
		case "logs":
			if len(f.Logs) == 0 || h.telemetry == nil || !h.telemetry.Enabled() || h.telemetryWriter == nil {
				break
			}
			lm, lerr := st.ProjectModuleByModule(ctx, "logs")
			if lerr != nil || !lm.Enabled {
				break
			}
			records := make([]telemetry.LogRecord, 0, len(f.Logs))
			for _, entry := range f.Logs {
				if strings.TrimSpace(entry.Body) == "" {
					continue
				}
				ts := time.Now().UTC()
				if entry.TimestampNS > 0 {
					ts = time.Unix(0, entry.TimestampNS).UTC()
				}
				svc := strings.TrimSpace(entry.Service)
				if svc == "" {
					svc = host.Name
				}
				resAttrs := map[string]string{
					"service.name":     svc,
					"host.name":        host.Name,
					"host.id":          host.ID,
					"crowsnest.source": "agent",
				}
				if entry.Container != "" {
					resAttrs["container.name"] = entry.Container
				}
				logAttrs := map[string]string{"crowsnest.source": "agent"}
				if entry.Source != "" {
					logAttrs["agent.log.source"] = entry.Source
				}
				if entry.Path != "" {
					logAttrs["log.file.path"] = entry.Path
				}
				for k, v := range entry.Attributes {
					logAttrs[k] = v
				}
				sevText, sevNum := normalizeAgentSeverity(entry.Severity)
				records = append(records, telemetry.LogRecord{
					Timestamp:          ts,
					SeverityText:       sevText,
					SeverityNumber:     sevNum,
					ServiceName:        svc,
					Body:               entry.Body,
					ResourceAttributes: resAttrs,
					ScopeName:          "agent",
					LogAttributes:      logAttrs,
					ProjectID:          host.ProjectID,
					WorkspaceID:        project.WorkspaceID,
				})
			}
			if len(records) > 0 {
				if err := h.telemetryWriter.AppendLogs(telemetry.LogEnvelope{
					ProjectID: host.ProjectID, WorkspaceID: project.WorkspaceID, Source: "agent", Logs: records,
				}); err == nil {
					_ = st.RecordIngestSourceStats(ctx, "agent_logs", int64(len(records)), 0, "")
				} else {
					h.log.Warn("agent logs spool write failed", "host", host.ID, "error", err)
				}
			}
		case "check_result":
			h.log.Info("agent check result", "host", host.ID, "id", f.ID)
		}
		readDeadline()
	}
}

func normalizeAgentSeverity(raw string) (string, int32) {
	switch strings.ToLower(strings.TrimSpace(raw)) {
	case "fatal", "critical", "panic":
		return "FATAL", 21
	case "error", "err":
		return "ERROR", 17
	case "warn", "warning":
		return "WARN", 13
	case "debug":
		return "DEBUG", 5
	case "trace":
		return "TRACE", 1
	default:
		return "INFO", 9
	}
}

// storeHostContainers persists containers reported in a metrics frame and links
// each container entity to its host with a runs_on link.
func storeHostContainers(ctx context.Context, st *store.Store, ent *entity.Service, host *store.Host, sample *proto.HostSample) {
	if ent == nil {
		return
	}
	for _, c := range sample.Containers {
		in := store.HostContainerInput{
			ContainerID: c.ID,
			Name:        c.Name,
			Image:       c.Image,
			Runtime:     c.Runtime,
			State:       c.State,
			Health:      c.Health,
			Restarts:    c.Restarts,
			CPUPct:      c.CPUPct,
			MemBytes:    c.MemBytes,
			MemLimit:    c.MemLimit,
			NetRxBPS:    c.NetRxBPS,
			NetTxBPS:    c.NetTxBPS,
			BlockRdBPS:  c.BlockRdBPS,
			BlockWrBPS:  c.BlockWrBPS,
			Labels:      c.Labels,
		}
		hc, err := st.UpsertHostContainer(ctx, host.ID, in)
		if err != nil {
			continue
		}
		attrs, _ := json.Marshal(map[string]any{
			"hostId": host.ID, "image": c.Image, "runtime": c.Runtime, "state": c.State,
		})
		ctrEnt, err := ent.UpsertEntity(ctx, hc.EntityID, "container", c.ID, c.Name, attrs)
		if err != nil {
			continue
		}
		_ = ent.LinkEntities(ctx, host.EntityID, ctrEnt.ID, "runs_on", "agent")
	}
}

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
	out := make([]gin.H, 0, len(hosts))
	for _, host := range hosts {
		out = append(out, hostJSON(ctx, st, h.entities, host))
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

type hostSeriesPoint struct {
	Timestamp int64    `json:"timestamp"`
	Value     *float64 `json:"value"`
}

func hostMetricExpr(metric, hostID string) (string, bool) {
	selector := ""
	if hostID != "" {
		selector = `{host_id="` + strings.ReplaceAll(strings.ReplaceAll(hostID, `\`, `\\`), `"`, `\"`) + `"}`
	}
	switch metric {
	case "cpu":
		return "max by (host, host_id) (node_cpu_usage_percent" + selector + ")", true
	case "mem":
		return "max by (host, host_id) (crowsnest_host_memory_percent" + selector + ")", true
	case "io":
		return "max by (host, host_id) (crowsnest_host_cpu_iowait_percent" + selector + ")", true
	case "disk":
		return "max by (host, host_id) (node_filesystem_usage_percent" + selector + ")", true
	default:
		return "", false
	}
}

func parseSeriesValues(result any, start, end time.Time, step time.Duration, keyFilter string) map[string][]*float64 {
	buckets := int(end.Sub(start)/step) + 1
	if buckets < 1 {
		buckets = 1
	}
	out := map[string][]*float64{}
	raw, err := json.Marshal(result)
	if err != nil {
		return out
	}
	var rows []struct {
		Metric map[string]string `json:"metric"`
		Values [][]any           `json:"values"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return out
	}
	for _, row := range rows {
		key := row.Metric["host_id"]
		if key == "" {
			key = row.Metric["host"]
		}
		if key == "" {
			key = "series"
		}
		if keyFilter != "" && key != keyFilter {
			continue
		}
		values := out[key]
		if values == nil {
			values = make([]*float64, buckets)
			out[key] = values
		}
		for _, pair := range row.Values {
			if len(pair) < 2 {
				continue
			}
			ts, ok := pair[0].(float64)
			if !ok {
				continue
			}
			rawValue, ok := pair[1].(string)
			if !ok {
				continue
			}
			v, err := strconv.ParseFloat(rawValue, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			idx := int((int64(ts) - start.Unix()) / int64(step/time.Second))
			if idx < 0 || idx >= buckets {
				continue
			}
			vv := v
			values[idx] = &vv
		}
	}
	return out
}

func parseSeriesGrid(result any, startUnix int64, stepSec, buckets int) map[string][]*float64 {
	out := map[string][]*float64{}
	if buckets <= 0 || stepSec <= 0 {
		return out
	}
	raw, err := json.Marshal(result)
	if err != nil {
		return out
	}
	var rows []struct {
		Metric map[string]string `json:"metric"`
		Values [][]any           `json:"values"`
	}
	if err := json.Unmarshal(raw, &rows); err != nil {
		return out
	}
	for _, row := range rows {
		key := row.Metric["host_id"]
		if key == "" {
			key = row.Metric["host"]
		}
		if key == "" {
			continue
		}
		values := out[key]
		if values == nil {
			values = make([]*float64, buckets)
			out[key] = values
		}
		for _, pair := range row.Values {
			if len(pair) < 2 {
				continue
			}
			ts, ok := pair[0].(float64)
			if !ok {
				continue
			}
			rawValue, ok := pair[1].(string)
			if !ok {
				continue
			}
			v, err := strconv.ParseFloat(rawValue, 64)
			if err != nil || math.IsNaN(v) || math.IsInf(v, 0) {
				continue
			}
			idx := int((int64(ts) - startUnix) / int64(stepSec))
			if idx < 0 {
				continue
			}
			if idx >= buckets {
				idx = buckets - 1
			}
			vv := v
			values[idx] = &vv
		}
	}
	return out
}

func (h *handlers) queryHostSeries(ctx context.Context, projectID, hostID, metric string, span, step time.Duration) []hostSeriesPoint {
	expr, ok := hostMetricExpr(metric, hostID)
	if !ok {
		return nil
	}
	return h.queryExprSeries(ctx, projectID, expr, hostID, span, step)
}

// proxmoxGuestMetricExpr builds a PromQL expression over the project-scoped
// crowsnest_proxmox_guest_* series for one connection guest.
func proxmoxGuestMetricExpr(metric, connectionID string, vmid int) (string, bool) {
	sel := fmt.Sprintf(`{connection_id=%s,vmid=%q}`, strconv.Quote(connectionID), strconv.Itoa(vmid))
	switch metric {
	case "cpu":
		return `100 * max(crowsnest_proxmox_guest_cpu_usage_ratio` + sel + `)`, true
	case "mem":
		return `100 * max(crowsnest_proxmox_guest_memory_used_bytes` + sel + `) / max(crowsnest_proxmox_guest_memory_limit_bytes` + sel + `)`, true
	case "disk":
		return `100 * max(crowsnest_proxmox_guest_disk_used_bytes` + sel + `) / max(crowsnest_proxmox_guest_disk_limit_bytes` + sel + `)`, true
	default:
		return "", false
	}
}

func (h *handlers) queryExprSeries(ctx context.Context, projectID, expr, keyFilter string, span, step time.Duration) []hostSeriesPoint {
	if expr == "" || h.metrics == nil {
		return nil
	}
	end := time.Now().UTC().Truncate(time.Second)
	start := end.Add(-span)
	payload, err := h.metrics.RangeQueryPayload(ctx, projectID, expr, start, end, step)
	if err != nil {
		return nil
	}
	series := parseSeriesValues(payload.Result, start, end, step, keyFilter)
	values := series[keyFilter]
	if values == nil {
		for _, v := range series {
			values = v
			break
		}
	}
	if values == nil {
		return []hostSeriesPoint{}
	}
	points := make([]hostSeriesPoint, 0, len(values))
	for i, v := range values {
		points = append(points, hostSeriesPoint{Timestamp: start.Unix() + int64(i)*int64(step/time.Second), Value: v})
	}
	return points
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

func hostJSON(ctx context.Context, st *store.Store, ent *entity.Service, host *store.Host) gin.H {
	containerCount := 0
	if containers, err := st.ListHostContainers(ctx, host.ID); err == nil {
		containerCount = len(containers)
	}
	var lastSeenAt any
	if host.LastSeenAt.Valid {
		lastSeenAt = host.LastSeenAt.Time.UTC()
	}
	return gin.H{
		"id":             host.ID,
		"entityId":       host.EntityID,
		"name":           host.Name,
		"hostname":       host.Hostname,
		"role":           host.Role,
		"source":         host.Source,
		"tokenPrefix":    host.TokenPrefix,
		"status":         host.Status,
		"os":             host.OS,
		"arch":           host.Arch,
		"kernel":         host.Kernel,
		"cores":          host.Cores,
		"memoryBytes":    host.MemoryBytes,
		"uptimeSeconds":  host.UptimeSeconds,
		"agentVersion":   host.AgentVersion,
		"region":         host.Region,
		"labels":         host.Labels,
		"latestMetrics":  host.LatestMetrics,
		"containerCount": containerCount,
		"lastSeenAt":     lastSeenAt,
		"createdAt":      host.CreatedAt,
		"updatedAt":      host.UpdatedAt,
	}
}

func containerJSON(c *store.HostContainer) gin.H {
	return gin.H{
		"id":                    c.ID,
		"entityId":              c.EntityID,
		"hostId":                c.HostID,
		"containerId":           c.ContainerID,
		"name":                  c.Name,
		"image":                 c.Image,
		"runtime":               c.Runtime,
		"state":                 c.State,
		"health":                c.Health,
		"restarts":              c.Restarts,
		"cpuPercent":            c.CPUPct,
		"memoryBytes":           c.MemBytes,
		"memoryLimitBytes":      c.MemLimitBytes,
		"netRxBytesPerSec":      c.NetRxBPS,
		"netTxBytesPerSec":      c.NetTxBPS,
		"blockReadBytesPerSec":  c.BlockReadBPS,
		"blockWriteBytesPerSec": c.BlockWriteBPS,
		"labels":                c.Labels,
		"lastSeenAt":            c.LastSeenAt,
	}
}

// installCommand returns the single working enrollment command built from the
// configured public URL. The Docker image command waits for A4d.
func (h *handlers) installCommand(c *gin.Context, token string) string {
	server := strings.TrimRight(strings.TrimSpace(h.publicURL), "/")
	if server == "" {
		scheme := "http"
		if c.Request.TLS != nil || strings.EqualFold(c.GetHeader("X-Forwarded-Proto"), "https") {
			scheme = "https"
		}
		server = scheme + "://" + c.Request.Host
	}
	return fmt.Sprintf("CROWSNEST_SERVER=%s CROWSNEST_AGENT_TOKEN=%s crowsnest agent", server, token)
}

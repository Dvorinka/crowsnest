package api

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/entity"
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
				if len(f.Metrics.Containers) > 0 {
					h.maybeEnsureContainersBoard(ctx, st, host.ProjectID)
				}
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

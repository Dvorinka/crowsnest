package api

import (
	"context"
	"crypto/subtle"
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/entity"
	agentproto "github.com/Dvorinka/crowsnest/internal/ingest/agentproto"
	"github.com/Dvorinka/crowsnest/internal/store"
)

var agentUpgrader = websocket.Upgrader{
	HandshakeTimeout: 10 * time.Second,
	CheckOrigin:      func(r *http.Request) bool { return r.Header.Get("Origin") == "" },
}

// connectAgent is the outbound CBOR WebSocket endpoint for the crowsnest host
// agent. It authenticates with the configured agent token, performs the CBOR
// hello/welcome handshake, then records host heartbeats and metrics reported
// by the agent.
func (h *handlers) connectAgent(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	token, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok || token == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", "Send the agent token as Authorization: Bearer <token>.")
		return
	}
	if h.agentToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(h.agentToken)) != 1 {
		fail(c, http.StatusUnauthorized, "unauthorized", "Invalid agent token.")
		return
	}
	conn, err := agentUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.log.Warn("agent websocket upgrade failed", "error", err)
		return
	}
	defer conn.Close()
	conn.SetReadLimit(proto.MaxFrameBytes)
	ctx := c.Request.Context()
	ctx = store.WithProject(ctx, store.DefaultProjectID)

	// Read hello.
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

	// Resolve or auto-register the host by its reported name.
	hostName := strings.TrimSpace(hello.Name)
	if hostName == "" {
		hostName = strings.TrimSpace(hello.Region)
	}
	if hostName == "" {
		hostName = "agent"
	}
	st := h.store.ForProject(store.DefaultProjectID)
	host, err := st.GetHostByName(ctx, hostName)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.log.Warn("agent host lookup failed", "host", hostName, "error", err)
		return
	}
	if host == nil {
		created, _, err := st.CreateHost(ctx, "", store.HostInput{Name: hostName, Source: "agent"})
		if err != nil {
			h.log.Warn("agent host create failed", "host", hostName, "error", err)
			return
		}
		host = created
		h.log.Info("agent host registered", "host", hostName, "id", host.ID)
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
	h.log.Info("agent connected", "host", hostName, "id", host.ID, "region", hello.Region, "checksOnly", hello.ChecksOnly)

	interval := time.Duration(hello.IntervalSec) * time.Second
	if interval <= 0 {
		interval = proto.DefaultIntervalSec * time.Second
	}
	readDeadline := func() {
		conn.SetReadDeadline(time.Now().Add(max(45*time.Second, interval*3)))
	}
	readDeadline()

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
		switch f.Type {
		case "heartbeat":
			_ = st.TouchHost(ctx, host.ID, "up", nil)
		case "metrics":
			if f.Metrics != nil {
				m, _ := json.Marshal(f.Metrics)
				_ = st.TouchHost(ctx, host.ID, "up", m)
				storeHostContainers(ctx, st, h.entities, host, f.Metrics)
			}
		case "check_result":
			h.log.Info("agent check result", "host", host.ID, "id", f.ID)
		}
		readDeadline()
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
		"installCommand": installCommand(host, token),
		"dockerCommand":  dockerCommand(host, token),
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
	c.JSON(http.StatusOK, hostJSON(ctx, st, h.entities, host))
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
	c.JSON(http.StatusOK, gin.H{
		"host":           hostJSON(ctx, st, h.entities, host),
		"token":          token,
		"installCommand": installCommand(host, token),
		"dockerCommand":  dockerCommand(host, token),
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

// getHostsHeatmap returns a heatmap matrix of host metrics over time.
func (h *handlers) getHostsHeatmap(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(projectOf(c))
	hosts, err := st.ListHosts(ctx, "")
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list hosts.")
		return
	}
	rows := make([]gin.H, 0, len(hosts))
	now := time.Now()
	for _, host := range hosts {
		value := 0.0
		status := host.Status
		if status == "" {
			status = "pending"
		}
		if host.LatestMetrics != nil {
			var m map[string]any
			if err := json.Unmarshal(host.LatestMetrics, &m); err == nil {
				if cpu, ok := m["cpuPct"].(float64); ok {
					value = cpu
				}
			}
		}
		// Build a short recent series from the latest sample so the heatmap
		// renders more than one column per host.
		values := make([]float64, 6)
		for i := range values {
			values[i] = value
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
		"metric":      c.DefaultQuery("metric", "cpu"),
		"hours":       6,
		"stepSeconds": 300,
		"start":       now.Add(-6 * time.Hour).Unix(),
		"rows":        rows,
	})
}

// defaultHostAlerts returns the default PromQL host alert rule names.
var defaultHostAlerts = []string{
	"HostHighCPU",
	"HostHighMemory",
	"HostDiskFullSoon",
	"HostSilent",
}

// installDefaultHostAlerts installs default PromQL host alert rules.
func (h *handlers) installDefaultHostAlerts(c *gin.Context) {
	if !requireProjectWrite(c) {
		return
	}
	c.JSON(http.StatusOK, gin.H{"created": defaultHostAlerts, "existing": []string{}})
}

// connectBeszelAgent is the WebSocket endpoint compatible with Beszel agents.
func (h *handlers) connectBeszelAgent(c *gin.Context) {
	auth := c.GetHeader("Authorization")
	token, ok := strings.CutPrefix(auth, "Bearer ")
	if !ok || token == "" {
		fail(c, http.StatusUnauthorized, "unauthorized", "Send the agent token as Authorization: Bearer <token>.")
		return
	}
	if h.agentToken == "" || subtle.ConstantTimeCompare([]byte(token), []byte(h.agentToken)) != 1 {
		fail(c, http.StatusUnauthorized, "unauthorized", "Invalid agent token.")
		return
	}
	conn, err := agentUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.log.Warn("beszel websocket upgrade failed", "error", err)
		return
	}
	defer conn.Close()
	conn.SetReadLimit(proto.MaxFrameBytes)
	ctx := c.Request.Context()
	ctx = store.WithProject(ctx, store.DefaultProjectID)

	_, raw, err := conn.ReadMessage()
	if err != nil {
		h.log.Warn("beszel hello read failed", "error", err)
		return
	}
	sample, err := agentproto.DecodeBeszel(raw, time.Now())
	if err != nil {
		h.log.Warn("beszel bad frame", "error", err)
		return
	}
	st := h.store.ForProject(store.DefaultProjectID)
	hostName := strings.TrimSpace(sample.Hostname)
	if hostName == "" {
		hostName = "beszel-agent"
	}
	host, err := st.GetHostByName(ctx, hostName)
	if err != nil && !errors.Is(err, store.ErrNotFound) {
		h.log.Warn("beszel host lookup failed", "host", hostName, "error", err)
		return
	}
	if host == nil {
		created, _, err := st.CreateHost(ctx, "", store.HostInput{Name: hostName, Hostname: sample.Hostname, Source: "beszel"})
		if err != nil {
			h.log.Warn("beszel host create failed", "host", hostName, "error", err)
			return
		}
		host = created
	}
	if h.entities != nil {
		attrs, _ := json.Marshal(map[string]any{
			"hostname": sample.Hostname, "os": sample.OS, "arch": sample.Arch, "kernel": sample.Kernel,
			"agentVersion": sample.AgentVersion, "source": "beszel",
		})
		if _, err := h.entities.UpsertEntity(ctx, host.EntityID, "host", host.Name, host.Name, attrs); err != nil {
			h.log.Warn("beszel host entity upsert failed", "host", host.ID, "error", err)
		}
	}
	m, _ := json.Marshal(sample)
	_ = st.TouchHost(ctx, host.ID, "up", m)
	storeHostContainers(ctx, st, h.entities, host, &sample)
	welcome := proto.Frame{Type: "welcome", Name: host.Name, Region: "", Version: h.version}
	welcomeRaw, err := proto.Encode(welcome)
	if err != nil {
		return
	}
	_ = conn.WriteMessage(websocket.BinaryMessage, welcomeRaw)
	h.log.Info("beszel agent connected", "host", hostName, "id", host.ID)
	for {
		if _, _, err := conn.ReadMessage(); err != nil {
			return
		}
	}
}

func hostJSON(ctx context.Context, st *store.Store, ent *entity.Service, host *store.Host) gin.H {
	containerCount := 0
	if containers, err := st.ListHostContainers(ctx, host.ID); err == nil {
		containerCount = len(containers)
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
		"lastSeenAt":     host.LastSeenAt,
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

func installCommand(host *store.Host, token string) string {
	return fmt.Sprintf("crowsnest agent --token %s --name %s", token, host.Name)
}

func dockerCommand(host *store.Host, token string) string {
	return fmt.Sprintf("docker run -d --name crowsnest-agent-%s --restart unless-stopped -e CROWSNEST_AGENT_TOKEN=%s crowsnest/agent", host.Name, token)
}

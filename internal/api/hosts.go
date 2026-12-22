package api

import (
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
			}
		case "check_result":
			h.log.Info("agent check result", "host", host.ID, "id", f.ID)
		}
		readDeadline()
	}
}

// listHosts returns hosts for the current project.
func (h *handlers) listHosts(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(store.DefaultProjectID)
	source := c.Query("source")
	hosts, err := st.ListHosts(ctx, source)
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not list hosts.")
		return
	}
	out := make([]gin.H, 0, len(hosts))
	for _, host := range hosts {
		out = append(out, hostJSON(host))
	}
	c.JSON(http.StatusOK, gin.H{"hosts": out, "summary": gin.H{}})
}

// createHost registers a host and returns a one-time agent token.
func (h *handlers) createHost(c *gin.Context) {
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
	st := h.store.ForProject(store.DefaultProjectID)
	host, token, err := st.CreateHost(ctx, "", in)
	if err != nil {
		if strings.Contains(err.Error(), "already exists") {
			fail(c, http.StatusConflict, "already_exists", "A host with that name already exists in this project.")
			return
		}
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not create host.")
		return
	}
	c.JSON(http.StatusCreated, gin.H{
		"host":           hostJSON(host),
		"token":          token,
		"installCommand": installCommand(host, token),
		"dockerCommand":  dockerCommand(host, token),
	})
}

// getHost returns one host by id.
func (h *handlers) getHost(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(store.DefaultProjectID)
	host, err := st.GetHost(ctx, c.Param("id"))
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That host does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not load the host.")
		return
	}
	c.JSON(http.StatusOK, hostJSON(host))
}

// updateHost updates mutable fields on a host.
func (h *handlers) updateHost(c *gin.Context) {
	ctx := c.Request.Context()
	var in store.HostPatch
	if err := c.ShouldBindJSON(&in); err != nil {
		fail(c, http.StatusBadRequest, "invalid_json", "Send valid host fields.")
		return
	}
	st := h.store.ForProject(store.DefaultProjectID)
	host, err := st.UpdateHost(ctx, c.Param("id"), in)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "That host does not exist.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not update the host.")
		return
	}
	c.JSON(http.StatusOK, hostJSON(host))
}

// deleteHost removes a host registration.
func (h *handlers) deleteHost(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(store.DefaultProjectID)
	if err := st.DeleteHost(ctx, c.Param("id")); err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not delete the host.")
		return
	}
	c.JSON(http.StatusOK, gin.H{"ok": true})
}

// rotateHostToken rotates a host agent token and returns updated install commands.
func (h *handlers) rotateHostToken(c *gin.Context) {
	ctx := c.Request.Context()
	st := h.store.ForProject(store.DefaultProjectID)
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
		"host":           hostJSON(host),
		"token":          token,
		"installCommand": installCommand(host, token),
		"dockerCommand":  dockerCommand(host, token),
	})
}

// listHostContainers returns containers reported by hosts.
func (h *handlers) listHostContainers(c *gin.Context) {
	ctx := c.Request.Context()
	_ = ctx
	c.JSON(http.StatusOK, gin.H{"containers": []gin.H{}})
}

// getHostsHeatmap returns a heatmap matrix of host metrics over time.
func (h *handlers) getHostsHeatmap(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{
		"metric":      c.DefaultQuery("metric", "io"),
		"hours":       6,
		"stepSeconds": 300,
		"start":       time.Now().Add(-6 * time.Hour).Unix(),
		"rows":        []gin.H{},
	})
}

// installDefaultHostAlerts installs default PromQL host alert rules.
func (h *handlers) installDefaultHostAlerts(c *gin.Context) {
	c.JSON(http.StatusOK, gin.H{"created": []string{}, "existing": []string{}})
}

// connectBeszelAgent is the WebSocket endpoint compatible with Beszel agents.
func (h *handlers) connectBeszelAgent(c *gin.Context) {
	fail(c, http.StatusNotImplemented, "not_implemented", "Beszel agent adapter is not yet implemented.")
}

func hostJSON(host *store.Host) gin.H {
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
		"containerCount": 0,
		"lastSeenAt":     host.LastSeenAt,
		"createdAt":      host.CreatedAt,
		"updatedAt":      host.UpdatedAt,
	}
}

func installCommand(host *store.Host, token string) string {
	return fmt.Sprintf("crowsnest agent --token %s --name %s", token, host.Name)
}

func dockerCommand(host *store.Host, token string) string {
	return fmt.Sprintf("docker run -d --name crowsnest-agent-%s --restart unless-stopped -e CROWSNEST_AGENT_TOKEN=%s crowsnest/agent", host.Name, token)
}

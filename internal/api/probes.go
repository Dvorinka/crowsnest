package api

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"net/http"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

var upgrader = websocket.Upgrader{
	ReadBufferSize:  1024,
	WriteBufferSize: 1024,
	CheckOrigin:     func(r *http.Request) bool { return true },
}

// probeMsg is the framed message exchanged over the probe WebSocket.
type probeMsg struct {
	Type    string            `json:"type"`
	Region  string            `json:"region,omitempty"`
	ProbeID string            `json:"probeId,omitempty"`
	Job     *probeJob         `json:"job,omitempty"`
	Result  *work.ProbeResult `json:"result,omitempty"`
	Error   string            `json:"error,omitempty"`
	Probes  []store.Probe     `json:"probes,omitempty"`
}

type probeJob struct {
	MonitorID   string          `json:"monitorId"`
	Type        string          `json:"type"`
	Target      string          `json:"target"`
	Interval    int             `json:"intervalSeconds"`
	Timeout     int             `json:"timeoutSeconds"`
	Retries     int             `json:"retries"`
	Config      json.RawMessage `json:"config"`
	Region      string          `json:"region,omitempty"`
	MinRegions  int             `json:"minRegions"`
	RequiredReg int             `json:"requiredRegions"`
}

type ProbeAPI struct {
	log     *slog.Logger
	store   *store.Store
	deps    work.Deps
	clients map[string]*probeConn // probeId -> connection
}

func NewProbeAPI(st *store.Store, log *slog.Logger, d work.Deps) *ProbeAPI {
	return &ProbeAPI{
		log:     log,
		store:   st,
		deps:    d,
		clients: make(map[string]*probeConn),
	}
}

// EnqueueCheck is the callback the scheduler calls to route a region-scoped
// monitor check to a connected probe. It returns an error if no probe is
// connected for that region, so the scheduler can fall back to the local
// worker queue.
func (h *ProbeAPI) EnqueueCheck(ctx context.Context, region string, m store.Monitor) error {
	return h.enqueueCheck(ctx, region, m)
}

type probeConn struct {
	probeID string
	region  string
	conn    *websocket.Conn
	send    chan probeMsg
	done    chan struct{}
}

func (h *ProbeAPI) registerRoutes(v1 *gin.RouterGroup) {
	v1.GET("/probes/connect", h.probeConnect)
	v1.GET("/probes", need("probes:read"), h.listProbes)
	v1.DELETE("/probes/:id", need("probes:write"), h.deleteProbe)
}

// probeConnect upgrades HTTP to WebSocket and runs the probe session loop.
// The first message must be hello{region}; the probe is then upserted into
// the store and kept alive by heartbeats.
func (h *ProbeAPI) probeConnect(c *gin.Context) {
	conn, err := upgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		h.log.Warn("websocket upgrade failed", "error", err)
		return
	}
	ctx := c.Request.Context()

	pc := &probeConn{conn: conn, send: make(chan probeMsg, 64), done: make(chan struct{})}
	defer func() {
		close(pc.done)
		conn.Close()
		if pc.probeID != "" {
			delete(h.clients, pc.probeID)
			h.broadcastProbes()
		}
	}()

	// Wait for hello before treating as registered.
	registered := false
	helloCtx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	for !registered {
		select {
		case <-helloCtx.Done():
			h.log.Warn("probe did not send hello in time")
			return
		case <-ctx.Done():
			return
		default:
		}
		var m probeMsg
		if err := conn.ReadJSON(&m); err != nil {
			if websocket.IsUnexpectedCloseError(err) {
				h.log.Info("probe disconnected before hello")
			}
			return
		}
		if m.Type == "hello" && m.Region != "" {
			pc.probeID = conn.RemoteAddr().String() // stable per connection
			pc.region = m.Region
			if _, err := h.store.UpsertProbe(ctx, pc.probeID, m.Region); err != nil {
				h.log.Error("upsert probe", "error", err)
				conn.WriteJSON(probeMsg{Type: "error", Error: "registration failed"})
				return
			}
			h.clients[pc.probeID] = pc
			registered = true
			conn.WriteJSON(probeMsg{Type: "welcome", ProbeID: pc.probeID})
			h.log.Info("probe connected", "probeId", pc.probeID, "region", m.Region)
			h.broadcastProbes()
		}
	}

	// Main loop: read from websocket, write to websocket.
	go h.pumpWrite(pc)
	for {
		select {
		case <-ctx.Done():
			return
		case <-pc.done:
			return
		default:
		}
		conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		var m probeMsg
		if err := conn.ReadJSON(&m); err != nil {
			if websocket.IsUnexpectedCloseError(err) {
				h.log.Info("probe disconnected", "probeId", pc.probeID)
			}
			return
		}
		conn.SetReadDeadline(time.Time{})
		switch m.Type {
		case "heartbeat":
			if _, err := h.store.UpsertProbe(ctx, pc.probeID, pc.region); err != nil {
				h.log.Error("probe heartbeat upsert", "probeId", pc.probeID, "error", err)
			}
		case "result":
			if m.Result != nil {
				h.log.Info("probe result", "probeId", pc.probeID, "monitorId", m.Result.MonitorID, "status", m.Result.Status)
				if err := h.deps.ProbeCheckResult(ctx, pc.probeID, pc.region, m.Result); err != nil {
					h.log.Error("probe result handling", "probeId", pc.probeID, "error", err)
				}
			}
		case "pong":
			// nothing
		default:
			h.log.Warn("unknown probe message", "type", m.Type, "probeId", pc.probeID)
		}
	}
}

func (h *ProbeAPI) pumpWrite(pc *probeConn) {
	for {
		select {
		case <-pc.done:
			return
		case m := <-pc.send:
			pc.conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
			if err := pc.conn.WriteJSON(m); err != nil {
				h.log.Warn("probe write failed", "probeId", pc.probeID, "error", err)
				return
			}
		}
	}
}

// enqueueCheck sends a check job to a connected probe in the right region.
func (h *ProbeAPI) enqueueCheck(ctx context.Context, region string, m store.Monitor) error {
	for _, pc := range h.clients {
		if pc.region == region {
			job := probeJob{
				MonitorID:   m.ID,
				Type:        m.Type,
				Target:      m.Target,
				Interval:    m.IntervalSeconds,
				Timeout:     m.TimeoutSeconds,
				Retries:     m.Retries,
				Config:      json.RawMessage(m.Config),
				Region:      m.Region,
				MinRegions:  m.MinRegions,
				RequiredReg: m.RequiredRegions,
			}
			select {
			case pc.send <- probeMsg{Type: "check", Job: &job}:
				return nil
			default:
				h.log.Warn("probe send channel full", "probeId", pc.probeID)
			}
		}
	}
	return fmt.Errorf("no connected probe in region %q", region)
}

func (h *ProbeAPI) listProbes(c *gin.Context) {
	probes, err := h.store.ListProbes(c.Request.Context())
	if err != nil {
		fail(c, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	c.JSON(http.StatusOK, gin.H{"probes": probes})
}

func (h *ProbeAPI) deleteProbe(c *gin.Context) {
	id := c.Param("id")
	if err := h.store.DeleteProbe(c.Request.Context(), id); err != nil {
		if err == store.ErrNotFound {
			fail(c, http.StatusNotFound, "not_found", "probe not found")
			return
		}
		fail(c, http.StatusInternalServerError, "store_error", err.Error())
		return
	}
	if pc, ok := h.clients[id]; ok {
		close(pc.done)
		pc.conn.Close()
		delete(h.clients, id)
	}
	h.broadcastProbes()
	c.Status(http.StatusNoContent)
}

func (h *ProbeAPI) broadcastProbes() {
	probes, err := h.store.ListProbes(context.Background())
	if err != nil {
		return
	}
	msg := probeMsg{Type: "probes", Probes: probes}
	for _, pc := range h.clients {
		select {
		case pc.send <- msg:
		default:
		}
	}
}

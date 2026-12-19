package api

import (
	"context"
	"crypto/subtle"
	"errors"
	"log/slog"
	"net/http"
	"strings"
	"sync"
	"time"

	"github.com/gin-gonic/gin"
	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/id"
	"github.com/Dvorinka/crowsnest/internal/probe"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/work"
)

var probeUpgrader = websocket.Upgrader{
	HandshakeTimeout: 5 * time.Second,
	CheckOrigin:      func(r *http.Request) bool { return r.Header.Get("Origin") == "" },
}

type ProbeAPI struct {
	ctx     context.Context
	log     *slog.Logger
	store   *store.Store
	deps    work.Deps
	token   string
	mu      sync.Mutex
	clients map[string]*probeConn
	active  map[string]bool
}

type probeConn struct {
	id      string
	region  string
	conn    *websocket.Conn
	send    chan probe.Message
	pending map[string]chan<- regionalVote
}

type regionalVote struct {
	region  string
	outcome *check.Outcome
}

func NewProbeAPI(ctx context.Context, st *store.Store, log *slog.Logger, deps work.Deps, token string) *ProbeAPI {
	return &ProbeAPI{
		ctx: ctx, log: log, store: st, deps: deps, token: token,
		clients: make(map[string]*probeConn), active: make(map[string]bool),
	}
}

func (h *ProbeAPI) probeConnect(c *gin.Context) {
	if h.token == "" {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Probe connections are disabled.")
		return
	}
	auth, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || subtle.ConstantTimeCompare([]byte(auth), []byte(h.token)) != 1 {
		fail(c, http.StatusUnauthorized, "unauthorized", "Send the probe token as a bearer token.")
		return
	}
	conn, err := probeUpgrader.Upgrade(c.Writer, c.Request, nil)
	if err != nil {
		return
	}
	defer conn.Close()
	stop := context.AfterFunc(h.ctx, func() { _ = conn.Close() })
	defer stop()

	conn.SetReadLimit(probe.MessageLimit)
	_ = conn.SetReadDeadline(time.Now().Add(10 * time.Second))
	var hello probe.Message
	if err := conn.ReadJSON(&hello); err != nil || hello.Type != "hello" || !probe.ValidLabel(hello.Region) || !probe.ValidLabel(hello.ID) {
		return
	}
	pc := &probeConn{id: hello.ID, region: hello.Region, conn: conn, send: make(chan probe.Message, probe.Concurrency), pending: make(map[string]chan<- regionalVote)}
	h.mu.Lock()
	if h.clients[pc.id] != nil {
		h.mu.Unlock()
		return
	}
	h.clients[pc.id] = pc
	h.mu.Unlock()
	defer h.disconnect(pc)

	ctx := c.Request.Context()
	if _, err := h.store.UpsertProbe(ctx, pc.id, pc.region); err != nil {
		h.log.Error("register probe", "error", err, "probe", pc.id)
		return
	}
	_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
	if err := conn.WriteJSON(probe.Message{Type: "welcome", ID: pc.id}); err != nil {
		return
	}
	done := make(chan struct{})
	defer close(done)
	go func() {
		for {
			select {
			case <-done:
				return
			case message := <-pc.send:
				_ = conn.SetWriteDeadline(time.Now().Add(5 * time.Second))
				if err := conn.WriteJSON(message); err != nil {
					_ = conn.Close()
					return
				}
			}
		}
	}()
	for {
		_ = conn.SetReadDeadline(time.Now().Add(45 * time.Second))
		var msg probe.Message
		if err := conn.ReadJSON(&msg); err != nil {
			return
		}
		switch msg.Type {
		case "heartbeat":
			if _, err := h.store.UpsertProbe(ctx, pc.id, pc.region); err != nil {
				h.log.Warn("refresh probe heartbeat", "error", err, "probe", pc.id)
			}
			select {
			case pc.send <- probe.Message{Type: "heartbeat"}:
			default:
				return
			}
		case "result":
			h.receiveVote(pc, msg)
		default:
			return
		}
	}
}

func (h *ProbeAPI) disconnect(pc *probeConn) {
	h.mu.Lock()
	defer h.mu.Unlock()
	delete(h.clients, pc.id)
	for _, ch := range pc.pending {
		ch <- regionalVote{region: pc.region}
	}
	clear(pc.pending)
}

func (h *ProbeAPI) receiveVote(pc *probeConn, msg probe.Message) {
	if msg.Result == nil {
		return
	}
	switch msg.Result.Status {
	case "up", "degraded", "down":
	default:
		return
	}
	if ms := msg.Result.LatencyMS; ms != nil && (*ms < 0 || *ms > 600000) {
		return
	}
	h.mu.Lock()
	defer h.mu.Unlock()
	if ch := pc.pending[msg.ID]; ch != nil {
		delete(pc.pending, msg.ID)
		ch <- regionalVote{region: pc.region, outcome: msg.Result}
	}
}

func (h *ProbeAPI) EnqueueCheck(m store.Monitor) error {
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.active[m.ID] {
		return nil
	}
	if m.Region == "" || m.PausedAt != nil {
		return errors.New("monitor is not assigned to a running probe")
	}
	regions := strings.Split(m.Region, ",")
	job := probe.Job{Type: m.Type, Target: m.Target, Interval: m.IntervalSeconds, Timeout: m.TimeoutSeconds, Retries: m.Retries, Config: m.Config}
	dispatchID := id.New("run")
	results := make(chan regionalVote, len(regions))
	sent := make([]*probeConn, 0, len(regions))
	for _, region := range regions {
		for _, pc := range h.clients {
			if pc.region != region || len(pc.pending) >= probe.Concurrency {
				continue
			}
			select {
			case pc.send <- probe.Message{Type: "check", ID: dispatchID, Job: &job}:
				pc.pending[dispatchID] = results
				sent = append(sent, pc)
			default:
				continue
			}
			break
		}
	}
	if len(sent) == 0 {
		return errors.New("no assigned probe is available")
	}
	h.active[m.ID] = true
	go h.finishRound(m, dispatchID, results, sent, job.Deadline())
	return nil
}

func (h *ProbeAPI) finishRound(m store.Monitor, dispatchID string, results <-chan regionalVote, sent []*probeConn, timeout time.Duration) {
	defer func() {
		h.mu.Lock()
		defer h.mu.Unlock()
		delete(h.active, m.ID)
		for _, pc := range sent {
			delete(pc.pending, dispatchID)
		}
	}()
	timer := time.NewTimer(timeout)
	defer timer.Stop()
	votes := make(map[string]check.Outcome)
collect:
	for range sent {
		select {
		case <-h.ctx.Done():
			return
		case <-timer.C:
			break collect
		case vote := <-results:
			if vote.outcome != nil {
				votes[vote.region] = *vote.outcome
			}
		}
	}
	ctx, cancel := context.WithTimeout(h.ctx, 10*time.Second)
	defer cancel()
	if err := h.deps.RecordProbeRound(ctx, m, votes); err != nil {
		h.log.Error("record probe round", "error", err, "monitor", m.ID)
	}
}

func (h *ProbeAPI) listProbes(c *gin.Context) {
	probes, err := h.store.ListProbes(c.Request.Context())
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not read probes.")
		return
	}
	h.mu.Lock()
	for i := range probes {
		probes[i].Connected = h.clients[probes[i].ID] != nil
	}
	h.mu.Unlock()
	c.JSON(http.StatusOK, gin.H{"probes": probes, "enabled": h.token != ""})
}

func (h *ProbeAPI) deleteProbe(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	id := c.Param("id")
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[id] != nil {
		fail(c, http.StatusConflict, "probe_connected", "Stop the probe before removing its registration.")
		return
	}
	err := h.store.DeleteProbe(c.Request.Context(), id)
	if errors.Is(err, store.ErrNotFound) {
		fail(c, http.StatusNotFound, "not_found", "Probe not found.")
		return
	}
	if err != nil {
		fail(c, http.StatusServiceUnavailable, "unavailable", "Could not remove the probe.")
		return
	}
	c.Status(http.StatusNoContent)
}

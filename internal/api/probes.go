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
	id          string
	workspaceID string
	region      string
	conn        *websocket.Conn
	send        chan probe.Message
	pending     map[string]chan<- regionalVote
}

func probeClientKey(workspaceID, id string) string {
	return workspaceID + "\x00" + id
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
	auth, ok := strings.CutPrefix(c.GetHeader("Authorization"), "Bearer ")
	if !ok || strings.TrimSpace(auth) == "" {
		if h.token == "" && h.store == nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Probe connections are disabled.")
			return
		}
		fail(c, http.StatusUnauthorized, "unauthorized", "Send the probe token or a probes:write API key as a bearer token.")
		return
	}
	ctx := c.Request.Context()
	workspaceID := ""
	switch {
	case strings.HasPrefix(auth, "cn_") && h.store != nil:
		key, err := h.store.AuthenticateAPIKey(ctx, tokenHash(auth))
		if errors.Is(err, store.ErrNotFound) {
			fail(c, http.StatusUnauthorized, "unauthorized", "That API key is not valid, or it was revoked.")
			return
		}
		if err != nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Could not verify the API key.")
			return
		}
		if !scopeAllowed(key.Scopes, "probes:write") {
			fail(c, http.StatusForbidden, "missing_scope", "This API key lacks probes:write.")
			return
		}
		workspaceID = key.WorkspaceID
	case h.token != "" && subtle.ConstantTimeCompare([]byte(auth), []byte(h.token)) == 1:
		// The legacy shared probe token deliberately maps to the default workspace.
		workspaceID = store.DefaultWorkspaceID
	default:
		if h.token == "" && h.store == nil {
			fail(c, http.StatusServiceUnavailable, "unavailable", "Probe connections are disabled.")
			return
		}
		fail(c, http.StatusUnauthorized, "unauthorized", "Send the probe token or a probes:write API key as a bearer token.")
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
	wsCtx := store.WithWorkspace(ctx, workspaceID)
	wsStore := h.store.ForWorkspace(workspaceID)
	if _, err := wsStore.UpsertProbe(wsCtx, hello.ID, hello.Region); err != nil {
		h.log.Error("register probe", "error", err, "probe", hello.ID, "workspace", workspaceID)
		return
	}
	pc := &probeConn{id: hello.ID, workspaceID: workspaceID, region: hello.Region, conn: conn, send: make(chan probe.Message, probe.Concurrency), pending: make(map[string]chan<- regionalVote)}
	key := probeClientKey(workspaceID, pc.id)
	h.mu.Lock()
	if h.clients[key] != nil {
		h.mu.Unlock()
		return
	}
	h.clients[key] = pc
	h.mu.Unlock()
	defer h.disconnect(pc)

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
			if _, err := wsStore.UpsertProbe(wsCtx, pc.id, pc.region); err != nil {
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
	delete(h.clients, probeClientKey(pc.workspaceID, pc.id))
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
	// Monitors always carry a project; empty IDs are legacy and keep ws_default.
	workspaceID := store.DefaultWorkspaceID
	if m.ProjectID != "" && h.store != nil {
		proj, err := h.store.ProjectByID(h.ctx, m.ProjectID)
		if err != nil {
			return err
		}
		workspaceID = proj.WorkspaceID
	}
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
			if pc.workspaceID != workspaceID || pc.region != region || len(pc.pending) >= probe.Concurrency {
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
	wsID := workspaceOf(c)
	h.mu.Lock()
	for i := range probes {
		probes[i].Connected = h.clients[probeClientKey(wsID, probes[i].ID)] != nil
	}
	h.mu.Unlock()
	c.JSON(http.StatusOK, gin.H{"probes": probes, "enabled": h.token != "" || h.store != nil})
}

func (h *ProbeAPI) deleteProbe(c *gin.Context) {
	if !requireWrite(c) {
		return
	}
	probeID := c.Param("id")
	wsID := workspaceOf(c)
	h.mu.Lock()
	defer h.mu.Unlock()
	if h.clients[probeClientKey(wsID, probeID)] != nil {
		fail(c, http.StatusConflict, "probe_connected", "Stop the probe before removing its registration.")
		return
	}
	err := h.store.DeleteProbe(c.Request.Context(), probeID)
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

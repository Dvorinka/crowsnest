package api

import (
	"context"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/check"
	"github.com/Dvorinka/crowsnest/internal/probe"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
	"github.com/Dvorinka/crowsnest/internal/work"
)

func TestRegionalProbeRoundEndToEnd(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	token := strings.Repeat("x", 32)
	p := NewProbeAPI(ctx, st, log, work.Deps{Store: st, Log: log}, token)
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, Probe: p, Log: log}))
	defer srv.Close()
	defer stop()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + probe.ConnectPath
	_, resp, err := websocket.DefaultDialer.DialContext(ctx, ws, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("unauthenticated upgrade: response %v, error %v", resp, err)
	}
	_ = resp.Body.Close()

	var failing atomic.Bool
	target := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, _ *http.Request) {
		if failing.Load() {
			w.WriteHeader(http.StatusServiceUnavailable)
		}
	}))
	defer target.Close()

	for _, cfg := range []probe.Config{
		{Server: srv.URL, Token: token, Region: "east", Name: "east", AllowPrivate: false},
		{Server: srv.URL, Token: token, Region: "west", Name: "west", AllowPrivate: true},
	} {
		go func() { _ = probe.Run(ctx, cfg, log) }()
	}

	m, err := st.CreateMonitor(ctx, store.Monitor{
		Name: "Regional HTTP", Type: "http", Target: target.URL, IntervalSeconds: 60, TimeoutSeconds: 2,
		Region: "east,west", MinRegions: 2, RequiredRegions: 2,
	})
	if err != nil {
		t.Fatal(err)
	}

	waitFor := func(description string, ready func() bool) {
		t.Helper()
		deadline := time.Now().Add(5 * time.Second)
		for time.Now().Before(deadline) {
			if ready() {
				return
			}
			time.Sleep(10 * time.Millisecond)
		}
		t.Fatalf("timed out waiting for %s", description)
	}
	waitFor("two probes", func() bool {
		p.mu.Lock()
		defer p.mu.Unlock()
		return len(p.clients) == 2
	})

	assertRound := func(status string, samples, outages int, wantOpen bool) {
		t.Helper()
		m, err := st.MonitorByID(ctx, m.ID)
		if err != nil {
			t.Fatal(err)
		}
		if err := p.EnqueueCheck(m); err != nil {
			t.Fatal(err)
		}
		waitFor("completed check round", func() bool {
			p.mu.Lock()
			defer p.mu.Unlock()
			return !p.active[m.ID]
		})
		current, err := st.MonitorByID(ctx, m.ID)
		if err != nil || current.Status != status {
			t.Fatalf("status: got %s (%v), want %s", current.Status, err, status)
		}
		results, err := st.RecentCheckResults(ctx, m.ID, 10)
		if err != nil || len(results) != samples {
			t.Fatalf("aggregate history: %d samples (%v)", len(results), err)
		}
		regional, err := st.LatestRegionalResults(ctx, m.ID, []string{"east", "west"})
		if err != nil || len(regional) != 2 {
			t.Fatalf("regional evidence: %d results (%v)", len(regional), err)
		}
		incidents, err := st.IncidentsByMonitor(ctx, m.ID, 10)
		if err != nil || len(incidents) != outages {
			t.Fatalf("incidents: got %d (%v), want %d", len(incidents), err, outages)
		}
		if outages > 0 && (incidents[0].State == "open") != wantOpen {
			t.Fatalf("incident state %q, open expected %t", incidents[0].State, wantOpen)
		}
	}

	assertRound("degraded", 1, 0, false)
	failing.Store(true)
	assertRound("down", 2, 1, true)
	failing.Store(false)
	assertRound("degraded", 3, 1, false)
}

func TestProbeVoteRequiresMatchingAssignment(t *testing.T) {
	h := &ProbeAPI{}
	votes := make(chan regionalVote, 2)
	east := &probeConn{region: "east", pending: map[string]chan<- regionalVote{"assigned": votes}}
	west := &probeConn{region: "west", pending: make(map[string]chan<- regionalVote)}
	msg := probe.Message{Type: "result", ID: "assigned", Result: &check.Outcome{Status: "down"}}
	h.receiveVote(west, msg)
	h.receiveVote(east, msg)
	h.receiveVote(east, msg)
	if len(votes) != 1 {
		t.Fatalf("got %d votes, want one", len(votes))
	}
	if vote := <-votes; vote.region != "east" || vote.outcome.Status != "down" {
		t.Fatalf("unexpected vote: %+v", vote)
	}
}

func TestProbeWorkspaceIsolationAndAPIKeyAuth(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	if _, err := pool.Exec(ctx, `
		INSERT INTO workspace (id, name, slug) VALUES ('ws_b', 'Workspace B', 'ws-b');
		INSERT INTO project (id, workspace_id, name, slug) VALUES ('proj_b', 'ws_b', 'Project B', 'proj-b');
		INSERT INTO users (id, email, name, password_hash, role, last_project_id) VALUES ('usr_a', 'a@example.test', 'A', 'hash', 'owner', 'proj_default'), ('usr_b', 'b@example.test', 'B', 'hash', 'owner', 'proj_b');
		INSERT INTO workspace_member (workspace_id, user_id, role) VALUES ('ws_default', 'usr_a', 'owner'), ('ws_b', 'usr_b', 'owner');
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ('proj_b', 'uptime', true, '{}', 30);
		INSERT INTO project_module (project_id, module, enabled, settings, retention_days) VALUES ('proj_default', 'uptime', true, '{}', 30)
		ON CONFLICT (project_id, module) DO UPDATE SET enabled = true;
	`); err != nil {
		t.Fatal(err)
	}
	tokenA := "cn_probe_key_workspace_a_12345"
	tokenB := "cn_probe_key_workspace_b_12345"
	projDefault := "proj_default"
	projB := "proj_b"
	if _, err := st.CreateAPIKey(ctx, "usr_a", "ws_default", &projDefault, "Probe A", tokenA[:12], tokenHash(tokenA), []string{"probes:write", "monitors:read"}); err != nil {
		t.Fatal(err)
	}
	if _, err := st.CreateAPIKey(ctx, "usr_b", "ws_b", &projB, "Probe B", tokenB[:12], tokenHash(tokenB), []string{"probes:write", "monitors:read"}); err != nil {
		t.Fatal(err)
	}
	p := NewProbeAPI(ctx, st, log, work.Deps{Store: st, Log: log}, "")
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, Probe: p, Log: log}))
	defer srv.Close()

	wsURL := strings.Replace(srv.URL, "http://", "ws://", 1) + probe.ConnectPath
	headersA := http.Header{"Authorization": []string{"Bearer " + tokenA}}
	connA, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, headersA)
	if err != nil {
		t.Fatalf("dial workspace A probe: %v", err)
	}
	defer connA.Close()
	if err := connA.WriteJSON(probe.Message{Type: "hello", ID: "edge-1", Region: "eu"}); err != nil {
		t.Fatal(err)
	}
	var welcome probe.Message
	if err := connA.ReadJSON(&welcome); err != nil || welcome.Type != "welcome" {
		t.Fatalf("welcome = %+v err=%v", welcome, err)
	}

	// Workspace B cannot hijack probe ID "edge-1" owned by workspace A.
	headersB := http.Header{"Authorization": []string{"Bearer " + tokenB}}
	connB, _, err := websocket.DefaultDialer.DialContext(ctx, wsURL, headersB)
	if err == nil {
		_ = connB.WriteJSON(probe.Message{Type: "hello", ID: "edge-1", Region: "eu"})
		_ = connB.SetReadDeadline(time.Now().Add(500 * time.Millisecond))
		var resp probe.Message
		if err := connB.ReadJSON(&resp); err == nil && resp.Type == "welcome" {
			t.Fatal("workspace B hijacked workspace A probe ID")
		}
		_ = connB.Close()
	}

	// Workspace B monitor cannot dispatch checks to workspace A's probe.
	ctxB := store.WithProject(ctx, "proj_b")
	monB, err := st.ForProject("proj_b").CreateMonitor(ctxB, store.Monitor{
		Name: "B Regional", Type: "http", Target: "https://example.test", IntervalSeconds: 60, TimeoutSeconds: 2,
		Region: "eu", MinRegions: 1, RequiredRegions: 1,
	})
	if err != nil {
		t.Fatal(err)
	}
	if err := p.EnqueueCheck(monB); err == nil {
		t.Fatal("expected EnqueueCheck for workspace B to fail when only workspace A has a probe")
	}

	// ListProbes returns edge-1 only to workspace A.
	listReq := func(tok string) string {
		req, _ := http.NewRequestWithContext(ctx, http.MethodGet, srv.URL+"/api/v1/probes", nil)
		req.Header.Set("Authorization", "Bearer "+tok)
		resp, err := http.DefaultClient.Do(req)
		if err != nil {
			t.Fatal(err)
		}
		defer resp.Body.Close()
		b, _ := io.ReadAll(resp.Body)
		return string(b)
	}
	if got := listReq(tokenA); !strings.Contains(got, "edge-1") {
		t.Fatalf("workspace A probes missing edge-1: %s", got)
	}
	if got := listReq(tokenB); strings.Contains(got, "edge-1") {
		t.Fatalf("workspace B probes leaked edge-1: %s", got)
	}
}

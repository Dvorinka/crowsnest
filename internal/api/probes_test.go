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

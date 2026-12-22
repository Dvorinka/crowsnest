package api

import (
	"context"
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
	"github.com/Dvorinka/crowsnest/internal/store"
	"github.com/Dvorinka/crowsnest/internal/testdb"
)

func TestAgentConnectUnauthenticated(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, AgentToken: strings.Repeat("x", 32), Log: log}))
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + proto.ConnectPath
	_, resp, err := websocket.DefaultDialer.DialContext(ctx, ws, nil)
	if err == nil || resp == nil || resp.StatusCode != http.StatusUnauthorized {
		t.Fatalf("expected 401 without auth: response %v, error %v", resp, err)
	}
	_ = resp.Body.Close()
}

func TestAgentConnectHandshakeAndHeartbeat(t *testing.T) {
	pool := testdb.New(t)
	st := store.New(pool)
	log := slog.New(slog.NewTextHandler(io.Discard, nil))
	ctx, stop := context.WithCancel(t.Context())
	defer stop()
	token := strings.Repeat("x", 32)
	srv := httptest.NewServer(New(Deps{DB: pool, Store: st, AgentToken: token, Log: log, Version: "test"}))
	defer srv.Close()

	ws := strings.Replace(srv.URL, "http://", "ws://", 1) + proto.ConnectPath
	dialer := websocket.DefaultDialer
	header := http.Header{"Authorization": []string{"Bearer " + token}}
	conn, _, err := dialer.DialContext(ctx, ws, header)
	if err != nil {
		t.Fatalf("dial: %v", err)
	}
	defer conn.Close()
	conn.SetReadDeadline(time.Now().Add(10 * time.Second))

	// Send hello.
	hello := proto.Frame{Type: "hello", Name: "node-1", Region: "east", Version: "dev"}
	raw, err := proto.Encode(hello)
	if err != nil {
		t.Fatalf("encode hello: %v", err)
	}
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, raw); err != nil {
		t.Fatalf("write hello: %v", err)
	}

	// Read welcome.
	_, data, err := conn.ReadMessage()
	if err != nil {
		t.Fatalf("read welcome: %v", err)
	}
	welcome, err := proto.Decode(data)
	if err != nil || welcome.Type != "welcome" || welcome.Name != "node-1" {
		t.Fatalf("unexpected welcome: %+v err %v", welcome, err)
	}

	// Send a heartbeat.
	hb := proto.Frame{Type: "heartbeat"}
	hbRaw, _ := proto.Encode(hb)
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, hbRaw); err != nil {
		t.Fatalf("write heartbeat: %v", err)
	}

	// Send metrics.
	sample := proto.HostSample{Hostname: "node-1", CPUPct: 12.5, MemoryBytes: 1024}
	mfRaw, _ := proto.Encode(proto.Frame{Type: "metrics", Metrics: &sample})
	conn.SetWriteDeadline(time.Now().Add(10 * time.Second))
	if err := conn.WriteMessage(websocket.BinaryMessage, mfRaw); err != nil {
		t.Fatalf("write metrics: %v", err)
	}

	// Wait for heartbeat/metrics to be processed.
	deadline := time.Now().Add(5 * time.Second)
	var host *store.Host
	for time.Now().Before(deadline) {
		list, err := st.ListHosts(ctx, "agent")
		if err != nil {
			t.Fatalf("list hosts: %v", err)
		}
		if len(list) == 1 && list[0].Name == "node-1" {
			host = list[0]
			if host.Status == "up" && host.LatestMetrics != nil {
				break
			}
		}
		time.Sleep(50 * time.Millisecond)
	}
	if host == nil {
		t.Fatalf("expected one host node-1")
	}
	if host.Status != "up" {
		t.Fatalf("expected up status, got %q", host.Status)
	}
	var m map[string]any
	if err := json.Unmarshal(host.LatestMetrics, &m); err != nil {
		t.Fatalf("latest metrics: %v", err)
	}
	if m["cpuPct"] != 12.5 {
		t.Fatalf("unexpected metrics: %v", m)
	}
}

package agent

import (
	"context"
	"net/http"
	"net/http/httptest"
	"sync"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/agent/proto"
)

func TestRingBufferOverflowAndDrain(t *testing.T) {
	b := NewRingBuffer(2)
	b.Push(proto.Frame{Type: "metrics", ID: "1"})
	b.Push(proto.Frame{Type: "metrics", ID: "2"})
	b.Push(proto.Frame{Type: "metrics", ID: "3"})
	got := b.Drain()
	if len(got) != 2 || got[0].ID != "2" || got[1].ID != "3" {
		t.Fatalf("unexpected ring buffer drain: %+v", got)
	}
	if b.Len() != 0 {
		t.Fatalf("expected empty buffer after drain, got %d", b.Len())
	}
}

func TestAgentCBORHandshakeAndReplay(t *testing.T) {
	up := websocket.Upgrader{CheckOrigin: func(r *http.Request) bool { return true }}
	var mu sync.Mutex
	var gotTypes []string
	var gotReplay bool
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != proto.ConnectPath || r.Header.Get("Authorization") != "Bearer cnag_test" {
			http.Error(w, "unauthorized", http.StatusUnauthorized)
			return
		}
		c, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer c.Close()
		_, raw, err := c.ReadMessage()
		if err != nil {
			return
		}
		f, err := proto.Decode(raw)
		if err != nil || f.Type != "hello" {
			return
		}
		welcome, _ := proto.Encode(proto.Frame{Type: "welcome", Name: "node-1"})
		_ = c.WriteMessage(websocket.BinaryMessage, welcome)
		for range 2 {
			_, raw, err := c.ReadMessage()
			if err != nil {
				return
			}
			msg, err := proto.Decode(raw)
			if err != nil {
				return
			}
			mu.Lock()
			gotTypes = append(gotTypes, msg.Type)
			if msg.ID == "buffered-1" {
				gotReplay = true
			}
			mu.Unlock()
		}
	}))
	defer srv.Close()

	buf := NewRingBuffer(10)
	buf.Push(proto.Frame{Type: "metrics", ID: "buffered-1", Metrics: &proto.HostSample{Hostname: "node-1", CPUPct: 12.5}})
	endpoint, err := wsURL(srv.URL)
	if err != nil {
		t.Fatal(err)
	}
	ctx, cancel := context.WithTimeout(context.Background(), 2*time.Second)
	defer cancel()
	_ = session(ctx, endpoint, Config{Server: srv.URL, Token: "cnag_test", Name: "node-1", Interval: 100 * time.Millisecond, ChecksOnly: true}, nil, nil, buf, nil)
	mu.Lock()
	defer mu.Unlock()
	if !gotReplay {
		t.Fatalf("buffered frame was not replayed; got types %v", gotTypes)
	}
}

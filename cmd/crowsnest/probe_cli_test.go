package main

import (
	"context"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/gorilla/websocket"

	"github.com/Dvorinka/crowsnest/internal/probe"
)

func TestProbeCLIAndAgentChecksOnlyShareProbePath(t *testing.T) {
	helloCh := make(chan probe.Message, 2)
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.URL.Path != probe.ConnectPath {
			http.NotFound(w, r)
			return
		}
		up := websocket.Upgrader{}
		conn, err := up.Upgrade(w, r, nil)
		if err != nil {
			return
		}
		defer conn.Close()
		var hello probe.Message
		if err := conn.ReadJSON(&hello); err != nil {
			return
		}
		helloCh <- hello
		_ = conn.WriteJSON(probe.Message{Type: "welcome", ID: hello.ID})
		for {
			if _, _, err := conn.ReadMessage(); err != nil {
				return
			}
		}
	}))
	defer srv.Close()

	env := map[string]string{
		"CROWSNEST_PROBE_SERVER": srv.URL,
		"CROWSNEST_PROBE_TOKEN":  strings.Repeat("k", 32),
		"CROWSNEST_PROBE_REGION": "eu-west",
		"CROWSNEST_PROBE_NAME":   "eu-west-1",
	}
	getenv := func(key string) string { return env[key] }

	for _, args := range [][]string{{"probe"}, {"agent", "--checks-only"}} {
		ctx, cancel := context.WithCancel(context.Background())
		errCh := make(chan error, 1)
		go func() { errCh <- run(ctx, args, getenv, &strings.Builder{}) }()
		select {
		case hello := <-helloCh:
			if hello.Type != "hello" || hello.ID != "eu-west-1" || hello.Region != "eu-west" {
				t.Fatalf("%v hello = %+v", args, hello)
			}
		case <-time.After(5 * time.Second):
			cancel()
			t.Fatalf("%v did not connect to the probe API", args)
		}
		cancel()
		select {
		case err := <-errCh:
			if err != nil {
				t.Fatalf("%v returned error after cancel: %v", args, err)
			}
		case <-time.After(5 * time.Second):
			t.Fatalf("%v did not stop after cancel", args)
		}
	}

	for _, args := range [][]string{{"probe"}, {"agent", "--checks-only"}} {
		var out strings.Builder
		err := run(context.Background(), args, func(string) string { return "" }, &out)
		if err == nil || !strings.Contains(err.Error(), "probe token") {
			t.Fatalf("%v error = %v, want missing probe token validation", args, err)
		}
	}
}

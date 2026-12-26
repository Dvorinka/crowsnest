package main

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Dvorinka/crowsnest/internal/ingest/sentry"
)

func TestLoadtestProtocols(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		if r.Header.Get("Content-Type") == "application/x-sentry-envelope" {
			w.WriteHeader(http.StatusOK)
		} else {
			w.WriteHeader(http.StatusAccepted)
		}
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": 5})
	}))
	defer srv.Close()

	for _, proto := range []string{"http", "posthog", "segment", "webhook", "errors", "traces", "logs", "loki"} {
		cfg := config{
			baseURL:     srv.URL,
			key:         "cni_test_secret_1234567890",
			protocol:    proto,
			slug:        "demo",
			dsnProject:  7,
			concurrency: 2,
			duration:    80 * time.Millisecond,
			batchSize:   5,
			useGzip:     proto == "posthog" || proto == "traces" || proto == "loki",
		}
		rep, err := run(context.Background(), srv.Client(), cfg)
		if err != nil {
			t.Fatalf("%s error: %v", proto, err)
		}
		if rep.Requests == 0 || rep.Accepted == 0 || rep.Errors != 0 {
			t.Fatalf("%s unexpected report: %+v", proto, rep)
		}
	}
	if hits.Load() == 0 {
		t.Fatal("expected test server hits")
	}
}

func TestLoadtestErrorsEnvelopeEndpointAndItems(t *testing.T) {
	var checked atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodPost {
			t.Errorf("method = %s", r.Method)
		}
		if r.URL.Path != "/api/42/envelope/" {
			t.Errorf("path = %s", r.URL.Path)
		}
		if got := r.URL.Query().Get("sentry_key"); got != "pubkey" {
			t.Errorf("sentry_key = %q", got)
		}
		if got := r.Header.Get("Content-Type"); got != "application/x-sentry-envelope" {
			t.Errorf("content-type = %q", got)
		}
		body, err := io.ReadAll(r.Body)
		if err != nil {
			t.Errorf("read body: %v", err)
		}
		env, err := sentry.ParseEnvelope(body)
		if err != nil {
			t.Errorf("parse envelope: %v", err)
		} else if len(env.Items) != 3 {
			t.Errorf("items = %d, want 3", len(env.Items))
		} else {
			for _, item := range env.Items {
				if item.Header.Type != "event" || !strings.Contains(string(item.Payload), "synthetic load test error") {
					t.Errorf("item = %+v payload=%s", item.Header, item.Payload)
				}
			}
		}
		checked.Add(1)
		w.Header().Set("Content-Type", "application/json")
		_ = json.NewEncoder(w).Encode(map[string]any{"id": "ok"})
	}))
	defer srv.Close()

	cfg := config{baseURL: srv.URL, key: "pubkey", protocol: "errors", dsnProject: 42, batchSize: 3, concurrency: 2, duration: 80 * time.Millisecond}
	rep, err := run(context.Background(), srv.Client(), cfg)
	if err != nil {
		t.Fatalf("errors loadtest: %v", err)
	}
	if checked.Load() == 0 || rep.Requests == 0 || rep.Accepted != rep.Requests*3 || rep.Errors != 0 {
		t.Fatalf("checked=%d report=%+v", checked.Load(), rep)
	}
}

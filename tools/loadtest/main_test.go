package main

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"sync/atomic"
	"testing"
	"time"
)

func TestLoadtestProtocols(t *testing.T) {
	var hits atomic.Int64
	srv := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		hits.Add(1)
		w.Header().Set("Content-Type", "application/json")
		w.WriteHeader(http.StatusAccepted)
		_ = json.NewEncoder(w).Encode(map[string]any{"accepted": 5})
	}))
	defer srv.Close()

	for _, proto := range []string{"http", "posthog", "segment", "webhook"} {
		cfg := config{
			baseURL:     srv.URL,
			key:         "cni_test_secret_1234567890",
			protocol:    proto,
			slug:        "demo",
			concurrency: 2,
			duration:    80 * time.Millisecond,
			batchSize:   5,
			useGzip:     proto == "posthog",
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

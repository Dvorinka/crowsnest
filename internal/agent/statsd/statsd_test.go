package statsd

import (
	"testing"
	"time"
)

func TestParseAndDrainDogStatsD(t *testing.T) {
	s := New(":0", "web-1")
	n := s.IngestPacket([]byte("http.requests:2|c|@0.5|#env:prod,route:/api\napp.mem:42.5|g|#service:api\nreq.ms:10|ms|#env:prod\nreq.ms:30|ms|#env:prod\ninvalid_line\n"))
	if n != 4 {
		t.Fatalf("ingested %d lines, want 4", n)
	}
	samples := s.Drain(time.Unix(1700000000, 0))
	if len(samples) != 3 {
		t.Fatalf("got %d samples, want 3: %+v", len(samples), samples)
	}
	vals := map[string]float64{}
	for _, sm := range samples {
		for _, l := range sm.Labels {
			if l.Name == "__name__" {
				vals[l.Value] = sm.Value
			}
		}
	}
	if vals["http_requests"] != 4 {
		t.Fatalf("http_requests = %v, want 4", vals["http_requests"])
	}
	if vals["app_mem"] != 42.5 {
		t.Fatalf("app_mem = %v, want 42.5", vals["app_mem"])
	}
	if vals["req_ms"] != 20 {
		t.Fatalf("req_ms avg = %v, want 20", vals["req_ms"])
	}
	if len(s.Drain(time.Now())) != 0 {
		t.Fatal("expected empty second drain")
	}
}

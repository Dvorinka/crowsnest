package statsd

import (
	"context"
	"strings"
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

func TestParseLineRules(t *testing.T) {
	metric, ok := ParseLine("  api.v1-latency:12.5|ms|@0.25|#env:prod,plain,odd key: value  ")
	if !ok {
		t.Fatal("expected metric line to parse")
	}
	if metric.Name != "api_v1_latency" {
		t.Fatalf("name = %q", metric.Name)
	}
	if metric.Type != "ms" || metric.Value != 12.5 || metric.Rate != 0.25 {
		t.Fatalf("unexpected metric %+v", metric)
	}
	if metric.Labels["env"] != "prod" || metric.Labels["plain"] != "true" || metric.Labels["odd_key"] != "value" {
		t.Fatalf("unexpected labels %+v", metric.Labels)
	}

	leadingDigit, ok := ParseLine("9live.metric:1|c|@0|@1.5")
	if !ok || leadingDigit.Name != "m_9live_metric" || leadingDigit.Rate != 1 {
		t.Fatalf("leading digit metric = %+v, ok = %v", leadingDigit, ok)
	}

	for _, line := range []string{"", "no_colon", ":1|c", "x:abc|c", "x:NaN|g", "x:+Inf|g", "x:1|unknown", "x:1"} {
		if parsed, ok := ParseLine(line); ok {
			t.Fatalf("ParseLine(%q) unexpectedly accepted %+v", line, parsed)
		}
	}
}

func TestAggregationAndHostLabel(t *testing.T) {
	s := New(":0", "node-a")
	packet := strings.Join([]string{
		"gauge.one:1|g|#env:prod",
		"gauge.one:7|g|#env:prod",
		"gauge.hosted:9|g|#host:node-b",
		"hist.ms:10|h",
		"hist.ms:30|h",
		"dist.ms:5|d",
		"dist.ms:15|d",
		"members:101|s",
		"members:202|s",
		"counter.hit:3|c|@0.5",
	}, "\n")
	if got := s.IngestPacket([]byte(packet)); got != 10 {
		t.Fatalf("ingested %d, want 10", got)
	}
	samples := s.Drain(time.Unix(1700000000, 123000000))
	if len(samples) != 6 {
		t.Fatalf("got %d samples, want 6: %+v", len(samples), samples)
	}
	type found struct {
		value float64
		host  string
	}
	got := map[string]found{}
	for _, sample := range samples {
		var name string
		pair := found{}
		for _, label := range sample.Labels {
			switch label.Name {
			case "__name__":
				name = label.Value
			case "host":
				pair.host = label.Value
			}
		}
		pair.value = sample.Value
		got[name] = pair
		if sample.TimestampMS != 1700000000123 {
			t.Fatalf("timestamp = %d", sample.TimestampMS)
		}
	}
	want := map[string]found{
		"gauge_one":    {value: 7, host: "node-a"},
		"gauge_hosted": {value: 9, host: "node-b"},
		"hist_ms":      {value: 20, host: "node-a"},
		"dist_ms":      {value: 10, host: "node-a"},
		"members":      {value: 202, host: "node-a"},
		"counter_hit":  {value: 6, host: "node-a"},
	}
	for name, expected := range want {
		if got[name] != expected {
			t.Fatalf("%s = %+v, want %+v", name, got[name], expected)
		}
	}
}

func TestRunReturnsErrorForInvalidAddress(t *testing.T) {
	s := New("not-an-address", "")
	if err := s.Run(context.Background()); err == nil {
		t.Fatal("expected listen error")
	}
}

func TestRunStopsWhenContextCancelled(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	s := New("127.0.0.1:0", "")
	if err := s.Run(ctx); err != nil {
		t.Fatalf("Run returned %v", err)
	}
}

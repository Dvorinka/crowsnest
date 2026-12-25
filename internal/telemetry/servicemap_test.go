package telemetry

import (
	"testing"
	"time"
)

func TestBuildServiceMapMultiServiceFixture(t *testing.T) {
	now := time.Now().UTC().Truncate(time.Minute)
	start := now.Add(-time.Hour)
	services := []ServiceMetric{
		{ServiceName: "edge", RequestCount: 100, ErrorCount: 1, DurationSum: 5e9, P95: 80e6},
		{ServiceName: "api", RequestCount: 90, ErrorCount: 3, DurationSum: 20e9, P95: 300e6},
		{ServiceName: "worker", RequestCount: 20, ErrorCount: 0, DurationSum: 4e9, P95: 200e6},
	}
	deps := []DependencyMetric{
		{ServiceName: "api", DependencyType: "database", DependencySystem: "postgresql", DependencyTarget: "shop", DependencyEntity: "ent_pg", CallCount: 200, ErrorCount: 2, DurationSum: 12e9, P95: 50e6},
		{ServiceName: "api", DependencyType: "database", DependencySystem: "redis", DependencyTarget: "cache", DependencyEntity: "ent_redis", CallCount: 150, ErrorCount: 0, DurationSum: 4e9, P95: 5e6},
		{ServiceName: "worker", DependencyType: "queue", DependencySystem: "kafka", DependencyTarget: "orders", DependencyEntity: "ent_queue", CallCount: 50, ErrorCount: 0, DurationSum: 5e9, P95: 20e6},
		{ServiceName: "api", DependencyType: "http", DependencySystem: "http", DependencyTarget: "pay.example", DependencyEntity: "ent_pay", CallCount: 30, ErrorCount: 1, DurationSum: 3e9, P95: 150e6},
	}
	spans := []SpanEdge{
		// edge client -> api server (written kinds): caller duration 250ms used.
		{TraceID: "t1", SpanID: "c1", ServiceName: "edge", SpanKind: "client", EffectiveKind: "client", StatusCode: "ok", Duration: 250_000_000, Timestamp: now},
		{TraceID: "t1", SpanID: "s1", ParentSpanID: "c1", ServiceName: "api", SpanKind: "server", EffectiveKind: "server", StatusCode: "error", Duration: 200_000_000, Timestamp: now},
		// api client -> worker server (inferred because worker kind unspecified).
		{TraceID: "t1", SpanID: "c2", ParentSpanID: "s1", ServiceName: "api", SpanKind: "client", EffectiveKind: "client", StatusCode: "ok", Duration: 120_000_000, Timestamp: now},
		{TraceID: "t1", SpanID: "s2", ParentSpanID: "c2", ServiceName: "worker", SpanKind: "", EffectiveKind: "server", StatusCode: "ok", Duration: 100_000_000, Timestamp: now},
		// Written client -> server pair with wrong child kind must not produce an edge.
		{TraceID: "t2", SpanID: "c3", ServiceName: "edge", SpanKind: "client", EffectiveKind: "client", StatusCode: "ok", Duration: 10_000_000, Timestamp: now},
		{TraceID: "t2", SpanID: "s3", ParentSpanID: "c3", ServiceName: "worker", SpanKind: "internal", EffectiveKind: "internal", StatusCode: "ok", Duration: 10_000_000, Timestamp: now},
	}
	m := BuildServiceMap(MapInput{
		ProjectID: "proj_a", Start: start, End: now, Services: services, Dependencies: deps, Spans: spans,
		Sparklines: map[string][]float64{"api": {1, 2, 3}}, ServiceEntities: map[string]string{"api": "ent_api"}, MaxSpans: 20000,
	})
	if len(m.Nodes) != 7 {
		t.Fatalf("nodes = %d: %+v", len(m.Nodes), m.Nodes)
	}
	findEdge := func(src, dst string) *Edge {
		for i := range m.Edges {
			if m.Edges[i].Source == src && m.Edges[i].Target == dst {
				return &m.Edges[i]
			}
		}
		return nil
	}
	edgeAPI := findEdge("service:edge", "service:api")
	if edgeAPI == nil || !edgeAPI.Sampled || edgeAPI.CallCount != 1 || edgeAPI.ErrorCount != 1 || edgeAPI.MeanDuration != 250_000_000 {
		t.Fatalf("edge->api = %+v", edgeAPI)
	}
	apiWorker := findEdge("service:api", "service:worker")
	if apiWorker == nil || !apiWorker.Inferred {
		t.Fatalf("api->worker = %+v", apiWorker)
	}
	if bad := findEdge("service:edge", "service:worker"); bad != nil {
		t.Fatalf("mismatched written kinds produced edge: %+v", bad)
	}
	depEdge := findEdge("service:api", "dep:ent_pg")
	if depEdge == nil || depEdge.Sampled || depEdge.CallCount != 200 || depEdge.ErrorRate != 0.01 {
		t.Fatalf("api->postgres = %+v", depEdge)
	}
	for _, n := range m.Nodes {
		if n.ID == "service:api" && (n.EntityID != "ent_api" || n.Health != "warn" || n.Language != "" || len(n.Sparkline) != 3) {
			t.Fatalf("api node = %+v", n)
		}
		if n.ID == "dep:ent_pay" && (n.Type != "http" || n.Health != "warn") {
			t.Fatalf("pay node = %+v", n)
		}
	}
	if m.Sample.SpanCount != len(spans) || m.Sample.MaxSpans != 20000 || m.Sample.Truncated {
		t.Fatalf("sample = %+v", m.Sample)
	}
	// Focus api at one hop returns api, its neighbors (edge, worker, deps) and
	// keeps only edges whose endpoints are both present.
	focused := FilterServiceMap(m, []string{"api"}, 1)
	foundAPI := false
	for _, n := range focused.Nodes {
		if n.ID == "service:api" {
			foundAPI = true
		}
	}
	if !foundAPI || len(focused.Edges) == 0 {
		t.Fatalf("focused = %+v", focused)
	}
	if len(FilterServiceMap(m, []string{"api"}, 2).Nodes) < len(focused.Nodes) {
		t.Fatal("two hops lost nodes")
	}
}

func TestServiceMapHandles200Nodes1000Edges(t *testing.T) {
	now := time.Now().UTC()
	services := make([]ServiceMetric, 0, 200)
	for i := 0; i < 200; i++ {
		services = append(services, ServiceMetric{ServiceName: "svc-" + itoa(i), RequestCount: uint64(100 + i)})
	}
	deps := make([]DependencyMetric, 0, 1000)
	for i := 0; i < 1000; i++ {
		deps = append(deps, DependencyMetric{
			ServiceName: "svc-" + itoa(i%200), DependencyType: "http", DependencySystem: "http",
			DependencyTarget: "host-" + itoa(i%50), DependencyEntity: "ent-" + itoa(i%50), CallCount: 1,
		})
	}
	started := time.Now()
	m := BuildServiceMap(MapInput{ProjectID: "p", Start: now.Add(-time.Hour), End: now, Services: services, Dependencies: deps})
	if len(m.Nodes) != 250 || len(m.Edges) < 200 {
		t.Fatalf("nodes=%d edges=%d", len(m.Nodes), len(m.Edges))
	}
	if elapsed := time.Since(started); elapsed > 2*time.Second {
		t.Fatalf("200 nodes / 1000 edges took %s", elapsed)
	}
}

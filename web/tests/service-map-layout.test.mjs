import assert from "node:assert/strict";
import test from "node:test";
import { buildServiceMapLayout, connectedSubgraph, edgeStrokeWidth } from "../src/lib/service-map-layout.ts";

test("layout orders services left-to-right deterministically and handles cycles", () => {
  const nodes = [
    { id: "service:edge", type: "service", name: "edge", requestCount: 100 },
    { id: "service:api", type: "service", name: "api", requestCount: 90 },
    { id: "service:worker", type: "service", name: "worker", requestCount: 50 },
    { id: "dep:pg", type: "database", name: "postgres", requestCount: 80 },
  ];
  const edges = [
    { source: "service:edge", target: "service:api", callCount: 100 },
    { source: "service:api", target: "service:worker", callCount: 20 },
    { source: "service:worker", target: "service:api", callCount: 2 },
    { source: "service:api", target: "dep:pg", callCount: 80 },
  ];
  const layout = buildServiceMapLayout(nodes, edges);
  assert.equal(layout.nodes.length, 4);
  assert.ok(layout.positions.get("service:edge").x < layout.positions.get("service:api").x);
  assert.ok(layout.positions.get("service:api").x < layout.positions.get("dep:pg").x);

  const path = connectedSubgraph("service:api", edges);
  assert.ok(path.has("service:edge") && path.has("service:api") && path.has("dep:pg"));
  assert.ok(edgeStrokeWidth(1000) > edgeStrokeWidth(10));
});

test("layout handles 200 nodes and 1000 edges without pathological slowdown", () => {
  const nodes = Array.from({ length: 200 }, (_, i) => ({
    id: `service:svc-${i}`,
    type: i >= 160 ? "database" : "service",
    name: `svc-${i}`,
    requestCount: 1000 - i,
  }));
  const edges = Array.from({ length: 1000 }, (_, i) => ({
    source: `service:svc-${i % 150}`,
    target: `service:svc-${(i % 150) + 1 + (i % 40)}`,
    callCount: (i % 50) + 1,
  }));
  const started = performance.now();
  const layout = buildServiceMapLayout(nodes, edges);
  const elapsed = performance.now() - started;
  assert.equal(layout.nodes.length, 200);
  // Generous bound for contended shared KERN runners; a real algorithmic
  // regression is orders of magnitude above this, not a few hundred ms.
  assert.ok(elapsed < 5000, `layout took ${elapsed.toFixed(1)}ms`);
});

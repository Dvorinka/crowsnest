import assert from "node:assert/strict";
import test from "node:test";
import { SPAN_IDENTITY_CATALOG, matchCatalogByHost, resolveNodeIdentity, resolveSpanIdentity, scrubDetail } from "../src/lib/span-identity.ts";

test("catalog records license, trademark status, and covers required categories", () => {
  const categories = new Set(SPAN_IDENTITY_CATALOG.map((e) => e.category));
  for (const need of ["database", "queue", "rpc", "framework", "language", "cloud", "genai", "http"]) {
    assert.ok(categories.has(need), `missing category ${need}`);
  }
  for (const entry of SPAN_IDENTITY_CATALOG) {
    assert.ok(entry.license.length > 0, `${entry.id} missing license`);
    assert.ok(entry.trademarkStatus.length > 0, `${entry.id} missing trademarkStatus`);
    assert.ok(entry.toneToken.startsWith("var(--"), `${entry.id} must use CSS token`);
  }
});

test("host matcher accepts exact or dot suffix and rejects spoofed prefix", () => {
  assert.equal(matchCatalogByHost("api.stripe.com")?.id, "stripe");
  assert.equal(matchCatalogByHost("https://user:pw@api.openai.com/v1/chat?k=v")?.id, "openai");
  assert.equal(matchCatalogByHost("evilstripe.com"), null);
  assert.equal(matchCatalogByHost("not-github.com"), null);
});

test("resolveSpanIdentity resolves DB, queue, RPC, GenAI, HTTP and deterministic fallback", () => {
  const db = resolveSpanIdentity({
    spanName: "SELECT orders",
    serviceName: "api",
    spanAttributes: { "db.system": "postgresql", "db.sql.table": "orders", "db.statement": "SELECT * FROM orders WHERE email = 'a@b.com'" },
  });
  assert.equal(db.mark?.id, "postgresql");
  assert.equal(db.target, "orders");
  assert.equal(db.detail.includes("a@b.com"), false);

  const q = resolveSpanIdentity({ spanName: "publish", serviceName: "api", spanAttributes: { "messaging.system": "kafka", "messaging.destination.name": "order-events" } });
  assert.equal(q.mark?.id, "kafka");
  assert.equal(q.target, "order-events");

  const rpc = resolveSpanIdentity({ spanName: "Quote", serviceName: "api", spanAttributes: { "rpc.system": "grpc", "rpc.service": "payments.v1", "rpc.method": "Quote" } });
  assert.equal(rpc.mark?.id, "grpc");
  assert.equal(rpc.operation, "Quote");

  const ai = resolveSpanIdentity({ spanName: "chat", serviceName: "api", spanAttributes: { "gen_ai.provider.name": "openai", "gen_ai.request.model": "gpt-4o" } });
  assert.equal(ai.mark?.id, "openai");

  const ext = resolveSpanIdentity({ spanName: "POST", serviceName: "payments", spanAttributes: { "http.request.method": "POST", "url.full": "https://api.stripe.com/v1/charges" } });
  assert.equal(ext.mark?.id, "stripe");

  const unknown = resolveSpanIdentity({ spanName: "compute", serviceName: "mystery", spanAttributes: {} });
  assert.equal(unknown.fallback, true);
  assert.equal(unknown.monogram, "MY");

  assert.equal(resolveNodeIdentity({ type: "database", system: "redis", name: "cache" })?.id, "redis");
  assert.equal(resolveNodeIdentity({ type: "service", language: "go", name: "api" })?.id, "go");
});

test("scrubDetail bounds output length", () => {
  const long = "SELECT " + "x".repeat(200);
  assert.ok(scrubDetail(long, 120).length <= 120);
});

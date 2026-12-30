import assert from "node:assert/strict";
import test from "node:test";

import { cs } from "../src/lib/i18n-cs.ts";

const csT = (key, vars = {}) => {
  const value = key.split(".").reduce((node, part) => node?.[part], cs);
  if (typeof value !== "string") return key;
  return value.replace(/\{\{(\w+)\}\}/g, (_m, k) => (vars[k] === undefined ? `{{${k}}}` : String(vars[k])));
};

import {
  attrEntries,
  changeSubLabel,
  countByKind,
  formatWhen,
  latestChanges,
  linkSummaryText,
  peerHomeHref,
  peerOf,
  peerSubLabel,
} from "../src/lib/services-helpers.ts";

const link = (over) => ({
  fromId: "ent_svc_1",
  toId: "ent_dom_1",
  fromName: "api",
  fromKind: "service",
  toName: "app.example.com",
  toKind: "domain",
  kind: "serves",
  source: "domain",
  lastSeenAt: "2026-03-04T14:00:00Z",
  ...over,
});

test("peerOf resolves the outgoing peer and falls back to the id for a missing name", () => {
  const p = peerOf(link({ toName: undefined }), "ent_svc_1");
  assert.deepEqual(p, { id: "ent_dom_1", name: "ent_dom_1", kind: "domain", linkKind: "serves", direction: "outgoing" });
});

test("peerOf resolves the incoming peer seen from the other end", () => {
  const p = peerOf(link({ fromId: "ent_dom_1", toId: "ent_svc_1", fromName: "app.example.com", fromKind: "domain", toName: "api", toKind: "service" }), "ent_svc_1");
  assert.equal(p.id, "ent_dom_1");
  assert.equal(p.name, "app.example.com");
  assert.equal(p.direction, "incoming");
  assert.equal(peerSubLabel(p), "serves (incoming), domain");
});

test("peerSubLabel names the link kind and uses the product word for monitors", () => {
  const p = peerOf(link({ toKind: "monitor", kind: "checks" }), "ent_svc_1");
  assert.equal(peerSubLabel(p), "checks, check");
});

test("countByKind and linkSummaryText count peers per kind in plain words", () => {
  const peers = [
    peerOf(link({ toId: "a", toKind: "monitor" }), "ent_svc_1"),
    peerOf(link({ toId: "b", toKind: "monitor" }), "ent_svc_1"),
    peerOf(link({ toId: "c", toKind: "host" }), "ent_svc_1"),
  ];
  assert.deepEqual(countByKind(peers), { check: 2, host: 1 });
  assert.equal(linkSummaryText(countByKind(peers)), "2 checks, 1 host");
  assert.equal(linkSummaryText({}), "");
});

test("peerHomeHref links domains by name and checks only when the key is known", () => {
  const domain = peerOf(link({}), "ent_svc_1");
  assert.deepEqual(peerHomeHref(domain), { href: "/domains/app.example.com", label: "Open domain" });
  assert.deepEqual(peerHomeHref(domain, "app.example.com"), { href: "/domains/app.example.com", label: "Open domain" });

  const monitor = peerOf(link({ toKind: "monitor", toName: "Homepage" }), "ent_svc_1");
  assert.equal(peerHomeHref(monitor), null);
  assert.deepEqual(peerHomeHref(monitor, "mon_123"), { href: "/monitors/mon_123", label: "Open check" });

  const host = peerOf(link({ toKind: "host" }), "ent_svc_1");
  assert.equal(peerHomeHref(host, "db-1"), null);
});

test("peerHomeHref encodes path segments", () => {
  const domain = peerOf(link({ toName: "exa mple.com/foo" }), "ent_svc_1");
  assert.equal(peerHomeHref(domain).href, "/domains/exa%20mple.com%2Ffoo");
});

test("changeSubLabel joins kind, version and environment, skipping empty parts", () => {
  assert.equal(changeSubLabel({ kind: "deploy", version: "2.14.0", environment: "production" }), "deploy, 2.14.0, production");
  assert.equal(changeSubLabel({ kind: "note", version: "", environment: "" }), "note");
});

test("latestChanges sorts newest first and sinks invalid dates", () => {
  const changes = [
    { id: "1", kind: "deploy", title: "Old", version: "", environment: "", occurredAt: "2026-03-01T10:00:00Z" },
    { id: "2", kind: "deploy", title: "Bad", version: "", environment: "", occurredAt: "not-a-date" },
    { id: "3", kind: "config", title: "New", version: "", environment: "", occurredAt: "2026-03-04T09:00:00Z" },
  ];
  assert.deepEqual(latestChanges(changes).map((c) => c.id), ["3", "1", "2"]);
  assert.deepEqual(latestChanges(changes, 1).map((c) => c.id), ["3"]);
  assert.deepEqual(latestChanges(changes, 0), []);
});

test("formatWhen reads today as HH:MM, other days as a date, invalid as a dash", () => {
  const now = new Date(2026, 2, 4, 15, 30, 0);
  assert.equal(formatWhen(new Date(2026, 2, 4, 14, 2, 0).toISOString(), now), "14:02");
  assert.equal(formatWhen(new Date(2026, 2, 4, 0, 5, 0).toISOString(), now), "00:05");
  assert.match(formatWhen(new Date(2026, 2, 3, 14, 2, 0).toISOString(), now), /^[A-Z][a-z]{2} \d{1,2}, \d{2}:\d{2}$/);
  assert.equal(formatWhen("not-a-date", now), "-");
});

test("attrEntries sorts by key and stringifies non-string values", () => {
  assert.deepEqual(attrEntries({ b: 2, a: "x", c: { nested: true }, d: null }), [
    ["a", "x"],
    ["b", "2"],
    ["c", '{"nested":true}'],
    ["d", "-"],
  ]);
  assert.deepEqual(attrEntries(null), []);
  assert.deepEqual(attrEntries(undefined), []);
  assert.deepEqual(attrEntries({}), []);
});

test("services helpers translate labels, counts and Czech plurals with a translator", () => {
  const domain = peerOf(link({ fromId: "ent_dom_1", toId: "ent_svc_1", fromName: "app.example.com", fromKind: "domain", toName: "api", toKind: "service" }), "ent_svc_1");
  assert.equal(peerSubLabel(domain, csT), "serves (příchozí), doména");
  assert.equal(linkSummaryText({ check: 1, host: 1, domain: 2 }, csT), "1 kontrola, 2 domény, 1 server");
  assert.equal(linkSummaryText({ check: 5 }, csT), "5 kontrol");
  assert.equal(peerHomeHref(peerOf(link({}), "ent_svc_1"), undefined, csT).label, "Otevřít doménu");
  assert.equal(peerHomeHref(peerOf(link({ toKind: "monitor" }), "ent_svc_1"), "mon_1", csT).label, "Otevřít kontrolu");
});

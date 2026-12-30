import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { compactLabel, incidentLabelPlacement } from "../src/components/charts/helpers.ts";
import { inboxEmptyLine, inboxFiltered, inboxSummaryText } from "../src/lib/inbox-helpers.ts";
import { monitorAverageLabel } from "../src/lib/monitor-helpers.ts";
import { DEFAULT_QUERY_ERROR_HELP, queryErrorCopy } from "../src/lib/query-state-helpers.ts";
import { watchSummaryText } from "../src/lib/watch-summary.ts";

const translate = (key, vars = {}) => {
  const table = {
    "home.checkOne": "1 check",
    "home.checkMany": `${vars.count} checks`,
    "home.domainOne": "1 domain",
    "home.domainMany": `${vars.count} domains`,
    "home.certOne": "1 certificate",
    "home.certMany": `${vars.count} certificates`,
    "home.hostOne": "1 host",
    "home.hostMany": `${vars.count} hosts`,
    "home.noChecks": "No checks or domains yet",
  };
  return table[key] ?? key;
};

test("watchSummaryText counts domains and certificates separately", () => {
  assert.equal(
    watchSummaryText({ checks: 0, domains: 3, certificates: 3, hosts: 0 }, translate),
    "3 domains, 3 certificates",
  );
  assert.equal(
    watchSummaryText({ checks: 2, domains: 3, certificates: 3, hosts: 1 }, translate),
    "2 checks, 3 domains, 3 certificates, 1 host",
  );
  assert.equal(
    watchSummaryText({ checks: 1, domains: 1, certificates: 1, hosts: 0 }, translate),
    "1 check, 1 domain, 1 certificate",
  );
  assert.equal(watchSummaryText({ checks: 0, domains: 0, certificates: 0, hosts: 0 }, translate), "No checks or domains yet");
});

test("inbox helpers agree on filtered empty copy and summaries", () => {
  assert.equal(inboxFiltered("", "all"), false);
  assert.equal(inboxFiltered("  acme ", "all"), true);
  assert.equal(inboxFiltered("", "mine"), true);
  assert.equal(inboxFiltered("acme", "waiting"), true);

  assert.equal(inboxEmptyLine(true), "No conversations match these filters.");
  assert.equal(
    inboxEmptyLine(false),
    "No conversations yet. Reports from the browser snippet, Sentry feedback, email or the API arrive here.",
  );

  const base = { pending: false, error: false, count: 0, open: 0, misses: 0 };
  assert.equal(inboxSummaryText({ ...base, pending: true, filtered: true }), "Loading conversations...");
  assert.equal(inboxSummaryText({ ...base, error: true, filtered: false }), "Could not load conversations.");
  assert.equal(inboxSummaryText({ ...base, filtered: true }), "No conversations match these filters.");
  assert.equal(inboxSummaryText({ ...base, filtered: false }), inboxEmptyLine(false));
  assert.equal(inboxSummaryText({ ...base, count: 1, filtered: false }), "1 conversation.");
  assert.equal(inboxSummaryText({ ...base, count: 2, open: 1, misses: 2, filtered: true }), "2 conversations, 1 open, 2 missed targets.");
});

test("inbox helpers use Czech copy and plurals with a translator", async () => {
  const { cs } = await import("../src/lib/i18n-cs.ts");
  const csT = (key, vars = {}) => {
    const value = key.split(".").reduce((node, part) => node?.[part], cs);
    if (typeof value !== "string") return key;
    return value.replace(/\{\{(\w+)\}\}/g, (_m, k) => (vars[k] === undefined ? `{{${k}}}` : String(vars[k])));
  };
  assert.equal(inboxEmptyLine(true, csT), "Těmto filtrům neodpovídají žádné konverzace.");
  const base = { pending: false, error: false, count: 0, open: 0, misses: 0, filtered: false };
  assert.equal(inboxSummaryText({ ...base, pending: true }, csT), "Načítání konverzací...");
  assert.equal(inboxSummaryText({ ...base, count: 1 }, csT), "1 konverzace.");
  assert.equal(inboxSummaryText({ ...base, count: 2, open: 1, misses: 2, filtered: true }, csT), "2 konverzace, 1 otevřeno, 2 zmeškané cíle.");
  assert.equal(inboxSummaryText({ ...base, count: 5, misses: 5 }, csT), "5 konverzací, 5 zmeškaných cílů.");
});

test("monitorAverageLabel hides paused, push and missing latency behind a dash", () => {
  assert.equal(monitorAverageLabel({ status: "paused", type: "http", avgMs: 120 }), "-");
  assert.equal(monitorAverageLabel({ status: "paused", type: "http", avgMs: 0 }), "-");
  assert.equal(monitorAverageLabel({ status: "up", type: "push", avgMs: 120 }), "-");
  assert.equal(monitorAverageLabel({ status: "up", type: "http", avgMs: null }), "-");
  assert.equal(monitorAverageLabel({ status: "up", type: "http" }), "-");
  assert.equal(monitorAverageLabel({ status: "up", type: "http", avgMs: Number.NaN }), "-");
  assert.equal(monitorAverageLabel({ status: "up", type: "http", avgMs: 42, latency: [42] }), "42 ms");
  assert.equal(monitorAverageLabel({ status: "up", type: "http", avgMs: 42, latency: [] }), "-");
  assert.equal(monitorAverageLabel({ status: "down", type: "dns", avgMs: 0, latency: [0] }), "0 ms");
});

test("queryErrorCopy keeps the error message and supplies actionable help", () => {
  assert.deepEqual(queryErrorCopy(new Error("Boom")), { message: "Boom", help: DEFAULT_QUERY_ERROR_HELP });
  assert.equal(queryErrorCopy("offline").message, "Could not load this view.");
  assert.equal(queryErrorCopy(new Error("")).message, "Could not load this view.");
  assert.equal(queryErrorCopy(new Error("Boom"), "  Check the API.  ").help, "Check the API.");
  assert.equal(queryErrorCopy(new Error("Boom"), "   ").help, DEFAULT_QUERY_ERROR_HELP);
  assert.match(DEFAULT_QUERY_ERROR_HELP, /server/i);
  assert.match(DEFAULT_QUERY_ERROR_HELP, /try again/i);
});

test("compactLabel and incidentLabelPlacement keep the watch label inside the plot", () => {
  assert.equal(compactLabel("  API outage  "), "API outage");
  assert.equal(compactLabel("a".repeat(30), 30), "a".repeat(30));
  const shortened = compactLabel("Database failover caused elevated API latency", 30);
  assert.ok(shortened.length <= 30);
  assert.equal(shortened.endsWith("..."), true);

  const early = incidentLabelPlacement(100, "API down", 400);
  assert.deepEqual(early, { x: 112, anchor: "start", width: 8 * 6.2 });
  assert.ok(early.x >= 12 && early.x + early.width <= 400 - 12);

  const atLeft = incidentLabelPlacement(-50, "API down", 400);
  assert.equal(atLeft.x, 12);
  assert.equal(atLeft.anchor, "start");

  const nearRight = incidentLabelPlacement(380, "Database failover", 400);
  assert.equal(nearRight.anchor, "end");
  assert.equal(nearRight.x, 400 - 12);
  assert.ok(nearRight.x - nearRight.width >= 12);

  const atOrPastRight = incidentLabelPlacement(1200, "Database failover", 400);
  assert.equal(atOrPastRight.anchor, "end");
  assert.equal(atOrPastRight.x, 400 - 12);

  const narrow = incidentLabelPlacement(10, "a".repeat(80), 200);
  assert.equal(narrow.width, 200 - 24);
  assert.ok(narrow.x >= 12 && narrow.x <= 200 - 12);
  const narrowLeft = narrow.anchor === "start" ? narrow.x : narrow.x - narrow.width;
  const narrowRight = narrow.anchor === "start" ? narrow.x + narrow.width : narrow.x;
  assert.ok(narrowLeft >= 12 && narrowRight <= 200 - 12);
});

test("responsive layout rules keep phone stats balanced and site history below the name", () => {
  const css = readFileSync(new URL("../src/styles/pennant.css", import.meta.url), "utf8");
  assert.match(css, /\.stats > :last-child:nth-child\(odd\)\s*\{/);
  assert.doesNotMatch(css, /\.stats > :last-child\s*\{/);
  const daily = readFileSync(new URL("../src/styles/daily.css", import.meta.url), "utf8");
  const sites = readFileSync(new URL("../src/components/site-list.tsx", import.meta.url), "utf8");
  assert.match(sites, /className="site-line"/);
  assert.match(sites, /className="site-latency"/);
  const narrow = daily.slice(daily.indexOf("@container (max-width: 720px)"), daily.indexOf("@media"));
  assert.match(narrow, /\.site-labels, \.site-latency \{ display: none/);
  assert.match(narrow, /grid-column: 1\/-1; grid-row: 2/);

  const detail = readFileSync(new URL("../src/pages/monitor-detail.tsx", import.meta.url), "utf8");
  assert.match(detail, /<p className="ph-m"/);
  assert.doesNotMatch(detail, /<dl className="ph-m"/);
  const kv = detail.slice(detail.indexOf('<dl className="kv kv-4'), detail.indexOf("</dl>", detail.indexOf('<dl className="kv kv-4')));
  assert.match(kv, /<div key=\{key\} className="kv-i">\s*<dt>/);
  assert.doesNotMatch(kv, /<div key=\{key\} className="kv-i">\s*<div>/);
});

test("Monitors wires average latency and retry guidance", () => {
  const monitors = readFileSync(new URL("../src/pages/monitors.tsx", import.meta.url), "utf8");
  assert.match(monitors, /\{monitorAverageLabel\(m\)\}/);
  assert.doesNotMatch(monitors, /m\.avgMs \?\? 0/);
  assert.match(monitors, /onRetry=\{\(\) => void query\.refetch\(\)\}/);
  assert.match(monitors, /help=\{t\("common\.loadErrorHelp"\)\}/);

  const state = readFileSync(new URL("../src/components/query-state.tsx", import.meta.url), "utf8");
  assert.match(state, /queryErrorCopy\(error, help\)/);
  assert.match(state, /onRetry &&/);
  assert.match(state, /Try again|retryLabel/);

  const inbox = readFileSync(new URL("../src/pages/inbox.tsx", import.meta.url), "utf8");
  assert.match(inbox, /inboxEmptyLine\(filtered/);
  assert.match(inbox, /inboxSummaryText\(/);
});

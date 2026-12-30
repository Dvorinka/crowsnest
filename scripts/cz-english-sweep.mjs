#!/usr/bin/env node
// Czech visible-text sweep: loads every main route in Czech and flags visible
// common English UI words that were not translated (allowlisting product and
// technical names). Reports per-route findings for fixing and evidence.
//
// Usage: node scripts/cz-english-sweep.mjs [--base http://127.0.0.1:5173] [--out FILE]
import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

const args = process.argv.slice(2);
const argVal = (name, fallback = "") => {
  const i = args.indexOf(name);
  return i >= 0 ? args[i + 1] : fallback;
};
const base = argVal("--base", "http://127.0.0.1:5173").replace(/\/$/, "");
const outFile = argVal("--out", join(homedir(), ".cache/crowsnest-work/cz-english-sweep.json"));

const routes = [
  "/", "/inbox", "/issues", "/incidents", "/sites", "/services", "/monitors", "/domains",
  "/entities", "/hosts", "/calendar", "/logs", "/traces", "/metrics", "/events", "/flags",
  "/dashboards", "/sessions", "/analytics", "/status-pages", "/alerts", "/integrations",
  "/settings", "/settings?tab=runtime", "/status/mock",
];
const modules = ["uptime", "domains", "status_pages", "hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox", "flags"];

// Common English UI words that should not remain visible in the Czech UI.
// Case-sensitive word boundaries; product/tech names are allowlisted below.
const englishWords = [
  "Loading", "Loading...", "Save", "Save changes", "Cancel", "Delete", "Remove", "Search",
  "No results", "No data", "No results.", "Create", "Edit", "Add", "Close", "Open", "Enabled",
  "Disabled", "Settings", "Overview", "Home", "Filter", "Filters", "Refresh", "Retry", "Unknown",
  "Error", "Warning", "Back", "Next", "Previous", "Apply", "Reset", "Copy", "Copied", "Download",
  "Upload", "Export", "Import", "Paused", "Running", "Stopped", "Active", "Inactive", "Never",
  "Always", "Today", "Yesterday", "Description", "Name", "Type", "Value", "Actions", "Details",
  "New flag", "Edit flag", "Add host", "Add variant", "Add condition", "Add experiment", "View results",
  "No experiments yet", "No flags yet",
  "Live", "Privacy", "SQL console", "Containers",
];
const allowlistExact = new Set([
  "PostHog", "Prometheus", "ClickHouse", "Grafana", "Sentry", "Slack", "Discord", "Telegram", "ntfy",
  "Gotify", "Pushover", "Mattermost", "Google Chat", "Herald", "Web Push", "Uptime Kuma", "Beszel",
  "Netdata", "OpenTelemetry", "OTLP", "Loki", "JSON", "YAML", "SQL", "HTTP", "HTTPS", "DNS", "TLS",
  "SMTP", "API", "URL", "CSV", "SVG", "RSS", "ICS", "PDF", "CPU", "RAM", "GitHub", "Gitea",
  "Cloudflare", "Proxmox", "Geist", "Pennant", "crowsnest", "crowsnest-agent", "Cinamon",
]);

function ab(session, argv, input) {
  return execFileSync("agent-browser", ["--session", session, ...argv], {
    input, encoding: "utf8", timeout: 120000, maxBuffer: 32 * 1024 * 1024, stdio: ["pipe", "pipe", "pipe"],
  }).trim();
}
function safeAB(session, argv) {
  try { return ab(session, argv); } catch (err) { return `ERROR: ${String(err.message || err).slice(0, 200)}`; }
}
function evalJS(session, js) {
  const raw = ab(session, ["eval", "--stdin", "--json"], js);
  let parsed;
  try { parsed = JSON.parse(raw); } catch { return { raw }; }
  const value = parsed?.data && typeof parsed.data === "object" && "result" in parsed.data ? parsed.data.result
    : parsed && typeof parsed === "object" && "result" in parsed ? parsed.result : parsed;
  if (typeof value === "string") {
    try { return JSON.parse(value); } catch { return value; }
  }
  return value;
}

async function prepareMock() {
  await fetch(base + "/api/v1/auth/setup", {
    method: "POST", headers: { "content-type": "application/json" },
    body: JSON.stringify({ name: "Audit", email: "audit@example.com", password: "password12345" }),
  });
  const headers = { Cookie: "crowsnest_session=mock-session; crowsnest_csrf=mock-csrf", "X-Crowsnest-CSRF": "mock-csrf", "content-type": "application/json" };
  for (const module of modules) {
    await fetch(base + "/api/v1/project-modules/" + module, { method: "PATCH", headers, body: JSON.stringify({ enabled: true }) });
  }
}

function findEnglish(text) {
  const hits = [];
  for (const word of englishWords) {
    if (allowlistExact.has(word)) continue;
    const escaped = word.replace(/[.*+?^${}()|[\]\\]/g, "\\$&");
    const re = new RegExp(`(^|[^A-Za-z0-9])${escaped}($|[^A-Za-z0-9])`, "g");
    let m;
    while ((m = re.exec(text)) !== null) {
      hits.push(word);
      if (hits.length > 40) return hits;
    }
  }
  return [...new Set(hits)];
}

async function main() {
  await prepareMock();
  const session = `cz-sweep-${process.pid}`;
  try { ab(session, ["close"]); } catch {}
  ab(session, ["set", "viewport", "1440", "940"]);
  ab(session, ["cookies", "set", "crowsnest_session", "mock-session", "--url", base]);
  ab(session, ["cookies", "set", "crowsnest_csrf", "mock-csrf", "--url", base]);
  ab(session, ["open", base + "/"]);
  evalJS(session, `localStorage.setItem("theme", "dark"); localStorage.setItem("crowsnest_lang", "cs"); "ok"`);
  ab(session, ["open", base + "/"]);
  ab(session, ["wait", "500"]);

  const results = [];
  for (const route of routes) {
    safeAB(session, ["open", base + route]);
    safeAB(session, ["wait", "700"]);
    const probe = (() => {
      const js = `(() => {
      const walker = document.createTreeWalker(document.body, NodeFilter.SHOW_TEXT);
      const parts = [];
      let n;
      while ((n = walker.nextNode())) {
        const text = (n.textContent || "").trim();
        if (!text) continue;
        const el = n.parentElement;
        if (!el) continue;
        const tag = el.tagName;
        if (["SCRIPT", "STYLE", "NOSCRIPT", "TEMPLATE"].includes(tag)) continue;
        const style = getComputedStyle(el);
        if (style.display === "none" || style.visibility === "hidden" || style.opacity === "0") continue;
        const rect = el.getBoundingClientRect();
        if (rect.width <= 0 || rect.height <= 0) continue;
        parts.push(text.replace(/\\s+/g, " "));
      }
      return JSON.stringify({
        url: location.pathname + location.search,
        lang: document.documentElement.lang,
        h1: (document.querySelector("h1")?.innerText || "").trim(),
        text: parts.join(" \\n ").slice(0, 40000),
      });
    })()`;
      const isLoading = (out) => !out || typeof out !== "object" || !out.h1 || ["Loading", "Načítání...", "Načítání", "Nacitani..."].includes(out.h1) || out.h1.startsWith("Loading crowsnest") || out.h1.startsWith("Načítání crowsnest");
      let out = evalJS(session, js);
      for (let attempt = 0; attempt < 4 && isLoading(out); attempt++) {
        if (attempt === 2) safeAB(session, ["open", base + route]);
        safeAB(session, ["wait", "600"]);
        out = evalJS(session, js);
      }
      return out;
    })();
    const text = probe && typeof probe === "object" ? probe.text || "" : "";
    const hits = findEnglish(text);
    const context = {};
    for (const hit of hits) {
      const idx = text.toLowerCase().indexOf(hit.toLowerCase());
      context[hit] = text.slice(Math.max(0, idx - 60), idx + hit.length + 60).replace(/\s+/g, " ");
    }
    results.push({ route, lang: probe?.lang, h1: probe?.h1, hits, context });
    console.log(`${hits.length ? "HIT " : "ok  "} ${route.padEnd(22)} lang=${probe?.lang} h1=${String(probe?.h1 || "").slice(0, 40)}${hits.length ? " hits=" + hits.join(",") : ""}`);
  }
  try { ab(session, ["close"]); } catch {}
  mkdirSync(join(homedir(), ".cache/crowsnest-work"), { recursive: true });
  writeFileSync(outFile, JSON.stringify({ base, generatedAt: new Date().toISOString(), routes, allowlist: [...allowlistExact], results }, null, 2));
  const withHits = results.filter((r) => r.hits.length > 0);
  console.log(`\nSaved ${outFile}`);
  console.log(`Routes: ${results.length}; routes with English hits: ${withHits.length}; total distinct hits: ${withHits.reduce((n, r) => n + r.hits.length, 0)}`);
  if (withHits.length) {
    for (const r of withHits) console.log(`  ${r.route}: ${r.hits.join(", ")}`);
    process.exitCode = 1;
  }
}

main().catch((err) => { console.error(err); process.exit(2); });

#!/usr/bin/env node
// Automated WCAG 2.2 AA evidence: runs axe-core 4.x (tags wcag2a..wcag22aa)
// through agent-browser against the Vite mock dashboard at 1440x940 and
// 390x844, dark/light, EN/CS. Reports critical and serious violations, plus
// horizontal overflow and missing h1/main per route.
//
// Usage: node scripts/a11y-audit.mjs [--base http://127.0.0.1:5173] [--quick]
// Requires: running Vite mock (`just web-dev`), agent-browser CLI and
// web/node_modules/axe-core/axe.min.js (`pnpm install` in web/).

import { execFileSync } from "node:child_process";
import { mkdirSync, readFileSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { dirname, join } from "node:path";
import { fileURLToPath } from "node:url";

const root = join(dirname(fileURLToPath(import.meta.url)), "..");
const args = process.argv.slice(2);
const baseArg = args.indexOf("--base");
const base = (baseArg >= 0 ? args[baseArg + 1] : "http://127.0.0.1:5173").replace(/\/$/, "");
const quick = args.includes("--quick");
const onlyArg = args.indexOf("--only");
const only = onlyArg >= 0 ? new Set(args[onlyArg + 1].split(",")) : null;
const outArg = args.indexOf("--out");
const outFileArg = outArg >= 0 ? args[outArg + 1] : "";
const routeArg = args.indexOf("--route");
const routeOnly = routeArg >= 0 ? args[routeArg + 1] : "";
const axeSource = readFileSync(join(root, "web/node_modules/axe-core/axe.min.js"), "utf8");

const routes = [
  { name: "home", path: "/" },
  { name: "sites", path: "/sites" },
  { name: "domains", path: "/domains" },
  { name: "hosts", path: "/hosts" },
  { name: "metrics", path: "/metrics" },
  { name: "incidents", path: "/incidents" },
  { name: "alerts", path: "/alerts" },
  { name: "status-pages", path: "/status-pages" },
  { name: "status-public", path: "/status/mock", public: true },
  { name: "integrations", path: "/integrations" },
  { name: "settings", path: "/settings" },
  { name: "settings-runtime", path: "/settings?tab=runtime" },
  { name: "flags", path: "/flags" },
  { name: "logs", path: "/logs" },
  { name: "traces", path: "/traces" },
];
const viewports = [
  { id: "desktop", width: 1440, height: 940 },
  { id: "phone", width: 390, height: 844 },
];
const themes = ["dark", "light"];
const locales = ["en", "cs"];
const modules = ["uptime", "domains", "status_pages", "hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox", "flags"];

function ab(session, argv, input) {
  return execFileSync("agent-browser", ["--session", session, ...argv], {
    input,
    encoding: "utf8",
    timeout: 120000,
    maxBuffer: 32 * 1024 * 1024,
    stdio: ["pipe", "pipe", "pipe"],
  }).trim();
}

function abJSON(session, argv, input) {
  const raw = ab(session, [...argv, "--json"], input);
  try {
    return JSON.parse(raw);
  } catch {
    const unconditional = raw.replace(/^\s*"|"\s*$/g, "");
    try {
      return JSON.parse(unconditional);
    } catch {
      return { raw };
    }
  }
}

function safeAB(session, argv, input) {
  try {
    return ab(session, argv, input);
  } catch (err) {
    return `ERROR: ${String(err.message || err).slice(0, 200)}`;
  }
}

function evalJS(session, js) {
  const raw = ab(session, ["eval", "--stdin", "--json"], js);
  let parsed;
  try {
    parsed = JSON.parse(raw);
  } catch {
    return { raw };
  }
  const value = parsed && typeof parsed === "object" && parsed.data && typeof parsed.data === "object" && "result" in parsed.data
    ? parsed.data.result
    : parsed && typeof parsed === "object" && "result" in parsed
      ? parsed.result
      : parsed;
  if (typeof value === "string") {
    try {
      return JSON.parse(value);
    } catch {
      return value;
    }
  }
  return value;
}

async function prepareMock() {
  const post = async (path, body, headers = {}) => {
    const res = await fetch(base + path, {
      method: "POST",
      headers: { "content-type": "application/json", ...headers },
      body: JSON.stringify(body),
    });
    return res.status;
  };
  await post("/api/v1/auth/setup", { name: "Audit", email: "audit@example.com", password: "password12345" });
  const headers = { Cookie: "crowsnest_session=mock-session; crowsnest_csrf=mock-csrf", "X-Crowsnest-CSRF": "mock-csrf" };
  for (const module of modules) {
    await fetch(base + "/api/v1/project-modules/" + module, {
      method: "PATCH",
      headers: { "content-type": "application/json", ...headers },
      body: JSON.stringify({ enabled: true }),
    });
  }
}

function probeAndAxe(isPublic) {
  return `(async () => {
${axeSource}
const probe = {
  url: location.pathname + location.search,
  h1: (document.querySelector("h1")?.innerText || "").trim().slice(0, 120),
  main: !!document.querySelector("main"),
  overflow: Math.max(0, document.documentElement.scrollWidth - document.documentElement.clientWidth),
  lang: document.documentElement.lang,
  theme: document.documentElement.classList.contains("dark") ? "dark" : "light",
};
if (typeof axe !== "object" || !axe || typeof axe.run !== "function") return JSON.stringify({ probe, violations: [], axeError: "axe did not load" });
const result = await axe.run(document, {
  runOnly: { type: "tag", values: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"] },
  resultTypes: ["violations"],
});
return JSON.stringify({
  probe,
  violations: result.violations.map((v) => ({
    id: v.id, impact: v.impact, help: v.help, helpUrl: v.helpUrl,
    nodes: v.nodes.slice(0, 6).map((n) => ({
      target: n.target, html: (n.html || "").slice(0, 180), summary: (n.failureSummary || "").slice(0, 300),
    })),
    nodeCount: v.nodes.length,
  })),
});
})()`;
}

const checks = `<div id="a11y-audit-probe" style="display:none"></div>`;

async function main() {
  await prepareMock();
  const results = [];
  const configs = [];
  for (const viewport of viewports) {
    for (const theme of themes) {
      for (const locale of locales) {
        if (quick && !(viewport.id === "desktop" && theme === "dark" && locale === "en")) continue;
        configs.push({ viewport, theme, locale });
      }
    }
  }
  for (const { viewport, theme, locale } of configs) {
    if (only && !only.has(`${viewport.id}-${theme}-${locale}`)) continue;
    const session = `a11y-${viewport.id}-${theme}-${locale}-${process.pid}`;
    try {
      ab(session, ["close"]);
    } catch {}
    ab(session, ["set", "viewport", String(viewport.width), String(viewport.height)]);
    ab(session, ["cookies", "set", "crowsnest_session", "mock-session", "--url", base]);
    ab(session, ["cookies", "set", "crowsnest_csrf", "mock-csrf", "--url", base]);
    ab(session, ["open", base + "/"]);
    evalJS(
      session,
      `localStorage.setItem("theme", ${JSON.stringify(theme)}); localStorage.setItem("crowsnest_lang", ${JSON.stringify(locale)}); "ok"`,
    );
    ab(session, ["open", base + "/"]);
    ab(session, ["wait", "500"]);
    for (const route of routes) {
      if (routeOnly && route.name !== routeOnly) continue;
      const wantPath = route.path.split("?")[0];
      let combined = { probe: null, violations: [], axeError: "" };
      let navError = "";
      for (let attempt = 0; attempt < 3; attempt++) {
        const nav = safeAB(session, ["open", base + route.path]);
        if (String(nav).startsWith("ERROR:")) navError = String(nav).slice(0, 200);
        safeAB(session, ["wait", attempt === 0 ? (route.public ? "800" : "1000") : "1300"]);
        let ready = false;
        for (let poll = 0; poll < 8; poll++) {
          const quick = evalJS(
            session,
            `JSON.stringify({ url: location.pathname + location.search, h1: (document.querySelector("h1")?.innerText || "").trim() })`,
          );
          if (quick && typeof quick === "object" && (quick.url || "").split("?")[0] === wantPath && quick.h1) {
            ready = true;
            break;
          }
          safeAB(session, ["wait", "500"]);
        }
        if (!ready && attempt < 2) continue;
        try {
          const value = evalJS(session, probeAndAxe(Boolean(route.public)));
          if (value && typeof value === "object" && Array.isArray(value.violations)) {
            combined = value;
          } else {
            combined.axeError = JSON.stringify(value).slice(0, 200);
          }
        } catch (err) {
          combined.axeError = String(err.message || err).slice(0, 200);
        }
        if (!combined.axeError || attempt === 2) break;
      }
      const probe = combined.probe;
      const violations = Array.isArray(combined.violations) ? combined.violations : [];
      const axeError = combined.axeError || (navError && !probe ? navError : "");
      const serious = violations.filter((v) => v.impact === "critical" || v.impact === "serious");
      results.push({
        route: route.name, path: route.path, viewport: viewport.id, theme, locale,
        probe, violations, serious, axeError, navError,
      });
      const urlOk = probe && (probe.url || "").split("?")[0] === wantPath;
      const bad = serious.length > 0 || Boolean(axeError) || !probe || !urlOk || probe.overflow > 0 || !probe.main || !probe.h1;
      console.log(
        `${bad ? "FAIL" : "ok  "} ${route.name.padEnd(16)} ${viewport.id.padEnd(7)} ${theme.padEnd(5)} ${locale} ` +
          `serious=${serious.length} total=${violations.length} overflow=${probe?.overflow ?? "?"} h1=${probe?.h1 ? "yes" : "NO"} (${probe?.url ?? "?"})` +
          (axeError ? ` axeError=${axeError}` : "") + (urlOk ? "" : " URL_MISMATCH"),
      );
    }
    try {
      ab(session, ["close"]);
    } catch {}
  }
  const outDir = join(homedir(), ".cache/crowsnest-work");
  mkdirSync(outDir, { recursive: true });
  const outFile = outFileArg || join(outDir, "a11y-audit.json");
  writeFileSync(outFile, JSON.stringify({ base, generatedAt: new Date().toISOString(), axe: "4.14.1", tags: ["wcag2a", "wcag2aa", "wcag21a", "wcag21aa", "wcag22aa"], results }, null, 2));

  const unique = new Map();
  let seriousCount = 0;
  let allCount = 0;
  const routeFailures = new Map();
  for (const r of results) {
    for (const v of r.violations) {
      allCount += 1;
      if (v.impact === "critical" || v.impact === "serious") {
        seriousCount += 1;
        const key = `${v.id}|${v.impact}`;
        if (!unique.has(key)) unique.set(key, { id: v.id, impact: v.impact, help: v.help, routes: new Set(), samples: [] });
        const entry = unique.get(key);
        entry.routes.add(r.route);
        for (const n of v.nodes.slice(0, 2)) {
          if (entry.samples.length < 4 && !entry.samples.some((s) => s.target === JSON.stringify(n.target))) {
            entry.samples.push({ target: JSON.stringify(n.target), summary: n.summary });
          }
        }
      }
    }
    if (r.serious.length > 0 || r.axeError || !r.probe || r.probe.overflow > 0 || !r.probe.main || !r.probe.h1) {
      const key = `${r.route}|${r.viewport}|${r.theme}|${r.locale}`;
      routeFailures.set(key, r);
    }
  }
  console.log(`\nSaved ${outFile}`);
  console.log(`Checks: ${results.length}; serious+critical violations: ${seriousCount}; all violations: ${allCount}; failing route configs: ${routeFailures.size}`);
  for (const entry of unique.values()) {
    console.log(`\n[${entry.impact}] ${entry.id}: ${entry.help}`);
    console.log(`  routes: ${[...entry.routes].join(", ")}`);
    for (const s of entry.samples) console.log(`  - ${s.target}: ${String(s.summary).replace(/\s+/g, " ").slice(0, 180)}`);
  }
  console.log(`\nPer-route serious+critical counts (ok routes omitted):`);
  const byRoute = new Map();
  for (const r of results) {
    const counts = byRoute.get(r.route) || { checks: 0, bad: 0, overflow: 0, ids: new Set() };
    counts.checks += 1;
    if (r.serious.length > 0) counts.bad += 1;
    if (r.probe?.overflow > 0) counts.overflow += 1;
    for (const v of r.serious) counts.ids.add(v.id);
    byRoute.set(r.route, counts);
  }
  for (const [route, c] of byRoute) {
    console.log(`  ${route.padEnd(18)} checks=${c.checks} bad=${c.bad} overflow=${c.overflow}${c.ids.size ? ` ids=${[...c.ids].join(",")}` : ""}`);
  }
  if (seriousCount > 0 || routeFailures.size > 0) process.exitCode = 1;
}

main().catch((err) => {
  console.error(err);
  process.exit(2);
});

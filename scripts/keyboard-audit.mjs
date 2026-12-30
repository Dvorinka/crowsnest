#!/usr/bin/env node
// Automated keyboard/focus evidence: drives agent-browser with real Tab key
// presses against the Vite mock dashboard (4-config matrix subset), checking
// that focus advances without traps, reaches nav/search/form/button controls,
// shows a visible focus indicator, and that Escape closes a dialog and returns
// focus. Runs axe separately via scripts/a11y-audit.mjs.
//
// Usage: node scripts/keyboard-audit.mjs [--base http://127.0.0.1:5173] [--out FILE]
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
const outFile = argVal("--out", join(homedir(), ".cache/crowsnest-work/keyboard-audit.json"));
const maxTabs = Number(argVal("--tabs", "110"));

const routes = [
  { name: "home", path: "/" },
  { name: "flags", path: "/flags", dialog: true },
  { name: "settings", path: "/settings" },
  { name: "integrations", path: "/integrations" },
  { name: "status-pages", path: "/status-pages" },
  { name: "status-public", path: "/status/mock", public: true },
];
const configs = [
  { id: "desktop-dark-en", width: 1440, height: 940, theme: "dark", locale: "en" },
  { id: "desktop-light-cs", width: 1440, height: 940, theme: "light", locale: "cs" },
  { id: "phone-dark-en", width: 390, height: 844, theme: "dark", locale: "en" },
  { id: "phone-light-cs", width: 390, height: 844, theme: "light", locale: "cs" },
];
const modules = ["uptime", "domains", "status_pages", "hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox", "flags"];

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

const stateExpr = `(() => {
  const el = document.activeElement;
  if (!el || el === document.body || el === document.documentElement) return JSON.stringify({ sig: "body" });
  const cs = getComputedStyle(el);
  const aria = el.getAttribute("aria-label") || el.getAttribute("title") || "";
  const text = (el.innerText || el.textContent || "").trim().replace(/\\s+/g, " ").slice(0, 60);
  const rect = el.getBoundingClientRect();
  const tag = el.tagName;
  return JSON.stringify({
    sig: tag + ":" + (el.id || "") + ":" + (aria || text),
    tag,
    inNav: !!el.closest("nav"),
    isSearch: el.matches("button.search, input[type=search]") || /search|hledat/i.test(aria + " " + text),
    isForm: ["INPUT", "TEXTAREA", "SELECT"].includes(tag) || el.isContentEditable,
    isButton: tag === "BUTTON" || el.getAttribute("role") === "button" || tag === "A",
    outline: cs.outlineStyle !== "none" && parseFloat(cs.outlineWidth || "0") >= 1,
    shadow: cs.boxShadow && cs.boxShadow !== "none",
    visible: rect.width > 0 && rect.height > 0,
  });
})()`;

async function main() {
  await prepareMock();
  const results = [];
  for (const cfg of configs) {
    const session = `kbd-${cfg.id}-${process.pid}`;
    try { ab(session, ["close"]); } catch {}
    ab(session, ["set", "viewport", String(cfg.width), String(cfg.height)]);
    ab(session, ["cookies", "set", "crowsnest_session", "mock-session", "--url", base]);
    ab(session, ["cookies", "set", "crowsnest_csrf", "mock-csrf", "--url", base]);
    ab(session, ["open", base + "/"]);
    evalJS(session, `localStorage.setItem("theme", ${JSON.stringify(cfg.theme)}); localStorage.setItem("crowsnest_lang", ${JSON.stringify(cfg.locale)}); "ok"`);
    ab(session, ["open", base + "/"]);
    ab(session, ["wait", "500"]);
    for (const route of routes) {
      safeAB(session, ["open", base + route.path]);
      safeAB(session, ["wait", "900"]);
      // Wait for the real route heading (not the Suspense loading fallback).
      for (let i = 0; i < 15; i++) {
        const ready = evalJS(session, `(() => { const h = document.querySelector("h1"); return JSON.stringify({ h1: (h?.innerText || "").trim(), srOnly: !!h?.classList.contains("sr-only") }); })()`);
        const loading = !ready || typeof ready !== "object" || !ready.h1 || ready.srOnly || ["Loading", "Loading...", "Načítání...", "Načítání"].includes(ready.h1);
        if (!loading) break;
        safeAB(session, ["wait", "350"]);
      }
      const dom = evalJS(session, `(() => {
        const visible = (el) => {
          if (!el || el.closest("[inert], [hidden]")) return false;
          const cs = getComputedStyle(el);
          if (cs.display === "none" || cs.visibility === "hidden") return false;
          const r = el.getBoundingClientRect();
          return r.width > 4 && r.height > 4 && r.bottom > 0 && r.right > 0 && r.top < innerHeight && r.left < innerWidth;
        };
        const all = (sel) => [...document.querySelectorAll(sel)].filter(visible);
        return JSON.stringify({
          hasNav: all("nav a[href], nav button").length > 0,
          hasSearch: all("button.search, input[type=search]").length > 0,
          hasForms: all("input:not([type=hidden]):not([disabled]), textarea:not([disabled]), select:not([disabled])").length > 0,
          hasButtons: all("button:not([disabled])").length > 0,
          interactive: all("a[href], button, input:not([type=hidden]), textarea, select, [tabindex]:not([tabindex='-1'])").length,
        });
      })()`);
      // Start from a clean body focus.
      evalJS(session, `(() => { const b = document.body; if (!b) return "no"; b.tabIndex = -1; b.focus(); return "ok"; })()`);
      const seen = [];
      const sigCounts = new Map();
      let reachedNav = false, reachedSearch = false, reachedForm = false, reachedButton = false;
      let indicatorMisses = [];
      let consecutiveSame = 0, maxConsecutiveSame = 0, prevSig = "";
      for (let t = 0; t < maxTabs; t++) {
        ab(session, ["press", "Tab"]);
        const st = evalJS(session, stateExpr);
        if (!st || typeof st !== "object" || st.sig === "body") {
          if (t > 2) break;
          continue;
        }
        seen.push(st.sig);
        sigCounts.set(st.sig, (sigCounts.get(st.sig) || 0) + 1);
        if (st.sig === prevSig) consecutiveSame += 1; else consecutiveSame = 1;
        maxConsecutiveSame = Math.max(maxConsecutiveSame, consecutiveSame);
        prevSig = st.sig;
        if (!st.visible) continue;
        if (st.inNav) reachedNav = true;
        if (st.isSearch) reachedSearch = true;
        if (st.isForm) reachedForm = true;
        if (st.isButton || st.tag === "A") reachedButton = true;
        const hasIndicator = st.outline || st.shadow;
        if (!hasIndicator && indicatorMisses.length < 8) indicatorMisses.push(st.sig);
        // Stop early once every category present in the DOM has been reached.
        if (t >= 24 && (!dom.hasNav || reachedNav) && (!dom.hasSearch || reachedSearch) &&
            (!dom.hasForms || reachedForm) && (!dom.hasButtons || reachedButton)) break;
      }
      const distinct = new Set(seen).size;
      const failures = [];
      if (dom.hasNav && !reachedNav) failures.push("nav_not_reached");
      if (dom.hasSearch && !reachedSearch) failures.push("search_not_reached");
      if (dom.hasForms && !reachedForm) failures.push("form_not_reached");
      if (dom.hasButtons && !reachedButton) failures.push("button_not_reached");
      if (distinct < Math.min(4, dom.interactive || 1)) failures.push("too_few_focus_targets");
      if (maxConsecutiveSame > 2) failures.push("focus_trap_repeat");
      if (indicatorMisses.length > 0) failures.push("missing_focus_indicator:" + indicatorMisses.length);
      const rec = {
        check: "keyboard", route: route.name, path: route.path, config: cfg.id, tabs: seen.length,
        distinct, dom, reached: { nav: reachedNav, search: reachedSearch, form: reachedForm, button: reachedButton },
        maxConsecutiveSame, indicatorMisses, failures,
      };
      results.push(rec);
      console.log(`${failures.length ? "FAIL" : "ok  "} ${route.name.padEnd(14)} ${cfg.id.padEnd(17)} tabs=${seen.length} distinct=${distinct} reach=${Object.entries(rec.reached).filter(([, v]) => v).map(([k]) => k).join(",") || "-"}${failures.length ? " " + failures.join(",") : ""}`);

      if (route.dialog) {
        const dialogCheck = { check: "dialog", route: route.name, path: route.path, config: cfg.id, failures: [] };
        safeAB(session, ["open", base + route.path]);
        safeAB(session, ["wait", "800"]);
        const openBtn = safeAB(session, ["click", "[data-testid='flags-import-open']"]);
        if (String(openBtn).startsWith("ERROR:")) dialogCheck.failures.push("open_failed");
        safeAB(session, ["wait", "400"]);
        const opened = evalJS(session, `JSON.stringify({ open: !!document.querySelector("[data-testid='flags-import-dialog']"), activeInside: !!document.activeElement?.closest?.("[data-testid='flags-import-dialog']") || document.activeElement?.getAttribute?.("role") === "dialog" })`);
        dialogCheck.opened = Boolean(opened?.open);
        if (!opened?.open) dialogCheck.failures.push("dialog_not_open");
        ab(session, ["press", "Escape"]);
        safeAB(session, ["wait", "400"]);
        const closed = evalJS(session, `JSON.stringify({ open: !!document.querySelector("[data-testid='flags-import-dialog']"), focusReturned: document.activeElement?.getAttribute?.("data-testid") === "flags-import-open" })`);
        dialogCheck.closed = !closed?.open;
        dialogCheck.focusReturned = Boolean(closed?.focusReturned);
        if (closed?.open) dialogCheck.failures.push("dialog_not_closed_by_escape");
        if (!closed?.focusReturned) dialogCheck.failures.push("focus_not_returned");
        results.push(dialogCheck);
        console.log(`${dialogCheck.failures.length ? "FAIL" : "ok  "} flags-dialog   ${cfg.id.padEnd(17)} open=${dialogCheck.opened} closed=${dialogCheck.closed} focusReturned=${dialogCheck.focusReturned}${dialogCheck.failures.length ? " " + dialogCheck.failures.join(",") : ""}`);
      }
    }
    try { ab(session, ["close"]); } catch {}
  }
  mkdirSync(join(homedir(), ".cache/crowsnest-work"), { recursive: true });
  writeFileSync(outFile, JSON.stringify({ base, generatedAt: new Date().toISOString(), maxTabs, results }, null, 2));
  const failures = results.filter((r) => r.failures?.length);
  console.log(`\nSaved ${outFile}`);
  console.log(`Checks: ${results.length}; failures: ${failures.length}`);
  if (failures.length) {
    for (const f of failures) console.log(`  ${f.check} ${f.route} ${f.config}: ${f.failures.join(", ")}`);
    process.exitCode = 1;
  }
}

main().catch((err) => { console.error(err); process.exit(2); });

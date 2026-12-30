#!/usr/bin/env node
// Browser QA for the Flags Import-from-PostHog dialog at 1440x940 and
// 390x844, light/dark, EN/CS against the Vite mock: opens the dialog, runs a
// dry-run preview, imports a PostHog export, verifies the mock flow and zero
// horizontal overflow, and saves screenshots.
import { execFileSync } from "node:child_process";
import { mkdirSync, writeFileSync } from "node:fs";
import { homedir } from "node:os";
import { join } from "node:path";

const base = "http://127.0.0.1:5173";
const outDir = join(homedir(), ".cache/crowsnest-work/shots");
mkdirSync(outDir, { recursive: true });
const modules = ["uptime", "domains", "status_pages", "hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox", "flags"];
const configs = [
  { id: "desktop-dark-en", width: 1440, height: 940, theme: "dark", lang: "en" },
  { id: "desktop-light-cs", width: 1440, height: 940, theme: "light", lang: "cs" },
  { id: "phone-dark-en", width: 390, height: 844, theme: "dark", lang: "en" },
  { id: "phone-light-cs", width: 390, height: 844, theme: "light", lang: "cs" },
];

function ab(session, argv, input) {
  return execFileSync("agent-browser", ["--session", session, ...argv], {
    input, encoding: "utf8", timeout: 120000, maxBuffer: 32 * 1024 * 1024, stdio: ["pipe", "pipe", "pipe"],
  }).trim();
}
function safeAB(session, argv, input) { try { return ab(session, argv, input); } catch (e) { return `ERROR: ${String(e.message || e).slice(0, 200)}`; } }
function evalJS(session, js) {
  const raw = ab(session, ["eval", "--stdin", "--json"], js);
  let parsed; try { parsed = JSON.parse(raw); } catch { return null; }
  const v = parsed?.data && typeof parsed.data === "object" && "result" in parsed.data ? parsed.data.result : parsed;
  if (typeof v === "string") { try { return JSON.parse(v); } catch { return v; } }
  return v;
}

async function prepareMock() {
  await fetch(base + "/api/v1/auth/setup", { method: "POST", headers: { "content-type": "application/json" }, body: JSON.stringify({ name: "QA", email: "qa@example.com", password: "password12345" }) });
  const headers = { Cookie: "crowsnest_session=mock-session; crowsnest_csrf=mock-csrf", "X-Crowsnest-CSRF": "mock-csrf", "content-type": "application/json" };
  for (const m of modules) await fetch(base + "/api/v1/project-modules/" + m, { method: "PATCH", headers, body: JSON.stringify({ enabled: true }) });
}

async function main() {
  await prepareMock();
  const results = [];
  for (const cfg of configs) {
    const session = `flags-qa-${cfg.id}-${process.pid}`;
    try { ab(session, ["close"]); } catch {}
    ab(session, ["set", "viewport", String(cfg.width), String(cfg.height)]);
    ab(session, ["cookies", "set", "crowsnest_session", "mock-session", "--url", base]);
    ab(session, ["cookies", "set", "crowsnest_csrf", "mock-csrf", "--url", base]);
    ab(session, ["open", base + "/"]);
    evalJS(session, `localStorage.setItem("theme", ${JSON.stringify(cfg.theme)}); localStorage.setItem("crowsnest_lang", ${JSON.stringify(cfg.lang)}); "ok"`);
    ab(session, ["open", base + "/flags"]);
    ab(session, ["wait", "1000"]);
    for (let i = 0; i < 12; i++) {
      const h = evalJS(session, `(() => { const h = document.querySelector("h1"); return JSON.stringify({ t: (h?.innerText || "").trim(), sr: !!h?.classList.contains("sr-only") }); })()`);
      if (h && h.t && !h.sr && !["Loading", "Načítání...", "Načítání"].includes(h.t)) break;
      ab(session, ["wait", "400"]);
    }
    const key = `qa-import-${cfg.id}-${Date.now()}`;
    const exportJson = JSON.stringify([
      { key, name: "QA imported flag", active: true, filters: { groups: [{ rollout_percentage: 25, properties: [{ key: "plan", operator: "exact", value: "pro", type: "person" }] }] } },
      { key: `${key}-deleted`, active: true, deleted: true },
    ]);
    safeAB(session, ["wait", "[data-testid='flags-import-open']"]);
    for (let i = 0; i < 10; i++) {
      const vis = evalJS(session, `JSON.stringify({ open: !!document.querySelector("[data-testid='flags-import-open']") })`);
      if (vis && vis.open) break;
      safeAB(session, ["wait", "400"]);
    }
    safeAB(session, ["click", "[data-testid='flags-import-open']"]);
    safeAB(session, ["wait", "[data-testid='flags-import-dialog']"]);
    safeAB(session, ["wait", "200"]);
    const opened = evalJS(session, `JSON.stringify({ open: !!document.querySelector("[data-testid='flags-import-dialog']"), overflow: Math.max(0, document.documentElement.scrollWidth - document.documentElement.clientWidth) })`);
    let filled = "";
    for (let i = 0; i < 3; i++) {
      safeAB(session, ["fill", "[data-testid='flags-import-dialog'] textarea", exportJson]);
      filled = evalJS(session, `JSON.stringify({ value: document.querySelector("[data-testid='flags-import-dialog'] textarea")?.value || "" })`);
      if (filled && filled.value === exportJson) break;
      safeAB(session, ["wait", "300"]);
    }
    safeAB(session, ["click", "[data-testid='flags-import-preview']"]);
    let previewText = { text: "", overflow: 0 };
    for (let i = 0; i < 12; i++) {
      safeAB(session, ["wait", "250"]);
      previewText = evalJS(session, `JSON.stringify({ text: document.querySelector("[data-testid='flags-import-dialog']")?.innerText || "", overflow: Math.max(0, document.documentElement.scrollWidth - document.documentElement.clientWidth) })`);
      if (previewText?.text?.includes(key)) break;
    }
    safeAB(session, ["click", "[data-testid='flags-import-run']"]);
    let afterText = { text: "", overflow: 0 };
    for (let i = 0; i < 12; i++) {
      safeAB(session, ["wait", "250"]);
      afterText = evalJS(session, `JSON.stringify({ text: document.querySelector("[data-testid='flags-import-dialog']")?.innerText || "", overflow: Math.max(0, document.documentElement.scrollWidth - document.documentElement.clientWidth) })`);
      if (/created|vytvořen/i.test(afterText?.text || "") && afterText.text.includes(key)) break;
    }
    const filledOk = Boolean(filled && filled.value === exportJson);
    const shot = join(outDir, `flags-import-${cfg.id}.png`);
    ab(session, ["screenshot", shot]);
    ab(session, ["press", "Escape"]);
    ab(session, ["wait", "300"]);
    const closed = evalJS(session, `JSON.stringify({ open: !!document.querySelector("[data-testid='flags-import-dialog']"), hasFlag: document.body.innerText.includes(${JSON.stringify(key)}), overflow: Math.max(0, document.documentElement.scrollWidth - document.documentElement.clientWidth) })`);
    const failures = [];
    if (!opened.open) failures.push("dialog_not_open");
    if (!filledOk) failures.push("textarea_fill_failed");
    if (opened.overflow > 0 || previewText.overflow > 0 || afterText.overflow > 0 || closed.overflow > 0) failures.push("overflow");
    if (!/1.*(to create|k vytvoření)/i.test(previewText.text)) failures.push("preview_summary_missing");
    if (!previewText.text.includes(key)) failures.push("preview_key_missing");
    if (!afterText.text.includes(key)) failures.push("import_key_missing");
    if (closed.open) failures.push("dialog_not_closed");
    if (!closed.hasFlag) failures.push("flag_not_in_list");
    results.push({ config: cfg, failures, screenshot: shot });
    console.log(`${failures.length ? "FAIL" : "ok  "} ${cfg.id.padEnd(17)} overflow=${opened.overflow}/${previewText.overflow}/${afterText.overflow}/${closed.overflow} preview=${/1.*(to create|k vytvoření)/i.test(previewText.text)} imported=${closed.hasFlag}${failures.length ? " " + failures.join(",") : ""}`);
    try { ab(session, ["close"]); } catch {}
  }
  writeFileSync(join(homedir(), ".cache/crowsnest-work/flags-import-qa.json"), JSON.stringify({ generatedAt: new Date().toISOString(), results }, null, 2));
  const failed = results.filter((r) => r.failures.length);
  console.log(`Checks: ${results.length}; failures: ${failed.length}`);
  if (failed.length) process.exitCode = 1;
}
main().catch((e) => { console.error(e); process.exit(2); });

import assert from "node:assert/strict";
import test from "node:test";

import { cs } from "../src/lib/i18n-cs.ts";

const csT = (key, vars = {}) => {
  const value = key.split(".").reduce((node, part) => node?.[part], cs);
  if (typeof value !== "string") return key;
  return value.replace(/\{\{(\w+)\}\}/g, (_m, k) => (vars[k] === undefined ? `{{${k}}}` : String(vars[k])));
};

import {
  cpuPercent,
  formatBytes,
  formatRate,
  freshnessLabel,
  parseVmids,
  proxmoxGuestLabel,
  proxmoxGuestTone,
  ratioPercent,
} from "../src/lib/proxmox-helpers.ts";

test("proxmoxGuestTone maps states to pennant tones", () => {
  assert.equal(proxmoxGuestTone("running"), "up");
  assert.equal(proxmoxGuestTone("stale"), "warn");
  assert.equal(proxmoxGuestTone("unavailable"), "down");
  assert.equal(proxmoxGuestTone("stopped"), "off");
  assert.equal(proxmoxGuestTone("retired"), "off");
  assert.equal(proxmoxGuestTone("unknown"), "off");
});

test("proxmoxGuestLabel gives plain labels", () => {
  assert.equal(proxmoxGuestLabel("running"), "Running");
  assert.equal(proxmoxGuestLabel("stopped"), "Stopped");
  assert.equal(proxmoxGuestLabel("unavailable"), "Unavailable");
  assert.equal(proxmoxGuestLabel("stale"), "Stale");
  assert.equal(proxmoxGuestLabel("retired"), "Retired");
  assert.equal(proxmoxGuestLabel("weird"), "Unknown");
});

test("formatBytes and formatRate handle capacity and rate values", () => {
  assert.equal(formatBytes(0), "-");
  assert.equal(formatBytes(null), "-");
  assert.equal(formatBytes(Number.NaN), "-");
  assert.equal(formatBytes(512), "512 B");
  assert.equal(formatBytes(1536), "1.5 KiB");
  assert.equal(formatBytes(1024 ** 3 * 8), "8.0 GiB");
  assert.equal(formatRate(50), "50 B/s");
  assert.equal(formatRate(null), "-");
  assert.equal(formatRate(-1), "-");
});

test("cpuPercent and ratioPercent clamp and handle missing data", () => {
  assert.equal(cpuPercent({ cpuRatio: 0.5 }), "50%");
  assert.equal(cpuPercent({ cpuRatio: 1.4 }), "100%");
  assert.equal(cpuPercent({ cpuRatio: -1 }), "-");
  assert.equal(cpuPercent({ cpuRatio: Number.NaN }), "-");
  assert.equal(ratioPercent(25, 100), "25%");
  assert.equal(ratioPercent(100, 0), "-");
  assert.equal(ratioPercent(120, 100), "100%");
});

test("parseVmids accepts comma or space lists and rejects invalid tokens", () => {
  assert.deepEqual(parseVmids(""), []);
  assert.deepEqual(parseVmids("101, 102 101"), [101, 102]);
  assert.equal(parseVmids("101,abc"), null);
  assert.equal(parseVmids("0"), null);
  assert.equal(parseVmids("-1"), null);
  assert.equal(parseVmids("1000000000"), null);
});

test("freshnessLabel reports fresh and stale ages", () => {
  const now = Date.parse("2026-03-04T14:00:00Z");
  assert.equal(freshnessLabel(null, now), "No sample yet");
  assert.equal(freshnessLabel("bad", now), "No sample yet");
  assert.equal(freshnessLabel("2026-03-04T13:59:30Z", now), "Fresh now");
  assert.equal(freshnessLabel("2026-03-04T13:45:00Z", now), "Fresh 15m ago");
  assert.equal(freshnessLabel("2026-03-04T11:00:00Z", now), "Stale 3h ago");
  assert.equal(freshnessLabel("2026-03-01T14:00:00Z", now), "Stale 3d ago");
});

import { actionImpact, actionLabel, isActiveTaskState, taskStateLabel, taskStateTone } from "../src/lib/proxmox-helpers.ts";

test("action helpers label the three allow-listed actions and describe impact", () => {
  assert.equal(actionLabel("start"), "Start");
  assert.equal(actionLabel("shutdown"), "Shut down");
  assert.equal(actionLabel("reboot"), "Reboot");
  assert.equal(actionLabel("other"), "other");
  assert.match(actionImpact("start", "web", 101, "node1", "PVE"), /Start CT 101 \(web\) on node1 in PVE/);
  assert.match(actionImpact("shutdown", "web", 101, "node1", "PVE"), /gracefully/);
  assert.match(actionImpact("reboot", "web", 101, "node1", "PVE"), /interrupted/);
});

test("task helpers classify active states, labels and pennant tones", () => {
  assert.equal(isActiveTaskState("pending"), true);
  assert.equal(isActiveTaskState("running"), true);
  assert.equal(isActiveTaskState("succeeded"), false);
  assert.equal(isActiveTaskState("unknown"), false);
  assert.equal(taskStateLabel("succeeded"), "Succeeded");
  assert.equal(taskStateLabel("unknown"), "Outcome unknown");
  assert.equal(taskStateLabel("denied"), "Denied");
  assert.equal(taskStateTone("succeeded"), "up");
  assert.equal(taskStateTone("running"), "warn");
  assert.equal(taskStateTone("unknown"), "warn");
  assert.equal(taskStateTone("failed"), "down");
  assert.equal(taskStateTone("denied"), "down");
  assert.equal(taskStateTone("anything"), "off");
});

test("proxmox helpers use the active translator for Czech labels and impacts", () => {
  const now = Date.parse("2026-03-04T14:00:00Z");
  assert.equal(proxmoxGuestLabel("running", csT), "Běží");
  assert.equal(proxmoxGuestLabel("retired", csT), "Vyřazeno");
  assert.equal(freshnessLabel("2026-03-04T13:45:00Z", now, csT), "Aktuální před 15 min");
  assert.equal(freshnessLabel("2026-03-01T14:00:00Z", now, csT), "Zastaralé před 3 d");
  assert.equal(actionLabel("start", csT), "Spustit");
  assert.equal(actionLabel("shutdown", csT), "Vypnout");
  assert.match(actionImpact("shutdown", "web", 101, "node1", "PVE", csT), /Řádně vypnout CT 101 \(web\)/);
  assert.match(actionImpact("start", "web", 101, "node1", "PVE", csT), /Spustit CT 101 \(web\)/);
  assert.equal(taskStateLabel("succeeded", csT), "Úspěšné");
  assert.equal(taskStateLabel("unknown", csT), "Výsledek neznámý");
});

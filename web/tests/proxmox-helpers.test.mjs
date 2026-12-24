import assert from "node:assert/strict";
import test from "node:test";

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

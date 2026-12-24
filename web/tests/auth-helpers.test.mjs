import assert from "node:assert/strict";
import test from "node:test";

import {
  capsLockWarning,
  entranceDelay,
  nextTabIndex,
  passwordMeetsMinimum,
  passwordToggleLabel,
  previewSeries,
  previewStripCells,
  showcaseStatus,
  showcaseTabLabel,
  themeToggleLabel,
} from "../src/lib/auth-helpers.ts";

test("showcaseStatus maps known states and lowers unknown ones", () => {
  assert.equal(showcaseStatus("up"), "up");
  assert.equal(showcaseStatus("warn"), "warn");
  assert.equal(showcaseStatus("down"), "down");
  assert.equal(showcaseStatus("off"), "off");
  assert.equal(showcaseStatus("unexpected"), "off");
  assert.equal(showcaseStatus(""), "off");
});

test("nextTabIndex wraps arrow keys and honours Home and End", () => {
  assert.equal(nextTabIndex(0, "ArrowRight", 4), 1);
  assert.equal(nextTabIndex(3, "ArrowRight", 4), 0);
  assert.equal(nextTabIndex(0, "ArrowLeft", 4), 3);
  assert.equal(nextTabIndex(2, "ArrowLeft", 4), 1);
  assert.equal(nextTabIndex(0, "ArrowDown", 4), 1);
  assert.equal(nextTabIndex(3, "ArrowDown", 4), 0);
  assert.equal(nextTabIndex(0, "ArrowUp", 4), 3);
  assert.equal(nextTabIndex(2, "Home", 4), 0);
  assert.equal(nextTabIndex(0, "End", 4), 3);
  assert.equal(nextTabIndex(1, "Enter", 4), null);
  assert.equal(nextTabIndex(0, "ArrowRight", 0), null);
});

test("capsLockWarning returns the message only when Caps Lock is on", () => {
  assert.equal(capsLockWarning(true, "Caps Lock is on."), "Caps Lock is on.");
  assert.equal(capsLockWarning(false, "Caps Lock is on."), null);
});

test("passwordMeetsMinimum checks the setup threshold", () => {
  assert.equal(passwordMeetsMinimum("short", 12), false);
  assert.equal(passwordMeetsMinimum("exactly-12ch", 12), true);
  assert.equal(passwordMeetsMinimum("a much longer password", 12), true);
  assert.equal(passwordMeetsMinimum("", 12), false);
  assert.equal(passwordMeetsMinimum("anything", 0), true);
});

test("themeToggleLabel names the action, not the current state", () => {
  assert.equal(themeToggleLabel(true, "Switch to dark theme", "Switch to light theme"), "Switch to light theme");
  assert.equal(themeToggleLabel(false, "Switch to dark theme", "Switch to light theme"), "Switch to dark theme");
});

test("passwordToggleLabel names the action, not the current state", () => {
  assert.equal(passwordToggleLabel(false, "Show password", "Hide password"), "Show password");
  assert.equal(passwordToggleLabel(true, "Show password", "Hide password"), "Hide password");
});

test("showcaseTabLabel includes position for screen readers", () => {
  assert.equal(showcaseTabLabel("Uptime", 0, 4), "Uptime, tab 1 of 4");
  assert.equal(showcaseTabLabel("On call", 3, 4), "On call, tab 4 of 4");
});

test("entranceDelay staggers blocks and never goes negative", () => {
  assert.equal(entranceDelay(0), 0);
  assert.equal(entranceDelay(1), 90);
  assert.equal(entranceDelay(3), 270);
  assert.equal(entranceDelay(2, 120), 240);
  assert.equal(entranceDelay(-1), 0);
});

test("previewStripCells is deterministic and only emits known cell characters", () => {
  const a = previewStripCells(42, 60);
  const b = previewStripCells(42, 60);
  assert.equal(a, b);
  assert.equal(a.length, 60);
  assert.match(a, /^[uwdn]+$/);
  // different seeds produce different strips
  assert.notEqual(previewStripCells(1, 60), previewStripCells(2, 60));
  // empty request
  assert.equal(previewStripCells(7, 0), "");
});

test("previewSeries is deterministic and stays in a plausible response-time band", () => {
  const a = previewSeries(7, 24);
  const b = previewSeries(7, 24);
  assert.deepEqual(a, b);
  assert.equal(a.length, 24);
  for (const v of a) {
    assert.ok(v >= 120 && v < 520, `value ${v} out of band`);
  }
  assert.notDeepEqual(previewSeries(1, 24), previewSeries(2, 24));
  assert.deepEqual(previewSeries(3, 0), []);
});

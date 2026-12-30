import test from "node:test";
import assert from "node:assert/strict";
import { DEFAULT_PREFS, HOME_SECTIONS, normalizePrefs, normalizeThresholds } from "../src/lib/prefs.ts";

test("preferences default to every Home section in order for a new person", () => {
  for (const input of [undefined, null, {}, "bad", 42]) {
    const prefs = normalizePrefs(input);
    assert.equal(prefs.spacing, "comfortable");
    assert.deepEqual(prefs.homeOrder, HOME_SECTIONS.map((s) => s.id));
    assert.deepEqual(prefs.homeHidden, []);
    assert.deepEqual(prefs.pinnedNav, []);
    assert.deepEqual(prefs.thresholds, {});
  }
});

test("preferences keep order, drop unknown sections and never blank the page", () => {
  const prefs = normalizePrefs({
    spacing: "compact",
    homeOrder: ["sites", "gone", "sites"],
    homeHidden: ["fleet", "nope", "fleet"],
    pinnedNav: ["hosts", "hosts", 7],
  });
  assert.equal(prefs.spacing, "compact");
  assert.equal(prefs.homeOrder[0], "sites");
  assert.equal(new Set(prefs.homeOrder).size, prefs.homeOrder.length);
  assert.deepEqual([...prefs.homeOrder].sort(), [...DEFAULT_PREFS.homeOrder].sort());
  assert.deepEqual(prefs.homeHidden, ["fleet"]);
  assert.deepEqual(prefs.pinnedNav, ["hosts"]);
});

test("an unknown spacing value falls back to comfortable", () => {
  assert.equal(normalizePrefs({ spacing: "tiny" }).spacing, "comfortable");
  assert.equal(normalizePrefs({ spacing: "compact" }).spacing, "compact");
});

test("threshold preferences keep valid percentages and drop invalid or empty entries", () => {
  const clean = normalizeThresholds({
    default: { cpuPercent: 90, memoryPercent: 101, diskPercent: 0 },
    tags: { prod: { cpuPercent: 85, diskPercent: -5 }, empty: { memoryPercent: 0 } },
    hosts: { "host_1": { memoryPercent: 75 }, "": { cpuPercent: 80 } },
  });
  assert.deepEqual(clean, {
    default: { cpuPercent: 90 },
    tags: { prod: { cpuPercent: 85 } },
    hosts: { host_1: { memoryPercent: 75 } },
  });
  assert.deepEqual(normalizeThresholds({ default: { cpuPercent: "90" } }), {});
});

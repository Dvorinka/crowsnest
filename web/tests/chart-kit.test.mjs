import assert from "node:assert/strict";
import test from "node:test";

import { barCells, cellWord, nearestIndex, sampleRows, stripSummary } from "../src/components/charts/helpers.ts";

test("sampleRows returns evenly spaced indexes and always includes the last", () => {
  assert.deepEqual(sampleRows(0), []);
  assert.deepEqual(sampleRows(1), [0]);
  assert.deepEqual(sampleRows(5), [0, 1, 2, 3, 4]);
  assert.deepEqual(sampleRows(24), Array.from({ length: 24 }, (_, i) => i));
  // 48 points sampled to ~24 rows: every other index plus the last
  const rows = sampleRows(48, 24);
  assert.equal(rows[0], 0);
  assert.equal(rows[rows.length - 1], 47);
  assert.ok(rows.length <= 25);
  // 100 points sampled to 24 rows
  const big = sampleRows(100, 24);
  assert.equal(big[0], 0);
  assert.equal(big[big.length - 1], 99);
  assert.ok(big.length <= 25);
  // every index is unique and in range
  assert.equal(new Set(big).size, big.length);
  assert.ok(big.every((i) => i >= 0 && i < 100));
});

test("barCells maps bar states to single-character strip cells", () => {
  assert.equal(barCells([]), "");
  assert.equal(barCells(["up"]), "u");
  assert.equal(barCells(["degraded"]), "w");
  assert.equal(barCells(["down"]), "d");
  assert.equal(barCells(["none"]), "n");
  assert.equal(barCells(["up", "up", "degraded", "down", "none", "up"]), "uuw dnu".replace(" ", ""));
  // unknown values fall through to "n" (no data)
  assert.equal(barCells(["unexpected"]), "n");
});

test("stripSummary counts each cell type correctly", () => {
  assert.deepEqual(stripSummary(""), { up: 0, warn: 0, down: 0, none: 0, total: 0 });
  assert.deepEqual(stripSummary("u"), { up: 1, warn: 0, down: 0, none: 0, total: 1 });
  assert.deepEqual(stripSummary("uuw dnu".replace(" ", "")), { up: 3, warn: 1, down: 1, none: 1, total: 6 });
  assert.deepEqual(stripSummary("ddd"), { up: 0, warn: 0, down: 3, none: 0, total: 3 });
  assert.deepEqual(stripSummary("nnn"), { up: 0, warn: 0, down: 0, none: 3, total: 3 });
});

test("cellWord returns the human-readable status for each cell", () => {
  assert.equal(cellWord("u"), "Up");
  assert.equal(cellWord("w"), "Degraded");
  assert.equal(cellWord("d"), "Down");
  assert.equal(cellWord("n"), "No data");
  assert.equal(cellWord("x"), "Up"); // unknown defaults to Up
});

test("nearestIndex clamps to the window and rounds to the closest point", () => {
  assert.equal(nearestIndex(0, 0, 15, 10), 0);
  assert.equal(nearestIndex(7, 0, 15, 10), 0); // rounds down
  assert.equal(nearestIndex(8, 0, 15, 10), 1); // rounds up
  assert.equal(nearestIndex(135, 0, 15, 10), 9); // last index
  assert.equal(nearestIndex(200, 0, 15, 10), 9); // clamped to last
  assert.equal(nearestIndex(-50, 0, 15, 10), 0); // clamped to first
  assert.equal(nearestIndex(0, 0, 15, 0), 0); // empty window
  assert.equal(nearestIndex(30, 100, 15, 10), 0); // before window start, clamped
});

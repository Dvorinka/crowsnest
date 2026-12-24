import assert from "node:assert/strict";
import test from "node:test";

import { chartMarks } from "../src/components/pennant/home-signals.ts";

const day = new Date();
day.setHours(0, 0, 0, 0);
const at = (minutes) => new Date(day.getTime() + minutes * 60_000).toISOString();

test("confirmed DNS and TLS changes become chart markers", () => {
  const marks = chartMarks(
    [{ occurredAt: at(9 * 60 + 30), kind: "deploy", version: "v1.4.0", title: "Deploy" }],
    [{ confirmedAt: at(9 * 60 + 10), domainName: "example.com", section: "dns" }],
    0,
  );
  assert.deepEqual(
    marks.map((m) => m.label),
    ["example.com dns", "deploy v1.4.0"],
  );
  assert.equal(Math.round(marks[0].min), 9 * 60 + 10);
});

test("markers outside the chart window and invalid dates are dropped", () => {
  const marks = chartMarks(
    [
      { occurredAt: at(60), kind: "config", title: "Old" },
      { occurredAt: "not-a-date", kind: "deploy", title: "Bad" },
      { occurredAt: at(600), kind: "deploy", title: "Fresh" },
    ],
    [{ confirmedAt: at(9 * 60 + 59), domainName: "example.com", section: "tls" }],
    9 * 60,
  );
  assert.deepEqual(
    marks.map((m) => m.label),
    ["example.com tls", "Fresh"],
  );
});

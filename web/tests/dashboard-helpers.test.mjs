import assert from "node:assert/strict";
import test from "node:test";

import {
  alignSeries,
  annotationMarkers,
  builtinVariables,
  clampPanelLayout,
  defaultVariableValues,
  formatUnit,
  latestValue,
  movePanel,
  nextPanelLayout,
  panelNoteContent,
  panelThresholds,
  parseLabelValues,
  parsePromRange,
  promDuration,
  resizePanel,
  substitutePromQL,
  sumLatest,
  tvSharePath,
} from "../src/lib/dashboard-helpers.ts";

test("defaultVariableValues and builtinVariables resolve defaults and interval tokens", () => {
  const vars = defaultVariableValues([
    { name: "env", type: "custom", options: ["prod", "staging"], default: "prod" },
    { name: "step", type: "interval", options: ["1m", "5m"], default: "5m" },
    { name: "instance", type: "query", query: "label_values(up, instance)", default: "web-1" },
    { name: "cluster", type: "constant", default: "pve" },
    { name: "host", type: "entity", entity: "host" },
  ], { env: "staging", cluster: "override" });
  assert.deepEqual(vars, { env: "staging", step: "5m", instance: "web-1", cluster: "override", host: "" });
  assert.deepEqual(builtinVariables(15, "6h"), { __interval: "15s", __rate_interval: "60s", __range: "6h" });
  assert.equal(promDuration(12), "12s");
  assert.equal(tvSharePath("a/b"), "/tv/a%2Fb");
});

test("parseLabelValues handles both Grafana forms", () => {
  assert.deepEqual(parseLabelValues("label_values(node_uname_info, instance)"), { match: "node_uname_info", label: "instance" });
  assert.deepEqual(parseLabelValues("label_values(instance)"), { match: "", label: "instance" });
  assert.equal(parseLabelValues("rate(up[5m])"), null);
  assert.equal(parseLabelValues('label_values(bad"quote, instance)'), null);
});

test("substitutePromQL escapes values and refuses structural changes", () => {
  assert.equal(substitutePromQL('up{instance="$instance"}', { instance: 'web-1"}' }), 'up{instance="web-1\\"}"}');
  assert.equal(substitutePromQL('up{job=~"$job"}', { job: "api|worker.*" }), 'up{job=~"api|worker.*"}');
  assert.equal(substitutePromQL('rate(x[$__interval])', { __interval: "15s" }), "rate(x[15s])");
  assert.equal(substitutePromQL('up{job="$missing"}', { job: "api" }), 'up{job="$missing"}');
  assert.equal(substitutePromQL("up{path='$p'}", { p: "a'b" }), "up{path='a\\'b'}");
  assert.throws(() => substitutePromQL("$selector", { selector: "up} or vector(1)" }));
  assert.throws(() => substitutePromQL('up{job="$job"}', { job: "a\nb" }));
  assert.throws(() => substitutePromQL("up{job=`$job`}", { job: "a`b" }));
  assert.throws(() => substitutePromQL('up{job="$unterminated}', { job: "x" }));
});

test("parsePromRange, alignSeries and aggregation work on matrix payloads", () => {
  const parsed = parsePromRange({
    resultType: "matrix",
    result: [
      { metric: { __name__: "requests_total", instance: "web-1", env: "prod" }, values: [[120, "10"], [180, "20"]] },
      { metric: { __name__: "requests_total", instance: "web-2", env: "prod" }, values: [[180, "abc"]] },
      { metric: {}, values: [[180, 5]] },
    ],
  });
  assert.equal(parsed.length, 3);
  assert.equal(parsed[0].name, "requests_total{env=prod, instance=web-1}");
  const aligned = alignSeries(parsed, 60, 240, 60);
  assert.equal(aligned.gridLen, 4);
  assert.equal(aligned.stepMin, 1);
  assert.deepEqual(aligned.values[0], [Number.NaN, 10, 20, Number.NaN]);
  assert.equal(latestValue([aligned.values[0]]), 20);
  assert.equal(sumLatest(aligned.values), 25);
  assert.deepEqual(parsePromRange({ resultType: "vector", result: [] }), []);
  assert.deepEqual(parsePromRange(null), []);
});

test("formatUnit handles percentages, bytes, durations and plain numbers", () => {
  assert.equal(formatUnit("percentunit")(0.524), "52%");
  assert.equal(formatUnit("%")(0.524), "1%");
  assert.equal(formatUnit("bytes")(1536), "1.5 KiB");
  assert.equal(formatUnit("s")(0.25), "250 ms");
  assert.equal(formatUnit("s")(90), "1.5 min");
  assert.equal(formatUnit("")(1234.56), "1,234.6");
  assert.equal(formatUnit("")(0.1234), "0.12");
  assert.equal(formatUnit("")(Number.NaN), "-");
});

test("panel options helpers and layout clamping", () => {
  assert.deepEqual(panelNoteContent({ text: "Hello" }).text, "Hello");
  assert.equal(panelNoteContent({ text: "Hello" }).original, undefined);
  const note = panelNoteContent({ original: { type: "worldmap", title: "Map" } });
  assert.equal(note.text, "");
  assert.match(note.original ?? "", /worldmap/);
  assert.deepEqual(panelThresholds({ thresholds: [{ value: 80, color: "red" }, { value: 60, color: "amber" }, { value: "x" }] }), [[60, "amber"], [80, "red"]]);
  assert.deepEqual(clampPanelLayout({ x: 10, y: -5, w: 6, h: 99 }), { x: 6, y: 0, w: 6, h: 48 });
  assert.deepEqual(movePanel({ x: 0, y: 0, w: 4, h: 4 }, -2, 3), { x: 0, y: 3, w: 4, h: 4 });
  assert.deepEqual(movePanel({ x: 8, y: 0, w: 4, h: 4 }, 3, 0), { x: 8, y: 0, w: 4, h: 4 });
  assert.deepEqual(resizePanel({ x: 8, y: 0, w: 4, h: 4 }, 3, -10), { x: 8, y: 0, w: 4, h: 1 });
  assert.deepEqual(nextPanelLayout([{ x: 0, y: 0, w: 6, h: 7 }, { x: 6, y: 4, w: 6, h: 8 }]), { x: 0, y: 12, w: 6, h: 7 });
});

test("annotationMarkers keeps deploys and open incidents inside the window", () => {
  const start = Date.parse("2026-03-04T12:00:00Z") / 1000;
  const end = Date.parse("2026-03-04T14:00:00Z") / 1000;
  const marks = annotationMarkers(
    [
      { kind: "deploy", title: "api", version: "1.2.0", occurredAt: "2026-03-04T13:00:00Z" },
      { kind: "config", title: "apply", occurredAt: "2026-03-04T11:00:00Z" },
      { kind: "change", title: "dns", occurredAt: "2026-03-04T13:30:00Z" },
    ],
    [
      { title: "API down", state: "open", startedAt: "2026-03-04T13:10:00Z" },
      { title: "Old", state: "resolved", startedAt: "2026-03-04T13:20:00Z" },
    ],
    start,
    end,
  );
  assert.equal(marks.length, 3);
  assert.deepEqual(marks.map((m) => m.kind), ["deploy", "incident", "change"]);
  assert.equal(marks[0].label, "deploy 1.2.0");
});

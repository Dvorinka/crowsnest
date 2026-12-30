import assert from "node:assert/strict";
import test from "node:test";

import {
  buildTimeline,
  formatTimelineValue,
  layerLabel,
  nearestLayerPoint,
  seriesRange,
  timelineSpansDays,
  timelineTicks,
  timePercent,
  valueYPercent,
  zScoreTone,
} from "../src/lib/sightline-timeline.ts";
import { cs } from "../src/lib/i18n-cs.ts";

const raw = {
  start: "2026-12-25T10:00:00.000Z",
  end: "2026-12-25T11:00:00.000Z",
  onset: "2026-12-25T10:20:00.000Z",
  series: [
    { layer: "metrics", label: "CPU", points: [
      { t: "2026-12-25T10:30:00.000Z", value: 80 },
      { t: "2026-12-25T10:10:00.000Z", value: 20 },
    ] },
    { layer: "changes", label: "Deploy", points: [{ t: "2026-12-25T10:15:00.000Z", value: 1 }] },
    { layer: "unknown", label: "Ignored", points: [{ t: "2026-12-25T10:10:00.000Z", value: 1 }] },
    { layer: "logs", label: "Empty", points: [{ t: "bad", value: 1 }, { t: "2026-12-25T10:10:00.000Z", value: Number.NaN }] },
  ],
};

test("buildTimeline groups known layers in canonical order and sorts points", () => {
  const built = buildTimeline(raw);
  assert.deepEqual(built.groups.map((group) => group.layer), ["changes", "metrics"]);
  assert.deepEqual(built.groups[1].points.map((point) => point.value), [20, 80]);
  assert.equal(built.pointCount, 3);
  assert.ok(Math.abs(built.domain.onsetPct - 100 / 3) < 1e-6);
  assert.equal(Math.round(timePercent(built.domain.onsetMs, built.domain)), 33);
});

test("domain onset clamps to the shared clock and bad endpoints fall back to points", () => {
  const early = buildTimeline({ ...raw, onset: "2026-12-25T09:00:00.000Z" });
  assert.equal(early.domain.onsetPct, 0);
  const late = buildTimeline({ ...raw, onset: "2026-12-25T12:00:00.000Z" });
  assert.equal(late.domain.onsetPct, 100);
  const derived = buildTimeline({ ...raw, start: "invalid", end: "invalid", onset: "invalid" });
  assert.equal(derived.domain.startMs, Date.parse(raw.series[0].points[1].t));
  assert.equal(derived.domain.endMs, Date.parse(raw.series[0].points[0].t));
  assert.equal(timePercent(derived.domain.startMs - 1000, derived.domain), 0);
  assert.equal(timePercent(derived.domain.endMs + 1000, derived.domain), 100);
});

test("series scaling handles flat values and maps values top-down", () => {
  const flat = seriesRange([5, 5, 5]);
  assert.ok(flat.low < 5 && flat.high > 5);
  assert.equal(valueYPercent(2, 0, 1), 0);
  assert.equal(valueYPercent(0, 0, 1), 100);
  assert.equal(valueYPercent(0.5, 0, 1), 50);
  assert.equal(valueYPercent(0.5, 0.5, 0.5), 50);
});

test("nearestLayerPoint picks the closest timestamp and keeps the earlier tie", () => {
  const points = [
    { t: "a", ms: 1000, value: 1, seriesLabel: "A" },
    { t: "b", ms: 2000, value: 2, seriesLabel: "A" },
  ];
  assert.equal(nearestLayerPoint(points, 1400)?.ms, 1000);
  assert.equal(nearestLayerPoint(points, 1500)?.ms, 1000);
  assert.equal(nearestLayerPoint(points, 1900)?.ms, 2000);
  assert.equal(nearestLayerPoint([], 1000), null);
});

test("ticks, time formatting and value formatting stay predictable", () => {
  assert.deepEqual(timelineTicks(0, 400, 5), [0, 100, 200, 300, 400]);
  assert.deepEqual(timelineTicks(10, 10, 5), [10]);
  assert.equal(formatTimelineValue(0), "0");
  assert.equal(formatTimelineValue(0.5), "0.5");
  assert.equal(formatTimelineValue(12.345), "12.35");
  assert.equal(formatTimelineValue(1234), "1234");
  assert.equal(timelineSpansDays(Date.parse("2026-12-25T10:00:00.000Z"), Date.parse("2026-12-26T10:00:00.000Z")), true);
  assert.equal(timelineSpansDays(Date.parse("2026-12-25T10:00:00.000Z"), Date.parse("2026-12-25T11:00:00.000Z")), false);
});

test("zScoreTone marks the robust baseline thresholds", () => {
  assert.equal(zScoreTone(0.5), "ok");
  assert.equal(zScoreTone(-2.5), "warn");
  assert.equal(zScoreTone(3.5), "bad");
});

test("layer labels follow the active translator", () => {
  const t = (key) => key.split(".").reduce((node, part) => node?.[part], cs) ?? key;
  assert.equal(layerLabel("metrics", t), "Metriky");
  assert.equal(layerLabel("changes", t), "Změny");
  assert.equal(layerLabel("unknown", t), "unknown");
  const built = buildTimeline(raw, t);
  assert.equal(built.groups[0].label, "Změny");
  assert.equal(built.groups[1].label, "Metriky");
});

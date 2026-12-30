import assert from "node:assert/strict";
import test from "node:test";

import {
  DEFAULT_ANALYTICS_RANGE,
  DEFAULT_FUNNEL_STEPS,
  buildTrendChart,
  cohortRates,
  formatCls,
  formatCount,
  formatDateShort,
  formatDurationSeconds,
  formatMilliseconds,
  formatPropertyValue,
  formatRatePercent,
  formatRelativeTime,
  funnelMetrics,
  isTelemetryGateError,
  normalizeFunnelSteps,
  parseAnalyticsRange,
  parseFunnelSteps,
  personLabel,
  personPrimaryId,
  propertyEntries,
  retentionPeriods,
  retentionRows,
  summarizeProperties,
  vitalTone,
  vitalsRows,
} from "../src/modules/analytics/helpers.ts";

test("parseAnalyticsRange accepts the four ranges and falls back to 30d", () => {
  assert.equal(parseAnalyticsRange("24h"), "24h");
  assert.equal(parseAnalyticsRange("7d"), "7d");
  assert.equal(parseAnalyticsRange("30d"), "30d");
  assert.equal(parseAnalyticsRange("90d"), "90d");
  assert.equal(parseAnalyticsRange("1h"), DEFAULT_ANALYTICS_RANGE);
  assert.equal(parseAnalyticsRange(null), DEFAULT_ANALYTICS_RANGE);
});

test("funnel step parsing splits, trims and normalizes comma lists", () => {
  assert.deepEqual(parseFunnelSteps(DEFAULT_FUNNEL_STEPS), ["$pageview", "product_viewed", "add_to_cart", "purchase"]);
  assert.deepEqual(parseFunnelSteps(" a , b ,, c "), ["a", "b", "c"]);
  assert.deepEqual(normalizeFunnelSteps([" a ", "", " b"]), ["a", "b"]);
});

test("number, rate and duration formatters handle edge cases", () => {
  assert.equal(formatCount(1234567), "1,234,567");
  assert.equal(formatCount(Number.NaN), "-");
  assert.equal(formatRatePercent(0), "0%");
  assert.equal(formatRatePercent(0.423), "0.4%");
  assert.equal(formatRatePercent(42.3), "42.3%");
  assert.equal(formatRatePercent(1), "1%");
  assert.equal(formatRatePercent(100), "100%");
  assert.equal(formatRatePercent(Number.NaN), "-");
  assert.equal(formatDurationSeconds(42), "42s");
  assert.equal(formatDurationSeconds(84), "1m 24s");
  assert.equal(formatDurationSeconds(3600), "1h");
  assert.equal(formatDurationSeconds(3660), "1h 1m");
  assert.equal(formatMilliseconds(180), "180 ms");
  assert.equal(formatMilliseconds(2100), "2.1 s");
  assert.equal(formatCls(0.04), "0.04");
});

test("vitalTone and vitalsRows apply Web Vitals thresholds", () => {
  assert.equal(vitalTone("lcpMs", 2100), "up");
  assert.equal(vitalTone("lcpMs", 3000), "warn");
  assert.equal(vitalTone("lcpMs", 5000), "down");
  assert.equal(vitalTone("cls", 0.04), "up");
  assert.equal(vitalTone("cls", 0.2), "warn");
  assert.equal(vitalTone("cls", 0.3), "down");
  assert.equal(vitalTone("inpMs", 180), "up");
  assert.equal(vitalTone("inpMs", 350), "warn");
  assert.equal(vitalTone("inpMs", 600), "down");
  assert.equal(vitalTone("ttfbMs", 800), "up");
  assert.equal(vitalTone("ttfbMs", 1800), "warn");
  assert.equal(vitalTone("ttfbMs", 2000), "down");

  const rows = vitalsRows({ lcpMs: 2100, cls: 0.04, inpMs: 600, ttfbMs: 300, samples: 12 });
  assert.deepEqual(rows.map((row) => row.key), ["lcpMs", "cls", "inpMs", "ttfbMs"]);
  assert.equal(rows[0].value, "2.1 s");
  assert.equal(rows[0].tone, "up");
  assert.equal(rows[2].tone, "down");
  assert.equal(rows[2].note, "Poor");

  const empty = vitalsRows({ lcpMs: 2100, cls: 0.04, inpMs: 180, ttfbMs: 300, samples: 0 });
  assert.ok(empty.every((row) => row.tone === "off" && row.value === "-" && row.note === "No samples"));
});

test("funnelMetrics computes share, step conversion and drop-off", () => {
  const metrics = funnelMetrics([
    { event: "$pageview", count: 100, conversionRate: 100 },
    { event: "product_viewed", count: 40, conversionRate: 40 },
    { event: "purchase", count: 10, conversionRate: 10 },
  ]);
  assert.equal(metrics.length, 3);
  assert.equal(metrics[0].share, 100);
  assert.equal(metrics[0].stepRate, 100);
  assert.equal(metrics[0].dropoff, 0);
  assert.equal(metrics[1].share, 40);
  assert.equal(metrics[1].stepRate, 40);
  assert.equal(metrics[1].dropoff, 60);
  assert.equal(metrics[1].dropoffRate, 60);
  assert.equal(metrics[2].share, 10);
  assert.equal(metrics[2].stepRate, 25);
  assert.equal(metrics[2].dropoff, 30);
  assert.equal(metrics[2].dropoffRate, 75);
  assert.equal(metrics[0].reportedRate, 100);

  const zeros = funnelMetrics([{ event: "a", count: 0 }, { event: "b", count: 0 }]);
  assert.ok(zeros.every((row) => row.share === 0 && row.stepRate === 0 && row.dropoff === 0));
});

test("retention cohorts handle counts and already-percent values", () => {
  assert.deepEqual(cohortRates({ date: "2026-12-20T00:00:00Z", size: 100, values: [100, 40, 10] }), [100, 40, 10]);
  assert.deepEqual(cohortRates({ date: "2026-12-20T00:00:00Z", size: 100, values: [100, 42] }).map((v) => v), [100, 42]);
  assert.deepEqual(cohortRates({ date: "2026-12-20T00:00:00Z", size: 40, values: [100, 40] }), [100, 40]);
  assert.deepEqual(cohortRates({ date: "2026-12-20T00:00:00Z", size: 0, values: [50, 0] }), [50, 0]);
  assert.deepEqual(cohortRates({ date: "2026-12-20T00:00:00Z", size: 4, values: [4, "bad"] }), [100, 0]);

  const retention = {
    periods: 3,
    cohorts: [
      { date: "2026-12-20T00:00:00Z", size: 10, values: [10, 5] },
      { date: "2026-12-21T00:00:00Z", size: 20, values: [20, 10, 2] },
    ],
  };
  assert.equal(retentionPeriods(retention), 3);
  const rows = retentionRows(retention);
  assert.equal(rows[0].dateLabel, "Dec 20");
  assert.deepEqual(rows[0].rates, [100, 50, 0]);
  assert.deepEqual(rows[1].rates, [100, 50, 10]);
});

test("person property helpers format values safely", () => {
  assert.equal(formatDateShort("2026-12-20T00:00:00Z"), "Dec 20");
  assert.equal(formatPropertyValue(null), "-");
  assert.equal(formatPropertyValue(true), "true");
  assert.equal(formatPropertyValue({ a: 1 }), '{"a":1}');
  const entries = propertyEntries({ plan: "pro", email: "a@example.com" });
  assert.deepEqual(entries.map((entry) => entry.key), ["email", "plan"]);
  assert.equal(summarizeProperties({ plan: "pro", email: "a@example.com", seats: 3 }, 2), 'email=a@example.com, plan=pro +1');
  assert.equal(summarizeProperties(null), "-");

  const person = { id: "p1", distinctIds: ["user-1", "anon-2"], properties: { email: "a@example.com" } };
  assert.equal(personPrimaryId(person), "user-1");
  assert.equal(personLabel(person), "a@example.com");
  assert.equal(personLabel({ id: "p2", distinctIds: [], properties: {} }), "p2");
});

test("analytics helpers use the active translator for vitals and relative times", async () => {
  const { cs } = await import("../src/lib/i18n-cs.ts");
  const csT = (key, vars = {}) => {
    const value = key.split(".").reduce((node, part) => node?.[part], cs);
    if (typeof value !== "string") return key;
    return value.replace(/\{\{(\w+)\}\}/g, (_m, k) => (vars[k] === undefined ? `{{${k}}}` : String(vars[k])));
  };
  const rows = vitalsRows({ lcpMs: 2100, cls: 0.04, inpMs: 600, ttfbMs: 300, samples: 12 }, csT);
  assert.equal(rows[0].label, "LCP");
  assert.equal(rows[0].note, "Dobré, pod 2,5 s");
  assert.equal(rows[2].note, "Špatné");
  const empty = vitalsRows({ lcpMs: 2100, cls: 0.04, inpMs: 180, ttfbMs: 300, samples: 0 }, csT);
  assert.equal(empty[0].note, "Žádné vzorky");
  const now = Date.parse("2026-12-25T12:00:00Z");
  assert.equal(formatRelativeTime("2026-12-25T11:59:40Z", now, csT), "právě teď");
  assert.equal(formatRelativeTime("2026-12-25T11:45:00Z", now, csT), "před 15 min");
  assert.equal(formatRelativeTime("2026-12-23T12:00:00Z", now, csT), "před 2 dny");
  assert.notEqual(formatDateShort("2026-12-20T00:00:00Z", "cs-CZ"), "Dec 20");
});

test("formatRelativeTime and buildTrendChart align point series on a minute grid", () => {
  const now = Date.parse("2026-12-25T12:00:00Z");
  assert.equal(formatRelativeTime("not-a-date", now), "not-a-date");
  assert.equal(formatRelativeTime("2026-12-25T11:59:40Z", now), "just now");
  assert.equal(formatRelativeTime("2026-12-25T11:45:00Z", now), "15m ago");
  assert.equal(formatRelativeTime("2026-12-25T09:00:00Z", now), "3h ago");
  assert.equal(formatRelativeTime("2026-12-23T12:00:00Z", now), "2d ago");

  const chart = buildTrendChart(
    [
      {
        label: "Chrome",
        points: [
          { t: "2026-12-25T10:00:00Z", value: 10 },
          { t: "2026-12-25T11:00:00Z", value: 12 },
        ],
      },
      {
        label: "Safari",
        points: [{ t: "2026-12-25T10:00:00Z", value: 4 }],
      },
    ],
    now,
  );
  assert.equal(chart.step, 60);
  assert.equal(chart.series.length, 2);
  assert.deepEqual(chart.series[0].values, [10, 12]);
  assert.deepEqual(chart.series[1].values, [4, Number.NaN]);
  assert.equal(chart.series[0].color, "var(--d1)");
  assert.equal(chart.series[1].color, "var(--d2)");
  assert.equal(chart.series[0].name, "Chrome");
  assert.deepEqual(buildTrendChart([], now), { t0: 0, step: 1, series: [] });
});

test("gate error helper recognizes 403 and 503 only", () => {
  assert.equal(isTelemetryGateError({ status: 403 }), true);
  assert.equal(isTelemetryGateError({ status: 503 }), true);
  assert.equal(isTelemetryGateError({ status: 404 }), false);
  assert.equal(isTelemetryGateError(new Error("boom")), false);
  assert.equal(isTelemetryGateError(null), false);
});

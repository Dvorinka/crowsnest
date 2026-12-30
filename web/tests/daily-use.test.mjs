import test from "node:test";
import assert from "node:assert/strict";
import { durationText, recheckSeconds } from "../src/lib/duration.ts";
import { siteRows, missingSites, minuteCheck } from "../src/lib/site-list.ts";
import { formatMetricVal, metricChoices, metricUnit } from "../src/modules/metrics/helpers.ts";

test("site list keeps all checks, joins exact hostnames and respects an explicit link", () => {
  const domains = ["example.test", "idle.test"].map((name) => ({ domain: { name } }));
  const checks = [
    { type: "http", target: "https://EXAMPLE.test:443/path" },
    { type: "keyword", target: "https://shop.example.test" },
    { type: "http", target: "https://api.example.test", domainName: "example.test" },
    { type: "push", target: "idle.test" },
    { type: "tcp", target: "db.example.test:5432" },
  ];
  const rows = siteRows(checks, domains);
  assert.deepEqual(rows.slice(0, 5).map((r) => r.check), checks);
  assert.deepEqual(rows.map((r) => r.domain), [domains[0], undefined, domains[0], undefined, undefined, domains[1]]);
  assert.equal(siteRows([], []).length, 0);
});

test("domain recheck intervals preserve exact seconds and enforce server bounds", () => {
  assert.equal(durationText(21600), "6 h");
  for (const n of [300, 301, 86400, 604800]) assert.equal(recheckSeconds(durationText(n)), n);
  assert.equal(recheckSeconds(" 5 MIN "), 300);
  assert.equal(recheckSeconds("21600"), 21600);
  for (const value of ["0", "299 s", "8d", "6 hours", "1.5 min", "-1 h", ""]) assert.equal(recheckSeconds(value), 0);
});

test("metric shortcuts prefer common host gauges and never invent an available metric", () => {
  const cpu = "crowsnest_host_cpu_percent";
  assert.deepEqual(metricChoices(["aa", "node_cpu_usage_percent", cpu]).map((v) => v.query), [cpu]);
  assert.equal(metricChoices(["something_else"]).length, 0);
  assert.equal(metricChoices(["crowsnest_check_duration_seconds"])[0].label, "daily.response");
  assert.equal(metricUnit("crowsnest_host_net_bytes"), "bytes/s");
  assert.equal(metricUnit("rate(node_receive_bytes_total[5m])"), "bytes/s");
  assert.equal(metricUnit("rate(requests_total[5m])"), "rate");
});

test("metrics use precise sub-millisecond, binary, count, rate and percent units", () => {
  assert.equal(formatMetricVal(1536, "bytes"), "1.5 KiB");
  assert.equal(formatMetricVal(1048576, "bytes/s"), "1 MiB/s");
  assert.equal(formatMetricVal(0.000042, "seconds"), "42 µs");
  assert.equal(formatMetricVal(1200, "ms"), "1.2 s");
  assert.equal(formatMetricVal(0.03219, "percent"), "0.0322%");
  assert.equal(formatMetricVal(4567, "rate"), "4.57k/s");
  assert.equal(formatMetricVal(4.2e-7), "4.2e-7");
  assert.equal(formatMetricVal(0), "0");
  assert.equal(formatMetricVal(NaN), "-");
});

test("one-press setup ignores archived, paused and newly covered sites on retry", () => {
  const domains = ["a.test", "b.test", "old.test", "c.test"].map((name) => ({ domain: { name, archived: name === "old.test" } }));
  const existing = [{ ...minuteCheck("a.test"), status: "paused" }];
  assert.deepEqual(missingSites(siteRows(existing, domains)), ["b.test", "c.test"]);
  const created = minuteCheck("b.test");
  assert.equal(created.target, "https://b.test");
  assert.equal(created.intervalSeconds, 60);
  assert.deepEqual(missingSites(siteRows([...existing, created], domains)), ["c.test"]);
});

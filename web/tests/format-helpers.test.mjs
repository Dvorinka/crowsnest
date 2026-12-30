import assert from "node:assert/strict";
import test from "node:test";

import { cs } from "../src/lib/i18n-cs.ts";
import { DAY, formatDate, formatMonthYear, formatShort, relativeDays } from "../src/lib/format.ts";
import { formatMetricVal, formatNumber, seriesLabel } from "../src/modules/metrics/helpers.ts";

const csT = (key, vars = {}) => {
  const value = key.split(".").reduce((node, part) => node?.[part], cs);
  if (typeof value !== "string") return key;
  return value.replace(/\{\{(\w+)\}\}/g, (_m, k) => (vars[k] === undefined ? `{{${k}}}` : String(vars[k])));
};

const date = new Date(Date.UTC(2026, 11, 20));

test("format helpers keep English defaults and follow the requested locale", () => {
  assert.equal(formatDate(date), "Dec 20, 2026");
  assert.equal(formatShort(date), "Dec 20");
  assert.equal(formatMonthYear(date), "December 2026");
  assert.notEqual(formatDate(date, "cs-CZ"), "Dec 20, 2026");
  assert.match(formatDate(date, "cs-CZ"), /2026/);
  assert.notEqual(formatShort(date, "cs-CZ"), "Dec 20");
  assert.match(formatMonthYear(date, "cs-CZ"), /2026/);
  assert.equal(formatDate(null), "-");
  assert.equal(formatShort(null), "-");
});

test("relativeDays keeps English fallback and translates Czech plurals", () => {
  assert.equal(relativeDays(null), "-");
  assert.equal(relativeDays(new Date(Date.now() - 1000)), "today");
  assert.equal(relativeDays(new Date(Date.now() - 1000), csT), "dnes");
  const inFew = new Date(Date.now() + 2 * DAY + 12 * 3_600_000);
  const agoFew = new Date(Date.now() - 3 * DAY - 12 * 3_600_000);
  assert.equal(relativeDays(inFew), "in 3 d");
  assert.equal(relativeDays(inFew, csT), "za 3 dny");
  assert.equal(relativeDays(agoFew), "3 d ago");
  assert.equal(relativeDays(agoFew, csT), "před 3 dny");
});

test("metrics number formatting follows the locale", () => {
  assert.equal(formatNumber(123456), "123,456");
  assert.notEqual(formatNumber(123456, "cs-CZ"), "123,456");
  assert.equal(formatMetricVal(4567, "rate"), "4.57k/s");
  assert.match(formatMetricVal(4567, "rate", "cs-CZ"), /4,57k\/s/);
  assert.equal(seriesLabel({}, "řada"), "řada");
});

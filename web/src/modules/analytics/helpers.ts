// Pure helpers for the live Analytics screen. No runtime imports except the
// pure translator bridge so node --experimental-strip-types can exercise them
// directly in web/tests.

import { tr, type Translate } from "../../lib/translate.ts";

export const ANALYTICS_RANGES = ["24h", "7d", "30d", "90d"] as const;
export type AnalyticsRange = (typeof ANALYTICS_RANGES)[number];
export const DEFAULT_ANALYTICS_RANGE: AnalyticsRange = "30d";

export function parseAnalyticsRange(value: string | null | undefined): AnalyticsRange {
  return value && (ANALYTICS_RANGES as readonly string[]).includes(value) ? (value as AnalyticsRange) : DEFAULT_ANALYTICS_RANGE;
}

export const DEFAULT_FUNNEL_STEPS = "$pageview, product_viewed, add_to_cart, purchase";

export function parseFunnelSteps(input: string): string[] {
  return input
    .split(",")
    .map((step) => step.trim())
    .filter(Boolean);
}

export function normalizeFunnelSteps(steps: string[]): string[] {
  return steps.map((step) => step.trim()).filter(Boolean);
}

export function formatCount(value: number, locale = "en-US"): string {
  if (typeof value !== "number" || !Number.isFinite(value)) return "-";
  return value.toLocaleString(locale, { maximumFractionDigits: 0 });
}

/** Formats an already scaled 0..100 percentage from the analytics API. */
export function formatRatePercent(value: number): string {
  if (typeof value !== "number" || !Number.isFinite(value)) return "-";
  const rounded = Math.round(value * 10) / 10;
  return Number.isInteger(rounded) ? `${rounded}%` : `${rounded.toFixed(1)}%`;
}

export function formatDurationSeconds(seconds: number): string {
  if (typeof seconds !== "number" || !Number.isFinite(seconds)) return "-";
  const total = Math.max(0, Math.round(seconds));
  if (total < 60) return `${total}s`;
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) return [m > 0 ? `${m}m` : "", s > 0 ? `${s}s` : ""].filter(Boolean).reduce((out, part) => (out ? `${out} ${part}` : part), `${h}h`);
  return s > 0 ? `${m}m ${s}s` : `${m}m`;
}

export function formatMilliseconds(ms: number): string {
  if (typeof ms !== "number" || !Number.isFinite(ms)) return "-";
  if (ms >= 1000) return `${(ms / 1000).toFixed(1)} s`;
  return `${Math.round(ms)} ms`;
}

export function formatCls(value: number): string {
  if (typeof value !== "number" || !Number.isFinite(value)) return "-";
  return value.toFixed(2);
}

export type VitalKey = "lcpMs" | "cls" | "inpMs" | "ttfbMs";
export type VitalTone = "up" | "warn" | "down" | "off";

const VITAL_LIMITS: Record<VitalKey, { good: number; poor: number }> = {
  lcpMs: { good: 2500, poor: 4000 },
  cls: { good: 0.1, poor: 0.25 },
  inpMs: { good: 200, poor: 500 },
  ttfbMs: { good: 800, poor: 1800 },
};

function vitalLabel(key: VitalKey, t?: Translate): string {
  switch (key) {
    case "lcpMs":
      return tr(t, "analytics.vitalLcp", "LCP");
    case "cls":
      return tr(t, "analytics.vitalCls", "CLS");
    case "inpMs":
      return tr(t, "analytics.vitalInp", "INP");
    case "ttfbMs":
      return tr(t, "analytics.vitalTtfb", "TTFB");
  }
}

function vitalGoodLabel(key: VitalKey, t?: Translate): string {
  switch (key) {
    case "lcpMs":
      return tr(t, "analytics.vitalGoodLcp", "Good, under 2.5 s");
    case "cls":
      return tr(t, "analytics.vitalGoodCls", "Good, under 0.1");
    case "inpMs":
      return tr(t, "analytics.vitalGoodInp", "Good, under 200 ms");
    case "ttfbMs":
      return tr(t, "analytics.vitalGoodTtfb", "Good, under 800 ms");
  }
}

export function vitalTone(key: VitalKey, value: number): VitalTone {
  if (typeof value !== "number" || !Number.isFinite(value) || value < 0) return "off";
  const limit = VITAL_LIMITS[key];
  if (value <= limit.good) return "up";
  if (value <= limit.poor) return "warn";
  return "down";
}

export type WebVitalsLike = {
  lcpMs: number;
  cls: number;
  inpMs: number;
  ttfbMs: number;
  samples: number;
};

export type VitalRow = {
  key: VitalKey;
  label: string;
  value: string;
  tone: VitalTone;
  note: string;
};

const VITALS: { key: VitalKey; format: (v: number) => string }[] = [
  { key: "lcpMs", format: formatMilliseconds },
  { key: "cls", format: formatCls },
  { key: "inpMs", format: formatMilliseconds },
  { key: "ttfbMs", format: formatMilliseconds },
];

export function vitalsRows(vitals: WebVitalsLike, t?: Translate): VitalRow[] {
  const hasSamples = typeof vitals.samples === "number" && Number.isFinite(vitals.samples) && vitals.samples > 0;
  return VITALS.map(({ key, format }) => {
    const raw = vitals[key];
    const tone = hasSamples ? vitalTone(key, raw) : "off";
    const value = hasSamples && Number.isFinite(raw) ? format(raw) : "-";
    const note = !hasSamples
      ? tr(t, "analytics.vitalNoSamples", "No samples")
      : tone === "up"
        ? vitalGoodLabel(key, t)
        : tone === "warn"
          ? tr(t, "analytics.vitalNeedsImprovement", "Needs improvement")
          : tone === "down"
            ? tr(t, "analytics.vitalPoor", "Poor")
            : "-";
    return { key, label: vitalLabel(key, t), value, tone, note };
  });
}

export type FunnelStepLike = {
  event: string;
  count: number;
  conversionRate?: number;
};

export type FunnelStepMetric = {
  event: string;
  count: number;
  reportedRate: number;
  share: number;
  stepRate: number;
  dropoff: number;
  dropoffRate: number;
};

export function funnelMetrics(steps: FunnelStepLike[]): FunnelStepMetric[] {
  const first = steps[0]?.count ?? 0;
  return steps.map((step, i) => {
    const prev = i === 0 ? step.count : (steps[i - 1]?.count ?? 0);
    const count = Number.isFinite(step.count) ? step.count : 0;
    const share = first > 0 ? (count / first) * 100 : 0;
    const stepRate = i === 0 ? (count > 0 ? 100 : 0) : prev > 0 ? (count / prev) * 100 : 0;
    const dropoff = i === 0 ? 0 : Math.max(0, prev - count);
    const dropoffRate = i === 0 || prev <= 0 ? 0 : (dropoff / prev) * 100;
    return {
      event: step.event,
      count,
      reportedRate: typeof step.conversionRate === "number" && Number.isFinite(step.conversionRate) ? step.conversionRate : 0,
      share,
      stepRate,
      dropoff,
      dropoffRate,
    };
  });
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

function shortDate(year: number, month: number, day: number, locale: string): string {
  if (locale === "en" || locale === "en-US") return `${MONTHS[month - 1]} ${day}`;
  return new Intl.DateTimeFormat(locale, { month: "short", day: "numeric", timeZone: "UTC" }).format(new Date(Date.UTC(year, month - 1, day)));
}

export function formatDateShort(iso: string, locale = "en"): string {
  if (typeof iso !== "string") return "-";
  const m = iso.match(/^(\d{4})-(\d{2})-(\d{2})/);
  if (m) {
    const year = Number(m[1]);
    const month = Number(m[2]);
    const day = Number(m[3]);
    if (month >= 1 && month <= 12 && day >= 1 && day <= 31) return shortDate(year, month, day, locale);
  }
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return shortDate(d.getFullYear(), d.getMonth() + 1, d.getDate(), locale);
}

export type RetentionCohortLike = {
  date: string;
  size: number;
  values: number[];
};

export type RetentionLike = {
  periods: number;
  cohorts: RetentionCohortLike[];
};

export type RetentionRow = {
  date: string;
  dateLabel: string;
  size: number;
  rates: number[];
};

function clampPct(value: number): number {
  if (!Number.isFinite(value)) return 0;
  return Math.min(100, Math.max(0, value));
}

/** Cohort values arrive as counts; tolerate already-percent values when a value exceeds size. */
export function cohortRates(cohort: RetentionCohortLike): number[] {
  const size = typeof cohort.size === "number" && Number.isFinite(cohort.size) ? cohort.size : 0;
  const values = Array.isArray(cohort.values) ? cohort.values : [];
  const looksPercent = values.some((v) => Number.isFinite(v) && v > 1 && v > size);
  return values.map((value) => {
    if (!Number.isFinite(value)) return 0;
    if (looksPercent) return clampPct(value);
    if (size <= 0) return 0;
    return clampPct((value / size) * 100);
  });
}

export function retentionPeriods(retention: RetentionLike): number {
  const fromSchema = Number.isFinite(retention.periods) ? Math.max(0, Math.floor(retention.periods)) : 0;
  const fromData = Math.max(0, ...(retention.cohorts ?? []).map((c) => (Array.isArray(c.values) ? c.values.length : 0)));
  return Math.max(fromSchema, fromData);
}

export function retentionRows(retention: RetentionLike, locale = "en"): RetentionRow[] {
  const periods = retentionPeriods(retention);
  return (retention.cohorts ?? []).map((cohort) => {
    const rates = cohortRates(cohort);
    const padded = Array.from({ length: periods }, (_, i) => rates[i] ?? 0);
    return {
      date: cohort.date,
      dateLabel: formatDateShort(cohort.date, locale),
      size: Number.isFinite(cohort.size) ? cohort.size : 0,
      rates: padded,
    };
  });
}

export function formatPropertyValue(value: unknown): string {
  if (value === null || value === undefined) return "-";
  if (typeof value === "string") return value.length > 140 ? `${value.slice(0, 139)}…` : value;
  if (typeof value === "number" || typeof value === "boolean") return String(value);
  try {
    const text = JSON.stringify(value);
    if (!text) return "-";
    return text.length > 140 ? `${text.slice(0, 139)}…` : text;
  } catch {
    return String(value);
  }
}

export function propertyEntries(properties: Record<string, unknown> | undefined | null): { key: string; value: string }[] {
  if (!properties || typeof properties !== "object") return [];
  return Object.keys(properties)
    .sort()
    .map((key) => ({ key, value: formatPropertyValue(properties[key]) }));
}

export function summarizeProperties(properties: Record<string, unknown> | undefined | null, max = 2): string {
  const entries = propertyEntries(properties);
  if (entries.length === 0) return "-";
  const shown = entries.slice(0, max).map((entry) => `${entry.key}=${entry.value}`);
  return entries.length > max ? `${shown.join(", ")} +${entries.length - max}` : shown.join(", ");
}

export type PersonLike = {
  id: string;
  distinctIds: string[];
  properties?: Record<string, unknown>;
  eventCount?: number;
  errorCount?: number;
  lastEvent?: string;
  lastSeenAt?: string;
};

export function personPrimaryId(person: PersonLike): string {
  return person.distinctIds?.[0] || person.id;
}

export function personLabel(person: PersonLike): string {
  const props = person.properties ?? {};
  for (const key of ["email", "name", "username"]) {
    const value = props[key];
    if (typeof value === "string" && value.trim()) return value.trim();
  }
  return personPrimaryId(person);
}

export function formatRelativeTime(iso: string | undefined, now = Date.now(), t?: Translate, locale = "en"): string {
  if (!iso) return "-";
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  const diff = Math.max(0, now - parsed);
  if (diff < 60_000) return tr(t, "analytics.justNow", "just now");
  if (diff < 3_600_000) return tr(t, "analytics.minutesAgo", "{{count}}m ago", { count: Math.floor(diff / 60_000) });
  if (diff < 86_400_000) return tr(t, "analytics.hoursAgo", "{{count}}h ago", { count: Math.floor(diff / 3_600_000) });
  if (diff < 7 * 86_400_000) return tr(t, "analytics.daysAgo", "{{count}}d ago", { count: Math.floor(diff / 86_400_000) });
  return formatDateShort(iso, locale);
}

export type TrendPointLike = { t: string; value: number };
export type TrendSeriesLike = { label: string; points: TrendPointLike[] };

export type TrendChartSeries = {
  id: string;
  name: string;
  values: number[];
  color?: string;
};

export type TrendChartData = {
  t0: number;
  step: number;
  series: TrendChartSeries[];
};

const TREND_COLORS = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];

/** Aligns labelled point series onto the uniform minute grid expected by SeriesChart. */
export function buildTrendChart(raw: TrendSeriesLike[], now = Date.now()): TrendChartData {
  const rows = Array.isArray(raw) ? raw : [];
  const allTimes: number[] = [];
  for (const series of rows) {
    for (const point of series.points ?? []) {
      const ms = Date.parse(point.t);
      if (!Number.isNaN(ms) && Number.isFinite(point.value)) allTimes.push(ms);
    }
  }
  if (allTimes.length === 0) return { t0: 0, step: 1, series: [] };

  const sorted = [...new Set(allTimes)].sort((a, b) => a - b);
  let stepMs = 60_000;
  if (sorted.length > 1) {
    let smallest = Infinity;
    for (let i = 1; i < sorted.length; i++) {
      const diff = sorted[i]! - sorted[i - 1]!;
      if (diff > 0 && diff < smallest) smallest = diff;
    }
    if (Number.isFinite(smallest) && smallest > 0) stepMs = smallest;
  }
  const step = Math.max(1, Math.round(stepMs / 60_000));
  const local = new Date(now);
  const midnight = new Date(local.getFullYear(), local.getMonth(), local.getDate()).getTime();
  const minuteOf = (ms: number) => (ms - midnight) / 60_000;

  const firstMinute = minuteOf(sorted[0]!);
  const lastMinute = minuteOf(sorted[sorted.length - 1]!);
  const slots = Math.max(1, Math.floor((lastMinute - firstMinute) / step) + 1);
  const t0 = Math.round(firstMinute);

  const series: TrendChartSeries[] = rows.map((entry, index) => {
    const values = Array.from({ length: slots }, () => Number.NaN);
    for (const point of entry.points ?? []) {
      const ms = Date.parse(point.t);
      if (Number.isNaN(ms) || !Number.isFinite(point.value)) continue;
      const idx = Math.round((minuteOf(ms) - t0) / step);
      if (idx >= 0 && idx < slots) values[idx] = point.value;
    }
    return {
      id: `${entry.label || "series"}-${index}`,
      name: entry.label || "Series",
      values,
      color: TREND_COLORS[index % TREND_COLORS.length]!,
    };
  });

  return { t0, step, series };
}

export function errorStatus(error: unknown): number | null {
  if (typeof error !== "object" || error === null) return null;
  const status = (error as { status?: unknown }).status;
  return typeof status === "number" ? status : null;
}

export function isTelemetryGateError(error: unknown): boolean {
  const status = errorStatus(error);
  return status === 403 || status === 503;
}

export function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback;
}

import type { Range } from "@/components/pennant/state";

export type Tab = "explore" | "cardinality" | "targets" | "alerts";
export type Rank = "moved" | "highest";

export const RANGE_SECONDS: Record<Range, number> = {
  "1h": 3600,
  "6h": 6 * 3600,
  "24h": 24 * 3600,
  "7d": 7 * 86400,
  "30d": 30 * 86400,
};

export const RANGE_STEP: Record<Range, number> = {
  "1h": 30,
  "6h": 120,
  "24h": 300,
  "7d": 1800,
  "30d": 7200,
};

export const COLORS = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)", "var(--text)"];
export const PROMQL_FUNCS = ["rate(", "irate(", "sum by (", "avg by (", "max(", "min(", "histogram_quantile(0.95, ", "increase("];

const numberFormats = new Map<string, { full: Intl.NumberFormat; compact: Intl.NumberFormat }>();

function formatsFor(locale: string) {
  let entry = numberFormats.get(locale);
  if (!entry) {
    entry = {
      full: new Intl.NumberFormat(locale, { maximumFractionDigits: 2 }),
      compact: new Intl.NumberFormat(locale, { maximumSignificantDigits: 3, useGrouping: false }),
    };
    numberFormats.set(locale, entry);
  }
  return entry;
}

export function formatNumber(value: number, locale = "en-US"): string {
  if (!Number.isFinite(value)) return "-";
  return formatsFor(locale).full.format(value);
}

export function formatMetricVal(v: number, unit?: string, locale = "en"): string {
  if (!Number.isFinite(v)) return "-";
  const compact = formatsFor(locale).compact;
  const number = (n: number) => n && Math.abs(n) < 0.001 ? Number(n.toPrecision(3)).toExponential() : compact.format(n || 0);
  if (unit === "percent" || unit === "%") return number(v) + "%";
  if (unit === "ms" || unit === "seconds" || unit === "s") {
    const ms = unit === "ms" ? v : v * 1000;
    if (Math.abs(ms) >= 1000) return number(ms / 1000) + " s";
    if (ms && Math.abs(ms) < 1) return number(ms * 1000) + " µs";
    return number(ms) + " ms";
  }
  if (unit === "bytes" || unit === "bytes/s") {
    const scale = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
    let i = 0;
    while (Math.abs(v) >= 1024 && i < scale.length - 1) { v /= 1024; i++; }
    return number(v) + " " + scale[i] + (unit === "bytes/s" ? "/s" : "");
  }
  const suffix = unit === "rate" ? "/s" : "";
  for (const [factor, symbol] of [[1e12, "T"], [1e9, "B"], [1e6, "M"], [1e3, "k"]] as const) {
    if (Math.abs(v) >= factor) return number(v / factor) + symbol + suffix;
  }
  return number(v) + suffix;
}

const questions = [
  ["daily.cpu", "crowsnest_host_cpu_percent", "node_cpu_usage_percent"],
  ["daily.memory", "crowsnest_host_memory_percent", "node_memory_used_percent"],
  ["daily.disk", "crowsnest_host_disk_percent", "node_filesystem_usage_percent"],
  ["daily.network", "crowsnest_host_net_bytes"],
  ["daily.response", "crowsnest_check_duration_seconds", "http_server_duration_ms"],
  ["nav.uptime", "crowsnest_uptime_up"],
] as const;

export function metricChoices(names: string[]) {
  return questions.flatMap(([label, ...variants]) => {
    const query = variants.find((name) => names.includes(name));
    return query ? [{ label, query }] : [];
  });
}

export function metricUnit(query: string, metadata?: string) {
  if (query === "crowsnest_host_net_bytes") return "bytes/s";
  if (/^(?:i?rate)\(/.test(query)) return query.includes("_bytes") ? "bytes/s" : "rate";
  if (metadata) return metadata;
  return query.match(/_(percent|ms|seconds|bytes)\b/)?.[1];
}

export function seriesLabel(m: Record<string, string>, fallback = "series"): string {
  const name = m.__name__ ?? "";
  const rest = Object.entries(m)
    .filter(([k]) => k !== "__name__")
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k}=${v}`);
  if (!rest.length) return name || fallback;
  return name ? `${name} {${rest.join(", ")}}` : rest.join(", ");
}

export function seriesId(m: Record<string, string>): string {
  return Object.entries(m)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k}=${v}`)
    .join(",");
}

export function avgFinite(vals: number[]): number {
  const good = vals.filter((v) => Number.isFinite(v));
  return good.length ? good.reduce((s, v) => s + v, 0) / good.length : NaN;
}

export type ProcessedRow = {
  id: string;
  name: string;
  sub: string;
  values: number[];
  now: number;
  was: number;
  peak: number;
  change: number;
  big: boolean;
  color?: string;
  prevAvg?: number;
};

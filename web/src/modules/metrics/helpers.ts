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

export const COLORS = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];
export const PROMQL_FUNCS = ["rate(", "irate(", "sum by (", "avg by (", "max(", "min(", "histogram_quantile(0.95, ", "increase("];
export const fmtNum = new Intl.NumberFormat("en", { maximumFractionDigits: 2 });

export function formatMetricVal(v: number, unit?: string): string {
  if (!Number.isFinite(v)) return "-";
  if (unit === "percent") return `${Math.round(v)}%`;
  if (unit === "ms") return v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`;
  if (unit === "seconds") return v < 1 ? `${Math.round(v * 1000)} ms` : `${v.toFixed(2)} s`;
  if (Math.abs(v) >= 1e9) return `${(v / 1e9).toFixed(2)}B`;
  if (Math.abs(v) >= 1e6) return `${(v / 1e6).toFixed(2)}M`;
  if (Math.abs(v) >= 1e3) return `${(v / 1e3).toFixed(1)}k`;
  return fmtNum.format(v);
}

export function seriesLabel(m: Record<string, string>): string {
  const name = m.__name__ ?? "";
  const rest = Object.entries(m)
    .filter(([k]) => k !== "__name__")
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k}=${v}`);
  if (!rest.length) return name || "series";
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

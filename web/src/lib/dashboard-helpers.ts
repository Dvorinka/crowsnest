// Pure helpers for the Dashboards UI. Deliberately no runtime imports so node
// --experimental-strip-types can exercise them directly in web/tests.

export type DashboardVariableLike = {
  name: string;
  type: string;
  label?: string;
  query?: string;
  options?: string[];
  default?: string;
  entity?: string;
};

export type PanelLayout = { x: number; y: number; w: number; h: number };

export const DASHBOARD_RANGES = ["1h", "6h", "24h", "7d", "30d"] as const;
export type DashboardRange = (typeof DASHBOARD_RANGES)[number];

export const RANGE_SECONDS: Record<DashboardRange, number> = {
  "1h": 3600,
  "6h": 6 * 3600,
  "24h": 24 * 3600,
  "7d": 7 * 86400,
  "30d": 30 * 86400,
};

/** Default variable values from definitions with optional URL overrides. */
export function defaultVariableValues(vars: DashboardVariableLike[], overrides: Record<string, string | undefined> = {}): Record<string, string> {
  const out: Record<string, string> = {};
  for (const v of vars) {
    const override = overrides[v.name];
    if (override !== undefined && override !== "") {
      out[v.name] = override;
      continue;
    }
    if (v.type === "custom" || v.type === "interval") {
      out[v.name] = v.default || v.options?.[0] || "";
    } else if (v.type === "entity") {
      out[v.name] = v.default || "";
    } else {
      out[v.name] = v.default || "";
    }
  }
  return out;
}

/** Built-in variables available inside panel PromQL. */
export function builtinVariables(stepSeconds: number, range: string): Record<string, string> {
  const step = Math.max(1, Math.round(stepSeconds));
  const rateStep = Math.max(60, step * 4);
  return {
    __interval: `${step}s`,
    __rate_interval: `${rateStep}s`,
    __range: range,
  };
}

/**
 * Replace $name and ${name} references in PromQL. Inside quoted strings values
 * are escaped for that quote; outside quotes only identifiers, numbers and
 * durations are allowed so values cannot change query structure.
 */
export function substitutePromQL(query: string, vars: Record<string, string>): string {
  let out = "";
  let quote = "";
  let escaped = false;
  const isNameStart = (c: string) => /[A-Za-z_]/.test(c);
  const isNameChar = (c: string) => /[A-Za-z0-9_]/.test(c);
  for (let i = 0; i < query.length; ) {
    const c = query[i]!;
    if (quote) {
      if (quote !== "`" && escaped) {
        escaped = false;
        out += c;
        i++;
        continue;
      }
      if (quote !== "`" && c === "\\") {
        escaped = true;
        out += c;
        i++;
        continue;
      }
      if (c === quote) {
        quote = "";
        out += c;
        i++;
        continue;
      }
    } else if (c === '"' || c === "'" || c === "`") {
      quote = c;
      out += c;
      i++;
      continue;
    }
    if (c === "$") {
      let j = i + 1;
      let braced = false;
      if (query[j] === "{") {
        braced = true;
        j++;
      }
      const start = j;
      if (j < query.length && isNameStart(query[j]!)) {
        j++;
        while (j < query.length && isNameChar(query[j]!)) j++;
      }
      if (j > start && (!braced || query[j] === "}")) {
        const name = query.slice(start, j);
        if (Object.prototype.hasOwnProperty.call(vars, name)) {
          const value = vars[name]!;
          if (value.length > 200 || /[\x00-\x1f\x7f]/.test(value)) throw new Error(`Variable ${name} has an invalid value.`);
          if (quote === "`") {
            if (value.includes("`") || /[\r\n]/.test(value)) throw new Error(`Variable ${name} cannot be placed inside a raw string.`);
            out += value;
          } else if (quote) {
            let esc = "";
            for (const r of value) {
              if (r === "\\") esc += "\\\\";
              else if (r === quote) esc += `\\${r}`;
              else if (r === "\n") esc += "\\n";
              else if (r === "\r") esc += "\\r";
              else if (r === "\t") esc += "\\t";
              else esc += r;
            }
            out += esc;
          } else {
            if (!/^([A-Za-z_:][A-Za-z0-9_:]*|-?[0-9]+(\.[0-9]+)?(ms|s|m|h|d|w|y)?)$/.test(value)) {
              throw new Error(`Variable ${name} value is not valid outside a quoted string.`);
            }
            out += value;
          }
          i = braced ? j + 1 : j;
          continue;
        }
      }
    }
    out += c;
    i++;
  }
  if (quote) throw new Error("Unterminated string literal in query.");
  return out;
}

/** Parse label_values(metric, label) or label_values(label). */
export function parseLabelValues(query: string): { match: string; label: string } | null {
  const trimmed = query.trim();
  const m = /^label_values\(\s*([^,()]+?)\s*(?:,\s*([A-Za-z_][A-Za-z0-9_]*)\s*)?\)$/.exec(trimmed);
  if (!m) return null;
  const first = m[1]!.trim();
  const second = (m[2] ?? "").trim();
  if (first.includes('"') || first.includes("`") || /[\r\n]/.test(first) || first.length > 300) return null;
  if (second) return { match: first, label: second };
  if (/^[A-Za-z_][A-Za-z0-9_]*$/.test(first)) return { match: "", label: first };
  return null;
}

export type PromSeries = { id: string; name: string; metric: Record<string, string>; points: [number, number][] };

/** Parse a Prometheus query_range payload into sorted series and numeric points. */
export function parsePromRange(payload: unknown): PromSeries[] {
  if (!payload || typeof payload !== "object") return [];
  const p = payload as { resultType?: unknown; result?: unknown };
  if (p.resultType !== "matrix" || !Array.isArray(p.result)) return [];
  const out: PromSeries[] = [];
  for (const raw of p.result) {
    if (!raw || typeof raw !== "object") continue;
    const row = raw as { metric?: unknown; values?: unknown };
    const metric: Record<string, string> = {};
    if (row.metric && typeof row.metric === "object") {
      for (const [k, v] of Object.entries(row.metric as Record<string, unknown>)) metric[k] = String(v);
    }
    const points: [number, number][] = [];
    if (Array.isArray(row.values)) {
      for (const pair of row.values) {
        if (!Array.isArray(pair) || pair.length < 2) continue;
        const ts = Number(pair[0]);
        const val = Number(pair[1]);
        if (Number.isFinite(ts) && Number.isFinite(val)) points.push([ts, val]);
      }
    }
    points.sort((a, b) => a[0] - b[0]);
    let name = metric.__name__ ?? "";
    const labels = Object.entries(metric)
      .filter(([k]) => k !== "__name__")
      .sort(([a], [b]) => a.localeCompare(b))
      .map(([k, v]) => `${k}=${v}`);
    if (labels.length) name = name ? `${name}{${labels.join(", ")}}` : labels.join(", ");
    if (!name) name = `series ${out.length + 1}`;
    const id = Object.keys(metric).sort().map((k) => `${k}=${metric[k]}`).join("\u0000") || `s${out.length}`;
    out.push({ id, name, metric, points });
  }
  out.sort((a, b) => a.name.localeCompare(b.name));
  return out;
}

/** Align parsed points onto a fixed [start, end] grid with a step in seconds. */
export function alignSeries(series: PromSeries[], startSec: number, endSec: number, stepSec: number): { values: number[][]; t0Min: number; stepMin: number; gridLen: number } {
  const step = Math.max(1, stepSec);
  const gridLen = Math.max(2, Math.floor((endSec - startSec) / step) + 1);
  const values = series.map((s) => {
    const out = Array<number>(gridLen).fill(Number.NaN);
    for (const [ts, val] of s.points) {
      const idx = Math.round((ts - startSec) / step);
      if (idx >= 0 && idx < gridLen && Number.isFinite(val)) out[idx] = val;
    }
    return out;
  });
  return { values, t0Min: startSec / 60, stepMin: step / 60, gridLen };
}

/** Format a value according to a dashboard unit string. */
export function formatUnit(unit: string | undefined, locale = "en-US"): (v: number) => string {
  const u = (unit ?? "").trim();
  const plain = (v: number) => {
    if (!Number.isFinite(v)) return "-";
    if (Math.abs(v) >= 1000) return v.toLocaleString(locale, { maximumFractionDigits: 1 });
    if (Math.abs(v) >= 100) return String(Math.round(v));
    return String(Math.round(v * 100) / 100);
  };
  const bytes = (v: number) => {
    if (!Number.isFinite(v)) return "-";
    const sign = v < 0 ? "-" : "";
    let n = Math.abs(v);
    const units = ["B", "KiB", "MiB", "GiB", "TiB"];
    let i = 0;
    while (n >= 1024 && i < units.length - 1) {
      n /= 1024;
      i++;
    }
    return `${sign}${n >= 10 || i === 0 ? Math.round(n) : n.toFixed(1)} ${units[i]}`;
  };
  if (/^(percentunit)$/i.test(u)) return (v) => (Number.isFinite(v) ? `${Math.round(v * 100)}%` : "-");
  if (/^(%|percent|pct)$/i.test(u)) return (v) => (Number.isFinite(v) ? `${Math.round(v)}%` : "-");
  if (/^(bytes|byte|b|bytes_iec|decbytes)$/i.test(u)) return bytes;
  if (/^(s|seconds|second)$/i.test(u)) {
    return (v) => {
      if (!Number.isFinite(v)) return "-";
      if (Math.abs(v) >= 60) return `${(v / 60).toFixed(1)} min`;
      if (Math.abs(v) < 1) return `${Math.round(v * 1000)} ms`;
      return `${Math.round(v * 100) / 100} s`;
    };
  }
  if (/^ms$/i.test(u)) return (v) => (Number.isFinite(v) ? `${plain(v)} ms` : "-");
  return plain;
}

/** Approximate decimal string for text rendering in stat/gauge panels. */
export function latestValue(values: number[][]): number {
  for (const series of values) {
    for (let i = series.length - 1; i >= 0; i--) {
      if (Number.isFinite(series[i]!)) return series[i]!;
    }
  }
  return Number.NaN;
}

export function sumLatest(values: number[][]): number {
  const vals = values.map((s) => latestValue([s])).filter((v) => Number.isFinite(v));
  return vals.reduce((a, b) => a + b, 0);
}

/** Free text/content for text and note panels. */
export function panelNoteContent(options: unknown): { text: string; original?: string } {
  if (!options || typeof options !== "object") return { text: "" };
  const o = options as Record<string, unknown>;
  const text = typeof o.text === "string" ? o.text : "";
  let original: string | undefined;
  if (o.original !== undefined) {
    try {
      original = JSON.stringify(o.original, null, 2);
    } catch {
      original = String(o.original);
    }
  }
  return { text, original };
}

/** Panel options thresholds normalised to [value, color]. */
export function panelThresholds(options: unknown): [number, string][] {
  if (!options || typeof options !== "object") return [];
  const raw = (options as Record<string, unknown>).thresholds;
  if (!Array.isArray(raw)) return [];
  const out: [number, string][] = [];
  for (const item of raw) {
    if (!item || typeof item !== "object") continue;
    const o = item as Record<string, unknown>;
    const value = Number(o.value);
    const color = typeof o.color === "string" ? o.color : "";
    if (Number.isFinite(value) && color) out.push([value, color]);
  }
  return out.sort((a, b) => a[0] - b[0]);
}

/** Clamp a panel layout onto the 12-column grid. */
export function clampPanelLayout(p: PanelLayout): PanelLayout {
  const w = Math.min(12, Math.max(1, Math.round(p.w)));
  const h = Math.min(48, Math.max(1, Math.round(p.h)));
  const x = Math.min(12 - w, Math.max(0, Math.round(p.x)));
  const y = Math.max(0, Math.min(10000, Math.round(p.y)));
  return { x, y, w, h };
}

/** Keyboard move or resize one panel, clamped to the grid. */
export function movePanel(p: PanelLayout, dx: number, dy: number): PanelLayout {
  return clampPanelLayout({ ...p, x: p.x + dx, y: p.y + dy });
}

export function resizePanel(p: PanelLayout, dw: number, dh: number): PanelLayout {
  const x = Math.min(11, Math.max(0, Math.round(p.x)));
  const maxW = 12 - x;
  const w = Math.min(maxW, Math.max(1, Math.round(p.w + dw)));
  const h = Math.min(48, Math.max(1, Math.round(p.h + dh)));
  return clampPanelLayout({ ...p, x, w, h });
}

/** Next free row for a new panel. */
export function nextPanelLayout(panels: PanelLayout[]): PanelLayout {
  const bottom = panels.reduce((max, p) => Math.max(max, p.y + p.h), 0);
  return { x: 0, y: bottom, w: 6, h: 7 };
}

/** Build a compact URL token for unauthenticated TV links. */
export function tvSharePath(token: string): string {
  return `/tv/${encodeURIComponent(token)}`;
}

/** Format seconds as a Prometheus-ready duration. */
export function promDuration(seconds: number): string {
  return `${Math.max(1, Math.round(seconds))}s`;
}

/** Build annotation markers (deploys and incidents) inside a time window. */
export function annotationMarkers(
  changes: { kind: string; title?: string; version?: string; occurredAt?: string }[],
  incidents: { title: string; state: string; startedAt: string }[],
  startSec: number,
  endSec: number,
): { ts: number; label: string; kind: string }[] {
  const out: { ts: number; label: string; kind: string }[] = [];
  for (const c of changes) {
    if (c.kind !== "deploy" && c.kind !== "config" && c.kind !== "change") continue;
    const ts = Math.floor(Date.parse(c.occurredAt ?? "") / 1000);
    if (!Number.isFinite(ts) || ts < startSec || ts > endSec) continue;
    out.push({ ts, label: c.version ? `deploy ${c.version}` : (c.title ?? c.kind), kind: c.kind });
  }
  for (const inc of incidents) {
    if (inc.state !== "open") continue;
    const ts = Math.floor(Date.parse(inc.startedAt) / 1000);
    if (!Number.isFinite(ts) || ts < startSec || ts > endSec) continue;
    out.push({ ts, label: `incident ${inc.title}`, kind: "incident" });
  }
  out.sort((a, b) => a.ts - b.ts);
  return out.slice(0, 80);
}

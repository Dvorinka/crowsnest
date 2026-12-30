// Pure helpers for the Sightline layered timeline chart. No React or DOM access.

import { tr, type Translate } from "./translate.ts";

export const SIGHTLINE_LAYERS = ["changes", "edge", "hosts", "metrics", "errors", "traces", "logs", "product"] as const;
export type SightlineLayer = (typeof SIGHTLINE_LAYERS)[number];

export const SIGHTLINE_LAYER_LABELS: Record<SightlineLayer, string> = {
  changes: "Changes",
  edge: "Edge",
  hosts: "Hosts",
  metrics: "Metrics",
  errors: "Errors",
  traces: "Traces",
  logs: "Logs",
  product: "Product",
};

const SIGHTLINE_LAYER_KEYS: Record<SightlineLayer, string> = {
  changes: "incidents.layerChanges",
  edge: "incidents.layerEdge",
  hosts: "incidents.layerHosts",
  metrics: "incidents.layerMetrics",
  errors: "incidents.layerErrors",
  traces: "incidents.layerTraces",
  logs: "incidents.layerLogs",
  product: "incidents.layerProduct",
};

export type RawTimelinePoint = { t: string; value: number };
export type RawTimelineSeries = { layer: string; label: string; points: RawTimelinePoint[] };
export type RawTimeline = { start: string; end: string; onset: string; series: RawTimelineSeries[] };

export type TimelinePoint = { t: string; ms: number; value: number };
export type LayerPoint = TimelinePoint & { seriesLabel: string };
export type TimelineSeries = { layer: SightlineLayer; label: string; points: TimelinePoint[]; low: number; high: number };
export type TimelineLayerGroup = { layer: SightlineLayer; label: string; series: TimelineSeries[]; points: LayerPoint[] };
export type TimelineDomain = { startMs: number; endMs: number; onsetMs: number; spanMs: number; onsetPct: number };
export type BuiltTimeline = { domain: TimelineDomain; groups: TimelineLayerGroup[]; pointCount: number };

function finiteMs(iso: string): number | null {
  const ms = Date.parse(iso);
  return Number.isFinite(ms) ? ms : null;
}

export function isSightlineLayer(value: string): value is SightlineLayer {
  return (SIGHTLINE_LAYERS as readonly string[]).includes(value);
}

export function layerLabel(layer: string, t?: Translate): string {
  if (!isSightlineLayer(layer)) return layer;
  return tr(t, SIGHTLINE_LAYER_KEYS[layer], SIGHTLINE_LAYER_LABELS[layer]);
}

/** Padded display range for one series; a flat series still gets a usable band. */
export function seriesRange(values: number[]): { low: number; high: number } {
  let low = Infinity;
  let high = -Infinity;
  for (const value of values) {
    if (!Number.isFinite(value)) continue;
    if (value < low) low = value;
    if (value > high) high = value;
  }
  if (!Number.isFinite(low) || !Number.isFinite(high)) return { low: 0, high: 1 };
  if (low === high) {
    const pad = Math.max(Math.abs(low) * 0.1, 1);
    return { low: low - pad, high: high + pad };
  }
  const pad = (high - low) * 0.1;
  return { low: low - pad, high: high + pad };
}

/** Vertical position in percent: 0 is the top of the track (series high), 100 the bottom. */
export function valueYPercent(value: number, low: number, high: number): number {
  if (!Number.isFinite(value) || !(high > low)) return 50;
  const ratio = (high - value) / (high - low);
  return Math.min(100, Math.max(0, ratio * 100));
}

/** Group timeline series by canonical layer order and derive the shared time domain. */
export function buildTimeline(raw: RawTimeline, t?: Translate): BuiltTimeline {
  const byLayer = new Map<SightlineLayer, TimelineSeries[]>();
  let minMs = Infinity;
  let maxMs = -Infinity;
  let pointCount = 0;

  for (const rawSeries of raw.series) {
    if (!isSightlineLayer(rawSeries.layer)) continue;
    const points: TimelinePoint[] = [];
    for (const point of rawSeries.points) {
      const ms = finiteMs(point.t);
      if (ms === null || !Number.isFinite(point.value)) continue;
      points.push({ t: point.t, ms, value: point.value });
      if (ms < minMs) minMs = ms;
      if (ms > maxMs) maxMs = ms;
    }
    if (points.length === 0) continue;
    points.sort((a, b) => a.ms - b.ms);
    const range = seriesRange(points.map((point) => point.value));
    const series: TimelineSeries = {
      layer: rawSeries.layer,
      label: rawSeries.label || layerLabel(rawSeries.layer, t),
      points,
      low: range.low,
      high: range.high,
    };
    const list = byLayer.get(rawSeries.layer) ?? [];
    list.push(series);
    byLayer.set(rawSeries.layer, list);
    pointCount += points.length;
  }

  const startParsed = finiteMs(raw.start);
  const endParsed = finiteMs(raw.end);
  const onsetParsed = finiteMs(raw.onset);
  const startMs = startParsed ?? (Number.isFinite(minMs) ? minMs : 0);
  let endMs = endParsed ?? (Number.isFinite(maxMs) ? maxMs : startMs + 1);
  if (endMs <= startMs) endMs = startMs + 1;
  const onsetMs = Math.min(endMs, Math.max(startMs, onsetParsed ?? startMs));
  const spanMs = endMs - startMs;
  const domain: TimelineDomain = { startMs, endMs, onsetMs, spanMs, onsetPct: ((onsetMs - startMs) / spanMs) * 100 };

  const groups: TimelineLayerGroup[] = [];
  for (const layer of SIGHTLINE_LAYERS) {
    const series = byLayer.get(layer);
    if (!series || series.length === 0) continue;
    const points: LayerPoint[] = series
      .flatMap((s) => s.points.map((point) => ({ ...point, seriesLabel: s.label })))
      .sort((a, b) => a.ms - b.ms || a.seriesLabel.localeCompare(b.seriesLabel));
    groups.push({ layer, label: layerLabel(layer, t), series, points });
  }
  return { domain, groups, pointCount };
}

/** Horizontal position in percent on the shared clock, clamped to the domain. */
export function timePercent(ms: number, domain: TimelineDomain): number {
  if (!Number.isFinite(ms) || !(domain.spanMs > 0)) return 0;
  return Math.min(100, Math.max(0, ((ms - domain.startMs) / domain.spanMs) * 100));
}

/** Closest point to a timestamp within one layer; ties keep the earlier point. */
export function nearestLayerPoint(points: LayerPoint[], ms: number): LayerPoint | null {
  if (points.length === 0) return null;
  let best = points[0]!;
  let bestDistance = Math.abs(best.ms - ms);
  for (const point of points) {
    const distance = Math.abs(point.ms - ms);
    if (distance < bestDistance) {
      best = point;
      bestDistance = distance;
    }
  }
  return best;
}

/** Evenly spaced timestamps including both ends. */
export function timelineTicks(startMs: number, endMs: number, count = 5): number[] {
  const n = Math.max(2, Math.floor(count));
  if (!(endMs > startMs)) return [startMs];
  return Array.from({ length: n }, (_, i) => Math.round(startMs + ((endMs - startMs) * i) / (n - 1)));
}

export function formatTimelineTime(ms: number, withDate = false, locale?: string): string {
  if (!Number.isFinite(ms)) return "-";
  const date = new Date(ms);
  const time = date.toLocaleTimeString(locale ?? "en-GB", { hour: "2-digit", minute: "2-digit", hour12: false });
  if (!withDate) return time;
  return `${date.toLocaleDateString(locale ?? "en-US", { month: "short", day: "numeric" })} ${time}`;
}

export function timelineSpansDays(startMs: number, endMs: number): boolean {
  const start = new Date(startMs);
  const end = new Date(endMs);
  return start.getFullYear() !== end.getFullYear() || start.getMonth() !== end.getMonth() || start.getDate() !== end.getDate();
}

export function formatTimelineValue(value: number): string {
  if (!Number.isFinite(value)) return "-";
  if (value === 0) return "0";
  const abs = Math.abs(value);
  if (abs >= 100) return String(Math.round(value));
  if (abs >= 1) return value.toFixed(2).replace(/\.?0+$/, "");
  return value.toFixed(3).replace(/\.?0+$/, "");
}

/** Colour band for a baseline z-score; +/-3 is the robust baseline threshold. */
export function zScoreTone(zScore: number): "ok" | "warn" | "bad" {
  const abs = Math.abs(zScore);
  if (!Number.isFinite(abs)) return "ok";
  if (abs >= 3) return "bad";
  if (abs >= 2) return "warn";
  return "ok";
}

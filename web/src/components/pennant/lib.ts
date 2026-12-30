// Deterministic sample data helpers. Same seed, same picture.

export function rng(seed: number) {
  let a = seed >>> 0;
  return () => {
    a = (a + 0x6d2b79f5) >>> 0;
    let t = a;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

/** A smooth noisy series around `base`. */
export function walk(n: number, seed: number, base: number, spread: number, smooth = 0.75) {
  const r = rng(seed);
  const out: number[] = [];
  let v = 0;
  for (let i = 0; i < n; i++) {
    v = v * smooth + (r() - 0.5) * (1 - smooth) * 2;
    out.push(base + v * spread + Math.sin(i / 9 + seed) * spread * 0.25);
  }
  return out;
}

/** Add a bump between [from, to) that eases in and decays. */
export function bump(values: number[], from: number, to: number, height: number) {
  return values.map((v, i) => {
    if (i < from) return v;
    if (i >= to) return v + height * Math.max(0, 1 - (i - to) / 6) * 0.25;
    const k = Math.min(1, (i - from + 1) / 3);
    return v + height * k;
  });
}

export function extent(values: number[], pad = 0.08): [number, number] {
  let lo = Infinity;
  let hi = -Infinity;
  for (const v of values) {
    if (!Number.isFinite(v)) continue;
    if (v < lo) lo = v;
    if (v > hi) hi = v;
  }
  if (!Number.isFinite(lo) || !Number.isFinite(hi)) return [0, 1];
  const p = (hi - lo || 1) * pad;
  return [lo - p, hi + p];
}

/** Snap a positive maximum up to a clean multiple divisible into 4 equal grid intervals. */
export function niceCeil(v: number): number {
  if (!Number.isFinite(v) || v <= 0) return 1;
  const exp = Math.floor(Math.log10(v));
  const base = 10 ** exp;
  const f = v / base;
  const step = [1, 2, 4, 5, 6, 8, 10].find((n) => n >= f) ?? 10;
  return step * base;
}

/** Polyline through the values; NaN (no data) breaks the line. */
export function linePath(values: number[], w: number, h: number, lo: number, hi: number, x0 = 0) {
  const n = values.length;
  const sx = n > 1 ? w / (n - 1) : 0;
  let d = "";
  let pen = false;
  values.forEach((v, i) => {
    if (Number.isNaN(v)) {
      pen = false;
      return;
    }
    d += `${pen ? "L" : "M"}${(x0 + i * sx).toFixed(1)} ${(h - ((v - lo) / (hi - lo)) * h).toFixed(1)}`;
    pen = true;
  });
  return d;
}

export function areaPath(values: number[], w: number, h: number, lo: number, hi: number) {
  return `${linePath(values, w, h, lo, hi)}L${w} ${h}L0 ${h}Z`;
}

/** Band between two series (normal range). */
export function bandPath(lower: number[], upper: number[], w: number, h: number, lo: number, hi: number) {
  const n = lower.length;
  const sx = w / (n - 1);
  const y = (v: number) => (h - ((v - lo) / (hi - lo)) * h).toFixed(1);
  const top = upper.map((v, i) => `${i ? "L" : "M"}${(i * sx).toFixed(1)} ${y(v)}`).join("");
  const bot = lower
    .map((v, i) => [i, v] as const)
    .reverse()
    .map(([i, v]) => `L${(i * sx).toFixed(1)} ${y(v)}`)
    .join("");
  return `${top}${bot}Z`;
}

export const pct = (v: number, d = 1) => `${v.toFixed(d)}%`;
export const fmt = (v: number) => v.toLocaleString("en-US", { maximumFractionDigits: 0 });

/** Minutes since 00:00 to "HH:MM". */
export function hm(min: number) {
  const m = ((Math.round(min) % 1440) + 1440) % 1440;
  return `${String(Math.floor(m / 60)).padStart(2, "0")}:${String(m % 60).padStart(2, "0")}`;
}

export const clamp = (v: number, lo: number, hi: number) => Math.min(hi, Math.max(lo, v));

/** Keyboard scrubbing on a time chart: the next index for an arrow, Home or End key, null for any other key.
 *  With no current index, ArrowLeft and End start at the newest point, ArrowRight and Home at the oldest. */
export function scrubIndex(key: string, cur: number | null, n: number): number | null {
  if (n <= 0) return null;
  switch (key) {
    case "ArrowLeft":
      return clamp((cur ?? n) - 1, 0, n - 1);
    case "ArrowRight":
      return clamp((cur ?? -1) + 1, 0, n - 1);
    case "Home":
      return 0;
    case "End":
      return n - 1;
    default:
      return null;
  }
}

// Chart times are minutes since local midnight today; negative minutes are earlier days.
let chartLocale = "en-US";
const dayFormats = new Map<string, Intl.DateTimeFormat>();
/** Charts use the active UI language for month names and dates. */
export function setChartLocale(locale: string) {
  chartLocale = locale;
}
const midnight = () => {
  const d = new Date();
  d.setHours(0, 0, 0, 0);
  return d.getTime();
};
export function dayLabel(min: number) {
  const d = new Date(midnight() + Math.floor(min / 1440) * 86400000);
  let fmt = dayFormats.get(chartLocale);
  if (!fmt) {
    fmt = new Intl.DateTimeFormat(chartLocale, { month: "short", day: "numeric", timeZone: "UTC" });
    dayFormats.set(chartLocale, fmt);
  }
  // Midnight local shifted as UTC mantissa: format the local calendar date.
  return fmt.format(new Date(Date.UTC(d.getFullYear(), d.getMonth(), d.getDate())));
}
/** A timestamp as minutes since local midnight today. */
export const minutesOf = (t: number | string | Date) => (new Date(t).getTime() - midnight()) / 60000;
/** Round tick times from `from` to `to` (minutes) that leave at least `gap` px between labels across `px`. */
const NICE = [1, 2, 5, 10, 15, 30, 60, 120, 240, 360, 720, 1440, 2880, 10080];
export function timeTicks(from: number, to: number, px: number, gap = 72) {
  const every = NICE.find((m) => (m / (to - from || 1)) * px >= gap) ?? 10080;
  const ticks: number[] = [];
  for (let m = Math.ceil(from / every) * every; m <= to; m += every) ticks.push(m);
  const label = (m: number) => (every >= 1440 || (every >= 360 && m % 1440 === 0) ? dayLabel(m) : hm(m));
  return { ticks, label };
}

/** Time for tooltips: "14:02" today, "Dec 17 14:02" on other days. */
export const stamp = (min: number) => (Math.floor(min / 1440) === 0 ? hm(min) : `${dayLabel(min)} ${hm(min)}`);

/** Subsequence match: every query character in order. Higher is better, -1 is no match. */
export function fuzzy(q: string, s: string) {
  if (!q) return 0;
  const a = q.toLowerCase();
  const b = s.toLowerCase();
  const at = b.indexOf(a);
  if (at >= 0) return 100 - at;
  let j = 0;
  let gaps = 0;
  for (let i = 0; i < b.length && j < a.length; i++) {
    if (b[i] === a[j]) j++;
    else if (j > 0) gaps++;
  }
  return j === a.length ? 50 - gaps : -1;
}

/** Sequential scale for heatmaps: one hue (data blue), dark to bright. t in [0, 1]. */
const SEQ: [number, number, number][] = [
  [22, 29, 26],
  [24, 50, 92],
  [46, 98, 196],
  [128, 172, 255],
];
export function seq(t: number) {
  const x = clamp(t, 0, 1) * (SEQ.length - 1);
  const i = Math.min(SEQ.length - 2, Math.floor(x));
  const f = x - i;
  const [a, b] = [SEQ[i]!, SEQ[i + 1]!];
  return `rgb(${a.map((v, k) => Math.round(v + (b[k]! - v) * f)).join(" ")})`; // design-ok(raw-colour): Heatmap interpolates RGB channels from theme tokens.
}

/** Which marker labels fit, and on which side of their line. The newest (rightmost) is placed first;
 *  a label goes right of its line if it fits, else left, and is skipped if it would cover another marker. */
export function placeLabels(items: { x: number; label: string }[], right: number, left = 0, charW = 6.2) {
  const taken: [number, number][] = [];
  const out = new Map<string, "start" | "end">();
  for (const it of [...items].sort((a, b) => b.x - a.x)) {
    const w = it.label.length * charW;
    const sides: ["start" | "end", number, number][] = [
      ["start", it.x + 6, it.x + 8 + w],
      ["end", it.x - 8 - w, it.x - 6],
    ];
    for (const [side, a, b] of sides) {
      if (a < left || b > right) continue;
      if (items.some((o) => o !== it && o.x > a - 6 && o.x < b + 6)) continue;
      if (taken.some(([p, q]) => a < q + 10 && b > p - 10)) continue;
      taken.push([a, b]);
      out.set(it.label, side);
      break;
    }
  }
  return out;
}

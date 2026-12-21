// Sample data for the preview (fictional company: Kestrel Supply).
import { bump, walk } from "@/components/pennant/lib";
import type { Range } from "@/components/pennant/state";
import type { Status } from "@/components/pennant/kit";

// Overview window: 08:46 to 14:46 at 2-minute resolution.
export const T0 = 8 * 60 + 46;
export const STEP = 2;
export const N = 181;
export const idx = (min: number) => Math.round((min - T0) / STEP);
export const DEPLOY = idx(13 * 60 + 58);
export const INCIDENT = idx(14 * 60 + 2);

export type Lane = {
  key: string;
  name: string;
  metric: string;
  values: number[];
  base: number;
  spread: number;
  onset: number;
  sev: Status;
  unit: (v: number) => string;
  figure: string;
  delta: string;
  lowerIsWorse?: boolean;
};

export const ms = (v: number) => (v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);

type LaneDef = Omit<Lane, "values" | "onset"> & { seed: number; at: number; rise: number; smooth?: number };

const defs: LaneDef[] = [
  { key: "edge", name: "Edge", metric: "Checkout check, response time", seed: 11, base: 320, spread: 70, at: 14 * 60 + 4, rise: 1450, sev: "warn", unit: ms, figure: "41 of 42 up", delta: "checkout slow from 3 regions" },
  { key: "hosts", name: "Hosts", metric: "db-1, IO wait", seed: 23, base: 4.2, spread: 2.2, at: 14 * 60 + 1, rise: 33, sev: "down", unit: (v) => `${v.toFixed(1)}%`, figure: "38% IO wait", delta: "db-1, normal is 2 to 6%" },
  { key: "services", name: "Services", metric: "api, p95 latency", seed: 37, base: 182, spread: 40, at: 14 * 60 + 3, rise: 1700, sev: "down", unit: ms, figure: "1.9 s p95", delta: "api, 10x the usual" },
  { key: "errors", name: "Errors", metric: "Events per minute", seed: 41, base: 12, spread: 6, at: 14 * 60 + 4, rise: 200, sev: "down", unit: (v) => `${Math.round(v)}/min`, figure: "214/min", delta: "3 new issues" },
  { key: "product", name: "Product", metric: "Checkout conversion", seed: 53, base: 3.1, spread: 0.4, at: 14 * 60 + 6, rise: -1.9, sev: "warn", unit: (v) => `${v.toFixed(2)}%`, figure: "1.2% converting", delta: "down from 3.1%", lowerIsWorse: true },
];

/** Now, in minutes since midnight. */
export const NOW = 14 * 60 + 46;
export const STEPS: Record<Range, number> = { "1h": 1, "6h": 2, "24h": 8, "7d": 56, "30d": 240 };

/** The same story at any range: a window ending now, the incident at its right edge. */
export function lanesFor(range: Range) {
  const step = STEPS[range];
  const n = range === "1h" ? 61 : 181;
  const t0 = NOW - (n - 1) * step;
  const ramp = Math.max(1, Math.round(6 / step));
  const built: Lane[] = defs.map(({ seed, at, rise, smooth, ...d }) => {
    const onset = Math.min(n - 1, Math.ceil((at - t0) / step));
    // coarse ranges average more minutes per point, so the noise shrinks
    const values = walk(n, seed + step, d.base, d.spread * (step > 8 ? 0.6 : 1), smooth).map((v, i) => (i < onset ? v : v + rise * Math.min(1, (i - onset + 1) / ramp)));
    return { ...d, values, onset };
  });
  return { lanes: built, t0, step, n };
}

export const lanes: Lane[] = lanesFor("6h").lanes;

/** Deploys and other changes, newest first. Minutes since today's midnight (negative is earlier days). */
export type Change = { min: number; kind: "deploy" | "flag" | "dns" | "domain" | "config"; label: string; note: string; who?: string; bad?: boolean; /** Entity it touched. */ ref?: string };
export const changes: Change[] = [
  { min: 13 * 60 + 58, kind: "deploy", label: "api 2.14.0", note: "6 pods, includes migration 0141", who: "Tomas Krejci", bad: true, ref: "service:api" },
  { min: 13 * 60 + 40, kind: "flag", label: "checkout-v2 to 50%", note: "Feature flag", who: "Jana Horakova" },
  { min: 10 * 60 + 20, kind: "deploy", label: "web 5.3.1", note: "storefront, 4 pods", who: "Jana Horakova", ref: "service:storefront" },
  { min: -1440 + 16 * 60 + 5, kind: "config", label: "Alert: checkout p95 over 1 s", note: "Threshold lowered from 2 s", who: "Ana Novak" },
  { min: -2 * 1440 + 9 * 60 + 30, kind: "deploy", label: "payments 1.8.2", note: "payments, 3 pods", who: "Petr Svoboda", ref: "service:payments" },
  { min: -3 * 1440 + 11 * 60 + 12, kind: "dns", label: "MX for kestrelsupply.com", note: "Changed, then confirmed by mail check", ref: "domain:kestrelsupply.com" },
  { min: -9 * 1440 + 18 * 60, kind: "domain", label: "kestrel.co auto-renew turned off", note: "At Namecheap", ref: "domain:kestrel.co" },
];

export type Service = { name: string; kind: string; status: Status; req: number[]; p95: string; err: string; deploy: string; ago: string; hot?: boolean };

export const services: Service[] = [
  { name: "api", kind: "Go, 6 pods", status: "down", req: bump(walk(48, 3, 60, 8), 40, 48, -22), p95: "1.92 s", err: "4.8%", deploy: "2.14.0", ago: "48 min ago", hot: true },
  { name: "storefront", kind: "Next.js, 4 pods", status: "warn", req: bump(walk(48, 5, 70, 9), 41, 48, -18), p95: "840 ms", err: "1.1%", deploy: "5.3.1", ago: "4 h ago" },
  { name: "payments", kind: "Go, 3 pods", status: "warn", req: bump(walk(48, 7, 30, 4), 41, 48, -12), p95: "610 ms", err: "0.6%", deploy: "1.8.2", ago: "2 d ago" },
  { name: "search", kind: "Rust, 2 pods", status: "up", req: walk(48, 9, 44, 6), p95: "48 ms", err: "0.0%", deploy: "0.22.0", ago: "6 d ago" },
  { name: "worker", kind: "Go, queue consumer", status: "up", req: walk(48, 13, 20, 5), p95: "1.1 s", err: "0.1%", deploy: "2.14.0", ago: "48 min ago" },
  { name: "auth", kind: "Go, 2 pods", status: "up", req: walk(48, 17, 26, 3), p95: "64 ms", err: "0.0%", deploy: "1.2.9", ago: "12 d ago" },
];

export const people = {
  ana: "Ana Novak",
  petr: "Petr Svoboda",
  jana: "Jana Horakova",
  tomas: "Tomas Krejci",
};

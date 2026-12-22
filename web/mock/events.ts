// Mock of the custom events API (internal/store/events.go): same shapes, same rules, generated data.
// Two apps send events: an AI coding assistant (the T3 Code shape: provider, model, tokens) and a shop.

type Props = Record<string, unknown>;
type Ev = { id: number; name: string; ts: number; source: "posthog" | "segment" | "http"; distinctId: string; app: string; props: Props };

const HOUR = 3_600_000;
const SAMPLE = 20_000;
const SENSITIVE = /(e-?mail|phone|password|passwd|secret|token$|api[_-]?key|authorization|cookie|session[_-]?id|ssn|card[_-]?(number|num|no)|credit[_-]?card|^card$|iban|address|^\$?ip$|_ip$|first_?name|last_?name|full_?name)/i;

function rng(seed: number) {
  let s = seed >>> 0;
  return () => {
    s = (s + 0x6d2b79f5) >>> 0;
    let t = s;
    t = Math.imul(t ^ (t >>> 15), t | 1);
    t ^= t + Math.imul(t ^ (t >>> 7), t | 61);
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

const r = rng(42);
const pick = <T,>(items: [T, number][]) => {
  const total = items.reduce((a, [, w]) => a + w, 0);
  let x = r() * total;
  for (const [v, w] of items) if ((x -= w) <= 0) return v;
  return items[0]![0];
};
const around = (base: number, spread: number) => Math.max(1, Math.round(base * (1 + (r() + r() + r() - 1.5) * spread)));

const MODELS: Record<string, [string, number][]> = {
  anthropic: [["claude-opus-5-5", 5], ["claude-sonnet-5-5", 4], ["claude-haiku-5-5", 1]],
  openai: [["gpt-5.4", 4], ["gpt-5.4-mini", 2]],
  google: [["gemini-3-pro", 3]],
};

const events: Ev[] = [];
let nextId = 1;

function seed() {
  const now = Date.now();
  const from = now - 7 * 24 * HOUR;
  const out: Omit<Ev, "id">[] = [];
  for (let t = from; t < now; t += 4 * 60_000) {
    const hour = new Date(t).getHours();
    const busy = hour >= 8 && hour <= 19 ? 1 : 0.3;
    const turns = Math.floor(r() * 3 * busy + 0.4);
    for (let i = 0; i < turns; i++) {
      const provider = pick<string>([["anthropic", 6], ["openai", 3], ["google", 1]]);
      const model = pick(MODELS[provider]!);
      const heavy = model.includes("opus") || model === "gpt-5.4" || model === "gemini-3-pro";
      const outcome = pick<string>([["completed", 90], ["interrupted", 6], ["failed", provider === "openai" && hour === 14 ? 30 : 4]]);
      out.push({
        name: "turn completed",
        ts: t + Math.floor(r() * 4 * 60_000),
        source: "posthog",
        distinctId: `install_${Math.floor(r() * 140)}`,
        app: "Coding assistant",
        props: {
          provider,
          model,
          reasoningEffort: pick<string>([["medium", 5], ["high", 3], ["low", 2]]),
          permissionMode: pick<string>([["default", 6], ["auto", 3], ["plan", 1]]),
          outcome,
          inputTokens: around(heavy ? 14_000 : 6_000, 0.9),
          outputTokens: around(heavy ? 900 : 420, 1),
          durationMs: around(heavy ? 21_000 : 7_500, 0.8),
          releaseChannel: pick<string>([["stable", 8], ["nightly", 2]]),
          platform: pick<string>([["darwin", 6], ["linux", 3], ["win32", 1]]),
          appVersion: pick<string>([["0.0.24", 7], ["0.0.23", 3]]),
        },
      });
    }
    if (r() < 0.55 * busy) {
      out.push({
        name: "page viewed",
        ts: t + Math.floor(r() * 4 * 60_000),
        source: "segment",
        distinctId: `anon_${Math.floor(r() * 900)}`,
        app: "Shop",
        props: { path: pick<string>([["/", 5], ["/pricing", 3], ["/docs", 3], ["/checkout", 1]]), referrer: pick<string>([["", 5], ["google", 3], ["news.ycombinator.com", 1]]), country: pick<string>([["CZ", 3], ["DE", 3], ["US", 4]]) },
      });
    }
    if (r() < 0.06 * busy) {
      const plan = pick<string>([["team", 3], ["pro", 5], ["enterprise", 1]]);
      out.push({
        name: "checkout completed",
        ts: t + Math.floor(r() * 4 * 60_000),
        source: "segment",
        distinctId: `cus_${Math.floor(r() * 300)}`,
        app: "Shop",
        props: { plan, amount: plan === "pro" ? 19 : plan === "team" ? 49 : 499, currency: "EUR", email: `buyer${Math.floor(r() * 300)}@example.com`, coupon: r() < 0.2 ? "LAUNCH" : null },
      });
    }
  }
  out.sort((a, b) => a.ts - b.ts);
  for (const e of out) events.push({ ...e, id: nextId++ });
}
seed();

const typeOf = (v: unknown) => (v === null ? "null" : Array.isArray(v) ? "array" : typeof v === "object" ? "object" : typeof v === "number" ? "number" : typeof v === "boolean" ? "boolean" : "string");
const text = (v: unknown) => (v === null || v === undefined ? null : typeof v === "object" ? JSON.stringify(v) : String(v));
const at = (props: Props, path: string) => path.split(".").reduce<unknown>((o, k) => (o && typeof o === "object" ? (o as Props)[k] : undefined), props);

export function listEvents(q: URLSearchParams, roles: Map<string, string> = new Map()) {
  const name = q.get("name") ?? "";
  const before = Number(q.get("before") ?? 0);
  const limit = Math.min(200, Math.max(1, Number(q.get("limit") ?? 50)));
  const out = [];
  for (let i = events.length - 1; i >= 0 && out.length < limit; i--) {
    const e = events[i]!;
    if ((name && e.name !== name) || (before && e.id >= before)) continue;
    const properties = Object.fromEntries(Object.entries(e.props).map(([k, v]) => [k, v !== null && (SENSITIVE.test(k) || roles.get(k) === "personal") ? "(hidden)" : v]));
    out.push({ id: String(e.id), name: e.name, time: new Date(e.ts).toISOString(), source: e.source, distinctId: e.distinctId, app: e.app, properties });
  }
  return { events: out };
}

export function eventSchema(q: URLSearchParams, roles: Map<string, string> = new Map()) {
  const hours = Math.min(720, Math.max(1, Number(q.get("hours") ?? 24)));
  const since = Date.now() - hours * HOUR;
  const recent = events.filter((e) => e.ts >= since);
  const names = new Map<string, { name: string; count: number; lastSeen: number; apps: Set<string> }>();
  for (const e of recent) {
    const n = names.get(e.name) ?? { name: e.name, count: 0, lastSeen: 0, apps: new Set<string>() };
    n.count++;
    n.lastSeen = Math.max(n.lastSeen, e.ts);
    if (e.app) n.apps.add(e.app);
    names.set(e.name, n);
  }
  const sample = recent.slice(-SAMPLE);
  const fields = new Map<string, { key: string; type: string; seen: number; distinct: Set<string>; events: Set<string>; examples: Set<string | null>; min: number | null; max: number | null }>();
  for (const e of sample) {
    for (const [k, v] of Object.entries(e.props)) {
      const type = typeOf(v);
      const id = `${k}\u0000${type}`;
      const f = fields.get(id) ?? { key: k, type, seen: 0, distinct: new Set<string>(), events: new Set<string>(), examples: new Set<string | null>(), min: null, max: null };
      f.seen++;
      f.distinct.add(JSON.stringify(v));
      f.events.add(e.name);
      f.examples.add(text(v)?.slice(0, 80) ?? null);
      if (typeof v === "number") {
        f.min = f.min === null ? v : Math.min(f.min, v);
        f.max = f.max === null ? v : Math.max(f.max, v);
      }
      fields.set(id, f);
    }
  }
  return {
    since: new Date(since).toISOString(),
    sampled: sample.length,
    sampleLimit: SAMPLE,
    events: [...names.values()].sort((a, b) => b.count - a.count).map((n) => ({ name: n.name, count: n.count, lastSeen: new Date(n.lastSeen).toISOString(), apps: [...n.apps].sort() })),
    fields: [...fields.values()]
      .sort((a, b) => b.seen - a.seen || a.key.localeCompare(b.key))
      .map((f) => {
        const role = roles.get(f.key) ?? "default";
        const sensitive = SENSITIVE.test(f.key) || role === "personal";
        return { key: f.key, type: f.type, seen: f.seen, distinct: f.distinct.size, events: [...f.events].sort(), examples: sensitive ? [] : [...f.examples].sort().slice(0, 5), min: f.min, max: f.max, sensitive, role };
      }),
  };
}

type Where = { field: string; op: "eq" | "neq"; value: string };
type Measure = "count" | "unique" | "sum" | "avg" | "min" | "max" | "p50" | "p95" | "p99";
const NICE = [60, 300, 900, 1800, 3600, 10800, 21600, 43200, 86400];

function aggregate(m: Measure, rows: Ev[], field: string): number | null {
  if (m === "count") return rows.length;
  if (m === "unique") return new Set(rows.map((e) => e.distinctId)).size;
  const xs = rows.map((e) => at(e.props, field)).filter((v): v is number => typeof v === "number");
  if (!xs.length) return null;
  if (m === "sum") return xs.reduce((a, b) => a + b, 0);
  if (m === "avg") return xs.reduce((a, b) => a + b, 0) / xs.length;
  if (m === "min") return Math.min(...xs);
  if (m === "max") return Math.max(...xs);
  const p = m === "p50" ? 0.5 : m === "p95" ? 0.95 : 0.99;
  const s = [...xs].sort((a, b) => a - b);
  // percentile_cont: linear interpolation between the closest ranks.
  const k = (s.length - 1) * p;
  const lo = Math.floor(k);
  return s[lo]! + (s[Math.min(lo + 1, s.length - 1)]! - s[lo]!) * (k - lo);
}

export function queryEvents(input: Record<string, unknown>): { status: number; body: unknown } {
  const measure = String(input.measure ?? "") as Measure;
  const field = String(input.field ?? "");
  const groupBy = String(input.groupBy ?? "");
  const where = (Array.isArray(input.where) ? input.where : []) as Where[];
  const bad = (code: string, message: string) => ({ status: 400, body: { error: { code, message, request_id: "mock" } } });
  if (!input.event) return bad("invalid_event", "Name the event to measure.");
  if (!["count", "unique", "sum", "avg", "min", "max", "p50", "p95", "p99"].includes(measure)) return bad("invalid_measure", "Use count, unique, sum, avg, min, max, p50, p95 or p99.");
  if (measure !== "count" && measure !== "unique" && !field) return bad("invalid_field", "This measure needs a numeric property.");
  const to = input.to ? Date.parse(String(input.to)) : Date.now();
  const from = input.from ? Date.parse(String(input.from)) : to - 24 * HOUR;
  const span = (to - from) / 1000;
  const step = Number(input.stepSeconds) || (NICE.find((s) => span / s <= 120) ?? 86400);
  const n = Math.ceil(span / step);
  const rows = events.filter(
    (e) => e.name === input.event && e.ts >= from && e.ts < to && where.every((w) => (text(at(e.props, w.field)) === w.value) === (w.op === "eq")),
  );
  const groups = new Map<string, Ev[]>();
  for (const e of rows) {
    const g = groupBy ? (text(at(e.props, groupBy)) ?? "(none)") : "all";
    const list = groups.get(g);
    if (list) list.push(e);
    else groups.set(g, [e]);
  }
  const series = [...groups.entries()].map(([key, list]) => {
    const buckets: Ev[][] = Array.from({ length: n }, () => []);
    for (const e of list) buckets[Math.min(n - 1, Math.floor((e.ts - from) / 1000 / step))]!.push(e);
    return { key, values: buckets.map((b) => (b.length ? aggregate(measure, b, field) : null)), value: aggregate(measure, list, field) };
  });
  series.sort((a, b) => (b.value ?? -Infinity) - (a.value ?? -Infinity) || a.key.localeCompare(b.key));
  const top = series.slice(0, 8);
  const rest = series.slice(8);
  let truncated = false;
  if (rest.length && (measure === "count" || measure === "sum")) {
    const values = Array.from({ length: n }, (_, i) => rest.reduce<number | null>((acc, s) => (s.values[i] === null ? acc : (acc ?? 0) + s.values[i]!), null));
    top.push({ key: "Other", values, value: rest.reduce((a, s) => a + (s.value ?? 0), 0) });
  } else if (rest.length) truncated = true;
  return { status: 200, body: { from: new Date(from).toISOString(), to: new Date(to).toISOString(), stepSeconds: step, measure, truncated, series: top } };
}

export function ingestEvents(input: Record<string, unknown>) {
  const list = (Array.isArray(input.events) ? input.events : [input]) as Props[];
  let accepted = 0;
  let dropped = 0;
  for (const e of list) {
    if (typeof e.name !== "string" || !e.name.trim()) {
      dropped++;
      continue;
    }
    events.push({ id: nextId++, name: e.name.trim(), ts: e.time ? Math.min(Date.parse(String(e.time)), Date.now()) : Date.now(), source: "http", distinctId: String(e.distinctId ?? ""), app: "", props: (e.properties as Props) ?? {} });
    accepted++;
  }
  return { accepted, duplicates: 0, dropped, reason: dropped ? "an event has no name" : "" };
}

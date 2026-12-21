import { IconArrowUpRight, IconCopy, IconPinned, IconPinnedFilled, IconSearch, IconX } from "@tabler/icons-react";
import { SampleNote } from "@/components/pennant/sample";
import { useMemo, useState } from "react";
import { NOW, STEPS, changes, ms } from "@/sample/data";
import { byId, entities, hostRows } from "@/sample/entities";
import { walk } from "@/components/pennant/lib";
import { useApp, type Range } from "@/components/pennant/state";
import { SeriesChart, type Series } from "@/components/pennant/SeriesChart";
import { Card, Seg, Spark } from "@/components/pennant/kit";
import { SortTh, useSort } from "@/components/pennant/sort";

// Sample metrics explorer. Each preset is a PromQL query and the series it returns; every series
// is rebuilt for the global time range so the chart follows the range control.

type Def = { id: string; name: string; sub: string; before: number; after: number; spread: number; inspect?: string; offSince?: number };
type Rank = "moved" | "highest";
type Preset = { key: string; label: string; title: string; query: string; unit: (v: number) => string; rank: Rank; defs: () => Def[] };

const ONSET = 14 * 60 + 1;
const pct = (v: number) => `${Math.round(v)}%`;
const avg = (a: number[]) => {
  const r = a.filter((v) => !Number.isNaN(v));
  return r.length ? r.reduce((s, v) => s + v, 0) / r.length : NaN;
};
// build-2 and its runner went quiet on Friday evening
const OFF_SINCE = -1440 + 19 * 60;

const routes: [string, number, number][] = [
  ["POST /v1/quote", 210, 2380],
  ["POST /v1/orders", 260, 1940],
  ["POST /checkout/confirm", 340, 2120],
  ["GET /v1/orders/:id", 90, 840],
  ["GET /checkout", 180, 610],
  ["GET /v1/cart", 70, 92],
  ["POST /v1/cart/items", 84, 110],
  ["GET /v1/products", 48, 50],
  ["GET /v1/products/:slug", 41, 43],
  ["GET /v1/search", 36, 37],
  ["GET /v1/stock", 29, 31],
  ["GET /v1/shipping/rates", 120, 128],
  ["POST /v1/auth/token", 64, 66],
  ["GET /v1/account", 58, 60],
  ["GET /v1/payments/methods", 102, 106],
  ["POST /v1/payments/intent", 220, 236],
  ["POST /v1/returns", 150, 154],
  ["GET /v1/returns/:id", 60, 61],
  ["GET /health", 3, 3],
  ["GET /v1/categories", 33, 34],
  ["GET /v1/reviews", 72, 74],
  ["POST /v1/newsletter", 95, 96],
  ["GET /v1/invoices/:id", 130, 160],
  ["POST /v1/webhooks/stripe", 44, 45],
];

const presets: Preset[] = [
  {
    key: "cpu",
    label: "CPU by container",
    title: "CPU, % of one core",
    query: 'sum by (host, container) (rate(container_cpu_usage_seconds_total{env="prod"}[5m])) * 100',
    unit: pct,
    rank: "moved",
    defs: () =>
      entities
        .filter((e) => e.kind === "container")
        .map((e) => {
          const host = e.parent!.slice(5);
          const before = avg(e.series.slice(0, 60));
          return { id: e.id, name: `${host}/${e.name}`, sub: e.sub.split(" on ")[0]!, before, after: avg(e.series.slice(-6)), spread: Math.max(1, before * 0.08), inspect: e.id, offSince: e.status === "off" ? OFF_SINCE : undefined };
        }),
  },
  {
    key: "latency",
    label: "Latency by route",
    title: "p95 latency",
    query: 'histogram_quantile(0.95, sum by (le, route) (rate(http_server_duration_ms_bucket{service="api"}[5m])))',
    unit: ms,
    rank: "moved",
    defs: () => routes.map(([name, before, after]) => ({ id: `route:${name}`, name, sub: "api", before, after, spread: Math.max(2, before * 0.1) })),
  },
  {
    key: "mem",
    label: "Memory by host",
    title: "Memory used",
    query: "100 * (1 - node_memory_MemAvailable_bytes / node_memory_MemTotal_bytes)",
    unit: pct,
    rank: "highest",
    defs: () => hostRows.map((h) => ({ id: h.id, name: h.name, sub: h.role, before: h.status === "off" ? 20 : h.mem, after: h.status === "off" ? 20 : h.mem, spread: 1.6, inspect: h.id, offSince: h.status === "off" ? OFF_SINCE : undefined })),
  },
];

const COLORS = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];

type Row = Def & { values: number[]; now: number; was: number; peak: number; change: number; big: boolean; color?: string };

function build(p: Preset, range: Range, rank: Rank) {
  const step = STEPS[range];
  const n = range === "1h" ? 61 : 181;
  const t0 = NOW - (n - 1) * step;
  const onset = Math.ceil((ONSET - t0) / step);
  const ramp = Math.max(1, Math.round(6 / step));
  const rows: Row[] = p.defs().map((d, i) => {
    const values = walk(n, 1000 + i * 13 + step, d.before, d.spread * (step > 8 ? 0.6 : 1)).map((v, k) => {
      const t = t0 + k * step;
      if (d.offSince !== undefined && t >= d.offSince) return NaN;
      return Math.max(0, k < onset ? v : v + (d.after - d.before) * Math.min(1, (k - onset + 1) / ramp));
    });
    const real = values.filter((v) => !Number.isNaN(v));
    const now = values[n - 1]!;
    const was = onset > 0 ? avg(values.slice(0, onset)) : d.before;
    return { ...d, values, now, was, peak: real.length ? Math.max(...real) : NaN, change: Number.isNaN(now) || !was ? 0 : (now - was) / was, big: false };
  });
  // a change counts when it is a quarter or more AND large next to the biggest series (1% to 2% is noise)
  const top = Math.max(...rows.map((r) => (Number.isNaN(r.peak) ? 0 : r.peak)));
  const delta = (r: Row) => (Number.isNaN(r.now) ? 0 : Math.abs(r.now - r.was));
  for (const r of rows) r.big = Math.abs(r.change) >= 0.25 && delta(r) >= top * 0.05;
  // colour follows the series, decided over the full result so searching never repaints a line
  const key = (r: Row) => (rank === "moved" ? delta(r) : Number.isNaN(r.now) ? -1 : r.now);
  // "moved most" colours only real movers, so a quiet result shows fewer than four colours
  [...rows]
    .filter((r) => rank === "highest" || r.big)
    .sort((a, b) => key(b) - key(a))
    .slice(0, 4)
    .forEach((r, i) => (r.color = COLORS[i]));
  return { rows, t0, step };
}

export function MetricsPage() {
  const { range, toast, inspect } = useApp();
  const [pk, setPk] = useState("cpu");
  const p = presets.find((x) => x.key === pk)!;
  const [rankBy, setRankBy] = useState<Record<string, Rank>>({});
  const rank = rankBy[pk] ?? p.rank;
  const [q, setQ] = useState("");
  const [focus, setFocus] = useState<string | null>(null);
  const [pinned, setPinned] = useState<Set<string>>(new Set());
  const [all, setAll] = useState(false);

  const { rows, t0, step } = useMemo(() => build(p, range, rank), [p, range, rank]);
  const shown = useMemo(() => {
    const s = q.trim().toLowerCase();
    return s ? rows.filter((r) => r.name.toLowerCase().includes(s) || r.sub.toLowerCase().includes(s)) : rows;
  }, [rows, q]);
  const { sorted, sort, toggle } = useSort(shown, { key: "lead", dir: -1 }, (r, k) =>
    k === "lead" ? (r.color ? 10 - COLORS.indexOf(r.color) : 0) + (rank === "moved" ? (r.big ? 1 : 0) + Math.abs(r.change) / 100 : (r.now || 0) / 1e5) : k === "name" ? r.name : k === "now" ? r.now : k === "was" ? r.was : k === "peak" ? r.peak : r.change,
  );
  const visible = all ? sorted : sorted.slice(0, 10);

  const series: Series[] = shown.map((r) => ({ id: r.id, name: r.name, values: r.values, color: r.color ?? (pinned.has(r.id) ? "var(--text)" : undefined) }));
  const togglePin = (id: string) =>
    setPinned((s) => {
      const n = new Set(s);
      if (n.has(id)) n.delete(id);
      else n.add(id);
      return n;
    });

  // the answer, in one sentence
  const lead = [...rows].sort((a, b) => (Number.isNaN(b.now) ? 0 : Math.abs(b.now - b.was)) - (Number.isNaN(a.now) ? 0 : Math.abs(a.now - a.was)))[0]!;
  const moved = rows.filter((r) => r.big).length;
  const highest = [...rows].filter((r) => !Number.isNaN(r.now)).sort((a, b) => b.now - a.now)[0]!;
  const answer =
    moved > 0
      ? `${lead.name} moved most: ${p.unit(lead.was)} before 14:01, ${p.unit(lead.now)} now. ${moved === 1 ? "No other series" : `${moved} of ${rows.length} series`} changed by a quarter or more.`
      : `Nothing moved by more than a quarter since 14:01. ${highest.name} is highest at ${p.unit(highest.now)}.`;

  const marks = changes.filter((c) => c.kind === "deploy" || c.kind === "flag").map((c) => ({ min: c.min, label: c.label }));
  const hidden = shown.length - shown.filter((s) => s.color || pinned.has(s.id)).length;

  return (
    <div className="page">
      <SampleNote module="metrics" />
      <div className="ph">
        <div>
          <h1>Metrics</h1>
          <p>Pick a question, see every series it returns. Up to four lines get colour; the rest stay grey so they give shape without noise.</p>
        </div>
        <span className="grow" />
        <Seg label="Query" items={presets.map((x) => ({ value: x.key, label: x.label }))} value={pk} onChange={(v) => { setPk(v); setQ(""); setAll(false); setFocus(null); }} />
      </div>

      <Card pad={false}>
        <div className="mq">
          <span className="mq-lang">PromQL</span>
          <code className="mq-code">{p.query}</code>
          <button
            type="button"
            className="icon-btn"
            aria-label="Copy query"
            onClick={() => {
              navigator.clipboard?.writeText(p.query).catch(() => {});
              toast("Query copied");
            }}
          >
            <IconCopy size={15} />
          </button>
        </div>
        <div className="card-h" style={{ paddingTop: 16 }}>
          <div style={{ minWidth: 0 }}>
            <h2>{p.title}</h2>
            <p className="dim" style={{ margin: "4px 0 0", fontSize: 13.5, maxWidth: "80ch" }}>{answer}</p>
          </div>
          <span className="grow" />
          <Seg
            size="sm"
            label="Colour the four that"
            items={[
              { value: "moved", label: "Moved most" },
              { value: "highest", label: "Are highest" },
            ]}
            value={rank}
            onChange={(v) => setRankBy((s) => ({ ...s, [pk]: v }))}
          />
        </div>
        <div style={{ padding: "4px 16px 12px" }}>
          <SeriesChart
            series={series}
            t0={t0}
            step={step}
            unit={p.unit}
            h={280}
            focus={focus}
            onFocus={setFocus}
            onPick={(id) => togglePin(id)}
            marks={marks}
            shadeFrom={14 * 60 + 2}
          />
          <p className="sub" style={{ margin: "6px 0 0" }}>
            {shown.length} series. {hidden > 0 ? `${hidden} in grey. ` : ""}Hover a line to bring it forward, click to pin it. The shaded part is incident 142.
          </p>
        </div>

        <div className="mq-tools">
          <label className="input" style={{ width: 280, maxWidth: "100%" }}>
            <IconSearch size={15} />
            <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={`Filter ${rows.length} series`} aria-label="Filter series" />
            {q && (
              <button type="button" className="icon-btn" style={{ width: 22, height: 22 }} aria-label="Clear filter" onClick={() => setQ("")}>
                <IconX size={13} />
              </button>
            )}
          </label>
          {pinned.size > 0 && (
            <span className="chip">
              {pinned.size} pinned
              <button type="button" aria-label="Unpin all" onClick={() => setPinned(new Set())}>
                <IconX size={12} />
              </button>
            </span>
          )}
        </div>
        <div className="tw">
          <table className="t mt">
            <thead>
              <tr>
                <SortTh k="name" sort={sort} toggle={toggle} first={1}>Series</SortTh>
                <th scope="col" className="hide-sm">Shape</th>
                <SortTh k="was" sort={sort} toggle={toggle} className="r hide-sm">Before 14:01</SortTh>
                <SortTh k="now" sort={sort} toggle={toggle} className="r">Now</SortTh>
                <SortTh k="change" sort={sort} toggle={toggle} className="r">Change</SortTh>
                <SortTh k="peak" sort={sort} toggle={toggle} className="r hide-sm">Peak</SortTh>
                <th scope="col" className="r hide-sm" style={{ width: 84 }}>
                  <span className="sr">Actions</span>
                </th>
              </tr>
            </thead>
            <tbody>
              {visible.map((r) => {
                const pin = pinned.has(r.id);
                const c = r.color ?? (pin ? "var(--text)" : undefined);
                return (
                  <tr key={r.id} className="click" data-focus={focus === r.id || undefined} onPointerEnter={() => setFocus(r.id)} onPointerLeave={() => setFocus(null)} onClick={() => togglePin(r.id)}>
                    <th scope="row">
                      <span className="cellx">
                        <span className="key" style={{ background: c ?? "var(--line-3)", width: 10, height: 10 }} />
                        <span style={{ minWidth: 0 }}>
                          <b className="mono" style={{ fontWeight: 550, display: "block", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{r.name}</b>
                          <span className="sub">{r.sub}</span>
                        </span>
                      </span>
                    </th>
                    <td className="hide-sm">
                      <Spark values={r.values} w={110} h={22} color={c ?? "var(--text-3)"} />
                    </td>
                    <td className="r hide-sm dim">{Number.isNaN(r.was) ? "-" : p.unit(r.was)}</td>
                    <td className="r" style={{ fontWeight: 550 }}>{Number.isNaN(r.now) ? <span className="muted">no data</span> : p.unit(r.now)}</td>
                    <td className="r">
                      <Change v={r.change} none={Number.isNaN(r.now)} big={r.big} />
                    </td>
                    <td className="r hide-sm dim">{Number.isNaN(r.peak) ? "-" : p.unit(r.peak)}</td>
                    <td className="r hide-sm" style={{ paddingTop: 4, paddingBottom: 4 }}>
                      {r.inspect && byId.has(r.inspect) && (
                        <button
                          type="button"
                          className="icon-btn"
                          aria-label={`Open ${r.name}`}
                          title="Open details"
                          onClick={(e) => {
                            e.stopPropagation();
                            inspect(r.inspect!);
                          }}
                        >
                          <IconArrowUpRight size={15} />
                        </button>
                      )}
                      <button
                        type="button"
                        className="icon-btn"
                        aria-pressed={pin}
                        aria-label={pin ? `Unpin ${r.name}` : `Pin ${r.name}`}
                        onClick={(e) => {
                          e.stopPropagation();
                          togglePin(r.id);
                        }}
                        style={pin ? { color: "var(--text)" } : undefined}
                      >
                        {pin ? <IconPinnedFilled size={15} /> : <IconPinned size={15} />}
                      </button>
                    </td>
                  </tr>
                );
              })}
              {visible.length === 0 && (
                <tr>
                  <td colSpan={7} className="muted" style={{ textAlign: "center", padding: 28 }}>
                    No series match "{q}". Clear the filter to see all {rows.length}.
                  </td>
                </tr>
              )}
            </tbody>
          </table>
        </div>
        {sorted.length > 10 && (
          <button type="button" className="more" onClick={() => setAll((v) => !v)}>
            {all ? "Show the first 10" : `Show all ${sorted.length}`}
          </button>
        )}
      </Card>
    </div>
  );
}

function Change({ v, none, big }: { v: number; none: boolean; big: boolean }) {
  if (none) return <span className="muted">-</span>;
  const p = Math.round(v * 100);
  if (Math.abs(p) < 5) return <span className="muted">flat</span>;
  return (
    <span className="delta" data-big={big || undefined}>
      {p >= 1000 ? `${(v + 1).toFixed(0)}x` : `${p > 0 ? "+" : ""}${p}%`}
    </span>
  );
}

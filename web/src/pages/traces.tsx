import { IconDatabase, IconTerminal2 } from "@tabler/icons-react";
import { SampleNote } from "@/components/pennant/sample";
import { Link } from "react-router";
import { useMemo, useState } from "react";
import { clamp, rng } from "@/components/pennant/lib";
import { Card, Pennant, Seg } from "@/components/pennant/kit";
import { useWidth } from "@/components/pennant/useWidth";

const svcColor: Record<string, string> = { storefront: "var(--d1)", api: "var(--d2)", payments: "var(--d3)", postgres: "var(--d4)" };

// Duration buckets: 8 per decade from 10 ms to 10 s, so 100 ms and 1 s fall on bucket edges.
const NB = 24;
const edge = (i: number) => 10 * 10 ** (i / 8);
const dur = (ms: number) => (ms >= 1000 ? `${Number.isInteger(ms / 1000) ? ms / 1000 : (ms / 1000).toFixed(2)} s` : `${Math.round(ms)} ms`);
const bucketOf = (ms: number) => clamp(Math.floor(Math.log10(ms / 10) * 8), 0, NB - 1);

type Trace = { id: string; name: string; ms: number; spans: number; err: boolean; t: string; slow: boolean };
const routes = ["POST /checkout", "POST /api/quote", "GET /api/orders", "GET /p/:slug", "GET /api/products", "POST /api/cart/items"];

function makeTraces(): Trace[] {
  const r = rng(91);
  const out: Trace[] = [];
  for (let i = 0; i < 1400; i++) {
    const name = routes[Math.floor(r() ** 1.6 * routes.length)]!;
    const touchesOrders = name === "POST /checkout" || name === "POST /api/quote" || name === "GET /api/orders";
    // two humps: the usual ~130 ms and, for routes that read orders since 14:02, ~2.4 s
    const slow = touchesOrders && r() < 0.62;
    const g = (r() + r() + r() - 1.5) * 1.3;
    const ms = slow ? 2400 * 1.6 ** g : 130 * 1.9 ** g;
    const sec = Math.floor(r() * 3600);
    const tm = 13 * 3600 + 46 * 60 + sec;
    out.push({
      id: Math.floor(r() * 2 ** 48).toString(16).padStart(12, "0"),
      name,
      ms: Math.max(8, ms),
      spans: name === "POST /checkout" ? 23 + Math.floor(r() * 3) : name === "POST /api/quote" ? 11 : 6 + Math.floor(r() * 4),
      err: slow && (name === "POST /checkout" ? r() < 0.45 : r() < 0.2),
      t: `${String(Math.floor(tm / 3600)).padStart(2, "0")}:${String(Math.floor((tm % 3600) / 60)).padStart(2, "0")}:${String(tm % 60).padStart(2, "0")}`,
      slow,
    });
  }
  return out.sort((a, b) => b.t.localeCompare(a.t));
}
const TRACES = makeTraces();

type Span = { d: number; name: string; svc: string; start: number; dur: number; err?: boolean; db?: string };
/** The spans of a trace, as fractions of its duration. Slow traces spend most of it in one query. */
function spansFor(t: Trace): Span[] {
  const T = t.ms;
  const db = t.slow ? 0.83 : 0.06;
  const f = (start: number, len: number) => ({ start: start * T, dur: Math.max(0.4, len * T) });
  if (t.name === "POST /checkout")
    return [
      { d: 0, name: "POST /checkout", svc: "storefront", ...f(0, 1) },
      { d: 1, name: "render CheckoutPage", svc: "storefront", ...f(0.003, 0.02) },
      { d: 1, name: "POST /api/quote", svc: "api", ...f(0.027, 0.963), err: t.err },
      { d: 2, name: "auth.Verify", svc: "api", ...f(0.03, 0.007) },
      { d: 2, name: "orders.ByCustomer", svc: "api", ...f(0.039, db + 0.012) },
      { d: 3, name: "SELECT orders", svc: "postgres", ...f(0.041, db), db: "orders" },
      { d: 2, name: "payments.Quote", svc: "api", ...f(0.055 + db, 0.082) },
      { d: 3, name: "POST /v1/quotes", svc: "payments", ...f(0.058 + db, 0.073) },
      { d: 3, name: "SELECT rates", svc: "postgres", ...f(0.064 + db, 0.011), db: "rates" },
      { d: 2, name: "summary.compute", svc: "api", ...f(0.14 + db, 0.02), err: t.err },
    ].map((s) => ({ ...s, start: Math.min(s.start, T - s.dur) }));
  if (t.name === "POST /api/quote" || t.name === "GET /api/orders")
    return [
      { d: 0, name: t.name, svc: "api", ...f(0, 1), err: t.err },
      { d: 1, name: "auth.Verify", svc: "api", ...f(0.01, 0.02) },
      { d: 1, name: "orders.ByCustomer", svc: "api", ...f(0.04, db + 0.03) },
      { d: 2, name: "SELECT orders", svc: "postgres", ...f(0.05, db), db: "orders" },
      { d: 1, name: t.name === "POST /api/quote" ? "payments.Quote" : "encode response", svc: t.name === "POST /api/quote" ? "payments" : "api", ...f(0.1 + db, Math.max(0.02, 0.86 - db)) },
    ].map((s) => ({ ...s, start: Math.min(s.start, T - s.dur) }));
  return [
    { d: 0, name: t.name, svc: t.name.startsWith("GET /p") ? "storefront" : "api", ...f(0, 1) },
    { d: 1, name: "cache.Get", svc: "api", ...f(0.02, 0.05) },
    { d: 1, name: "SELECT products", svc: "postgres", ...f(0.1, 0.35), db: "products" },
    { d: 1, name: "render", svc: t.name.startsWith("GET /p") ? "storefront" : "api", ...f(0.5, 0.46) },
  ];
}

function attrsFor(t: Trace, s: Span): [string, string, boolean?][] {
  if (s.db === "orders")
    return [
      ["db.system", "postgresql"],
      ["db.statement", "SELECT * FROM orders WHERE customer_ref = $1 ORDER BY created_at DESC"],
      ["db.rows", "1"],
      ["net.peer.name", "db-1.internal"],
      ["service.version", "2.14.0"],
      ["plan", t.slow ? "Seq Scan on orders (rows=4,102,331)" : "Index Scan using orders_customer_ref_idx (rows=1)", t.slow],
    ];
  if (s.db) return [["db.system", "postgresql"], ["db.statement", `SELECT * FROM ${s.db} WHERE id = ANY($1)`], ["net.peer.name", "db-2.internal"], ["plan", `Index Scan on ${s.db}`]];
  if (s.name.includes(" /"))
    return [
      ["http.method", s.name.split(" ")[0]!],
      ["http.route", s.name.split(" ")[1]!],
      ["http.status_code", s.err ? "504" : "200", s.err],
      ["service.name", s.svc],
      ["service.version", s.svc === "api" ? "2.14.0" : s.svc === "storefront" ? "5.3.1" : "1.8.2"],
    ];
  return [["code.function", s.name], ["service.name", s.svc], ["duration", dur(s.dur)], ...(s.err ? ([["exception.type", "TypeError", true]] as [string, string, boolean][]) : [])];
}

export function TracesPage() {
  const counts = useMemo(() => {
    const c = Array<number>(NB).fill(0);
    for (const t of TRACES) c[bucketOf(t.ms)]!++;
    return c;
  }, []);
  const [range, setRange] = useState<[number, number]>([16, NB - 1]);
  const [order, setOrder] = useState<"slow" | "new">("slow");
  const [all, setAll] = useState(false);
  const list = useMemo(() => {
    const l = TRACES.filter((t) => {
      const b = bucketOf(t.ms);
      return b >= range[0] && b <= range[1];
    });
    return order === "slow" ? [...l].sort((a, b) => b.ms - a.ms) : l;
  }, [range, order]);
  const [selId, setSelId] = useState<string | null>(null);
  const sel = list.find((t) => t.id === selId) ?? list.find((t) => t.name === "POST /checkout" && t.err) ?? list[0];
  const shown = all ? list : list.slice(0, 10);
  const maxMs = Math.max(...list.map((t) => t.ms), 1);

  return (
    <div className="page">
      <SampleNote module="traces" />
      <div className="ph">
        <div>
          <h1>Traces</h1>
          <p>OpenTelemetry over OTLP. Since 14:02 a second hump of slow requests sits at 1 to 5 s, and nearly all of their time is one query on orders.</p>
        </div>
      </div>

      <section className="card" style={{ padding: "16px 16px 12px" }}>
        <div className="card-h" style={{ padding: "0 0 8px" }}>
          <h2>Request duration, last hour</h2>
          <span className="sub">
            {TRACES.length.toLocaleString("en-US")} traces. Drag across bars to choose a range; showing {dur(edge(range[0]))} to {dur(edge(range[1] + 1))}.
          </span>
          <span className="grow" />
          <Seg
            size="sm"
            label="Duration preset"
            items={[
              { value: "slow", label: "Over 1 s" },
              { value: "fast", label: "Under 1 s" },
              { value: "all", label: "All" },
            ]}
            value={range[0] === 16 && range[1] === NB - 1 ? "slow" : range[0] === 0 && range[1] === 15 ? "fast" : range[0] === 0 && range[1] === NB - 1 ? "all" : ("" as "all")}
            onChange={(v) => setRange(v === "slow" ? [16, NB - 1] : v === "fast" ? [0, 15] : [0, NB - 1])}
          />
        </div>
        <DurHist counts={counts} range={range} onRange={setRange} />
      </section>

      <div className="tr-grid">
        <section className="card" style={{ overflow: "hidden" }}>
          <div className="toolbar">
            <span className="sub">{list.length.toLocaleString("en-US")} traces in range</span>
            <span className="grow" />
            <Seg size="sm" label="Order" items={[{ value: "slow", label: "Slowest" }, { value: "new", label: "Newest" }]} value={order} onChange={setOrder} />
          </div>
          <ul className="tr-list">
            {shown.map((t) => (
              <li key={t.id}>
                <button type="button" className="tr" aria-current={sel?.id === t.id || undefined} onClick={() => setSelId(t.id)}>
                  <span className="tr-top">
                    <Pennant status={t.err ? "down" : t.slow ? "warn" : "up"} size={13} />
                    <span className="tr-name">{t.name}</span>
                    <b>{dur(t.ms)}</b>
                  </span>
                  <span className="tr-bot">
                    <span className="tr-bar" style={{ width: `${Math.max(6, (t.ms / maxMs) * 100)}%` }}>
                      {spansFor(t)
                        .filter((s) => s.d === (t.name === "POST /checkout" ? 3 : 2) || s.db)
                        .slice(0, 1)
                        .map((s) => (
                          <i key={s.name} style={{ left: `${(s.start / t.ms) * 100}%`, width: `${(s.dur / t.ms) * 100}%` }} />
                        ))}
                    </span>
                    <span className="sub nowrap">{t.spans} spans, {t.t}</span>
                  </span>
                </button>
              </li>
            ))}
            {list.length === 0 && <li className="empty">No traces in this duration range. Drag across other bars.</li>}
          </ul>
          {list.length > 10 && (
            <button type="button" className="more" onClick={() => setAll((v) => !v)}>
              {all ? "Show the first 10" : `Show all ${list.length.toLocaleString("en-US")}`}
            </button>
          )}
        </section>

        {sel ? <Waterfall key={sel.id} t={sel} /> : <div />}
      </div>
    </div>
  );
}

function DurHist({ counts, range, onRange }: { counts: number[]; range: [number, number]; onRange: (r: [number, number]) => void }) {
  const [ref, w] = useWidth<HTMLDivElement>(900);
  const [drag, setDrag] = useState<[number, number] | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const h = 120;
  const bw = w / NB;
  const max = Math.max(...counts);
  const at = (e: React.PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    return clamp(Math.floor(((e.clientX - r.left) / r.width) * NB), 0, NB - 1);
  };
  const sel = drag ? ([Math.min(...drag), Math.max(...drag)] as const) : range;
  return (
    <div ref={ref} style={{ position: "relative" }}>
      <svg
        width={w}
        height={h + 22}
        role="img"
        aria-label="Request duration histogram. Drag across bars to filter traces by duration."
        style={{ display: "block", cursor: "crosshair", touchAction: "pan-y" }}
        onPointerDown={(e) => {
          if (e.pointerType === "mouse") e.currentTarget.setPointerCapture(e.pointerId);
          const i = at(e);
          setDrag([i, i]);
        }}
        onPointerMove={(e) => {
          const i = at(e);
          setHover(i);
          if (drag) setDrag([drag[0], i]);
        }}
        onPointerUp={() => {
          if (drag) onRange([Math.min(...drag), Math.max(...drag)]);
          setDrag(null);
        }}
        onPointerLeave={() => setHover(null)}
      >
        <rect x={sel[0] * bw} y={0} width={(sel[1] - sel[0] + 1) * bw} height={h} rx="8" fill="color-mix(in srgb, var(--text) 4%, transparent)" stroke="var(--line-3)" strokeDasharray="3 3" />
        {counts.map((c, i) => {
          const bh = (c / max) * (h - 8);
          const inSel = i >= sel[0] && i <= sel[1];
          return <rect key={i} x={i * bw + 2} y={h - bh} width={Math.max(1, bw - 4)} height={Math.max(c ? 2 : 0, bh)} rx="3" fill={hover === i ? "var(--text)" : i >= 16 ? "var(--amber)" : "var(--text-3)"} opacity={inSel ? 1 : 0.35} />;
        })}
        <line x1={0} x2={w} y1={h + 0.5} y2={h + 0.5} stroke="var(--line-2)" />
        <g className="axis">
          {(["10 ms", "100 ms", "1 s", "10 s"] as const).map((l, k) => (
            <text key={l} x={k * 8 * bw} y={h + 16} textAnchor={k === 0 ? "start" : k === 3 ? "end" : "middle"}>
              {l}
            </text>
          ))}
        </g>
      </svg>
      {hover !== null && !drag && (
        <div className="tip" style={{ left: clamp(hover * bw + bw + 6, 0, w - 190), top: 4, minWidth: 0 }}>
          <div className="tip-h">
            {dur(edge(hover))} to {dur(edge(hover + 1))}
          </div>
          <b style={{ fontWeight: 600 }}>{counts[hover]}</b> traces
        </div>
      )}
    </div>
  );
}

function Waterfall({ t }: { t: Trace }) {
  const spans = spansFor(t);
  const [si, setSi] = useState(() => Math.max(0, spans.findIndex((s) => s.db === "orders")));
  const s = spans[si]!;
  const svcs = [...new Set(spans.map((x) => x.svc))];
  return (
    <div className="stack" style={{ gap: 16 }}>
      <section className="card" style={{ overflow: "hidden" }}>
        <header className="card-h" style={{ paddingBottom: 12, borderBottom: "1px solid var(--line)" }}>
          <h2>{t.name}</h2>
          {t.err ? (
            <span className="pill down">
              <Pennant status="down" size={12} />
              Error
            </span>
          ) : t.slow ? (
            <span className="pill warn">
              <Pennant status="warn" size={12} />
              Slow
            </span>
          ) : null}
          <span className="sub">
            {dur(t.ms)}, {t.spans} spans, {svcs.length} services, {t.t}
          </span>
          <span className="grow" />
          <span className="mono muted">{t.id}</span>
        </header>
        <div className="wf-legend">
          {svcs.map((k) => (
            <span key={k}>
              <span className="key" style={{ background: svcColor[k] }} />
              {k}
            </span>
          ))}
          <span className="sub" style={{ marginLeft: "auto" }}>0 to {dur(t.ms)}. Click a span for its attributes.</span>
        </div>
        <div style={{ padding: "6px 0" }} role="list">
          {spans.map((x, i) => {
            const left = (x.start / t.ms) * 100;
            const width = Math.max(0.6, (x.dur / t.ms) * 100);
            const inside = width > 24;
            const pos = inside ? { left: `calc(${left}% + 8px)` } : left + width > 82 ? { right: `calc(${100 - left}% + 6px)` } : { left: `calc(${left + width}% + 6px)` };
            return (
              <button type="button" role="listitem" key={i} className="wf-row" aria-current={i === si || undefined} onClick={() => setSi(i)}>
                <span className="wf-name" style={{ paddingLeft: 16 + x.d * 16 }}>
                  <span className="key" style={{ background: svcColor[x.svc] }} />
                  <span style={{ color: x.err ? "var(--red)" : undefined }}>{x.name}</span>
                </span>
                <span className="wf-track">
                  <span className="wf-bar" style={{ left: `${left}%`, width: `${width}%`, background: svcColor[x.svc], boxShadow: x.err ? "inset 0 0 0 1px var(--red)" : undefined }} />
                  <span className="wf-dur" style={{ ...pos, color: inside ? "var(--series-ink)" : undefined, fontWeight: inside ? 600 : undefined }}>
                    {dur(x.dur)}
                  </span>
                </span>
              </button>
            );
          })}
        </div>
      </section>

      <Card
        title={
          <span style={{ display: "flex", gap: 8, alignItems: "center" }}>
            <span className="key" style={{ background: svcColor[s.svc] }} />
            {s.name} on {s.svc}, {dur(s.dur)}
          </span>
        }
        action={
          s.db === "orders" ? (
            <span style={{ display: "flex", gap: 8 }}>
              <Link className="btn sm" to="/logs">
                <IconTerminal2 size={14} />
                Log lines
              </Link>
              <Link className="btn sm" to="/hosts">
                <IconDatabase size={14} />
                db-1
              </Link>
            </span>
          ) : undefined
        }
        pad={false}
      >
        <div className="tw">
          <table className="t">
            <tbody>
              {attrsFor(t, s).map(([k, v, bad]) => (
                <tr key={k}>
                  <th scope="row" className="mono muted" style={{ width: "24%" }}>{k}</th>
                  <td className="mono" style={{ color: bad ? "var(--amber)" : undefined, overflowWrap: "anywhere" }}>{v}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}

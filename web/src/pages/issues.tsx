import { IconBrowser, IconCheck, IconDatabase, IconEyeOff, IconPlayerPlay, IconRoute, IconSearch, IconUserCheck, IconX } from "@tabler/icons-react";
import { SampleNote } from "@/components/pennant/sample";
import { Link } from "react-router";
import { useEffect, useMemo, useState } from "react";
import { people } from "@/sample/data";
import { bump, clamp, fmt, hm, walk } from "@/components/pennant/lib";
import { useApp } from "@/components/pennant/state";
import { Card, Pennant, Seg, Spark, type Status } from "@/components/pennant/kit";
import { useWidth } from "@/components/pennant/useWidth";

type State = "open" | "resolved" | "ignored";
type Issue = {
  id: string;
  title: string;
  where: string;
  svc: string;
  events: number;
  users: number;
  first: string;
  age: number; // minutes since first seen, for sorting
  s: Status;
  isNew?: boolean;
  owner?: string;
  bars: number[]; // events per minute, last hour
  src: { file: string; fn: string; line: number; col: number; lines: [number, string][]; hot: number };
  frames: [fn: string, file: string, line: number, app: boolean][];
  tags: [string, [string, number][]][];
  crumbs: [t: string, cat: string, msg: string, tone?: "warn" | "err"][];
  state: State;
  link?: { label: string; href: string };
};

const spike = (seed: number, base: number, h: number, at = 42) => bump(walk(60, seed, base, base * 0.5 + 0.4), at, 60, h).map((v) => Math.max(0, Math.round(v)));

const seed: Issue[] = [
  {
    id: "E-2041",
    title: "TypeError: Cannot read properties of undefined (reading 'total')",
    where: "checkout/summary.ts in computeTotals",
    svc: "storefront",
    events: 1204,
    users: 318,
    first: "14:03",
    age: 43,
    s: "down",
    isNew: true,
    owner: people.tomas,
    bars: spike(21, 0.4, 46),
    src: {
      file: "checkout/summary.ts",
      fn: "computeTotals",
      line: 41,
      col: 47,
      hot: 41,
      lines: [
        [38, "export function computeTotals(cart: Cart, quote: Quote) {"],
        [39, "  const lines = cart.items.map((i) => priceLine(i, quote));"],
        [40, "  const shipping = quote.shipping ?? 0;"],
        [41, "  return { subtotal: sum(lines), total: quote.summary.total + shipping };"],
        [42, "}"],
      ],
    },
    frames: [
      ["priceCart", "checkout/cart.ts", 112, true],
      ["handleSubmit", "checkout/CheckoutForm.tsx", 64, true],
      ["fetchQuote", "checkout/api.ts", 31, true],
      ["processTicksAndRejections", "node:internal/process/task_queues", 95, false],
    ],
    tags: [
      ["browser", [["Chrome 131", 61], ["Safari 18", 27], ["Firefox 133", 12]]],
      ["release", [["5.3.1", 100]]],
      ["url", [["/checkout", 88], ["/cart", 12]]],
    ],
    crumbs: [
      ["14:03:11.402", "navigation", "/cart to /checkout"],
      ["14:03:12.019", "fetch", "POST /api/quote 200, 1.88 s", "warn"],
      ["14:03:12.044", "ui.click", "button#place-order"],
      ["14:03:12.051", "error", "TypeError: Cannot read properties of undefined", "err"],
    ],
    state: "open",
    link: { label: "Replay", href: "/sessions" },
  },
  {
    id: "E-2040",
    title: "context deadline exceeded",
    where: "api/internal/orders.(*Repo).ByCustomer",
    svc: "api",
    events: 862,
    users: 0,
    first: "14:04",
    age: 42,
    s: "down",
    isNew: true,
    owner: people.tomas,
    bars: spike(23, 0.2, 34, 43),
    src: {
      file: "internal/orders/repo.go",
      fn: "(*Repo).ByCustomer",
      line: 44,
      col: 15,
      hot: 44,
      lines: [
        [41, "func (r *Repo) ByCustomer(ctx context.Context, ref string) ([]Order, error) {"],
        [42, "\tctx, cancel := context.WithTimeout(ctx, 1500*time.Millisecond)"],
        [43, "\tdefer cancel()"],
        [44, "\trows, err := r.db.Query(ctx, `SELECT * FROM orders WHERE customer_ref = $1`, ref)"],
        [45, "\tif err != nil {"],
      ],
    },
    frames: [
      ["(*Repo).ByCustomer", "internal/orders/repo.go", 44, true],
      ["(*Service).Quote", "internal/quote/service.go", 88, true],
      ["quoteHandler", "internal/http/quote.go", 31, true],
      ["net/http.HandlerFunc.ServeHTTP", "net/http/server.go", 2220, false],
    ],
    tags: [
      ["host", [["app-2", 41], ["app-1", 33], ["app-3", 26]]],
      ["release", [["2.14.0", 100]]],
      ["route", [["POST /v1/quote", 71], ["POST /v1/orders", 29]]],
    ],
    crumbs: [
      ["14:04:02.110", "http", "POST /v1/quote"],
      ["14:04:02.112", "db", "pool: acquired connection after 840 ms", "warn"],
      ["14:04:02.113", "db", "SELECT * FROM orders WHERE customer_ref = $1"],
      ["14:04:03.613", "error", "context deadline exceeded", "err"],
    ],
    state: "open",
    link: { label: "db-1", href: "/hosts" },
  },
  {
    id: "E-2039",
    title: "pq: canceling statement due to statement timeout",
    where: "worker/jobs.ReconcileOrders",
    svc: "worker",
    events: 96,
    users: 0,
    first: "14:06",
    age: 40,
    s: "down",
    isNew: true,
    bars: spike(25, 0.1, 6, 44),
    src: {
      file: "internal/jobs/reconcile.go",
      fn: "ReconcileOrders",
      line: 72,
      col: 9,
      hot: 72,
      lines: [
        [70, "\tfor _, b := range batches {"],
        [71, "\t\tctx, cancel := context.WithTimeout(ctx, 30*time.Second)"],
        [72, "\t\tif err := r.orders.Reconcile(ctx, b); err != nil {"],
        [73, "\t\t\tcancel()"],
        [74, "\t\t\treturn fmt.Errorf(\"batch %d: %w\", b.ID, err)"],
      ],
    },
    frames: [
      ["ReconcileOrders", "internal/jobs/reconcile.go", 72, true],
      ["(*Runner).run", "internal/jobs/runner.go", 140, true],
      ["github.com/lib/pq.(*conn).query", "pq/conn.go", 880, false],
    ],
    tags: [
      ["host", [["app-2", 100]]],
      ["release", [["2.14.0", 100]]],
      ["job", [["reconcile", 100]]],
    ],
    crumbs: [
      ["14:06:40.001", "job", "reconcile batch 99812 started"],
      ["14:06:40.004", "db", "UPDATE orders SET ... WHERE batch_id = $1"],
      ["14:07:10.004", "error", "canceling statement due to statement timeout", "err"],
    ],
    state: "open",
  },
  {
    id: "E-1987",
    title: "ChunkLoadError: Loading chunk 412 failed",
    where: "storefront app/product/[slug]",
    svc: "storefront",
    events: 41,
    users: 37,
    first: "Dec 16",
    age: 3 * 1440,
    s: "warn",
    bars: walk(60, 27, 1, 1).map((v) => Math.max(0, Math.round(v))),
    src: {
      file: "app/product/[slug]/page.tsx",
      fn: "ProductPage",
      line: 12,
      col: 22,
      hot: 12,
      lines: [
        [10, "export default function ProductPage({ params }: Props) {"],
        [11, "  const product = use(getProduct(params.slug));"],
        [12, "  const Reviews = lazy(() => import(\"./reviews\"));"],
        [13, "  return <Layout product={product} reviews={<Reviews />} />;"],
      ],
    },
    frames: [
      ["ProductPage", "app/product/[slug]/page.tsx", 12, true],
      ["__webpack_require__.e", "webpack/runtime", 1, false],
    ],
    tags: [
      ["browser", [["Safari 17", 58], ["Chrome 131", 42]]],
      ["release", [["5.3.0", 64], ["5.3.1", 36]]],
    ],
    crumbs: [
      ["10:22:41.090", "navigation", "/c/outdoor to /p/trail-boot-41"],
      ["10:22:41.640", "error", "Loading chunk 412 failed", "err"],
    ],
    state: "open",
  },
  {
    id: "E-1941",
    title: "Stripe card_declined surfaced as 500",
    where: "payments/handlers.Charge",
    svc: "payments",
    events: 18,
    users: 16,
    first: "Dec 13",
    age: 6 * 1440,
    s: "warn",
    bars: walk(60, 29, 0.4, 0.8).map((v) => Math.max(0, Math.round(v))),
    src: {
      file: "internal/handlers/charge.go",
      fn: "Charge",
      line: 58,
      col: 3,
      hot: 58,
      lines: [
        [56, "\tpi, err := h.stripe.Confirm(ctx, req.Intent)"],
        [57, "\tif err != nil {"],
        [58, "\t\thttp.Error(w, err.Error(), http.StatusInternalServerError)"],
        [59, "\t\treturn"],
      ],
    },
    frames: [
      ["Charge", "internal/handlers/charge.go", 58, true],
      ["stripe.(*Client).Confirm", "stripe-go/paymentintent.go", 210, false],
    ],
    tags: [["release", [["1.8.2", 100]]]],
    crumbs: [
      ["09:12:03.200", "http", "POST /v1/payments/charge"],
      ["09:12:03.910", "stripe", "card_declined: insufficient_funds", "warn"],
      ["09:12:03.911", "error", "500 Internal Server Error", "err"],
    ],
    state: "open",
  },
  {
    id: "E-1702",
    title: "ResizeObserver loop completed with undelivered notifications",
    where: "storefront",
    svc: "storefront",
    events: 2310,
    users: 904,
    first: "Nov 28",
    age: 21 * 1440,
    s: "off",
    bars: walk(60, 31, 38, 8).map((v) => Math.max(0, Math.round(v))),
    src: { file: "(browser)", fn: "ResizeObserver", line: 0, col: 0, hot: -1, lines: [] },
    frames: [],
    tags: [["browser", [["Chrome 131", 70], ["Edge 131", 30]]]],
    crumbs: [],
    state: "ignored",
  },
];

type Sort = "new" | "events" | "people";

export function IssuesPage() {
  const { toast } = useApp();
  const [issues, setIssues] = useState(seed);
  const [view, setView] = useState<State>("open");
  const [sort, setSort] = useState<Sort>("events");
  const [q, setQ] = useState("");
  const [selId, setSelId] = useState("E-2041");

  const list = useMemo(() => {
    const s = q.trim().toLowerCase();
    return issues
      .filter((i) => i.state === view && (!s || `${i.title} ${i.where} ${i.svc}`.toLowerCase().includes(s)))
      .sort(sort === "events" ? (a, b) => b.events - a.events : sort === "people" ? (a, b) => b.users - a.users : (a, b) => a.age - b.age);
  }, [issues, view, sort, q]);
  const sel = list.find((i) => i.id === selId) ?? list[0];
  const n = (st: State) => issues.filter((i) => i.state === st).length;

  // j and k walk the list, like most issue trackers
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest("input, textarea, select") || document.querySelector("dialog[open]") || e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key !== "j" && e.key !== "k") return;
      const at = list.findIndex((i) => i.id === sel?.id);
      const next = list[clamp(at + (e.key === "j" ? 1 : -1), 0, list.length - 1)];
      if (next) {
        setSelId(next.id);
        document.getElementById(`issue-${next.id}`)?.scrollIntoView({ block: "nearest" });
      }
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  }, [list, sel]);

  const move = (it: Issue, to: State, msg: string) => {
    const at = list.findIndex((i) => i.id === it.id);
    const next = list[at + 1] ?? list[at - 1];
    setIssues((all) => all.map((i) => (i.id === it.id ? { ...i, state: to } : i)));
    if (next) setSelId(next.id);
    toast(msg, { action: { label: "Undo", run: () => { setIssues((all) => all.map((i) => (i.id === it.id ? { ...i, state: it.state } : i))); setSelId(it.id); } } });
  };

  const fresh = issues.filter((i) => i.isNew && i.state === "open").length;

  return (
    <div className="page">
      <SampleNote module="issues" />
      <div className="ph">
        <div>
          <h1>Issues</h1>
          <p>Bugs, grouped from Sentry and OpenTelemetry errors, with the customer reports that point at them. {fresh > 0 ? `${fresh} are new since api 2.14.0 and all point at the same slow query.` : "Nothing new since api 2.14.0."}</p>
        </div>
        <span className="grow" />
        <Seg
          label="Issues"
          items={[
            { value: "open", label: `Unresolved ${n("open")}` },
            { value: "resolved", label: `Resolved ${n("resolved")}` },
            { value: "ignored", label: `Ignored ${n("ignored")}` },
          ]}
          value={view}
          onChange={setView}
        />
      </div>

      <div className="err-grid">
        <section className="card" style={{ overflow: "hidden" }}>
          <div className="toolbar">
            <label className="input" style={{ flex: 1, minWidth: 160 }}>
              <IconSearch size={15} />
              <input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Filter issues" aria-label="Filter issues" />
              {q && (
                <button type="button" className="icon-btn" style={{ width: 22, height: 22 }} aria-label="Clear filter" onClick={() => setQ("")}>
                  <IconX size={13} />
                </button>
              )}
            </label>
            <Seg size="sm" label="Sort" items={[{ value: "new", label: "Newest" }, { value: "events", label: "Events" }, { value: "people", label: "People" }]} value={sort} onChange={setSort} />
          </div>
          <ul className="issues" aria-label="Issues">
            {list.map((it) => (
              <li key={it.id}>
                <button type="button" id={`issue-${it.id}`} className="issue" aria-current={sel?.id === it.id || undefined} data-status={it.s} onClick={() => setSelId(it.id)}>
                  <Pennant status={it.s} size={14} />
                  <span style={{ minWidth: 0 }}>
                    <span className="issue-t">{it.title}</span>
                    <span className="sub issue-w">{it.where}</span>
                    <span className="issue-m">
                      <span><b>{fmt(it.events)}</b> events</span>
                      {it.users > 0 && <span><b>{fmt(it.users)}</b> people</span>}
                      <span>since {it.first}</span>
                      {it.isNew && <span className="pill down" style={{ height: 20 }}>New</span>}
                    </span>
                  </span>
                  <Spark values={it.bars.slice(20)} w={76} h={28} color={it.s === "down" ? "var(--red)" : "var(--text-3)"} fill={it.s === "down"} />
                </button>
              </li>
            ))}
            {list.length === 0 && <li className="empty">{q ? "No issues match the filter." : view === "open" ? "Nothing unresolved. Issues that come back reopen here." : `No ${view} issues.`}</li>}
          </ul>
          <p className="sub" style={{ margin: 0, padding: "10px 16px", borderTop: "1px solid var(--line)" }}>
            <kbd>j</kbd> <kbd>k</kbd> to move through issues
          </p>
        </section>

        {sel ? <Detail it={sel} onResolve={() => move(sel, "resolved", `Resolved ${sel.id}. It reopens if it happens again after the next release.`)} onIgnore={() => move(sel, "ignored", `Ignored ${sel.id} until it gets worse`)} onReopen={() => move(sel, "open", `Reopened ${sel.id}`)} /> : <div />}
      </div>
    </div>
  );
}

function Detail({ it, onResolve, onIgnore, onReopen }: { it: Issue; onResolve: () => void; onIgnore: () => void; onReopen: () => void }) {
  const max = Math.max(...it.bars);
  return (
    <div className="stack" style={{ gap: 16 }}>
      <section className="card">
        <div style={{ padding: "18px 20px 16px" }}>
          <div style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 10, flexWrap: "wrap" }}>
            <span className={it.state === "open" ? (it.s === "down" ? "pill down" : "pill warn") : "pill"}>
              <Pennant status={it.state === "open" ? it.s : "up"} size={12} />
              {it.state === "open" ? "Unresolved" : it.state === "resolved" ? "Resolved" : "Ignored"}
            </span>
            {it.isNew && <span className="pill">New in {it.svc === "storefront" ? "5.3.1 after api 2.14.0" : "2.14.0"}</span>}
            {it.owner && (
              <span className="pill">
                <IconUserCheck size={13} />
                {it.owner}
              </span>
            )}
            <span className="pill mono">{it.id}</span>
          </div>
          <h2 style={{ margin: 0, fontSize: 21, lineHeight: 1.25, fontWeight: 600, letterSpacing: "-0.02em", overflowWrap: "anywhere" }}>{it.title}</h2>
          <p className="dim" style={{ margin: "6px 0 0" }}>
            <span className="mono">{it.where}</span>, {it.svc}
          </p>
          <div style={{ display: "flex", gap: 8, marginTop: 14, flexWrap: "wrap" }}>
            {it.state === "open" ? (
              <>
                <button className="btn pri" type="button" onClick={onResolve}>
                  <IconCheck size={15} />
                  Resolve in next release
                </button>
                <button className="btn" type="button" onClick={onIgnore}>
                  <IconEyeOff size={15} />
                  Ignore until it gets worse
                </button>
              </>
            ) : (
              <button className="btn" type="button" onClick={onReopen}>
                Reopen
              </button>
            )}
            <Link className="btn ghost" to="/traces">
              <IconRoute size={15} />
              Trace
            </Link>
            {it.link && (
              <Link className="btn ghost" to={it.link.href}>
                {it.link.href === "/sessions" ? <IconPlayerPlay size={15} /> : <IconDatabase size={15} />}
                {it.link.label}
              </Link>
            )}
          </div>
        </div>
        <div className="stats" style={{ display: "grid", gridTemplateColumns: "repeat(4, auto) minmax(140px,1fr)", borderTop: "1px solid var(--line)" }}>
          {[
            ["Events", fmt(it.events)],
            ["People", it.users ? fmt(it.users) : "-"],
            ["First seen", it.first],
            ["Last hour", fmt(it.bars.reduce((s, b) => s + b, 0))],
          ].map(([k, v]) => (
            <div key={k} style={{ padding: "14px 20px", borderRight: "1px solid var(--line)" }}>
              <div className="sub">{k}</div>
              <div style={{ fontSize: 20, fontWeight: 600, letterSpacing: "-0.02em", whiteSpace: "nowrap" }}>{v}</div>
            </div>
          ))}
          <Bars bars={it.bars} max={max} hot={it.s === "down"} />
        </div>
      </section>

      {it.src.lines.length > 0 && (
        <Card title="Stack trace" action={<Link to="/issues">Raw</Link>} pad={false}>
          <div className="src">
            <div className="src-h">
              <span className="mono" style={{ color: "var(--text)", flex: "none" }}>{it.src.fn}</span>
              <span className="mono muted" style={{ minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                {it.src.file}:{it.src.line}:{it.src.col}
              </span>
              <span style={{ flex: 1 }} />
              <span className="tag">In app</span>
            </div>
            <pre role="region" aria-label="Stack trace source code" tabIndex={0}>
              {it.src.lines.map(([n, code]) => (
                <div key={n} data-hot={n === it.src.hot || undefined}>
                  <span>{n}</span>
                  <span>{code}</span>
                </div>
              ))}
            </pre>
          </div>
          <ul className="frames">
            {it.frames.map(([fn, file, line, app]) => (
              <li key={fn + line} data-lib={!app || undefined}>
                <span className="mono" style={{ color: "var(--text)" }}>{fn}</span>
                <span className="mono muted" style={{ minWidth: 0, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                  {file}:{line}
                </span>
                {!app && <span className="sub" style={{ marginLeft: "auto" }}>library</span>}
              </li>
            ))}
          </ul>
        </Card>
      )}

      <div className="split" style={{ display: "grid", gridTemplateColumns: "repeat(2, minmax(0,1fr))", gap: 16, alignItems: "start" }}>
        <Card title="Tags">
          <div style={{ display: "grid", gap: 14 }}>
            {it.tags.map(([k, vs]) => (
              <div key={k}>
                <div className="sub" style={{ marginBottom: 6 }}>{k}</div>
                {vs.map(([v, p]) => (
                  <div key={v} className="tagbar">
                    <span>
                      <i style={{ width: `${p}%` }} />
                      <span>{v}</span>
                    </span>
                    <span className="sub">{p}%</span>
                  </div>
                ))}
              </div>
            ))}
          </div>
        </Card>
        <Card title="Breadcrumbs">
          {it.crumbs.length ? (
            <ol style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 10 }}>
              {it.crumbs.map(([t, c, m, tone]) => (
                <li key={t} style={{ display: "grid", gridTemplateColumns: "16px minmax(0,1fr)", gap: 10 }}>
                  <IconBrowser size={15} className={tone === "err" ? "down" : tone === "warn" ? "warn" : "muted"} style={{ marginTop: 2 }} />
                  <span>
                    <span style={{ display: "block", fontSize: 13, color: tone === "err" ? "var(--red)" : "var(--text)", overflowWrap: "anywhere" }}>{m}</span>
                    <span className="sub mono">{c}, {t}</span>
                  </span>
                </li>
              ))}
            </ol>
          ) : (
            <p className="sub" style={{ margin: 0 }}>This SDK sends no breadcrumbs for this issue.</p>
          )}
        </Card>
      </div>
    </div>
  );
}

/** Events per minute for the last hour, with a reading on hover. */
function Bars({ bars, max, hot }: { bars: number[]; max: number; hot: boolean }) {
  const [ref, w] = useWidth<HTMLDivElement>(200);
  const [i, setI] = useState<number | null>(null);
  const h = 44;
  const bw = w / bars.length;
  const from = 14 * 60 + 46 - 59;
  return (
    <div style={{ padding: "12px 20px", alignSelf: "end" }} onPointerLeave={() => setI(null)}>
      <div ref={ref} style={{ position: "relative" }}>
      <svg
        width={w}
        height={h}
        role="img"
        aria-label="Events per minute, last hour"
        style={{ display: "block" }}
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setI(clamp(Math.floor(((e.clientX - r.left) / r.width) * bars.length), 0, bars.length - 1));
        }}
      >
        {bars.map((b, k) => {
          const bh = Math.max(1.5, (b / (max || 1)) * h);
          return <rect key={k} x={k * bw + 0.5} y={h - bh} width={Math.max(1, bw - 2)} height={bh} rx="1.5" fill={i === k ? "var(--text)" : hot && k >= 42 ? "var(--red)" : "var(--line-3)"} />;
        })}
      </svg>
      {i !== null && (
        <div className="tip" style={{ left: clamp(i * bw - 60, 0, Math.max(0, w - 130)), bottom: h + 8, minWidth: 0, whiteSpace: "nowrap" }}>
          {hm(from + i)}: <b>{bars[i]}</b> events
        </div>
      )}
      </div>
    </div>
  );
}

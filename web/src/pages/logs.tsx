import { IconAdjustmentsHorizontal, IconPlayerPause, IconPlayerPlay, IconRoute, IconSearch, IconX } from "@tabler/icons-react";
import { SampleNote } from "@/components/pennant/sample";
import { Link } from "react-router";
import { useEffect, useLayoutEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { clamp, fmt, rng } from "@/components/pennant/lib";
import { useApp } from "@/components/pennant/state";
import { Drawer } from "@/components/pennant/overlay";
import { useWidth } from "@/components/pennant/useWidth";

// ---------- sample data: one hour of logs, quiet before 14:02 and loud after ----------
type Lvl = "error" | "warn" | "info" | "debug";
type Line = { id: number; t: number; lvl: Lvl; svc: string; host: string; msg: string; trace: string };

const T_FROM = 13 * 3600 + 46 * 60;
const T_TO = 14 * 3600 + 46 * 60;
const ONSET = 14 * 3600 + 2 * 60;
const LEVELS: Lvl[] = ["error", "warn", "info", "debug"];
const lvlColor: Record<Lvl, string> = { error: "var(--red)", warn: "var(--amber)", info: "var(--text-3)", debug: "var(--text-3)" };

const pick = <T,>(r: () => number, a: T[]) => a[Math.floor(r() * a.length)]!;
const hex = (r: () => number, n: number) => Array.from({ length: n }, () => Math.floor(r() * 16).toString(16)).join("");

const hostsOf: Record<string, string[]> = { api: ["app-1", "app-2", "app-3"], storefront: ["app-1", "app-4"], worker: ["app-2"], payments: ["app-3", "app-4"], auth: ["app-3", "app-4"], postgres: ["db-1"] };
const svcWeight: [string, number][] = [["api", 0.42], ["storefront", 0.24], ["worker", 0.1], ["payments", 0.09], ["auth", 0.08], ["postgres", 0.07]];

function message(r: () => number, svc: string, lvl: Lvl, bad: boolean): string {
  const ms = Math.round(20 + r() * (bad ? 1900 : 180));
  if (svc === "api") {
    if (lvl === "error") return pick(r, ["orders: query by customer: context deadline exceeded after 1.5s", "quote: context deadline exceeded calling orders.ByCustomer", "checkout summary: TypeError: cannot read properties of undefined (reading 'total')"]);
    if (lvl === "warn") return bad ? pick(r, [`slow query ${1200 + Math.round(r() * 800)}ms: SELECT * FROM orders WHERE customer_ref = $1`, `pool: 50 of 50 connections busy, ${40 + Math.round(r() * 90)} waiting`]) : `slow request ${400 + Math.round(r() * 200)}ms: GET /v1/search`;
    if (lvl === "debug") return `cache ${r() < 0.8 ? "hit" : "miss"} key=product:${Math.round(r() * 9000)}`;
    return `${pick(r, ["GET /v1/products", "POST /v1/quote", "GET /v1/orders/:id", "POST /v1/cart/items", "GET /v1/stock"])} 200 ${ms}ms`;
  }
  if (svc === "storefront") {
    if (lvl === "error") return `POST /checkout 504 ${(1.5 + r() * 0.6).toFixed(2)}s session=s_${hex(r, 6)}`;
    if (lvl === "warn") return `render slow ${ms}ms: /checkout waits on api /v1/quote`;
    if (lvl === "debug") return `revalidate /c/${pick(r, ["outdoor", "boots", "tents", "sale"])} in ${Math.round(r() * 30)}ms`;
    return `GET /p/${pick(r, ["trail-boot-41", "rain-shell-m", "camp-stove", "dry-bag-20"])} 200 ${ms}ms`;
  }
  if (svc === "worker") {
    if (lvl === "error") return `reconcile: batch ${99000 + Math.round(r() * 999)} failed: context deadline exceeded`;
    if (lvl === "warn") return `reconcile: retry ${1 + Math.floor(r() * 5)}/5 for batch ${99000 + Math.round(r() * 999)}, waiting 4s`;
    if (lvl === "debug") return `queue depth ${Math.round(r() * (bad ? 900 : 40))}`;
    return `reconcile: batch ${99000 + Math.round(r() * 999)} done in ${ms}ms`;
  }
  if (svc === "payments") {
    if (lvl === "error") return "quote: upstream api timed out after 2s";
    if (lvl === "warn") return `quote slow ${ms}ms waiting on api`;
    if (lvl === "debug") return `fx rate EUR/CZK cached for ${Math.round(r() * 60)}s`;
    return `quote ok currency=${pick(r, ["EUR", "CZK", "GBP"])} lines=${1 + Math.floor(r() * 5)} in ${ms}ms`;
  }
  if (svc === "auth") {
    if (lvl === "error") return "token: signing key fetch failed, using cached key";
    if (lvl === "warn") return `token issue slow ${ms}ms`;
    if (lvl === "debug") return `session refresh user=u_${hex(r, 5)}`;
    return `token issued client=${pick(r, ["storefront", "admin", "mobile"])} in ${Math.round(r() * 40 + 10)}ms`;
  }
  if (lvl === "error") return "canceling statement due to statement timeout";
  if (lvl === "warn" || bad) return `duration: ${1200 + Math.round(r() * 900)} ms  statement: SELECT * FROM orders WHERE customer_ref = $1`;
  return `checkpoint complete: wrote ${Math.round(r() * 900)} buffers`;
}

function lineAt(r: () => number, id: number, t: number): Line {
  const bad = t >= ONSET;
  const x = r();
  const lvl: Lvl = bad ? (x < 0.09 ? "error" : x < 0.23 ? "warn" : x < 0.33 ? "debug" : "info") : x < 0.003 ? "error" : x < 0.033 ? "warn" : x < 0.15 ? "debug" : "info";
  let y = r();
  let svc = "api";
  for (const [s, w] of svcWeight) {
    if ((y -= w) <= 0) {
      svc = s;
      break;
    }
  }
  if (bad && lvl === "error" && r() < 0.7) svc = "api";
  return { id, t, lvl, svc, host: pick(r, hostsOf[svc]!), msg: message(r, svc, lvl, bad), trace: hex(r, 16) };
}

function generate() {
  const r = rng(4242);
  const out: Line[] = [];
  let t = T_FROM;
  let id = 0;
  while (t < T_TO) {
    out.push(lineAt(r, id++, t));
    t += (-Math.log(1 - r()) / (t >= ONSET ? 1.45 : 0.85)) * 1;
  }
  return out.reverse();
}
const BASE = generate();

const ts = (t: number) => {
  const s = Math.floor(t);
  const ms = Math.floor((t - s) * 1000);
  return `${String(Math.floor(s / 3600)).padStart(2, "0")}:${String(Math.floor((s % 3600) / 60)).padStart(2, "0")}:${String(s % 60).padStart(2, "0")}.${String(ms).padStart(3, "0")}`;
};
const hms = (t: number) => ts(t).slice(0, 5);

// ---------- screen ----------
type Facet = "lvl" | "svc" | "host";
const facetLabel: Record<Facet, string> = { lvl: "Level", svc: "Service", host: "Host" };
const ROW = 30;
const BINS = 60;

export function LogsPage() {
  const { live, setLive, toast } = useApp();
  const [extra, setExtra] = useState<Line[]>([]);
  const [q, setQ] = useState("");
  const [sel, setSel] = useState<Record<Facet, Set<string>>>({ lvl: new Set(), svc: new Set(), host: new Set() });
  const [win, setWin] = useState<[number, number] | null>(null);
  const [open, setOpen] = useState<Line | null>(null);
  const [facetsOpen, setFacetsOpen] = useState(false);

  // live tail: a new line every so often while Live is on
  const gen = useRef(rng(777));
  useEffect(() => {
    if (!live) return;
    const id = window.setInterval(() => {
      setExtra((x) => {
        const last = x[0]?.t ?? T_TO;
        return [lineAt(gen.current, 100000 + x.length, last + 0.2 + gen.current() * 1.2), ...x].slice(0, 400);
      });
    }, 1400);
    return () => clearInterval(id);
  }, [live]);

  const all = useMemo(() => [...extra, ...BASE], [extra]);
  const needle = q.trim().toLowerCase();
  const passes = (l: Line, skip?: Facet | "time") =>
    (skip === "lvl" || sel.lvl.size === 0 || sel.lvl.has(l.lvl)) &&
    (skip === "svc" || sel.svc.size === 0 || sel.svc.has(l.svc)) &&
    (skip === "host" || sel.host.size === 0 || sel.host.has(l.host)) &&
    (skip === "time" || !win || (l.t >= win[0] && l.t <= win[1])) &&
    (!needle || l.msg.toLowerCase().includes(needle));

  const list = useMemo(() => all.filter((l) => passes(l)), [all, sel, win, needle]); // eslint-disable-line react-hooks/exhaustive-deps
  const facets = useMemo(() => {
    const f = {} as Record<Facet, [string, number][]>;
    for (const k of ["lvl", "svc", "host"] as Facet[]) {
      const m = new Map<string, number>();
      for (const l of all) if (passes(l, k)) m.set(l[k], (m.get(l[k]) ?? 0) + 1);
      const keys = k === "lvl" ? LEVELS : [...new Set(all.map((l) => l[k]))].sort();
      f[k] = keys.map((v) => [v, m.get(v) ?? 0]);
    }
    return f;
  }, [all, sel, win, needle]); // eslint-disable-line react-hooks/exhaustive-deps
  const hist = useMemo(() => {
    const bins = Array.from({ length: BINS }, () => ({ error: 0, warn: 0, info: 0, debug: 0 }));
    for (const l of all) if (passes(l, "time")) bins[clamp(Math.floor((l.t - T_FROM) / 60), 0, BINS - 1)]![l.lvl]++;
    return bins;
  }, [all, sel, needle]); // eslint-disable-line react-hooks/exhaustive-deps

  const toggle = (k: Facet, v: string) =>
    setSel((s) => {
      const n = new Set(s[k]);
      if (n.has(v)) n.delete(v);
      else n.add(v);
      return { ...s, [k]: n };
    });
  const chips = (Object.keys(sel) as Facet[]).flatMap((k) => [...sel[k]].map((v) => ({ k, v })));
  // the headline describes the hour, not the current filter
  const errsBefore = Math.round(BASE.filter((l) => l.lvl === "error" && l.t < ONSET).length / 16);
  const errsAfter = Math.round(BASE.filter((l) => l.lvl === "error" && l.t >= ONSET).length / 44);

  return (
    <div className="page">
      <SampleNote module="logs" />
      <div className="ph">
        <div>
          <h1>Logs</h1>
          <p>OTLP, Loki push, syslog and container logs in one search. Errors went from {errsBefore || "under 1"} a minute to {errsAfter} a minute at 14:02; most say "context deadline exceeded".</p>
        </div>
        <span className="grow" />
        <button
          type="button"
          className="btn"
          onClick={() => {
            setQ("deadline exceeded");
            setSel({ lvl: new Set(["error"]), svc: new Set(), host: new Set() });
          }}
        >
          Show those errors
        </button>
        <button type="button" className="btn" onClick={() => setLive(!live)} aria-pressed={!live}>
          {live ? <IconPlayerPause size={15} /> : <IconPlayerPlay size={15} />}
          {live ? "Pause tail" : "Resume tail"}
        </button>
      </div>

      <div className="logq">
        <IconSearch size={16} />
        <input value={q} onChange={(e) => setQ(e.target.value)} placeholder='Search messages, for example "deadline" or customer_ref' aria-label="Search log messages" />
        {q && (
          <button type="button" className="icon-btn" aria-label="Clear search" onClick={() => setQ("")}>
            <IconX size={14} />
          </button>
        )}
        <span className="sub nowrap logq-n">
          {fmt(list.length)} of {fmt(all.length)}
        </span>
      </div>

      {(chips.length > 0 || win || needle) && (
        <div style={{ display: "flex", flexWrap: "wrap", gap: 6, marginTop: -8 }}>
          {chips.map(({ k, v }) => (
            <span className="chip" key={k + v}>
              <span className="muted">{facetLabel[k]}</span> {v}
              <button type="button" aria-label={`Remove ${facetLabel[k]} ${v}`} onClick={() => toggle(k, v)}>
                <IconX size={12} />
              </button>
            </span>
          ))}
          {win && (
            <span className="chip">
              <span className="muted">Time</span> {hms(win[0])} to {hms(win[1])}
              <button type="button" aria-label="Clear time range" onClick={() => setWin(null)}>
                <IconX size={12} />
              </button>
            </span>
          )}
          <button type="button" className="btn sm ghost" onClick={() => { setSel({ lvl: new Set(), svc: new Set(), host: new Set() }); setWin(null); setQ(""); }}>
            Clear all
          </button>
        </div>
      )}

      <div className="logs-grid">
        <aside className="card logs-aside" data-open={facetsOpen}>
          <button type="button" className="btn sm logs-ftoggle" onClick={() => setFacetsOpen((v) => !v)} aria-expanded={facetsOpen}>
            <IconAdjustmentsHorizontal size={14} />
            Filters{chips.length ? ` (${chips.length})` : ""}
          </button>
          <div className="facets">
            {(Object.keys(facets) as Facet[]).map((k) => {
              const max = Math.max(1, ...facets[k].map((v) => v[1]));
              return (
                <fieldset key={k} className="facet">
                  <legend className="sub">{facetLabel[k]}</legend>
                  {facets[k].map(([v, n]) => (
                    <label key={v} className="facet-row" data-zero={n === 0 || undefined}>
                      <input type="checkbox" checked={sel[k].has(v)} onChange={() => toggle(k, v)} />
                      <span className="facet-bar">
                        <i style={{ width: `${(n / max) * 100}%`, background: k === "lvl" && (v === "error" || v === "warn") ? `color-mix(in srgb, ${lvlColor[v as Lvl]} 24%, transparent)` : undefined }} />
                        <span>{v}</span>
                      </span>
                      <span className="sub">{fmt(n)}</span>
                    </label>
                  ))}
                </fieldset>
              );
            })}
          </div>
        </aside>

        <section className="card" style={{ overflow: "hidden" }}>
          <Histogram bins={hist} win={win} onWin={setWin} />
          <LogList list={list} needle={needle} onOpen={setOpen} openId={open?.id ?? null} live={live} />
        </section>
      </div>

      <Drawer open={!!open} onClose={() => setOpen(null)} label="Log line">
        {open && (
          <div className="insp">
            <div className="insp-top">
              <span className="sub" style={{ flex: 1 }}>Log line</span>
              <button type="button" className="icon-btn" aria-label="Close" onClick={() => setOpen(null)}>
                <IconX size={16} />
              </button>
            </div>
            <div>
              <div style={{ display: "flex", alignItems: "center", gap: 8, marginBottom: 8 }}>
                <span className="lvl" style={{ color: lvlColor[open.lvl] }}>
                  <i style={{ background: lvlColor[open.lvl] }} />
                  {open.lvl}
                </span>
                <span className="mono muted">{ts(open.t)}</span>
              </div>
              <p className="mono" style={{ margin: 0, fontSize: 14, lineHeight: 1.55, overflowWrap: "anywhere" }}>{open.msg}</p>
            </div>
            <dl className="facts">
              {(
                [
                  ["service.name", open.svc],
                  ["host.name", open.host],
                  ["service.version", open.svc === "api" || open.svc === "worker" ? "2.14.0" : open.svc === "storefront" ? "5.3.1" : open.svc === "payments" ? "1.8.2" : "-"],
                  ["trace_id", open.trace],
                  ["k8s.pod.name", open.svc === "api" ? (open.host === "app-1" ? "api-7d9f8-9qd2m" : open.host === "app-2" ? "api-7d9f8-2xk4q" : "api-7d9f8-q3r8d") : "-"],
                  ["deployment.environment", "prod"],
                ] as const
              ).map(([k, v]) => (
                <div key={k}>
                  <dt className="mono">{k}</dt>
                  <dd className="mono" style={{ fontSize: 12.5 }}>{v}</dd>
                </div>
              ))}
            </dl>
            <div className="insp-actions">
              <Link className="btn pri" to="/traces">
                <IconRoute size={15} />
                Open trace
              </Link>
              <button
                type="button"
                className="btn"
                onClick={() => {
                  setWin([open.t - 30, open.t + 30]);
                  setQ("");
                  setSel({ lvl: new Set(), svc: new Set(), host: new Set([open.host]) });
                  setOpen(null);
                  toast(`Showing a minute of ${open.host} around ${hms(open.t)}`);
                }}
              >
                Lines around it on {open.host}
              </button>
            </div>
          </div>
        )}
      </Drawer>
    </div>
  );
}

function Histogram({ bins, win, onWin }: { bins: Record<Lvl, number>[]; win: [number, number] | null; onWin: (w: [number, number] | null) => void }) {
  const [ref, w] = useWidth<HTMLDivElement>(700);
  const [drag, setDrag] = useState<[number, number] | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const h = 76;
  const bw = w / BINS;
  const max = Math.max(1, ...bins.map((b) => b.error + b.warn + b.info + b.debug));
  const at = (e: React.PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    return clamp(Math.floor(((e.clientX - r.left) / r.width) * BINS), 0, BINS - 1);
  };
  const sel = drag ? [Math.min(...drag), Math.max(...drag)] : win ? [Math.floor((win[0] - T_FROM) / 60), Math.floor((win[1] - T_FROM) / 60)] : null;
  const b = hover !== null ? bins[hover]! : null;
  return (
    <div className="histo">
      <div ref={ref} style={{ position: "relative" }}>
      <svg
        width={w}
        height={h + 20}
        role="img"
        aria-label="Log lines per minute by level. Drag across to filter by time."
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
          if (drag) {
            const [a, c] = [Math.min(...drag), Math.max(...drag)];
            onWin(a === c && win ? null : [T_FROM + a * 60, T_FROM + c * 60 + 59.999]);
          }
          setDrag(null);
        }}
        onPointerLeave={() => setHover(null)}
        onDoubleClick={() => onWin(null)}
      >
        {bins.map((b, i) => {
          let y = h;
          const inSel = !sel || (i >= sel[0]! && i <= sel[1]!);
          return (
            <g key={i} opacity={inSel ? 1 : 0.3}>
              {(["debug", "info", "warn", "error"] as Lvl[]).map((l) => {
                const hh = (b[l] / max) * h;
                y -= hh;
                return hh > 0 ? <rect key={l} x={i * bw + 1} y={y} width={Math.max(1, bw - 2)} height={hh} fill={l === "info" || l === "debug" ? (l === "info" ? "var(--line-3)" : "var(--line-2)") : lvlColor[l]} /> : null;
              })}
            </g>
          );
        })}
        {sel && <rect x={sel[0]! * bw} y={0} width={(sel[1]! - sel[0]! + 1) * bw} height={h} fill="none" stroke="var(--text-3)" strokeDasharray="3 3" rx="3" />}
        <line x1={0} x2={w} y1={h + 0.5} y2={h + 0.5} stroke="var(--line-2)" />
        <g className="axis">
          {[0, 15, 30, 45].map((m) => (
            <text key={m} x={m * bw} y={h + 15} textAnchor={m ? "middle" : "start"}>
              {hms(T_FROM + m * 60)}
            </text>
          ))}
          <text x={w} y={h + 15} textAnchor="end" style={{ fill: "var(--text)" }}>
            now
          </text>
        </g>
      </svg>
      {b && hover !== null && !drag && (
        <div className="tip" style={{ left: clamp(hover * bw + 12, 0, w - 200), top: 4, minWidth: 170 }}>
          <div className="tip-h">{hms(T_FROM + hover * 60)} to {hms(T_FROM + hover * 60 + 60)}</div>
          {LEVELS.map((l) => (
            <div className="tip-r" key={l}>
              <span className="key" style={{ background: l === "info" ? "var(--line-3)" : l === "debug" ? "var(--line-2)" : lvlColor[l] }} />
              <span className="dim">{l}</span>
              <b>{b[l]}</b>
            </div>
          ))}
          <div className="sub" style={{ marginTop: 4 }}>Drag across bars to filter by time</div>
        </div>
      )}
      </div>
    </div>
  );
}

function Hl({ text, needle }: { text: string; needle: string }) {
  if (!needle) return <>{text}</>;
  const out: ReactNode[] = [];
  const low = text.toLowerCase();
  let i = 0;
  let k = 0;
  while (i < text.length) {
    const j = low.indexOf(needle, i);
    if (j < 0) {
      out.push(text.slice(i));
      break;
    }
    if (j > i) out.push(text.slice(i, j));
    out.push(
      <mark className="hit" key={k++}>
        {text.slice(j, j + needle.length)}
      </mark>,
    );
    i = j + needle.length;
  }
  return <>{out}</>;
}

/** Only the rows in view are in the page, so 4,000 lines scroll like 40. */
function LogList({ list, needle, onOpen, openId, live }: { list: Line[]; needle: string; onOpen: (l: Line) => void; openId: number | null; live: boolean }) {
  const box = useRef<HTMLDivElement>(null);
  const [top, setTop] = useState(0);
  const [vh, setVh] = useState(540);
  const firstId = useRef<number | null>(null);

  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setVh(el.clientHeight));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);

  // new lines arrive at the top; if the reader has scrolled down, keep their lines still
  useLayoutEffect(() => {
    const el = box.current;
    const prev = firstId.current;
    if (el && prev !== null && list[0] && list[0].id !== prev) {
      const at = list.findIndex((l) => l.id === prev);
      if (at > 0 && el.scrollTop > 0) el.scrollTop += at * ROW;
    }
    firstId.current = list[0]?.id ?? null;
  }, [list]);

  const first = Math.max(0, Math.floor(top / ROW) - 10);
  const last = Math.min(list.length, Math.ceil((top + vh) / ROW) + 10);

  return (
    <div className="vlist" ref={box} onScroll={(e) => setTop(e.currentTarget.scrollTop)} aria-label={`${list.length} log lines, newest first`}>
      <div style={{ height: Math.max(list.length * ROW, 1), position: "relative" }}>
        {list.slice(first, last).map((l, k) => (
          <button
            type="button"
            key={l.id}
            className={live && first + k === 0 && l.id >= 100000 ? "lrow fresh" : "lrow"}
            aria-expanded={openId === l.id}
            style={{ top: (first + k) * ROW, height: ROW }}
            onClick={() => onOpen(l)}
          >
            <span className="muted">{ts(l.t).slice(0, 8)}</span>
            <span className="lvl" style={{ color: lvlColor[l.lvl] }}>
              <i style={{ background: lvlColor[l.lvl] }} />
              {l.lvl}
            </span>
            <span className="dim l-svc">{l.svc}</span>
            <span className="muted l-host">{l.host}</span>
            <span className="lmsg">
              <Hl text={l.msg} needle={needle} />
            </span>
          </button>
        ))}
        {list.length === 0 && <p className="pal-empty">No lines match. Remove a filter or clear the search.</p>}
      </div>
    </div>
  );
}

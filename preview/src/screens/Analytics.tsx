import { IconPlayerPlay } from "@tabler/icons-react";
import { useState } from "react";
import { areaPath, clamp, dayLabel, extent, fmt, linePath, walk } from "../lib";
import { Card, Pennant, type Status } from "../ui/kit";
import { SortTh, useSort } from "../ui/sort";
import { useWidth } from "../ui/useWidth";

const days = 30;
const visitors = walk(days, 31, 5200, 900, 0.6).map((v, i) => v + i * 40 + (i % 7 >= 5 ? -900 : 0));
const lastWeek = walk(days, 77, 4900, 800, 0.6).map((v, i) => v + i * 30 + (i % 7 >= 5 ? -850 : 0));

const funnel = [
  { step: "Viewed a product", n: 12400 },
  { step: "Added to cart", n: 3980 },
  { step: "Started checkout", n: 1420 },
  { step: "Paid", n: 384, hot: true },
];

const vitals: { k: string; v: string; s: Status; note: string }[] = [
  { k: "Largest paint", v: "2.1 s", s: "up", note: "Good, under 2.5 s" },
  { k: "Interaction delay", v: "180 ms", s: "up", note: "Good, under 200 ms" },
  { k: "Layout shift", v: "0.04", s: "up", note: "Good, under 0.1" },
  { k: "Checkout response", v: "1.9 s", s: "down", note: "Was 0.4 s yesterday" },
];

const pages = (
  [
    ["/", 41200, 38],
    ["/product/[slug]", 28400, 51],
    ["/c/[category]", 17900, 44],
    ["/search", 11800, 33],
    ["/cart", 9100, 24],
    ["/checkout", 4300, 71],
    ["/account", 3900, 19],
    ["/help", 2100, 57],
  ] as const
).map(([page, views, bounce]) => ({ page, views, bounce }));

function Trend() {
  const [ref, w] = useWidth<HTMLDivElement>(800);
  const [hi_, setHi] = useState<number | null>(null);
  const h = 282;
  const gutter = 92; // series are named at their line ends, in this gutter
  const cw = Math.max(200, w - gutter);
  const [lo, hi] = extent([...visitors, ...lastWeek, 2000], 0.1);
  const x = (i: number) => (i / (days - 1)) * cw;
  const yv = (v: number) => h - ((v - lo) / (hi - lo)) * h;
  let yA = yv(visitors[days - 1]!);
  let yB = yv(lastWeek[days - 1]!);
  if (Math.abs(yA - yB) < 16) [yA, yB] = yA <= yB ? [yA - 8, yB + 8] : [yA + 8, yB - 8];
  const i = hi_;
  return (
    <div ref={ref} className="chart" style={{ position: "relative" }}>
      <svg
        width={w}
        height={h + 24}
        role="img"
        aria-label="Visitors per day, last 30 days, compared with the 30 days before"
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setHi(clamp(Math.round(((e.clientX - r.left) / cw) * (days - 1)), 0, days - 1));
        }}
        onPointerLeave={() => setHi(null)}
        style={{ touchAction: "pan-y" }}
      >
        <defs>
          <linearGradient id="vis" x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor="var(--d1)" stopOpacity="0.35" />
            <stop offset="1" stopColor="var(--d1)" stopOpacity="0" />
          </linearGradient>
        </defs>
        {[0.25, 0.5, 0.75].map((f) => (
          <line key={f} x1={0} x2={cw} y1={h * f} y2={h * f} stroke="var(--line)" />
        ))}
        <path d={linePath(lastWeek, cw, h, lo, hi)} fill="none" stroke="var(--text-3)" strokeWidth="1.5" strokeDasharray="4 4" />
        <path d={areaPath(visitors, cw, h, lo, hi)} fill="url(#vis)" />
        <path d={linePath(visitors, cw, h, lo, hi)} fill="none" stroke="var(--d1)" strokeWidth="2" strokeLinejoin="round" />
        <line x1={x(days - 1)} x2={x(days - 1)} y1={0} y2={h} stroke="var(--red)" strokeDasharray="2 3" />
        <text x={x(days - 1) - 8} y={14} textAnchor="end" className="lbl" style={{ fill: "var(--red)" }}>Incident 142</text>
        <circle cx={cw} cy={yv(visitors[days - 1]!)} r="4" fill="var(--d1)" stroke="var(--raise)" strokeWidth="2" />
        <text x={cw + 10} y={yA + 4} className="lbl" style={{ fill: "var(--text)", fontWeight: 600 }}>This month</text>
        <text x={cw + 10} y={yB + 4} className="lbl">Month before</text>
        {i !== null && (
          <g pointerEvents="none">
            <line x1={x(i)} x2={x(i)} y1={0} y2={h} stroke="var(--text-2)" />
            <circle cx={x(i)} cy={yv(lastWeek[i]!)} r="3.5" fill="var(--text-3)" stroke="var(--raise)" strokeWidth="2" />
            <circle cx={x(i)} cy={yv(visitors[i]!)} r="4" fill="var(--d1)" stroke="var(--raise)" strokeWidth="2" />
          </g>
        )}
        <g className="axis">
          {["Nov 20", "Nov 27", "Dec 4", "Dec 11", "Dec 19"].map((d, i) =>
            cw < 360 && i % 2 === 1 ? null : (
              <text key={d} x={(i / 4) * cw} y={h + 18} textAnchor={i === 0 ? "start" : i === 4 ? "end" : "middle"}>{d}</text>
            ),
          )}
        </g>
      </svg>
      {i !== null && (
        <div className="tip" style={{ left: x(i) + 230 > w ? Math.max(0, x(i) - 230) : x(i) + 14, top: 8, minWidth: 200 }}>
          <div className="tip-h">
            {i === days - 1 ? "Today" : dayLabel(-(days - 1 - i) * 1440)}
            {i % 7 >= 5 ? ", weekend" : ""}
          </div>
          <div className="tip-r">
            <span className="key" style={{ background: "var(--d1)" }} />
            <span className="dim">This month</span>
            <b>{fmt(visitors[i]!)}</b>
          </div>
          <div className="tip-r">
            <span className="key" style={{ background: "var(--text-3)" }} />
            <span className="dim">Month before</span>
            <b>{fmt(lastWeek[i]!)}</b>
          </div>
          <div className="sub" style={{ marginTop: 4 }}>
            {visitors[i]! >= lastWeek[i]! ? "Up" : "Down"} {Math.abs(Math.round((visitors[i]! / lastWeek[i]! - 1) * 100))}% on the same day a month before
          </div>
        </div>
      )}
    </div>
  );
}

function TopPages() {
  const { sorted, sort, toggle } = useSort(pages, { key: "views", dir: -1 }, (r, k) => (k === "page" ? r.page : k === "bounce" ? r.bounce : r.views));
  return (
    <div className="tw">
      <table className="t">
        <thead>
          <tr>
            <SortTh k="page" sort={sort} toggle={toggle} first={1} style={{ width: "46%" }}>Page</SortTh>
            <SortTh k="views" sort={sort} toggle={toggle} className="r" style={{ width: "22%" }}>Views</SortTh>
            <SortTh k="bounce" sort={sort} toggle={toggle} style={{ width: "32%" }}>Bounce</SortTh>
          </tr>
        </thead>
        <tbody>
          {sorted.map(({ page, views, bounce }) => (
            <tr key={page}>
              <th scope="row" className="mono">{page}</th>
              <td className="r">{views.toLocaleString("en-US")}</td>
              <td>
                <span style={{ display: "flex", alignItems: "center", gap: 10 }}>
                  <span style={{ flex: 1, height: 6, borderRadius: 3, background: "var(--raise-3)", overflow: "hidden" }}>
                    <i style={{ display: "block", height: "100%", width: `${bounce}%`, background: bounce > 60 ? "var(--amber)" : "var(--d3)" }} />
                  </span>
                  <span className="sub" style={{ width: 32 }}>{bounce}%</span>
                </span>
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function Analytics() {
  const top = funnel[0]!.n;
  return (
    <div className="page" style={{ gap: 18 }}>
      <div className="ph">
        <div>
          <h1>Analytics</h1>
          <p>posthog-js sends here unchanged. Visitors are up 6% this month; checkout conversion fell today.</p>
        </div>
      </div>

      <div className="split" style={{ display: "grid", gridTemplateColumns: "minmax(0,1.5fr) minmax(0,1fr)", gap: 18, alignItems: "start" }}>
        <Card title="Visitors per day" action={<span className="sub">174,820 in 30 days</span>}>
          <Trend />
        </Card>

        <Card title="Checkout funnel, today">
          <div style={{ display: "grid", gap: 12 }}>
            {funnel.map((f, i) => {
              const prev = i ? funnel[i - 1]!.n : f.n;
              return (
                <div key={f.step}>
                  <div style={{ display: "flex", justifyContent: "space-between", fontSize: 13, marginBottom: 6 }}>
                    <span>{f.step}</span>
                    <span>
                      <b style={{ fontWeight: 600 }}>{f.n.toLocaleString("en-US")}</b>
                      {i > 0 && <span className={f.hot ? "down" : "muted"} style={{ marginLeft: 8 }}>{Math.round((f.n / prev) * 100)}% of previous</span>}
                    </span>
                  </div>
                  <div style={{ height: 30, borderRadius: 7, background: "var(--raise-2)", overflow: "hidden" }}>
                    <i style={{ display: "block", height: "100%", width: `${(f.n / top) * 100}%`, borderRadius: 7, background: f.hot ? "var(--red)" : "var(--d1)", opacity: f.hot ? 0.9 : 1 - i * 0.15 }} />
                  </div>
                </div>
              );
            })}
          </div>
          <a className="btn" href="#replays" style={{ marginTop: 16 }}>
            <IconPlayerPlay size={15} />
            Watch 42 sessions that left at payment
          </a>
        </Card>
      </div>

      <div className="split" style={{ display: "grid", gridTemplateColumns: "minmax(0,1fr) minmax(0,1fr)", gap: 18 }}>
        <Card title="Web vitals, last 24 hours">
          <div style={{ display: "grid", gridTemplateColumns: "repeat(2, minmax(0,1fr))", gap: 10 }}>
            {vitals.map((v) => (
              <div key={v.k} style={{ padding: 14, borderRadius: 10, background: "var(--raise-2)", border: "1px solid var(--line)" }}>
                <div className="sub" style={{ display: "flex", alignItems: "center", gap: 6 }}><Pennant status={v.s} size={12} />{v.k}</div>
                <div style={{ fontSize: 24, fontWeight: 600, letterSpacing: "-0.03em", marginTop: 4, color: v.s === "down" ? "var(--red)" : undefined }}>{v.v}</div>
                <div className="sub">{v.note}</div>
              </div>
            ))}
          </div>
        </Card>
        <Card title="Top pages" pad={false}>
          <TopPages />
        </Card>
      </div>
    </div>
  );
}

import { IconArrowUpRight, IconCheck, IconX } from "@tabler/icons-react";
import logo from "../assets/logo-dark.svg";
import { hostRows } from "../entities";
import { linePath, seq, walk } from "../lib";
import { Mark, Meter, Pennant, Seg, Spark, StatusPill, Strip, type Status } from "../ui/kit";

const states: { s: Status; name: string; word: string; note: string }[] = [
  { s: "up", name: "Flying", word: "Up", note: "Passing, valid, far from expiry" },
  { s: "warn", name: "Dipped", word: "Degraded", note: "Slow, retrying, inside a warning threshold" },
  { s: "down", name: "Hanging", word: "Down", note: "Failing, expired, breaching" },
  { s: "off", name: "Lowered", word: "Paused", note: "Not checked, maintenance, no data" },
];

const swatches: { name: string; hex: string; role: string; ink?: boolean }[] = [
  { name: "Void", hex: "#050706", role: "Frame around the app" },
  { name: "Ground", hex: "#0A0D0B", role: "Page" },
  { name: "Raised", hex: "#101411", role: "Cards, tables" },
  { name: "Line", hex: "#252D27", role: "Borders, rules" },
  { name: "Text", hex: "#EEF3EF", role: "Primary text, 16.5:1", ink: true },
  { name: "Text, muted", hex: "#8A958D", role: "Labels, 6.0:1" },
  { name: "Pennant", hex: "#22C55E", role: "Brand and healthy", ink: true },
  { name: "Pennant, lit", hex: "#4ADE80", role: "Hover, active icons", ink: true },
  { name: "Amber", hex: "#F7B32B", role: "Degraded", ink: true },
  { name: "Red", hex: "#FF5A52", role: "Down" },
];

const data = [
  ["#4A86EC", "Data 1"],
  ["#D35FA0", "Data 2"],
  ["#8F6BE8", "Data 3"],
  ["#1E9FB5", "Data 4"],
];

const voice = [
  { good: "Checkout has been slow since api 2.14.0 shipped at 13:58.", bad: "Anomaly detected in service performance metrics." },
  { good: "Resolve incident. Then: Incident resolved.", bad: "Submit. Then: Success!" },
  { good: "db-1 stopped reporting at 14:01. Check the agent on that host.", bad: "Oops, something went wrong." },
];

export function Brand() {
  return (
    <div className="page" style={{ gap: 20 }}>
      <section className="card" style={{ overflow: "hidden", minHeight: 360, display: "grid", alignItems: "center" }}>
        <div className="brand-art" aria-hidden="true">
          <svg viewBox="0 0 48 48" width="300" height="300">
            <defs>
              <linearGradient id="bp" x1="0" x2="1" y1="0" y2="0">
                <stop offset="0" stopColor="#4ade80" />
                <stop offset="1" stopColor="#22c55e" />
              </linearGradient>
              <linearGradient id="bm" x1="0" x2="0" y1="0" y2="1">
                <stop offset="0" stopColor="#3a453c" />
                <stop offset="1" stopColor="#1b211c" />
              </linearGradient>
            </defs>
            <path className="pn-wave" d="M24 5 Q34 3 42 8 Q34 13 24 16 Z" fill="url(#bp)" />
            <rect x="21" y="3" width="6" height="41" rx="3" fill="url(#bm)" />
            <path d="M10 20 H38 L34.5 32 H13.5 Z" fill="url(#bm)" />
          </svg>
        </div>
        <div style={{ padding: "48px 44px", position: "relative", maxWidth: 640 }}>
          <img src={logo} alt="crowsnest" style={{ height: 44, display: "block" }} />
          <h1 style={{ margin: "36px 0 0", fontSize: 46, lineHeight: 1.04, fontWeight: 600, letterSpacing: "-0.045em" }}>The pennant is the brand.</h1>
          <p style={{ margin: "16px 0 0", fontSize: 17, color: "var(--text-2)", maxWidth: 520 }}>
            It flies when everything is up, dips when something is slow, and hangs when something is down. Everything around it stays near black, so the one green thing on screen is the thing that matters.
          </p>
        </div>
      </section>

      <section style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(210px, 1fr))", gap: 14 }}>
        {states.map((st) => (
          <div key={st.s} className="card" style={{ padding: 20 }}>
            <div style={{ height: 120, display: "grid", placeItems: "center", borderRadius: 10, background: "var(--bg)", border: "1px solid var(--line)" }}>
              <Pennant status={st.s} size={64} />
            </div>
            <div style={{ display: "flex", alignItems: "center", gap: 8, marginTop: 14 }}>
              <b style={{ fontWeight: 600, fontSize: 15 }}>{st.name}</b>
              <span className="sub" style={{ marginLeft: "auto" }}>reads as</span>
              <StatusPill status={st.s}>{st.word}</StatusPill>
            </div>
            <p className="sub" style={{ margin: "6px 0 0" }}>{st.note}</p>
          </div>
        ))}
      </section>
      <p className="dim" style={{ margin: "-6px 0 0", maxWidth: 760 }}>
        Colour and angle both carry the state, so the pennant reads in any colour vision, in grayscale and at 12 px. It replaces status dots everywhere: tables, the sidebar, charts, the browser tab.
      </p>

      <div className="split" style={{ display: "grid", gridTemplateColumns: "minmax(0,1.4fr) minmax(0,1fr)", gap: 20, alignItems: "start" }}>
        <section className="card" style={{ padding: 20 }}>
          <h2 style={{ margin: "0 0 4px", fontSize: 15, fontWeight: 600 }}>Colour</h2>
          <p className="sub" style={{ margin: "0 0 16px" }}>Green means healthy, and it means us. Nothing else on screen is that saturated.</p>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fill, minmax(104px, 1fr))", gap: 10 }}>
            {swatches.map((sw) => (
              <div key={sw.hex}>
                <div style={{ height: 64, borderRadius: 10, background: sw.hex, border: "1px solid var(--line-2)", display: "flex", alignItems: "flex-end", padding: 8 }}>
                  <span className="mono" style={{ fontSize: 11, color: sw.ink ? "#03140a" : "#eef3ef" }}>{sw.hex}</span>
                </div>
                <div style={{ fontSize: 13, fontWeight: 550, marginTop: 6 }}>{sw.name}</div>
                <div className="sub">{sw.role}</div>
              </div>
            ))}
          </div>
          <div style={{ display: "flex", gap: 10, marginTop: 18, alignItems: "center", flexWrap: "wrap" }}>
            <span className="sub" style={{ marginRight: 4 }}>Data series, never status:</span>
            {data.map(([hex, n]) => (
              <span key={hex} style={{ display: "flex", alignItems: "center", gap: 6, fontSize: 12.5 }}>
                <span style={{ width: 22, height: 14, borderRadius: 4, background: hex }} />
                {n}
              </span>
            ))}
          </div>
        </section>

        <section className="card" style={{ padding: 20 }}>
          <h2 style={{ margin: "0 0 14px", fontSize: 15, fontWeight: 600 }}>Type</h2>
          <div style={{ fontSize: 38, fontWeight: 600, letterSpacing: "-0.035em", lineHeight: 1.05 }}>Checkout is slow</div>
          <div className="sub" style={{ marginTop: 6 }}>Geist 600, 38 px, tracking -3.5%. Status headlines and page titles.</div>
          <p style={{ margin: "16px 0 0", fontSize: 15, color: "var(--text-2)" }}>
            Geist 400 for reading. Sentence case everywhere, numbers in tabular figures so columns line up: 1,204 events, 318 people.
          </p>
          <div className="mono" style={{ marginTop: 16, padding: "10px 12px", borderRadius: 8, background: "var(--bg)", border: "1px solid var(--line)", color: "var(--text-2)" }}>
            trace 7f3a9c41e2b0 db-1:5432 14:36:11.902
          </div>
          <div className="sub" style={{ marginTop: 6 }}>Geist Mono, only for data: queries, IDs, hosts, log lines.</div>
        </section>
      </div>

      <DataSection />

      <div className="split" style={{ display: "grid", gridTemplateColumns: "minmax(0,1fr) minmax(0,1fr)", gap: 20, alignItems: "start" }}>
        <section className="card" style={{ padding: 20 }}>
          <h2 style={{ margin: "0 0 14px", fontSize: 15, fontWeight: 600 }}>Components</h2>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center" }}>
            <button className="btn pri" type="button">Resolve incident<IconArrowUpRight size={15} /></button>
            <button className="btn" type="button">Post update</button>
            <button className="btn ghost" type="button">Cancel</button>
            <Seg items={["1h", "6h", "24h"]} value="6h" />
          </div>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap", alignItems: "center", marginTop: 14 }}>
            <StatusPill status="up" />
            <StatusPill status="warn" />
            <StatusPill status="down" />
            <span className="tag">api 2.14.0</span>
            <span className="tag">service:api</span>
          </div>
          <div style={{ display: "grid", gridTemplateColumns: "auto minmax(0,1fr)", gap: 16, alignItems: "center", marginTop: 18 }}>
            <Spark values={walk(40, 3, 10, 3)} w={140} h={30} color="var(--green)" fill />
            <Strip cells={"u".repeat(40) + "w" + "u".repeat(12) + "d" + "u".repeat(6)} />
            <span className="sub">CPU 64%</span>
            <Meter value={64} />
          </div>
        </section>

        <section className="card" style={{ padding: 20 }}>
          <h2 style={{ margin: "0 0 14px", fontSize: 15, fontWeight: 600 }}>In the browser tab</h2>
          <div style={{ display: "grid", gap: 8 }}>
            {(["up", "warn", "down"] as Status[]).map((s) => (
              <div key={s} style={{ display: "flex", alignItems: "center", gap: 10, height: 38, padding: "0 12px", borderRadius: "10px 10px 4px 4px", background: "var(--raise-2)", border: "1px solid var(--line-2)", maxWidth: 320 }}>
                <span style={{ color: "#eef3ef", display: "flex" }}><Mark size={18} status={s} /></span>
                <span style={{ fontSize: 13 }}>{s === "up" ? "crowsnest" : s === "warn" ? "(1) Checkout is slow" : "(2) api is down"}</span>
                <IconX size={13} className="muted" style={{ marginLeft: "auto" }} />
              </div>
            ))}
          </div>
          <p className="sub" style={{ margin: "12px 0 0" }}>The favicon's pennant follows the worst open state, so the tab says it before you look.</p>
        </section>
      </div>

      <section className="card" style={{ padding: 20 }}>
        <h2 style={{ margin: "0 0 14px", fontSize: 15, fontWeight: 600 }}>Voice</h2>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(240px, 1fr))", gap: 14 }}>
          {voice.map((v) => (
            <div key={v.good} style={{ display: "grid", gap: 8 }}>
              <div style={{ display: "flex", gap: 8, padding: 12, borderRadius: 10, background: "var(--green-wash)", border: "1px solid rgb(34 197 94 / 0.25)" }}>
                <IconCheck size={16} className="up" style={{ flex: "none", marginTop: 2 }} />
                <span>{v.good}</span>
              </div>
              <div style={{ display: "flex", gap: 8, padding: 12, borderRadius: 10, background: "var(--raise-2)", border: "1px solid var(--line-2)", color: "var(--text-3)" }}>
                <IconX size={16} style={{ flex: "none", marginTop: 2 }} />
                <span style={{ textDecoration: "line-through", textDecorationColor: "rgb(255 90 82 / 0.6)" }}>{v.bad}</span>
              </div>
            </div>
          ))}
        </div>
      </section>
    </div>
  );
}

const field = ["d", "w", "w", ...Array<string>(33).fill("u"), "o", ...Array<string>(9).fill("u")];
const lines = Array.from({ length: 16 }, (_, i) => walk(40, 70 + i, 20 + (i % 5) * 6, 6).map((v, k) => (i < 4 && k > 30 ? v + (4 - i) * 14 : v)));

/** How the product stays readable with thousands of things in it. */
function DataSection() {
  const demos: { title: string; body: string; art: React.ReactNode }[] = [
    {
      title: "Answer, then detail",
      body: "Each screen opens with one sentence and one chart. Details open in a side panel, so the page you were reading stays put.",
      art: (
        <div style={{ display: "grid", gridTemplateColumns: "minmax(0,1fr) 38%", gap: 6, height: "100%" }}>
          <div style={{ display: "grid", gap: 6, alignContent: "start" }}>
            <i className="demo-line" style={{ width: "80%", height: 10, background: "var(--text-2)" }} />
            <i className="demo-line" style={{ width: "95%" }} />
            <i className="demo-line" style={{ width: "60%" }} />
            <svg viewBox="0 0 100 30" style={{ width: "100%", height: 34, marginTop: 6 }} aria-hidden="true">
              <path d={linePath(walk(30, 3, 10, 3).map((v, k) => (k > 22 ? v + 12 : v)), 100, 30, 0, 30)} fill="none" stroke="var(--amber)" strokeWidth="1.6" />
            </svg>
          </div>
          <div style={{ borderRadius: 8, border: "1px solid var(--line-3)", background: "var(--raise-2)", padding: 8, display: "grid", gap: 5, alignContent: "start" }}>
            <i className="demo-line" style={{ width: "70%", background: "var(--text-2)" }} />
            <i className="demo-line" />
            <i className="demo-line" style={{ width: "50%" }} />
          </div>
        </div>
      ),
    },
    {
      title: "A field, not a list",
      body: "Everything watched is one pennant. Problems are written out by name; the hundred healthy things stay small and quiet.",
      art: (
        <div style={{ display: "flex", flexWrap: "wrap", gap: 3, alignContent: "start" }}>
          {field.map((c, i) =>
            c === "d" || c === "w" ? (
              <span key={i} className={`fl-chip ${c === "d" ? "down" : "warn"}`} style={{ height: 22, fontSize: 11, padding: "0 7px 0 5px", gap: 5 }}>
                <Pennant status={c === "d" ? "down" : "warn"} size={11} />
                {c === "d" ? "db-1" : i === 1 ? "app-1" : "app-2"}
              </span>
            ) : (
              <span key={i} className={`fl-cell ${c === "o" ? "off" : "up"}`} style={{ width: 22, height: 22, cursor: "default" }}>
                <Pennant status={c === "o" ? "off" : "up"} size={10} />
              </span>
            ),
          )}
        </div>
      ),
    },
    {
      title: "Many series as colour",
      body: "Eighteen hosts over six hours fit in one heatmap. One blue scale, brighter is busier, hatching where there is no data.",
      art: (
        <svg viewBox="0 0 120 72" preserveAspectRatio="none" style={{ width: "100%", height: "100%" }} aria-hidden="true">
          {hostRows.slice(0, 9).map((h, r) =>
            h.m.io.slice(-30).map((v, c) => <rect key={`${r}-${c}`} x={c * 4} y={r * 8} width={3.4} height={6.8} rx={0.8} fill={Number.isNaN(v) ? "var(--raise-3)" : seq(v / 40)} />),
          )}
        </svg>
      ),
    },
    {
      title: "Four in colour, the rest in grey",
      body: "A query can return forty series. The four that moved most get colour; the others stay grey so they give shape, not noise.",
      art: (
        <svg viewBox="0 0 120 72" preserveAspectRatio="none" style={{ width: "100%", height: "100%" }} aria-hidden="true">
          {lines.map((l, i) => (
            <path key={i} d={linePath(l, 120, 72, 0, 100)} fill="none" stroke={i < 4 ? `var(--d${i + 1})` : "var(--line-3)"} strokeWidth={i < 4 ? 1.6 : 0.9} vectorEffect="non-scaling-stroke" />
          ))}
        </svg>
      ),
    },
  ];
  return (
    <section className="card" style={{ padding: 20 }}>
      <h2 style={{ margin: "0 0 4px", fontSize: 15, fontWeight: 600 }}>Built for a lot of data</h2>
      <p className="sub" style={{ margin: "0 0 16px", maxWidth: 720 }}>
        Four habits keep a screen readable at 145 things or 14,000. One clock per page: hovering a time on any chart shows it everywhere, and dragging across a chart zooms it. Lists render only the rows in view.
      </p>
      <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(230px, 1fr))", gap: 14 }}>
        {demos.map((d) => (
          <div key={d.title} className="demo">
            <div className="demo-art">{d.art}</div>
            <b>{d.title}</b>
            <p className="sub">{d.body}</p>
          </div>
        ))}
      </div>
    </section>
  );
}

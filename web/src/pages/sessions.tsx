import { IconAlertTriangle, IconBug, IconClick, IconFile, IconInbox, IconPlayerPause, IconPlayerPlay, IconWorldUpload } from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { Link } from "react-router";

import { Card, Pennant, Seg, type Status } from "@/components/pennant/kit";
import { SampleNote } from "@/components/pennant/sample";
import { conversations, type Moment } from "@/sample/inbox";

type Session = { id: string; who: string; when: string; length: number; pages: number; device: string; errors: number; rage: number; reported?: string; moments: Moment[] };

const withMoments = conversations.filter((c) => c.session);
const sessions: Session[] = [
  ...withMoments.map((c) => ({
    id: c.session!.id,
    who: c.customer.name,
    when: c.at,
    length: 300,
    pages: c.session!.moments.filter((m) => m.kind === "page").length,
    device: c.session!.device,
    errors: c.session!.moments.filter((m) => m.kind === "error").length,
    rage: c.session!.moments.filter((m) => m.kind === "rage").length,
    reported: c.id,
    moments: c.session!.moments.map((m) => ({ ...m, t: 300 - m.t })),
  })),
  { id: "s-5a10", who: "Anonymous, Prague", when: "14:30", length: 410, pages: 6, device: "Chrome 131, Android", errors: 0, rage: 0, moments: [{ t: 10, kind: "page", label: "/" }, { t: 80, kind: "page", label: "/c/lighting" }, { t: 190, kind: "page", label: "/product/aria-lamp" }, { t: 260, kind: "click", label: "Add to cart" }, { t: 300, kind: "page", label: "/cart" }, { t: 380, kind: "page", label: "/c/outdoor" }] },
  { id: "s-49ee", who: "Lukas Bauer", when: "14:12", length: 520, pages: 9, device: "Safari 18, macOS", errors: 1, rage: 0, moments: [{ t: 20, kind: "page", label: "/" }, { t: 140, kind: "page", label: "/checkout" }, { t: 200, kind: "request", label: "POST /api/quote 2.1 s", bad: true }, { t: 330, kind: "error", label: "TypeError reading 'total'", bad: true }, { t: 480, kind: "page", label: "/cart" }] },
];

const vitals: { k: string; v: string; s: Status; note: string }[] = [
  { k: "Largest paint", v: "2.1 s", s: "up", note: "Good, under 2.5 s" },
  { k: "Interaction delay", v: "180 ms", s: "up", note: "Good, under 200 ms" },
  { k: "Layout shift", v: "0.04", s: "up", note: "Good, under 0.1" },
  { k: "Checkout response", v: "1.9 s", s: "down", note: "Was 0.4 s yesterday" },
];

const icon: Record<Moment["kind"], typeof IconClick> = { page: IconFile, click: IconClick, error: IconBug, request: IconWorldUpload, rage: IconAlertTriangle };

/** Sessions: replays and web vitals from the browser snippet. Inbox, Issues and Analytics link here. */
export function SessionsPage() {
  const [view, setView] = useState<"trouble" | "all">("trouble");
  const shown = sessions.filter((s) => view === "all" || s.errors > 0 || s.rage > 0);
  const [sel, setSel] = useState(sessions[0]!.id);
  const current = sessions.find((s) => s.id === sel) ?? shown[0]!;
  return (
    <div className="page">
      <SampleNote module="sessions" />
      <div className="ph">
        <div>
          <h1>Sessions</h1>
          <p>Replays from the browser snippet, with errors and slow requests marked. 3 of today's sessions with errors also wrote to the Inbox.</p>
        </div>
        <span className="grow" />
        <Seg label="Show" items={[{ value: "trouble", label: "With errors" }, { value: "all", label: "All" }]} value={view} onChange={setView} />
      </div>

      <div className="ses">
        <Card pad={false}>
          <ul className="ses-list">
            {shown.map((s) => (
              <li key={s.id}>
                <button type="button" className="ses-row" aria-current={s.id === current.id || undefined} onClick={() => setSel(s.id)}>
                  <Pennant status={s.errors ? "down" : s.rage ? "warn" : "up"} size={14} />
                  <span style={{ minWidth: 0 }}>
                    <b>{s.who}</b>
                    <span className="sub">
                      {s.when}, {Math.round(s.length / 60)} min, {s.pages} pages
                    </span>
                    {(s.errors > 0 || s.rage > 0 || s.reported) && (
                      <span className="ses-flags">
                        {s.errors > 0 && <span className="sla" data-s="down">{s.errors} {s.errors === 1 ? "error" : "errors"}</span>}
                        {s.rage > 0 && <span className="sla" data-s="warn">Rage clicks</span>}
                        {s.reported && (
                          <span className="sla">
                            <IconInbox size={12} />
                            Wrote in
                          </span>
                        )}
                      </span>
                    )}
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </Card>
        <Player key={current.id} s={current} />
      </div>

      <Card title="Web vitals, last 24 hours">
        <div className="vitals">
          {vitals.map((v) => (
            <div key={v.k} className="vital">
              <div className="sub" style={{ display: "flex", alignItems: "center", gap: 6 }}>
                <Pennant status={v.s} size={12} />
                {v.k}
              </div>
              <div className="vital-v" data-s={v.s}>{v.v}</div>
              <div className="sub">{v.note}</div>
            </div>
          ))}
        </div>
      </Card>
    </div>
  );
}

function Player({ s }: { s: Session }) {
  const [t, setT] = useState(0);
  const [playing, setPlaying] = useState(false);
  useEffect(() => {
    if (!playing) return;
    const id = setInterval(() => setT((x) => (x >= s.length ? (setPlaying(false), s.length) : x + 4)), 50);
    return () => clearInterval(id);
  }, [playing, s.length]);
  const past = s.moments.filter((m) => m.t <= t);
  const page = [...past].reverse().find((m) => m.kind === "page")?.label ?? s.moments[0]?.label ?? "/";
  const last = past[past.length - 1];
  const bad = last?.bad && t - last.t < 20;
  return (
    <section className="card player">
      <div className="viewport" data-bad={bad || undefined}>
        <div className="vp-bar">
          <i />
          <i />
          <i />
          <span className="mono">kestrel.shop{page}</span>
        </div>
        <div className="vp-page">
          <div className="vp-hero" />
          <div className="vp-rows">
            <span />
            <span />
            <span />
          </div>
          <div className="vp-cta" data-hit={last?.kind === "click" || last?.kind === "rage" || undefined}>{page.includes("checkout") ? "Place order" : page.includes("cart") ? "Proceed to checkout" : "Add to cart"}</div>
          {bad && <div className="vp-toast">{last!.label}</div>}
        </div>
      </div>
      <div className="scrub">
        <button type="button" className="icon-btn" aria-label={playing ? "Pause" : "Play"} onClick={() => (t >= s.length && setT(0), setPlaying((p) => !p))}>
          {playing ? <IconPlayerPause size={16} /> : <IconPlayerPlay size={16} />}
        </button>
        <div className="scrub-track" onPointerDown={(e) => setT(Math.round(((e.clientX - e.currentTarget.getBoundingClientRect().left) / e.currentTarget.clientWidth) * s.length))}>
          <div className="scrub-fill" style={{ width: `${(t / s.length) * 100}%` }} />
          {s.moments.map((m) => (
            <span key={m.t + m.label} className="scrub-m" data-bad={m.bad || undefined} style={{ left: `${(m.t / s.length) * 100}%` }} title={m.label} />
          ))}
        </div>
        <span className="mono muted" style={{ fontSize: 12, whiteSpace: "nowrap" }}>
          {fmt(t)} / {fmt(s.length)}
        </span>
      </div>
      <ul className="ses-ev">
        {s.moments.map((m) => {
          const I = icon[m.kind];
          return (
            <li key={m.t + m.label}>
              <button type="button" data-bad={m.bad || undefined} data-past={m.t <= t || undefined} onClick={() => setT(m.t)}>
                <span className="mono muted">{fmt(m.t)}</span>
                <I size={14} />
                <span>{m.label}</span>
              </button>
            </li>
          );
        })}
      </ul>
      <div className="player-foot">
        <span className="sub">{s.device}</span>
        {s.reported && (
          <Link to="/inbox" className="btn sm">
            <IconInbox size={14} />
            Open their conversation
          </Link>
        )}
        {s.errors > 0 && (
          <Link to="/issues" className="btn sm">
            <IconBug size={14} />
            Open issue E-2041
          </Link>
        )}
      </div>
    </section>
  );
}

const fmt = (sec: number) => `${Math.floor(sec / 60)}:${String(Math.round(sec % 60)).padStart(2, "0")}`;

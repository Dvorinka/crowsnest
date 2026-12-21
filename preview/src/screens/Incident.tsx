import { IconBell, IconBroadcast, IconBug, IconCheck, IconChevronRight, IconDatabase, IconGitCommit, IconMessage, IconRoute, IconUserCheck, type Icon } from "@tabler/icons-react";
import { useState, type ReactNode } from "react";
import { STEP, idx, lanes, people, type Lane } from "../data";
import { hm } from "../lib";
import { ClockProvider, useApp, useClock } from "../state";
import { LayerChart } from "../ui/LayerChart";
import { Av, Card, Pennant, StatusPill, type Status } from "../ui/kit";

const START = 13 * 60 + 30;
const FROM = idx(START);
const cut = (l: Lane): Lane => ({ ...l, values: l.values.slice(FROM), onset: l.onset - FROM });
const cutLanes = lanes.map(cut);

type Proof = { s: Status; icon: Icon; title: ReactNode; meta: string; inspect?: string; href?: string };
const evidence: Proof[] = [
  { s: "down", icon: IconDatabase, title: <>db-1 IO wait 38%, normal is 2 to 6%</>, meta: "Host, first to move at 14:01", inspect: "host:db-1" },
  {
    s: "down",
    icon: IconRoute,
    title: (
      <>
        <span className="mono">SELECT * FROM orders WHERE customer_ref = $1</span> takes 1.6 s
      </>
    ),
    meta: "New in api 2.14.0, in 92% of slow traces",
    href: "#traces",
  },
  { s: "down", icon: IconBug, title: <>TypeError in checkout/summary.ts</>, meta: "1,204 events, 318 people, new in 2.14.0", href: "#errors" },
  { s: "warn", icon: IconBroadcast, title: <>Checkout check slow from 3 of 3 regions</>, meta: "p95 1.82 s, threshold 1 s", inspect: "check:0" },
];

const ruledOut = ["DNS unchanged", "Certificates valid", "Payments provider fine", "Other hosts normal", "No traffic spike"];

type Ev = { min: number; icon: Icon; who?: string; text: ReactNode; tone?: Status; note?: ReactNode };
const base: Ev[] = [
  { min: 13 * 60 + 58, icon: IconGitCommit, who: people.tomas, text: <>deployed <span className="tag">api 2.14.0</span> from GitHub Actions</> },
  { min: 14 * 60 + 1, icon: IconDatabase, text: <>db-1 IO wait left its normal range</>, tone: "down" },
  { min: 14 * 60 + 2, icon: IconBell, text: <>Alert <b>checkout p95 over 1 s</b> fired and opened this incident. 3 more alerts joined it.</>, tone: "warn" },
  { min: 14 * 60 + 2, icon: IconBell, text: <>Paged {people.ana} by push and Telegram</> },
  { min: 14 * 60 + 5, icon: IconUserCheck, who: people.ana, text: <>acknowledged</>, tone: "up" },
  { min: 14 * 60 + 9, icon: IconBroadcast, who: people.ana, text: <>set the status page to degraded: "Checkout is slower than usual."</> },
  {
    min: 14 * 60 + 21,
    icon: IconMessage,
    who: people.tomas,
    text: <>commented</>,
    note: (
      <>
        2.14.0 dropped the index on <span className="mono">orders.customer_ref</span> in a migration. Recreating it concurrently now, rollback ready if it takes longer than 10 minutes.
      </>
    ),
  },
];

export function Incident() {
  return (
    <ClockProvider>
      <Body />
    </ClockProvider>
  );
}

function Body() {
  const { resolved, setResolved, toast, inspect } = useApp();
  const clock = useClock();
  const [notes, setNotes] = useState<Ev[]>([]);
  const [draft, setDraft] = useState("");
  const timeline = [...base, ...notes];
  const status: Status = resolved ? "up" : "warn";

  // the event the shared clock points at: the latest one at or before the hovered minute
  const t = clock?.t ?? null;
  const onIdx = t === null ? -1 : timeline.reduce((best, e, i) => (e.min <= t + 1 && (best < 0 || e.min >= timeline[best]!.min) ? i : best), -1);

  const resolve = () => {
    setResolved(true);
    toast("Incident 142 resolved. The status page now says operational.", { action: { label: "Undo", run: () => setResolved(false) } });
  };

  return (
    <div className="page">
      <div className="ph">
        <div style={{ display: "flex", gap: 14, alignItems: "center", minWidth: 0 }}>
          <Pennant status={status} size={34} wave />
          <div style={{ minWidth: 0 }}>
            <h1>Checkout requests time out</h1>
            <p style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", marginTop: 8 }}>
              <StatusPill status={status}>{resolved ? "Resolved" : "Investigating"}</StatusPill>
              <span className="pill">Severity 2</span>
              <span>{resolved ? "Started 14:02, resolved 14:46 after 44 minutes" : "Started 14:02, open for 44 minutes"}</span>
            </p>
          </div>
        </div>
        <span className="grow" />
        <span className="avs" aria-label="Responders">
          <Av n={people.ana} tint="#4ade80" />
          <Av n={people.tomas} />
          <Av n={people.jana} />
        </span>
        <button type="button" className="btn" onClick={() => toast("Update posted to the status page and sent to 212 subscribers")}>
          <IconBroadcast size={15} />
          Post update
        </button>
        {resolved ? (
          <button type="button" className="btn" onClick={() => setResolved(false)}>
            Reopen
          </button>
        ) : (
          <button type="button" className="btn pri" onClick={resolve}>
            <IconCheck size={15} />
            Resolve incident
          </button>
        )}
      </div>

      <section className="card" style={{ overflow: "hidden" }}>
        <div className="split" style={{ padding: "22px 24px 18px", display: "grid", gridTemplateColumns: "minmax(0,1fr) auto", gap: 24, alignItems: "end" }}>
          <div>
            <div className="muted" style={{ fontSize: 13, marginBottom: 8 }}>What moved first</div>
            <p className="lede">db-1 left its normal range first, at 14:01, three minutes after api 2.14.0 shipped. Latency, errors and lost checkouts followed within five minutes.</p>
          </div>
          <div className="sub" style={{ textAlign: "right", maxWidth: 260 }}>
            Normal range is the same minute over the last 7 days. The chart and the timeline share one clock.
          </div>
        </div>
        <div style={{ borderTop: "1px solid var(--line)", paddingBottom: 8 }}>
          <LayerChart
            lanes={cutLanes}
            t0={START}
            step={STEP}
            ranks
            incidentAt={14 * 60 + 2}
            incidentLabel="Incident opened"
            status={status}
            markers={[
              { min: 13 * 60 + 40, label: "Flag checkout-v2 to 50%" },
              { min: 13 * 60 + 58, label: "api 2.14.0" },
            ]}
          />
        </div>
      </section>

      <div className="grid2">
        <Card title="Timeline" action={<a href="#incident">Export as Markdown</a>}>
          <ol className="tl" onPointerLeave={() => clock?.set(null)}>
            {timeline.map((e, i) => (
              <li key={i} className="tl-item" data-on={i === onIdx || undefined} onPointerEnter={() => clock?.set(e.min)}>
                <span className="mono muted tl-t">{hm(e.min)}</span>
                <span className="tl-rail">
                  <span className="tl-ico" data-tone={e.tone}>
                    <e.icon size={14} />
                  </span>
                  {i < timeline.length - 1 && <span className="tl-line" />}
                </span>
                <span className="tl-body">
                  {e.who && <b style={{ fontWeight: 550 }}>{e.who} </b>}
                  <span className={e.who ? "dim" : undefined}>{e.text}</span>
                  {e.note && <span className="bubble">{e.note}</span>}
                </span>
              </li>
            ))}
          </ol>
          <form
            onSubmit={(ev) => {
              ev.preventDefault();
              const text = draft.trim();
              if (!text) return;
              setNotes((n) => [...n, { min: 14 * 60 + 46, icon: IconMessage, who: people.ana, text: <>added a note</>, note: text }]);
              setDraft("");
              toast("Note added to the timeline");
            }}
            style={{ display: "flex", gap: 8, alignItems: "center", marginTop: 4 }}
          >
            <Av n={people.ana} tint="#4ade80" />
            <label className="input" style={{ flex: 1 }}>
              <span className="sr">Add a note</span>
              <input value={draft} onChange={(ev) => setDraft(ev.target.value)} placeholder="Add a note for the timeline" />
            </label>
            <button className="btn" type="submit" disabled={!draft.trim()}>
              Add note
            </button>
          </form>
        </Card>

        <div className="stack">
          <Card title="Evidence">
            <ul className="ev-list">
              {evidence.map((e, i) => {
                const inner = (
                  <>
                    <span style={{ paddingTop: 2 }}>
                      <Pennant status={e.s} size={14} />
                    </span>
                    <span style={{ minWidth: 0 }}>
                      <span style={{ display: "block", fontWeight: 500 }}>{e.title}</span>
                      <span className="sub">{e.meta}</span>
                    </span>
                    <IconChevronRight size={15} className="muted" />
                  </>
                );
                return (
                  <li key={i}>
                    {e.inspect ? (
                      <button type="button" className="ev" onClick={() => inspect(e.inspect!)}>
                        {inner}
                      </button>
                    ) : (
                      <a className="ev" href={e.href}>
                        {inner}
                      </a>
                    )}
                  </li>
                );
              })}
            </ul>
          </Card>
          <Card title="Ruled out">
            <div style={{ display: "flex", flexWrap: "wrap", gap: 6 }}>
              {ruledOut.map((r) => (
                <span key={r} className="chip" style={{ paddingRight: 10 }}>
                  <Pennant status="up" size={12} />
                  {r}
                </span>
              ))}
            </div>
          </Card>
        </div>
      </div>
    </div>
  );
}

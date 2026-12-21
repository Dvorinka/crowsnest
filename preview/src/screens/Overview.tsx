import { IconAdjustments, IconArrowUpRight, IconBroadcast, IconCertificate, IconDatabase, IconFlag, IconGitCommit, IconWorld, type Icon } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { changes, lanesFor, people, type Change } from "../data";
import { count } from "../entities";
import { stamp } from "../lib";
import { ClockProvider, useApp } from "../state";
import { Fleet } from "../ui/Fleet";
import { LayerChart } from "../ui/LayerChart";
import { Card, Pennant, Seg, type Status } from "../ui/kit";

// How it started, in four beats. The overview tells the story; the incident page argues it.
const story: { t: string; text: string; s: Status }[] = [
  { t: "13:58", text: "api 2.14.0 shipped", s: "off" },
  { t: "14:01", text: "db-1 left its normal range", s: "down" },
  { t: "14:02", text: "Incident 142 opened, Ana paged", s: "warn" },
  { t: "14:05", text: `${people.ana} acknowledged`, s: "up" },
];

const coming: { icon: Icon; what: string; note: string; days: number; ref: string }[] = [
  { icon: IconCertificate, what: "api.kestrel.shop certificate", note: "Last renewal failed, retries every 12 h", days: 6, ref: "cert:api.kestrel.shop" },
  { icon: IconDatabase, what: "db-1 data volume full", note: "81% used, at this week's growth", days: 9, ref: "host:db-1" },
  { icon: IconCertificate, what: "kestrel.store certificate", note: "Renews automatically in 0 to 7 days", days: 21, ref: "cert:kestrel.store" },
  { icon: IconWorld, what: "kestrel.co registration", note: "Namecheap, auto-renew is off", days: 23, ref: "domain:kestrel.co" },
];

const kindIcon: Record<Change["kind"], Icon> = { deploy: IconGitCommit, flag: IconFlag, dns: IconWorld, domain: IconWorld, config: IconAdjustments };

export function Overview() {
  const { range, resolved, inspect } = useApp();
  const [only, setOnly] = useState<"all" | "problems">("all");
  const { lanes, t0, step } = useMemo(() => lanesFor(range), [range]);
  const c = count();
  const markers = changes.filter((x) => x.kind === "deploy" || x.kind === "flag").map((x) => ({ min: x.min, label: x.label }));

  return (
    <div className="page">
      <section className="card hero" data-state={resolved ? "up" : "warn"}>
        <div className="hero-glow" aria-hidden="true" />
        <div className="hero-in">
          <div className="hero-flag">
            <Pennant status={resolved ? "up" : "warn"} size={50} wave />
          </div>
          <div style={{ minWidth: 0 }}>
            <h1 className="hero-h">{resolved ? "Incident 142 resolved" : "Checkout is slow"}</h1>
            <p className="hero-p">
              {resolved
                ? "Marked resolved at 14:46 after the index on orders was rebuilt. The field below clears as each check passes again; the chart keeps the spike so the story stays readable."
                : "For 44 minutes. It started four minutes after api 2.14.0 shipped, and db-1 left its normal range first."}
            </p>
            <div className="hero-act">
              <a className={resolved ? "btn" : "btn pri"} href="#incident">
                {resolved ? "Read the incident" : "Open incident"}
                <IconArrowUpRight size={15} />
              </a>
              <a className="btn ghost" href="#status">
                <IconBroadcast size={15} />
                Status page: {resolved ? "operational" : "degraded"}
              </a>
            </div>
          </div>
          {!resolved && (
            <ol className="story" aria-label="How it started">
              {story.map((s) => (
                <li key={s.t + s.text}>
                  <span className="mono muted">{s.t}</span>
                  <Pennant status={s.s} size={13} />
                  <span>{s.text}</span>
                </li>
              ))}
            </ol>
          )}
        </div>
        <div className="hero-chart">
          <ClockProvider>
            <LayerChart lanes={lanes} t0={t0} step={step} incidentAt={14 * 60 + 2} markers={markers} status={resolved ? "up" : "warn"} />
          </ClockProvider>
        </div>
      </section>

      <Card
        title="Everything we watch"
        action={
          <Seg
            size="sm"
            label="Show"
            items={[
              { value: "all", label: `All ${c.total}` },
              { value: "problems", label: `Needs you ${c.problems}` },
            ]}
            value={only}
            onChange={setOnly}
          />
        }
      >
        <p className="sub" style={{ margin: "-4px 0 14px" }}>
          One pennant each. {c.problems} need you and {c.off} {c.off === 1 ? "is" : "are"} paused; the other {c.up} are fine. Hover to read one, click to open it.
        </p>
        <Fleet only={only} />
      </Card>

      <div className="grid2 even">
        <Card title="Recent changes" action={<a href="#incident">All changes</a>} pad={false}>
          <ul className="rows">
            {changes.map((x) => {
              const I = kindIcon[x.kind];
              const body = (
                <>
                  <span className="row-ico" data-bad={x.bad || undefined}>
                    <I size={14} />
                  </span>
                  <span style={{ minWidth: 0 }}>
                    <span className="row-t">
                      {x.label}
                      {x.bad && <span className="pill down" style={{ height: 20 }}>Suspect</span>}
                    </span>
                    <span className="sub">
                      {x.note}
                      {x.who ? `. ${x.who}` : ""}
                    </span>
                  </span>
                  <span className="row-time">{stamp(x.min)}</span>
                </>
              );
              return <li key={x.label}>{x.ref ? <button type="button" className="row" onClick={() => inspect(x.ref!)}>{body}</button> : <div className="row">{body}</div>}</li>;
            })}
          </ul>
        </Card>

        <Card title="Coming up" action={<a href="#edge">Renewals</a>} pad={false}>
          <ul className="rows">
            {coming.map((r) => (
              <li key={r.what}>
                <button type="button" className="row" onClick={() => inspect(r.ref)}>
                  <span className="row-ico">
                    <r.icon size={14} />
                  </span>
                  <span style={{ minWidth: 0 }}>
                    <span className="row-t">{r.what}</span>
                    <span className="sub">{r.note}</span>
                  </span>
                  <span className="days" data-soon={r.days <= 14 || undefined}>
                    <b>{r.days}</b> days
                  </span>
                </button>
              </li>
            ))}
          </ul>
        </Card>
      </div>
    </div>
  );
}

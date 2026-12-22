import { IconBellOff, IconLink, IconX } from "@tabler/icons-react";
import { Link } from "react-router";
import { byStatus, isProblem, kinds, type Entity } from "@/components/pennant/entity";
import { useApp } from "@/components/pennant/state";
import { AreaChart } from "@/components/pennant/AreaChart";
import { Drawer } from "@/components/pennant/overlay";
import { Pennant, Spark, StatusPill, Strip, statusColor } from "@/components/pennant/kit";
import { SampleTag } from "@/components/pennant/sample";

/** Details for anything crowsnest watches, without leaving the page. */
export function Inspector() {
  const { inspected, inspect, entityById } = useApp();
  const e = inspected ? entityById.get(inspected) : undefined;
  return (
    <Drawer open={!!e} onClose={() => inspect(null)} label={e ? `${kinds.find((k) => k.kind === e.kind)!.one} ${e.name}` : "Details"}>
      {e && <Body e={e} />}
    </Drawer>
  );
}

function Body({ e }: { e: Entity }) {
  const { inspect, toast, entities, entityById } = useApp();
  const kind = kinds.find((k) => k.kind === e.kind)!;
  const problem = isProblem(e);
  const children = e.kind === "host" ? entities.filter((c) => c.parent === e.id).sort(byStatus) : [];
  const parent = e.parent ? entityById.get(e.parent) : undefined;
  const last = e.series[e.series.length - 1] ?? Number.NaN;
  const span = e.step && e.series.length ? (e.series.length * e.step) / 60 : 0;
  return (
    <div className="insp">
      <div className="insp-top">
        <span className="sub">{kind.one}</span>
        {e.sample && <SampleTag />}
        <span style={{ flex: 1 }} />
        <kbd>Esc</kbd>
        <button type="button" className="icon-btn" aria-label="Close" onClick={() => inspect(null)}>
          <IconX size={16} />
        </button>
      </div>

      <div style={{ display: "flex", gap: 14, alignItems: "flex-start" }}>
        <span style={{ marginTop: 4 }}>
          <Pennant status={e.status} size={26} wave={problem} />
        </span>
        <div style={{ minWidth: 0 }}>
          <h2 className="insp-name">{e.name}</h2>
          <div className="sub" style={{ overflowWrap: "anywhere" }}>{e.sub}</div>
          <div style={{ marginTop: 10 }}>
            <StatusPill status={e.status} />
          </div>
        </div>
      </div>

      {e.note && (
        <p className={`callout ${e.status}`}>
          {e.note}
        </p>
      )}

      {e.series.length > 0 && (
        <section className="insp-sec insp-chart-box">
          <div style={{ display: "flex", alignItems: "baseline", gap: 10, marginBottom: 8 }}>
            <span className="sub">
              {e.metric}, last {span >= 1 ? `${Math.round(span)} hours` : `${e.series.length} checks`}
            </span>
            <span style={{ flex: 1 }} />
            <b style={{ fontSize: 18, letterSpacing: "-0.02em", color: problem ? statusColor[e.status] : undefined }}>{Number.isNaN(last) ? "no data" : e.unit(last)}</b>
          </div>
          {e.t0 != null && e.step ? (
            <AreaChart values={e.series} t0={e.t0} step={e.step} unit={e.unit} color={problem ? statusColor[e.status] : e.status === "off" ? "var(--text-3)" : "var(--green)"} label={e.metric} h={110} status={e.status} />
          ) : (
            <Spark values={e.series} w={380} h={90} fill color={problem ? statusColor[e.status] : "var(--green)"} />
          )}
        </section>
      )}

      <dl className="facts">
        {e.facts.map(([k, v, tone]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd className={tone === "warn" ? "warn" : tone === "down" ? "down" : undefined}>{v}</dd>
          </div>
        ))}
      </dl>

      {e.days && (
        <section className="insp-sec">
          <div className="sub" style={{ marginBottom: 8 }}>Last 90 days</div>
          <Strip cells={e.days} h={26} days />
        </section>
      )}

      {children.length > 0 && (
        <section className="insp-sec">
          <div className="sub" style={{ marginBottom: 6 }}>Containers on this host</div>
          <ul className="mini-list">
            {children.map((c) => (
              <li key={c.id}>
                <button type="button" onClick={() => inspect(c.id)}>
                  <Pennant status={c.status} size={13} />
                  <span className="mono" style={{ flex: 1, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{c.name}</span>
                  <span className="sub">{c.value}</span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      {parent && (
        <section className="insp-sec">
          <div className="sub" style={{ marginBottom: 6 }}>Runs on</div>
          <ul className="mini-list">
            <li>
              <button type="button" onClick={() => inspect(parent.id)}>
                <Pennant status={parent.status} size={13} />
                <span style={{ flex: 1 }}>{parent.name}</span>
                <span className="sub">{parent.value}</span>
              </button>
            </li>
          </ul>
        </section>
      )}

      <div className="insp-actions">
        <Link className="btn pri" to={e.href} onClick={() => inspect(null)}>
          Open {kind.one.toLowerCase()}
        </Link>
        {!e.sample && e.kind === "check" && (
          <Link className="btn" to={`/entities/ent_mon_${encodeURIComponent(e.id.replace(/^check:/, ""))}`} onClick={() => inspect(null)}>
            Entity &amp; changes
          </Link>
        )}
        {!e.sample && e.kind === "domain" && (
          <Link className="btn" to={`/domains/${encodeURIComponent(e.name)}`} onClick={() => inspect(null)}>
            Full report
          </Link>
        )}
        <button type="button" className="btn" disabled title="Alert silences arrive with roadmap v2.1">
          <IconBellOff size={15} />
          Silence 1 hour
        </button>
        <button
          type="button"
          className="btn ghost"
          onClick={() => {
            void navigator.clipboard?.writeText(new URL(e.href, location.origin).href).catch(() => undefined);
            toast("Link copied");
          }}
        >
          <IconLink size={15} />
          Copy link
        </button>
      </div>
    </div>
  );
}

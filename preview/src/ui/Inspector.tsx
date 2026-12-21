import { IconBellOff, IconLink, IconX } from "@tabler/icons-react";
import { SERIES_T0, byId, byStatus, entities, isProblem, kinds, type Entity } from "../entities";
import { useApp } from "../state";
import { AreaChart } from "./AreaChart";
import { Drawer } from "./overlay";
import { Pennant, StatusPill, Strip, statusColor } from "./kit";

const screenName: Record<string, string> = { "#traces": "Traces", "#edge": "Domains and checks", "#hosts": "Hosts" };
const deployAt = (13 * 60 + 58 - SERIES_T0) / 5;

/** Details for anything crowsnest watches, without leaving the page. */
export function Inspector() {
  const { inspected, inspect } = useApp();
  const e = inspected ? byId.get(inspected) : undefined;
  return (
    <Drawer open={!!e} onClose={() => inspect(null)} label={e ? `${kinds.find((k) => k.kind === e.kind)!.one} ${e.name}` : "Details"}>
      {e && <Body e={e} />}
    </Drawer>
  );
}

function Body({ e }: { e: Entity }) {
  const { inspect, toast } = useApp();
  const kind = kinds.find((k) => k.kind === e.kind)!;
  const problem = isProblem(e);
  const children = e.kind === "host" ? entities.filter((c) => c.parent === e.id).sort(byStatus) : [];
  const parent = e.parent ? byId.get(e.parent) : undefined;
  const last = e.series[e.series.length - 1]!;
  return (
    <div className="insp">
      <div className="insp-top">
        <span className="sub">{kind.one}</span>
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

      <section className="insp-sec">
        <div style={{ display: "flex", alignItems: "baseline", gap: 10, marginBottom: 8 }}>
          <span className="sub">{e.metric}, last 6 hours</span>
          <span style={{ flex: 1 }} />
          <b style={{ fontSize: 18, letterSpacing: "-0.02em", color: problem ? statusColor[e.status] : undefined }}>{Number.isNaN(last) ? "no data" : e.unit(last)}</b>
        </div>
        <AreaChart
          values={e.series}
          t0={SERIES_T0}
          step={5}
          unit={e.unit}
          color={problem ? statusColor[e.status] : e.status === "off" ? "var(--text-3)" : "var(--green)"}
          band={problem ? 63 : undefined}
          markers={[{ i: deployAt, label: "api 2.14.0 deployed" }]}
          label={e.metric}
          h={110}
        />
      </section>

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
        <a className="btn pri" href={e.href} onClick={() => inspect(null)}>
          Open in {screenName[e.href] ?? "its page"}
        </a>
        <button
          type="button"
          className="btn"
          onClick={() =>
            toast(`Alerts for ${e.name} silenced for 1 hour`, {
              tone: "off",
              action: { label: "Undo", run: () => toast(`Alerts for ${e.name} are on again`) },
            })
          }
        >
          <IconBellOff size={15} />
          Silence 1 hour
        </button>
        <button
          type="button"
          className="btn ghost"
          onClick={() => {
            void navigator.clipboard?.writeText(`https://watch.kestrel.shop/${e.id}`).catch(() => undefined);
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

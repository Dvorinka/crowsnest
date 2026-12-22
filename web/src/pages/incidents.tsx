import { IconActivityHeartbeat, IconBroadcast, IconFlame, IconMessage, IconSend } from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";

import { useAddIncidentEvent, useChangeEvents, useIncident, useIncidents, useMonitor, type Incident } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { AreaChart } from "@/components/pennant/AreaChart";
import { Card, Pennant, Seg, StatusPill, Strip } from "@/components/pennant/kit";
import { hm, minutesOf } from "@/components/pennant/lib";
import { useApp } from "@/components/pennant/state";

const ms = (v: number) => (Number.isNaN(v) ? "no data" : v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);
const cell: Record<string, string> = { up: "u", degraded: "w", down: "d", none: "n" };

export function duration(seconds: number) {
  if (seconds < 90) return `${Math.round(seconds)} s`;
  const m = Math.round(seconds / 60);
  if (m < 90) return `${m} min`;
  const h = Math.floor(m / 60);
  if (h < 48) return `${h} h ${m % 60} min`;
  return `${Math.round(h / 24)} days`;
}

/** Seconds the incident has lasted; the API omits durationSeconds on some rows, so derive it from the timestamps. */
const secs = (i: Incident) => i.durationSeconds ?? ((i.resolvedAt ? Date.parse(i.resolvedAt) : Date.now()) - Date.parse(i.startedAt)) / 1000;

function at(iso: string | null | undefined) {
  if (!iso) return "-";
  const m = minutesOf(iso);
  return Math.floor(m / 1440) === 0 ? hm(m) : new Date(iso).toLocaleString("en", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

/** Incidents: outages, one home. Opened by checks today; alerts from every module open them later. */
export function IncidentsPage() {
  const q = useIncidents();
  const navigate = useNavigate();
  const [view, setView] = useState<"open" | "resolved">("open");
  const [kbIndex, setKbIndex] = useState<number>(-1);
  const all = q.data ?? [];
  const open = all.filter((i) => i.state === "open");
  const shown = all.filter((i) => i.state === view);

  useEffect(() => {
    setKbIndex((i) => (i >= shown.length ? Math.max(-1, shown.length - 1) : i));
  }, [shown.length]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!shown.length) return;
      const el = e.target as HTMLElement;
      if (el.closest("input, textarea, select, [contenteditable]") || e.ctrlKey || e.metaKey || e.altKey || document.querySelector("dialog[open], [role=dialog]")) return;
      if (e.key === "j") {
        e.preventDefault();
        setKbIndex((i) => (i < 0 ? 0 : Math.min(shown.length - 1, i + 1)));
      } else if (e.key === "k") {
        e.preventDefault();
        setKbIndex((i) => (i < 0 ? shown.length - 1 : Math.max(0, i - 1)));
      } else if (e.key === "Enter" && kbIndex >= 0 && shown[kbIndex] && !el.closest("button, a")) {
        e.preventDefault();
        navigate(`/incidents/${shown[kbIndex].id}`);
      }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [shown, kbIndex, navigate]);

  if (q.isPending || q.error) return <QueryState loading={q.isPending} error={q.error}>{null}</QueryState>;
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Incidents</h1>
          <p>
            {open.length === 0
              ? "Nothing is down. Incidents open when a check fails in enough regions and close when it passes again."
              : `${open.length} open. The oldest started ${at(open[open.length - 1]!.startedAt)}.`}
          </p>
        </div>
        <span className="grow" />
        <Seg
          label="Incidents"
          items={[
            { value: "open", label: `Open ${open.length}` },
            { value: "resolved", label: `Resolved ${all.length - open.length}` },
          ]}
          value={view}
          onChange={setView}
        />
      </div>
      <Card pad={false}>
        {shown.length === 0 ? (
          <div className="calm">
            <Pennant status="up" size={28} />
            <div>
              <b>{view === "open" ? "No open incidents" : "No resolved incidents yet"}</b>
              <span>{view === "open" ? "When a check fails, its incident appears here with the timeline and the evidence." : "Resolved incidents stay here with their timeline."}</span>
            </div>
          </div>
        ) : (
          <ul className="inc-list">
            {shown.map((i, idx) => (
              <li key={i.id}>
                <Link to={`/incidents/${i.id}`} className="inc-row kb-row" data-kb-active={idx === kbIndex ? "true" : undefined}>
                  <Pennant status={i.state === "open" ? "down" : "up"} size={16} wave={i.state === "open"} />
                  <span className="inc-main">
                    <b>{i.title}</b>
                    <span>
                      {i.monitorName}, started {at(i.startedAt)}
                      {i.escalatedAt ? `, escalated ${at(i.escalatedAt)}` : ""}
                    </span>
                  </span>
                  <span className="inc-dur">
                    <b>{duration(secs(i))}</b>
                    <span>{i.state === "open" ? "so far" : `resolved ${at(i.resolvedAt)}`}</span>
                  </span>
                </Link>
              </li>
            ))}
          </ul>
        )}
      </Card>
    </div>
  );
}

export function IncidentDetail() {
  const { id } = useParams();
  const q = useIncident(id);
  if (q.isPending || q.error) return <QueryState loading={q.isPending} error={q.error}>{null}</QueryState>;
  return <Detail incident={q.data.incident} events={q.data.events} />;
}

function Detail({ incident: i, events }: { incident: Incident; events: { id: number; text: string; createdAt: string }[] }) {
  const app = useApp();
  const monitor = useMonitor(i.monitorId).data?.monitor;
  const changes = useChangeEvents(app.env).data ?? [];
  const add = useAddIncidentEvent();
  const [note, setNote] = useState("");
  const open = i.state === "open";
  const latency = monitor?.latency ?? [];
  const t0 = minutesOf(Date.now()) - (latency.length - 1) * 15;
  const startIdx = (minutesOf(i.startedAt) - t0) / 15;
  const markers = changes
    .map((c) => ({ i: Math.round((minutesOf(c.occurredAt) - t0) / 15), label: c.version ? `${c.kind} ${c.version}` : c.title }))
    .filter((m) => m.i >= 0 && m.i < latency.length)
    .slice(0, 5);
  const timeline = [
    { id: "start", at: i.startedAt, text: `${i.monitorName} started failing; incident opened.`, tone: "down" as const },
    ...(i.escalatedAt ? [{ id: "esc", at: i.escalatedAt, text: "Escalated to the next person in the rule.", tone: "warn" as const }] : []),
    ...events.map((e) => ({ id: String(e.id), at: e.createdAt, text: e.text, tone: "off" as const })),
    ...(i.resolvedAt ? [{ id: "end", at: i.resolvedAt, text: `${i.monitorName} passed again; incident resolved.`, tone: "up" as const }] : []),
  ].sort((a, b) => a.at.localeCompare(b.at));

  return (
    <div className="page">
      <section className="card hero" data-state={open ? "down" : "up"}>
        <div className="hero-in">
          <div className="hero-flag">
            <Pennant status={open ? "down" : "up"} size={46} wave={open} />
          </div>
          <div style={{ minWidth: 0 }}>
            <div className="sub" style={{ marginBottom: 6 }}>
              <Link to="/incidents">Incidents</Link> / {i.id.slice(0, 12)}
            </div>
            <h1 className="hero-h" style={{ fontSize: 32 }}>{i.title}</h1>
            <p className="hero-p">
              {open
                ? `Open for ${duration(secs(i))}. It closes on its own when ${i.monitorName} passes again in enough regions.`
                : `Lasted ${duration(secs(i))}, from ${at(i.startedAt)} to ${at(i.resolvedAt)}.`}
            </p>
            <div className="hero-act">
              <button type="button" className="btn pri" onClick={() => app.inspect(`check:${i.monitorId}`)}>
                <IconActivityHeartbeat size={15} />
                {i.monitorName}
              </button>
              <Link className="btn ghost" to="/status-pages">
                <IconBroadcast size={15} />
                Status page
              </Link>
            </div>
          </div>
          <StatusPill status={open ? "down" : "up"}>{open ? "Open" : "Resolved"}</StatusPill>
        </div>
      </section>

      <div className="grid2">
        <div style={{ display: "grid", gap: 20 }}>
          <Card title="What the check saw" action={<Link to={`/monitors/${i.monitorId}`}>Open check</Link>}>
            {latency.length > 1 ? (
              <>
                <p className="sub" style={{ margin: "-4px 0 10px" }}>Response time over the last 24 hours.{open ? " The shaded part is this incident." : ""}</p>
                <AreaChart values={latency} t0={t0} step={15} unit={ms} color={open ? "var(--red)" : "var(--green)"} band={open && startIdx >= 0 ? Math.round(startIdx) : undefined} markers={markers} label="Response time" h={150} status={open ? "down" : "up"} />
                {monitor?.recent && monitor.recent.length > 0 && (
                  <div style={{ marginTop: 14 }}>
                    <div className="sub" style={{ marginBottom: 6 }}>Last {monitor.recent.length} checks</div>
                    <Strip cells={monitor.recent.map((b) => cell[b] ?? "n").join("")} h={22} />
                  </div>
                )}
              </>
            ) : (
              <p className="sub" style={{ margin: 0 }}>No response times recorded for this check yet.</p>
            )}
          </Card>
          <Card title="Layers" pad={false}>
            <p className="sub" style={{ margin: 0, padding: "0 16px 14px" }}>
              Hosts, services, issues and customer reports join this view as their modules connect, each on the same clock with its normal range, so the first layer to move is named here.
            </p>
          </Card>
        </div>

        <Card title="Timeline">
          <ol className="tl">
            {timeline.map((e) => (
              <li key={e.id} className="tl-item">
                <span className="tl-t mono muted">{at(e.at)}</span>
                <span className="tl-rail">
                  <span className="tl-ico" data-tone={e.tone}>
                    {e.tone === "off" ? <IconMessage size={14} /> : <IconFlame size={14} />}
                  </span>
                </span>
                <span className="tl-body">{e.text}</span>
              </li>
            ))}
          </ol>
          <form
            className="composer"
            onSubmit={(ev) => {
              ev.preventDefault();
              const text = note.trim();
              if (!text) return;
              add.mutate({ id: i.id, text }, { onSuccess: () => (setNote(""), app.toast("Note added")) });
            }}
          >
            <textarea value={note} onChange={(e) => setNote(e.target.value)} placeholder="Add a note: what you tried, what you found" rows={2} maxLength={2000} aria-label="Note" />
            <button type="submit" className="btn pri sm" disabled={!note.trim() || add.isPending}>
              <IconSend size={14} />
              {add.isPending ? "Adding" : "Add note"}
            </button>
          </form>
          {add.error && <p className="sub" style={{ color: "var(--red)" }}>{String(add.error.message ?? add.error)}</p>}
        </Card>
      </div>
    </div>
  );
}

import { IconActivityHeartbeat, IconArrowUpRight, IconBroadcast, IconCheck, IconFlame, IconMessage, IconRadar, IconSend } from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { Link, useNavigate, useParams } from "react-router";

import {
  useAcknowledgeIncident,
  useAddIncidentEvent,
  useChangeEvents,
  useIncident,
  useIncidents,
  useIncidentSightline,
  useMonitor,
  useResolveIncident,
  type Incident,
  type SightlineReport,
} from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { AreaChart } from "@/components/charts";
import { Card, Pennant, Seg, StatusPill, Strip } from "@/components/pennant/kit";
import { hm, minutesOf } from "@/components/pennant/lib";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import { SightlineTimeline } from "@/modules/incidents/SightlineTimeline";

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

function fmtDelta(deltaSeconds: number) {
  const abs = Math.abs(deltaSeconds);
  const label = abs < 60 ? `${abs}s` : `${Math.round(abs / 60)}m`;
  if (deltaSeconds < 0) return `-${label}`;
  if (deltaSeconds > 0) return `+${label}`;
  return "0s";
}

function confidenceTone(confidence: SightlineReport["confidence"]) {
  if (confidence === "high") return "up";
  if (confidence === "medium") return "warn";
  return "off";
}

function severityTone(severity: string) {
  if (severity === "critical") return "down";
  if (severity === "warn") return "warn";
  return "off";
}

/** Seconds the incident has lasted; the API omits durationSeconds on some rows, so derive it from the timestamps. */
const secs = (i: Incident) => i.durationSeconds ?? ((i.resolvedAt ? Date.parse(i.resolvedAt) : Date.now()) - Date.parse(i.startedAt)) / 1000;

function atLocale(iso: string | null | undefined, locale = "en-GB") {
  if (!iso) return "-";
  const m = minutesOf(iso);
  return (Math.floor(m / 1440) === 0 ? hm(m) : new Date(iso).toLocaleString(locale, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit" })) ?? "-";
}
function confidenceLabel(c: string, t: (k: string) => string) {
  if (c === "high") return t("incidents.confHigh");
  if (c === "medium") return t("incidents.confMedium");
  if (c === "low") return t("incidents.confLow");
  return c;
}

/** Incidents: outages, one home. Opened by checks today; alerts from every module open them later. */
export function IncidentsPage() {
  const q = useIncidents();
  const navigate = useNavigate();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-GB";
  const at = (iso: string | null | undefined) => atLocale(iso, locale);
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

  if (q.isPending || q.error) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("nav.incidents")}</h1>
        <QueryState loading={q.isPending} error={q.error}>{null}</QueryState>
      </div>
    );
  }
  const openLabel = (v: string) => (v === "open" ? t("incidents.openCount", { count: open.length }) : t("incidents.resolvedCount", { count: all.length - open.length }));
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.incidents")}</h1>
          <p>
            {open.length === 0
              ? t("incidents.listCalm")
              : t("incidents.listOpen", { count: open.length, time: at(open[open.length - 1]!.startedAt) })}
          </p>
        </div>
        <span className="grow" />
        <Seg
          label={t("nav.incidents")}
          items={[
            { value: "open", label: openLabel("open") },
            { value: "resolved", label: openLabel("resolved") },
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
              <b>{view === "open" ? t("incidents.emptyOpenTitle") : t("incidents.emptyResolvedTitle")}</b>
              <span>{view === "open" ? t("incidents.emptyOpenBody") : t("incidents.emptyResolvedBody")}</span>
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
                      {t("incidents.rowStarted", { monitor: i.monitorName ?? "", time: at(i.startedAt) })}
                      {i.escalatedAt ? t("incidents.rowEscalated", { time: at(i.escalatedAt) }) : ""}
                    </span>
                  </span>
                  <span className="inc-dur">
                    <b>{duration(secs(i))}</b>
                    <span>{i.state === "open" ? t("incidents.soFar") : t("incidents.rowResolved", { time: at(i.resolvedAt) })}</span>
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
  const { t } = useTranslate();
  const q = useIncident(id);
  if (q.isPending || q.error) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("nav.incidents")}</h1>
        <QueryState loading={q.isPending} error={q.error}>{null}</QueryState>
      </div>
    );
  }
  return <Detail incident={q.data.incident} events={q.data.events} />;
}

function SightlineCard({ incidentId }: { incidentId: string }) {
  const { lang, t } = useTranslate();
  const q = useIncidentSightline(incidentId);
  const report = q.data;
  return (
    <Card
      title={
        <span className="inline-flex items-center gap-2">
          <IconRadar size={15} /> {t("alerts.sightlineTitle")}
        </span>
      }
      action={
        report ? (
          <span className={`pill ${confidenceTone(report.confidence)}`}>{t("incidents.confidence", { confidence: confidenceLabel(report.confidence, t) })}</span>
        ) : undefined
      }
    >
      {q.isPending || q.error ? (
        <QueryState loading={q.isPending} error={q.error}>{null}</QueryState>
      ) : !report ? (
        <p className="sub" style={{ margin: 0 }}>{t("alerts.sightlineInsufficient")}</p>
      ) : (
        <div className="sl-wrap">
          <p className="sl-summary">{lang === "cs" ? report.summaryCs : report.summaryEn}</p>
          {report.simultaneous && (
            <p className="sub" style={{ margin: 0 }}>{t("alerts.sightlineSimultaneous")}</p>
          )}
          {report.timeline && report.timeline.series.length > 0 && (
            <SightlineTimeline timeline={report.timeline} baselines={report.baselines} />
          )}
          {report.layers.length > 0 && (
            <ol className="sl-list">
              {report.layers.map((layer, idx) => (
                <li key={`${layer.layer}-${layer.onset}-${idx}`} className="sl-row">
                  <span className="sl-delta mono">{fmtDelta(layer.deltaSeconds)}</span>
                  <span className={`pill ${severityTone(layer.severity)}`}>{layer.layer}</span>
                  <span className="sl-body">
                    <b>{layer.title}</b>
                    {layer.detail && <span className="sub">{layer.detail}</span>}
                  </span>
                  {layer.href && (
                    <Link to={layer.href} className="sl-link" aria-label={t("incidents.openLayerAria", { title: layer.title })}>
                      <IconArrowUpRight size={14} />
                    </Link>
                  )}
                </li>
              ))}
            </ol>
          )}
          {(report.ruledOut ?? []).length > 0 && (
            <p className="sl-ruled-out">{t("alerts.sightlineRuledOut")}: {report.ruledOut.join(", ")}</p>
          )}
        </div>
      )}
    </Card>
  );
}

function Detail({ incident: i, events }: { incident: Incident; events: { id: number; text: string; createdAt: string }[] }) {
  const app = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-GB";
  const at = (iso: string | null | undefined) => atLocale(iso, locale);
  const monitor = useMonitor(i.monitorId).data?.monitor;
  const changes = useChangeEvents(app.env).data ?? [];
  const add = useAddIncidentEvent();
  const ack = useAcknowledgeIncident();
  const resolve = useResolveIncident();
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
    { id: "start", at: i.startedAt, text: t("incidents.tlStarted", { monitor: i.monitorName ?? "" }), tone: "down" as const },
    ...(i.escalatedAt ? [{ id: "esc", at: i.escalatedAt, text: t("incidents.tlEscalated"), tone: "warn" as const }] : []),
    ...events.map((e) => ({ id: String(e.id), at: e.createdAt, text: e.text, tone: "off" as const })),
    ...(i.resolvedAt ? [{ id: "end", at: i.resolvedAt, text: t("incidents.tlResolved", { monitor: i.monitorName ?? "" }), tone: "up" as const }] : []),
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
              <Link to="/incidents">{t("nav.incidents")}</Link> / <span className="mono">{i.id}</span>
            </div>
            <h1 className="hero-h" style={{ fontSize: 32 }}>{i.title}</h1>
            <p className="hero-p">
              {open
                ? t("incidents.openFor", { duration: duration(secs(i)), monitor: i.monitorName ?? "" })
                : t("incidents.lasted", { duration: duration(secs(i)), from: at(i.startedAt), to: at(i.resolvedAt) })}
            </p>
            <div className="hero-act">
              {open && (
                <>
                  <button
                    type="button"
                    className="btn pri"
                    disabled={ack.isPending}
                    onClick={() => ack.mutate(i.id, { onSuccess: () => app.toast(t("alerts.acknowledged"), { tone: "up" }), onError: (e) => app.toast(e.message, { tone: "down" }) })}
                  >
                    <IconCheck size={15} />
                    {t("alerts.acknowledge")}
                  </button>
                  <button
                    type="button"
                    className="btn"
                    disabled={resolve.isPending}
                    onClick={() => resolve.mutate({ id: i.id, note: note.trim() || t("incidents.manualNote") }, { onSuccess: () => (setNote(""), app.toast(t("alerts.resolved"), { tone: "up" })), onError: (e) => app.toast(e.message, { tone: "down" }) })}
                  >
                    {t("alerts.resolve")}
                  </button>
                </>
              )}
              <button type="button" className="btn ghost" onClick={() => app.inspect(`check:${i.monitorId}`)}>
                <IconActivityHeartbeat size={15} />
                {i.monitorName}
              </button>
              <Link className="btn ghost" to="/status-pages">
                <IconBroadcast size={15} />
                {t("nav.statusPages")}
              </Link>
            </div>
          </div>
          <StatusPill status={open ? "down" : "up"}>{open ? t("incidents.openPill") : t("incidents.resolvedPill")}</StatusPill>
        </div>
      </section>

      <div className="grid2">
        <div style={{ display: "grid", gap: 20 }}>
          <SightlineCard incidentId={i.id} />
          <Card title={t("incidents.whatCheckSaw")} action={<Link to={`/monitors/${i.monitorId}`}>{t("incidents.openCheck")}</Link>}>
            {latency.length > 1 ? (
              <>
                <p className="sub" style={{ margin: "-4px 0 10px" }}>{open ? t("incidents.latency24hBand") : t("incidents.latency24h")}</p>
                <AreaChart values={latency} t0={t0} step={15} unit={ms} color={open ? "var(--red)" : "var(--green)"} band={open && startIdx >= 0 ? Math.round(startIdx) : undefined} markers={markers} label={t("incidents.responseTime")} h={150} status={open ? "down" : "up"} />
                {monitor?.recent && monitor.recent.length > 0 && (
                  <div style={{ marginTop: 14 }}>
                    <div className="sub" style={{ marginBottom: 6 }}>{t("incidents.lastChecks", { count: monitor.recent.length })}</div>
                    <Strip cells={monitor.recent.map((b) => cell[b] ?? "n").join("")} h={22} />
                  </div>
                )}
              </>
            ) : (
              <p className="sub" style={{ margin: 0 }}>{t("incidents.noLatency")}</p>
            )}
          </Card>
        </div>

        <Card title={t("incidents.timeline")}>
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
              add.mutate({ id: i.id, text }, { onSuccess: () => (setNote(""), app.toast(t("incidents.noteAdded"))) });
            }}
          >
            <textarea value={note} onChange={(e) => setNote(e.target.value)} placeholder={t("incidents.notePlaceholder")} rows={2} maxLength={2000} aria-label={t("incidents.noteAria")} />
            <button type="submit" className="btn pri sm" disabled={!note.trim() || add.isPending}>
              <IconSend size={14} />
              {add.isPending ? t("incidents.adding") : t("incidents.addNote")}
            </button>
          </form>
          {add.error && <p className="sub" style={{ color: "var(--red)" }}>{String(add.error.message ?? add.error)}</p>}
        </Card>
      </div>
    </div>
  );
}

import { IconActivityHeartbeat, IconAlertTriangle, IconArrowUpRight, IconCalendarDue, IconCertificate, IconGitCompare, IconPlus, IconTool, IconWorld } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useCalendar, useChanges, useIncidents, useMonitors, useWorkspaces, type DomainSummary, type Incident, type Monitor, type Project } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { byStatus, isProblem, type Entity } from "@/components/pennant/entity";
import { domainEntities, monitorEntity } from "@/lib/entities";
import { Fleet } from "@/components/pennant/Fleet";
import { Card, Pennant, Seg, type Status } from "@/components/pennant/kit";
import { hm, minutesOf } from "@/components/pennant/lib";
import { SeriesChart, type Series } from "@/components/pennant/SeriesChart";
import { useApp } from "@/components/pennant/state";
import { daysUntil, parseDate } from "@/lib/format";
import { statusRank, worstStatus } from "@/lib/browser-status";
import { useTranslate } from "@/lib/i18n";

const DATA = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];
const ms = (v: number) => (Number.isNaN(v) ? "no data" : v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);
const kindIcon = { domain: IconWorld, cert: IconCertificate, maintenance: IconTool, incident: IconAlertTriangle };

type Need = { id: string; status: Status; title: string; detail: string; action: string; to?: string; inspect?: string };

/** One project's live signals, fetched with the project header so every project shows its own state. */
type ProjectVitals = { project: Project; monitors: Monitor[]; domains: DomainSummary[] };

async function get<T>(promise: Promise<{ data?: T; error?: unknown; response: Response }>): Promise<T | null> {
  const { data, error } = await promise;
  if (error) return null;
  return data ?? null;
}

/** Every project the user belongs to, flattened across workspaces. */
type ProjectWithWS = Project & { workspaceName: string };

/** Home: what needs a person now, then every project side by side, worst first, then everything we watch. */
export function Overview() {
  const { t } = useTranslate();
  const app = useApp();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const workspacesQ = useWorkspaces();
  const monitorsQ = useMonitors();
  const incidentsQ = useIncidents();
  const calendarQ = useCalendar();
  const changesQ = useChanges();
  const [only, setOnly] = useState<"all" | "problems">("all");
  const [focus, setFocus] = useState<string | null>(null);

  const loading = workspacesQ.isPending || monitorsQ.isPending || incidentsQ.isPending;
  const error = workspacesQ.error ?? monitorsQ.error ?? incidentsQ.error;
  const workspaces = workspacesQ.data ?? [];
  const monitors = monitorsQ.data ?? [];
  const incidents = incidentsQ.data ?? [];
  const open = incidents.filter((i) => i.state === "open");

  const projectsQ = useQuery({
  queryKey: ["all-projects"],
  queryFn: async () => {
    const rows = await Promise.all(
      workspaces.map((ws) =>
        get(api.GET("/workspaces/{workspaceId}/projects", { params: { path: { workspaceId: ws.id } } }))
      )
    );
    return rows.flatMap((r, i) =>
      (r?.projects ?? []).map((p: Project) => ({ ...p, workspaceName: workspaces[i]!.name } as ProjectWithWS))
    );
  },
  enabled: workspacesQ.data !== undefined,
  staleTime: 30_000,
});

const projects = projectsQ.data ?? [];
  const projectsLoading = projectsQ.isPending;
  const projectsError = projectsQ.error;

  /** Each project's own monitors + domains, fetched with the X-Crowsnest-Project header. */
  const vitalsQ = useQuery({
    queryKey: ["all-project-vitals"],
    queryFn: async () => {
      const rows = await Promise.all(
        projects.map((p) =>
          (async () => {
            const [m, d] = await Promise.all([
              get<{ monitors: Monitor[] }>(api.GET("/monitors", { params: { header: { "X-Crowsnest-Project": p.id } } })),
              get<{ domains: DomainSummary[] }>(api.GET("/domains", { params: { header: { "X-Crowsnest-Project": p.id } } })),
            ]);
            return { project: p, monitors: m?.monitors ?? [], domains: d?.domains ?? [] };
          })()
        )
      );
      return rows;
    },
    enabled: projects.length > 0,
    staleTime: 30_000,
  });

  const vitalsByProject = useMemo(() => {
    const map = new Map<string, ProjectVitals>();
    for (const v of vitalsQ.data ?? []) map.set(v.project.id, v);
    return map;
  }, [vitalsQ.data]);

  const projectEntities = useMemo(() => {
    const map = new Map<string, Entity[]>();
    for (const p of projects) {
      const v = vitalsByProject.get(p.id);
      const ents: Entity[] = [
        ...(v?.monitors ?? []).map(monitorEntity),
        ...(v?.domains ?? []).flatMap(domainEntities),
      ];
      map.set(p.id, ents);
    }
    return map;
  }, [projects, vitalsByProject]);

  const projectStatus = (p: Project): Status => worstStatus(projectEntities.get(p.id) ?? []);
  const ranked = useMemo(
    () => [...projects].sort((a, b) => statusRank[projectStatus(a)] - statusRank[projectStatus(b)] || a.name.localeCompare(b.name)),
    [projects, projectEntities],
  );

  const allEntities = useMemo(() => {
    const out: Entity[] = [];
    for (const ents of projectEntities.values()) out.push(...ents);
    return out;
  }, [projectEntities]);

  const watched = allEntities.filter((e) => !e.sample);
  const problems = watched.filter(isProblem);
  const state: Status =
    open.length > 0 ? "down" : problems.some((e) => e.status === "down") ? "down" : problems.length ? "warn" : watched.length ? worstStatus(watched) : "up";

  const needs = useMemo(() => needList(open, watched, t), [open, watched, t]);

  const chart = useMemo(() => {
    const withData = monitors.filter((m) => (m.latency?.length ?? 0) > 1 && m.status !== "paused");
    const n = Math.min(...withData.map((m) => m.latency!.length));
    if (!withData.length || !Number.isFinite(n)) return null;
    const rows = withData.map((m) => {
      const values = m.latency!.slice(-n);
      const last = values.slice(-4).reduce((a, b) => a + b, 0) / 4;
      const base = [...values].sort((a, b) => a - b)[Math.floor(values.length / 2)] ?? last;
      const score = (m.status === "down" ? 1e6 : m.status === "degraded" ? 1e5 : 0) + last / Math.max(1, base);
      return { m, values, score };
    });
    const lit = [...rows].sort((a, b) => b.score - a.score).slice(0, 4).filter((r) => r.score > 1.25 || r.m.status !== "up");
    const series: Series[] = rows.map((r) => {
      const k = lit.indexOf(r);
      return { id: r.m.id, name: r.m.name, values: r.values, color: k >= 0 ? DATA[k] : undefined };
    });
    const step = 15;
    const t0 = minutesOf(Date.now()) - (n - 1) * step;
    const starts = open.map((i) => minutesOf(i.startedAt)).filter((m) => m >= t0);
    const marks = (changesQ.data ?? [])
      .map((c) => ({ min: minutesOf(c.confirmedAt), label: `${c.domainName} ${c.section}` }))
      .filter((c) => c.min >= t0)
      .slice(0, 6);
    return { series, t0, step, lit: lit.map((r) => r.m), marks, shadeFrom: starts.length ? Math.min(...starts) : undefined };
  }, [monitors, open, changesQ.data]);

  const live = monitors.filter((m) => m.status !== "paused");
  const up = live.filter((m) => m.status === "up").length;
  const first = needs[0];
  const coming = (calendarQ.data ?? [])
    .map((e) => ({ ...e, date: parseDate(e.startsAt) }))
    .filter((e) => daysUntil(e.date) >= 0 && daysUntil(e.date) <= 60 && e.kind !== "incident")
    .slice(0, 6);
  const changes = (changesQ.data ?? []).slice(0, 6);

  const headline =
    open.length === 1
      ? t("home.incidentOpen", { title: open[0]!.title })
      : open.length > 1
        ? t("home.incidentsOpen", { count: open.length })
        : problems.length === 1
          ? first?.title ?? ""
          : problems.length > 1
            ? t("home.thingsNeedYou", { count: problems.length })
            : watched.length
              ? t("home.allClear")
              : t("home.nothingYet");

  const openProject = async (projectId: string) => {
    // Switch to the project so the destination page resolves against it, then navigate to its home.
    try {
      await api.GET("/workspaces", { params: { header: { "X-Crowsnest-Project": projectId } } });
      qc.invalidateQueries();
      navigate("/monitors");
    } catch {
      app.toast("Could not switch project.", { tone: "down" });
    }
  };

  if (loading || error || projectsLoading || projectsError) return <QueryState loading={loading || projectsLoading} error={error ?? projectsError}>{null}</QueryState>;

  return (
    <div className="page">
      <section className="card hero" data-state={state}>
        <div className="hero-in home-hero">
          <div className="hero-flag">
            <Pennant status={state} size={50} wave={state !== "up"} />
          </div>
          <div style={{ minWidth: 0 }}>
            <header className="ph">
              <div>
                <h1 className="hero-h">{headline}</h1>
                <p className="hero-p">
                  {watched.length
                    ? t("home.summary", { up, live: live.length, domains: watched.filter((e) => e.kind === "domain").length })
                    : t("home.startHint")}
                  {coming[0] ? ` ${t("home.nextRenewal", { what: coming[0].title, days: daysUntil(coming[0].date) })}` : ""}
                </p>
              </div>
            </header>
            <div className="hero-act">
              {open[0] ? (
                <Link className="btn pri" to={`/incidents/${open[0].id}`}>
                  {t("home.openIncident")}
                  <IconArrowUpRight size={15} />
                </Link>
              ) : first ? (
                <NeedAction need={first} primary />
              ) : (
                <Link className="btn pri" to="/monitors?add=1">
                  <IconPlus size={15} />
                  {t("overview.addMonitor")}
                </Link>
              )}
              <Link className="btn ghost" to="/domains?add=1">
                <IconWorld size={15} />
                {t("overview.addDomain")}
              </Link>
            </div>
            {needs.length > 0 && (
              <ol className="needs" aria-label={t("home.needsYou")}>
                {needs.slice(0, 5).map((n) => (
                  <li key={n.id}>
                    <Pennant status={n.status} size={14} />
                    <span className="needs-t">
                      <b>{n.title}</b>
                      <span>{n.detail}</span>
                    </span>
                    <NeedAction need={n} />
                  </li>
                ))}
                {needs.length > 5 && <li className="needs-more">{t("home.moreNeeds", { count: needs.length - 5 })}</li>}
              </ol>
            )}
          </div>
        </div>
      </section>

      {vitalsQ.isError && ranked.length > 0 ? (
        <section className="card" style={{ padding: "18px 28px 22px" }}>
          <div className="ph" style={{ display: "flex", alignItems: "center", gap: 10 }}>
            <IconAlertTriangle size={16} stroke={2} />
            <span style={{ fontSize: 13, color: "var(--text-2)" }}>{t("home.projectsError")}</span>
          </div>
        </section>
      ) : ranked.length > 0 && (
        <section className="card">
          <header className="ph" style={{ padding: "18px 28px 10px", borderBottom: "1px solid var(--line-2)", display: "flex", alignItems: "center", justifyContent: "space-between", gap: 10 }}>
            <div>
              <h2 className="ph" style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{t("home.projects")}</h2>
              <p style={{ margin: "2px 0 0", fontSize: 13, color: "var(--text-2)" }}>{t("home.projectsSub", { count: ranked.length })}</p>
            </div>
          </header>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(270px, 1fr))", gap: 16, padding: "0 28px 22px" }}>
            {ranked.map((p) => (
              <ProjectCard key={p.id} project={p} entities={projectEntities.get(p.id) ?? []} status={projectStatus(p)} t={t} onOpenProject={openProject} />
            ))}
          </div>
        </section>
      )}

      {chart && (
        <Card
          title={t("home.responseTime")}
          action={
            <span className="legend">
              {chart.lit.map((m, i) => (
                <button key={m.id} type="button" className="legend-i" onPointerEnter={() => setFocus(m.id)} onPointerLeave={() => setFocus(null)} onClick={() => app.inspect(`check:${m.id}`)}>
                  <i style={{ background: DATA[i] }} />
                  {m.name}
                </button>
              ))}
            </span>
          }
        >
          <p className="sub" style={{ margin: "-4px 0 12px" }}>
            {chart.lit.length ? t("home.chartLit", { lit: chart.lit.length, total: chart.series.length }) : t("home.chartQuiet", { total: chart.series.length })}
          </p>
          <SeriesChart series={chart.series} t0={chart.t0} step={chart.step} unit={ms} h={220} focus={focus} onFocus={setFocus} onPick={(id) => app.inspect(`check:${id}`)} marks={chart.marks} shadeFrom={chart.shadeFrom} />
        </Card>
      )}

      {watched.length > 0 && (
        <Card
          title={t("home.everything")}
          action={
            <Seg
              size="sm"
              label={t("home.show")}
              items={[
                { value: "all", label: `${t("home.all")} ${watched.length}` },
                { value: "problems", label: `${t("home.needsYou")} ${problems.length}` },
              ]}
              value={only}
              onChange={setOnly}
            />
          }
        >
          <p className="sub" style={{ margin: "-4px 0 14px" }}>{t("home.fieldHint")}</p>
          <Fleet only={only} entities={watched} />
        </Card>
      )}

      <div className="grid2 even">
        <Card title={t("overview.recentChanges")} action={<Link to="/domains">{t("nav.domains")}</Link>} pad={false}>
          {changes.length === 0 ? (
            <p className="empty-line">{t("overview.noConfirmedChanges")}</p>
          ) : (
            <ul className="rows">
              {changes.map((c) => (
                <li key={c.id}>
                  <button type="button" className="row" onClick={() => app.inspect(`domain:${c.domainName}`)}>
                    <span className="row-ico">
                      <IconGitCompare size={14} />
                    </span>
                    <span style={{ minWidth: 0 }}>
                      <span className="row-t">{c.domainName}</span>
                      <span className="sub">
                        {c.section}: {c.path}
                      </span>
                    </span>
                    <span className="row-time">{when(c.confirmedAt)}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </Card>
        <Card title={t("home.comingUp")} action={<Link to="/calendar">{t("nav.calendar")}</Link>} pad={false}>
          {coming.length === 0 ? (
            <p className="empty-line">{t("overview.noExpiryOrIncident")}</p>
          ) : (
            <ul className="rows">
              {coming.map((e) => {
                const I = kindIcon[e.kind] ?? IconCalendarDue;
                const d = daysUntil(e.date);
                return (
                  <li key={e.id}>
                    <button type="button" className="row" onClick={() => app.inspect(e.kind === "cert" ? `cert:${e.domainName}` : `domain:${e.domainName}`)}>
                      <span className="row-ico" data-bad={d <= 14 || undefined}>
                        <I size={14} />
                      </span>
                      <span style={{ minWidth: 0 }}>
                        <span className="row-t">{e.title}</span>
                        <span className="sub">{e.domainName}</span>
                      </span>
                      <span className="days" data-soon={d <= 14 || undefined}>
                        <b>{d}</b> {t("home.days")}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </Card>
      </div>

      {watched.length === 0 && (
        <Card title={t("home.startTitle")}>
          <div className="start">
            <Link className="start-i" to="/monitors?add=1">
              <IconActivityHeartbeat size={20} />
              <b>{t("overview.addMonitor")}</b>
              <span>{t("home.startCheck")}</span>
            </Link>
            <Link className="start-i" to="/domains?add=1">
              <IconWorld size={20} />
              <b>{t("overview.addDomain")}</b>
              <span>{t("home.startDomain")}</span>
            </Link>
            <Link className="start-i" to="/integrations">
              <IconArrowUpRight size={20} />
              <b>{t("nav.integrations")}</b>
              <span>{t("home.startConnect")}</span>
            </Link>
          </div>
        </Card>
      )}
    </div>
  );
}

function ProjectCard({ project, entities, status, t, onOpenProject }: { project: ProjectWithWS; entities: Entity[]; status: Status; t: (k: string, v?: Record<string, string | number>) => string; onOpenProject: (projectId: string) => void }) {
  const bad = entities.filter(isProblem).sort(byStatus);
  const upCount = entities.filter((e) => e.status === "up").length;
  const total = entities.length;
  return (
    <Card
      title={
        <div style={{ display: "flex", alignItems: "baseline", gap: 8 }}>
          <span style={{ fontSize: 15, fontWeight: 600 }}>{project.name}</span>
          <span style={{ fontSize: 12, color: "var(--text-2)" }}>{project.workspaceName ? ` · ${project.workspaceName}` : ""}</span>
          <span style={{ marginLeft: "auto" }}><Pennant status={status} size={13} /></span>
        </div>
      }
      action={
        total === 0 ? (
          <span style={{ fontSize: 12, color: "var(--text-2)" }}>{t("home.noChecks")}</span>
        ) : (
          <span style={{ fontSize: 12, color: "var(--text-2)", fontVariantNumeric: "tabular-nums" }}>
            {upCount} {t("home.up")} · {total - upCount} {t("home.down")}
          </span>
        )
      }
    >
      <p className="sub" style={{ margin: "-4px 0 12px" }}>
        {bad.length === 0 ? t("home.allQuiet") : bad.slice(0, 3).map((e) => <span key={e.id} style={{ display: "block", fontSize: 12.5, color: statusColor(e.status), whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }}>{e.name}</span>)}
        {bad.length > 3 && <span style={{ display: "block", fontSize: 12.5, color: "var(--text-3)" }}>{t("home.moreProblems", { count: bad.length - 3 })}</span>}
      </p>
      {bad.length ? (
        <Link to={bad[0]!.href} className="btn sm" style={{ marginTop: 8 }}>
          {t("home.openProblem")}
          <IconArrowUpRight size={13} />
        </Link>
      ) : (
        <button type="button" className="btn sm" style={{ marginTop: 8 }} onClick={() => onOpenProject(project.id)}>
          {t("home.openProject")}
          <IconArrowUpRight size={13} />
        </button>
      )}
    </Card>
  );
}

function statusColor(s: Status) {
  return { up: "var(--green)", warn: "var(--amber)", down: "var(--red)", off: "var(--text-3)" }[s];
}

function NeedAction({ need, primary }: { need: Need; primary?: boolean }) {
  const app = useApp();
  const cls = primary ? "btn pri" : "btn sm";
  if (need.to) return <Link className={cls} to={need.to}>{need.action}</Link>;
  return (
    <button type="button" className={cls} onClick={() => need.inspect && app.inspect(need.inspect)}>
      {need.action}
    </button>
  );
}

function when(iso: string) {
  const m = minutesOf(iso);
  const days = Math.floor(m / 1440);
  if (days === 0) return hm(m);
  if (days === -1) return `yesterday ${hm(m)}`;
  return new Date(iso).toLocaleDateString("en", { month: "short", day: "numeric" });
}

/** One ranked list across modules: incidents, then failing checks, then what expires soonest. */
function needList(open: Incident[], watched: Entity[], t: (k: string, v?: Record<string, string | number>) => string): Need[] {
  const out: Need[] = open.map((i) => ({
    id: `incident:${i.id}`,
    status: "down",
    title: i.title,
    detail: t("home.incidentDetail", { monitor: i.monitorName ?? "", since: when(i.startedAt) }),
    action: t("home.openIncident"),
    to: `/incidents/${i.id}`,
  }));
  for (const e of watched.filter(isProblem).sort(byStatus)) {
    out.push({
      id: e.id,
      status: e.status,
      title: e.kind === "check" ? `${e.name} ${e.status === "down" ? t("home.isDown") : t("home.isSlow")}` : `${e.name}: ${e.value}`,
      detail: e.note ?? e.sub,
      action: t("home.look"),
      inspect: e.id,
    });
  }
  return out;
}

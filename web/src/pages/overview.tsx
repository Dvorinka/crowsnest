import { IconActivityHeartbeat, IconAlertTriangle, IconArrowUpRight, IconCalendarDue, IconCertificate, IconGitCommit, IconGitCompare, IconPlus, IconTool, IconWorld } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useNavigate } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { keys, useActiveProjectId, useCalendar, useChangeEvents, useChanges, useIncidents, useIncidentSightline, useIngestSources, useMonitors, useOnCallCurrent, useWorkspaces, type DomainSummary, type Incident, type InboxMiss, type Monitor, type Project, type ProjectModule } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { isProblem, byStatus, type Entity } from "@/components/pennant/entity";
import { chartMarks, projectOrderRank, runsOutNext } from "@/components/pennant/home-signals";
import { domainEntities, monitorEntity } from "@/lib/entities";
import { Fleet } from "@/components/pennant/Fleet";
import { Card, Pennant, Seg, StatusPill, type Status } from "@/components/pennant/kit";
import { hm, minutesOf } from "@/components/pennant/lib";
import { SeriesChart, type Series } from "@/components/charts";
import { useApp } from "@/components/pennant/state";
import { daysUntil, parseDate } from "@/lib/format";
import { worstStatus } from "@/lib/browser-status";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";

const DATA = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];
const ms = (v: number) => (Number.isNaN(v) ? "no data" : v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);
const fmtNum = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });
const kindIcon = { domain: IconWorld, cert: IconCertificate, maintenance: IconTool, incident: IconAlertTriangle };

type Need = { id: string; status: Status; name: string; title: string; detail: string; action: string; cue: string; to?: string; inspect?: string; projectId?: string; projectName?: string };
type ProjectWithWS = Project & { workspaceName: string };
type ScopedIncident = Incident & { projectId: string; projectName: string };

/** One project's live signals, distinguishing disabled modules from genuine errors. */
type ProjectVitals = {
  project: ProjectWithWS;
  monitors: Monitor[];
  domains: DomainSummary[];
  incidents: Incident[];
  misses: InboxMiss[];
  uptimeOn: boolean;
  domainsOn: boolean;
  inboxOn: boolean;
  error?: string;
};

/** Home: what needs a person now, then every project side by side, worst first, then everything we watch. */
export function Overview() {
  const { t, lang } = useTranslate();
  const app = useApp();
  const uptimeEnabled = useModuleEnabled("uptime");
  const domainsEnabled = useModuleEnabled("domains");
  const activeProjectId = useActiveProjectId();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const workspacesQ = useWorkspaces();
  const monitorsQ = useMonitors(uptimeEnabled);
  const incidentsQ = useIncidents(uptimeEnabled);
  const calendarQ = useCalendar(uptimeEnabled);
  const changesQ = useChanges(domainsEnabled);
  const changeEventsQ = useChangeEvents(app.env);
  const ingestSourcesQ = useIngestSources();
  const onCallQ = useOnCallCurrent();
  const [only, setOnly] = useState<"all" | "problems">("all");
  const [focus, setFocus] = useState<string | null>(null);

  const loading = workspacesQ.isPending || (uptimeEnabled && (monitorsQ.isPending || incidentsQ.isPending));
  const error = workspacesQ.error ?? (uptimeEnabled ? monitorsQ.error ?? incidentsQ.error : null);
  const workspaces = workspacesQ.data ?? [];
  const monitors = uptimeEnabled ? (monitorsQ.data ?? []) : [];
  const incidents = uptimeEnabled ? (incidentsQ.data ?? []) : [];

  const projectsQ = useQuery({
    queryKey: ["all-projects", workspaces.map((w) => w.id).join(",")],
    queryFn: async () => {
      const rows = await Promise.all(
        workspaces.map(async (ws) => {
          const { data, error } = await api.GET("/workspaces/{workspaceId}/projects", { params: { path: { workspaceId: ws.id } } });
          if (error) throw new Error("Could not load projects.");
          return (data?.projects ?? []).map((p: Project) => ({ ...p, workspaceName: ws.name } as ProjectWithWS));
        }),
      );
      return rows.flat();
    },
    enabled: workspacesQ.data !== undefined,
    staleTime: 30_000,
    placeholderData: (prev) => prev,
  });

  const projects = projectsQ.data ?? [];
  const projectsLoading = projectsQ.isPending;
  const projectsError = projectsQ.error;

  /** Each project's own module flags, monitors and domains, fetched with X-Crowsnest-Project.
   *  One project's failure is captured on that project only, so a failing read never
   *  takes the other projects down with it and never reads as healthy. */
  const vitalsQ = useQuery({
    queryKey: ["all-project-vitals", activeProjectId, projects.map((p) => p.id).join(",")],
    queryFn: async () => {
      return Promise.all(
        projects.map(async (p): Promise<ProjectVitals> => {
          try {
            const modRes = await api.GET("/project-modules", { params: { header: { "X-Crowsnest-Project": p.id } } });
            if (modRes.error || !modRes.data) {
              return { project: p, monitors: [], domains: [], incidents: [], misses: [], uptimeOn: false, domainsOn: false, inboxOn: false, error: "modules" };
            }
            const mods = modRes.data.modules as ProjectModule[];
            const uptimeOn = mods.some((m) => m.module === "uptime" && m.enabled);
            const domainsOn = mods.some((m) => m.module === "domains" && m.enabled);
            const inboxOn = mods.some((m) => m.module === "inbox" && m.enabled);
            const [mRes, dRes, iRes, missRes] = await Promise.all([
              uptimeOn ? api.GET("/monitors", { params: { header: { "X-Crowsnest-Project": p.id } } }) : Promise.resolve({ data: { monitors: [] as Monitor[] }, error: undefined }),
              domainsOn ? api.GET("/domains", { params: { header: { "X-Crowsnest-Project": p.id } } }) : Promise.resolve({ data: { domains: [] as DomainSummary[] }, error: undefined }),
              uptimeOn ? api.GET("/incidents", { params: { header: { "X-Crowsnest-Project": p.id } } }) : Promise.resolve({ data: { incidents: [] as Incident[] }, error: undefined }),
              inboxOn ? api.GET("/projects/{id}/inbox/misses", { params: { path: { id: p.id }, header: { "X-Crowsnest-Project": p.id } } }) : Promise.resolve({ data: { misses: [] as InboxMiss[] }, error: undefined }),
            ]);
            if (mRes.error || dRes.error || iRes.error || missRes.error) {
              return { project: p, monitors: [], domains: [], incidents: [], misses: [], uptimeOn, domainsOn, inboxOn, error: "signals" };
            }
            return {
              project: p,
              monitors: mRes.data?.monitors ?? [],
              domains: dRes.data?.domains ?? [],
              incidents: iRes.data?.incidents ?? [],
              misses: (missRes.data?.misses ?? []) as InboxMiss[],
              uptimeOn,
              domainsOn,
              inboxOn,
            };
          } catch {
            return { project: p, monitors: [], domains: [], incidents: [], misses: [], uptimeOn: false, domainsOn: false, inboxOn: false, error: "signals" };
          }
        }),
      );
    },
    enabled: projects.length > 0,
    staleTime: 30_000,
    placeholderData: (prev) => prev,
  });

  const vitalsByProject = useMemo(() => {
    const map = new Map<string, ProjectVitals>();
    for (const v of vitalsQ.data ?? []) map.set(v.project.id, v);
    return map;
  }, [vitalsQ.data]);

  /** True when any project's signals could not be read. The page must never call a failed read healthy. */
  const readFailed = vitalsQ.isError || (vitalsQ.data ?? []).some((v) => Boolean(v.error));
  const projectReadFailed = (p: Project) => vitalsQ.isError || Boolean(vitalsByProject.get(p.id)?.error);

  const { projectEntities, entityProject } = useMemo(() => {
    const map = new Map<string, Entity[]>();
    const owners = new Map<string, string>();
    for (const p of projects) {
      const v = vitalsByProject.get(p.id);
      const ents: Entity[] = [
        ...(v?.monitors ?? []).map(monitorEntity),
        ...(v?.domains ?? []).flatMap(domainEntities),
      ];
      map.set(p.id, ents);
      for (const e of ents) owners.set(e.id, p.id);
    }
    return { projectEntities: map, entityProject: owners };
  }, [projects, vitalsByProject]);

  const projectStatus = (p: Project): Status => {
    const v = vitalsByProject.get(p.id);
    if (v?.error || (v && !v.uptimeOn && !v.domainsOn)) return "off";
    return worstStatus(projectEntities.get(p.id) ?? []);
  };
  // Worst first. A project whose read failed ranks with "warn" (it needs a person)
  // instead of sinking below healthy projects.
  const ranked = useMemo(
    () =>
      [...projects].sort(
        (a, b) =>
          projectOrderRank(projectStatus(a), projectReadFailed(a)) - projectOrderRank(projectStatus(b), projectReadFailed(b)) ||
          a.name.localeCompare(b.name),
      ),
    [projects, vitalsByProject, projectEntities, vitalsQ.isError],
  );

  const allEntities = useMemo(() => {
    const out: Entity[] = [];
    for (const ents of projectEntities.values()) out.push(...ents);
    return out;
  }, [projectEntities]);

  const allOpenIncidents = useMemo<ScopedIncident[]>(() => {
    if (vitalsByProject.size > 0) {
      const rows: ScopedIncident[] = [];
      for (const v of vitalsByProject.values()) {
        for (const inc of v.incidents) {
          if (inc.state === "open") rows.push({ ...inc, projectId: v.project.id, projectName: v.project.name });
        }
      }
      return rows;
    }
    const activeProject = projects.find((p) => p.id === activeProjectId);
    return incidents
      .filter((i) => i.state === "open")
      .map((i) => ({ ...i, projectId: activeProjectId, projectName: activeProject?.name ?? "" }));
  }, [vitalsByProject, projects, activeProjectId, incidents]);
  const open = allOpenIncidents;
  const activeOpenIncident = open[0]?.projectId === activeProjectId ? open[0] : undefined;
  const heroSightlineQ = useIncidentSightline(activeOpenIncident?.id, Boolean(activeOpenIncident));
  const heroSightline = heroSightlineQ.data;
  const onCallSched = onCallQ.data?.schedules.find((s) => s.primary);
  const onCallPrimary = onCallSched?.primary;
  const onCallSecondary = onCallSched?.secondary;

  const projectNames = useMemo(() => new Map(projects.map((p) => [p.id, p.name])), [projects]);

  const watched = allEntities.filter((e) => !e.sample);
  const problems = watched.filter(isProblem);
  // A failed read is never healthy: it lowers the pennant to "warn" (or "off" when
  // nothing is watched at all) instead of flying green over data we could not read.
  const state: Status =
    open.length > 0
      ? "down"
      : problems.some((e) => e.status === "down")
        ? "down"
        : readFailed
          ? "warn"
          : problems.length
            ? "warn"
            : watched.length
              ? worstStatus(watched)
              : "off";

  const needs = useMemo(
    () => needList(open, watched, entityProject, projectNames, projects.length > 1, t),
    [open, watched, entityProject, projectNames, projects.length, t],
  );

  const chart = useMemo(() => {
    const withData = monitors.filter((m) => m.type !== "push" && (m.latency?.length ?? 0) > 1 && m.status !== "paused");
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
    const marks = chartMarks(changeEventsQ.data ?? [], domainsEnabled ? (changesQ.data ?? []) : [], t0);
    return { series, t0, step, lit: lit.map((r) => r.m), marks, shadeFrom: starts.length ? Math.min(...starts) : undefined };
  }, [monitors, open, domainsEnabled, changesQ.data, changeEventsQ.data]);

  const allMonitors = useMemo(
    () => (vitalsByProject.size > 0 ? Array.from(vitalsByProject.values()).flatMap((v) => v.monitors) : monitors),
    [vitalsByProject, monitors],
  );
  const live = allMonitors.filter((m) => m.status !== "paused");
  const up = live.filter((m) => m.status === "up").length;
  const warnChecks = live.filter((m) => m.status === "degraded").length;
  const downChecks = live.filter((m) => m.status === "down").length;
  const checksSummary =
    downChecks > 0 && warnChecks > 0
      ? t("home.checksProblemSummary", { down: downChecks, slow: warnChecks })
      : downChecks > 0
        ? t("home.checksDownOnly", { count: downChecks })
        : warnChecks > 0
          ? t("home.checksSlowOnly", { count: warnChecks })
          : t("home.checksAllUp");
  const domainCount = watched.filter((e) => e.kind === "domain").length;
  const domainProblems = watched.filter((e) => (e.kind === "domain" || e.kind === "cert") && isProblem(e)).length;
  const activeSources = (ingestSourcesQ.data?.sources ?? []).filter((s) => s.acceptedCount > 0).length;
  const ingestTotal = (ingestSourcesQ.data?.sources ?? []).reduce((acc, s) => acc + s.acceptedCount, 0);
  const first = needs[0];
  const coming = (uptimeEnabled ? (calendarQ.data ?? []) : [])
    .map((e) => ({ ...e, date: parseDate(e.startsAt) }))
    .filter((e) => daysUntil(e.date) >= 0 && daysUntil(e.date) <= 60 && e.kind !== "incident")
    .sort((a, b) => daysUntil(a.date) - daysUntil(b.date))
    .slice(0, 6);
  const changes = (domainsEnabled ? (changesQ.data ?? []) : []).slice(0, 6);
  const latestDeploy = (changeEventsQ.data ?? [])[0];

  /** "Runs out next": real domain and certificate expiries across every project, soonest first. */
  const runsOut = useMemo(() => runsOutNext(watched, 6), [watched]);
  /** The edge lane: the current signal at the right edge, one lane per module that is on. */
  const vitalsReady = vitalsQ.data !== undefined;
  const anyUptime = vitalsReady ? (vitalsQ.data ?? []).some((v) => v.uptimeOn && !v.error) : uptimeEnabled;
  const anyDomains = vitalsReady ? (vitalsQ.data ?? []).some((v) => v.domainsOn && !v.error) : domainsEnabled;
  const anyInbox = vitalsReady ? (vitalsQ.data ?? []).some((v) => v.inboxOn && !v.error) : false;
  const allMisses = (vitalsQ.data ?? []).flatMap((v) => v.misses.map((m) => ({ ...m, projectName: v.project.name })));
  const worstMiss = [...allMisses].sort((a, b) => b.overdueMinutes - a.overdueMinutes)[0];
  const checkEnts = watched.filter((e) => e.kind === "check" && e.status !== "off");
  const domEnts = watched.filter((e) => e.kind === "domain" || e.kind === "cert");
  const worstCheck = [...checkEnts].sort(byStatus)[0];
  const worstDom = [...domEnts].sort(byStatus)[0];
  /** The services table: every real check and domain we watch, worst first. No sample rows. */
  const servicesRows = useMemo(() => [...watched].sort(byStatus), [watched]);
  const kindLabel = (kind: string) =>
    kind === "check" ? t("home.kindCheck") : kind === "domain" ? t("home.kindDomain") : kind === "cert" ? t("home.kindCert") : kind === "host" ? t("home.kindHost") : kind;
  const statusLabel = (s: Status) => (s === "up" ? t("common.up") : s === "warn" ? t("common.degraded") : s === "down" ? t("common.down") : t("monitors.paused"));

  const headline =
    open.length === 1
      ? t("home.incidentOpen", { title: open[0]!.title })
      : open.length > 1
        ? t("home.incidentsOpen", { count: open.length })
        : problems.length === 1
          ? first?.title ?? ""
          : problems.length > 1
            ? t("home.thingsNeedYou", { count: problems.length })
            : readFailed
              ? t("home.projectsUnread")
              : watched.length
                ? t("home.allClear")
                : t("home.nothingYet");

  const openProject = async (projectId: string, destination = "/monitors") => {
    try {
      if (projectId !== activeProjectId) {
        const { error } = await api.GET("/workspaces", { params: { header: { "X-Crowsnest-Project": projectId } } });
        if (error) throw new Error("switch failed");
        // Drop in-flight reads from the previous project so a late response never lands
        // in a cache the new project reads; keys are partitioned by project as well.
        await qc.cancelQueries();
        await qc.refetchQueries({ queryKey: keys.me });
        await Promise.all([
          qc.invalidateQueries({ queryKey: keys.projectModules(projectId) }),
          qc.invalidateQueries({ queryKey: ["all-project-vitals"] }),
          qc.invalidateQueries({ queryKey: keys.workspaces }),
        ]);
      }
      navigate(destination);
    } catch {
      app.toast("Could not switch project.", { tone: "down" });
    }
  };

  const inspectEntity = async (entityId: string) => {
    const owner = entityProject.get(entityId);
    if (!owner || owner === activeProjectId) {
      app.inspect(entityId);
      return;
    }
    await openProject(owner, `/?entity=${encodeURIComponent(entityId)}`);
  };

  if (loading || error || projectsLoading || projectsError) return <QueryState loading={loading || projectsLoading} error={error ?? projectsError}>{null}</QueryState>;

  return (
    <div className="page">
      <section className="card hero" data-state={state}>
        <div className="hero-in home-hero">
          <div className="hero-flag">
            <Pennant status={state} size={48} wave={state !== "up"} />
          </div>
          <div style={{ minWidth: 0 }}>
            <header className="ph">
              <div>
                <h1 className="hero-h">{headline}</h1>
                <p className="hero-p">
                  {watched.length
                    ? t("home.summary", { up, live: live.length, domains: domainCount })
                    : t("home.startHint")}
                  {coming[0] ? ` ${t("home.nextRenewal", { what: coming[0].title, days: daysUntil(coming[0].date) })}` : ""}
                </p>
                {heroSightline?.hasSufficientData && (
                  <p className="sub" style={{ margin: "6px 0 0", maxWidth: "68ch" }}>
                    <Link to={`/incidents/${activeOpenIncident!.id}`} style={{ color: "inherit", textDecoration: "none" }}>
                      {t("alerts.sightlineTitle")}: {lang === "cs" ? heroSightline.summaryCs : heroSightline.summaryEn}
                    </Link>
                  </p>
                )}
              </div>
            </header>
            <div className="hero-act">
              {open[0] ? (
                open[0].projectId && open[0].projectId !== activeProjectId ? (
                  <button type="button" className="btn pri" onClick={() => void openProject(open[0]!.projectId, `/incidents/${open[0]!.id}`)}>
                    {t("home.openIncident")}
                  </button>
                ) : (
                  <Link className="btn pri" to={`/incidents/${open[0].id}`}>
                    {t("home.openIncident")}
                  </Link>
                )
              ) : first ? (
                <NeedAction need={first} primary activeProjectId={activeProjectId} onInspect={inspectEntity} onOpenProject={openProject} />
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
          </div>

          {needs.length > 0 ? (
            <ol className="needs" aria-label={t("home.needsYou")}>
              {needs.slice(0, 5).map((n) => (
                <li key={n.id}>
                  <NeedRow need={n} activeProjectId={activeProjectId} onInspect={inspectEntity} onOpenProject={openProject} />
                </li>
              ))}
              {needs.length > 5 && <li className="needs-more">{t("home.moreNeeds", { count: needs.length - 5 })}</li>}
            </ol>
          ) : (
            <aside className="horizon" aria-label={t("home.horizon")}>
              <div className="horizon-h">{t("home.horizon")}</div>
              {!latestDeploy && coming.length === 0 && changes.length === 0 ? (
                <p className="m-0 text-[13px] text-text-3">{t("home.horizonQuiet")}</p>
              ) : (
                <ul className="horizon-list">
                  {latestDeploy && (
                    <li>
                      <Link className="horizon-item" to={latestDeploy.entityId ? `/entities/${encodeURIComponent(latestDeploy.entityId)}` : "/events"}>
                        <span className="row-ico">
                          <IconGitCommit size={14} />
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className="block truncate font-medium">{latestDeploy.version ? `${latestDeploy.kind} ${latestDeploy.version}` : latestDeploy.title}</span>
                          <span className="sub">{t("home.horizonDeploy")}, {when(latestDeploy.occurredAt)}</span>
                        </span>
                      </Link>
                    </li>
                  )}
                  {coming.slice(0, 2).map((e) => {
                    const I = kindIcon[e.kind] ?? IconCalendarDue;
                    return (
                      <li key={e.id}>
                        <Link className="horizon-item" to={e.domainName ? `/domains/${encodeURIComponent(e.domainName)}` : "/calendar"}>
                          <span className="row-ico">
                            <I size={14} />
                          </span>
                          <span className="min-w-0 flex-1">
                            <span className="block truncate font-medium">{e.title}</span>
                            <span className="sub">{e.domainName}</span>
                          </span>
                          <span className="row-time tabular-nums">{t("home.horizonDue", { days: daysUntil(e.date) })}</span>
                        </Link>
                      </li>
                    );
                  })}
                </ul>
              )}
            </aside>
          )}
        </div>
        <div className="vitals-strip" role="group" aria-label="Quick overview">
          <Link to="/monitors" className="vital-cell">
            <span className="vital-k">{t("home.vitalsChecks")}</span>
            <b className="vital-v">{live.length ? `${up} / ${live.length}` : "0"}</b>
            {live.length > 0 ? (
              <>
                <span className="vital-bar" aria-hidden="true">
                  {up > 0 && <i style={{ flex: up, background: "var(--green)" }} />}
                  {warnChecks > 0 && <i style={{ flex: warnChecks, background: "var(--amber-fill)" }} />}
                  {downChecks > 0 && <i style={{ flex: downChecks, background: "var(--red)" }} />}
                </span>
                <span className="vital-sub" data-tone={downChecks > 0 ? "down" : warnChecks > 0 ? "warn" : undefined}>
                  {checksSummary}
                </span>
              </>
            ) : (
              <span className="vital-sub">{t("home.noChecks")}</span>
            )}
          </Link>
          <Link to="/domains" className="vital-cell">
            <span className="vital-k">{t("home.vitalsDomains")}</span>
            <b className="vital-v">{domainCount}</b>
            <span className="vital-sub" data-tone={domainProblems > 0 ? "warn" : undefined}>
              {domainCount === 0 ? "-" : domainProblems > 0 ? t("home.domainsExpiring", { count: domainProblems }) : t("home.domainsAllHealthy")}
            </span>
          </Link>
          <Link to="/integrations" className="vital-cell">
            <span className="vital-k">{t("home.vitalsIngest")}</span>
            <b className="vital-v">{fmtNum.format(ingestTotal)}</b>
            <span className="vital-sub">
              {activeSources === 0 ? t("home.ingestIdle") : activeSources === 1 ? t("home.ingestActiveOne") : t("home.ingestActive", { count: activeSources })}
            </span>
          </Link>
          {coming[0] ? (
            <Link to="/calendar" className="vital-cell">
              <span className="vital-k">{t("home.vitalsNextDue")}</span>
              <b className="vital-v">{t("home.horizonDue", { days: daysUntil(coming[0].date) })}</b>
              <span className="vital-sub">{coming[0].domainName ?? coming[0].title}</span>
            </Link>
          ) : (
            <Link to={latestDeploy?.entityId ? `/entities/${encodeURIComponent(latestDeploy.entityId)}` : "/events"} className="vital-cell">
              <span className="vital-k">{t("home.horizonDeploy")}</span>
              <b className="vital-v">{latestDeploy ? (latestDeploy.version || latestDeploy.title) : "-"}</b>
              <span className="vital-sub">{latestDeploy ? when(latestDeploy.occurredAt) : t("home.horizonQuiet")}</span>
            </Link>
          )}
        </div>
      </section>

      {(anyUptime || anyDomains || anyInbox || onCallPrimary) && (
        <Card title={t("home.edge")} sub={t("home.edgeSub")}>
          <div className="edge-lanes">
            {anyUptime && (
              <EdgeLaneRow
                href="/monitors"
                label={t("home.vitalsChecks")}
                status={checkEnts.length ? worstStatus(checkEnts) : "off"}
                figure={
                  vitalsQ.isPending && !vitalsReady
                    ? t("common.loading")
                    : checkEnts.length
                      ? t("statusPage.ratioUp", { up: checkEnts.filter((e) => e.status === "up").length, total: checkEnts.length })
                      : t("monitors.noMonitorsYet")
                }
                signal={worstCheck ? `${worstCheck.name}, ${worstCheck.value}` : undefined}
              />
            )}
            {anyDomains && (
              <EdgeLaneRow
                href="/domains"
                label={t("home.vitalsDomains")}
                status={domEnts.length ? worstStatus(domEnts) : "off"}
                figure={
                  vitalsQ.isPending && !vitalsReady
                    ? t("common.loading")
                    : domainCount
                      ? t("home.domainsWatched", { count: domainCount })
                      : t("domains.noDomainsYet")
                }
                signal={worstDom ? `${worstDom.name}, ${worstDom.value}` : undefined}
              />
            )}
            {anyInbox && (
              <EdgeLaneRow
                href="/inbox"
                label={t("home.vitalsInbox")}
                status={allMisses.length ? "down" : "up"}
                figure={vitalsQ.isPending && !vitalsReady ? t("common.loading") : allMisses.length ? t("home.inboxMisses", { count: allMisses.length }) : t("home.inboxClear")}
                signal={worstMiss ? `${worstMiss.conversation.subject}, +${worstMiss.overdueMinutes}m` : undefined}
              />
            )}
            {onCallPrimary && (
              <EdgeLaneRow
                href="/alerts"
                label={t("home.vitalsOnCall")}
                status="up"
                figure={onCallPrimary.userName}
                signal={onCallSecondary ? t("alerts.secondaryShort", { name: onCallSecondary.userName }) : onCallSched?.scheduleName}
              />
            )}
          </div>
        </Card>
      )}

      {vitalsQ.isError && ranked.length > 0 ? (
        <section className="card p-5">
          <div role="alert" className="flex items-center gap-2 text-[13px] text-danger-foreground">
            <IconAlertTriangle size={16} stroke={2} />
            <span>{t("home.projectsError")}</span>
          </div>
        </section>
      ) : ranked.length > 0 && (
        <Card
          title={t("home.projects")}
          sub={ranked.length === 1 ? t("home.projectsSubOne") : t("home.projectsSub", { count: ranked.length })}
          action={<Link className="btn ghost sm" to="/settings?tab=projects">{t("home.manageProjects")}</Link>}
        >
          <div className="grid gap-4 [grid-template-columns:repeat(auto-fit,minmax(260px,1fr))]">
            {ranked.map((p) => (
              <ProjectCard
                key={p.id}
                project={p}
                isCurrent={p.id === activeProjectId}
                vitals={vitalsByProject.get(p.id)}
                loadError={vitalsQ.isError}
                loadPending={vitalsQ.isPending}
                entities={projectEntities.get(p.id) ?? []}
                status={projectStatus(p)}
                t={t}
                onOpenProject={(dest) => void openProject(p.id, dest)}
              />
            ))}
          </div>
        </Card>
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
          <p className="sub" style={{ margin: "-4px 0 10px" }}>
            {chart.lit.length === 1
              ? t("home.chartLitOne", { total: chart.series.length })
              : chart.lit.length > 1
                ? t("home.chartLit", { lit: chart.lit.length, total: chart.series.length })
                : t("home.chartQuiet", { total: chart.series.length })}
          </p>
          <SeriesChart series={chart.series} t0={chart.t0} step={chart.step} unit={ms} h={220} focus={focus} onFocus={setFocus} onPick={(id) => app.inspect(`check:${id}`)} marks={chart.marks} shadeFrom={chart.shadeFrom} status={state} />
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
          <Fleet only={only} entities={watched} onInspect={(e) => void inspectEntity(e.id)} />
        </Card>
      )}

      {servicesRows.length > 0 && (
        <Card title={t("home.services")} sub={t("home.servicesSub")} pad={false}>
          <div className="t-scroll">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("monitors.name")}</th>
                  <th scope="col">{t("common.kind")}</th>
                  <th scope="col">{t("common.status")}</th>
                  <th scope="col">{t("common.detail")}</th>
                  {projects.length > 1 && <th scope="col">{t("common.project")}</th>}
                </tr>
              </thead>
              <tbody>
                {servicesRows.map((e) => {
                  const owner = entityProject.get(e.id);
                  return (
                    <tr key={e.id}>
                      <th scope="row" style={{ fontWeight: 500 }}>
                        <button type="button" className="t-cell-btn" onClick={() => void inspectEntity(e.id)}>
                          <Pennant status={e.status} size={13} />
                          {e.name}
                        </button>
                      </th>
                      <td>{kindLabel(e.kind)}</td>
                      <td>
                        <StatusPill status={e.status}>{statusLabel(e.status)}</StatusPill>
                      </td>
                      <td className="tabular-nums">{e.value}</td>
                      {projects.length > 1 && <td>{owner ? projectNames.get(owner) : ""}</td>}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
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
        <Card title={t("home.runsOutNext")} action={<Link to="/calendar">{t("nav.calendar")}</Link>} pad={false}>
          {runsOut.length === 0 ? (
            <p className="empty-line">{t("home.nothingRunsOut")}</p>
          ) : (
            <ul className="rows">
              {runsOut.map(({ entity: e, days: d }) => {
                const I = e.kind === "cert" ? IconCertificate : IconWorld;
                const owner = entityProject.get(e.id);
                return (
                  <li key={e.id}>
                    <button type="button" className="row" onClick={() => void inspectEntity(e.id)}>
                      <span className="row-ico" data-bad={d <= 14 || undefined}>
                        <I size={14} />
                      </span>
                      <span style={{ minWidth: 0 }}>
                        <span className="row-t">{e.name}</span>
                        <span className="sub">
                          {kindLabel(e.kind)}
                          {projects.length > 1 && owner ? `, ${projectNames.get(owner)}` : ""}
                        </span>
                      </span>
                      <span className="days" data-soon={d <= 14 || undefined}>
                        {d < 0 ? t("home.overdueBy", { days: -d }) : (
                          <>
                            <b>{d}</b> {t("home.days")}
                          </>
                        )}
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

function ProjectCard({
  project,
  isCurrent,
  vitals,
  loadError,
  loadPending,
  entities,
  status,
  t,
  onOpenProject,
}: {
  project: ProjectWithWS;
  isCurrent: boolean;
  vitals: ProjectVitals | undefined;
  /** The whole vitals query failed, so every project card shows the error, not an empty state. */
  loadError: boolean;
  loadPending: boolean;
  entities: Entity[];
  status: Status;
  t: (k: string, v?: Record<string, string | number>) => string;
  onOpenProject: (destination: string) => void;
}) {
  const bad = entities.filter(isProblem).sort(byUrgency);
  const upCount = entities.filter((e) => e.status === "up").length;
  const warnCount = entities.filter((e) => e.status === "warn").length;
  const downCount = entities.filter((e) => e.status === "down").length;
  const offCount = entities.filter((e) => e.status === "off").length;
  const total = entities.length;
  const checkCount = vitals?.monitors.length ?? 0;
  const domCount = vitals?.domains.length ?? 0;
  const hasError = Boolean(vitals?.error) || loadError;
  /** Still waiting for this project's first read: say so instead of showing an empty project. */
  const isLoading = !hasError && loadPending && !vitals;
  const disabled = vitals && !vitals.error && !vitals.uptimeOn && !vitals.domainsOn;
  const dest = bad[0]?.href ?? (vitals?.uptimeOn ? "/monitors" : vitals?.domainsOn ? "/domains" : "/settings?tab=modules");
  const countLine = `${checkCount === 1 ? t("home.checkOne") : t("home.checkMany", { count: checkCount })}, ${domCount === 1 ? t("home.domainOne") : t("home.domainMany", { count: domCount })}`;
  const compParts = [
    upCount > 0 ? `${upCount} ${t("home.up")}` : null,
    warnCount > 0 ? `${warnCount} ${t("home.slow")}` : null,
    downCount > 0 ? `${downCount} ${t("home.down")}` : null,
  ].filter(Boolean);
  return (
    <div className="proj-card" data-current={isCurrent || undefined}>
      <div className="flex items-start justify-between gap-2">
        <div className="min-w-0">
          <div className="flex items-center gap-2">
            <span className="truncate text-[15px] font-semibold">{project.name}</span>
            {isCurrent && <span className="tag">{t("home.current")}</span>}
          </div>
          <div className="truncate text-xs text-text-3">
            {total > 0 ? countLine : project.workspaceName}
          </div>
        </div>
        <Pennant status={status} size={14} />
      </div>
      {total > 0 && (
        <div className="space-y-1.5">
          <div className="proj-bar" aria-hidden="true">
            {upCount > 0 && <i style={{ flex: upCount, background: "var(--green)" }} />}
            {warnCount > 0 && <i style={{ flex: warnCount, background: "var(--amber-fill)" }} />}
            {downCount > 0 && <i style={{ flex: downCount, background: "var(--red)" }} />}
            {offCount > 0 && <i style={{ flex: offCount, background: "var(--line-3)" }} />}
          </div>
          {bad.length > 0 && compParts.length > 0 && <div className="text-[11.5px] text-text-3 tabular-nums">{compParts.join(", ")}</div>}
        </div>
      )}
      <div className="min-h-8 text-[13px] text-text-2">
        {hasError ? (
          <span className="text-danger-foreground">{t("home.projectLoadError")}</span>
        ) : isLoading ? (
          <span className="text-text-3">{t("common.loading")}</span>
        ) : disabled ? (
          <span className="text-text-3">{t("home.projectDisabled")}</span>
        ) : total === 0 ? (
          <span className="text-text-3">{t("home.noChecks")}</span>
        ) : bad.length === 0 ? (
          <span className="text-text-3 tabular-nums">
            {upCount} {t("home.up")}, {t("home.allQuiet").toLowerCase()}
          </span>
        ) : (
          <div className="space-y-0.5">
            {bad.slice(0, 2).map((e) => (
              <div key={e.id} className="truncate text-[12.5px]" style={{ color: statusColor(e.status) }}>
                {e.name}
              </div>
            ))}
            {bad.length > 2 && (
              <div className="text-[12px] text-text-3">
                {bad.length - 2 === 1 ? t("home.moreProblemsOne") : t("home.moreProblems", { count: bad.length - 2 })}
              </div>
            )}
          </div>
        )}
      </div>
      <div className="mt-auto">
        <button type="button" className="btn sm" onClick={() => onOpenProject(dest)}>
          {bad.length ? t("home.openProblem") : t("home.openProject")}
        </button>
      </div>
    </div>
  );
}

function statusColor(s: Status) {
  return { up: "var(--green)", warn: "var(--amber)", down: "var(--red)", off: "var(--text-3)" }[s];
}

/** One lane of the edge card: the current signal for one module at the right edge (now). */
function EdgeLaneRow({ href, label, status, figure, signal }: { href: string; label: string; status: Status; figure: string; signal?: string }) {
  return (
    <Link className="edge-lane" to={href}>
      <Pennant status={status} size={14} />
      <span className="edge-name">{label}</span>
      <span className="edge-fig tabular-nums">{figure}</span>
      {signal && <span className="edge-signal">{signal}</span>}
    </Link>
  );
}

function NeedRow({
  need,
  activeProjectId,
  onInspect,
  onOpenProject,
}: {
  need: Need;
  activeProjectId: string;
  onInspect: (id: string) => Promise<void>;
  onOpenProject: (projectId: string, dest: string) => Promise<void>;
}) {
  const inner = (
    <>
      <Pennant status={need.status} size={14} />
      <span className="needs-t">
        <b>{need.title}</b>
        <span>
          <span className="need-detail">{need.detail}</span>
          {need.projectName && <span className="need-proj">{need.projectName}</span>}
        </span>
      </span>
      <span className="need-cue" data-s={need.status}>{need.cue}</span>
    </>
  );
  if (need.to) {
    if (need.projectId && need.projectId !== activeProjectId) {
      return (
        <button type="button" className="need-row" onClick={() => void onOpenProject(need.projectId!, need.to!)}>
          {inner}
        </button>
      );
    }
    return (
      <Link className="need-row" to={need.to}>
        {inner}
      </Link>
    );
  }
  return (
    <button type="button" className="need-row" onClick={() => need.inspect && void onInspect(need.inspect)}>
      {inner}
    </button>
  );
}

function NeedAction({
  need,
  primary,
  activeProjectId,
  onInspect,
  onOpenProject,
}: {
  need: Need;
  primary?: boolean;
  activeProjectId: string;
  onInspect: (id: string) => Promise<void>;
  onOpenProject: (projectId: string, dest: string) => Promise<void>;
}) {
  const cls = primary ? "btn pri" : "btn sm";
  if (need.to) {
    if (need.projectId && need.projectId !== activeProjectId) {
      return (
        <button type="button" className={cls} onClick={() => void onOpenProject(need.projectId!, need.to!)}>
          {need.action}
        </button>
      );
    }
    return <Link className={cls} to={need.to}>{need.action}</Link>;
  }
  return (
    <button type="button" className={cls} onClick={() => need.inspect && void onInspect(need.inspect)}>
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

function parseExpiryDays(e: Entity): number {
  const match = e.value.match(/(-?\d+)\s*days?/);
  if (match) return Number(match[1]);
  if (e.value.toLowerCase().includes("expired")) return -1;
  return 9999;
}

function needUrgency(e: Entity): [number, number] {
  if (e.kind === "check" && e.status === "down") return [1, 0];
  if (e.kind === "check" && e.status === "warn") return [2, 0];
  if (e.kind === "domain" || e.kind === "cert") {
    const d = parseExpiryDays(e);
    if (d <= 0) return [3, d];
    if (e.status === "down") return [4, d];
    if (e.status === "warn") return [5, d];
  }
  return [6, 0];
}

function byUrgency(a: Entity, b: Entity): number {
  const [ta, sa] = needUrgency(a);
  const [tb, sb] = needUrgency(b);
  return ta - tb || sa - sb || a.name.localeCompare(b.name);
}

/** One ranked list across modules and projects: open incidents, down checks, degraded checks, then expiries soonest first. */
function needList(
  open: ScopedIncident[],
  watched: Entity[],
  entityProject: Map<string, string>,
  projectNames: Map<string, string>,
  showProject: boolean,
  t: (k: string, v?: Record<string, string | number>) => string,
): Need[] {
  const out: Need[] = open.map((i) => ({
    id: `incident:${i.id}`,
    status: "down",
    name: i.monitorName || i.title,
    title: i.title,
    detail: t("home.incidentDetail", { monitor: i.monitorName ?? "", since: when(i.startedAt) }),
    action: t("home.openIncident"),
    cue: "Open",
    to: `/incidents/${i.id}`,
    projectId: i.projectId,
    projectName: showProject ? i.projectName || undefined : undefined,
  }));
  const openMonitorIds = new Set(open.map((i) => i.monitorId));
  for (const e of watched.filter(isProblem).sort(byUrgency)) {
    if (e.kind === "check" && openMonitorIds.has(e.id.replace(/^check:/, ""))) continue;
    const expMatch = e.value.match(/(-?\d+)\s*days?/);
    const cue = e.kind === "check" ? (e.status === "down" ? "Down" : "Slow") : expMatch ? `${expMatch[1]} d` : t("home.look");
    const ownerId = entityProject.get(e.id);
    out.push({
      id: e.id,
      status: e.status,
      name: e.name,
      title: e.kind === "check" ? `${e.name} ${e.status === "down" ? t("home.isDown") : t("home.isSlow")}` : `${e.name}: ${e.value}`,
      detail: e.note ?? e.sub,
      action: t("home.inspectTarget", { name: e.name }),
      cue,
      inspect: e.id,
      projectId: ownerId,
      projectName: showProject && ownerId ? projectNames.get(ownerId) : undefined,
    });
  }
  return out;
}

import { useMemo } from "react";
import { useNavigate } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { keys, useActiveProjectId, useCalendar, useChangeEvents, useChanges, useIncidents, useIncidentSightline, useIngestSources, useMonitors, useOnCallCurrent, useWorkspaces, type DomainSummary, type Incident, type InboxMiss, type Monitor, type Project, type ProjectModule } from "@/api/hooks";
import type { Series } from "@/components/charts";
import { isProblem, byStatus, type Entity } from "@/components/pennant/entity";
import { chartMarks, projectOrderRank, runsOutNext } from "@/components/pennant/home-signals";
import { minutesOf } from "@/components/pennant/lib";
import type { Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { domainEntities, monitorEntity } from "@/lib/entities";
import { daysUntil, parseDate } from "@/lib/format";
import { worstStatus } from "@/lib/browser-status";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";
import { DATA, needList, type ProjectVitals, type ProjectWithWS, type ScopedIncident } from "./helpers";

export function useOverviewData() {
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

  return {
    t, lang, app, state, headline, loading, error, projectsLoading, projectsError,
    watched, open, first, activeProjectId, projects, coming, up, live, domainCount, domainProblems,
    ingestTotal, activeSources, heroSightline, activeOpenIncident, onCallPrimary, onCallSecondary, onCallSched,
    needs, latestDeploy, changes, chart, vitalsQ, vitalsReady, ranked, vitalsByProject, projectEntities,
    entityProject, projectNames, projectStatus, anyUptime, anyDomains, anyInbox, allMisses, worstMiss,
    checkEnts, domEnts, worstCheck, worstDom, servicesRows, kindLabel, statusLabel, runsOut, problems,
    warnChecks, downChecks, checksSummary,
    openProject, inspectEntity,
  };
}

import { useMemo } from "react";
import { useNavigate } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { keys, useActiveProjectId, useDomains, useHealth, useHosts, useProjectModules, useChangeEvents, useChanges, useIncidents, useIncidentSightline, useMonitors, useOnCallCurrent, useWorkspaces, type DomainSummary, type Incident, type InboxMiss, type Monitor, type Project, type ProjectModule } from "@/api/hooks";
import type { Series } from "@/components/charts";
import { isProblem, type Entity } from "@/components/pennant/entity";
import { chartMarks, projectOrderRank, runsOutNext } from "@/components/pennant/home-signals";
import { minutesOf } from "@/components/pennant/lib";
import type { Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { domainEntities, monitorEntity } from "@/lib/entities";

import { worstStatus } from "@/lib/browser-status";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";
import { DATA, healthHeadline, healthNeed, healthStatus, needList, type ProjectVitals, type ProjectWithWS, type ScopedIncident } from "./helpers";

export function useOverviewData(all: boolean) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const app = useApp();
  const uptimeEnabled = useModuleEnabled("uptime");
  const domainsEnabled = useModuleEnabled("domains");
  const activeProjectId = useActiveProjectId();
  const qc = useQueryClient();
  const navigate = useNavigate();
  const workspacesQ = useWorkspaces();
  const monitorsQ = useMonitors(uptimeEnabled);
  const incidentsQ = useIncidents(uptimeEnabled);
  const modules = useProjectModules();
  const hostsEnabled = useModuleEnabled("hosts");
  const domainsQ = useDomains(domainsEnabled);
  const hostsQ = useHosts(hostsEnabled);
  const changesQ = useChanges(domainsEnabled);
  const changeEventsQ = useChangeEvents(app.env);
  const healthQ = useHealth(!all);

  const onCallQ = useOnCallCurrent();

  const loading = modules.isPending || (hostsEnabled && hostsQ.isPending) || (domainsEnabled && domainsQ.isPending) || (uptimeEnabled && (monitorsQ.isPending || incidentsQ.isPending));
  const error = modules.error ?? (hostsEnabled ? hostsQ.error : null) ?? (domainsEnabled ? domainsQ.error : null) ?? (uptimeEnabled ? monitorsQ.error ?? incidentsQ.error : null);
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
    enabled: all && workspacesQ.data !== undefined,
    staleTime: 30_000,
  });

  const projects = all ? projectsQ.data ?? [] : [];
  const projectsLoading = all && !workspacesQ.error && projectsQ.isPending;
  const projectsError = all ? workspacesQ.error ?? projectsQ.error : null;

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
    enabled: all && projects.length > 0,
    staleTime: 30_000,
  });

  const vitalsByProject = useMemo(() => {
    const map = new Map<string, ProjectVitals>();
    for (const v of vitalsQ.data ?? []) map.set(v.project.id, v);
    return map;
  }, [vitalsQ.data]);

  /** True when any project's signals could not be read. The page must never call a failed read healthy. */

  const projectReadFailed = (p: Project) => vitalsQ.isError || Boolean(vitalsByProject.get(p.id)?.error);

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

  const projectStatus = (p: Project): Status => {
    const v = vitalsByProject.get(p.id);
    if (v?.error || (v && !v.uptimeOn && !v.domainsOn)) return "off";
    if (v?.incidents.some((incident) => incident.state === "open")) return "down";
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

  const open = useMemo(() => incidents.filter((i) => i.state === "open").map((i): ScopedIncident => ({ ...i, projectId: activeProjectId, projectName: "" })), [incidents, activeProjectId]);
  const activeOpenIncident = open[0];
  const heroSightlineQ = useIncidentSightline(activeOpenIncident?.id, Boolean(activeOpenIncident));
  const heroSightline = heroSightlineQ.data;
  const onCallSched = onCallQ.data?.schedules.find((s) => s.primary);
  const onCallPrimary = onCallSched?.primary;
  const onCallSecondary = onCallSched?.secondary;

  const watched = app.entities.filter((e) => !e.sample && e.kind !== "service");
  const problems = watched.filter(isProblem);
  // One server truth decides what needs attention (D4). The local list is only
  // a placeholder while the health request is still in flight.
  const health = !all ? healthQ.data : undefined;
  const state: Status = health ? healthStatus(health.state) : open.length ? "down" : worstStatus(watched);
  const needs = health ? health.needs.map((item) => healthNeed(item, t)) : needList(open, watched, t, locale);
  const chart = useMemo(() => {
    const withData = monitors.filter((m) => m.lastCheckAt && m.type !== "push" && (m.latency?.length ?? 0) > 1 && m.status !== "paused");
    const n = Math.min(...withData.map((m) => m.latency!.length));
    if (!withData.length || !Number.isFinite(n)) return null;
    const rows = withData.map((m) => {
      const values = m.latency!.slice(-n);
      const last = values.slice(-4).reduce((a, b) => a + b, 0) / 4;
      const base = [...values].sort((a, b) => a - b)[Math.floor(values.length / 2)] ?? last;
      const score = (m.status === "down" ? 1e6 : m.status === "degraded" ? 1e5 : 0) + last / Math.max(1, base);
      return { m, values, score };
    });
    const lit = [...rows].sort((a, b) => b.score - a.score).slice(0, 4);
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

  const changes = (domainsEnabled ? (changesQ.data ?? []) : []).slice(0, 6);
  const runsOut = runsOutNext(watched, 6);
  const allMisses = (vitalsQ.data ?? []).flatMap((v) => v.misses.map((m) => ({ ...m, projectName: v.project.name })));
  const headline = health ? healthHeadline(health, needs, t)
    : needs.length === 1 ? needs[0]!.title
    : needs.length ? t("daily.attention", { count: needs.length })
    : !watched.length ? t("home.nothingYet")
    : watched.some((e) => e.status === "off") ? t("daily.incomplete")
    : t("daily.clear");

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
      app.toast(t("home.switchProjectError"), { tone: "down" });
    }
  };

  return {
    t, lang, app, state, headline, loading, error, projectsLoading, projectsError,
    watched, open, activeProjectId, projects, heroSightline, activeOpenIncident,
    onCallPrimary, onCallSecondary, onCallSched, needs, changes, chart, vitalsQ, health, healthQ,
    ranked, vitalsByProject, projectEntities, projectStatus, allMisses, runsOut, problems,
    openProject, monitors, domains: domainsEnabled ? domainsQ.data ?? [] : [],
    hosts: hostsEnabled ? hostsQ.data ?? [] : [], uptimeEnabled, domainsEnabled, hostsEnabled,
  };
}

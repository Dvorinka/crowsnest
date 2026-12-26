import { IconAlertTriangle, IconCertificate, IconTool, IconWorld } from "@tabler/icons-react";

import type { DomainSummary, Incident, InboxMiss, Monitor, Project } from "@/api/hooks";
import { isProblem, type Entity } from "@/components/pennant/entity";
import { hm, minutesOf } from "@/components/pennant/lib";
import type { Status } from "@/components/pennant/kit";

export const DATA = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];
export const ms = (v: number) => (Number.isNaN(v) ? "no data" : v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);
export const fmtNum = new Intl.NumberFormat("en", { notation: "compact", maximumFractionDigits: 1 });
export const kindIcon = { domain: IconWorld, cert: IconCertificate, maintenance: IconTool, incident: IconAlertTriangle };

export type Need = { id: string; status: Status; name: string; title: string; detail: string; action: string; cue: string; to?: string; inspect?: string; projectId?: string; projectName?: string };
export type ProjectWithWS = Project & { workspaceName: string };
export type ScopedIncident = Incident & { projectId: string; projectName: string };

/** One project's live signals, distinguishing disabled modules from genuine errors. */
export type ProjectVitals = {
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

export function when(iso: string) {
  const m = minutesOf(iso);
  const days = Math.floor(m / 1440);
  if (days === 0) return hm(m);
  if (days === -1) return `yesterday ${hm(m)}`;
  return new Date(iso).toLocaleDateString("en", { month: "short", day: "numeric" });
}

export function parseExpiryDays(e: Entity): number {
  const match = e.value.match(/(-?\d+)\s*days?/);
  if (match) return Number(match[1]);
  if (e.value.toLowerCase().includes("expired")) return -1;
  return 9999;
}

export function needUrgency(e: Entity): [number, number] {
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

export function byUrgency(a: Entity, b: Entity): number {
  const [ta, sa] = needUrgency(a);
  const [tb, sb] = needUrgency(b);
  return ta - tb || sa - sb || a.name.localeCompare(b.name);
}

/** One ranked list across modules and projects: open incidents, down checks, degraded checks, then expiries soonest first. */
export function needList(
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

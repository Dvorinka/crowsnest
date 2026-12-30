

import type { DomainSummary, HealthItem, HealthSummary, Incident, InboxMiss, Monitor, Project } from "@/api/hooks";
import { isProblem, type Entity } from "@/components/pennant/entity";
import { hm, minutesOf } from "@/components/pennant/lib";
import type { Status } from "@/components/pennant/kit";
import { tr, type Translate } from "../../lib/translate.ts";

export const DATA = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];
export const ms = (v: number, t?: Translate) => (Number.isNaN(v) ? tr(t, "home.noData", "no data") : v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);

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

export function when(iso: string, t?: Translate, locale = "en") {
  const m = minutesOf(iso);
  const days = Math.floor(m / 1440);
  if (days === 0) return hm(m);
  if (days === -1) return tr(t, "home.yesterday", "yesterday {{time}}", { time: hm(m) });
  return new Date(iso).toLocaleDateString(locale, { month: "short", day: "numeric" });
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

/** One ranked list across modules: open incidents, down checks, degraded checks, then expiries soonest first. */
export function needList(
  open: ScopedIncident[],
  watched: Entity[],
  t: Translate,
  locale = "en",
): Need[] {
  const out: Need[] = open.map((i) => ({
    id: `incident:${i.id}`,
    status: "down",
    name: i.monitorName || i.title,
    title: i.title,
    detail: t("home.incidentDetail", { monitor: i.monitorName ?? "", since: when(i.startedAt, t, locale) }),
    action: t("home.openIncident"),
    cue: tr(t, "home.cueOpen", "Open"),
    to: `/incidents/${i.id}`,
    projectId: i.projectId,
  }));
  const openMonitorIds = new Set(open.map((i) => i.monitorId));
  for (const e of watched.filter(isProblem).sort(byUrgency)) {
    if (e.kind === "check" && openMonitorIds.has(e.id.replace(/^check:/, ""))) continue;
    const expMatch = e.value.match(/(-?\d+)\s*days?/);
    const cue = e.kind === "check"
      ? (e.status === "down" ? tr(t, "home.cueDown", "Down") : tr(t, "home.cueSlow", "Slow"))
      : expMatch ? `${expMatch[1]} d` : t("home.look");
    out.push({
      id: e.id,
      status: e.status,
      name: e.name,
      title: e.kind === "check" ? `${e.name} ${e.status === "down" ? t("home.isDown") : t("home.isSlow")}` : `${e.name}: ${e.value}`,
      detail: e.kind === "cert" ? t("home.kindCert") : e.kind === "domain" ? t("home.kindDomain") : e.note ?? e.sub,
      action: t("home.inspectTarget", { name: e.name }),
      cue,
      inspect: e.id,
    });
  }
  return out;
}

type TT = (key: string, vars?: Record<string, string | number>) => string;

const withFallback = (t: TT, key: string, fallback: string, vars?: Record<string, string | number>) => {
  const v = t(key, vars);
  return v === key ? fallback.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => String(vars?.[k] ?? "")) : v;
};

/** Map the server health state onto the four visual statuses. Needs is down,
 *  soon/stale is warn, unwatched is off (never fine) and calm is up. */
export function healthStatus(state: HealthSummary["state"]): Status {
  if (state === "needs") return "down";
  if (state === "soon" || state === "stale") return "warn";
  if (state === "unwatched") return "off";
  return "up";
}

/** Turn one server health item into the Home needs row. The server decides the
 *  bucket and order; the client only formats labels. */
export function healthNeed(item: HealthItem, t: TT): Need {
  const status: Status = item.status === "down" ? "down" : item.status === "warn" || item.status === "stale" ? "warn" : item.status === "up" ? "up" : "off";
  const kindLabel = item.kind === "cert" ? t("home.kindCert")
    : item.kind === "domain" ? t("home.kindDomain")
    : item.kind === "check" ? t("home.kindCheck")
    : item.kind === "host" ? t("home.kindHost")
    : withFallback(t, "daily.incident", "Incident");
  const cue = item.days !== undefined ? t("daily.days", { count: item.days })
    : item.kind === "check" || item.kind === "host" ? (item.status === "down" ? withFallback(t, "common.down", "Down") : withFallback(t, "common.degraded", "Degraded"))
    : withFallback(t, "home.look", "Look");
  const title = item.kind === "incident" ? (item.detail || item.name)
    : item.kind === "check" ? `${item.name} ${item.status === "down" ? t("home.isDown") : t("home.isSlow")}`
    : item.days !== undefined ? `${item.name}: ${item.days} d`
    : item.detail ? `${item.name}: ${item.detail}` : item.name;
  const id = item.id;
  const to = item.kind === "incident" ? `/incidents/${id.replace(/^incident:/, "")}` : undefined;
  return {
    id,
    status,
    name: item.name,
    title,
    detail: item.detail || kindLabel,
    action: t("home.inspectTarget", { name: item.name }),
    cue,
    to,
    inspect: to ? undefined : id,
  };
}

/** The page title answers the question from the server health counts. */
export function healthHeadline(health: HealthSummary, needs: Need[], t: TT): string {
  if (needs.length === 1) return needs[0]!.title;
  if (needs.length > 1) return t("daily.attention", { count: needs.length });
  const c = health.counts;
  if (c.total === 0) return t("home.nothingYet");
  if (c.soon > 0) return withFallback(t, "daily.soonCount", "{{count}} items expire soon", { count: c.soon });
  if (c.stale > 0) return withFallback(t, "daily.staleCount", "{{count}} items stopped reporting", { count: c.stale });
  if (c.unwatched > 0) return t("daily.incomplete");
  return t("daily.clear");
}

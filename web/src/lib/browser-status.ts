import type { Status } from "@/components/pennant/kit";
import type { MonitorStatus } from "@/lib/types";

/** Lower numbers are more urgent: down, degraded, up, then paused/no data. */
export const statusRank: Record<Status, number> = { down: 0, warn: 1, up: 2, off: 3 };

/** Return the worst real state, or lowered when there is nothing to report. */
export function worstStatus(list: readonly { status: Status }[]): Status {
  let worst: Status = "off";
  for (const item of list) {
    if (statusRank[item.status] < statusRank[worst]) worst = item.status;
  }
  return worst;
}

export type PublicStatusMonitor = {
  status?: string;
  maintenance?: boolean;
};

export function isPublicMonitorStatus(status?: string): status is MonitorStatus {
  return status === "up" || status === "degraded" || status === "down" || status === "paused";
}

/** Unknown public values are lowered rather than crashing a status renderer. */
export function publicMonitorStatus(status?: string): MonitorStatus {
  return isPublicMonitorStatus(status) ? status : "paused";
}

export function publicStatusHasUnknown(monitors: readonly PublicStatusMonitor[]): boolean {
  return monitors.some((monitor) => !isPublicMonitorStatus(monitor.status));
}

/** Public pages keep maintenance visible without hiding an active outage. */
export function publicStatusState(monitors: readonly PublicStatusMonitor[]): Status {
  if (monitors.some((monitor) => monitor.status === "down")) return "down";
  if (monitors.some((monitor) => monitor.status === "degraded")) return "warn";
  if (monitors.length === 0 || publicStatusHasUnknown(monitors) || monitors.some((monitor) => monitor.maintenance) || monitors.every((monitor) => monitor.status === "paused")) return "off";
  return "up";
}

export type PublicStatusHeadline =
  | "statusPage.partialOutage"
  | "statusPage.degradedPerformance"
  | "statusPage.maintenanceInProgress"
  | "statusPage.noData"
  | "statusPage.paused"
  | "statusPage.allSystemsOperational";

/** Keep unknown data honest while preserving outage and degradation precedence. */
export function publicStatusHeadline(monitors: readonly PublicStatusMonitor[]): PublicStatusHeadline {
  const state = publicStatusState(monitors);
  if (state === "down") return "statusPage.partialOutage";
  if (state === "warn") return "statusPage.degradedPerformance";
  if (monitors.length === 0 || publicStatusHasUnknown(monitors)) return "statusPage.noData";
  if (monitors.some((monitor) => monitor.maintenance)) return "statusPage.maintenanceInProgress";
  if (monitors.every((monitor) => monitor.status === "paused")) return "statusPage.paused";
  return "statusPage.allSystemsOperational";
}

export type BrowserEntity = {
  id: string;
  kind: string;
  status: Status;
  sample?: boolean;
};

export type BrowserIncident = {
  id: string;
  monitorId: string;
  state: "open" | "resolved";
};

export type BrowserHealth = {
  state: "needs" | "soon" | "stale" | "unwatched" | "calm";
  counts: { needs: number; soon: number; stale: number; unwatched: number; calm: number; watched: number; total: number };
};

export type BrowserStatusInput = {
  entities: readonly BrowserEntity[];
  incidents: readonly BrowserIncident[];
  loading?: boolean;
  error?: boolean;
  /** Server health summary (GET /health). When present it is the one truth. */
  health?: BrowserHealth;
};

export type BrowserStatus = {
  state: Status;
  /** Unique open incidents and unhealthy entities not already represented by one. */
  openCount: number;
  loading: boolean;
  error: boolean;
  empty: boolean;
};

/** One deterministic source for the shell mark, favicon, and document title. */
export function browserStatus({ entities, incidents, loading = false, error = false, health }: BrowserStatusInput): BrowserStatus {
  if (health) {
    const state: Status = health.state === "needs" ? "down" : health.state === "soon" || health.state === "stale" ? "warn" : health.state === "unwatched" ? "off" : "up";
    return { state, openCount: health.counts.needs, loading: false, error: false, empty: health.counts.total === 0 };
  }
  const real = entities.filter((entity) => !entity.sample);
  const open = incidents.filter((incident) => incident.state === "open");
  const empty = real.length === 0 && open.length === 0;
  if (loading || error) return { state: "off", openCount: 0, loading, error, empty };

  const openMonitors = new Set(open.map((incident) => incident.monitorId));
  const problems = real.filter((entity) => entity.status === "down" || entity.status === "warn");
  const unrepresented = problems.filter((entity) => {
    if (entity.kind !== "check") return true;
    const monitorId = entity.id.startsWith("check:") ? entity.id.slice("check:".length) : entity.id;
    return !openMonitors.has(monitorId);
  });
  return {
    state: open.length > 0 ? "down" : worstStatus(real),
    openCount: open.length + unrepresented.length,
    loading: false,
    error: false,
    empty,
  };
}

/** Keep the existing page title shape while making pending and failed states explicit. */
export function browserTitle(page: string | undefined, status: BrowserStatus): string {
  const base = `${page ?? "crowsnest"}${page ? " - crowsnest" : ""}`;
  if (status.error) return `${base} - Status unavailable`;
  if (status.loading) return `${base} - Loading`;
  return `${status.openCount > 0 ? `(${status.openCount}) ` : ""}${base}`;
}

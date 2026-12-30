import {
  IconActivityHeartbeat,
  IconBell,
  IconBroadcast,
  IconBug,
  IconCalendarEvent,
  IconChartBar,
  IconChartLine,
  IconFlag,
  IconFlame,
  IconHome,
  IconInbox,
  IconLayoutGrid,
  IconPlayerPlay,
  IconPlug,
  IconPointer,
  IconRoute,
  IconServer2,
  IconSettings,
  IconStack2,
  IconTerminal2,
  IconWorld,
} from "@tabler/icons-react";
import { type ComponentType } from "react";
import { useQueryClient } from "@tanstack/react-query";

import { keys, useActiveProjectId, useProjectModules, useUpdateProjectModule } from "@/api/hooks/core";
import type { ProjectModule } from "@/api/hooks";
import { useApp } from "@/components/pennant/state";

/** Modules a project can switch on or off. Incidents, alerts and on-call follow automatically. */
export type ModuleId = "uptime" | "domains" | "status_pages" | "hosts" | "metrics" | "logs" | "traces" | "issues" | "sessions" | "analytics" | "inbox" | "flags" | "events";

export type ModuleDef = {
  id: ModuleId;
  label: string;
  /** What it watches or holds, in one sentence for Settings. */
  what: string;
  /** Connected to the API today; otherwise its screens render sample data. */
  live: boolean;
  /** Roadmap phase that connects it, for the sample-data note. */
  phase?: string;
};

export const MODULES: ModuleDef[] = [
  { id: "uptime", label: "Uptime", what: "HTTP, keyword, TCP, ping, DNS and push checks from regional probes.", live: true },
  { id: "domains", label: "Domains", what: "Registration, DNS, certificates, expiry and confirmed changes.", live: true },
  { id: "status_pages", label: "Status pages", what: "Public components, incidents and maintenance for your customers.", live: true },
  { id: "inbox", label: "Inbox", what: "Customer reports, feedback and support conversations, with what they saw attached.", live: true },
  { id: "issues", label: "Issues", what: "Errors from Sentry and OpenTelemetry SDKs, grouped, with releases and linked reports.", live: true },
  { id: "hosts", label: "Hosts", what: "Servers and containers through the crowsnest agent.", live: true },
  { id: "events", label: "Events", what: "Any event with any properties from your apps, over PostHog, Segment or HTTP, measured however you ask.", live: true },
  { id: "metrics", label: "Metrics", what: "Prometheus-compatible storage, PromQL, scraping and alerts.", live: true },
  { id: "logs", label: "Logs", what: "OTLP, Loki, syslog and container logs with one search syntax.", live: true },
  { id: "traces", label: "Traces", what: "OpenTelemetry spans, service latency and the service map.", live: true },
  { id: "sessions", label: "Sessions", what: "Browser session replays with error and rage-click markers, plus web vitals.", live: true, phase: "v2.2" },
  { id: "analytics", label: "Analytics", what: "Web overview, trends, funnels, retention and person profiles over the events your apps send.", live: true, phase: "v2.2" },
  { id: "flags", label: "Flags", what: "Feature flags, percentage rollouts, property conditions, experiments and local evaluation for SDKs.", live: true, phase: "v2.3" },
];

export const moduleById = Object.fromEntries(MODULES.map((m) => [m.id, m])) as Record<ModuleId, ModuleDef>;

type Icon = ComponentType<{ size?: number; className?: string; stroke?: number }>;
export type NavItem = { id: string; to: string; label: string; icon: Icon; module?: ModuleId; parent?: string; key?: string };
export type NavGroup = { id?: string; label?: string; items: NavItem[]; foot?: boolean };

/** Navigation by intent. Every kind of thing has one home; everything else links to it (docs/vision.md). */
export const NAV: NavGroup[] = [
  { items: [
    { id: "home", to: "/", label: "Home", icon: IconHome, key: "o" },
    { id: "sites", to: "/sites", label: "Sites", icon: IconWorld },
    { id: "uptime", parent: "sites", to: "/monitors", label: "Uptime", icon: IconActivityHeartbeat, module: "uptime", key: "u" },
    { id: "domains", parent: "sites", to: "/domains", label: "Domains", icon: IconWorld, module: "domains", key: "d" },
    { id: "hosts", to: "/hosts", label: "Hosts", icon: IconServer2, module: "hosts", key: "h" },
    { id: "metrics", to: "/metrics", label: "Metrics", icon: IconChartLine, module: "metrics", key: "m" },
    { id: "dashboards", parent: "metrics", to: "/dashboards", label: "Dashboards", icon: IconLayoutGrid, module: "metrics" },
    { id: "incidents", to: "/incidents", label: "Incidents", icon: IconFlame, key: "i" },
    { id: "alerts", parent: "incidents", to: "/alerts", label: "Alerts and on-call", icon: IconBell },
    { id: "calendar", to: "/calendar", label: "Calendar", icon: IconCalendarEvent, key: "c" },
    { id: "statusPages", to: "/status-pages", label: "Status pages", icon: IconBroadcast, module: "status_pages", key: "s" },
  ] },
  { id: "explore", label: "Explore", items: [
    { id: "services", to: "/services", label: "Services", icon: IconStack2, key: "v" },
    { id: "inbox", to: "/inbox", label: "Inbox", icon: IconInbox, module: "inbox", key: "n" },
    { id: "issues", to: "/issues", label: "Issues", icon: IconBug, module: "issues", key: "e" },
    { id: "logs", to: "/logs", label: "Logs", icon: IconTerminal2, module: "logs", key: "l" },
    { id: "traces", to: "/traces", label: "Traces", icon: IconRoute, module: "traces", key: "t" },
    { id: "events", to: "/events", label: "Events", icon: IconPointer, module: "events", key: "x" },
    { id: "sessions", to: "/sessions", label: "Sessions", icon: IconPlayerPlay, module: "sessions", key: "r" },
    { id: "analytics", to: "/analytics", label: "Analytics", icon: IconChartBar, module: "analytics", key: "a" },
    { id: "flags", to: "/flags", label: "Flags", icon: IconFlag, module: "flags", key: "f" },
  ] },
  { foot: true, items: [
    { id: "integrations", to: "/integrations", label: "Connections", icon: IconPlug },
    { id: "settings", to: "/settings", label: "Settings", icon: IconSettings },
  ] },
];

export const navItems = NAV.flatMap((g) => g.items);
export const navLabel = (path: string) => navItems.find((i) => (i.to === "/" ? path === "/" : path === i.to || path.startsWith(`${i.to}/`)))?.label;

/** Module enablement lives on the server (GET/PATCH /project-modules). The list includes disabled rows; a row is visible only when enabled.
 *  `events` is always live and is not a project module, so it stays on and is never toggled through the API.
 *  While the list loads (or if it errors) every module is treated as on so navigation does not collapse or flicker empty. */
export function useModules() {
  const { data, isPending, isError } = useProjectModules();
  if (isPending || isError) return new Set<ModuleId>(MODULES.map((m) => m.id));
  const enabled = new Set<ModuleId>(["events"]);
  for (const module of data ?? []) if (module.enabled) enabled.add(module.module as ModuleId);
  return enabled;
}

/** Strict module gate for API queries: returns false while loading or on error so disabled endpoints never 403. */
export function useModuleEnabled(id: ModuleId): boolean {
  const { data, isPending, isError } = useProjectModules();
  if (id === "events") return true;
  if (isPending || isError || !data) return false;
  return data.some((m) => m.module === id && m.enabled);
}

export function useSetModule() {
  const mutation = useUpdateProjectModule();
  const projectId = useActiveProjectId();
  const qc = useQueryClient();
  const { toast } = useApp();
  return (id: ModuleId, on: boolean) => {
    if (id === "events") return; // events is always live; not a project module
    const key = keys.projectModules(projectId);
    const previous = qc.getQueryData<ProjectModule[]>(key);
    qc.setQueryData<ProjectModule[]>(key, (old = []) =>
      old.map((m) => (m.module === id ? { ...m, enabled: on } : m)),
    );
    mutation.mutate(
      { module: id as ProjectModule["module"], enabled: on },
      {
        onError: () => {
          qc.setQueryData(key, previous);
          toast(`Could not save the ${moduleById[id]?.label ?? id} module.`, { tone: "down" });
        },
      },
    );
  };
}

/** A nav item is visible when it has no module or its module is on. */
export const visible = (item: NavItem, on: Set<ModuleId>) => item.id === "sites" ? on.has("uptime") || on.has("domains") : !item.module || on.has(item.module);

/** Non-footer nav groups with their visible items. Groups whose items are all hidden by module
 *  enablement or a missing optional store are dropped with their headers; footer groups are left alone. */
/** Modules whose data lives in the telemetry store (PostgreSQL by default, ClickHouse when configured). */
const TELEMETRY_STORE_MODULES: ReadonlySet<ModuleId> = new Set(["logs", "traces", "sessions", "analytics"]);

export function visibleNavGroups(
  on: Set<ModuleId>,
  options: { storeMissing?: boolean } = {},
): { index: number; group: NavGroup; items: NavItem[] }[] {
  return NAV.map((group, index) => ({
    index,
    group,
    items: group.foot
      ? []
      : group.items.filter(
          (item) =>
            !item.parent && visible(item, on) &&
            !(options.storeMissing && item.module && TELEMETRY_STORE_MODULES.has(item.module)),
        ),
  })).filter((entry) => !entry.group.foot && entry.items.length > 0);
}

/** Module owned by a path, so a direct entry to a disabled screen is blocked the same way the rail hides it.
 *  Incidents, alerts, integrations and settings have no module and remain reachable. */
const MODULE_ROUTES: ReadonlyArray<readonly [ModuleId, string]> = [
  ["uptime", "/monitors"],
  ["domains", "/domains"],
  ["status_pages", "/status-pages"],
  ["inbox", "/inbox"],
  ["issues", "/issues"],
  ["hosts", "/hosts"],
  ["metrics", "/metrics"],
  ["metrics", "/dashboards"],
  ["logs", "/logs"],
  ["traces", "/traces"],
  ["sessions", "/sessions"],
  ["analytics", "/analytics"],
  ["flags", "/flags"],
];

export function moduleForPath(pathname: string): ModuleId | undefined {
  return MODULE_ROUTES.find(([, base]) => pathname === base || pathname.startsWith(`${base}/`))?.[0];
}

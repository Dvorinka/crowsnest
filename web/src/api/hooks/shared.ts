import { throwOnError, type Schema } from "@/api/client";

export type DomainReport = Schema<"DomainReport">;
export type DomainSummary = Schema<"DomainReportSummary">;
export type Monitor = Schema<"Monitor">;
export type Incident = Schema<"Incident">;
export type CalendarEvent = Schema<"CalendarEvent">;
export type NotificationChannel = Schema<"NotificationChannel">;
export type NotificationRule = Schema<"NotificationRule">;
export type MaintenanceWindow = Schema<"MaintenanceWindow">;
export type User = Schema<"User">;
export type KumaBackup = Record<string, unknown> | Record<string, unknown>[];
export type Host = Schema<"Host">;
export type HostContainer = Schema<"HostContainer">;
export type HostDetail = Schema<"HostDetailResponse">;
export type HostHeatmapRow = Schema<"HostHeatmapRow">;
export type HostSource = "agent" | "beszel" | "proxmox";
export type ProxmoxConnection = Schema<"ProxmoxConnection">;
export type ProxmoxConnectionInput = Schema<"ProxmoxConnectionInput">;
export type ProxmoxGuest = Schema<"ProxmoxGuest">;
export type ProxmoxTask = Schema<"ProxmoxTask">;
export type ProxmoxConnectionCheck = Schema<"ProxmoxConnectionCheck">;
export type AuditEntry = Schema<"AuditEntry">;

export const keys = {
  auth: ["auth-state"] as const,
  me: ["me"] as const,
  bootstrap: ["bootstrap"] as const,
  health: ["health"] as const,
  preferences: ["preferences"] as const,
  domains: ["domains"] as const,
  domain: (name: string) => ["domains", name] as const,
  monitors: ["monitors"] as const,
  monitor: (id: string) => ["monitors", id] as const,
  incidents: ["incidents"] as const,
  incident: (id: string) => ["incidents", id] as const,
  calendar: ["calendar"] as const,
  maintenance: ["maintenance-windows"] as const,
  changes: ["changes"] as const,
  changeEvents: ["change-events"] as const,
  entities: ["entities"] as const,
  entity: (id: string) => ["entities", id] as const,
  statusPages: ["status-pages"] as const,
  ingestKeys: ["ingest-keys"] as const,
  ingestSources: ["ingest-sources"] as const,
  savedMeasures: ["saved-measures"] as const,
  eventFieldRoles: ["event-field-roles"] as const,
  webhookMappings: ["webhook-mappings"] as const,
  metricsLabels: ["metrics-labels"] as const,
  metricsLabelValues: (name: string) => ["metrics-label-values", name] as const,
  metricsMetadata: ["metrics-metadata"] as const,
  metricsQueryRange: (query: string, start: number, end: number, step: number, maxPoints = 3000) => ["metrics-query-range", query, start, end, step, maxPoints] as const,
  metricsCardinality: ["metrics-cardinality"] as const,
  scrapeTargets: ["scrape-targets"] as const,
  metricAlertRules: ["metric-alert-rules"] as const,
  alertRules: ["alert-rules"] as const,
  alerts: ["alerts"] as const,
  settings: ["settings"] as const,
  flags: ["flags"] as const,
  experiments: ["experiments"] as const,
  experimentResults: (id: string) => ["experiment-results", id] as const,
  runtimeSettings: ["runtime-settings"] as const,
  runtimeSettingsSchema: ["runtime-settings-schema"] as const,
  runtimeSettingsDiff: ["runtime-settings-diff"] as const,
  channels: ["channels"] as const,
  webPushVapidKey: ["webpush-vapid-key"] as const,
  webPushSubscriptions: ["webpush-subscriptions"] as const,
  notificationRules: ["notification-rules"] as const,
  status: (slug: string) => ["status", slug] as const,
  apiKeys: ["api-keys"] as const,
  users: ["users"] as const,
  workspaces: ["workspaces"] as const,
  projects: (workspaceId: string) => ["projects", workspaceId] as const,
  projectModules: (projectId = "") => ["project-modules", projectId] as const,
  hosts: ["hosts"] as const,
  host: (id: string) => ["hosts", id] as const,
  hostContainers: ["host-containers"] as const,
  hostsHeatmap: ["hosts-heatmap"] as const,
  proxmoxConnections: ["proxmox-connections"] as const,
  proxmoxGuests: ["proxmox-guests"] as const,
  proxmoxTasks: ["proxmox-tasks"] as const,
  issues: ["issues"] as const,
  issue: (id: string) => ["issues", id] as const,
  issueAttachments: (id: string) => ["issue-attachments", id] as const,
  errorKeys: ["error-keys"] as const,
  errorRules: ["error-rules"] as const,
  dashboards: ["dashboards"] as const,
  dashboard: (id: string) => ["dashboards", id] as const,
  dashboardShares: (id: string) => ["dashboard-shares", id] as const,
  dashboardBuiltins: ["dashboard-builtins"] as const,
  releases: ["releases"] as const,
  analytics: ["analytics"] as const,
  analyticsOverview: (range: string) => ["analytics", "overview", range] as const,
  analyticsTrends: (event: string, range: string, breakdown: string) => ["analytics", "trends", event, range, breakdown] as const,
  analyticsFunnels: (steps: string, range: string) => ["analytics", "funnels", steps, range] as const,
  analyticsRetention: (startEvent: string, returnEvent: string, range: string) => ["analytics", "retention", startEvent, returnEvent, range] as const,
  analyticsPersons: (search: string, limit: number) => ["analytics", "persons", search, limit] as const,
  analyticsPerson: (id: string) => ["analytics", "person", id] as const,
  sessions: ["sessions"] as const,
  sessionsList: (range: string, errorsOnly: boolean, limit: number) => ["sessions", "list", range, errorsOnly, limit] as const,
  sessionReplay: (id: string) => ["sessions", "detail", id] as const,
};

export async function request<T>(promise: Promise<{ data?: T; error?: unknown; response: Response }>) {
  const { data, error, response } = await promise;
  throwOnError(error, response);
  if (data === undefined) throw new Error(`HTTP ${response.status} returned no data`);
  return data;
}

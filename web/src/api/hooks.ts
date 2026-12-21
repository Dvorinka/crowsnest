import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api, throwOnError, type Schema } from "@/api/client";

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

export const keys = {
  auth: ["auth-state"] as const,
  me: ["me"] as const,
  bootstrap: ["bootstrap"] as const,
  domains: ["domains"] as const,
  domain: (name: string) => ["domains", name] as const,
  monitors: ["monitors"] as const,
  monitor: (id: string) => ["monitors", id] as const,
  incidents: ["incidents"] as const,
  incident: (id: string) => ["incidents", id] as const,
  calendar: ["calendar"] as const,
  maintenance: ["maintenance-windows"] as const,
  changes: ["changes"] as const,
  settings: ["settings"] as const,
  channels: ["channels"] as const,
  notificationRules: ["notification-rules"] as const,
  status: (slug: string) => ["status", slug] as const,
  apiKeys: ["api-keys"] as const,
  users: ["users"] as const,
  workspaces: ["workspaces"] as const,
  projects: (workspaceId: string) => ["projects", workspaceId] as const,
  projectModules: ["project-modules"] as const,
};

async function request<T>(promise: Promise<{ data?: T; error?: unknown; response: Response }>) {
  const { data, error, response } = await promise;
  throwOnError(error, response);
  if (data === undefined) throw new Error(`HTTP ${response.status} returned no data`);
  return data;
}

export function useAuthState() {
  return useQuery({
    queryKey: keys.auth,
    queryFn: () => request(api.GET("/auth/state")),
    staleTime: 30_000,
  });
}

export function useLogin() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"LoginRequest">) => request(api.POST("/auth/login", { body })),
    onSuccess: () => qc.invalidateQueries(),
  });
}

export function useOIDCStart() {
  return useMutation({
    mutationFn: (next?: string) => request(api.GET("/auth/oidc/start", { query: next ? { next } : undefined })),
  });
}

export function useSetup() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"SetupRequest">) => request(api.POST("/auth/setup", { body })),
    onSuccess: () => qc.invalidateQueries(),
  });
}

export function useLogout() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request(api.POST("/auth/logout")),
    onSuccess: () => qc.clear(),
  });
}

export function useMe(enabled = true) {
  return useQuery({ queryKey: keys.me, queryFn: () => request(api.GET("/me")), enabled });
}

export function usePatchMyOIDC() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"OIDCLinkInput">) => request(api.PATCH("/me/oidc", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.me }),
  });
}

export function useUsers() {
  return useQuery({
    queryKey: keys.users,
    queryFn: async () => (await request(api.GET("/users"))).users,
  });
}

export function useCreateUser() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"SetupRequest"> & Schema<"UserRoleInput">) => request(api.POST("/users", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.users }),
  });
}

export function useUpdateUserRole() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, role }: { id: string; role: Schema<"UserRoleInput">["role"] }) =>
      request(api.PATCH("/users/{id}", { params: { path: { id } }, body: { role } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.users }),
  });
}

export function useDeleteUser() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/users/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.users }),
  });
}

export function useDomains(enabled = true) {
  return useQuery({
    queryKey: keys.domains,
    queryFn: async () => (await request(api.GET("/domains"))).domains,
    enabled,
    refetchInterval: 30_000,
  });
}

export function useDomain(name: string | undefined, enabled = true) {
  return useQuery({
    queryKey: keys.domain(name ?? ""),
    queryFn: () => request(api.GET("/domains/{name}", { params: { path: { name: name ?? "" } } })),
    enabled: enabled && !!name,
    refetchInterval: 30_000,
  });
}

export function useCreateDomains() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"DomainCreateRequest">) => request(api.POST("/domains", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.domains }),
  });
}

export function useRefreshDomain() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => request(api.POST("/domains/{name}/refresh", { params: { path: { name } } })),
    onSuccess: (_data, name) => {
      qc.invalidateQueries({ queryKey: keys.domain(name) });
      qc.invalidateQueries({ queryKey: keys.domains });
    },
  });
}

export function useDiscoverSubdomains() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (name: string) => request(api.POST("/domains/{name}/subdomains/discover", { params: { path: { name } } })),
    onSuccess: (_data, name) => {
      qc.invalidateQueries({ queryKey: keys.domain(name) });
    },
  });
}

const screenshotKey = (name: string) => [...keys.domain(name), "screenshots"];

export function useScreenshots(name: string) {
  return useQuery({
    queryKey: screenshotKey(name),
    queryFn: async () => (await request(api.GET("/domains/{name}/screenshots", { params: { path: { name } } }))).screenshots,
  });
}

export function useCaptureScreenshot(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request(api.POST("/domains/{name}/screenshots", { params: { path: { name } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: screenshotKey(name) }),
  });
}

export function useDeleteScreenshot(name: string) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (shotId: string) => {
      const { error, response } = await api.DELETE("/domains/{name}/screenshots/{shotId}", { params: { path: { name, shotId } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: screenshotKey(name) }),
  });
}

export function useVerifyDomain() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ name, method }: { name: string; method: Schema<"VerifyRequest">["method"] }) =>
      request(api.POST("/domains/{name}/verify", { params: { path: { name } }, body: { method } })),
    onSuccess: (_data, input) => {
      qc.invalidateQueries({ queryKey: keys.domain(input.name) });
      qc.invalidateQueries({ queryKey: keys.domains });
    },
  });
}

export function usePatchDomain() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ name, body }: { name: string; body: Schema<"DomainPatch"> }) =>
      request(api.PATCH("/domains/{name}", { params: { path: { name } }, body })),
    onSuccess: (_data, input) => {
      qc.invalidateQueries({ queryKey: keys.domain(input.name) });
      qc.invalidateQueries({ queryKey: keys.domains });
    },
  });
}

export function useArchiveDomain() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (name: string) => {
      const { error, response } = await api.DELETE("/domains/{name}", { params: { path: { name } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.domains }),
  });
}

export function useMonitors(enabled = true) {
  return useQuery({
    queryKey: keys.monitors,
    queryFn: async () => (await request(api.GET("/monitors"))).monitors,
    enabled,
    refetchInterval: 15_000,
  });
}

export function useMonitor(id: string | undefined, enabled = true) {
  return useQuery({
    queryKey: keys.monitor(id ?? ""),
    queryFn: () => request(api.GET("/monitors/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!id,
    refetchInterval: 15_000,
  });
}

const probesKey = ["probes"] as const;

export function useProbes() {
  return useQuery({
    queryKey: probesKey,
    queryFn: () => request(api.GET("/probes")),
    refetchInterval: 15_000,
  });
}

export function useDeleteProbe() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/probes/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: probesKey }),
  });
}

export function useCreateMonitor() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"MonitorInput">) => request(api.POST("/monitors", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.monitors }),
  });
}

export function usePatchMonitor() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: Schema<"MonitorPatch"> }) =>
      request(api.PATCH("/monitors/{id}", { params: { path: { id } }, body })),
    onSuccess: (_data, input) => {
      qc.invalidateQueries({ queryKey: keys.monitor(input.id) });
      qc.invalidateQueries({ queryKey: keys.monitors });
    },
  });
}

export function useDeleteMonitor() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/monitors/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.monitors }),
  });
}


export function useCheckMonitor() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/monitors/{id}/check", { params: { path: { id } } })),
    onSuccess: (_data, id) => {
      qc.invalidateQueries({ queryKey: keys.monitor(id) });
      qc.invalidateQueries({ queryKey: keys.monitors });
    },
  });
}

export function usePauseMonitor(paused: boolean) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.POST(paused ? "/monitors/{id}/resume" : "/monitors/{id}/pause", { params: { path: { id } } })),
    onSuccess: (_data, id) => {
      qc.invalidateQueries({ queryKey: keys.monitor(id) });
      qc.invalidateQueries({ queryKey: keys.monitors });
    },
  });
}

export function useIncidents(enabled = true) {
  return useQuery({
    queryKey: keys.incidents,
    queryFn: async () => (await request(api.GET("/incidents"))).incidents,
    enabled,
    refetchInterval: 15_000,
  });
}


export function useChanges(enabled = true) {
  return useQuery({
    queryKey: keys.changes,
    queryFn: async () => (await request(api.GET("/changes"))).changes,
    enabled,
  });
}


export function useIncident(id: string | undefined, enabled = true) {
  return useQuery({
    queryKey: keys.incident(id ?? ""),
    queryFn: () => request(api.GET("/incidents/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!id,
  });
}

export function useAddIncidentEvent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, text }: { id: string; text: string }) =>
      request(api.POST("/incidents/{id}/events", { params: { path: { id } }, body: { text } })),
    onSuccess: (_data, input) => qc.invalidateQueries({ queryKey: keys.incident(input.id) }),
  });
}

export function useCalendar(enabled = true) {
  return useQuery({
    queryKey: keys.calendar,
    queryFn: async () => (await request(api.GET("/calendar"))).events,
    enabled,
  });
}

export function useMaintenanceWindows(enabled = true) {
  return useQuery({
    queryKey: keys.maintenance,
    queryFn: async () => (await request(api.GET("/maintenance-windows"))).windows,
    enabled,
  });
}

export function useCreateMaintenanceWindow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"MaintenanceWindowInput">) => request(api.POST("/maintenance-windows", { body })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.maintenance });
      qc.invalidateQueries({ queryKey: keys.calendar });
    },
  });
}

export function useDeleteMaintenanceWindow() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/maintenance-windows/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.maintenance });
      qc.invalidateQueries({ queryKey: keys.calendar });
    },
  });
}

export function useImportKuma() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: KumaBackup) => request(api.POST("/import/uptime-kuma", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.monitors }),
  });
}

export function useSettings(enabled = true) {
  return useQuery({ queryKey: keys.settings, queryFn: () => request(api.GET("/settings")), enabled });
}

export function useUpdateSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"Settings">) => request(api.PUT("/settings", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.settings }),
  });
}

export function useChannels(enabled = true) {
  return useQuery({
    queryKey: keys.channels,
    queryFn: async () => (await request(api.GET("/notification-channels"))).channels,
    enabled,
  });
}

export function useCreateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"ChannelInput">) => request(api.POST("/notification-channels", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.channels }),
  });
}


export function useUpdateChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: Schema<"ChannelPatch"> }) =>
      request(api.PATCH("/notification-channels/{id}", { params: { path: { id } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.channels }),
  });
}

export function useDeleteChannel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/notification-channels/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.channels });
      qc.invalidateQueries({ queryKey: keys.notificationRules });
    },
  });
}

export function useTestChannel() {
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/notification-channels/{id}/test", { params: { path: { id } } })),
  });
}

export function useNotificationRules(enabled = true) {
  return useQuery({
    queryKey: keys.notificationRules,
    queryFn: async () => (await request(api.GET("/notification-rules"))).rules,
    enabled,
  });
}

export function useCreateNotificationRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"NotificationRuleInput">) => request(api.POST("/notification-rules", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.notificationRules }),
  });
}

export function useUpdateNotificationRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: Schema<"NotificationRulePatch"> }) =>
      request(api.PATCH("/notification-rules/{id}", { params: { path: { id } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.notificationRules }),
  });
}

export function useDeleteNotificationRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/notification-rules/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.notificationRules }),
  });
}


export function useAPIKeys(enabled = true) {
  return useQuery({
    queryKey: keys.apiKeys,
    queryFn: async () => (await request(api.GET("/api-keys"))).keys,
    enabled,
  });
}

export function useCreateAPIKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"APIKeyInput">) => request(api.POST("/api-keys", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.apiKeys }),
  });
}

export function useRevokeAPIKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/api-keys/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.apiKeys }),
  });
}

export type Workspace = Schema<"Workspace">;
export type Project = Schema<"Project">;
export type ProjectInput = Schema<"ProjectInput">;
export type ProjectPatch = Schema<"ProjectPatch">;
export type ProjectModule = Schema<"ProjectModule">;

export function usePublicStatus(slug: string | undefined) {
  return useQuery({
    queryKey: keys.status(slug ?? ""),
    queryFn: () => request(api.GET("/public/status/{slug}", { params: { path: { slug: slug ?? "" } } })),
    enabled: !!slug,
    refetchInterval: 30_000,
  });
}

export type StatusPageConfig = Schema<"StatusPage">;
export type StatusPageInput = Schema<"StatusPageInput">;

export function useStatusPageConfig(slug: string | undefined) {
  return useQuery({
    queryKey: ["status-page-config", slug ?? ""],
    queryFn: () => request(api.GET("/status-pages/{slug}", { params: { path: { slug: slug ?? "" } } })),
    enabled: !!slug,
    retry: false,
  });
}

export function usePutStatusPage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ slug, body }: { slug: string; body: StatusPageInput }) => request(api.PUT("/status-pages/{slug}", { params: { path: { slug } }, body })),
    onSuccess: (_data, { slug }) => {
      void qc.invalidateQueries({ queryKey: ["status-page-config", slug] });
      void qc.invalidateQueries({ queryKey: keys.status(slug) });
    },
  });
}

export type StoredEvent = Schema<"StoredEvent">;
export type EventSchema = Schema<"EventSchemaResponse">;
export type EventField = EventSchema["fields"][number];
export type EventMeasureInput = Schema<"EventMeasureInput">;
export type EventMeasure = Schema<"EventMeasureResponse">;

/** Event names and the properties apps attach to them, discovered from recent events. */
export function useEventSchema(hours: number) {
  return useQuery({
    queryKey: ["events", "schema", hours],
    queryFn: () => request(api.GET("/events/schema", { params: { query: { hours } } })),
    refetchInterval: 60_000,
  });
}

/** The newest events, optionally of one name. Polls so the stream stays live. */
export function useRecentEvents(name: string | undefined, limit = 40) {
  return useQuery({
    queryKey: ["events", "recent", name ?? "", limit],
    queryFn: async () => (await request(api.GET("/events", { params: { query: { name: name || undefined, limit } } }))).events,
    refetchInterval: 10_000,
  });
}

/** One measure over the last `hours`, ending now. Pass null to wait until the question is complete. */
export function useEventMeasure(body: Omit<EventMeasureInput, "from" | "to"> | null, hours: number) {
  return useQuery({
    queryKey: ["events", "query", body, hours],
    // The window is computed per fetch, so a refetch slides it forward instead of changing the key.
    queryFn: () => request(api.POST("/events/query", { body: { ...body!, from: new Date(Date.now() - hours * 3_600_000).toISOString() } })),
    enabled: !!body,
    placeholderData: (prev) => prev,
    refetchInterval: 60_000,
  });
}

export function useSendEvents() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"EventBatchInput">) => request(api.POST("/events", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["events"] }),
  });
}

export function useWorkspaces() {
  return useQuery({
    queryKey: keys.workspaces,
    queryFn: async () => (await request(api.GET("/workspaces"))).workspaces,
    staleTime: 30_000,
  });
}

export function useProjects(workspaceId: string | undefined) {
  return useQuery({
    queryKey: keys.projects(workspaceId ?? ""),
    queryFn: async () => (await request(api.GET("/workspaces/{workspaceId}/projects", { params: { path: { workspaceId: workspaceId ?? "" } } }))).projects,
    enabled: !!workspaceId,
  });
}

export function useCreateProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ workspaceId, body }: { workspaceId: string; body: ProjectInput }) =>
      request(api.POST("/workspaces/{workspaceId}/projects", { params: { path: { workspaceId } }, body })),
    onSuccess: (_data, { workspaceId }) => {
      void qc.invalidateQueries({ queryKey: keys.workspaces });
      void qc.invalidateQueries({ queryKey: keys.projects(workspaceId) });
    },
  });
}

export function useUpdateProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: ProjectPatch }) =>
      request(api.PATCH("/projects/{id}", { params: { path: { id } }, body })),
    onSuccess: (data) => {
      const p = data as Project;
      void qc.invalidateQueries({ queryKey: keys.workspaces });
      void qc.invalidateQueries({ queryKey: keys.projects(p.workspaceId) });
    },
  });
}

export function useDeleteProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/projects/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.workspaces }),
  });
}

export function useProjectModules() {
  return useQuery({
    queryKey: keys.projectModules,
    queryFn: async () => (await request(api.GET("/project-modules"))).modules,
    staleTime: 30_000,
  });
}

export function useUpdateProjectModule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ module, enabled }: { module: Schema<"ProjectModule">["module"]; enabled: boolean }) =>
      request(api.PATCH("/project-modules/{module}", { params: { path: { module } }, body: { enabled } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.projectModules }),
  });
}

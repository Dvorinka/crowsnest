import { useEffect } from "react";
import { useMutation, useQueries, useQuery, useQueryClient } from "@tanstack/react-query";

import { minuteCheck, missingSites, siteRows } from "@/lib/site-list";
import { ApiError, api, throwOnError, type Schema } from "@/api/client";



import { keys, request } from "./hooks/shared";
import { useActiveProjectId, useActiveWorkspaceId } from "./hooks/core";
import type { KumaBackup, ProxmoxConnection, ProxmoxConnectionInput, ProxmoxTask, ProxmoxConnectionCheck } from "./hooks/shared";
export { keys } from "./hooks/shared";
export type * from "./hooks/shared";
export * from "./hooks/core";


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

export function useDomain(name: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.domain(name ?? ""), projectId],
    queryFn: () => request(api.GET("/domains/{name}", { params: { path: { name: name ?? "" } } })),
    enabled: enabled && !!name && !!projectId,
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

const screenshotKey = (name: string, projectId: string) => [...keys.domain(name), projectId, "screenshots"];

export function useScreenshots(name: string) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: screenshotKey(name, projectId),
    queryFn: async () => (await request(api.GET("/domains/{name}/screenshots", { params: { path: { name } } }))).screenshots,
    enabled: !!projectId,
  });
}

export function useCaptureScreenshot(name: string) {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: () => request(api.POST("/domains/{name}/screenshots", { params: { path: { name } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: screenshotKey(name, projectId) }),
  });
}

export function useDeleteScreenshot(name: string) {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async (shotId: string) => {
      const { error, response } = await api.DELETE("/domains/{name}/screenshots/{shotId}", { params: { path: { name, shotId } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: screenshotKey(name, projectId) }),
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

export function useMonitor(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.monitor(id ?? ""), projectId],
    queryFn: () => request(api.GET("/monitors/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!id && !!projectId,
    refetchInterval: 15_000,
  });
}

const probesKey = ["probes"] as const;

export function useProbes() {
  const workspaceId = useActiveWorkspaceId();
  return useQuery({
    queryKey: [...probesKey, workspaceId],
    queryFn: () => request(api.GET("/probes")),
    enabled: !!workspaceId,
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

export function useWatchSites() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationKey: ["watchSites", projectId],
    mutationFn: async (names: string[]) => {
      if (!projectId) throw new Error("No active project");
      // Pin the entire batch to the project selected when the button was pressed.
      const params = { header: { "X-Crowsnest-Project": projectId } };
      const [checks, domains] = await Promise.all([
        request(api.GET("/monitors", { params })), request(api.GET("/domains", { params })),
      ]);
      const selected = new Set(names);
      const missing = missingSites(siteRows(checks.monitors, domains.domains)).filter((name) => selected.has(name));
      for (const name of missing) await request(api.POST("/monitors", { params, body: minuteCheck(name) }));
      return missing.length;
    },
    onSettled: () => qc.invalidateQueries({ queryKey: [...keys.monitors, projectId] }),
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


export function useChanges(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.changes, projectId],
    queryFn: async () => (await request(api.GET("/changes"))).changes,
    enabled: enabled && !!projectId,
  });
}


export function useIncident(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.incident(id ?? ""), projectId],
    queryFn: () => request(api.GET("/incidents/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!id && !!projectId,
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
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.calendar, projectId],
    queryFn: async () => (await request(api.GET("/calendar"))).events,
    enabled: enabled && !!projectId,
  });
}

export function useMaintenanceWindows(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.maintenance, projectId],
    queryFn: async () => (await request(api.GET("/maintenance-windows"))).windows,
    enabled: enabled && !!projectId,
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

export function useUpdateSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"Settings">) => request(api.PUT("/settings", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.settings }),
  });
}

export function useFlags() {
  return useQuery({
    queryKey: keys.flags,
    queryFn: async () => (await request(api.GET("/flags"))).flags,
  });
}

export function useCreateFlag() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"FlagInput">) => request(api.POST("/flags", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.flags }),
  });
}

export function useImportFlags() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"FlagImportRequest">) => request(api.POST("/flags/import", { body })),
    onSuccess: (_data, body) => {
      if (!body.dryRun) void qc.invalidateQueries({ queryKey: keys.flags });
    },
  });
}

export function useUpdateFlag() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ key, body }: { key: string; body: Schema<"FlagPatch"> }) =>
      request(api.PATCH("/flags/{key}", { params: { path: { key } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.flags }),
  });
}

export function useDeleteFlag() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (key: string) => request(api.DELETE("/flags/{key}", { params: { path: { key } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.flags }),
  });
}

export function useExperiments() {
  return useQuery({
    queryKey: keys.experiments,
    queryFn: async () => (await request(api.GET("/experiments"))).experiments,
  });
}

export function useCreateExperiment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"ExperimentInput">) => request(api.POST("/experiments", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.experiments }),
  });
}

export function useUpdateExperiment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: Schema<"ExperimentPatch"> }) =>
      request(api.PATCH("/experiments/{id}", { params: { path: { id } }, body })),
    onSuccess: (_data, vars) => {
      qc.invalidateQueries({ queryKey: keys.experiments });
      qc.invalidateQueries({ queryKey: keys.experimentResults(vars.id) });
    },
  });
}

export function useDeleteExperiment() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/experiments/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.experiments }),
  });
}

export function useExperimentResults(id: string | null) {
  return useQuery({
    queryKey: keys.experimentResults(id ?? ""),
    queryFn: async () => request(api.GET("/experiments/{id}/results", { params: { path: { id: id ?? "" } } })),
    enabled: !!id,
  });
}

export function useRuntimeSettings() {
  return useQuery({
    queryKey: keys.runtimeSettings,
    queryFn: async () => request(api.GET("/settings/runtime")),
  });
}

export function useRuntimeSettingsSchema() {
  return useQuery({
    queryKey: keys.runtimeSettingsSchema,
    queryFn: async () => request(api.GET("/settings/schema")),
  });
}

export function useUpdateRuntimeSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"RuntimeSettingsUpdate">) => request(api.PATCH("/settings/runtime", { body })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.runtimeSettings });
      qc.invalidateQueries({ queryKey: keys.runtimeSettingsDiff });
    },
  });
}

export function useUnsetRuntimeSetting() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (key: string) => request(api.DELETE("/settings/runtime/{key}", { params: { path: { key } } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.runtimeSettings });
      qc.invalidateQueries({ queryKey: keys.runtimeSettingsDiff });
    },
  });
}

export function useSyncRuntimeSettings() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (dryRun: boolean) => request(api.POST("/settings/runtime/sync", { body: { dryRun } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: keys.runtimeSettings });
      qc.invalidateQueries({ queryKey: keys.runtimeSettingsDiff });
    },
  });
}

export function useChannels(enabled = true) {
  const workspaceId = useActiveWorkspaceId();
  return useQuery({
    queryKey: [...keys.channels, workspaceId],
    queryFn: async () => (await request(api.GET("/notification-channels"))).channels,
    enabled: enabled && !!workspaceId,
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
  const workspaceId = useActiveWorkspaceId();
  return useQuery({
    queryKey: [...keys.notificationRules, workspaceId],
    queryFn: async () => (await request(api.GET("/notification-rules"))).rules,
    enabled: enabled && !!workspaceId,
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
  const workspaceId = useActiveWorkspaceId();
  return useQuery({
    queryKey: [...keys.apiKeys, workspaceId],
    queryFn: async () => (await request(api.GET("/api-keys"))).keys,
    enabled: enabled && !!workspaceId,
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

export function useStatusPages(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.statusPages, projectId],
    queryFn: async () => (await request(api.GET("/status-pages"))).pages,
    enabled: enabled && !!projectId,
  });
}

export function useStatusPageConfig(slug: string | undefined) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["status-page-config", projectId, slug ?? ""],
    queryFn: () => request(api.GET("/status-pages/{slug}", { params: { path: { slug: slug ?? "" } } })),
    enabled: !!slug && !!projectId,
    retry: false,
  });
}

export function usePutStatusPage() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ slug, body }: { slug: string; body: StatusPageInput }) => request(api.PUT("/status-pages/{slug}", { params: { path: { slug } }, body })),
    onSuccess: (_data, { slug }) => {
      void qc.invalidateQueries({ queryKey: keys.statusPages });
      void qc.invalidateQueries({ queryKey: ["status-page-config"] });
      void qc.invalidateQueries({ queryKey: ["status-page-subscribers"] });
      void qc.invalidateQueries({ queryKey: keys.status(slug) });
    },
  });
}

export function useStatusPageSubscribers(slug: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["status-page-subscribers", projectId, slug ?? ""],
    queryFn: async () => (await request(api.GET("/status-pages/{slug}/subscribers", { params: { path: { slug: slug ?? "" } } }))).subscribers,
    enabled: enabled && !!slug && !!projectId,
  });
}

export function useDeleteStatusPageSubscriber() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ slug, id }: { slug: string; id: string }) => {
      const { error, response } = await api.DELETE("/status-pages/{slug}/subscribers/{id}", { params: { path: { slug, id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["status-page-subscribers"] }),
  });
}

export function useUnlockPublicStatus(slug: string | undefined) {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (password: string) => request(api.POST("/public/status/{slug}/unlock", { params: { path: { slug: slug ?? "" } }, body: { password } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.status(slug ?? "") }),
  });
}

export function useSubscribePublicStatus(slug: string | undefined) {
  return useMutation({
    mutationFn: (email: string) => request(api.POST("/public/status/{slug}/subscribe", { params: { path: { slug: slug ?? "" } }, body: { email } })),
  });
}

export type StoredEvent = Schema<"StoredEvent">;
export type EventSchema = Schema<"EventSchemaResponse">;
export type EventField = EventSchema["fields"][number];
export type EventMeasureInput = Schema<"EventMeasureInput">;
export type EventMeasure = Schema<"EventMeasureResponse">;

/** Event names and the properties apps attach to them, discovered from recent events. */
export function useEventSchema(hours: number) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["events", projectId, "schema", hours],
    queryFn: () => request(api.GET("/events/schema", { params: { query: { hours } } })),
    enabled: !!projectId,
    refetchInterval: 60_000,
  });
}

/** The newest events, optionally of one name. Polls so the stream stays live. */
export function useRecentEvents(name: string | undefined, limit = 40) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["events", projectId, "recent", name ?? "", limit],
    queryFn: async () => (await request(api.GET("/events", { params: { query: { name: name || undefined, limit } } }))).events,
    enabled: !!projectId,
    refetchInterval: 10_000,
  });
}

/** One measure over the last `hours`, ending now. Pass null to wait until the question is complete. */
export function useEventMeasure(body: Omit<EventMeasureInput, "from" | "to"> | null, hours: number) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["events", projectId, "query", body, hours],
    // The window is computed per fetch, so a refetch slides it forward instead of changing the key.
    queryFn: () => request(api.POST("/events/query", { body: { ...body!, from: new Date(Date.now() - hours * 3_600_000).toISOString() } })),
    enabled: !!body && !!projectId,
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
      void qc.invalidateQueries({ queryKey: ["switcher-projects"] });
      void qc.invalidateQueries({ queryKey: ["all-projects"] });
      void qc.invalidateQueries({ queryKey: ["all-project-vitals"] });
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
      void qc.invalidateQueries({ queryKey: ["switcher-projects"] });
      void qc.invalidateQueries({ queryKey: ["all-projects"] });
      void qc.invalidateQueries({ queryKey: ["all-project-vitals"] });
      void qc.invalidateQueries({ queryKey: keys.me });
    },
  });
}

export function useDeleteProject() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/projects/{id}", { params: { path: { id } } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.workspaces });
      void qc.invalidateQueries({ queryKey: ["switcher-projects"] });
      void qc.invalidateQueries({ queryKey: ["all-projects"] });
      void qc.invalidateQueries({ queryKey: ["all-project-vitals"] });
    },
  });
}

export type EntityRecord = Schema<"EntityRecord">;
export type EntityLink = Schema<"EntityLink">;
export type EntityDetail = Schema<"EntityDetailResponse">;
export type ChangeEvent = Schema<"ChangeEvent">;
export type ChangeEventInput = Schema<"ChangeEventInput">;

export function useEntity(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.entity(id ?? ""), projectId],
    queryFn: () => request(api.GET("/entities/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!id && !!projectId,
  });
}

/** Entity details (entity, links, changes) for several ids at once, results in id order.
 *  Shares the per-entity cache with useEntity, so repeated ids are fetched once. */
export function useEntityDetails(ids: string[], enabled = true) {
  const projectId = useActiveProjectId();
  return useQueries({
    queries: ids.map((id) => ({
      queryKey: [...keys.entity(id), projectId],
      queryFn: () => request(api.GET("/entities/{id}", { params: { path: { id } } })),
      enabled: enabled && !!id && !!projectId,
    })),
  });
}

export function useChangeEvents(environment?: string, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.changeEvents, projectId, environment ?? ""],
    queryFn: async () => (await request(api.GET("/change-events", { params: { query: { environment: environment && environment !== "all" ? environment : undefined, limit: 50 } } }))).changes,
    enabled: enabled && !!projectId,
  });
}

export function useCreateChangeEvent() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: ChangeEventInput) => request(api.POST("/change-events", { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.changeEvents });
      void qc.invalidateQueries({ queryKey: keys.entities });
    },
  });
}

export type IngestKey = Schema<"IngestKey">;
export type IngestKeyInput = Schema<"IngestKeyInput">;
export type IngestSourceStat = Schema<"IngestSourceStat">;
export type SpoolStatus = Schema<"SpoolStatus">;
export type SavedMeasure = Schema<"SavedMeasure">;
export type SavedMeasureInput = Schema<"SavedMeasureInput">;
export type EventFieldRole = Schema<"EventFieldRole">;
export type WebhookMapping = Schema<"WebhookMapping">;
export type WebhookMappingInput = Schema<"WebhookMappingInput">;
export type WebhookMappingPatch = Schema<"WebhookMappingPatch">;

export function useIngestKeys() {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.ingestKeys, projectId],
    queryFn: async () => (await request(api.GET("/ingest-keys"))).keys,
    enabled: !!projectId,
  });
}

export function useCreateIngestKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: IngestKeyInput) => request(api.POST("/ingest-keys", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.ingestKeys }),
  });
}

export function useRotateIngestKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/ingest-keys/{id}/rotate", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.ingestKeys }),
  });
}

export function useRevokeIngestKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/ingest-keys/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.ingestKeys }),
  });
}

export function useIngestSources() {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.ingestSources, projectId],
    queryFn: () => request(api.GET("/ingest-sources")),
    enabled: !!projectId,
    refetchInterval: 15_000,
  });
}

export function useSavedMeasures() {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.savedMeasures, projectId],
    queryFn: async () => (await request(api.GET("/events/measures"))).measures,
    enabled: !!projectId,
  });
}

export function useCreateSavedMeasure() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: SavedMeasureInput) => request(api.POST("/events/measures", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.savedMeasures }),
  });
}

export function useDeleteSavedMeasure() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/events/measures/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.savedMeasures }),
  });
}

export function useEventFieldRoles() {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.eventFieldRoles, projectId],
    queryFn: async () => (await request(api.GET("/events/field-roles"))).roles,
    enabled: !!projectId,
  });
}

export function useSetEventFieldRole() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ key, role }: { key: string; role: EventFieldRole["role"] }) =>
      request(api.PUT("/events/field-roles/{key}", { params: { path: { key } }, body: { role } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.eventFieldRoles });
      void qc.invalidateQueries({ queryKey: ["events"] });
    },
  });
}

export function useWebhookMappings() {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.webhookMappings, projectId],
    queryFn: async () => (await request(api.GET("/webhook-mappings"))).mappings,
    enabled: !!projectId,
  });
}

export function useCreateWebhookMapping() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: WebhookMappingInput) => request(api.POST("/webhook-mappings", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.webhookMappings }),
  });
}

export function useUpdateWebhookMapping() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: WebhookMappingPatch }) =>
      request(api.PATCH("/webhook-mappings/{id}", { params: { path: { id } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.webhookMappings }),
  });
}

export function useDeleteWebhookMapping() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/webhook-mappings/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.webhookMappings }),
  });
}

export type MetricsCardinality = Schema<"MetricsCardinality">;
export type ScrapeTarget = Schema<"ScrapeTarget">;
export type ScrapeTargetInput = Schema<"ScrapeTargetInput">;
export type ScrapeTargetPatch = Schema<"ScrapeTargetPatch">;
export type MetricAlertRule = Schema<"MetricAlertRule">;
export type MetricAlertRuleInput = Schema<"MetricAlertRuleInput">;
export type MetricAlertRulePatch = Schema<"MetricAlertRulePatch">;
export type PrometheusImportInput = Schema<"PrometheusImportInput">;
export type PromRangeSeries = { metric: Record<string, string>; values: [number, string][] };

export function useMetricsLabels(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.metricsLabels, projectId],
    queryFn: async () => (await request(api.GET("/labels"))).data,
    enabled: !!projectId && enabled,
    staleTime: 30_000,
  });
}

export function useMetricsLabelValues(name: string, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.metricsLabelValues(name), projectId],
    queryFn: async () => (await request(api.GET("/label/{name}/values", { params: { path: { name } } }))).data,
    enabled: !!projectId && !!name && enabled,
    staleTime: 30_000,
  });
}

export function useMetricsMetadata(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.metricsMetadata, projectId],
    queryFn: async () => (await request(api.GET("/metadata"))).data,
    enabled: !!projectId && enabled,
    staleTime: 30_000,
  });
}

export function useMetricsQueryRange(query: string, start: number, end: number, step: number, enabled = true, maxPoints = 3000) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.metricsQueryRange(query, start, end, step, maxPoints), projectId],
    queryFn: async () =>
      (
        await request(
          api.GET("/query_range", {
            params: { query: { query, start: String(start), end: String(end), step: `${step}s`, maxPoints } },
          }),
        )
      ).data,
    enabled: !!projectId && !!query.trim() && end > start && step > 0 && enabled,
    staleTime: 10_000,
  });
}

export function useMetricsCardinality(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.metricsCardinality, projectId],
    queryFn: () => request(api.GET("/metrics/cardinality")),
    enabled: !!projectId && enabled,
    refetchInterval: enabled ? 15_000 : false,
  });
}

export function useScrapeTargets(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.scrapeTargets, projectId],
    queryFn: async () => (await request(api.GET("/metrics/targets"))).targets,
    enabled: !!projectId && enabled,
    refetchInterval: enabled ? 15_000 : false,
  });
}

export function useCreateScrapeTarget() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: ScrapeTargetInput) => request(api.POST("/metrics/targets", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.scrapeTargets }),
  });
}

export function useUpdateScrapeTarget() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: ScrapeTargetPatch }) =>
      request(api.PATCH("/metrics/targets/{id}", { params: { path: { id } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.scrapeTargets }),
  });
}

export function useDeleteScrapeTarget() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/metrics/targets/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.scrapeTargets }),
  });
}

export function useRunScrapeTarget() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/metrics/targets/{id}/scrape", { params: { path: { id } } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.scrapeTargets });
      void qc.invalidateQueries({ queryKey: keys.metricsCardinality });
      void qc.invalidateQueries({ queryKey: keys.metricsLabelValues("__name__") });
    },
  });
}

export function useMetricAlertRules(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.metricAlertRules, projectId],
    queryFn: async () => (await request(api.GET("/metrics/alerts"))).rules,
    enabled: !!projectId && enabled,
    refetchInterval: enabled ? 15_000 : false,
  });
}

export function useCreateMetricAlertRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: MetricAlertRuleInput) => request(api.POST("/metrics/alerts", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.metricAlertRules }),
  });
}

export function useUpdateMetricAlertRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: MetricAlertRulePatch }) =>
      request(api.PATCH("/metrics/alerts/{id}", { params: { path: { id } }, body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.metricAlertRules }),
  });
}

export function useDeleteMetricAlertRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.DELETE("/metrics/alerts/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.metricAlertRules }),
  });
}

export function useEvaluateMetricAlertRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/metrics/alerts/{id}/evaluate", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.metricAlertRules }),
  });
}

export function useImportPrometheus() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: PrometheusImportInput) => request(api.POST("/import/prometheus", { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.scrapeTargets });
      void qc.invalidateQueries({ queryKey: keys.metricAlertRules });
      void qc.invalidateQueries({ queryKey: keys.channels });
      void qc.invalidateQueries({ queryKey: keys.notificationRules });
    },
  });
}

export type WebPushSubscription = Schema<"WebPushSubscription">;

export function useWebPushVapidKey() {
  return useQuery({
    queryKey: keys.webPushVapidKey,
    queryFn: () => request(api.GET("/webpush/vapid-key")),
  });
}

export function useWebPushSubscriptions() {
  return useQuery({
    queryKey: keys.webPushSubscriptions,
    queryFn: async () => (await request(api.GET("/webpush/subscriptions"))).subscriptions,
  });
}

export function useCreateWebPushSubscription() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"WebPushSubscriptionInput">) =>
      request(api.POST("/webpush/subscriptions", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.webPushSubscriptions }),
  });
}

export function useDeleteWebPushSubscription() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) =>
      request(api.DELETE("/webpush/subscriptions/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.webPushSubscriptions }),
  });
}

export function useHost(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.host(id ?? ""), projectId],
    queryFn: () => request(api.GET("/hosts/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!id && !!projectId,
    refetchInterval: 15_000,
  });
}

export function useInstallDefaultHostAlerts() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request(api.POST("/hosts/default-alerts")),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.metricAlertRules });
      void qc.invalidateQueries({ queryKey: keys.hosts });
    },
  });
}

export function useCreateHost() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"HostInput">) => request(api.POST("/hosts", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.hosts }),
  });
}

export function useUpdateHost() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: Schema<"HostPatch"> }) =>
      request(api.PATCH("/hosts/{id}", { params: { path: { id } }, body })),
    onSuccess: (_data, input) => {
      qc.invalidateQueries({ queryKey: keys.host(input.id) });
      qc.invalidateQueries({ queryKey: keys.hosts });
    },
  });
}

export function useDeleteHost() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/hosts/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.hosts }),
  });
}

export function useRotateHostToken() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/hosts/{id}/rotate-token", { params: { path: { id } } })),
    onSuccess: (_data, id) => {
      qc.invalidateQueries({ queryKey: keys.host(id) });
      qc.invalidateQueries({ queryKey: keys.hosts });
    },
  });
}

export function useHostContainers(hostId: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.hostContainers, projectId, hostId ?? "all"],
    queryFn: async () => {
      const data = await request(api.GET("/hosts/containers", { params: { query: { hostId } } }));
      return data.containers;
    },
    enabled: enabled && !!projectId,
    refetchInterval: 15_000,
  });
}

export function useProxmoxConnections(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.proxmoxConnections, projectId],
    queryFn: async () => (await request(api.GET("/proxmox/connections"))).connections,
    enabled: enabled && !!projectId,
    refetchInterval: 15_000,
  });
}

export function useProxmoxGuests(connectionId?: string, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.proxmoxGuests, projectId, connectionId ?? "all"],
    queryFn: async () => (await request(api.GET("/proxmox/guests", { params: { query: connectionId ? { connectionId } : {} } }))).guests,
    enabled: enabled && !!projectId,
    refetchInterval: 15_000,
  });
}

export function useCreateProxmoxConnection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: ProxmoxConnectionInput) => request(api.POST("/proxmox/connections", { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.proxmoxConnections });
      void qc.invalidateQueries({ queryKey: keys.proxmoxGuests });
    },
  });
}

export function useUpdateProxmoxConnection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: ProxmoxConnectionInput }) => {
      const data = await request(api.PATCH("/proxmox/connections/{id}", { params: { path: { id } }, body }));
      return (data as unknown as { connection: ProxmoxConnection }).connection;
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.proxmoxConnections });
      void qc.invalidateQueries({ queryKey: keys.proxmoxGuests });
    },
  });
}

export function useCheckProxmoxConnection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const data = await request(api.POST("/proxmox/connections/{id}/check", { params: { path: { id } } }));
      return (data as unknown as { check: ProxmoxConnectionCheck }).check;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.proxmoxConnections }),
  });
}

export function useSubmitProxmoxGuestAction() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, action, requestKey }: { id: string; action: "start" | "shutdown" | "reboot"; requestKey: string }) => {
      const data = await request(api.POST("/proxmox/guests/{id}/actions", {
        params: { path: { id } },
        body: { action, requestKey },
      }));
      return data as unknown as { task: ProxmoxTask; duplicate: boolean };
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.proxmoxTasks });
      void qc.invalidateQueries({ queryKey: keys.proxmoxGuests });
    },
  });
}

export function useProxmoxTasks(filters: { guestId?: string; connectionId?: string; limit?: number } = {}, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.proxmoxTasks, projectId, filters.guestId ?? "", filters.connectionId ?? "", filters.limit ?? 25],
    queryFn: async () => {
      const data = await request(api.GET("/proxmox/tasks", { params: { query: {
        guestId: filters.guestId || undefined,
        connectionId: filters.connectionId || undefined,
        limit: filters.limit ?? 25,
      } } }));
      return (data as unknown as { tasks: ProxmoxTask[] }).tasks;
    },
    enabled: enabled && !!projectId,
    refetchInterval: (query) => {
      const tasks = query.state.data as ProxmoxTask[] | undefined;
      return tasks?.some((t) => t.state === "pending" || t.state === "running") ? 1500 : false;
    },
  });
}

export function useDeleteProxmoxConnection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/proxmox/connections/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.proxmoxConnections });
      void qc.invalidateQueries({ queryKey: keys.proxmoxGuests });
      void qc.invalidateQueries({ queryKey: keys.hosts });
    },
  });
}

export function useHostsHeatmap(metric: "cpu" | "mem" | "io" = "cpu", enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.hostsHeatmap, metric, projectId],
    queryFn: () => request(api.GET("/hosts/heatmap", { params: { query: { metric } } })),
    enabled: enabled && !!projectId,
    refetchInterval: 15_000,
  });
}

/*─────────────────────────────────────────────────────────────────────────────
  Issues and error DSN keys
  Response bodies are untyped in the generated schema (Record<string, never>),
  so the interfaces below mirror the JSON tags in internal/store/errors.go.
─────────────────────────────────────────────────────────────────────────────*/

export type Issue = {
  id: string;
  projectId: string;
  groupingVersion: number;
  title: string;
  culprit: string;
  level: string;
  status: string;
  resolvedInRelease?: string;
  resolvedInNextRelease?: boolean;
  ignoreUntil?: string | null;
  assignedUserId?: string | null;
  firstSeenAt: string;
  lastSeenAt: string;
  resolvedAt?: string | null;
  regressedAt?: string | null;
  eventCount: number;
  userCount: number;
  release?: string;
  environment?: string;
  platform?: string;
  lastEventId?: string;
  tags?: unknown;
  createdAt: string;
  updatedAt: string;
};

export type ErrorEvent = {
  id: string;
  projectId: string;
  issueId: string;
  eventId: string;
  receivedAt: string;
  occurredAt: string;
  release?: string;
  environment?: string;
  level: string;
  platform?: string;
  transaction?: string;
  message?: string;
  culprit?: string;
  exceptionType?: string;
  exceptionValue?: string;
  stacktrace?: unknown;
  breadcrumbs?: unknown;
  tags?: unknown;
  request?: unknown;
  userContext?: unknown;
  sdk?: unknown;
  payload?: unknown;
};

export type ErrorKey = {
  id: string;
  projectId: string;
  dsnProjectId: number;
  publicKey: string;
  enabled: boolean;
  rateLimitPerMin: number;
  lastUsedAt?: string | null;
  createdAt: string;
  updatedAt: string;
};

export type IssueListResponse = { issues: Issue[]; nextCursor: string };
export type IssueDetailResponse = { issue: Issue; events: ErrorEvent[] };
export type ErrorKeyListResponse = { keys: ErrorKey[] };

export type IssueFilterInput = {
  status?: string;
  environment?: string;
  release?: string;
  level?: string;
  search?: string;
  assignedUserId?: string;
  cursor?: string;
  limit?: number;
};

export type IssuePatchInput = {
  status?: "unresolved" | "resolved" | "ignored" | "regressed";
  resolvedInRelease?: string;
  resolveInNextRelease?: boolean;
  ignoreUntil?: string;
  clearIgnoreUntil?: boolean;
  assignedUserId?: string;
  clearAssignee?: boolean;
};

export function useIssues(filters: IssueFilterInput, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.issues, projectId, filters.status ?? "", filters.environment ?? "", filters.release ?? "", filters.level ?? "", filters.search ?? "", filters.cursor ?? ""],
    queryFn: async () => {
      const data = await request(api.GET("/issues", { params: { query: {
        status: filters.status as "unresolved" | "resolved" | "ignored" | "regressed" | undefined,
        environment: filters.environment || undefined,
        release: filters.release || undefined,
        level: filters.level || undefined,
        search: filters.search || undefined,
        assignedUserId: filters.assignedUserId || undefined,
        cursor: filters.cursor || undefined,
        limit: filters.limit ?? 50,
      } } }));
      return data as unknown as IssueListResponse;
    },
    enabled: enabled && !!projectId,
    refetchInterval: 30_000,
  });
}

export function useIssue(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.issue(id ?? ""), projectId],
    queryFn: async () => {
      const data = await request(api.GET("/issues/{id}", { params: { path: { id: id ?? "" } } }));
      return data as unknown as IssueDetailResponse;
    },
    enabled: enabled && !!id && !!projectId,
    refetchInterval: 30_000,
  });
}

export type ErrorAttachment = Schema<"ErrorAttachment">;

export function useIssueAttachments(issueId: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.issueAttachments(issueId ?? ""), projectId],
    queryFn: async () => {
      const data = await request(api.GET("/issues/{id}/attachments", { params: { path: { id: issueId ?? "" } } }));
      return (data as unknown as { attachments: ErrorAttachment[] }).attachments;
    },
    enabled: enabled && !!issueId && !!projectId,
  });
}

export function useUpdateIssue() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: IssuePatchInput }) => {
      const data = await request(api.PATCH("/issues/{id}", { params: { path: { id } }, body }));
      return (data as unknown as { issue: Issue }).issue;
    },
    onSuccess: (issue) => {
      void qc.invalidateQueries({ queryKey: keys.issues });
      void qc.invalidateQueries({ queryKey: keys.issue(issue.id) });
    },
  });
}

export function useErrorKeys(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.errorKeys, projectId],
    queryFn: async () => {
      const data = await request(api.GET("/error-keys"));
      return (data as unknown as ErrorKeyListResponse).keys;
    },
    enabled: enabled && !!projectId,
  });
}

export function useCreateErrorKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: { publicKey?: string; rateLimitPerMin?: number }) => {
      const data = await request(api.POST("/error-keys", { body }));
      return (data as unknown as { key: ErrorKey }).key;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.errorKeys }),
  });
}

export function useRotateErrorKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const data = await request(api.POST("/error-keys/{id}/rotate", { params: { path: { id } } }));
      return (data as unknown as { key: ErrorKey }).key;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.errorKeys }),
  });
}

export function useUpdateErrorKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: { enabled?: boolean; rateLimitPerMin?: number } }) => {
      const data = await request(api.PATCH("/error-keys/{id}", { params: { path: { id } }, body }));
      return (data as unknown as { key: ErrorKey }).key;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.errorKeys }),
  });
}

export function useDeleteErrorKey() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/error-keys/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.errorKeys }),
  });
}

export type ErrorRule = Schema<"ErrorRule">;
export type ErrorRuleInput = Schema<"ErrorRuleInput">;
export type ErrorRulePatch = Schema<"ErrorRulePatch">;

export function useErrorRules(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.errorRules, projectId],
    queryFn: async () => {
      const data = await request(api.GET("/error-rules"));
      return (data as unknown as { rules: ErrorRule[] }).rules;
    },
    enabled: enabled && !!projectId,
  });
}

export function useCreateErrorRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: ErrorRuleInput) => {
      const data = await request(api.POST("/error-rules", { body }));
      return (data as unknown as { rule: ErrorRule }).rule;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.errorRules }),
  });
}

export function useUpdateErrorRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: ErrorRulePatch }) => {
      const data = await request(api.PATCH("/error-rules/{id}", { params: { path: { id } }, body }));
      return (data as unknown as { rule: ErrorRule }).rule;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.errorRules }),
  });
}

export function useDeleteErrorRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/error-rules/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.errorRules }),
  });
}

export type Release = {
  id: string;
  projectId: string;
  version: string;
  createdAt: string;
};

export type ReleaseHealth = {
  release: string;
  sessions: number;
  crashedSessions: number;
  erroredSessions: number;
  abnormalSessions: number;
  totalUsers: number;
  crashedUsers: number;
  crashFreeSessions: number;
  crashFreeUsers: number;
  firstSessionAt?: string | null;
  lastSessionAt?: string | null;
};

export type ReleaseListResponse = { releases: { release: Release; health: ReleaseHealth }[] };

export function useReleases(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.releases, projectId],
    queryFn: async () => {
      const data = await request(api.GET("/releases"));
      return data as unknown as ReleaseListResponse;
    },
    enabled: enabled && !!projectId,
    refetchInterval: 30_000,
  });
}

/*─────────────────────────────────────────────────────────────────────────────
  Dashboards, shares, built-ins and Grafana import
─────────────────────────────────────────────────────────────────────────────*/

export type Dashboard = Schema<"Dashboard">;
export type DashboardVariable = Schema<"DashboardVariable">;
export type Panel = Schema<"Panel">;
export type PanelInput = Schema<"PanelInput">;
export type PanelPatch = Schema<"PanelPatch">;
export type DashboardInput = Schema<"DashboardInput">;
export type DashboardPatch = Schema<"DashboardPatch">;
export type DashboardShare = Schema<"DashboardShare">;
export type BuiltinDashboard = Schema<"BuiltinDashboard">;

export function useDashboards(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.dashboards, projectId],
    queryFn: async () => (await request(api.GET("/dashboards"))).dashboards,
    enabled: enabled && !!projectId,
  });
}

export function useCreateDashboard() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: DashboardInput) => (await request(api.POST("/dashboards", { body }))).dashboard,
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.dashboards }),
  });
}

export function useUpdateDashboard() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: DashboardPatch }) =>
      (await request(api.PATCH("/dashboards/{id}", { params: { path: { id } }, body }))).dashboard,
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.dashboards }),
  });
}

export function useDeleteDashboard() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/dashboards/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.dashboards }),
  });
}

export function useCreatePanel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ dashboardId, body }: { dashboardId: string; body: PanelInput }) =>
      (await request(api.POST("/dashboards/{id}/panels", { params: { path: { id: dashboardId } }, body }))).panel,
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.dashboards }),
  });
}

export function useUpdatePanel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: PanelPatch }) =>
      (await request(api.PATCH("/panels/{id}", { params: { path: { id } }, body }))).panel,
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.dashboards }),
  });
}

export function useDeletePanel() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/panels/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.dashboards }),
  });
}

export function useLabelValuesWithMatch(label: string, match: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.metricsLabelValues(label), "match", match ?? "", projectId],
    queryFn: async () => {
      const data = await request(api.GET("/label/{name}/values", {
        params: { path: { name: label }, query: match ? { "match[]": [match] } : undefined },
      }));
      return data.data as string[];
    },
    enabled: enabled && !!projectId && !!label,
    staleTime: 30_000,
  });
}

export function useDashboardBuiltins(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.dashboardBuiltins, projectId],
    queryFn: async () => (await request(api.GET("/dashboard-builtins"))).builtins,
    enabled: enabled && !!projectId,
  });
}

export function useApplyBuiltinDashboard() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => request(api.POST("/dashboard-builtins/{id}", { params: { path: { id } } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.dashboards }),
  });
}

export function useImportGrafana() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: { json?: string; url?: string; token?: string; dryRun?: boolean }) =>
      request(api.POST("/dashboards/import/grafana", { body })) as unknown as Promise<{
        created: number; updated: number; notes: string[]; dryRun: boolean;
        names: string[]; dashboards: Dashboard[];
      }>,
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.dashboards }),
  });
}

export function useDashboardShares(dashboardId: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.dashboardShares(dashboardId ?? ""), projectId],
    queryFn: async () => (await request(api.GET("/dashboards/{id}/shares", { params: { path: { id: dashboardId ?? "" } } }))).shares,
    enabled: enabled && !!dashboardId && !!projectId,
  });
}

export function useCreateDashboardShare() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: { label?: string; variables?: Record<string, string> } }) =>
      request(api.POST("/dashboards/{id}/shares", { params: { path: { id } }, body })) as unknown as Promise<{ share: DashboardShare; token: string }>,
    onSuccess: (_data, vars) => qc.invalidateQueries({ queryKey: keys.dashboardShares(vars.id) }),
  });
}

export function useRevokeDashboardShare() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id }: { id: string; dashboardId: string }) => {
      const { error, response } = await api.DELETE("/shares/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: (_data, vars) => qc.invalidateQueries({ queryKey: keys.dashboardShares(vars.dashboardId) }),
  });
}

/*─────────────────────────────────────────────────────────────────────────────
  Inbox (v1.6 Lite)
─────────────────────────────────────────────────────────────────────────────*/

export type InboxConversation = Schema<"InboxConversation">;
export type InboxMessage = Schema<"InboxMessage">;
export type InboxCustomer = Schema<"InboxCustomer">;
export type InboxRoutingRule = Schema<"InboxRoutingRule">;
export type InboxReplyTarget = Schema<"InboxReplyTarget">;
export type InboxMiss = Schema<"InboxMiss">;
export type InboxContextData = Schema<"InboxContextResponse">;

function inboxHeaders(projectId: string) {
  return { "X-Crowsnest-Project": projectId };
}

export function useInboxConversations(filters: { status?: string; assignee?: string; channel?: string; search?: string; limit?: number } = {}, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["inbox-conversations", projectId, filters.status ?? "", filters.assignee ?? "", filters.channel ?? "", filters.search ?? "", filters.limit ?? 100],
    queryFn: async () => {
      const data = await request(api.GET("/projects/{id}/conversations", {
        params: { path: { id: projectId ?? "" }, query: {
          status: (filters.status || undefined) as "open" | "waiting" | "resolved" | undefined,
          assignee: filters.assignee || undefined,
          channel: filters.channel || undefined,
          search: filters.search || undefined,
          limit: filters.limit ?? 100,
        } },
        headers: inboxHeaders(projectId ?? ""),
      }));
      return data.conversations as InboxConversation[];
    },
    enabled: enabled && !!projectId,
    refetchInterval: 15_000,
  });
}

export function useInboxConversation(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["inbox-conversation", projectId, id ?? ""],
    queryFn: async () => {
      const data = await request(api.GET("/conversations/{id}", { params: { path: { id: id ?? "" } }, headers: inboxHeaders(projectId ?? "") }));
      return data.conversation as InboxConversation;
    },
    enabled: enabled && !!projectId && !!id,
    refetchInterval: 10_000,
  });
}

export function useUpdateInboxConversation() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: Record<string, unknown> }) => {
      const data = await request(api.PATCH("/conversations/{id}", { params: { path: { id } }, body: body as never, headers: inboxHeaders(projectId ?? "") }));
      return data.conversation as InboxConversation;
    },
    onSuccess: (_data, vars) => {
      void qc.invalidateQueries({ queryKey: ["inbox-conversations"] });
      void qc.invalidateQueries({ queryKey: ["inbox-conversation", projectId, vars.id] });
      void qc.invalidateQueries({ queryKey: ["inbox-context", projectId, vars.id] });
    },
  });
}

export function useSendInboxMessage() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async ({ id, body, requestKey }: { id: string; body: string; requestKey: string }) => {
      const data = await request(api.POST("/conversations/{id}/messages", {
        params: { path: { id } },
        body: { body, requestKey },
        headers: { ...inboxHeaders(projectId ?? ""), "Idempotency-Key": requestKey },
      }));
      return data as unknown as { conversation: InboxConversation; message: InboxMessage; delivered: boolean; duplicate: boolean; deliveryError?: string; outbox?: Record<string, unknown> };
    },
    onSuccess: (_data, vars) => {
      void qc.invalidateQueries({ queryKey: ["inbox-conversations"] });
      void qc.invalidateQueries({ queryKey: ["inbox-conversation", projectId, vars.id] });
      void qc.invalidateQueries({ queryKey: ["inbox-context", projectId, vars.id] });
    },
  });
}

export function useLinkInboxConversation() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: { issueId?: string; incidentId?: string; clearIssue?: boolean; clearIncident?: boolean } }) => {
      const data = await request(api.POST("/conversations/{id}/links", { params: { path: { id } }, body, headers: inboxHeaders(projectId ?? "") }));
      return data.conversation as InboxConversation;
    },
    onSuccess: (_data, vars) => {
      void qc.invalidateQueries({ queryKey: ["inbox-conversations"] });
      void qc.invalidateQueries({ queryKey: ["inbox-conversation", projectId, vars.id] });
      void qc.invalidateQueries({ queryKey: ["inbox-context", projectId, vars.id] });
    },
  });
}

export function useInboxContext(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["inbox-context", projectId, id ?? ""],
    queryFn: async () => {
      const data = await request(api.GET("/conversations/{id}/context", { params: { path: { id: id ?? "" } }, headers: inboxHeaders(projectId ?? "") }));
      return data as unknown as InboxContextData;
    },
    enabled: enabled && !!projectId && !!id,
  });
}

export function useInboxMisses(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["inbox-misses", projectId],
    queryFn: async () => {
      const data = await request(api.GET("/projects/{id}/inbox/misses", { params: { path: { id: projectId ?? "" } }, headers: inboxHeaders(projectId ?? "") }));
      return data.misses as InboxMiss[];
    },
    enabled: enabled && !!projectId,
    refetchInterval: 30_000,
  });
}

export function useInboxRoutingRules(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["inbox-rules", projectId],
    queryFn: async () => {
      const data = await request(api.GET("/projects/{id}/routing-rules", { params: { path: { id: projectId ?? "" } }, headers: inboxHeaders(projectId ?? "") }));
      return data.rules as InboxRoutingRule[];
    },
    enabled: enabled && !!projectId,
  });
}

export function useCreateInboxRule() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async (body: Record<string, unknown>) => {
      const data = await request(api.POST("/projects/{id}/routing-rules", { params: { path: { id: projectId ?? "" } }, body: body as never, headers: inboxHeaders(projectId ?? "") }));
      return data.rule as InboxRoutingRule;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["inbox-rules"] }),
  });
}

export function useUpdateInboxRule() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: Record<string, unknown> }) => {
      const data = await request(api.PATCH("/routing-rules/{id}", { params: { path: { id } }, body: body as never, headers: inboxHeaders(projectId ?? "") }));
      return data.rule as InboxRoutingRule;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["inbox-rules"] }),
  });
}

export function useDeleteInboxRule() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/routing-rules/{id}", { params: { path: { id } }, headers: inboxHeaders(projectId ?? "") });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["inbox-rules"] }),
  });
}

export function useInboxReplyTargets(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["inbox-targets", projectId],
    queryFn: async () => {
      const data = await request(api.GET("/projects/{id}/reply-targets", { params: { path: { id: projectId ?? "" } }, headers: inboxHeaders(projectId ?? "") }));
      return data.targets as InboxReplyTarget[];
    },
    enabled: enabled && !!projectId,
  });
}

export function useCreateInboxTarget() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async (body: Record<string, unknown>) => {
      const data = await request(api.POST("/projects/{id}/reply-targets", { params: { path: { id: projectId ?? "" } }, body: body as never, headers: inboxHeaders(projectId ?? "") }));
      return data.target as InboxReplyTarget;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["inbox-targets"] }),
  });
}

export function useUpdateInboxTarget() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: Record<string, unknown> }) => {
      const data = await request(api.PATCH("/reply-targets/{id}", { params: { path: { id } }, body: body as never, headers: inboxHeaders(projectId ?? "") }));
      return data.target as InboxReplyTarget;
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["inbox-targets"] }),
  });
}

export function useDeleteInboxTarget() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/reply-targets/{id}", { params: { path: { id } }, headers: inboxHeaders(projectId ?? "") });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["inbox-targets"] }),
  });
}

export function useInboxAddress(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["inbox-address", projectId],
    queryFn: async () => {
      try {
        const data = await request(api.GET("/inbox/address", { headers: inboxHeaders(projectId ?? "") }));
        return (data as unknown as { address: string }).address;
      } catch (err) {
        if (err instanceof ApiError && err.status === 404) return "";
        throw err;
      }
    },
    enabled: enabled && !!projectId,
  });
}

export function useCreateInboxAddress() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: async () => request(api.POST("/inbox/address", { headers: inboxHeaders(projectId ?? "") })) as unknown as Promise<{ address: string; token: string; webhookPath: string }>,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["inbox-address"] }),
  });
}

// ---------- v2.0 Telemetry plane hooks ----------

export type ServiceMapResponse = Schema<"ServiceMapResponse">;
export type ServiceMapNode = Schema<"ServiceMapNode">;
export type ServiceMapEdge = Schema<"ServiceMapEdge">;
export type TraceListResponse = Schema<"TraceListResponse">;
export type TraceSummary = Schema<"TraceSummary">;
export type TraceDetailResponse = Schema<"TraceDetailResponse">;
export type TraceDetailSpan = Schema<"TraceDetailSpan">;
export type LogQueryResponse = Schema<"LogQueryResponse">;
export type LogRecordItem = Schema<"LogRecordItem">;
export type TelemetryStatusResponse = Schema<"TelemetryStatusResponse">;
export type SQLConsoleResponse = Schema<"SQLConsoleResponse">;
export type SQLAuditEntry = Schema<"SQLAuditEntry">;
export type QueryRule = Schema<"QueryRule">;
export type QueryRuleInput = Schema<"QueryRuleInput">;
export type QueryRulePatch = Schema<"QueryRulePatch">;

export function useServiceMap(params: { range: "1h" | "6h" | "24h" | "7d"; focus?: string; hops?: 1 | 2; limit?: number }, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["service-map", projectId, params.range, params.focus ?? "", params.hops ?? 1, params.limit ?? 20000],
    queryFn: () =>
      request(
        api.GET("/service-map", {
          params: {
            query: {
              range: params.range,
              ...(params.focus ? { focus: params.focus } : {}),
              ...(params.focus ? { hops: params.hops ?? 1 } : {}),
              ...(params.limit ? { limit: params.limit } : {}),
            },
          },
        }),
      ),
    enabled: enabled && !!projectId,
    retry: false,
    refetchInterval: 30_000,
  });
}

export function useTraces(
  params: {
    q?: string;
    range?: "15m" | "1h" | "6h" | "24h" | "7d" | "30d";
    minDurationMs?: number;
    maxDurationMs?: number;
    service?: string;
    status?: "ok" | "error";
    sort?: "slow" | "new";
    limit?: number;
  },
  enabled = true,
) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["traces", projectId, params],
    queryFn: () =>
      request(
        api.GET("/traces", {
          params: {
            query: {
              ...(params.q ? { q: params.q } : {}),
              range: params.range ?? "1h",
              ...(params.minDurationMs !== undefined ? { minDurationMs: params.minDurationMs } : {}),
              ...(params.maxDurationMs !== undefined ? { maxDurationMs: params.maxDurationMs } : {}),
              ...(params.service ? { service: params.service } : {}),
              ...(params.status ? { status: params.status } : {}),
              sort: params.sort ?? "slow",
              limit: params.limit ?? 50,
            },
          },
        }),
      ),
    enabled: enabled && !!projectId,
    retry: false,
    refetchInterval: 30_000,
  });
}

export function useTraceDetail(traceId: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["trace", projectId, traceId ?? ""],
    queryFn: () => request(api.GET("/traces/{traceId}", { params: { path: { traceId: traceId ?? "" }, query: { limit: 5000 } } })),
    enabled: enabled && !!projectId && !!traceId,
    retry: false,
  });
}

export function useLogs(
  params: {
    q?: string;
    range?: "15m" | "1h" | "6h" | "24h" | "7d" | "30d";
    from?: string;
    to?: string;
    limit?: number;
  },
  enabled = true,
) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["logs", projectId, params],
    queryFn: () =>
      request(
        api.GET("/logs", {
          params: {
            query: {
              ...(params.q ? { q: params.q } : {}),
              ...(params.from && params.to ? { from: params.from, to: params.to } : { range: params.range ?? "1h" }),
              limit: params.limit ?? 200,
            },
          },
        }),
      ),
    enabled: enabled && !!projectId,
    retry: false,
  });
}

export function useQueryRules(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["query-rules", projectId],
    queryFn: async () => (await request(api.GET("/query-rules"))).rules,
    enabled: enabled && !!projectId,
  });
}

export function useCreateQueryRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (body: QueryRuleInput) => (await request(api.POST("/query-rules", { body }))).rule,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["query-rules"] }),
  });
}

export function useUpdateQueryRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ id, body }: { id: string; body: QueryRulePatch }) =>
      (await request(api.PATCH("/query-rules/{id}", { params: { path: { id } }, body }))).rule,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["query-rules"] }),
  });
}

export function useDeleteQueryRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/query-rules/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["query-rules"] }),
  });
}

export function useEvaluateQueryRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => (await request(api.POST("/query-rules/{id}/evaluate", { params: { path: { id } } }))).rule,
    onSuccess: () => qc.invalidateQueries({ queryKey: ["query-rules"] }),
  });
}

export function useExecuteTelemetrySQL() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: { sql: string; maxRows?: number }) => request(api.POST("/telemetry/sql", { body })),
    onSettled: () => qc.invalidateQueries({ queryKey: ["telemetry-sql-audit"] }),
  });
}

export function useTelemetrySQLAudit(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["telemetry-sql-audit", projectId],
    queryFn: async () => (await request(api.GET("/telemetry/sql/audit"))).entries,
    enabled: enabled && !!projectId,
  });
}

// ---------- v2.1 Alerting, On-Call, Silences & Sightline hooks ----------

export type AlertSilence = Schema<"AlertSilence">;
export type AlertSilenceInput = Schema<"AlertSilenceInput">;
export type OnCallScheduleRecord = Schema<"OnCallScheduleRecord">;
export type OnCallScheduleInput = Schema<"OnCallScheduleInput">;
export type OnCallImportInput = Schema<"OnCallImportInput">;
export type OnCallOverrideInput = Schema<"OnCallOverrideInput">;
export type OnCallCurrentResponse = Schema<"OnCallCurrentResponse">;
export type OnCallCurrentSchedule = Schema<"OnCallCurrentSchedule">;
export type EscalationPolicy = Schema<"EscalationPolicy">;
export type EscalationPolicyInput = Schema<"EscalationPolicyInput">;
export type SightlineReport = Schema<"SightlineReport">;
export type SightlineLayerEvidence = Schema<"SightlineLayerEvidence">;
export type TelemetryDependency = Schema<"TelemetryDependency">;
export type AlertRule = Schema<"AlertRule">;
export type AlertRuleInput = Schema<"AlertRuleInput">;
export type AlertRulePreview = Schema<"AlertRulePreview">;
export type AlertRecord = Schema<"Alert">;

export function useAlertRules(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.alertRules, projectId],
    queryFn: async () => (await request(api.GET("/alert-rules"))).rules,
    enabled: enabled && !!projectId,
    refetchInterval: enabled ? 15_000 : false,
  });
}

export function useCreateAlertRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: AlertRuleInput) => request(api.POST("/alert-rules", { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.alertRules });
      void qc.invalidateQueries({ queryKey: keys.alerts });
    },
  });
}

export function useUpdateAlertRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, body }: { id: string; body: AlertRuleInput }) =>
      request(api.PATCH("/alert-rules/{id}", { params: { path: { id } }, body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.alertRules });
      void qc.invalidateQueries({ queryKey: keys.alerts });
    },
  });
}

export function useDeleteAlertRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/alert-rules/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.alertRules });
      void qc.invalidateQueries({ queryKey: keys.alerts });
    },
  });
}

export function useEvaluateAlertRule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/alert-rules/{id}/evaluate", { params: { path: { id } } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.alertRules });
      void qc.invalidateQueries({ queryKey: keys.alerts });
    },
  });
}

export function usePreviewAlertRule() {
  return useMutation({
    mutationFn: (body: AlertRuleInput) => request(api.POST("/alert-rules/preview", { body })),
  });
}

export function useAlerts(options: { state?: "firing" | "resolved"; limit?: number } = {}, enabled = true) {
  const projectId = useActiveProjectId();
  const state = options.state ?? "";
  const limit = options.limit ?? 0;
  return useQuery({
    queryKey: [...keys.alerts, projectId, state, limit],
    queryFn: async () => (await request(api.GET("/alerts", { query: options }))).alerts,
    enabled: enabled && !!projectId,
    refetchInterval: enabled ? 15_000 : false,
  });
}

export function useSilences(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["silences", projectId],
    queryFn: async () => (await request(api.GET("/silences"))).silences,
    enabled: enabled && !!projectId,
  });
}

export function useCreateSilence() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: AlertSilenceInput) => request(api.POST("/silences", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["silences"] }),
  });
}

export function useExpireSilence() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/silences/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["silences"] }),
  });
}

export function useOnCallSchedules(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["oncall-schedules", projectId],
    queryFn: async () => (await request(api.GET("/oncall/schedules"))).schedules,
    enabled: enabled && !!projectId,
  });
}

export function useCreateOnCallSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: OnCallScheduleInput) => request(api.POST("/oncall/schedules", { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["oncall-schedules"] });
      void qc.invalidateQueries({ queryKey: ["oncall-current"] });
    },
  });
}

export function useImportOnCallSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: OnCallImportInput) => request(api.POST("/oncall/import", { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["oncall-schedules"] });
      void qc.invalidateQueries({ queryKey: ["oncall-current"] });
    },
  });
}

export function useDeleteOnCallSchedule() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/oncall/schedules/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["oncall-schedules"] });
      void qc.invalidateQueries({ queryKey: ["oncall-current"] });
    },
  });
}

export function useCreateOnCallOverride() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ scheduleId, body }: { scheduleId: string; body: OnCallOverrideInput }) =>
      request(api.POST("/oncall/schedules/{id}/overrides", { params: { path: { id: scheduleId } }, body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["oncall-schedules"] });
      void qc.invalidateQueries({ queryKey: ["oncall-current"] });
    },
  });
}

export function useDeleteOnCallOverride() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async ({ scheduleId, overrideId }: { scheduleId: string; overrideId: string }) => {
      const { error, response } = await api.DELETE("/oncall/schedules/{id}/overrides/{overrideId}", { params: { path: { id: scheduleId, overrideId } } });
      throwOnError(error, response);
    },
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["oncall-schedules"] });
      void qc.invalidateQueries({ queryKey: ["oncall-current"] });
    },
  });
}

export function useEscalationPolicies(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["escalation-policies", projectId],
    queryFn: async () => (await request(api.GET("/escalation-policies"))).policies,
    enabled: enabled && !!projectId,
  });
}

export function useCreateEscalationPolicy() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: EscalationPolicyInput) => request(api.POST("/escalation-policies", { body })),
    onSuccess: () => qc.invalidateQueries({ queryKey: ["escalation-policies"] }),
  });
}

export function useDeleteEscalationPolicy() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: async (id: string) => {
      const { error, response } = await api.DELETE("/escalation-policies/{id}", { params: { path: { id } } });
      throwOnError(error, response);
    },
    onSuccess: () => qc.invalidateQueries({ queryKey: ["escalation-policies"] }),
  });
}

export function useIncidentSightline(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["incident-sightline", projectId, id ?? ""],
    queryFn: () => request(api.GET("/incidents/{id}/sightline", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!id && !!projectId,
    retry: false,
  });
}

export function useAcknowledgeIncident() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/incidents/{id}/acknowledge", { params: { path: { id } } })),
    onSuccess: (_data, id) => {
      void qc.invalidateQueries({ queryKey: keys.incident(id) });
      void qc.invalidateQueries({ queryKey: keys.incidents });
      void qc.invalidateQueries({ queryKey: ["incident-sightline"] });
    },
  });
}

export function useResolveIncident() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ id, note }: { id: string; note?: string }) =>
      request(api.POST("/incidents/{id}/resolve", { params: { path: { id } }, body: { note } })),
    onSuccess: (_data, { id }) => {
      void qc.invalidateQueries({ queryKey: keys.incident(id) });
      void qc.invalidateQueries({ queryKey: keys.incidents });
      void qc.invalidateQueries({ queryKey: ["incident-sightline"] });
    },
  });
}

// ---------- v2.2 Analytics and replay hooks ----------

export type AnalyticsOverview = Schema<"AnalyticsOverview">;
export type AnalyticsTrends = Schema<"AnalyticsTrends">;
export type AnalyticsFunnelStep = Schema<"AnalyticsFunnelStep">;
export type AnalyticsFunnels = Schema<"AnalyticsFunnels">;
export type AnalyticsCohort = Schema<"AnalyticsCohort">;
export type AnalyticsRetention = Schema<"AnalyticsRetention">;
export type AnalyticsPerson = Schema<"AnalyticsPerson">;
export type AnalyticsPersonList = Schema<"AnalyticsPersonList">;
export type AnalyticsPersonEvent = Schema<"AnalyticsPersonEvent">;
export type AnalyticsPersonDetail = Schema<"AnalyticsPersonDetail">;
export type AnalyticsDeleteResult = Schema<"AnalyticsDeleteResult">;
export type ReplaySessionSummary = Schema<"ReplaySessionSummary">;
export type ReplaySessionDetail = Schema<"ReplaySessionDetail">;

export function useAnalyticsOverview(range: string, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.analyticsOverview(range), projectId],
    queryFn: () => request(api.GET("/analytics/overview", { params: { query: { range } } })),
    enabled: enabled && !!projectId,
    retry: false,
    refetchInterval: 30_000,
  });
}

export function useAnalyticsTrends(event: string, range: string, breakdown = "", enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.analyticsTrends(event, range, breakdown), projectId],
    queryFn: () =>
      request(
        api.GET("/analytics/trends", {
          params: { query: { event, range, ...(breakdown ? { breakdown } : {}) } },
        }),
      ),
    enabled: enabled && !!projectId && !!event.trim(),
    retry: false,
    refetchInterval: 30_000,
  });
}

export function useAnalyticsFunnels(steps: string, range: string, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.analyticsFunnels(steps, range), projectId],
    queryFn: () => request(api.GET("/analytics/funnels", { params: { query: { steps, range } } })),
    enabled: enabled && !!projectId && !!steps.trim(),
    retry: false,
  });
}

export function useAnalyticsRetention(startEvent: string, returnEvent: string, range: string, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.analyticsRetention(startEvent, returnEvent, range), projectId],
    queryFn: () =>
      request(
        api.GET("/analytics/retention", {
          params: { query: { startEvent, returnEvent, range } },
        }),
      ),
    enabled: enabled && !!projectId && !!startEvent.trim() && !!returnEvent.trim(),
    retry: false,
  });
}

export function useAnalyticsPersons(search: string, enabled = true) {
  const projectId = useActiveProjectId();
  const limit = 100;
  return useQuery({
    queryKey: [...keys.analyticsPersons(search, limit), projectId],
    queryFn: async () => {
      const data = await request(
        api.GET("/analytics/persons", {
          params: { query: { ...(search.trim() ? { search: search.trim() } : {}), limit } },
        }),
      );
      return data.persons as AnalyticsPerson[];
    },
    enabled: enabled && !!projectId,
    retry: false,
    refetchInterval: 30_000,
  });
}

export function useAnalyticsPerson(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.analyticsPerson(id ?? ""), projectId],
    queryFn: () => request(api.GET("/analytics/persons/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!projectId && !!id,
    retry: false,
  });
}

export function useDeleteAnalyticsPerson() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: ({ distinctId }: { distinctId: string }) =>
      request(api.POST("/analytics/delete", { body: { distinctId } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: keys.analytics });
      void qc.invalidateQueries({ queryKey: keys.sessions });
    },
  });
}

export function useSessions(params: { range?: string; errorsOnly?: boolean; limit?: number } = {}, enabled = true) {
  const projectId = useActiveProjectId();
  const range = params.range ?? "24h";
  const errorsOnly = params.errorsOnly ?? false;
  const limit = params.limit ?? 50;
  return useQuery({
    queryKey: [...keys.sessionsList(range, errorsOnly, limit), projectId],
    queryFn: async () => {
      const data = await request(
        api.GET("/sessions", {
          params: { query: { range, errorsOnly, limit } },
        }),
      );
      return data.sessions as ReplaySessionSummary[];
    },
    enabled: enabled && !!projectId,
    retry: false,
    refetchInterval: 30_000,
  });
}

export function useSessionReplay(id: string | undefined, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.sessionReplay(id ?? ""), projectId],
    queryFn: () => request(api.GET("/sessions/{id}", { params: { path: { id: id ?? "" } } })),
    enabled: enabled && !!projectId && !!id,
    retry: false,
  });
}

/** Admin audit log for the active project. Only owners and admins pass the server gate. */
export function useAdminAudit(params: { kind?: string; limit?: number } = {}, enabled = true) {
  const projectId = useActiveProjectId();
  const kind = params.kind ?? "";
  const limit = params.limit ?? 100;
  return useQuery({
    queryKey: ["admin-audit", projectId, kind, limit],
    queryFn: async () =>
      (
        await request(
          api.GET("/admin/audit", {
            params: { query: { ...(kind ? { kind } : {}), limit } },
          }),
        )
      ).entries,
    enabled: enabled && !!projectId,
    refetchInterval: 30_000,
    retry: false,
  });
}

export type DeletionRequest = Schema<"DeletionRequest">;

export function usePrivacyDeletions(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["privacy-deletions", projectId],
    queryFn: async () => (await request(api.GET("/privacy/deletions"))).requests,
    enabled: enabled && !!projectId,
    retry: false,
  });
}

export function useCreatePrivacyDeletion() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: (distinctId: string) => request(api.POST("/privacy/deletions", { body: { distinctId } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["privacy-deletions", projectId] });
      qc.invalidateQueries({ queryKey: ["admin-audit"] });
    },
  });
}

export function useRetryPrivacyDeletion() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/privacy/deletions/{id}/retry", { params: { path: { id } } })),
    onSuccess: () => {
      qc.invalidateQueries({ queryKey: ["privacy-deletions", projectId] });
      qc.invalidateQueries({ queryKey: ["admin-audit"] });
    },
  });
}
export type HealthSummary = Schema<"HealthSummary">;
export type HealthItem = Schema<"HealthItem">;
export type UserPreferences = Schema<"PreferencesResponse">;
export type PreferencesInput = Schema<"PreferencesInput">;
export type SetupCoverInput = Schema<"CoverRequest">;
export type SetupCoverResponse = Schema<"CoverResponse">;
export type ChannelTestResult = Schema<"ChannelTestResult">;

/** One server-side truth about project health (needs, soon, stale, unwatched, calm). */
export function useHealth(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.health, projectId],
    queryFn: () => request(api.GET("/health")),
    enabled: enabled && !!projectId,
    refetchInterval: enabled ? 15_000 : false,
  });
}

export function useUpdatePreferences() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: (body: PreferencesInput) => request(api.PUT("/me/preferences", { body })),
    onSuccess: (data) => {
      qc.setQueryData([...keys.preferences, projectId], data);
    },
  });
}

/** Install the usual cover in one idempotent press: site checks, host alert
 *  rules, a down notification rule and ready boards. */
export function useSetupCover() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Partial<SetupCoverInput> = {}) => request(api.POST("/setup/cover", { body: body as SetupCoverInput })),
    onSuccess: () => {
      void Promise.all([
        qc.invalidateQueries({ queryKey: keys.monitors }),
        qc.invalidateQueries({ queryKey: keys.domains }),
        qc.invalidateQueries({ queryKey: keys.hosts }),
        qc.invalidateQueries({ queryKey: keys.health }),
        qc.invalidateQueries({ queryKey: keys.metricAlertRules }),
        qc.invalidateQueries({ queryKey: keys.notificationRules }),
        qc.invalidateQueries({ queryKey: keys.dashboards }),
      ]);
    },
  });
}

/** Send a test and wait for the provider to confirm delivery. */
export function useTestChannelConfirmed() {
  return useMutation({
    mutationFn: (id: string) => request(api.POST("/notification-channels/{id}/test", { params: { path: { id } }, body: { confirm: true } })) as Promise<ChannelTestResult>,
  });
}

/** Subscribe to /change-events/stream (SSE) for the active project and refresh
 *  the change, entity and health queries when something changes. Falls back to
 *  the existing queries when EventSource is absent. */
export function useChangeEventsStream(enabled = true) {
  const projectId = useActiveProjectId();
  const qc = useQueryClient();
  useEffect(() => {
    if (!enabled || !projectId || typeof EventSource === "undefined") return;
    const base = import.meta.env.VITE_API_URL ?? "/api/v1";
    const source = new EventSource(`${base}/change-events/stream?project=${encodeURIComponent(projectId)}`, { withCredentials: true });
    const onChange = () => {
      void qc.invalidateQueries({ queryKey: keys.changeEvents });
      void qc.invalidateQueries({ queryKey: keys.entities });
      void qc.invalidateQueries({ queryKey: keys.health });
    };
    source.addEventListener("change", onChange);
    return () => {
      source.removeEventListener("change", onChange);
      source.close();
    };
  }, [enabled, projectId, qc]);
}

export function useCloudflareConnection() {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["cloudflare-connection", projectId],
    queryFn: () => request(api.GET("/cloudflare/connection")),
    enabled: !!projectId,
    staleTime: 15_000,
  });
}

export function useSaveCloudflareConnection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (body: Schema<"CloudflareConnectionInput">) => request(api.PUT("/cloudflare/connection", { body })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["cloudflare-connection"] });
      void qc.invalidateQueries({ queryKey: ["cloudflare-zones"] });
    },
  });
}

export function useDeleteCloudflareConnection() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: () => request(api.DELETE("/cloudflare/connection")),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["cloudflare-connection"] });
      void qc.invalidateQueries({ queryKey: ["cloudflare-zones"] });
    },
  });
}

export function useCloudflareZones(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["cloudflare-zones", projectId],
    queryFn: async () => (await request(api.GET("/cloudflare/zones"))).zones,
    enabled: enabled && !!projectId,
    retry: false,
    staleTime: 30_000,
  });
}

export function useImportCloudflareZones() {
  const qc = useQueryClient();
  return useMutation({
    mutationFn: (zoneIds: string[]) => request(api.POST("/cloudflare/import", { body: { zoneIds } })),
    onSuccess: () => {
      void qc.invalidateQueries({ queryKey: ["cloudflare-zones"] });
      void qc.invalidateQueries({ queryKey: keys.domains });
      void qc.invalidateQueries({ queryKey: ["health", "project"] });
    },
  });
}

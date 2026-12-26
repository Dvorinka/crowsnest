import { useMutation, useQuery, useQueryClient } from "@tanstack/react-query";

import { api, type Schema } from "@/api/client";
import type { HostSource } from "./shared";
import { keys, request } from "./shared";
export { keys } from "./shared";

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
  return useQuery({ queryKey: keys.me, queryFn: () => request(api.GET("/me")), enabled, staleTime: 30_000 });
}

/** Active project ID resolved by the server for this session. Partitions project-scoped query caches. */
export function useActiveProjectId() {
  return useMe().data?.projectId ?? "";
}

/** Active workspace ID resolved by the server for this session. Partitions workspace-scoped query caches. */
export function useActiveWorkspaceId() {
  return useMe().data?.workspaceId ?? "";
}

export function useDomains(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.domains, projectId],
    queryFn: async () => (await request(api.GET("/domains"))).domains,
    enabled: enabled && !!projectId,
    refetchInterval: 30_000,
  });
}

export function useMonitors(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.monitors, projectId],
    queryFn: async () => (await request(api.GET("/monitors"))).monitors,
    enabled: enabled && !!projectId,
    refetchInterval: 15_000,
  });
}

export function useIncidents(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.incidents, projectId],
    queryFn: async () => (await request(api.GET("/incidents"))).incidents,
    enabled: enabled && !!projectId,
    refetchInterval: 15_000,
  });
}

export function useSettings(enabled = true) {
  return useQuery({ queryKey: keys.settings, queryFn: () => request(api.GET("/settings")), enabled });
}

export function useWorkspaces() {
  return useQuery({
    queryKey: keys.workspaces,
    queryFn: async () => (await request(api.GET("/workspaces"))).workspaces,
    staleTime: 30_000,
  });
}

export function useProjectModules() {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: keys.projectModules(projectId),
    queryFn: async () => (await request(api.GET("/project-modules"))).modules,
    enabled: !!projectId,
    staleTime: 30_000,
  });
}

export function useUpdateProjectModule() {
  const qc = useQueryClient();
  const projectId = useActiveProjectId();
  return useMutation({
    mutationFn: ({ module, enabled, retentionDays, settings }: { module: Schema<"ProjectModule">["module"]; enabled?: boolean; retentionDays?: number; settings?: Record<string, unknown> }) =>
      request(api.PATCH("/project-modules/{module}", { params: { path: { module } }, body: { enabled, retentionDays, settings } })),
    onSuccess: () => qc.invalidateQueries({ queryKey: keys.projectModules(projectId) }),
  });
}

export function useEntities(kind?: string, enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.entities, projectId, kind ?? ""],
    queryFn: async () => (await request(api.GET("/entities", { params: { query: kind ? { kind } : undefined } }))).entities,
    enabled: enabled && !!projectId,
  });
}

/*─────────────────────────────────────────────────────────────────────────────
  Hosts
─────────────────────────────────────────────────────────────────────────────*/

export function useHosts(enabled = true, source: HostSource | "" = "") {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: [...keys.hosts, projectId, source],
    queryFn: async () => (await request(api.GET("/hosts", { params: { query: source ? { source } : {} } }))).hosts,
    enabled: enabled && !!projectId,
    refetchInterval: 15_000,
  });
}

export function useTelemetryStatus() {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["telemetry-status", projectId],
    queryFn: () => request(api.GET("/telemetry/status")),
    enabled: !!projectId,
    staleTime: 15_000,
    refetchInterval: 30_000,
  });
}

export function useOnCallCurrent(enabled = true) {
  const projectId = useActiveProjectId();
  return useQuery({
    queryKey: ["oncall-current", projectId],
    queryFn: () => request(api.GET("/oncall/current")),
    enabled: enabled && !!projectId,
    staleTime: 30_000,
    refetchInterval: 60_000,
  });
}


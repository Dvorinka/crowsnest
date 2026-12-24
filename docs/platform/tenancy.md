# Workspaces, projects and modules

See [the vision](../vision.md#how-it-is-organised) for product intent and
[the v1.1 roadmap](../../ROADMAP.md#workspaces-projects-and-modules) for
acceptance. This page separates the migration foundation and code present
in the checkout from the remaining isolation work.

## Model

```
workspace (id, name, slug)
  workspace_member (workspace_id, user_id, role: owner | admin | member | viewer)
  project (id, workspace_id, name, slug, ingest_key_hash, created_at)
    project_module (project_id, module, enabled, settings jsonb, retention_days)
    project_member_override (project_id, user_id, role)   -- optional narrowing or widening
    environment (project_id, name)                          -- production, staging, ...
```

- `module` is one of `uptime`, `domains`, `status_pages`, `hosts`,
  `metrics`, `logs`, `traces`, `issues`, `sessions`, `analytics`, `inbox`.
  Incidents, alerts and on-call are always available when any detecting
  module is on.
- Every existing project-scoped table (`domains`, `monitors`, `incidents`,
  `status_pages`, `maintenance_windows`, ...) gains `project_id NOT NULL`.
  Workspace-scoped tables (`notification_channels`, on-call rotas, API keys)
  gain `workspace_id NOT NULL`.
- ClickHouse tables lead their sort key with `ProjectId`.

## Migration from v1.0

The foundation migration performs the following operations.

1. Create the default workspace from `settings.org_name` and the default
   project "Production site" (or the org name).
2. Backfill `project_id` / `workspace_id` on every row; then set `NOT NULL`
   and add foreign keys and indexes `(project_id, ...)`.
3. Copy users into `workspace_member` with their current role.
4. Enable modules that have data: `domains` if any domain, `uptime` if any
   monitor, `status_pages` if any page.

Rollback: drop the new columns and tables; v1.0 data is untouched in place.

### Default migration implemented

`migrations/20261220190000_default_tenancy.sql` is the append-only v1.0 to
v1.1 foundation migration. It creates `workspace`, `workspace_member`,
`project`, and `project_module`; the optional project member overrides and
environments remain for the later tenancy work.

- The default IDs are `ws_default` and `proj_default`. The workspace name and
  slug come from `settings.org_name` (with a safe fallback), and the project is
  named `Production site` with slug `production-site`.
- Project-scoped tables receive `project_id`: `domains`, `domain_snapshots`,
  `domain_changes`, `monitors`, `check_results`, `check_rollups`, `incidents`,
  `incident_events`, `maintenance_windows`, `status_pages`, `subdomains`,
  `screenshots`, `monitor_tags`, `monitor_groups`, `monitor_tag_links`,
  `monitor_group_links`, `monitor_notification_links`,
  `maintenance_window_monitor_links`, `maintenance_window_status_page_links`,
  `check_result_imports`, and `app_events`.
- Workspace-scoped operational tables receive `workspace_id`: `api_keys`,
  `notification_channels`, `notification_rules`, `notifications`, `probes`,
  `jobs`, `events`, and `mcp_write_receipts`.
- `users`, `sessions`, `settings`, and `notification_routing_imports` remain
  global/user-scoped. Existing users are copied into `workspace_member` with
  their current roles.
- `project_module` seeds all documented modules. `domains`, `uptime`, and
  `status_pages` are enabled when their corresponding tables contain rows;
  the other modules are disabled. Module settings start as `{}` and retention
  inherits `settings.retention_days`.
- Each scope column is backfilled, given the default ID for old INSERT
  statements, then made `NOT NULL` with a foreign key and a leading-scope
  index. The defaults preserve existing store/API insert behavior until the
  middleware/store tenancy migration lands; they do not implement project
  selection or isolation by themselves.
- Rollback drops the added scope columns (and their dependent constraints and
  indexes), then drops `project_module`, `workspace_member`, `project`, and
  `workspace`. Original v1.0 rows remain in place. The migration test applies
  the previous schema, seeds every scoped table, verifies the migration,
  rolls it back, reapplies it, and checks legacy inserts on disposable
  PostgreSQL.

`migrations/20261220200000_tenancy_resolution.sql` is the follow-up resolution
migration. It adds `users.last_project_id` and nullable `api_keys.project_id`,
backfills existing users and keys to `proj_default`, and adds the corresponding
foreign keys and indexes. A NULL key project is the explicit workspace-wide
representation; existing keys remain project-specific so ingest never has to
guess. The migration round-trip test rolls back and reapplies both tenancy
migrations and checks these columns as well as the foundation tables.

## API

- Paths stay flat; the project comes from the `X-Crowsnest-Project` header
  or `?project=` and defaults to the user's last project. The header takes
  precedence when both are present. Ingest must derive it from the ingest key,
  never from a header.
- The middleware implements header/query selection and last-project defaulting
  for authenticated v1 routes. A project-specific API key cannot select another
  project; a workspace-wide key can select only projects in its workspace.
  Public status/badge routes derive scope from the resource, and push, calendar,
  and metrics token routes derive it from the token or authenticated key.
- API key creation accepts `projectId`: omitted preserves the selected-project
  default, while `null` or an empty string creates a workspace-wide key. Key
  responses include `projectId` (`null` means workspace-wide). The OpenAPI
  document and generated TypeScript client describe the selector and key scope.
- Under `/api/v1`, the router exposes `GET /workspaces`,
  `GET /workspaces/{workspaceId}`, `GET/POST /workspaces/{workspaceId}/projects`
  and `GET/PATCH/DELETE /projects/{id}`. Project CRUD checks workspace
  membership. Unauthorized cross-workspace project lookups return 404.
- Module settings live at `GET /project-modules` and
  `PATCH /project-modules/{module}` for the selected project. List responses
  include enabled and disabled rows. PATCH validates settings and retention
  and requires project write permission.
- The router applies `requireModule` to domain data/export, uptime
  import/checks/incidents/calendar/maintenance/probe routes, configured
  status pages and the nine `/hosts` management routes. An off or missing row
  on those paths returns `403 module_disabled`. See
  [router.go](../../internal/api/router.go) for the exact gate. Complete the
  equivalent ingest, worker and public-path policy as their own slices.
- Default migration seeds existing Core modules when related data exists.
  In the integrated code, `CreateOwner` and `CreateProject` also
  enable Core modules (`uptime`, `domains`, `status_pages`) by default and
  inherit `settings.retention_days`. OpenAPI does not document
  `403 module_disabled` yet; that is slice
  [A2b](../completion-plan.md#a2-close-core-and-v11-against-real-data).
- Under `/api/v1`, `GET /status-pages` lists the selected project's pages
  and `GET /me` returns resolved `workspaceId`,
  `workspaceName`, `projectId`, `projectName`, and `workspaceRole`.
  `GET /workspaces` returns `currentWorkspaceId` and `currentProjectId`, and
  `GET /workspaces/{workspaceId}` returns `404` for non-members.
- `PATCH /project-modules/{module}` preserves existing `retention_days` when
  omitted. `internal/store/extra.go` keeps explicit-bound `PruneCheckResults`
  for direct callers/importers and adds `PruneCheckResultsByModule` for the
  worker `retentionSweep`.

## Authorization and store boundary

A request resolves `(user, workspace, project)` once in middleware and attaches
both IDs to the request context. API handlers use `store.RequireProject()`;
project-scoped store methods resolve that context through `projectFor` and fail
closed when it is missing. `store.New` retains the legacy default only for
workers, importers, and tests, while `ForProject` and `ForWorkspace` explicitly
pin internal callers. This is a context-pinned implementation of the project-ID
boundary, rather than a literal project parameter on every method; a future
mechanical refactor can make that parameter explicit without changing the
authorization rule.

Domain and monitor core tables, their child rows, status/maintenance links,
notification links, metrics, and MCP safe writes now use the resolved scope.
Parent checks prevent writes to another project's domain, monitor, incident, or
status page. Tests require a member of workspace A to receive `404` (not `403`)
for workspace B project routes and verify that reads and mutations leave B's
rows unchanged.

## Remaining inventory

| Owner | Current boundary | Remaining work |
|---|---|---|
| [Monitor tags/groups](../../internal/store/monitor_tags.go) | Parent project checks and scoped conflict guards are integrated. | Preserve them in importer and mutation changes; use the store tenancy tests. |
| [Probes](../../internal/store/probes.go) and [dispatch](../../internal/api/probes.go) | Candidate accepts workspace-bound `probes:write` API keys. The legacy shared token maps deliberately to the default workspace. | Verify branch enrollment, assignment, reconnect and legacy compatibility before making any change to regional quorum. |
| [Custom events](telemetry.md) | Integrated project-scoped writes, query, dedupe, keys, saved measures and webhooks; workspace-wide ingest keys are rejected. | Verify candidate retention behavior across projects and keep the Postgres contract when adding later stores. |
| [Kuma routing marker](../../internal/store/monitor_notifications.go) | Candidate migrates the marker to `(project_id, source)` and reads it through the scoped store. | Verify populated migration and delivery against an imported and an untouched project. |
| [Retention](../../internal/store/extra.go) | `PruneCheckResultsByModule` is wired on `main`; the candidate adds `PruneEventsByModule` with an enabled Analytics-row override and a fallback. | Prove actual worker behavior, fallback and deletion limits with two projects; inspect workspace/job cleanup separately. |
| [Hosts](../../internal/api/hosts.go) | Management routes resolve `projectOf(c)`, require `hosts` module access, enforce viewer/admin roles and return `404` for foreign host IDs, including `hostId` filters and deletes. Agent sockets authenticate per-host tokens, derive project/workspace/host from the token row, ignore `hello.name`, re-check token hash and module on each write, and revoke open sessions on rotate/delete. Heartbeats update liveness only and are acknowledged; metrics store host facts; the scheduler marks silent hosts `down` after three intervals with a 60-second floor. Enrollment returns one working `CROWSNEST_SERVER=... CROWSNEST_AGENT_TOKEN=... crowsnest agent` command from the public URL; the heatmap contains only reported points and the default-alert action returns `501 not_implemented`. The unusable Beszel route is unregistered. | A4 adds TSDB history, real default rules, host detail and the Beszel adapter. |
| [Jobs](../../internal/jobs/) and [MCP/audit](../../internal/store/mcp_writes.go) | Jobs and receipts have workspace columns. Project jobs also carry scope in the worker path. | Confirm each job kind and public/CLI caller carries the right scope. Decide whether project attribution belongs on workspace-only receipt/audit rows. |

`users`, `sessions` and global `settings` remain global/user-scoped by design.
Compatibility defaults support legacy inserts. API paths must use the
authorized scope explicitly.

## Web

[AppShell](../../web/src/components/app-shell.tsx) queries the user's workspaces
and projects. The selection flows through `X-Crowsnest-Project`, and the
signed-in middleware persists explicit project selections on the user.
[Home](../../web/src/pages/overview.tsx) fetches monitors, domains and uptime
incidents per project.

[Modules](../../web/src/lib/modules.ts) reads and writes through the API.
`useModules()` keeps navigation visible while loading and hides disabled rows
once loaded; `useModuleEnabled()` strictly
gates API queries (returning `false` while loading/on error) and `Frame` holds
module-gated routes behind a loading state. Project-scoped query keys include
`activeProjectId`, and switching refetches `me` before invalidating module and
Home vitals queries. `Events` stays visible and disabled in Settings (`Always
on`). Rerun the real two-project browser test on the candidate, including
delayed responses during a switch and loading/error/disabled distinctions.

## Verification

- [Seeded migration round trip](../../internal/testdb/tenancy_test.go) checks the
  migration and resolution columns, backfills, constraints and legacy inserts.
- [API isolation tests](../../internal/api/tenancy_isolation_test.go) cover two
  workspaces, membership, project role, project-bound and workspace-wide keys,
  public status/badge visibility, push, calendar/metrics tokens and CRUD.
- [Module](../../internal/api/project_modules_test.go) and
  [management](../../internal/api/workspaces_projects_test.go) tests exercise
  the new API. Add route-level enabled/disabled cases and prove per-project
  worker and ingest behavior as each path is scoped.
- [The development guide](../development.md#required-evidence) gives exact
  commands. Use representative rows from two projects and assert changes to
  one leave the other unchanged.

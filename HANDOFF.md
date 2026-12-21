# Crowsnest handoff

Owner: Crowsnest lead lane  
Updated: 2026-12-21  
Canonical artifact: this file

## Goal and scope

Continue the [roadmap](ROADMAP.md#execution-order) as verified vertical slices.
Use the [project map](docs/project-map.md) to trace entry points and tests and
[development](docs/development.md) to recover dependencies and run gates.
The documentation pass covered the whole repo. Existing application changes
belong to earlier work and are still in the shared checkout.

Preserve prior dirty files. The current implementation lane excludes
custom-events code and the `app_events` migration. Keep the event tenancy
and spool transition in the backlog until its owner explicitly includes it.
Shared tenancy/router code may change only where the active slice needs it.
Use the applicable authorization for commits, PRs, pushes, merges or deploys.

## Checkout and environment

- The shared project root is the checkout at local `main`, HEAD `3c07482`.
  Last inspected `origin/main` is `8c32500`, 27 commits behind local `main`.
  Check the actual branch, diff and untracked files on resume. This is a
  dirty checkout with no PR associated with this pass.
- `3c07482` contains OpenAPI, generated TypeScript and the two tenancy SQL
  files (`20261220190000`, `20261220200000`). It does not contain the routing,
  management handlers, tests, web work or eleven earlier untracked migrations
  (`20261219200000` through `20261220180000`). A worktree from that commit
  needs the complete feature dependency patch to reproduce the current gates.
- Local Docker Postgres is healthy at loopback port 5433. A read-only
  query of the Compose dev database returned `20261219010000` as its
  latest applied goose version. Tests use disposable databases and run the
  full chain. No dev or production migrations or deployments were performed
  during this pass.
- Web dependencies are present. Node v26.15.1 and Go 1.27.5 ran this pass.
  The default pnpm shim is 12.24.0, while the manifest pins 12.26.0.
  `corepack pnpm@12.26.0` is available for frozen installs.
- Other lanes: none tracked by this handoff. Confirm ownership before
  taking local changes into a fresh lane.

## Implemented in the checkout

| Slice | What is present | What remains to close |
|---|---|---|
| Core carry-over | OIDC, notification escalation, EN/CS UI, supported Kuma SQLite and Beszel domain/website import, MCP safe writes and public Pennant assets | Integrate the complete files with evidence. Provider work, accessibility verification and unsupported import mappings remain open. |
| Kuma and Beszel interop | Read-only SQLite input, source-ID adoption/repeat, supported tags/groups, channel links, pages, maintenance and final UP/DOWN history. Beszel PocketBase imports supported domains, typed snapshots and website monitors. | Keep `network_monitors` and host/system collections with v1.3, where they can be mapped to agent/system semantics. MariaDB is separate. Use the [migration guide](docs/platform/migration.md). |
| Tenancy | Default data migration, scoped domain/monitor/resource paths, workspace/project API, project and explicitly workspace-wide operator keys, project module list/PATCH, selected Core API guards, and two-workspace tests | Remaining parent and worker scope checks, and integration. Seed test rows in each fixture's intended project. Module enablement/navigation closed: rail and direct routes follow `useModules()`/`moduleForPath`, disabled direct routes render `ModuleBlocked`, project switch refetches `projectModules`, optimistic toggle rolls back with a toast. Selection drift closed: `resolveTenancy` resolves but no longer persists a project, and only `GET /workspaces` with a project header/query persists the deliberate choice, so fan-out reads leave the selection intact. See [remaining inventory](docs/platform/tenancy.md#remaining-inventory). |
| Shell, brand and Home | Pennant components and shared shell, browser status logic, public status page/badge/email styling, captured README images, API-backed switcher/modules and a first workspace grid | Module gating verified in browser: Production (uptime/domains/status_pages) and Staging (uptime/hosts/metrics/dashboards) rails differ; direct route to a disabled module (`/hosts` in Production) shows `ModuleBlocked`; optimistic toggle rolls back on failure. Home card fallback link resolves via switch+navigate to `/monitors`; disabled/error states no longer claim healthy data (a per-project vitals fan-out failure shows an explicit error instead of empty "No checks"); project switch now invalidates all queries so the active view refetches under the new selection, and a rejected switch shows a toast while keeping the selection. Physical screen-reader coverage is still open. |
| Custom events | Postgres capture, schema/measure APIs and dashboard, dedupe and retention tests | Known legacy project/store path. The eventual migration needs project-bound keys, project reads/writes/retention, module gating, spool and SDK contract tests. See [events scope](docs/platform/telemetry.md). |

## Next executable action

1. **Establish the exact integration candidate.** Run `git status --short --branch`,
   `git show --stat 3c07482` and `git ls-files --others --exclude-standard migrations`.
   Confirm applicable authorization before publishing. Verify the complete
   dependency set on scratch Postgres. Continue local ready work while
   publication is unavailable.
2. **Continue scope transitions.** The deliberate selection path is closed:
   `resolveTenancy` resolves but no longer persists a project, and only
   [the switcher](web/src/components/app-shell.tsx) via `GET /workspaces`
   persists the choice, so fan-out reads leave the selection intact
   (`TestProjectSelectionAndAPIKeyScope` covers switch, fan-out-read-no-drift
   and default-follows-selection, including under `-race`). In
   [Home](web/src/pages/overview.tsx) and the switcher, verified: reload/query-cache reuse after switch (the switcher invalidates all queries so the active view refetches under the new selection), rejected switches (toast, keeps the selection), stale requests, the Home card fallback link (switch+navigate to `/monitors`), and disabled/error states (a per-project vitals fan-out failure shows an explicit error instead of empty "No checks").
3. **Resume the roadmap** after each gate. Start independent Core carry-over
   or v1.1 foundation work when its dependencies are satisfied. Write the
   new next action here before context exhaustion. The
   [continuation rules](AGENTS.md#continue-and-hand-off) cover T3 handoff.

## Verification

Measured in this checkout on 2026-12-21:

- `just check` passed formatting, vet, build and the complete Go race suite
  on real Postgres, including migration round trips. The API package took
  about 314 seconds. Preserve the prerequisite untracked SQL when reproducing.
- `just web-check` passed generated-client parity, 80-file Pennant design
  check, TypeScript, seven browser-status tests and the production build.
  Vite reported the existing large-chunk warning.
- Selection-drift fix verified: `TestProjectSelectionAndAPIKeyScope` passes
  (switch via `/workspaces?project=` persists, a `/domains?project=` fan-out
  read returns the requested project but leaves `last_project_id` intact, and
  the default follows the deliberate selection) under `-race`; the full
  `go test ./...` suite passes (api 253s, store 113s, testdb 57s). The mock
  now selects only on the explicit switch and returns the requested project on
  reads, confirmed by an in-browser invariant (fan-out read does not move the
  selection). `check:generated` is green; an OpenAPI description was reverted
  rather than committed so the generated client stays in sync without an
  unauthorized commit.
- A scratch manifest/lockfile check passed with the pinned pnpm
  (`corepack pnpm@12.26.0 install --frozen-lockfile --lockfile-only --offline --ignore-scripts`).
  The initial unpinned invocation reported the local version mismatch.
- Repository Markdown links and headings passed the local link check.
  `docsync check` still reports proposed paths and references to external
  sources or Docker build variables as missing local paths or env entries.
- Read-only local migration version query:
  `docker compose exec -T db psql -U crowsnest -d crowsnest -Atc 'SELECT version_id FROM goose_db_version WHERE is_applied ORDER BY version_id DESC LIMIT 1'`.

Carry-over acceptance still needs an exact commit/clean integration candidate.
This docs pass did not rerun browser or assistive technology coverage, build a
release bundle, exercise the tagged backup gate, or run Helm. The standard
commands are in [development verification](docs/development.md#required-evidence).

## Blockers and resume triggers

- Publication: existing local changes and the prerequisite SQL need
  integration with applicable Git authorization. Work and verify locally
  in the meantime.
- Custom events implementation: resume when that lane's scope includes
  the event code and scoped ingestion work.
- Herald adapter: start when a supported provider contract and safe test
  target are available. Web Push and the rest of Core can proceed separately.
- WCAG 2.2 AA: resume the remaining physical assistive-technology checks when
  that environment is available. Keep the release checkbox open.

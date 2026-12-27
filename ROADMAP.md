# crowsnest roadmap

[Vision](docs/vision.md) defines the product. [Project map](docs/project-map.md)
shows the code and tests. [Development](docs/development.md) gives the quality
gates. Use the [execution guide](docs/completion-plan.md) for implementation
slices and [handoff](HANDOFF.md) for the exact checkout, evidence and next action.

## How to read this

- A checked box records an integrated capability with applicable acceptance
  evidence on `main`. An unchecked box may have code in `main` or on a branch;
  it still has missing behavior, integration or evidence. A merged phase,
  an artifact labeled with a version, and a published release are different
  states. Verify the exact candidate revision.
- Branch-verified boxes were audited on `feat/roadmap-v1.5-onward` on
  2026-12-25 against code and tests; they close on merge to `main`. Boxes
  that need a live external service, a cluster, a real deployment or manual
  review stay open.
- Part 1 is Core (v0.1 to v1.0). Part 2 is Platform (v1.1 to v3.0). Carry-over
  exits apply before calling v1.1 complete. Independent v1.1 groundwork can
  continue while a Core item waits on a provider, hardware or integration.
- Every open box ends with a slice ID, such as `(A2d)` or `(v1.4-3)`. A1 to
  A4 are in the [execution guide](docs/completion-plan.md), later ones in
  [phases.md](docs/phases.md). Each slice gives steps, defaults and proof.
- A phase closes when all required items and real-install exit criteria
  pass. Optional v2.3 can be skipped. Product screens use plain names.

## Next: daily use

This is the active queue from the 2026-12-27 examination. It comes before the
remaining phase work below, because it fixes what the owner meets every day.
Evidence, screens and acceptance checks are in the
[daily-use plan](docs/daily-use-plan.md). Take D1, D4, D9 and D11 first.

- [ ] Stop recording empty work: no job rows for idle ticks, short retention, index ([D1](docs/daily-use-plan.md#d1-stop-recording-empty-work))
- [ ] One store interface with PostgreSQL as the default for logs, traces, sessions and analytics; ClickHouse optional ([D2](docs/daily-use-plan.md#d2-one-store-interface-postgresql-first))
- [ ] Set up checks, alert rules and a confirmed channel in one press ([D3](docs/daily-use-plan.md#d3-set-up-the-usual-cover-in-one-press))
- [ ] One truth about health for every page, the CLI and MCP ([D4](docs/daily-use-plan.md#d4-one-truth-about-health))
- [ ] Hosts: common series for every source, pressure view, readable heatmap, no empty facts ([D5](docs/daily-use-plan.md#d5-hosts))
- [ ] Metrics: named questions, units, top series, alert from a chart ([D6](docs/daily-use-plan.md#d6-metrics))
- [ ] Charts that do not redraw everything; server returns points per pixel ([D7](docs/daily-use-plan.md#d7-charts-that-do-not-redraw-everything))
- [ ] Shell and lists: one boot request, events instead of polling, no per-row queries ([D8](docs/daily-use-plan.md#d8-shell-and-lists))
- [ ] Every control that is shown works ([D9](docs/daily-use-plan.md#d9-every-setting-that-is-shown-must-work))
- [ ] Connections in one press: agent, Proxmox without restart, Cloudflare, channels ([D10](docs/daily-use-plan.md#d10-connections-in-one-press))
- [ ] Own controls: no native select, date, checkbox, slider or tooltip ([D11](docs/daily-use-plan.md#d11-own-controls))
- [ ] Customisable Home, menu, thresholds and spacing ([D12](docs/daily-use-plan.md#d12-make-it-yours))
- [ ] Ready boards made from the data that exists ([D13](docs/daily-use-plan.md#d13-boards-that-are-ready))
- [ ] Phone layouts at 360 px ([D14](docs/daily-use-plan.md#d14-phones))
- [ ] Czech and English on every screen ([D15](docs/daily-use-plan.md#d15-two-languages-all-the-way))
- [ ] Timed comparison with Beszel, Uptime Kuma, Grafana and Netdata ([D16](docs/daily-use-plan.md#d16-compare-on-real-work))

## Execution order

Start with the current checkout in [HANDOFF.md](HANDOFF.md). Fix the active
candidate's Hosts boundary first; this does not advance v1.3 past the
earlier release gates. Finish the first ready slice, including tests and
affected docs. An externally blocked item stays open with a concrete
resume trigger; continue with independent work under the current scope.

| Order | Work | Done when | Slices |
|---|---|---|---|
| 1 | Hosts integration blocker | Hosts respects the selected project and module, agents use their own revocable token, sessions stay alive, and the page shows only real data. | [A1a to A1d](docs/completion-plan.md#a1-make-hosts-safe-to-integrate) |
| 2 | Core and v1.1 closeout | Every open v0.x to v1.1 box passes on the embedded build with two projects. | [A2a to A2h](docs/completion-plan.md#a2-close-core-and-v11-against-real-data) |
| 3 | v1.2 closeout | Alerts, discovery, import and recovery are correct, and a real Grafana works. | [A3a to A3e](docs/completion-plan.md#a3-finish-v12-metrics) |
| 4 | v1.3 closeout | Real host history, checks, default rules, Beszel adoption, packages, then Proxmox. | [A4a to A4e](docs/completion-plan.md#a4-finish-v13-hosts) |
| 5 | v1.4, v1.5, v1.6, v2.0, v2.1, v2.2, v2.4, v2.3, v3.0 | Each phase's boxes and exit criteria. | [phases.md](docs/phases.md) |

### Phase handoffs

Use each phase's checklist and exit criteria below as its acceptance
contract. The artifacts in this table should exist before dependent phases
consume them.

| Phase | Consumes | Enables and proves |
|---|---|---|
| v1.1 | Core boot, Postgres, API contract | Scoped Core and shell, entity model, durable ingest and Core-only startup |
| v1.2 | v1.1 ingest, entity IDs and job/notification primitives | Embedded TSDB, PromQL/remote-write compatibility, alerts and a usable explorer |
| v1.3 | v1.2 TSDB/query and v1.1 entities | Agent transport and metrics, host inventory and adoption, optional Proxmox staging |
| v1.4 | v1.1 keys, spool and entities, v1.2 metrics | Sentry-compatible error ingest, grouping, releases and notifications |
| v1.5 | v1.2 metric query and v1.1 charts, scope and annotations | Dashboard definitions, panels, Grafana imports and sharing |
| v1.6 | Core incidents, v1.4 error linking and v1.1 entities | Inbox with Lite context, two intake types and a reply that reaches the customer; Full context follows v2.0/v2.2 |
| v2.0 | v1.1 spool/entities, v1.2 metrics, v1.4 errors | Optional ClickHouse, OTLP and Loki, traces/logs, cross-links, and clean fallback on Core |
| v2.1 | Core incidents/notifications and prior signal stores | Unified alerts, on-call and Sightline, with suppression and live correlation drill |
| v2.2 | v1.1 custom events, v2.0 ClickHouse and v2.1 rules | Product identity, analytics, replay, privacy/deletion and richer Inbox context |
| v2.3 (optional) | v2.2 project capture and identity | Flags/evaluation and experiment compatibility |
| v2.4 | Split roles, store adapters, and v2.0/v2.2 retention | Role failover, backup/restore, audit and data deletion across stores |
| v3.0 | All required phase exits | Tested upgrades, docs, accessibility, localization, capacity and a real 30-day deployment |

## Audit findings and deep-upgrade priorities

Verified findings from full-stack review and local QA on `feat/roadmap-v1.5-onward`
at `63efd69` (base `c5ff842`). Boxes below stay unchecked until verified on
integrated `main`; execute these waves sequentially on the branch with parallel
disjoint lanes.

- **Wave 1 - v2.1 completion, N+1/performance and modularity redo**
  - `ingestPerf.start()` (`internal/api/ingest_perf.go`) starts a permanent
    500 ms goroutine with a stop channel that has no `Stop()` caller, so it
    survives server shutdown and test engines (observed in the timed-out API
    suite stack dump). Add idempotent `Stop()` flush/cancel and wire server
    shutdown and tests.
  - `ListOnCallSchedules` issues 1 + 2N queries (layers and overrides per
    schedule) and `ListEscalationPolicies` issues 1 + N queries
    (`internal/store/oncall.go`). Replace with joined/JSON-aggregated queries
    and regression coverage for multi-schedule/policy ordering.
  - No unified `internal/alerting` engine or `alert_rules`/`alerts` tables
    exist yet; `metric_alert_rules`, `telemetry_query_rules` and `error_rules`
    each evaluate separately. Add the unified rule/state engine covering
    `promql`, `query`, `errors`, `uptime`, `domain` and `product`, a CRUD +
    evaluate API and a non-mutating 24-hour would-have-fired preview, then the
    editor UI.
  - `escalation.check` only handles `notification_rules.escalation_minutes`;
    `escalation_policies`/`escalation_steps` CRUD is stored but never stepped
    at runtime. Add a repeat-until-acknowledged worker with live schedule
    resolution and a distinct single-use `/ack/:token` link per step.
  - `Store.OpenIncident` only de-duplicates the same monitor. Add per-project
    advisory-lock grouping by entity distance (2 hops via `entity_links`) and a
    10-minute window, recording grouped monitor entities in
    `incident_entities`.
  - Sightline has deterministic ordering and ruled-out layers but no 7-day
    rolling baseline z-scores and no shared-clock layered timeline data/chart.
  - Gzip inflate uses direct `gzip.NewReader` calls on hot paths
    (`events`, `loki`, OTLP metrics/traces, Sentry ingest/sourcemaps) with no
    reader pooling, and the only Go benchmark is `BenchmarkWriteAndQuery`.
    Pool readers and add decode, spool append/drain and query-compile
    benchmarks.
  - Monolithic UI pages remain (`dashboards.tsx` 1,411 lines, `issues.tsx`
    1,261, `settings.tsx` 1,038, `overview.tsx` 1,031, `metrics.tsx` 1,018,
    `alerts.tsx` 941) and `internal/api/hosts.go` is 1,034 lines. The sidebar
    still renders group headers for empty groups (e.g. `Share` when
    `status_pages` is disabled), and EN/CS translation keys have drifted.
- **Wave 2 - v2.2 Tides and Spyglass (remove last sample UI)**
  - ClickHouse has only `otel_traces`, `otel_logs`, `span_metrics_1m` and
    `dependency_metrics_1m`; add `product_events`, `persons`,
    `person_distinct_ids` and `session_replay_events` with project-first sort
    keys and TTLs.
  - Root capture endpoints (`/capture`, `/e/`, `/batch`, `/s/`, `/decide`,
    `/flags`), `lz64` decompression and a cookie-less first-party pageview
    script are absent. Route `$exception` into Issues and Web Vitals into the
    TSDB and Sightline product layer.
  - `web/src/pages/analytics.tsx` and `web/src/pages/sessions.tsx` still render
    samples and import `web/src/sample/inbox.ts`. Replace with live web
    overview, trends, funnels, retention, persons and rrweb replay APIs/UI,
    then delete the sample module.
  - Add `product` alert rules (traffic drop, conversion drop, vitals
    regression), Inbox Full ClickHouse context, privacy masking defaults,
    distinct-ID deletion and PostHog SDK contract tests.
- **Wave 3 - v2.4 Scale/Governance and v3.0 Polish**
  - Blob storage is local disk only; add an S3-compatible adapter with local
    disk as the default.
  - Implement cross-store deletion requests across Postgres, ClickHouse, TSDB
    and blobs with visible per-store progress and replay-safe retry.
  - Add an admin audit log view in Settings covering config, MCP writes,
    Proxmox actions, SQL console and deletions.
  - Add fuzz targets for every ingest decoder and schedule/backup importer.
  - Run a full WCAG 2.2 AA audit and fixes across every route (keyboard,
    contrast, reduced motion, screen-reader labels), plus frontend bundle
    chunk optimization.

## Phase 2 - complete CLI and MCP agent surface

Verified on `feat/phase2-cli-mcp` stacked on `feat/roadmap-v1.5-onward` on
2026-12-26; boxes close on merge to `main`.

- [x] Generate the API coverage map for all 265 OpenAPI operations with CLI
  command, MCP tool or explicit exclusion reason (`docs/api-coverage.md`):
  245 CLI commands, 106 operations also mapped to task-shaped MCP tools, 20
  deliberate exclusions (login/session plumbing, webhook/browser ingest,
  agent/probe protocol, MCP transport itself), 100% of non-excluded operations
  covered. Enforced by `TestTableMatchesSpec` and
  `go run ./tools/surfacegen --check` in CI.
- [x] Human-grade `cmd/crowsnest` client: `<noun> <verb>` hierarchy, `--json`
  with stable fields, exit codes 0/2/3/4/5/130, actionable errors, non-interactive
  by default, `login` with token from env or stdin (never an argument), multi-server
  `profile` storage with 0600 config, shell completion for bash/zsh/fish, `doctor`,
  `--yes` on destructive commands, `--dry-run` previews, SSE streaming for
  `logs tail` and change streaming with `watch`.
- [x] Task-shaped `internal/mcp` replacement: 40 tools (34 read, 6 write) with
  21 baseline names kept, four `list_*` names retained as aliases for one release;
  both stdio (`crowsnest mcp stdio`) and streamable HTTP (`POST /api/v1/mcp`)
  transports; standard annotations, enums/examples in schemas, paginated results
  with continuation cursors and UI links, docs resources and paged large-object
  resource templates, three workflow prompts, untrusted-field markers and no
  secrets. Serialized `tools/list` size measured: before 13,330 bytes (~3,333
  tokens heuristic) for 21 tools; after 34,250 bytes (~8,563 tokens) for 40 tools.
- [x] Safety and tenancy: read-only `mcp:read` tokens cannot write through CLI or
  MCP (HTTP and stdio); project/workspace-scoped keys cannot reach another
  workspace through CLI or MCP; risky writes preview without `confirm=true` and
  require explicit confirmation; `create_silence` added to transactional MCP
  receipts and audit (`migrations/20261226010000_mcp_silence_writes.sql`); every successful
  API-key CLI write records `agent.write` with the key id, and MCP writes record
  `mcp.write` with the key id.
- [x] Onboarding and docs: `crowsnest mcp install` for Claude, Codex, Cursor,
  OpenCode and VS Code previews a redacted diff, writes atomically with mode 0600
  and preserves existing config; **Settings > Connect** creates scoped tokens,
  copies client snippets and lists last-connected agent tokens, visually checked
  at 1440px and 390px in light and dark; generated `docs/cli.md`, `docs/mcp.md`,
  `docs/api-coverage.md` and `llms.txt`; README updated.
- [x] Real E2E proof kept in `internal/api/cli_mcp_e2e_test.go` against a live
  HTTP server on scratch Postgres: CLI-only, streamable HTTP MCP and stdio MCP
  complete failing service -> why (sightline + monitor error) -> acknowledge ->
  silence (preview, confirm, audit identity), plus read-only and tenant
  isolation cases across CLI and both MCP transports. Local gate on
  2026-12-26: `just lint && go build ./... && go test ./... -race -count=1
  -timeout 20m` exited 0 on scratch Postgres; `pnpm design && pnpm typecheck &&
  pnpm test:browser-status && pnpm build` passed (117/117 browser-status tests);
  Connect UI screenshots at 1440x900 and 390x844, light and dark, zero console
  errors or overflow, token creation dialog and snippet/tab switching checked.

## Session closeout - 2026-12-25

Verified on `feat/roadmap-v1.5-onward` after merging `origin/main` (clean-room
main wins; `preview/` removed). Boxes here close when the PR merges to `main`.

- [x] Merge `origin/main` as a merge commit, keep clean-room versions of shared
  agent/importer/CSS/docs files, remove `preview/` and re-apply only the
  branch's agent log-tail frame. `go build ./...` passes.
- [x] Prove 47 Postgres migrations on a fresh database and on an upgrade from
  the v1.3.1 schema with seeded data plus hosts: `TestMigrationRoundTrip`,
  `TestV131ToLatestUpgradePreservesData`. Prove 3 ClickHouse migrations with
  `-tags chtest ./internal/telemetry`.
- [x] Route source-map chunks, artifact bundles, symbolication reads, Sentry
  attachments and attachment deletion through `internal/blobstore` so local
  disk stays the default and the S3 adapter covers every replay/source-map/
  attachment path; tests inject a non-local store and assert keys.
- [x] Enforce the `sessions` module on replay ingest with a recorded drop
  reason instead of writing chunks, and cover the new module-gated management
  routes in `TestModuleGateCoversEveryGatedManagementRoute`.
- [x] Add ETag/304 to authenticated JSON GETs with private cache/Vary headers,
  and replace the per-host container count N+1 query with one grouped query.
- [x] Show remote-metrics TSDB deletion refusal in per-store deletion status
  and persisted request rows; add a Settings Privacy tab to create, view and
  retry cross-store deletions with per-store progress.
- [x] Harden the replay player to mask input values and sensitive blocks by
  default even when a sender ignores `/decide` masking config; keep the
  sandboxed script-disabled iframe and add a helper test.
- [x] Lazy-load the Czech catalogue (`web/src/lib/i18n-cs.ts`); split entry
  hooks into `web/src/api/hooks/{core,shared}.ts` so lazy pages load the rest.
- [x] Document every external dependency and outbound feature in
  [docs/dependencies.md](docs/dependencies.md); switch crt.sh and RDAP
  individually with `CROWSNEST_CRTSH_ENABLED` and `CROWSNEST_RDAP_ENABLED`
  and report `source unavailable` snapshots when a source is off or down.
- [x] Log ingest measured on seeded telemetry: p95 105.2 to 108.5 ms (baseline
  137.9 ms, 23% lower; p50 50 to 52 ms, 1,540 to 1,600 logs/s vs 1,200
  baseline). CPU profile of JSON+gzip decode: 0.276 ms per 25-log batch,
  dominated by protobuf JSON and allocation scanning; decode is under 1% of
  request p95, so the remaining wait is spool fsync/group commit. The 50%
  target is not met; the spool fsync path is the limiting factor.
- [x] First-load API benchmark on seeded project data (20 domains, 40 monitors
  with 2,400 checks, 10 hosts and 50 containers, 20 conversations): Overview
  416.6 ms summed across 12 UI query calls (48 endpoint requests) / 79.2 KB
  cold; on repeats 44 of 48 endpoint requests returned 304 with zero body.
  The 4 `/oncall/current` requests returned 200 with fresh bodies because
  current on-call resolution includes a moving time window and is intentionally
  not ETag-stable. Inbox 70.8 ms / 13.2 KB; Hosts 67.9 ms / 30.6 KB. ETag/304
  and the grouped host-container query are verified by tests; values include
  local process and Postgres noise and measure API calls, not browser first
  paint.
- [x] Replay blob retention sweeper added to the worker retention job: follows
  per-project sessions retention (fallback to global retention), bounds each
  sweep to 1,000 deletions, supports local and S3 modification times, and
  skips stores that cannot report age.
- [x] Browser screenshot QA at 1440x900 and 390x844, light and dark, for
  Overview Watch, Entity timeline, Settings Privacy and Replay player: 16
  screenshots, zero console errors and zero horizontal overflow; reviewed
  Overview dark, Entity light, Privacy light and Replay light visually.
  Screenshots: `~/.cache/crowsnest-work/shots/{overview,entity,privacy,replay}-{desktop,phone}-{light,dark}.png`.

# Part 1 - Core

## v0.1 - Domains

Foundation

- [x] Go module, `cmd/crowsnest` (`serve`, `worker`, `migrate`), env config, slog
- [x] goose migrations (timestamped, embedded), `internal/testdb`
- [x] `api/openapi.yaml` skeleton, `TestRoutesAreInTheSpec`, error shape
- [x] Postgres job queue (`FOR UPDATE SKIP LOCKED`), scheduler loop
- [x] Auth: first-run owner setup, email + password (argon2id), cookie sessions, roles owner/admin/viewer
- [x] API keys with scopes (`domains:read`, `domains:write`, ...)
- [x] Web: Vite + React 19 + Tailwind v4 + shadcn, generated client, mock plugin, embedded build
- [x] Design system: tokens, Geist, light/dark, app shell, command palette
- [x] Dockerfile, `docker-compose.yml` (crowsnest + Postgres), `justfile`, CI

Domain intelligence

- [x] Add domain (single + bulk paste), normalisation (IDN, public suffix), archive, tags
- [x] Registration: RDAP via IANA bootstrap, WHOIS port 43 fallback with referrals, raw data dialog
- [x] DNS: A, AAAA, CNAME, MX, TXT, NS, SOA, CAA, SRV; DNSSEC status
- [x] TLS: chain, issuer, SANs, validity, expiry
- [x] Hosting: IPs, ASN, geolocation (local mmdb), map
- [x] HTTP headers: security headers grade, redirects, server
- [x] Provider detection: registrar, DNS, host, email, CA from an embedded YAML catalog
- [x] Favicons fetched and stored on local disk (S3 storage is v2.4 work)
- [ ] Cloudflare CLI: `crowsnest cf zones|records|sync|sync-all|setup` publishes a domain's detected DNS records to Cloudflare via the Cloudflare API (`CLOUDFLARE_API_TOKEN`) (A2a)

Tracking

- [x] Ownership verification: DNS TXT, HTML file, meta tag
- [x] Snapshots per section with content hash; change detection with 2-observation confirmation
- [x] Expiry thresholds: domain 30/14/7/1 days, certificate 14/7/3/1 days (configurable per domain)
- [x] Dashboard: grid/table toggle, filters, sort, chips, bulk actions, health badges
- [x] Domain report page with all sections and skeletons
- [x] Calendar view (month/week/agenda) + ICS feed with a revocable token
- [x] Notifications: email (SMTP) and signed webhooks; channel test button; quiet hours

## v0.2 - Uptime

- [x] Monitors: HTTP/S, keyword, JSON query, TCP, ping (ICMP/unprivileged), DNS, TLS expiry, push heartbeat
- [x] Intervals, timeouts, retries, accepted status codes, custom headers/body, auth
- [x] Check results stored with daily rollups; retention setting
- [x] Uptime strips (24 h / 7 d / 30 d / 90 d), response-time chart, event log
- [x] Incidents auto-open on confirmed down, auto-close on recovery, timeline
- [x] Monitors linked to domains; domain report shows them; overview "what breaks next"

## v0.3 - Status pages and notifications

- [x] Public status pages: groups, history and incident posts, with custom domains via a reverse proxy
- [x] SVG badges (status, uptime, response time, expiry)
- [x] Maintenance windows (one-off and recurring) that suppress alerts and show on pages and calendar
- [x] Providers: Slack, Discord, Telegram, ntfy, Microsoft Teams, Pushover, Gotify
- [x] Native Matrix provider
- [ ] Web Push: branch implements subscription and delivery; verify consent, scoped storage, revoke/expire, retry and real browser delivery before closing (A2a)
- [ ] Herald: branch has an opt-in adapter and fixture tests; confirm the real provider contract and verify with an authorized test recipient (A2a)
- [x] Routing rules per tag/monitor/domain, escalation after N minutes

## v0.4 - Reach

- [x] Probe mode: same binary, dials home over WebSocket, region label
- [x] Quorum: a monitor is down only when N of M regions agree
- [x] SEO section: meta tags, robots, sitemap, social previews
- [x] Screenshots (optional local Chromium via chromedp)
- [x] Subdomain discovery (CT logs + DNS)
- [x] More monitor types: WebSocket, SMTP, MySQL, Postgres, Redis, gRPC health, MQTT

## v0.5 - Interop

- [x] Import from Uptime Kuma backup JSON
- [x] Land and prove Uptime Kuma SQLite import for supported monitors, tags/groups, channel links, pages, maintenance and final heartbeat history
- [x] Land and prove Beszel PocketBase SQLite import for domains, snapshots and supported website monitors
- [ ] Carry unsupported Beszel `network_monitors` and host/system collections into v1.3 with a defined agent mapping and representative fixtures (A4c)
- [x] Config as code (YAML), `crowsnest apply`
- [x] Prometheus `/metrics`
- [x] MCP server read tools
- [x] Land and prove MCP safe writes with explicit scope, confirmations, transactional receipts and audit
- [x] CSV/JSON export

## v1.0 - Stable

- [x] API stability promise and versioning policy
- [x] Land and prove OIDC login, including optional configuration and local-login fallback
- [x] Backup and restore docs, tested
- [x] Packaging: Docker image, release binaries, Helm chart
- [x] Land and audit English and Czech UI coverage on the live Core surfaces
- [ ] WCAG 2.2 AA for Core: verify keyboard, contrast, reflow, semantics and screen-reader behavior; track evidence by route (A2h)

# Part 2 - Platform

## v1.1 - Re-rig

Close Part 1, put on the new brand and build the parts every later module
needs. No new signal types yet.

### Carry-over acceptance

- Close the remaining Part 1 acceptance in its original sections. The
  supported Beszel import is Core carry-over. Host/system collections move
  with the v1.3 agent model and their own fixtures.

### Brand

- [x] Owner sign-off on "Pennant" (2026-12-20)
- [x] Tokens in `web/src/index.css` per `docs/design/system.md` (dark default, light variant)
- [x] `Pennant` status component (flying, dipped, hanging, lowered) replaces status dots everywhere
- [x] Favicon and tab title follow the worst open state
- [x] Status pages, badges and email templates restyled
- [x] Screenshots in README and docs replaced

### Workspaces, projects and modules

See [the tenancy contract and remaining inventory](docs/platform/tenancy.md).
The default tenancy and resolution migrations are on `main`. The branch
adds specific probe, Kuma routing-marker and retention changes; Hosts must
not inherit the legacy default-project fallback.

- [x] Default workspace/project schema, scoped backfill, memberships, migration module seeds and key-selector columns (`TestDefaultTenancyMigrationRoundTrip`)
- [x] Verify and land request resolution (user, workspace, project) with scoped reads, writes, jobs and public token/resource paths (A2b). Verified 2026-12-25 on `feat/roadmap-v1.5-onward`: `TestProjectRoutesAreIsolatedAcrossWorkspaces`, `TestWorkspaceAndProjectTenancyIsolation`, `TestPushHeartbeatUsesTokenProject`, `TestTokenRoutesUseAPIKeyProject`, `TestPublicRoutesUseResourceProject`.
- [x] Close remaining store boundaries for monitor tags/groups, probe registration/dispatch, Kuma routing import markers, scoped event data and retention (A2b). Verified by `TestMonitorTagGroupCRUDIsProjectScoped`, `TestProbesAreWorkspaceScoped`, `TestPruneCheckResultsHonorsModuleRetention`, `TestPruneEventsByModule` and the Kuma routing isolation tests.
- [x] Workspace/project management and project-module API with project-bound and explicitly workspace-wide keys; project-bound keys for event/metric ingest
- [x] Define and test fresh Core and new-project module defaults. Document and enforce `module_disabled` in OpenAPI and apply module settings/retention through API, workers and ingest as applicable. (A2b). Verified 2026-12-25: `TestProjectModuleDisabledReturns403`, `TestModuleGateCoversEveryGatedManagementRoute` (analytics, sessions, inbox, issues, logs, traces, dashboards and existing management routes), `TestReplayIngestHonorsDisabledSessionsModule`; worker retention tests in `internal/work`.
- [ ] Make switcher and module visibility respect selected scope, enabled state, errors and reload. Partition project query keys and prove isolation during in-flight requests. (A2d)
- [ ] Finish Workspace Home with worst-first ordering, neutral disabled/empty/error states and safe per-project reads that preserve the selected project (A2c)
- [x] Add enabled/disabled cases and two-workspace tests for management, resources, public/token paths, jobs and ingest. Current coverage and gaps are in the [tenancy guide](docs/platform/tenancy.md#verification). (A2b). Branch verified 2026-12-25: module gate routes, replay module gate, `internal/work/tenancy_test.go` job project scope, and API isolation tests cover management, token, job and ingest paths.

### Shell v2

- [x] Sidebar: groups, pennant tails with counts, on-watch card, inset main panel, mobile menu, hides disabled modules (A2d). Implemented in `web/src/components/app-shell.tsx`; module visibility covered by `visibleNavGroups` and browser status tests.
- [x] Top bar: search and command palette, environment, time range, live toggle (A2d). Implemented in `web/src/components/app-shell.tsx` and `web/src/components/pennant/Palette.tsx`.
- [x] Global context in the URL (range, environment, entity), honoured by every page (A2d). `AppProvider` keeps `range`, `env` and `entity` in search params and carries them through navigation; per-page route params remain shareable.
- [x] `web/src/modules/<area>/` layout; existing pages move as they are restyled (A2d). Analytics, analytics panels, dashboards, issues, metrics, alerts, inbox, sessions, settings and overview data modules live under `web/src/modules/`.
- [x] Every existing page on the new shell with skeleton, empty, error and filled states (A2d)
- [x] Overview v1: layer chart with the mast at now (edge first, a lane per module as it ships), incidents, runs out next, services table (A2c). The Home Watch card uses the shared `LayerChart` over real check response series with open incidents and change markers, alongside the existing edge lanes, runs-out-next list and services table.

### Chart kit

- [x] `web/src/components/charts/`: line, area, bars, strips, sparkline, histogram, horizon lane (A2e)
- [x] Crosshair and per-mark tooltips, table view per chart, deploy markers, alert cursor (A2e)
- [x] Existing response-time chart and uptime strips moved onto the kit (A2e)
- [x] Palette from the design system, validated in both themes (A2e)

### Entities and changes

- [ ] `entities` and `entity_links` tables, `internal/entity` with LRU and debounced upsert (A2f)
- [x] Backfill entities and existing domain/monitor `checks` links (`TestEntitiesAndChangesMigrationRoundTrip`)
- [x] Prove `serves` links to known services and preserve the correct project on every generated edge (A2f)
- [x] Entity page: every signal known for one entity (A2f). Entity detail shows check, domain, host and container signals, links, attribute data and a shared-time-axis timeline with deploy/config-change markers on each chart.
- [x] Deploy markers via API and `crowsnest mark deploy`
- [ ] End-to-end change markers for config applies and confirmed DNS changes (A2f)
- [x] Deploy markers on every time chart (A2e). Home Watch/response charts and entity timeline charts carry change-event markers; chart kit accepts markers on Series/Area/Layer charts.

### Custom events

The [current contract](docs/platform/telemetry.md) is implemented on `main`:
native HTTP, PostHog and Segment receivers, project-scoped Postgres storage,
the spool and the measure screen. This is not product analytics or replay.
The remaining cross-path retention and live evidence are tracked under
[A2](docs/completion-plan.md#a2-close-core-and-v11-against-real-data).

- [x] `app_events` table, retention sweep, `events:read` and `events:write` scopes (A2g)
- [x] PostHog capture (`/ingest/posthog/*`, gzip, base64, form), empty flag/recording SDK handshake, dedupe by UUID (A2g)
- [x] Segment Tracking API (`/ingest/segment/v1/*`), Basic auth or `writeKey`
- [x] `POST /api/v1/events`, `GET /api/v1/events`, `/events/schema`, `/events/query` in the OpenAPI spec
- [x] Measures: count, unique, sum, avg, min, max, p50, p95, p99; dotted paths; split with Other; filters
- [x] `/events` screen: sentence question, answer, chart, split drill-down, properties, live stream, connect snippets, test event (A2g)
- [x] Personal-looking values hidden in examples and when read back (A2g)
- [x] Scope native/events SDK writes, reads, dedupe and retention to the resolved project/module and route writes through the spool (A2g)
- [x] Saved measures and per-project field roles (personal, money, duration)
- [x] Generic JSON webhook with a field mapping
- [x] Contract fixtures run against pinned posthog-node and @segment/analytics-node (`just sdk-contract`; rerun per candidate)

### Ingest foundation

- [x] `CROWSNEST_ROLES` and separate `ingest` entry point; verify Core still boots and legacy receivers remain compatible during migration (A2g)
- [x] `ingest_keys` with per-protocol scopes, rate limits, rotation
- [x] `internal/spool`: segment files, fsync per batch, drain, back-pressure, own metrics for the custom-events path
- [x] Sources page: cards, keys, per-source accepted and dropped counts with reasons (A2g)
- [x] Verify the ingest gate shares the project/module policy from the tenancy slice (A2g)
- [x] `/api/push/{token}` alias so Uptime Kuma push URLs work with a host change
- [x] Ingest load-test harness (Go) in `tools/loadtest`

Exit criteria

- New brand live in both themes; WCAG 2.2 AA holds on the new shell.
- Entity graph populated from existing data with no manual steps.
- Spool crash test: `kill -9` during writes loses no acknowledged batch.
- Core idle RSS still under 200 MB.

## v1.2 - Soundings (metrics)

Replaces the Prometheus server for a small team and gives every later
module PromQL. The TSDB and Explorer are on `main`; the real-install exits
remain open. Static targets are wired; dynamic discovery helpers are not
end-to-end discovery. See [A3](docs/completion-plan.md#a3-finish-v12-metrics).

- [x] `internal/metrics`: embedded Prometheus TSDB, retention, size cap, per-metric series limit, dropped-series counter
- [x] Remote write 1.0 and 2.0 receivers
- [x] OTLP/HTTP metrics receiver (sums, gauges, histograms, delta to cumulative)
- [x] Prometheus HTTP API: `query`, `query_range`, `series`, `labels`, `label/{name}/values`, `metadata`
- [x] Grafana Prometheus data source HTTP contract and isolation test; real Grafana remains an exit
- [x] Static scraper targets, relabeling and Targets page
- [ ] Wire file, DNS and Docker service discovery to the runtime and verify with live sources and explicit operator permissions (A3b)
- [ ] Internal series: check duration and up, job queue, ingest and spool metrics (A3e)
- [ ] Explorer: metric browser, PromQL editor with label autocomplete, graph and table, compare to last week. Preserve the existing Prometheus scrape route and test direct navigation to the explorer on the embedded build. (A3e)
- [x] Cardinality page: top metrics and labels by series
- [x] `promql` alert rules on the existing routing and channels (interim until v2.1) (A3a)
- [x] Import: Prometheus rule files, Alertmanager receivers and routes, scrape configs (A3c)
- [ ] Prometheus TSDB block copy verified, or `promtool` backfill documented (A3d)
- [x] Remote store mode: `CROWSNEST_METRICS_REMOTE_WRITE_URL` and `CROWSNEST_METRICS_REMOTE_QUERY_URL` (real VictoriaMetrics/Mimir gate stays in v2.4)
- [x] MCP read tool: `query_metrics`
- [ ] Verify TSDB snapshot backup and restore on an installed candidate; commands are documented (A3d)

Exit criteria

- Grafana pointed at crowsnest renders the node_exporter full dashboard.
- A PromQL rule pages through an existing channel.
- Measured: active series and samples per second on a 4-core node, published.

## v1.3 - Engine room (hosts)

Replaces beszel and node_exporter dashboards.

The open branch contains the agent, API and Hosts view but not this phase's
acceptance. Fix [A1](docs/completion-plan.md#a1-make-hosts-safe-to-integrate)
before integrating those routes. Use [A4](docs/completion-plan.md#a4-finish-v13-hosts)
to take the features from partial wiring to an installed, verified flow.

- [ ] Host routes, writes and tokens stay inside the selected project and respect the Hosts module (A1a)
- [ ] Each agent signs in with its own token; rotating or deleting it ends the open session (A1b)
- [ ] Idle agents stay connected, host facts are stored, and a silent host turns `down` and recovers (A1c)
- [ ] Add host gives one command that works; the page never shows invented or misread values (A1d)
- [ ] `crowsnest agent` subcommand; `crowsnest probe` kept as an alias for `agent --checks-only` (A4b)
- [ ] Host collectors built into crowsnest: CPU (per core, steal, IO wait), load, memory, swap, disks (usage, IOPS, latency), network, temperatures (A4a)
- [ ] GPUs (NVIDIA, AMD, Intel), SMART, battery (A4a)
- [ ] Docker and Podman containers: CPU, memory, network, block IO, restarts, health, image, labels (A4a)
- [ ] Transport: outbound WebSocket, CBOR frames, per-host token, buffer and replay, reconnect with jitter (A4a)
- [ ] Local checks inside the agent (today's probe behaviour, regional quorum unchanged) (A4b)
- [ ] StatsD and DogStatsD listener (A4a)
- [ ] Scrape local Prometheus targets and forward (A4a)
- [ ] Host and container entities, `runs_on` links, services linked by labels (A4b)
- [ ] Hosts grid, host detail, containers table, add host flow with copyable command (A4b)
- [ ] Default rules: CPU, memory, disk full within N hours (`predict_linear`), host silent (A4b)
- [ ] Beszel adoption: agent protocol adapter, hub import (systems, thresholds, users), and a safe mapping for upstream `network_monitors` (A4c)
- [ ] Packages: agent image, static binaries (linux amd64, arm64, armv7), systemd unit, install script (A4d)
- [ ] Agent builds for Windows, macOS and FreeBSD (A4d)
- [ ] Hosts lane on the overview (A4b)

Exit criteria

- 50 hosts on one Core install within the budget.
- A beszel fleet moves without reinstalling agents.
- Agent under 30 MB RSS and 1% of one core at a 10 s interval, measured.

### Proxmox VE follow-up

- [ ] Read-only connection, LXC discovery, detailed resource metrics, and Hosts UI (A4e)
- [ ] Opt-in power actions, role checks and task history for approved guests (A4e)
- [ ] Verify on an authorized cluster, including guest migrations and permission boundaries (A4e)

See the [Proxmox VE integration plan](docs/platform/proxmox.md) for staging,
API contracts and acceptance tests.

## v1.4 - Flares (errors)

Replaces Sentry for errors and release health, and Rustrak.

- [x] Issue projects with DSN keys bound to existing projects; SDK setup snippets per platform (v1.4-1)
- [x] Envelope and store endpoints; items: event, transaction, attachment, session, sessions, client_report, check_in, user_report (v1.4-1)
- [x] Two-phase ingest through the spool (v1.4-1)
- [x] Grouping v1 (fingerprint, stack frames, exception, message), versioned (v1.4-2)
- [x] `issues`, `error_events` (monthly partitions), retention (v1.4-2)
- [x] Issue list and detail: stack trace with source context, breadcrumbs, tags, events, linked host (v1.4-3)
- [x] Workflow: resolve, resolve in next release, ignore until, regress, assign (v1.4-3)
- [x] Releases and release health (crash-free sessions and users) (v1.4-4)
- [x] Source map upload compatible with `sentry-cli` (artifact bundles, debug ids); JS symbolication (v1.4-4)
- [x] Spike protection and PII scrubbing defaults (v1.4-2)
- [x] `errors` rules: new issue, regression, frequency, crash-free rate (v1.4-5)
- [x] Error rate per service as TSDB series (v1.4-5)
- [x] Cron check-ins mapped to push monitors (v1.4-5)
- [x] Contract tests with sentry-go, @sentry/browser, @sentry/node, sentry-python (v1.4-6)
- [x] MCP read tools: `list_issues`, `get_issue` (v1.4-3)

Exit criteria

- A real app moves from Sentry by changing the DSN, with no code change.
- Grouping matches the agreed fixture suite.
- Errors per second measured and published.

## v1.5 - Charts (dashboards)

Replaces Grafana for the common case.

- [x] `dashboards` and `panels`; `dashboards:` in config as code (v1.5-1)
- [x] Board grid with drag and resize, sections, view mode for TVs (v1.5-2)
- [x] Panels: line, area, bars, stat, gauge, table, heatmap, text (v1.5-2)
- [x] Variables: query (`label_values`), custom, interval, constant, entity (v1.5-3)
- [x] Grafana JSON import (folder export and HTTP API); unsupported panels become note panels with the original JSON (v1.5-4)
- [x] Built-in boards: host, containers, node_exporter, Go runtime, Postgres exporter (v1.5-4)
- [x] Annotations: deploys and incidents on every panel (v1.5-3)
- [x] Share link and read-only TV link (v1.5-5)

Exit criteria

- node_exporter full and two real team dashboards import and render
  without manual fixes.

## v1.6 - Inbox (customer reports and support)

Customers become a signal. Spec: `docs/platform/inbox.md`.

- [x] `customers`, `conversations`, `messages`, `routing_rules`, `reply_targets`; config as code for rules and targets (v1.6-1)
- [x] Intake: browser snippet report button, Sentry feedback envelopes, API, email (IMAP poll and inbound webhook) (v1.6-2)
- [x] Pipeline jobs: normalise, identify, context (Lite: what the snippet sent), link to issues by fingerprint and to the open incident, route, notify (v1.6-3)
- [x] Reply and resolve targets with business hours; misses appear on Home and can alert (v1.6-3)
- [x] Replies go back through the customer's channel (email, snippet) (v1.6-4)
- [x] Closing the loop: prepared reply when a linked issue ships or a linked incident resolves (v1.6-4)
- [x] `web/src/pages/inbox.tsx` on the API (today it renders sample data) (v1.6-4)
- [x] Follow-up after v2.0 and v2.2 (not a Lite release blocker): context from ClickHouse wide events (session, failed requests, traces, console errors) (v1.6-5)

Exit criteria

- A Sentry feedback widget report and an email to the project address both
  arrive, are linked to the right issue, routed to the right person, and
  the customer receives the fix notice from the same thread.

## v2.0 - Telemetry plane (traces and logs)

Adds ClickHouse as an optional store. Replaces Maple, Jaeger, Tempo, Loki
and Loglane for traces and logs.

- [x] `CROWSNEST_CLICKHOUSE_URL`; ClickHouse migrations in `crowsnest migrate` (v2.0-1)
- [x] Compose profile `full`, Helm values, install docs for the Full shape (v2.0-1)
- [x] `internal/telemetry` batch writers draining the spool (v2.0-2)
- [x] `otel_traces` and `otel_logs` on the OTel exporter schema plus entity ids; TTLs (v2.0-1)
- [x] OTLP/HTTP traces and logs receivers (protobuf and JSON, gzip) (v2.0-3)
- [x] GenAI semantic conventions (`gen_ai.usage.*`, `gen_ai.provider.name`, `gen_ai.request.model`) also land as custom events, so LLM usage is measurable on `/events` (v2.0-3)
- [x] Sentry transactions converted to spans (v2.0-3)
- [x] Span and dependency metrics views, with `crowsnest_span_*` series in the TSDB (v2.0-4)
- [x] Service entities and `calls` links from spans (v2.0-4)
- [x] Dependency nodes for databases, queues, RPC services and external HTTP hosts, derived from OTel semantic attributes with cardinality caps (v2.0-4)
- [x] `internal/query` search syntax to parameterised SQL, with fuzz tests (v2.0-5)
- [x] Traces: services list and detail, trace search with duration histogram, identity-rich waterfall and diagram, span detail (v2.0-6)
- [x] Licence-reviewed service, language and product marks in trace and service views, with text and generic-icon fallbacks (v2.0-6)
- [x] Logs: search with facets, volume by level, detail, live tail over SSE (v2.0-7)
- [x] Loki push receiver; syslog listener (off by default) (v2.0-7)
- [x] Agent log tail: Docker, files, journald (v2.0-7)
- [x] `query` rules: counts and absence (v2.0-8)
- [x] Links between traces, logs and errors by trace id (v2.0-6)
- [x] Read-only SQL console for owner and admin, audit-logged (v2.0-8)
- [x] Retention and size per store shown in Settings (v2.0-8)
- [x] UI explains hidden modules when ClickHouse is absent (v2.0-8)
- [x] Service map: service and dependency nodes with RED health, traffic-weighted edges, focus neighbourhoods, inspector, share URL and export (v2.0-9)
- [x] ClickHouse test harness (`-tags=chtest`) in CI (v2.0-1)
- [ ] Contract tests: OTel Go SDK, OTel Collector `otlphttp`, Alloy and Promtail Loki push (v2.0-10)

Exit criteria

- A multi-service OTel demo app shows linked traces, logs and errors, and its service map exposes a degraded external dependency.
- Maple or Jaeger replaced in a real install.
- Spans and log lines per second measured and published.

## v2.1 - Sightline (alerting, incidents, on-call)

One rule engine, grouped incidents, on-call, and the correlation view.

- [x] `internal/alerting`: kinds `promql`, `query`, `errors`, `uptime`, `domain`, `product` (v2.1-2)
- [x] Uptime and domain logic moved into the engine with no behaviour change (golden tests) (v2.1-2)
- [x] `alert_rules`, `alerts`; rule editor with a 24-hour would-have-fired preview (v2.1-3)
- [x] Grouping into incidents by entity distance (two hops) and a ten-minute window (v2.1-4)
- [x] Silences; maintenance suppresses notifications, never state (v2.1-3)
- [x] Dependency suppression: a silent host hides its services' alerts (v2.1-4)
- [x] `internal/oncall`: schedules, layers, overrides, escalation policies, iCal per person (v2.1-5)
- [x] Acknowledge from email, push, Telegram and Slack links; repeat until acknowledged (v2.1-5)
- [x] Incident page v2: responders, timeline, notes, status page updates (v2.1-7)
- [x] `internal/sightline`: baselines, onset detection, layer ordering, change attribution, ruled-out layers (v2.1-6)
- [x] Layers: changes, edge, hosts, metrics, errors; traces and logs when ClickHouse is present (v2.1-6)
- [x] Summary sentence from templates, deterministic, English and Czech (v2.1-6)
- [x] Fixture series and golden tests for Sightline (v2.1-6)
- [x] PagerDuty and Opsgenie schedule import (v2.1-5)
- [x] MCP: `get_incident`, `get_sightline`; safe writes `acknowledge`, `resolve` (v2.1-7)
- [x] Overview: incidents with their summary sentence, on watch now and next (v2.1-7)

Exit criteria

- In the fixture suite and in a live drill (a bad deploy causing database
  IO wait), Sightline names the right first layer and change.
- One incident produces one page per escalation step, not one per alert.

## v2.2 - Tides and Spyglass (analytics and replays)

Replaces PostHog analytics and replay, and Rybbit.

- [ ] Project keys for analytics (v2.2-1)
- [x] Capture endpoints at the root paths too, plus lz64 (the `/ingest/posthog` capture into Postgres lands in v1.1 with custom events) (v2.2-1)
- [ ] `/decide` and `/flags` with recording settings; posthog-js bundle served (v2.2-2)
- [x] `events`, `persons`, `person_distinct_ids`; identify, alias, `$set`, `$set_once`, groups (v2.2-1)
- [x] Cookie-less first-party pageview script (v2.2-2)
- [x] Web overview, trends, funnels, retention, persons (v2.2-3)
- [x] Web vitals as metrics and as a Sightline product layer (v2.2-4)
- [x] `$exception` events into errors (v2.2-4)
- [x] `product` rules: traffic drop, conversion drop, vitals regression (v2.2-5)
- [x] Replays: `/s/` ingest, blob chunks, session index, list, rrweb player, error and rage-click markers (v2.2-6)
- [ ] Replay links from issues, funnels and incidents (v2.2-6)
- [ ] Privacy: mask by default, sampling, minimum duration, deletion by distinct id (v2.2-7)
- [ ] PostHog batch export import (v2.2-4)
- [ ] Contract tests: posthog-js (jsdom), posthog-node, posthog-python (v2.2-2)

Exit criteria

- A site switched by `api_host` keeps analytics and replays working.
- PostHog or Rybbit removed from a real install.

## v2.3 - Pennants (flags), optional

Built after v2.4, so it cannot delay a required release.

- [ ] Boolean and multivariate flags, percentage rollout, property conditions, environments (v2.3-1)
- [ ] Values from `/decide` and `/flags`; local evaluation payload for server SDKs (v2.3-1)
- [ ] Flag changes as Sightline change markers (v2.3-1)
- [ ] Experiments: goal metric, exposures, sequential test results (v2.3-2)
- [ ] PostHog flag import (v2.3-2)

Exit criteria

- posthog-js and posthog-node evaluate flags from crowsnest the same as
  the fixtures. Skipping this phase never blocks v3.0.

## v2.4 - Scale and governance

- [ ] Split shape tested: N ingest, N worker, one metrics owner; Helm values (v2.4-1)
- [ ] `serve` behind a load balancer when metrics are remote (v2.4-1)
- [x] S3 blob storage for replays, source maps and attachments (v2.4-2)
- [ ] ClickHouse cluster support (replicated and distributed tables) (v2.4-3)
- [ ] Remote metrics mode tested with VictoriaMetrics and Mimir (v2.4-1)
- [x] Deletion requests across Postgres, ClickHouse, TSDB and blobs (v2.4-4)
- [x] Audit log for every admin action, including the SQL console (v2.4-4)
- [ ] Backup and restore covering TSDB snapshots and ClickHouse backups (v2.4-4)
- [ ] Load-test numbers per role published with hardware (v2.4-5)

Exit criteria

- A split install loses any one ingest or worker node without losing
  acknowledged data.

## v3.0 - Stable platform

- [ ] API stability promise covers platform endpoints; supported ingest protocol versions listed (v3.0-1)
- [ ] Upgrade tested from v1.0 Core to v3.0 Full (v3.0-2)
- [ ] Install docs per shape; every migration guide tested end to end (v3.0-2)
- [ ] WCAG 2.2 AA in every module (v3.0-3)
- [ ] English and Czech in every module (v3.0-3)
- [ ] Fuzzing for every ingest decoder; external security review of ingest paths (v3.0-4)
- [ ] Budgets in `docs/platform/architecture.md` met and published (v3.0-4)

Exit criteria

- One team runs v3.0 as its only monitoring stack for 30 days.


## v3.1 - Configuration parity and environment synchronization

Status: planned. Contract: [settings contract](docs/settings-contract.md).
Goal: every instance runtime setting is configured from Settings, CLI, or MCP;
saved settings beat ENV and atomically update the managed ENV file.

- [ ] Typed settings registry covering every non-bootstrap `CROWSNEST_*` value,
  with schema endpoint, validation, secret flags, hot/restart behavior, and
  bootstrap-only exceptions for database/secret/listen/data-dir/roles and
  per-agent/per-probe process settings (v3.1-1)
- [ ] Persisted overrides (next migration after
  `migrations/20261226010000_mcp_silence_writes.sql`) sealed with `CROWSNEST_SECRET_KEY`
  and an effective resolver with precedence persisted override > ENV > default;
  refactor `cmd/crowsnest/config.go` and runtime consumers to use it (v3.1-2)
- [ ] Settings API reset/sync routes, atomic managed ENV writeback to
  `CROWSNEST_ENV_FILE` (default `/etc/crowsnest/crowsnest.env`) with lock,
  backups, drift detection, and `env_sync` status (v3.1-3)
- [ ] Settings page renders the registry with source badges, secret write-only
  fields, reset/sync/preview controls, and restart markers; existing org and
  module tabs share the same source semantics (v3.1-4)
- [ ] CLI `crowsnest settings list|get|set|unset|sync|diff|schema` plus MCP
  read/preview/confirm-write settings tools and schema resource; config-as-code
  `apply` uses the same service layer (v3.1-5)
- [ ] Fresh-install E2E configures DNS, private targets, metrics, ClickHouse,
  blob storage, spool limits, and ingest settings via UI, CLI, and MCP without
  ENV edits, survives restart, repairs drift, unsets, and proves secret
  redaction (v3.1-6)

Exit criteria

- The settings contract acceptance matrix passes in CI with UI, CLI, MCP, and
  API parity.
- Deployment and install docs list only bootstrap and per-process exceptions as
  ENV-only.

## Not planned

- Billing, plans, quotas. (Workspaces and projects exist for organisation and isolation, not for selling seats.)
- Language-specific auto-instrumentation agents. Use OpenTelemetry and Sentry SDKs.
- Hosted dependencies in the core path (Vercel, Upstash, Resend, Polar, Logo.dev, IPLocate, CARTO).
- An AI assistant as a core feature. An optional OpenAI-compatible endpoint may come later.
- A general BI tool, data warehouse or CDP destinations. (PostHog survey responses are ingested into Inbox; building surveys is not planned.)
- A full helpdesk suite or a project management tool. Inbox and Issues use product context; planning syncs to the tracker a team already uses.
- A Kubernetes operator or CRDs. Helm and config as code are enough.
- Petabyte-scale log retention.

## Open questions

These are not prerequisites for the next slice. Until an approved design
changes them, keep Postgres check history and the existing TSDB series,
terminate TLS at the reverse proxy, use OTLP/HTTP, and leave speculative
pricing, profiling and naming changes out of the implementation. Start
Errors on Postgres and revisit storage only with measured pressure.

- Check results: keep Postgres rollups, or write them only to the TSDB from v1.2?
- Built-in ACME for status page custom domains vs. documenting a reverse proxy.
- Domain pricing and availability lookups: worth it without a paid API?
- Error events at high volume: stay in Postgres, or move to ClickHouse when it is present?
- OTLP over gRPC on by default, or HTTP only?
- Kubernetes: agent DaemonSet with kube-state metrics, or recommend the OTel Collector?
- Continuous profiling (pprof, Pyroscope protocol) as a module after v3.0?
- Name collision with `mainsail-crew/crowsnest`: keep, or rename before v2.0 marketing?

# Project map

Use this map to find the runtime path and its tests before choosing a change.
[ROADMAP.md](../ROADMAP.md) owns release order and acceptance.
[HANDOFF.md](../HANDOFF.md) owns the current checkout and next action.
Platform design pages describe target behavior. This map distinguishes
integrated code on `main` from planned sample views. Use the
[execution guide](completion-plan.md) and [later phases](phases.md) for
remaining work and verification.

## How a request becomes a result

```mermaid
flowchart LR
  browser["web/src"] --> client["Generated OpenAPI client"]
  client --> router["Gin router and tenancy middleware"]
  external["SDKs, public pages, probes, CLI and MCP"] --> entry["Dedicated entry points"]
  router --> store["Scoped pgx store"]
  entry --> store
  store --> pg[("PostgreSQL")]
  sched["Scheduler"] --> queue["Postgres jobs"]
  router --> queue
  queue --> work["Domain, monitor and notification workers"]
  work --> store
  work --> safe["Safe outbound network"]
  work --> probe["Regional probe quorum"]
  events["Custom event receivers"] --> spool["Durable event spool"] --> pg
  metrics["Remote Write, OTLP metrics, static scraper"] --> tsdb["Embedded TSDB or remote store"]
```

`serve` starts the Go API, the embedded dashboard and local workers by default.
`serve --no-worker` and `worker` split those responsibilities. The `serve`
role owns the embedded TSDB and runs the scrape, metric-alert and self-metric
loops even with `--no-worker`; `ingest` opens no local TSDB and refuses metric
writes with `503` unless remote metrics are configured, and `worker` opens
only a remote metrics store. `agent --checks-only` (alias `probe`) connects to the probe API and needs no
database. `agent` collects host/container metrics over WebSocket. `ingest`
runs the smaller receiver router. `migrate`, `apply`, `mark`, `import`, and
`cf` are separate commands. `config check` validates the environment without
a database connection, and `version` prints the build version. See
[main.go](../cmd/crowsnest/main.go) and [Core architecture](architecture.md).

## Repository surfaces

| Surface | Entry points | Tests and artifacts |
|---|---|---|
| Application wiring | [cmd/crowsnest](../cmd/crowsnest/), [config.go](../cmd/crowsnest/config.go), [.env.example](../.env.example) | CLI tests alongside commands, config and startup probes |
| Agent surface | [CLI client](../internal/cli/), [surface coverage table](../internal/surface/), [surface generator](../tools/surfacegen/), [Connect UI](../web/src/modules/settings/ConnectSettings.tsx) | CLI unit and subprocess E2E tests, `TestTableMatchesSpec`, `go run ./tools/surfacegen --check`, generated CLI/MCP/coverage docs |
| HTTP contract | [OpenAPI](../api/openapi.yaml), [router.go](../internal/api/router.go), [presentation](../internal/api/present.go) | [Router parity](../internal/api/router_test.go), feature API tests, [generated TS](../web/src/api/schema.d.ts) |
| Authentication and tenant selection | [middleware.go](../internal/api/middleware.go), [auth.go](../internal/api/auth.go), [oidc.go](../internal/api/oidc.go), [keys.go](../internal/api/keys.go), [store tenancy](../internal/store/tenancy.go) | [Auth](../internal/api/auth_test.go), [two-workspace integration](../internal/api/tenancy_isolation_test.go), [store tenancy tests](../internal/store/tenancy_test.go) |
| Postgres persistence | [store](../internal/store/), [goose migrations](../migrations/), [testdb](../internal/testdb/) | [Fresh schema round trip](../internal/testdb/testdb_test.go), [seeded upgrade round trip](../internal/testdb/tenancy_test.go) |
| Work execution | [jobs](../internal/jobs/) claims, leases, retries and schedules, [work](../internal/work/) operates on domain/monitor/notification jobs | [Queue tests](../internal/jobs/queue_test.go), [worker tenancy](../internal/work/tenancy_test.go), worker regressions by feature |
| Shared data primitives | [IDs](../internal/id/), [validation](../internal/validate/), [API presentation](../internal/api/present.go) | Used by stores, HTTP payloads and CLI configuration |
| Outbound networking | [safenet](../internal/safenet/), calls in [check](../internal/check/), [intel](../internal/intel/) and [notify](../internal/notify/) | [Safe dialer tests](../internal/safenet/safenet_test.go), checker and provider tests |
| Public surfaces | [status pages](../internal/api/status_pages.go), [badges](../internal/api/badges.go), [calendar](../internal/api/calendar.go), [metrics exporter](../internal/api/metrics.go), [push heartbeats](../internal/api/monitors.go) and [regional probes](../internal/api/probes.go) | Public/status, badge, token and probe tests in `internal/api` |
| Config and migration tools | [apply CLI](../cmd/crowsnest/apply.go), [configfile](../internal/configfile/), [import CLI](../cmd/crowsnest/import.go), [examples](../examples/) | [Config reconciliation](../internal/configfile/configfile_test.go), importer tests and dry-run/repeat smoke |
| MCP | [router](../internal/api/router.go), [MCP task tools and resources](../internal/mcp/), [transactional write receipts](../internal/store/mcp_writes.go), [stdio bridge and install](../internal/cli/mcpcli.go) | [MCP unit tests](../internal/mcp/), [HTTP read/write](../internal/api/mcp_test.go), [real CLI and both-transport E2E](../internal/api/cli_mcp_e2e_test.go), [MCP guide](mcp.md) |
| Dashboard | [route tree](../web/src/main.tsx), [app shell](../web/src/components/app-shell.tsx), [API client](../web/src/api/client.ts), [query hooks](../web/src/api/hooks.ts), [module/navigation registry](../web/src/lib/modules.ts) | [Mock server](../web/mock/), [sample data](../web/src/sample/), [web tests](../web/tests/), [design check](../web/scripts/design-check.mjs) |
| UI foundations | [Pennant components](../web/src/components/pennant/), [Base UI wrappers](../web/src/components/ui/), [chart kit](../web/src/components/charts/), [tokens](../web/src/index.css), [layout CSS](../web/src/styles/pennant.css), [localization](../web/src/lib/i18n.tsx) | [Design system](design/system.md), [brand assets](../assets/) |
| Build inputs and ownership | [Go module](../go.mod), [frontend manifest](../web/package.json), [frontend lockfile](../web/pnpm-lock.yaml), [task runner](../justfile), [AGENTS.md](../AGENTS.md) | Go version/dependency graph, pinned frontend tooling, developer gates and agent rules |
| Distribution | [web embedding](../internal/webui/webui.go), [Dockerfile](../Dockerfile), [Compose](../docker-compose.yml), [Helm](../charts/crowsnest/), [release scripts](../scripts/) | [CI](../.github/workflows/ci.yml), [release](../.github/workflows/release.yml), [install](install.md), [restore](backup-restore.md) |

## Product areas

| Area and routes | Current code and remaining boundary | Design and acceptance |
|---|---|---|
| Login `/login`, setup `/setup`, users and `/settings` | `web/src/pages/{auth,settings}.tsx` uses auth/bootstrap, user, key and settings APIs. Accounts and global settings live in Postgres. | [Core architecture](architecture.md), [tenancy](platform/tenancy.md) |
| Home `/`, workspace/project switcher | [Overview](../web/src/pages/overview.tsx) requests each project's domains, monitors and uptime incidents. The [app shell](../web/src/components/app-shell.tsx) reads workspaces/projects and selects through the API. Verify reload, errors, cache invalidation and ordering across projects. Overview also contains sample platform panels. | [Tenancy](platform/tenancy.md), [Home behavior](platform/modules.md#home) |
| Domains `/domains`, `/domains/:name` | [Domain handler](../internal/api/domains.go) → [store](../internal/store/domains.go) → jobs → [domain worker](../internal/work/domain.go) → intel and tracking. DNS, registration, TLS, hosting, headers, SEO, links, screenshots, expiry and changes. | [Domain intelligence](architecture.md#domain-intelligence), [clean-room policy](porting.md) |
| Uptime `/monitors`, `/monitors/:id` | [Monitor handlers](../internal/api/monitors.go) and [probe dispatch](../internal/api/probes.go) → [store](../internal/store/monitors.go) and queue → checkers, probes and [monitor worker](../internal/work/monitor.go). Check history, rollups, retries, quorum, push heartbeats. | [Core architecture](architecture.md), [Kuma mapping](platform/migration.md#uptime-kuma) |
| Incidents `/incidents`, `/incidents/:id`, Calendar `/calendar` | API-backed uptime incidents, timeline notes, maintenance and expiry. `api/{incidents,maintenance,calendar}.go`. The unified incident engine and correlation arrive in v2.1. | [Incidents](platform/modules.md#incidents), [Sightline](platform/architecture.md#sightline) |
| Status pages `/status-pages`, `/status/:slug` | Project-scoped list and config read/write plus public API. Badges and ICS are separate public surfaces. | [Status and badge design](design/system.md#public-status-badges-and-email), [API contract](../api/openapi.yaml) |
| Alerts and on-call `/alerts` | Rules and channels use the API. `work/{notify,routing}.go` handles delivery/routing via `notify` including [Web Push](../internal/notify/webpush.go) and opt-in [Herald](../internal/notify/herald.go) (real browser/provider verification remains an owner gate). The rota and unified alert rules remain v2.1 work. | [Routing](architecture.md#notification-routing), [on-call](platform/modules.md#on-call) |
| Connections `/integrations`, import/export, config | Live Sources counters, spool status, ingest key management, generic JSON webhook mappings and Core links. API handles Kuma JSON import and CSV/JSON export. CLI handles supported Kuma and Beszel SQLite snapshots and YAML apply. | [Moving to crowsnest](platform/migration.md), [config as code](config-as-code.md), [MCP](mcp.md) |
| Events `/events` | [Event handlers](../internal/api/events.go), [ingest](../internal/api/ingest.go), [spooler](../internal/api/ingest_spool.go) and [event store](../internal/store/events.go) back scoped HTTP, PostHog, Segment and generic webhooks, with saved measures and per-project field roles. | [Current custom-events contract](platform/telemetry.md), [target protocols](platform/ingest.md) |
| Entities `/entities`, `/entities/:id` | Includes the [entity migration](../migrations/20261221100000_entities_and_changes.sql), [internal/entity](../internal/entity/), [entities API](../internal/api/entities.go), [crowsnest mark deploy](../cmd/crowsnest/mark.go), monitor change markers, [entities.tsx](../web/src/pages/entities.tsx), and [entity-detail.tsx](../web/src/pages/entity-detail.tsx). | [Entities and changes](../ROADMAP.md#entities-and-changes) |
| Metrics `/metrics`, Dashboards `/dashboards` | Metrics on `main`: [TSDB/PromQL](../internal/metrics/), [HTTP API](../internal/api/soundings.go), [worker](../internal/work/soundings.go) (with file/DNS/Docker scrape discovery), MCP `query_metrics`, `crowsnest import prometheus`, and [Explorer, Cardinality, Targets and Alerts](../web/src/pages/metrics.tsx). Browser `/metrics` serves the SPA shell; authenticated Prometheus exposition remains separate. Dashboards remain sample (v1.5). | [Metrics](platform/modules.md#metrics), [dashboards](platform/modules.md#dashboards) |
| Hosts `/hosts`, `/hosts/:id` | Live on `main`: [Hosts page](../web/src/pages/hosts.tsx) and [Host detail](../web/src/pages/host-detail.tsx) backed by [Hosts API](../internal/api/hosts.go), [Postgres store](../internal/store/hosts.go), [agent](../internal/agent/), Beszel v0.21.2 adoption (`internal/ingest/agentproto`), TSDB history, default host alert rules, and read-only Proxmox VE LXC discovery/polling (`internal/proxmox`, `internal/work/proxmox.go`, `/proxmox/connections`, `/proxmox/guests`). Proxmox power actions remain future work. | [Hosts](platform/modules.md#hosts), [Proxmox](platform/proxmox.md) |
| Issues `/issues`, Inbox `/inbox` | Live on `main`: Issues page reads the real error API for list, detail, workflow, DSN keys, and release health. Backend includes Sentry envelope/store/security receivers, scrubbed fsynced spool/drain worker, cron check-ins mapped to push monitors, `crowsnest_errors_total`, `sentry-cli` source-map upload/symbolication, error rules (`/api/v1/error-rules`), and MCP `list_issues`/`get_issue`. Inbox remains sample (v1.6). | [Issues](platform/modules.md#issues-errors), [Inbox](platform/inbox.md) |
| Services `/services`, Traces `/traces`, Logs `/logs` | Services reads real entity data via `useEntityDetails` with source-backed span topology arriving in v2.0. Traces and Logs remain sample screens awaiting optional ClickHouse writers (v2.0). | [Modules](platform/modules.md), [platform architecture](platform/architecture.md) |
| Analytics `/analytics`, Sessions `/sessions`, Flags | Analytics and Sessions are sample screens. PostHog custom capture exists earlier. The no-flags SDK handshake is distinct from the optional v2.3 flag evaluator. | [Product modules](platform/modules.md#analytics), [ingest](platform/ingest.md#posthog) |
| Fallback `*` | Dashboard handles unknown page routes. [dashboard.go](../internal/api/dashboard.go) separates API errors from SPA fallback. | [Dashboard handler tests](../internal/api/dashboard_test.go) |

## Migration chain

Read [migrations](../migrations/) in version order. [The provider](../migrations/migrations.go)
embeds the SQL. Preserve each version when transferring an existing slice.

| Versions | Schema and original owner |
|---|---|
| `20261219010000` through `20261219090000` | Base control plane, SEO, probes/quorum, subdomains, screenshots and expanded check types |
| `20261219181000`, `20261219190000`, `20261219200000`, `20261219210000` | Matrix channels, notification routing/escalation and OIDC |
| `20261220100000` | Custom events and deduplication |
| `20261220110000` through `20261220160000` | Kuma source IDs, tags/groups, channel links, pages, maintenance and history ledger |
| `20261220170000` and `20261220180000` | Beszel domain provenance and MCP write receipts |
| `20261220190000` and `20261220200000` | Workspace/project defaults, scoped columns, last project and API key project |
| `20261221100000` (integrated) | `entities`, `entity_links`, `change_events` tables and backfill from unarchived domains/monitors |
| `20261221110000` (integrated) | `ingest_keys`, `ingest_source_stats`, `saved_measures`, `event_field_roles`, `webhook_mappings`, `app_events.ingest_key_id`, and `webhook` source check |
| `20261222100000` (integrated) | `scrape_targets` and `metric_alert_rules` for Soundings (v1.2) |
| `20261223010000` | Core/v1.1 closeout: `herald` and `webpush` notification channel kinds, VAPID settings keys, `web_push_subscriptions`, and project-scoped `notification_routing_imports` |
| `20261224010000`-`20261224050000` | Hosts registrations, tokens, containers, and Proxmox tables; host liveness interval; per-series metric alert state; metric-only notification rule matcher; project scrape discoveries and generated target keys |
| `20261224060000` | Beszel v0.21.2 adoption: `hosts.beszel_token_hash` and `hosts.beszel_fingerprint` |
| `20261224070000` | Errors core (v1.4): `error_keys`, `issues`, `error_event_ids`, `issue_users`, monthly partitioned `error_events`, `releases`, `release_sessions`, and `release_artifacts` |
| `20261224090000` | Error alert rules (v1.4-5): `error_rules` (`new_issue`, `regression`, `frequency`, `crash_free`) |

All 36 migrations are integrated on `main`. [TestDB](../internal/testdb/testdb_test.go)
checks fresh migration round-trips; the [seeded tests](../internal/testdb/tenancy_test.go)
exercise populated upgrades.

## Ownership and extension points

- **Postgres.** Scope schema and data by project, workspace or an intentional
  global lifetime. See [the table and caller inventory](platform/tenancy.md).
  The internal audit `events` table and the custom-signal `app_events` table
  serve different paths.
- **Checks and notifications.** Preserve two matching observations for
  domain changes, retries/quorum for down state, and maintenance suppression
  of delivery independently of state. Follow the scheduler, queue, scoped
  worker, state write and delivery when changing either pipeline.
- **Signal infrastructure.** [Entities](../internal/entity/),
  [spool](../internal/spool/), [EventSpooler](../internal/api/ingest_spool.go),
  split `ingest`, [load test](../tools/loadtest/), and the
  [embedded TSDB](../internal/metrics/) are integrated. ClickHouse
  writers and query (`internal/telemetry`, `internal/query`) are v2.0 work.
  Follow [target code layout](platform/architecture.md#code-layout-target)
  as phases start.
- **Frontend.** Build directly in `web/` using shared Pennant components and
  chart primitives (`web/src/components/charts/`). Move a page to
  `web/src/modules/<area>/` when its feature needs the new boundary.
- **Original code.** Read the [clean-room policy](porting.md) and keep
  [NOTICE](../NOTICE) current for dependencies. Use the existing contract and
  official SDKs to prove protocol behavior.

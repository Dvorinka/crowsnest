# crowsnest roadmap

[Vision](docs/vision.md) defines the product. [Project map](docs/project-map.md)
shows the code and tests. [Development](docs/development.md) gives the quality
gates. [Handoff](HANDOFF.md) records unmerged progress, test results and the
next action.

## How to read this

- A checked box records an integrated capability with end-to-end evidence
  on `main`. Leave local implementations unchecked and use the queue below
  or the handoff to record their state. The roadmap alone is not release
  evidence. Verify the exact candidate revision.
- Part 1 is Core (v0.1 to v1.0). Part 2 is Platform (v1.1 to v3.0). Carry-over
  exits apply before calling v1.1 complete. Independent v1.1 groundwork can
  continue while a Core item waits on a provider, hardware or integration.
- A phase closes when all required items and real-install exit criteria
  pass. Optional v2.3 can be skipped. Product screens use plain names.

## Execution order

Start with the current checkout and next action in [HANDOFF.md](HANDOFF.md).
Finish the current phase's first ready slice, including its tests and
affected docs. A blocked item stays open with a concrete resume trigger.
Continue with the next independent ready item under the current scope.

| Order | Work to unblock | Deliverable and acceptance | Where to start |
|---|---|---|---|
| 1 | Integration baseline | Capture the exact coherent candidate and all prerequisite files. A clean candidate builds, migrates fresh and populated scratch Postgres, passes route parity, and regenerates the same client. Release and Git actions require applicable authorization. | [Handoff](HANDOFF.md), [development](docs/development.md#start-in-the-existing-checkout) |
| 2 | Finish Core carry-over | Close the supported importer and MCP evidence, split provider work, and test remaining accessibility criteria. Track Beszel host/agent inventories separately from existing SQLite domain and website support. | [Interop](#v05---interop), [stable](#v10---stable), [migration guide](docs/platform/migration.md) |
| 3 | Tighten tenancy and module transitions | Prove two-project behavior for switcher, Home, feature queries and mutating paths. Define fresh Core enablement and exercise enabled, disabled and missing module rows with distinct workspace data. Finish the store and worker inventory. | [Workspaces, projects and modules](#workspaces-projects-and-modules), [tenancy gaps](docs/platform/tenancy.md#remaining-inventory) |
| 4 | Complete the shared dashboard | Finish URL context, API-backed screens, brand rollout and chart accessibility. Keep sample branches clearly marked. | [Shell v2](#shell-v2), [chart kit](#chart-kit), [design](docs/design/system.md) |
| 5 | Establish the signal foundation | Land entity backfill and change markers. Implement durable spool, scoped keys, limits, counters and crash/replay evidence. The custom-events migration depends on that boundary and its own authorization. | [Entities and changes](#entities-and-changes), [ingest foundation](#ingest-foundation), [custom events](#custom-events) |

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
| v1.6 | Core incidents, v1.4 error linking and v1.1 entities | Inbox with Lite context, two intake types and a reply that reaches the customer |
| v2.0 | v1.1 spool/entities, v1.2 metrics, v1.4 errors | Optional ClickHouse, OTLP and Loki, traces/logs, cross-links, and clean fallback on Core |
| v2.1 | Core incidents/notifications and prior signal stores | Unified alerts, on-call and Sightline, with suppression and live correlation drill |
| v2.2 | v1.1 custom events, v2.0 ClickHouse and v2.1 rules | Product identity, analytics, replay, privacy/deletion and richer Inbox context |
| v2.3 (optional) | v2.2 project capture and identity | Flags/evaluation and experiment compatibility |
| v2.4 | Split roles, store adapters, and v2.0/v2.2 retention | Role failover, backup/restore, audit and data deletion across stores |
| v3.0 | All required phase exits | Tested upgrades, docs, accessibility, localization, capacity and a real 30-day deployment |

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
- [ ] Cloudflare CLI: `crowsnest cf zones|records|sync|sync-all|setup` publishes a domain's detected DNS records to Cloudflare via the Cloudflare API (`CLOUDFLARE_API_TOKEN`)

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
- [ ] Web Push: subscription consent, scoped storage, revoke/expire, delivery retry and local browser verification
- [ ] herald: confirm the provider contract and credentials, add an opt-in adapter and contract tests with a safe test target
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
- [ ] Carry unsupported Beszel `network_monitors` and host/system collections into v1.3 with a defined agent mapping and representative fixtures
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
- [ ] WCAG 2.2 AA for Core: verify keyboard, contrast, reflow, semantics and screen-reader behavior; track evidence by route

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
The two migration files are tracked on local `main`. Their dependencies
and the rest of the implementation still require coherent integration.

- [ ] Verify and land the default workspace/project schema, scoped backfill, memberships, module seeds and key-selector columns together with their migration dependencies
- [ ] Verify and land request resolution (user, workspace, project) with scoped reads, writes, jobs and public token/resource paths
- [ ] Close remaining store boundaries for monitor tags/groups, probe registration/dispatch, Kuma routing import markers, scoped event data and retention
- [ ] Land workspace/project management and project-module API. Verify project-bound keys and explicitly workspace-wide operator keys. Ingest requires a project-bound key.
- [ ] Define and test fresh Core and new-project module defaults. Document and enforce `module_disabled` in OpenAPI and apply module settings/retention through API, workers and ingest as applicable.
- [ ] Make switcher and module visibility respect selected scope, enabled state, errors and reload. Partition project query keys and prove isolation during in-flight requests.
- [ ] Finish Workspace Home with worst-first ordering, neutral disabled/empty/error states and safe per-project reads that preserve the selected project
- [ ] Add enabled/disabled cases and two-workspace tests for management, resources, public/token paths, jobs and ingest. Current coverage and gaps are in the [tenancy guide](docs/platform/tenancy.md#verification).

### Shell v2

- [ ] Sidebar: groups, pennant tails with counts, on-watch card, inset main panel, mobile menu, hides disabled modules
- [ ] Top bar: search and command palette, environment, time range, live toggle
- [ ] Global context in the URL (range, environment, entity), honoured by every page
- [ ] `web/src/modules/<area>/` layout; existing pages move as they are restyled
- [ ] Every existing page on the new shell with skeleton, empty, error and filled states
- [ ] Overview v1: layer chart with the mast at now (edge first, a lane per module as it ships), incidents, runs out next, services table

### Chart kit

- [ ] `web/src/components/charts/`: line, area, bars, strips, sparkline, histogram, horizon lane
- [ ] Crosshair and per-mark tooltips, table view per chart, deploy markers, alert cursor
- [ ] Existing response-time chart and uptime strips moved onto the kit
- [ ] Palette from the design system, validated in both themes

### Entities and changes

- [ ] `entities` and `entity_links` tables, `internal/entity` with LRU and debounced upsert
- [ ] Backfill from domains and monitors (`checks`, `serves` links)
- [ ] Entity page: every signal known for one entity
- [ ] Change events: deploy markers via API and `crowsnest mark deploy`, config applies, confirmed DNS changes
- [ ] Deploy markers on every time chart

### Custom events

The [current contract](docs/platform/telemetry.md) has native HTTP, PostHog
and Segment receivers, a Postgres store and a measure screen in the checkout.
Confirm that integrated baseline first. The scoped receiver and spool changes
require the ingest foundation below. See [handoff](HANDOFF.md) for lane scope.

- [ ] `app_events` table, retention sweep, `events:read` and `events:write` scopes
- [ ] PostHog capture (`/ingest/posthog/*`, gzip, base64, form), empty flag/recording SDK handshake, dedupe by UUID
- [ ] Segment Tracking API (`/ingest/segment/v1/*`), Basic auth or `writeKey`
- [ ] `POST /api/v1/events`, `GET /api/v1/events`, `/events/schema`, `/events/query` in the OpenAPI spec
- [ ] Measures: count, unique, sum, avg, min, max, p50, p95, p99; dotted paths; split with Other; filters
- [ ] `/events` screen: sentence question, answer, chart, split drill-down, properties, live stream, connect snippets, test event
- [ ] Personal-looking values hidden in examples and when read back
- [ ] Scope native/events SDK writes, reads, dedupe and retention to the resolved project/module and route writes through the spool
- [ ] Saved measures and per-project field roles (personal, money, duration)
- [ ] Generic JSON webhook with a field mapping
- [ ] Contract tests against posthog-node and @segment/analytics-node

### Ingest foundation

- [ ] `CROWSNEST_ROLES` and separate `ingest` entry point; verify Core still boots and legacy receivers remain compatible during migration
- [ ] `ingest_keys` with per-protocol scopes, rate limits, rotation
- [ ] `internal/spool`: segment files, fsync per batch, drain, back-pressure, own metrics
- [ ] Sources page: cards, keys, per-source accepted and dropped counts with reasons
- [ ] Verify the ingest gate shares the project/module policy from the tenancy slice
- [ ] `/api/push/{token}` alias so Uptime Kuma push URLs work with a host change
- [ ] Ingest load-test harness (Go) in `tools/loadtest`

Exit criteria

- New brand live in both themes; WCAG 2.2 AA holds on the new shell.
- Entity graph populated from existing data with no manual steps.
- Spool crash test: `kill -9` during writes loses no acknowledged batch.
- Core idle RSS still under 200 MB.

## v1.2 - Soundings (metrics)

Replaces the Prometheus server for a small team and gives every later
module PromQL.

- [ ] `internal/metrics`: embedded Prometheus TSDB, retention, size cap, per-metric series limit, dropped-series counter
- [ ] Remote write 1.0 receiver; remote write 2.0 receiver
- [ ] OTLP/HTTP metrics receiver (sums, gauges, histograms, delta to cumulative)
- [ ] Prometheus HTTP API: `query`, `query_range`, `series`, `labels`, `label/{name}/values`, `metadata`
- [ ] Grafana Prometheus data source works against crowsnest (contract test)
- [ ] Built-in scraper: static, file, DNS and Docker service discovery; relabeling; targets page
- [ ] Internal series: check duration and up, job queue, ingest and spool metrics
- [ ] Explorer: metric browser, PromQL editor with label autocomplete, graph and table, compare to last week. Preserve the existing Prometheus scrape route and test direct navigation to the explorer on the embedded build.
- [ ] Cardinality page: top metrics and labels by series
- [ ] `promql` alert rules on the existing routing and channels (interim until v2.1)
- [ ] Import: Prometheus rule files, Alertmanager receivers and routes, scrape configs
- [ ] Prometheus TSDB block copy verified, or `promtool` backfill documented
- [ ] Remote store mode: `CROWSNEST_METRICS_REMOTE_WRITE_URL` and `CROWSNEST_METRICS_QUERY_URL`
- [ ] MCP read tool: `query_metrics`
- [ ] Metrics in backup and restore docs (TSDB snapshot)

Exit criteria

- Grafana pointed at crowsnest renders the node_exporter full dashboard.
- A PromQL rule pages through an existing channel.
- Measured: active series and samples per second on a 4-core node, published.

## v1.3 - Engine room (hosts)

Replaces beszel and node_exporter dashboards.

- [ ] `crowsnest agent` subcommand; `crowsnest probe` kept as an alias for `agent --checks-only`
- [ ] Collectors ported from beszel: CPU (per core, steal, IO wait), load, memory, swap, disks (usage, IOPS, latency), network, temperatures
- [ ] GPUs (NVIDIA, AMD, Intel), SMART, battery
- [ ] Docker and Podman containers: CPU, memory, network, block IO, restarts, health, image, labels
- [ ] Transport: outbound WebSocket, CBOR frames, per-host token, buffer and replay, reconnect with jitter
- [ ] Local checks inside the agent (today's probe behaviour, regional quorum unchanged)
- [ ] StatsD and DogStatsD listener
- [ ] Scrape local Prometheus targets and forward
- [ ] Host and container entities, `runs_on` links, services linked by labels
- [ ] Hosts grid, host detail, containers table, add host flow with copyable command
- [ ] Default rules: CPU, memory, disk full within N hours (`predict_linear`), host silent
- [ ] Beszel adoption: agent protocol adapter, hub import (systems, thresholds, users), and a safe mapping for fork `network_monitors`
- [ ] Packages: agent image, static binaries (linux amd64, arm64, armv7), systemd unit, install script
- [ ] Agent builds for Windows, macOS and FreeBSD
- [ ] Hosts lane on the overview

Exit criteria

- 50 hosts on one Core install within the budget.
- A beszel fleet moves without reinstalling agents.
- Agent under 30 MB RSS and 1% of one core at a 10 s interval, measured.

### Proxmox VE follow-up

- [ ] Read-only connection, LXC discovery, detailed resource metrics, and Hosts UI
- [ ] Opt-in power actions, role checks and task history for approved guests
- [ ] Verify on an authorized cluster, including guest migrations and permission boundaries

See the [Proxmox VE integration plan](docs/platform/proxmox.md) for staging,
API contracts and acceptance tests.

## v1.4 - Flares (errors)

Replaces Sentry for errors and release health, and Rustrak.

- [ ] Issue projects with DSN keys bound to existing projects; SDK setup snippets per platform
- [ ] Envelope and store endpoints; items: event, transaction, attachment, session, sessions, client_report, check_in, user_report
- [ ] Two-phase ingest through the spool
- [ ] Grouping v1 (fingerprint, stack frames, exception, message), versioned
- [ ] `issues`, `error_events` (monthly partitions), retention
- [ ] Issue list and detail: stack trace with source context, breadcrumbs, tags, events, linked host
- [ ] Workflow: resolve, resolve in next release, ignore until, regress, assign
- [ ] Releases and release health (crash-free sessions and users)
- [ ] Source map upload compatible with `sentry-cli` (artifact bundles, debug ids); JS symbolication
- [ ] Spike protection and PII scrubbing defaults
- [ ] `errors` rules: new issue, regression, frequency, crash-free rate
- [ ] Error rate per service as TSDB series
- [ ] Cron check-ins mapped to push monitors
- [ ] Contract tests with sentry-go, @sentry/browser, @sentry/node, sentry-python
- [ ] MCP read tools: `list_issues`, `get_issue`

Exit criteria

- A real app moves from Sentry by changing the DSN, with no code change.
- Grouping matches the agreed fixture suite.
- Errors per second measured and published.

## v1.5 - Charts (dashboards)

Replaces Grafana for the common case.

- [ ] `dashboards` and `panels`; `dashboards:` in config as code
- [ ] Board grid with drag and resize, sections, view mode for TVs
- [ ] Panels: line, area, bars, stat, gauge, table, heatmap, text
- [ ] Variables: query (`label_values`), custom, interval, constant, entity
- [ ] Grafana JSON import (folder export and HTTP API); unsupported panels become note panels with the original JSON
- [ ] Built-in boards: host, containers, node_exporter, Go runtime, Postgres exporter
- [ ] Annotations: deploys and incidents on every panel
- [ ] Share link and read-only TV link

Exit criteria

- node_exporter full and two real team dashboards import and render
  without manual fixes.

## v1.6 - Inbox (customer reports and support)

Customers become a signal. Spec: `docs/platform/inbox.md`.

- [ ] `customers`, `conversations`, `messages`, `routing_rules`, `reply_targets`; config as code for rules and targets
- [ ] Intake: browser snippet report button, Sentry feedback envelopes, API, email (IMAP poll and inbound webhook)
- [ ] Pipeline jobs: normalise, identify, context (Lite: what the snippet sent), link to issues by fingerprint and to the open incident, route, notify
- [ ] Reply and resolve targets with business hours; misses appear on Home and can alert
- [ ] Replies go back through the customer's channel (email, snippet)
- [ ] Closing the loop: prepared reply when a linked issue ships or a linked incident resolves
- [ ] `web/src/pages/inbox.tsx` on the API (today it renders sample data)
- [ ] Full shape: context from ClickHouse wide events (session, failed requests, traces, console errors) once v2.0 and v2.2 land

Exit criteria

- A Sentry feedback widget report and an email to the project address both
  arrive, are linked to the right issue, routed to the right person, and
  the customer receives the fix notice from the same thread.

## v2.0 - Telemetry plane (traces and logs)

Adds ClickHouse as an optional store. Replaces Maple, Jaeger, Tempo and
Loki.

- [ ] `CROWSNEST_CLICKHOUSE_URL`; ClickHouse migrations in `crowsnest migrate`
- [ ] Compose profile `full`, Helm values, install docs for the Full shape
- [ ] `internal/telemetry` batch writers draining the spool
- [ ] `otel_traces` and `otel_logs` on the OTel exporter schema plus entity ids; TTLs
- [ ] OTLP/HTTP traces and logs receivers (protobuf and JSON, gzip)
- [ ] GenAI semantic conventions (`gen_ai.usage.*`, `gen_ai.provider.name`, `gen_ai.request.model`) also land as custom events, so LLM usage is measurable on `/events`
- [ ] Sentry transactions converted to spans
- [ ] Span metrics view and `crowsnest_span_*` series in the TSDB
- [ ] Service entities and `calls` links from spans
- [ ] `internal/query` search syntax to parameterised SQL, with fuzz tests
- [ ] Traces: services list and detail, trace search with duration histogram, waterfall, span detail
- [ ] Logs: search with facets, volume by level, detail, live tail over SSE
- [ ] Loki push receiver; syslog listener (off by default)
- [ ] Agent log tail: Docker, files, journald
- [ ] `query` rules: counts and absence
- [ ] Links between traces, logs and errors by trace id
- [ ] Read-only SQL console for owner and admin, audit-logged
- [ ] Retention and size per store shown in Settings
- [ ] UI explains hidden modules when ClickHouse is absent
- [ ] ClickHouse test harness (`-tags=chtest`) in CI
- [ ] Contract tests: OTel Go SDK, OTel Collector `otlphttp`, Alloy and Promtail Loki push

Exit criteria

- A multi-service OTel demo app shows linked traces, logs and errors.
- Maple or Jaeger replaced in a real install.
- Spans and log lines per second measured and published.

## v2.1 - Sightline (alerting, incidents, on-call)

One rule engine, grouped incidents, on-call, and the correlation view.

- [ ] `internal/alerting`: kinds `promql`, `query`, `errors`, `uptime`, `domain`, `product`
- [ ] Uptime and domain logic moved into the engine with no behaviour change (golden tests)
- [ ] `alert_rules`, `alerts`; rule editor with a 24-hour would-have-fired preview
- [ ] Grouping into incidents by entity distance (two hops) and a ten-minute window
- [ ] Silences; maintenance suppresses notifications, never state
- [ ] Dependency suppression: a silent host hides its services' alerts
- [ ] `internal/oncall`: schedules, layers, overrides, escalation policies, iCal per person
- [ ] Acknowledge from email, push, Telegram and Slack links; repeat until acknowledged
- [ ] Incident page v2: responders, timeline, notes, status page updates
- [ ] `internal/sightline`: baselines, onset detection, layer ordering, change attribution, ruled-out layers
- [ ] Layers: changes, edge, hosts, metrics, errors; traces and logs when ClickHouse is present
- [ ] Summary sentence from templates, deterministic, English and Czech
- [ ] Fixture series and golden tests for Sightline
- [ ] PagerDuty and Opsgenie schedule import
- [ ] MCP: `get_incident`, `get_sightline`; safe writes `acknowledge`, `resolve`
- [ ] Overview: incidents with their summary sentence, on watch now and next

Exit criteria

- In the fixture suite and in a live drill (a bad deploy causing database
  IO wait), Sightline names the right first layer and change.
- One incident produces one page per escalation step, not one per alert.

## v2.2 - Tides and Spyglass (analytics and replays)

Replaces PostHog analytics and replay, and Rybbit.

- [ ] Project keys for analytics
- [ ] Capture endpoints at the root paths too, plus lz64 (the `/ingest/posthog` capture into Postgres lands in v1.1 with custom events)
- [ ] `/decide` and `/flags` with recording settings; posthog-js bundle served
- [ ] `events`, `persons`, `person_distinct_ids`; identify, alias, `$set`, `$set_once`, groups
- [ ] Cookie-less first-party pageview script
- [ ] Web overview, trends, funnels, retention, persons
- [ ] Web vitals as metrics and as a Sightline product layer
- [ ] `$exception` events into errors
- [ ] `product` rules: traffic drop, conversion drop, vitals regression
- [ ] Replays: `/s/` ingest, blob chunks, session index, list, rrweb player, error and rage-click markers
- [ ] Replay links from issues, funnels and incidents
- [ ] Privacy: mask by default, sampling, minimum duration, deletion by distinct id
- [ ] PostHog batch export import
- [ ] Contract tests: posthog-js (jsdom), posthog-node, posthog-python

Exit criteria

- A site switched by `api_host` keeps analytics and replays working.
- PostHog or Rybbit removed from a real install.

## v2.3 - Pennants (flags), optional

- [ ] Boolean and multivariate flags, percentage rollout, property conditions, environments
- [ ] Values from `/decide` and `/flags`; local evaluation payload for server SDKs
- [ ] Flag changes as Sightline change markers
- [ ] Experiments: goal metric, exposures, sequential test results
- [ ] PostHog flag import

Exit criteria

- posthog-js and posthog-node evaluate flags from crowsnest the same as
  the fixtures. Skipping this phase never blocks v3.0.

## v2.4 - Scale and governance

- [ ] Split shape tested: N ingest, N worker, one metrics owner; Helm values
- [ ] `serve` behind a load balancer when metrics are remote
- [ ] S3 blob storage for replays, source maps and attachments
- [ ] ClickHouse cluster support (replicated and distributed tables)
- [ ] Remote metrics mode tested with VictoriaMetrics and Mimir
- [ ] Deletion requests across Postgres, ClickHouse, TSDB and blobs
- [ ] Audit log for every admin action, including the SQL console
- [ ] Backup and restore covering TSDB snapshots and ClickHouse backups
- [ ] Load-test numbers per role published with hardware

Exit criteria

- A split install loses any one ingest or worker node without losing
  acknowledged data.

## v3.0 - Stable platform

- [ ] API stability promise covers platform endpoints; supported ingest protocol versions listed
- [ ] Upgrade tested from v1.0 Core to v3.0 Full
- [ ] Install docs per shape; every migration guide tested end to end
- [ ] WCAG 2.2 AA in every module
- [ ] English and Czech in every module
- [ ] Fuzzing for every ingest decoder; external security review of ingest paths
- [ ] Budgets in `docs/platform/architecture.md` met and published

Exit criteria

- One team runs v3.0 as its only monitoring stack for 30 days.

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

- Check results: keep Postgres rollups, or write them only to the TSDB from v1.2?
- Built-in ACME for status page custom domains vs. documenting a reverse proxy.
- Domain pricing and availability lookups: worth it without a paid API?
- Error events at high volume: stay in Postgres, or move to ClickHouse when it is present?
- OTLP over gRPC on by default, or HTTP only?
- Kubernetes: agent DaemonSet with kube-state metrics, or recommend the OTel Collector?
- Continuous profiling (pprof, Pyroscope protocol) as a module after v3.0?
- Name collision with `mainsail-crew/crowsnest`: keep, or rename before v2.0 marketing?

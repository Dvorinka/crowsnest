# Modules

One section per product area. Each says what the area answers, which tools it
replaces, its data, its screens, what ships first (MVP) and what comes later.
Phase numbers point at `ROADMAP.md`.

Every module has one plain name, used in the interface and in issue labels.
Codenames survive only as roadmap phase titles (v1.2 Soundings, v2.1
Sightline and so on); Sightline also names the correlation view on an
incident.

The table distinguishes `main`, the in-progress Hosts candidate and
planned modules. The detailed sections describe target behavior where
the table says sample or candidate. Projects have module switches.
[Tenancy](tenancy.md#api) describes current enforcement. The Core incidents
API follows Uptime enablement today. The shared incident and on-call engine
is v2.1 work.

| Module | Nav group | Screen in `web/` | Phase | Web today | Needs ClickHouse |
|---|---|---|---|---|---|
| Home | - | `/` | v1.1 | Real project/domain/monitor/incident data and sample platform panels | No |
| Inbox | Respond | `/inbox` | v1.6 | Real conversations, email webhook, optional IMAP poll, snippet, feedback, replies, outbox, misses lane and config-as-code rules | No |
| Issues (errors) | Respond | `/issues` | v1.4 | Real issue list/detail, workflow, DSN setup, SDK snippets, release health, source-map symbolication, attachments and error-rule editor UI | No |
| Incidents | Respond | `/incidents`, `/incidents/:id` | shipped, correlation v2.1 (branch) | Real data with Sightline root-cause card, ruled-out layers, Acknowledge and Resolve | No |
| Services | Monitor | `/services` | v2.0 (from traces) | Real interactive service map (from ClickHouse spans when enabled) plus Postgres services table | Yes (graph) |
| Uptime | Monitor | `/monitors` | shipped | Real data | No |
| Domains | Monitor | `/domains` | shipped | Real data | No |
| Hosts | Monitor | `/hosts` | v1.3 | Hosts, enrollment, containers, TSDB history, default rules, detail page, optional agent log tail and Proxmox LXC filter/panel/actions (real-cluster verification pending) | No |
| Calendar | Monitor | `/calendar` | shipped | Real data | No |
| Logs | Explore | `/logs` | v2.0 | Real search, facets, 60-bin level histogram, SSE live tail, query rules and SQL console when ClickHouse is configured | Yes |
| Traces | Explore | `/traces` | v2.0 | Real search, duration histogram, virtualized waterfall/diagram/table views, span identity catalog and linked issues/logs when ClickHouse is configured | Yes |
| Metrics | Explore | `/metrics` | v1.2 | Real Explorer, Cardinality, Targets and Alerts when enabled | No |
| Dashboards | Explore | `/dashboards` | v1.5 | Real CRUD, builtins, Grafana import, public TV shares and config-as-code | No |
| Events (custom telemetry) | Explore | `/events` | v1.1 | Current Postgres API, see [custom events](telemetry.md) | No |
| Sessions (replays, web vitals) | Product | `/sessions` | v2.2 | Real replay index, sandboxed rrweb snapshot player with error/rage-click markers and Web Vitals from `/s/` + `$web_vitals` | Yes |
| Analytics | Product | `/analytics` | v2.2 | Real web overview, trends, funnels, retention and person profiles with deletion | Yes |
| Flags | Product | - | v2.3 | - | Yes |
| Status pages | Share | `/status-pages`, `/status/:slug` | Core | Real project-scoped list and slug-based API | No |
| Alerts and on-call | Footer | `/alerts` | rules shipped, v2.1 on branch | Real routing map, on-call schedules/overrides/iCal/import, escalation policies, active silences and query rules | No |
| Integrations | Footer | `/integrations` | receivers per module | Real endpoints, receivers listed with phase | No |

## One home for every thing

Each kind of thing is created, edited and closed in exactly one screen.
Every other screen links to it.

| Thing | Home | Linked from |
|---|---|---|
| Customer conversation | Inbox | Issues (reports count), Sessions, Home |
| Bug (grouped error) | Issues | Inbox, Sessions, Services, Traces |
| Outage | Incidents | Home, Uptime, Status pages, Inbox |
| Uptime check | Uptime | Services, Incidents, Status pages, Integrations (push URL) |
| Alert rule and channel | Alerts and on-call | Settings (pointer only) |
| Status page | Status pages | Incidents |
| Web vitals | Sessions | Analytics (pointer only) |
| API token | Settings, API tab | Integrations, Events |
| Custom event and its properties | Events | Integrations, Analytics (funnels over the same events, v2.2) |
| Module switch | Settings, Modules tab | - |

## Shared building blocks

Every module is built from the same parts. Build them once, in v1.1.

- **Entities** (`internal/entity`): services, hosts, containers, domains,
  monitors, releases, environments and the links between them. Every page can
  filter by entity; every entity has a page that lists its signals across
  modules.
- **Global context**: environment, time range and entity live in the URL and
  the top bar. Changing the range on one page keeps it on the next.
- **Chart kit** (`web/src/components/charts`, one export): line, area,
  stacked layer, bars, heatmap, uptime strips and histogram. Keyboard scrubbing,
  crosshair/shared-clock tooltips, a table view per chart, deploy/change
  markers and alert cursor.
- **Search syntax** (`internal/query`): one grammar for logs, traces, saved
  views, alert rules and MCP.
- **Saved views**: any filtered list can be saved, shared by link, pinned to
  the rail or a dashboard.
- **Alert rule kinds**: each module contributes one rule kind to the shared
  engine instead of its own alerting.
- **Module switch**: Settings stores per-project switches through the API.
  Gated routes return `403 module_disabled` (including missing module rows);
  gated metrics ingest returns `202` and counts drops. Custom Events is
  always on in the dashboard. This is not universal backend enforcement:
  see [the caller inventory](tenancy.md#remaining-inventory).

## Home

**Answers:** is anything wrong right now, and where?

- **Replaces:** the home screens of every tool above, Datadog's service list.
- **Data:** read-only roll-up of alerts, incidents, checks, hosts, services,
  issues, expiries and on-call.
- **Screens:** horizon chart (one lane per layer: edge, hosts, services,
  product) over the selected range with deploy markers; open incidents with
  their Sightline summary sentence; "Runs out next" (domains, certificates,
  disks filling, error budgets); who is on watch now and next; services table
  with p95, error rate and sparklines.
- **MVP (v1.1):** edge horizon lane, incidents, runs out next, and a services
  table fed by uptime monitors. The real Hosts lane follows v1.3.
- **Later:** service lanes from span metrics, product lane from analytics,
  personal view (my services, my on-call).

## Domains, Uptime, Status pages

**Answers:** will the name, certificate and site keep working, and do they
answer from every region?

- **Replaces:** domainstack, Uptime Kuma, Statuspage, Better Stack uptime.
- **Data:** existing Postgres tables. Gains entity links: domain `serves`
  service, monitor `checks` domain or service.
- **Screens:** unchanged in function; restyled to the new system in v1.1.
  Domain detail gains "Services behind this domain" and recent incidents.
- **MVP:** shipped in v1.0.
- **Later:** check results also written to the TSDB as
  `crowsnest_check_*` series (v1.2) so dashboards and PromQL rules can use
  them; synthetic browser flows (multi-step, Playwright-based, optional
  worker image).

## Hosts

**Answers:** are the machines and containers healthy, and which one is
running out of something?

The candidate manages scoped host registration, one-line agent enrollment,
per-host token rotation, container inventory and live heartbeats; the host page
shows real status and reported facts with null gaps rather than invented
history. Agent host/container TSDB series and reliability fixes are in place
(A4a partial); default alert rules, host detail and real-hardware verification
remain pending. See [candidate blockers](../../HANDOFF.md#next-executable-action).

- **Replaces:** beszel, node_exporter + cAdvisor dashboards, Datadog
  Infrastructure, Netdata for the common case.
- **Data:** agent host and container samples go to the TSDB (`node_*` names
  where standard, `crowsnest_host_*`/`crowsnest_container_*` otherwise), with
  forwarded StatsD and local scrape frames accepted through the same
  project-scoped write path and series caps. Agent scrape targets come from
  `CROWSNEST_AGENT_SCRAPE_TARGETS`; containers not seen for three intervals
  expire. Host and container entities live in Postgres; SMART and inventory
  facts are entity attributes.
- **Ingest:** agent WebSocket; beszel agent adapter during migration.
- **Screens:** host grid (status light, CPU, memory, disk, network
  sparklines, IO wait warning); host detail (all collectors, top
  containers, disks and SMART, temperatures, GPUs, linked services and
  checks); containers table (state, restarts, CPU, memory, image, health);
  add host (one copy-paste `CROWSNEST_SERVER=... CROWSNEST_AGENT_TOKEN=...
  crowsnest agent` command with a scoped token; a Docker or install script
  follows once an image is published in A4d).
- **MVP (v1.3):** host grid, host detail, containers table, agent install,
  default threshold rules (CPU, memory, disk full in N hours, host down).
- **Later:** process list, systemd units, Kubernetes node and pod view
  through the agent DaemonSet, and a TrueNAS API adapter. The
  [Proxmox VE integration](proxmox.md) adds direct LXC inventory and metrics
  first, then optional scoped operator controls.

## Metrics

**Answers:** what did any number do, and can I alert on it?

The TSDB and Explorer are integrated. File/DNS/Docker discovery is not
wired to runtime targets; agent metrics and real-install verification are
still open. See [v1.2 closeout](../completion-plan.md#a3-finish-v12-metrics).

- **Replaces:** Prometheus server, Alertmanager rule files, VictoriaMetrics
  single node, Datadog Metrics.
- **Data:** embedded Prometheus TSDB owned by `serve`, or a shared remote
  store. Sources: remote write, OTLP metrics, built-in scraper, agent, internal
  series. The serving role runs scrape, metric-alert and self-metric loops even
  with `--no-worker`; `ingest` rejects metric writes with `503` and a logged
  reason unless remote metrics are configured. Per-project discovery configs
  (`/metrics/discoveries`) refresh file, DNS and Docker targets in the scrape
  loop with relabeling and bounded parallel scrapes; file and Docker paths
  stay disabled unless the operator allow-lists them, and DNS answers go
  through safenet.
- **Screens:** explorer (metric browser with label autocomplete, PromQL
  editor with syntax help, graph and table, compare to last week); targets
  (scrape status, last error, duration); cardinality (top metrics and labels
  by series count, dropped series).
- **MVP (v1.2):** remote write in, PromQL API out, explorer, targets, metric
  rules in the alert engine (with existing notification routing until v2.1).
- **Later:** recording rules, downsampling for long retention, native
  histogram heatmaps, exemplar links to traces.

## Dashboards

**Answers:** show me the numbers my team agreed to watch.

- **Replaces:** Grafana for the common case (Prometheus panels, variables,
  shared boards).
- **Data:** `dashboards` and `panels` in Postgres. Panels query PromQL, the
  search syntax (logs/traces counts), analytics queries or SQL (admin).
- **Screens:** board grid with drag and resize; panel editor (query, chart
  type, units, thresholds, legend); variables (label values, custom lists,
  entity); time and environment from global context; view mode for TVs.
- **Import:** Grafana dashboard JSON (Prometheus panels: time series, stat,
  gauge, bar gauge, table, heatmap; template variables; rows). Unsupported
  panels import as a note with the original JSON attached. Prometheus rule
  files import into alert rules.
- **MVP (v1.5):** boards, PromQL panels (line, area, bars, stat, table),
  variables, Grafana import for those panel types, config as code
  (`dashboards:` in `crowsnest.yaml`).
- **Later:** logs and trace panels (v2.0), analytics panels (v2.2), public
  read-only board links, annotations from any query.

## Inbox

**Answers:** what are customers telling us, and which of it is one bug?

- **Replaces:** a helpdesk inbox for product issues (Plain, Pylon, the
  support side of Intercom), Jam-style bug report links, Sentry user
  feedback.
- **Data:** customers, conversations, messages, a context snapshot per
  report (Lite: what the snippet sent; Full: bounded ClickHouse logs and
  traces from the five minutes before the report, issues and recent
  product events), routing rules and reply targets. Full model in
  `docs/platform/inbox.md`.
- **Screens:** three panes. Queue (all, mine, unassigned, reply targets);
  thread with system events and canned replies; context with the customer,
  "what they saw" as a session track, and the linked issue and incident.
- **MVP (v1.6):** browser snippet and Sentry feedback intake, email in,
  automatic links to issues and incidents, rule-based assignment, reply by
  email, close the loop when the issue ships or the incident resolves.
- **Later:** chat widget, Slack and helpdesk bridges, surveys from PostHog.

## Issues (errors)

**Answers:** what broke in the code, since which release, for how many users?

- **Replaces:** Sentry (self-hosted or SaaS) for errors and release health,
  Rustrak, GlitchTip, Bugsink.
- **Data:** `projects`, `issues`, `error_events` (monthly partitions),
  `releases` in Postgres; attachments and source maps in blob storage.
- **Ingest:** Sentry envelope and store endpoints; PostHog `$exception`
  events; OTel span events with `exception.*` attributes (v2.0).
- **Screens:** issue list (title, culprit, events, users, sparkline,
  first/last seen, release, assignee; filters by status, environment,
  release, level, search); issue detail (stack trace with in-app frames
  expanded and source context, breadcrumbs, tags distribution, linked
  trace, linked replay, linked host, events list, similar issues); releases
  (adoption, crash-free sessions and users, new issues per release, deploy
  marker); project setup (DSN, SDK snippets per platform).
- **Rules:** new issue, regression, volume over N in M minutes, crash-free
  rate under X, issue assigned to me.
- **MVP (v1.4):** envelope ingest for events and transactions-as-metrics,
  grouping, issue list and detail, resolve/ignore/regress, releases, source
  map upload, rules.
- **Later:** merge and split issues, ownership rules (path or tag to
  person), suspect commits from a Git provider (optional adapter), user
  feedback widget support, minidumps.

## Traces and Services

**Answers:** which hop of a request was slow or failed?

- **Replaces:** Maple, Jaeger, Grafana Tempo, Datadog APM, Sentry
  performance and Loglane traces.
- **Data:** ClickHouse `otel_traces`; `span_metrics_1m` and
  `dependency_metrics_1m` views; service and dependency entities plus
  `calls` links derived from parent/child spans across services.
- **Ingest:** OTLP/HTTP traces; Sentry transactions converted to spans.
- **Screens:** service list (requests, p50/p95/p99, error rate, Apdex);
  service detail (routes, dependencies, slowest traces, error spans); trace
  search (search syntax, duration histogram with brushing); trace view
  (identity-rich waterfall with product, language and type marks, self
  time, critical path, collapsed repeated groups, per-trace service
  diagram, span attributes, events, links to logs by trace id, error issue,
  host); service map (service, database, queue, RPC and external HTTP
  nodes with RED health, traffic-weighted edges, focus neighbourhoods,
  inspector, share URL and export).
- **MVP (v2.0):** OTLP ingest, trace search, identity-rich waterfall and
  diagram, span metrics, service list and detail, service map.
- **Later:** tail-based sampling policy at ingest, trace comparison,
  database query grouping (normalised statements).

## Logs

**Answers:** what did the system say at that moment?

- **Replaces:** Loki, Graylog for the common case, Datadog Logs, Dozzle for
  container logs and Loglane logs.
- **Data:** ClickHouse `otel_logs`.
- **Ingest:** OTLP logs, Loki push, syslog, agent tail (Docker, files,
  journald), Sentry `log` items.
- **Screens:** search (syntax with autocomplete, facets for service,
  level, host, container, environment; volume chart by level; results with
  match highlighting); live tail (SSE, pause, follow); log detail (all
  attributes, jump to trace, surrounding lines from the same source);
  patterns (lines grouped by template with counts and first seen).
- **Rules:** query count over threshold, new pattern appears, absence
  (no logs from source for N minutes).
- **MVP (v2.0):** ingest paths, search, facets, volume chart, detail, live
  tail, count rules.
- **Later:** patterns, derived metrics from log queries into the TSDB,
  archive to S3 with rehydration.

## Events

**Answers:** what is my app doing, in the terms my app uses?

- **Data:** Postgres `app_events` (name, time, distinct id, free-form JSON
  properties, source, sending key). Contract in `docs/platform/telemetry.md`.
- **Ingest:** PostHog capture and root endpoints (`/capture`, `/e/`,
  `/batch`), Segment Tracking API, `POST /api/v1/events` and the
  cookie-less first-party `/script.js`, each app with its own
  `events:write` key. `$exception` routes to Issues and `$web_vitals`
  routes to the TSDB, Sightline and analytics.
- **Screen:** the question as a sentence (measure, property, event, split,
  filters) with the answer in words, a chart and a ranked split you can
  drill into; the properties each event carries; the live stream; how to
  connect.
- **Later:** saved measures and per-project field roles (v1.1), dashboard
  panels (v1.5), alert rules on a measure (v2.1), ClickHouse storage for
  high volume (v2.2, same API).

## Analytics

Funnels, retention and persons over the same events Events receives; it
does not add a second way in.

**Answers:** what are people doing in the product, and did the incident
cost us?

- **Replaces:** PostHog product analytics and web analytics, Rybbit,
  Plausible and Umami for teams that want product depth.
- **Data:** ClickHouse `product_events`, `persons`, `person_distinct_ids`;
  root capture endpoints (`/capture`, `/e/`, `/batch`) plus existing
  `/ingest/posthog`, `lz64`, and a cookie-less first-party pageview script.
- **Screens:** web overview (visitors, pageviews, sessions, bounce, top
  pages, referrers, countries, devices, web vitals); trends (event with
  breakdown); funnels (ordered steps, conversion and drop-off); retention
  (cohort heatmap); persons (properties, event history, errors, replay
  sessions, delete distinct ID).
- **MVP (branch):** capture, identity (`identify`/`$set`/`$set_once`/alias),
  web overview, trends, funnels, retention, persons, web vitals, product
  rules (traffic drop, conversion drop, vitals regression), and deletion
  across ClickHouse, replay blobs and Postgres events shipped in Wave 2.
- **Later:** paths, stickiness, cohorts as filters, group analytics,
  annotations, scheduled reports by email.

## Sessions (replays and web vitals)

**Answers:** what did the person actually see?

- **Replaces:** PostHog session replay, OpenReplay for the common case.
- **Data:** rrweb chunks gzip-compressed under the data directory;
  `session_replay_events` index in ClickHouse; Web Vitals metrics in TSDB
  (`crowsnest_web_vitals_ms`/`_cls`) and `product_events`.
- **Ingest:** PostHog replay `/s/` endpoint with `lz64`/gzip support;
  recording settings (privacy masking defaults) served by `/decide`/`/flags`.
- **Screens:** replay list (range, errors/rage filter, search, duration,
  pages, clicks, errors, rage clicks, person); sandboxed replay player
  (latest sanitized rrweb snapshot in a script-disabled iframe, timeline,
  speed, error and rage-click markers); links from issues, funnels and
  incidents.
- **Privacy:** mask all inputs and text by default (`maskAllInputs`,
  `maskTextSelector`), block selectors, 30-day replay index TTL, deletion
  by distinct ID across ClickHouse, blobs and Postgres events.
- **MVP (branch):** ingest, list, sandboxed snapshot replay, error and
  rage-click markers, person deletion, Web Vitals to TSDB + Sightline
  product layer shipped in Wave 2.
- **Later:** console and network capture display, mobile replays if the
  SDK protocol is stable.

## Flags, optional

**Answers:** who gets which code path, and did it change the numbers?

- **Replaces:** PostHog feature flags and experiments, Unleash or Flagsmith
  for small teams.
- **Data:** `feature_flags` in Postgres; exposures as events.
- **Ingest:** PostHog `/decide` and `/flags` answer with values.
- **Screens:** flag list, flag detail (rollout, conditions on person
  properties, environments), experiment results (goal metric, significance,
  sample size).
- **Change events:** every flag change is a Sightline change marker.
- **MVP (v2.3):** boolean and multivariate flags, percentage rollout,
  property conditions, local evaluation payload.
- **Later:** experiments with sequential testing. Ships only if v2.2 is
  stable; dropping this module never blocks v3.0.

## Alerts

**Answers:** what is firing, why, and who was told?

- **Replaces:** Alertmanager, Grafana alerting, Sentry alert rules,
  beszel alerts, Uptime Kuma notifications.
- **Data:** `alert_rules` and `alerts` (unified engine for every kind),
  `alert_silences`, `metric_alert_rules`, `telemetry_query_rules`,
  `error_rules`, notification channels and routing rules.
- **Product kinds:** traffic drop, conversion drop and web vitals
  regression with minimum-sample guards (`labels.min_samples`), evaluated
  from Postgres product events and `$web_vitals` samples.
- **Screens:** routing map, active silences (create and expire with remaining
  time, suppressing delivery independently of monitor state), unified alert
  rule editor (PromQL, query, errors, uptime, domain, product) with a
  non-mutating 24-hour would-have-fired preview and firing/resolved alerts
  list, query rules, routing rules and channels. Settings -> Modules includes
  a non-secret self-hosting and external dependencies readiness table from
  `/api/v1/telemetry/status`.
- **MVP:** per-module rules, silences, dependency suppression (a down parent
  host hides linked monitor alerts) and quiet hours are implemented on this
  branch; the unified `internal/alerting` engine, `alert_rules`/`alerts`,
  scheduler worker and 24-hour preview shipped in Wave 1.
- **Later:** anomaly rules using the Sightline baseline.

## On-call

**Answers:** who is on watch, and who is next if they do not answer?

- **Replaces:** PagerDuty and Opsgenie for small teams, Grafana OnCall.
- **Data:** `oncall_schedules`, `oncall_layers`, `oncall_overrides`,
  `escalation_policies`, `escalation_steps`, `ack_tokens`.
- **Screens:** live rota timeline (multi-layer shifts, DST-aware handoffs,
  now marker, overrides/Take over, schedule switcher, PagerDuty/Opsgenie JSON
  import, RFC 5545 iCal feed), escalation policies, Home edge On-Call lane,
  and sidebar On watch responder line.
- **MVP (v2.1 branch):** schedules, layers, overrides, escalation policy
  CRUD, PagerDuty/Opsgenie import, iCal feed, batched schedule/policy reads,
  live `assign_oncall` inbox routing, runtime `escalation_policies` stepper
  (repeat until acknowledged, live schedule resolution, unique single-use
  `/ack/:token` per step), and public `GET/POST /ack/:token` acknowledgement
  pages (GET never mutates state so email scanners cannot consume tokens).
  Runtime stepper shipped in Wave 1.
- **Later:** phone call and SMS through optional adapters (Twilio and
  similar), follow-the-sun handover summaries.

## Incidents

**Answers:** what happened, in which order, and what changed first?

- **Replaces:** incident.io-lite, Statuspage incident timelines, the
  five-tab war room.
- **Data:** existing `incidents` table with `escalated_at`, timeline notes
  and deterministic `internal/sightline` correlation across Postgres and
  optional ClickHouse.
- **Screens:** incident page with Sightline root-cause card (confidence pill,
  bilingual EN/CS summary, simultaneous-onset warning, ruled-out quiet layers,
  interactive layered timeline chart (changes, edge, hosts, metrics, errors,
  traces, logs on one shared clock), 7-day rolling TSDB/ClickHouse z-score
  baselines, and deep-linked ordered evidence across changes, hosts, metrics,
  errors, traces, logs and edge), Acknowledge and Resolve controls, 2-hop /
  10-minute entity-grouped incidents, timeline, notes and status page link.
  Home hero shows the Sightline summary on open incidents. MCP exposes
  `get_incident` (with Sightline summary), `get_sightline`,
  `acknowledge_incident` and `resolve_incident`.
- **MVP (v2.1 branch):** deterministic correlation, ruled-out layers,
  rolling baselines, timeline, notes, Acknowledge/Resolve, signed ack links
  and status page link shipped in Wave 1.
- **Later:** post-incident review template and export to Markdown.

## Integrations

**Answers:** what is sending data, and how do I add more?

- **Screens:** one card per protocol (Sentry DSN, OTLP, remote write,
  PostHog key, agent, Loki push, syslog) with copyable snippets; per-source
  stats (last seen, accepted, dropped and why); ingest keys (scopes, rate
  limits, rotate); "Move from another tool" wizard linking to
  `docs/platform/migration.md` steps.
- **MVP (v1.1):** cards for sources that exist, keys, stats. Each module
  adds its card when it ships.

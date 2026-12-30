# Moving to crowsnest

This guide covers current Core importers and proposed migrations for later
phases. Check the [roadmap](../../ROADMAP.md) and your running revision before
using a command or receiver. Do not reconfigure a production sender using a
planned path. Keep its old configuration and a backup until a test
deployment proves equivalent behavior. Use the following sequence for
migrations.

1. **Point new data at crowsnest** by changing an endpoint, DSN or key.
   Most tools can send to two places at once; run both for one retention
   window.
2. **Import configuration** (monitors, rules, dashboards, schedules) with
   the supported CLI or **Settings > Import**. Run SQLite imports with
   `--dry-run` first and review counts and warnings. For Kuma JSON, use a
   disposable installation to preview the existing import behavior.
3. **Leave history behind** unless a cheap path exists. Telemetry ages out
   in days; configuration is what took years to build.
4. **Switch off the old tool** once crowsnest has caught every alert the
   old tool caught for a week.

SQLite importers use source IDs where documented and retain supported
legacy objects on reruns. Kuma JSON deduplicates monitors by name and
target. Check each importer below for ownership, provenance, skip and
history rules.

## Summary

| From | New data | Configuration import | History | Phase |
|---|---|---|---|---|
| Uptime Kuma | - | Backup JSON; supported SQLite records. MariaDB is deferred. | SQLite final UP/DOWN heartbeat history; optional retention applies | v1.0 / v1.1 |
| beszel | Beszel v0.21.2 agent handshake (`GET /api/beszel/agent-connect`) | PocketBase domains, typed snapshots, website monitors, `systems`, `fingerprints`, `alerts`, `users`, `network_monitors` | Typed domain snapshots in SQLite slice | Shipped (v1.3) |
| Prometheus | Add `remote_write` to crowsnest | Alert rule files, static scrape targets, and file/DNS/Docker discovery | Backfill needs project-label and recovery validation | Shipped (v1.2) |
| Alertmanager | - | Supported destinations and simple metric-only route mappings; no silences | No | Shipped (v1.2); unified v2.1 |
| Grafana | Prometheus data source HTTP contract exists; verify real Grafana before cutover | Dashboard JSON/folder import planned | Not applicable | v1.2 compatibility / v1.5 import |
| Sentry / Rustrak / GlitchTip | Swap DSN | Projects, source maps (`sentry-cli`), error rules | No (run both) | Shipped (v1.4 core) |
| Maple / Jaeger / Tempo | Change OTLP endpoint | Service names carry over | Optional ClickHouse copy | v2.0 |
| Loki / Promtail / Alloy | Change push URL | LogQL saved queries are rewritten where possible | No | v2.0 |
| PostHog | Change `api_host` | Actions and insights where they map; feature flags (v2.3) | Batch export import | v2.2 |
| Datadog | crowsnest agent, OTel SDK, DogStatsD | Monitors by hand, with a mapping table | No | v1.3 onward |
| PagerDuty / Opsgenie | - | Schedules, escalation policies, users by email | No | v2.1 |

## Uptime Kuma

- **Today:** backup JSON import (`POST /api/v1/import/uptime-kuma`,
  **Settings > Import**).
- **SQLite monitor, tag/group, and notification slice:** run
  `crowsnest import uptime-kuma --sqlite /path/to/kuma.db` (use `--dry-run`
  first). The source is opened read-only. Monitor rows reuse the JSON mapping,
  domain linking, pause/push-token and queue behavior. SQLite rows persist
  `source = "uptime-kuma"` and their Kuma monitor id as `source_id`; re-imports
  update changed rows by that pair and leave unchanged rows untouched. A
  matching legacy row with empty provenance is adopted and backfilled instead
  of duplicated. JSON imports keep name+target dedupe and empty provenance.
  The public monitor response shape is unchanged. The source migration uses
  empty defaults for existing rows and a partial unique index for source IDs;
  legacy adoption supplies the backfill without guessing IDs in SQL.
  Kuma `tag`, `group`, `monitor_tag`, and `monitor_group` tables are imported
  into dedicated monitor tag/group definitions and links, including tag values,
  group ordering, and URL forwarding. They are not copied into domain tags,
  which remain notification-routing labels. Re-imports upsert by source id and
  reconcile removed associations only when the SQLite tables are present and
  all related rows resolve; dry runs write none of these objects.
- **SQLite notification slice:** `notification` and `monitor_notification`
  are imported into provenance-backed notification channels and dedicated
  monitor/channel links. Matrix, generic webhook, Discord, Slack, Telegram,
  Gotify, ntfy, Pushover, and Teams destinations are mapped only where the
  existing sender supports the shape. SMTP and other providers are skipped
  with warnings; unsupported options and fields are named without printing
  credentials. `active` maps to channel enablement, while `isDefault`,
  `user_id`, and `applyExisting` are warned about rather than given invented
  semantics. Imported channels subscribe to `down` and `test`; Kuma recovery,
  expiry, change, templates, and other event semantics are not invented.
  A completed import enables a Kuma-only monitor/channel allowlist in the
  router, leaving user-managed rules and other monitors unchanged. Imported
  secret-bearing targets and config are redacted from channel API responses,
  and the CLI never prints config values. Dry runs, legacy adoption, source-ID
  updates, and idempotent repeats follow the same rules as the other slices.
- **SQLite status-page slice:** `status_page`, `group.status_page_id`, and
  `monitor_group` rows are imported into the existing status-page JSON
  projection plus shared monitor-group definitions and links. Public/active
  groups retain Kuma weight and monitor-link ordering; private/inactive groups
  and link metadata remain stored without changing the public response shape.
  Page `source`/`source_id` and `published` state are internal, and unpublished
  pages are not served by the public endpoint or badge. Exact legacy pages are
  adopted; a differing user-managed page with the same slug is preserved and
  reported as a conflict. Re-imports reconcile stale groups and links only
  when the source snapshot is complete. Description, icon, theme, indexing,
  tag display, footer, custom CSS, analytics, custom domains, incidents, and
  other unsupported metadata are warned about without printing values.
  Password-protected pages are skipped rather than made public.
- **SQLite maintenance slice:** `maintenance` and concrete
  `maintenance_timeslot` rows are imported as one-off windows in the existing
  maintenance model; a single window uses its `start_date`/`end_date` when no
  timeslot rows exist. Cron, manual, and other recurring strategies without
  concrete timeslots are warned about and skipped rather than approximated.
  Internal `source`/`source_id` and active state preserve provenance, while
  dedicated monitor and status-page link tables retain many-to-many
  associations. Monitor links suppress notifications without changing check
  state or incidents; status-page links control public display. Exact
  single-monitor legacy windows are adopted. Dry runs, idempotent repeats,
  source-ID updates, and stale reconciliation follow the same completeness
  rules as the other slices. Unsupported description, ownership, timezone,
  and recurrence metadata is warned about without printing values.
- **SQLite heartbeat slice:** final `heartbeat` rows with Kuma status `0`
  (`DOWN`) and `1` (`UP`) become existing `check_results` rows and daily
  rollups. `time` preserves the sample timestamp, non-negative `ping` becomes
  `latency_ms`, and down-sample `msg` becomes the existing error field.
  `important`, `duration`, `down_count`, and optional `retries` are retained as
  namespaced metadata. `PENDING` (`2`), `MAINTENANCE` (`3`), unknown statuses,
  invalid timestamps, and unresolved monitors are skipped with warnings rather
  than approximated. Up-sample messages and compressed response payloads are
  not copied because they have no safe existing equivalent; the CLI never
  prints them. Imported rows carry `source = "uptime-kuma"` and the Kuma
  heartbeat id in internal provenance columns. A minimal source-ID ledger
  preserves deduplication after raw-sample retention, so repeats cannot add a
  rollup twice. Legacy check results remain untouched, and imports do not
  update monitor state, incidents, checks, or notification delivery. Dry runs
  write neither raw samples, rollups, nor ledger entries.
- **SQLite slice limits:** retry/resend intervals without a crowsnest
  equivalent are noted. MariaDB remains separate open work.
- **v1.1:** read `kuma.db` (SQLite) or a MariaDB dump directly, which
  covers Uptime Kuma 2.x where the JSON backup was removed. Tables read:
  `monitor`, `notification`, `monitor_notification`, `tag`, `group`,
  `monitor_tag`, `monitor_group`, `status_page`, `maintenance`,
  `maintenance_timeslot`, `monitor_maintenance`, `maintenance_status_page`,
  and `heartbeat`. `incident` and `status_page_cname` are inspected only to
  report deferred or unsupported objects.
- **Mapping:** monitor types to check types (HTTP, keyword, JSON query,
  TCP, ping, DNS, push, Docker, databases, gRPC, MQTT, Redis); retries,
  resend interval, accepted codes, upside-down, intervals kept; tags and
  groups to monitor tag/group definitions and associations; supported
  notification providers to channels and monitor/channel links, with every
  unsupported provider or field explicitly warned about; concrete maintenance
  timeslots and monitor/status-page associations map to the existing
  maintenance behavior without changing its public response shapes; final Kuma
  heartbeat states map to existing raw check results and daily rollups with
  source-ID deduplication and retention-safe repeats.
- **Push monitors:** tokens are kept, and crowsnest answers on
  `/api/push/{token}` as well as `/api/v1/push/{token}`, so clients only
  change the host.
- **Status pages:** slug, title, publication state, public/active groups,
  and ordered monitor associations map to the existing status-page model;
  unsupported presentation metadata is warned about and password-protected
  pages are skipped.

## beszel

Both the PocketBase SQLite import slices and the Beszel v0.21.2 WebSocket
adoption adapter (`GET /api/beszel/agent-connect`) are shipped on `main`.
Always run `--dry-run` first and test against a copy of your hub database
before switching agents.

- **Agents, option A (no reinstall):** crowsnest speaks the beszel agent
  protocol for one major version. Either import the hub's SSH key so
  crowsnest can connect to agents the way the beszel hub did, or set the
  agents' hub URL and token to crowsnest if they use the outbound
  WebSocket mode. Exact handshake confirmed against the beszel release
  current at port time and pinned in tests.
- **Agents, option B (recommended):** replace the agent with
  `crowsnest agent`, which is original crowsnest collector code plus logs,
  checks and StatsD. One command per host, shown in **Hosts > Add host**.
- **Configuration:** systems (name, host, port, labels), per-system alert
  thresholds become PromQL rules, users by email. Read from the hub's
  PocketBase SQLite file.
- **A4c adoption slice (Beszel v0.21.2 compatibility):** crowsnest accepts
  unmodified Beszel v0.21.2 agents on `GET /api/beszel/agent-connect`
  (WebSocket, no session cookie). The agent sends `X-Token` (max 64 chars)
  and `X-Beszel` (semver) headers. The server looks up the host by the
  Beszel token hash, sends a `CheckFingerprint` CBOR challenge (action=1)
  signed with the hub Ed25519 key (`<dataDir>/id_ed25519`, generated once
  and persisted), verifies the agent's fingerprint response, then polls with
  `GetData` requests (action=0) on a 60s interval. Every response is mapped
  through `internal/ingest/agentproto/beszel.go` into a `HostSample` and
  persisted through the scoped host path. The wire format uses CBOR with
  integer map keys (keyasint), pinned by the compatibility tests.
  The SQLite import also reads the `systems` collection (as hosts with
  `source="beszel"`), `fingerprints` (agent token hashes for handshake
  auth), `alerts` (as metric alert rules with PromQL expressions), `users`
  (read-only mapping report; passwords, token keys and OAuth secrets are
  never imported) and `network_monitors` (as monitors). All imports are
  idempotent: repeated imports change nothing.
- **A4c live agent E2E (measured 2026-12-30):** `scripts/e2e-beszel-agent.sh`
  builds the checkout, migrates an isolated scratch database, starts `serve`,
  creates a host with `POST /api/v1/hosts {"name":..., "beszelToken":...}`
  (the response includes `beszelHubKey`, also written to
  `<dataDir>/id_ed25519.pub`), and runs the pinned
  `henrygd/beszel-agent:0.21.2` container on `cn-verify-net` with
  `HUB_URL`, `KEY` and `TOKEN` plus `/var/run/docker.sock:ro`. Result on
  `tdub` / Ubuntu 26.04.1 / Docker 29.10.2: `WebSocket connected`, server log
  `beszel agent connected` (version 0.21.2), host `status=up` with hostname,
  OS, cores, agent version and 23 discovered containers, `crowsnest_host_cpu_percent`
  and `crowsnest_host_up` vectors in the embedded TSDB with `host`, `host_id`,
  `node`, `source=beszel` labels, and the four default host rules (`Host CPU
  high`, `Host memory high`, `Host disk filling`, `Host silent`, all on
  `crowsnest_host_*`) created idempotently (`created:4` then `existing:4`).
  The script removes its container, server process, database and network on
  exit. Unit coverage: `TestBeszelHostTokenCreatedViaAPI` (token validation,
  409 duplicate token, hub key, WebSocket challenge) and
  `TestBeszelAgentHandshakeAndRepeatedSamples`.
- **PocketBase domain slice:** run
  `crowsnest import beszel --sqlite /path/to/data.db` (use `--dry-run`
  first). The importer opens the PocketBase SQLite file read-only and requires
  the observed `domains` collection with `id` and `domain_name` columns. It
  maps normalized domain names, tags, expiry/certificate thresholds, active or
  archived state, and the available registration, DNS, TLS and hosting fields
  into the existing domain and typed snapshot models. Imported rows retain
  internal source provenance and the PocketBase domain id as `source_id`;
  repeats update by that pair. A matching legacy domain with empty provenance
  is adopted without changing its verification token, verification state or
  refresh schedule. User-managed and other-source snapshots are preserved and
  reported rather than overwritten.
- **Domain mapping limits:** raw WHOIS, registrant/contact details, HTTP
  headers, SEO metadata, certificate chains, DNS record payloads, provider
  credentials and other unsupported fields are not copied. Invalid tags and
  unsupported fields produce warnings with field names only. JSON `NULL` and
  empty arrays are treated as absent. Valid inactive rows are archived and
  valid disabled certificate alerts map to an empty certificate-threshold
  list. For a new domain, missing or invalid `active` safely defaults to
  active (not archived), and missing or invalid `ssl_alert_enabled` defaults
  to disabled certificate alerts; both produce explicit warnings. On update
  or adoption, unknown boolean values preserve the existing archive timestamp
  and certificate thresholds instead of changing them. Other invalid alert
  settings retain crowsnest defaults with a warning. New imported domains
  remain unverified with a generated verification token and receive a +24h
  refresh schedule; importing has no queue argument so it cannot trigger
  checks or notification delivery.
- **Beszel website monitor slice:** the `monitors` collection imports the
  supported HTTP/S, TCP, ping, system-resolver DNS, keyword, JSON-query and
  WebSocket types into the existing monitor model with internal source
  provenance and PocketBase `source_id`. Matching tracked
  domains are linked by hostname. Valid inactive rows pause monitors; missing
  or invalid `active` creates an active monitor and preserves the existing
  pause state on update/adoption. Invalid or missing `invert_keyword` uses
  present-keyword behavior for new rows and preserves the existing keyword
  match mode on update/adoption. Dry runs write no monitors or jobs, repeats
  are idempotent, and import never enqueues checks or notification delivery.
  Unsupported types, database credentials/profiles, custom DNS resolvers,
  insecure TLS options and non-default redirect behavior are skipped or
  warned about without printing their values. Operational status, history,
  tags, notification settings and quiet hours are not invented.
- **Deferred Beszel collections:** incidents, maintenance windows, status
  pages and their associations, notification settings and monitor
  associations, heartbeat/domain history, subdomains, badges, quiet hours
  and host/system collections beyond the A4c adoption slice are inspected
  only by table name and row count. They produce an explicit deferred
  warning when non-empty; their semantics are not invented in these slices.
  All imports run original crowsnest code; see the [clean-room policy](../porting.md)
  and [NOTICE](../../NOTICE) for dependency notices.

## Prometheus

- **New data:** add a `remote_write` block pointing at
  `https://<host>/api/v1/write` with an ingest key. Prometheus keeps
  working as before.
- **Discovery and targets:** import `scrape_configs` using
  `crowsnest import prometheus --scrape FILE --dry-run` or the scoped import
  API. The running scraper supports static targets as well as per-project
  file, DNS, and Docker service discovery (`/api/v1/metrics/discoveries`).
  File and Docker discovery require explicit operator path allow-lists;
  Kubernetes discovery is not built in.
- **Rules:** `groups[].rules[]` with `alert:` become `promql` alert rules
  (expression, `for`, labels, annotations as description and runbook
  link). `record:` rules become recording rules once they ship; until then
  they are listed as skipped.
- **History:** copying a plain Prometheus block is not a verified import.
  Project-scoped queries require the crowsnest project label on the series.
  Test backfill on isolated data and confirm query visibility and isolation
  before modifying a live TSDB. See [backup and restore](../backup-restore.md).

## Alertmanager

- The current importer maps supported email, Slack, webhook, Telegram and
  Discord destinations and simple root/one-level `match` routes. Preview in
  a scratch environment. It warns for native Opsgenie/PagerDuty destinations.
- **Imported routes apply only to metric rule alerts.** They use the
  `metric` notification rule match type with the route's label matchers
  instead of matching every uptime `down` event. Imported channels are
  subscribed only to `metric` alerts, so existing uptime routing is unchanged.
- Repeating the same import is a no-op: existing matching channels and rules
  are reported as existing. Successful and failed creates are counted
  separately; unsupported destinations and missing receivers appear in
  `failures` (and fail the CLI command with a non-zero exit).
- Nested routing, `continue`, grouping timing, inhibits and active silences
  are not faithfully imported. Keep Alertmanager until test alerts prove
  that your required routes and escalation semantics are covered.

## Grafana

- **Overlap:** add crowsnest as a Prometheus data source in Grafana
  (`https://<host>` with an API key). Existing dashboards keep working
  while you move them.
- **Planned import (v1.5):** upload dashboard JSON, a folder export, or point at the
  Grafana HTTP API with a read token. Supported panels: time series,
  graph (legacy), stat, gauge, bar gauge, table, heatmap, text. Template
  variables of type query (`label_values`), custom, interval and constant.
  Rows become sections.
- **Not imported:** panels for other data sources, plugins, transformations
  beyond rename and organise, Grafana alerting on non-Prometheus sources.
  Each becomes a note panel with the original JSON attached so nothing is
  lost silently.

## Sentry, Rustrak, GlitchTip, Bugsink

Core v1.4 ingest, grouping, release health, cron check-ins, `sentry-cli`
source-map uploads, and error rules are shipped on `main` and tested against
pinned `sentry-go` v0.50.1, `@sentry/node` 11.29.0, `@sentry/browser` 11.29.0,
and `sentry-sdk` 3.1.0. Keep your current DSN in parallel during cutover.

- **New data:** create a project in **Errors**, copy its DSN, set
  `SENTRY_DSN` in each service. No code changes. Both servers can run side
  by side by deploying the new DSN service by service.
- **Source maps:** set `SENTRY_URL=https://<host>` and use a crowsnest
  token with `sentry-cli` as before.
- **Configuration:** projects (name, platform), alert rules that map to
  crowsnest error rules (new issue, regression, frequency). Read through
  the Sentry API with a token; Rustrak has no rule import.
- **History:** not imported. Issues re-group from new events within hours;
  resolved state does not carry over.

## Maple, Jaeger, Tempo

Planned for v2.0. OTLP/HTTP metrics support does not imply trace or log support.

- **New data:** set `OTEL_EXPORTER_OTLP_ENDPOINT=https://<host>/otlp` and
  the auth header, or add an `otlphttp` exporter to the OTel Collector so
  both receive spans during overlap.
- **History:** only if the old store already uses the OTel Collector
  ClickHouse schema; then `INSERT INTO otel_traces SELECT ... FROM
  remote(...)` copies it. Otherwise let it age out (14 days by default).

## Loki, Promtail, Grafana Alloy, Vector, Fluent Bit

Planned for v2.0. No production Loki cutover is supported today.

- Change the push URL to `https://<host>/loki/api/v1/push` and add the
  ingest key as bearer or basic auth. Labels keep their names.
- Saved LogQL queries are rewritten into the crowsnest search syntax where
  they are label selectors plus line filters; anything with LogQL metric
  functions is listed for manual rewrite.

## PostHog

Today, use the [custom-events receiver](telemetry.md#connections-accepted)
at `/ingest/posthog` for compatible captures. It does not implement the
product UI, persons, recordings or flags. The following is the v2.2+ plan.

- **New data:** `posthog.init(key, { api_host: 'https://<host>' })` with
  the project key from **Analytics > Setup**. Server SDKs take the same
  host. Recording settings come from crowsnest's `/decide`.
- **History:** import a PostHog batch export (JSONL or Parquet of events
  and persons) with `crowsnest import posthog --events <file>`. Large
  exports stream in; persons merge by distinct id.
- **Configuration:** actions and simple insights (trends, funnels,
  retention) where their filters map; cohorts as static lists. Feature
  flags with v2.3: `crowsnest flags import --file posthog-flags.json
  --dry-run` then without `--dry-run` (or the Flags page import dialog)
  imports a PostHog flag export by key; see
  [Flags](modules.md#flags-optional-v23-implemented-on-branch) for the
  mapping and reported unsupported constructs.
- **Not imported:** HogQL insights, data warehouse, CDP destinations,
  surveys, notebooks.

## Datadog

- **Hosts:** `crowsnest agent` replaces the Datadog Agent for host and
  container collection (log tailing arrives in v2.0). DogStatsD metrics go
  to the agent's UDP StatsD listener (`CROWSNEST_STATSD_ADDR`, typically port
  `8125`).
- **APM:** move services to OpenTelemetry SDKs (Datadog tracers can emit
  OTLP in recent versions; check per language).
- **Monitors and dashboards:** no automated import. A mapping table in the
  migration wizard shows the crowsnest equivalent for each monitor type.

## PagerDuty, Opsgenie

Planned for v2.1.

- Schedules, layers, overrides and escalation policies import through
  each API with a read token. Users match by email; unmatched users are
  listed so you can invite them first.

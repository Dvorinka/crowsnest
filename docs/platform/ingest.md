# Ingest protocols

This page specifies the current and planned receiver paths, authentication
and compatibility. The [roadmap](../../ROADMAP.md#phase-handoffs) controls
when each ships. Use [custom events](telemetry.md) for the current PostHog,
Segment and native HTTP implementation and [OpenAPI](../../api/openapi.yaml)
for the HTTP contract. Rows marked by a future phase are specifications,
not connection instructions for a running server.

The target pipeline authenticates, limits, decodes, scrubs, tags entities,
spools and then acknowledges. Custom events use the spool today; the
metrics receivers write directly to the configured metrics store.
See [platform architecture](architecture.md#ingest).

## Summary

| Protocol | Endpoint | Auth | Lands in | Phase |
|---|---|---|---|---|
| Sentry envelope | `POST /api/{project_id}/envelope/` | DSN public key (`X-Sentry-Auth` or `sentry_key`) | Errors (Postgres), spans (ClickHouse) | v1.4 |
| Sentry store (legacy) | `POST /api/{project_id}/store/` | Same | Errors | v1.4 |
| Sentry CSP / security reports | `POST /api/{project_id}/security/` | Same | Errors (as `csp` issues) | v1.4 |
| OTLP/HTTP traces | `POST /otlp/v1/traces` | `Authorization: Bearer <ingest key>` (`traces`) | ClickHouse `otel_traces` via spool | On branch (v2.0) |
| OTLP/HTTP logs | `POST /otlp/v1/logs` | Same (`logs`) | ClickHouse `otel_logs` via spool | On branch (v2.0) |
| OTLP/HTTP metrics | `POST /otlp/v1/metrics` | Bearer `cni_` (`metrics`) or `cn_` (`metrics:write`) | Embedded TSDB or remote store | On `main` |
| Prometheus remote write | `POST /api/v1/write` | Bearer or Basic (`cni_` `metrics` or `cn_` `metrics:write`) | Embedded TSDB or remote store | On `main` |
| Prometheus query API | `GET/POST /api/v1/query`, `query_range`, `series`, `labels`; `GET /api/v1/label/{name}/values`, `/api/v1/metadata` | Session or API key with `metrics:read` | Read (project-scoped) | On `main` |
| Built-in scraper | `/api/v1/metrics/targets` and related target routes | Session or API key (`metrics:read`/`metrics:write`) | Configured metrics store via `safenet` | Static targets on `main`; discovery pending |
| crowsnest agent | `GET /api/v1/agent/connect` (WebSocket) | Per-host token from `POST /hosts`; project, workspace and host derive from the token row | Latest Postgres snapshot; TSDB history pending | Candidate, v1.3 |
| beszel agents | Unregistered route (candidate removed `GET /api/v1/agent/beszel`) | Agent token; route previously required user login | None | Planned, v1.3 (A4c) |
| PostHog capture | `/ingest/posthog/` + `i/v1/analytics/events`, `i/v1/ai/events`, `capture`, `batch`, `e`, `i/v0/e`, `track`, `engage` | Capture V1 Bearer `cni_`/`cn_`; legacy key in body or Bearer (`events:write`) | Postgres `app_events` via disk spool; ClickHouse events and persons in v2.2 | On `main` / v2.2 |
| PostHog flags and config | `/ingest/posthog/decide`, `/ingest/posthog/flags`; planned `GET /array/{key}/config` | See [events contract](telemetry.md#connections-accepted) | Empty flags and disabled recording handshake today | On `main`; recording/flags planned |
| Segment Tracking API | `/ingest/segment/v1/` + `batch`, `import`, `track`, `page`, `screen`, `identify`, `group`, `alias` | `cni_` ingest key or `cn_` write key in body or Basic auth | Postgres `app_events` via disk spool | On `main` |
| crowsnest events | `POST /api/v1/events` | Bearer `cn_`/`cni_` key with event write access or session | Postgres `app_events` via disk spool | On `main` |
| Generic JSON webhook | `POST /ingest/webhook/{slug}` | Bearer `cni_` ingest key (`webhook`/`events`) or `cn_` API key (`events:write`) | Postgres `app_events` via disk spool | On `main` |
| PostHog session recording | `POST /s/` | Project API key | Replay blobs + `session_replay_events` | v2.2 |
| Loki push | `POST /loki/api/v1/push` | Bearer ingest key (`logs`) | ClickHouse `otel_logs` via spool | On branch (v2.0) |
| Syslog | UDP/TCP/TLS/mTLS listener (`CROWSNEST_SYSLOG_*`), off by default | Source CIDR allow list (`CROWSNEST_SYSLOG_ALLOWLIST`), optional TLS client certs | ClickHouse `otel_logs` via spool | On branch (v2.0) |
| StatsD / DogStatsD | Optional agent UDP listener | Operator-specified bind address | Candidate parses/batches; server TSDB write not wired | Partial, v1.3 |
| Uptime push heartbeats | `GET/POST /api/v1/push/{token}`, plus `/api/push/{token}` alias for Uptime Kuma URLs | Token in path | Check results | shipped (alias v1.1) |
| Sentry cron check-ins | Envelope `check_in` item | DSN | Push monitors | v1.4 |

## Sentry

- **Status:** partial implementation: `POST /api/{id}/envelope/`, `/store/`
  and `/security/` authenticate `error_keys`, apply limits/CORS and scrub
  before fsynced spooling; `/api/v1/error-keys`, `/api/v1/issues` and
  `/api/v1/releases` plus MCP `list_issues`/`get_issue` read the stored
  issues; the Issues page reads the real API for list, detail, workflow,
  DSN setup and a release health panel; terminal cron check-ins map to push
  monitors; error rules cover new issues, regressions, frequency windows and
  crash-free rates; `sentry-cli` artifact bundles upload, store under the data
  directory keyed by debug ID, and symbolicate JavaScript frames with original
  source context (including re-symbolication when a map arrives later). The
  contract harness (`just sentry-contract`,
  [tools/sentrycontract](../../tools/sentrycontract/README.md)) passes against
  pinned sentry-go v0.50.1, `@sentry/node` 11.29.0, `@sentry/browser` 11.29.0
  and sentry-sdk 3.1.0; compatibility claims cover only those tested versions.
- **DSN:** `https://<public_key>@<host>/<project_id>`. Created per project in
  the UI. Any Sentry SDK works by swapping the DSN; no fork, no wrapper.
- **Envelope items accepted:** `event`, `transaction` (spans go to ClickHouse
  when enabled, else summary metrics only), `attachment` (size-capped, to
  blob storage), `session` and `sessions` (release health: crash-free
  sessions and users), `client_report`, `check_in` (mapped to push
  monitors), `log` (to `otel_logs` when enabled), `user_report` (feedback).
- **Cron check-ins:** each project and `monitor_slug` owns one push monitor
  (`source=sentry`, `source_id=<project>:<slug>`). Terminal `ok`/`error`
  check-ins record one deduplicated check result per `check_in_id` with a
  duration-based latency, update the rollup and monitor status, and open or
  resolve its incident. The monitor's scheduled push check marks a late
  heartbeat down and opens an incident through the existing monitor path.
  `in_progress` and malformed check-ins are ignored so a hung job never
  marks a monitor up. Schedule-to-interval adoption from `monitor_config` is
  still pending.
- **Not accepted (answered `200` and dropped, counted):** `profile`,
  `replay_event`, `replay_recording`, `statsd`. Replays come through the
  PostHog path instead.
- **Error metrics:** each newly stored event increments `crowsnest_errors_total`
  in the project TSDB, labelled by `service`, `environment` and `level`.
- **Error rules:** project-scoped `/api/v1/error-rules` configures `new_issue`,
  `regression`, `frequency` (threshold events in `windowMinutes`) and
  `crash_free` (crash-free sessions percent below `threshold`) rules with
  severity, enabled state and optional channel. Notifications route through
  the existing `down` routing rules (a metric match compares labels such as
  `{"kind":"error_frequency"}`), send once per firing/resolved transition or
  new-issue/regression occurrence, and persist rule state in Postgres.
- **Load test:** `go run ./tools/loadtest -protocol errors|traces|logs|loki`
  drives batched Sentry envelopes, OTLP/HTTP JSON traces/logs, or Loki push
  batches (optional `-gzip`, `-concurrency`, `-duration`, `-batch`) and reports
  accepted items and latency.
- **Grouping:** SDK `fingerprint` wins; otherwise stack-trace frames
  (in-app first, normalised function and module), then exception type and
  normalised message, then log message template. Grouping is versioned so
  changes never re-split existing issues silently.
- **Source maps and debug files:** `POST /api/0/chunk-upload/` and
  `POST /api/0/organizations/{org}/artifactbundle/assemble/` accept
  `sentry-cli sourcemaps upload` artifact bundles (gzip ZIP with manifest and
  debug ID) using a project-scoped `monitors:write` API key. Bundles store in
  `<dataDir>/sentry-artifacts/<project>/<debugId>` with metadata in
  `release_artifacts`; frames missing a map stay raw and are marked
  `mapped=false`. Mapped frames replace filename/line/column/function and add
  `context_line`/`pre_context`/`post_context`, keeping `raw_*` fields. Go and
  Python stack traces need none.
- **Spike protection:** per-project event-rate cap with sampling and a
  visible counter.
- **Two-phase ingest:** accept and spool, then group and write, so the SDK
  never waits on Postgres.

## OpenTelemetry

- Metrics, HTTP traces and HTTP logs are implemented on this branch (traces
  and logs require `CROWSNEST_CLICKHOUSE_URL`); trace exemplars on metric
  histograms remain pending.
- OTLP over HTTP accepts protobuf or JSON with optional gzip (including mixed
  batches returning `partialSuccess` counts). Set
  `OTEL_EXPORTER_OTLP_ENDPOINT=https://<host>/otlp`,
  `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`,
  `OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer%20<key>`.
- gRPC (`:4317`) is a later option, off by default, because HTTP passes every
  reverse proxy unchanged.
- **Resource attributes** feed entities: `service.name`, `service.version`,
  `deployment.environment(.name)`, `host.name`, `container.id`,
  `k8s.pod.name`, `cloud.region`.
- **Span identity and dependencies:** receivers preserve the OTLP span
  kind as written and derive an effective kind only when it is unspecified.
  `db.*`, `messaging.*`, `rpc.*`, HTTP client and server attributes,
  `gen_ai.*` and `telemetry.sdk.language` normalise into operation, system,
  target and language metadata for trace rows and the service map. Raw
  attributes remain authoritative.
- **Span metrics:** ClickHouse materialized views roll spans into RED
  metrics per service, route and status, plus capped dependency type,
  system and target. Service numbers are written to the TSDB as
  `crowsnest_span_*` series so PromQL alerts work without ClickHouse
  queries.
- **Metrics:** sums, gauges and histograms (explicit and exponential)
  converted to Prometheus series; delta temporality converted to cumulative
  per series.
- **Exemplars:** trace ids on histogram buckets link charts to traces.

## Prometheus

Implemented in [internal/metrics](../../internal/metrics/) and
[internal/api/soundings.go](../../internal/api/soundings.go):

- Remote write 1.0 (snappy protobuf) and 2.0 (returning
  `X-Prometheus-Remote-Write-Written-Samples`). Compressed bodies are capped at
  20 MiB and decompressed payloads at 100 MiB before allocation.
- Query API compatible with Grafana's Prometheus data source and `promtool`,
  backed by Prometheus's own TSDB and PromQL engine with mandatory
  `__crowsnest_project__` write injection, query enforcement, and label
  stripping.
- Built-in scraper supports static targets and relabeling (`replace`, `keep`,
  `drop`, `labeldrop`, `labelkeep`). File/DNS/Docker helpers are not wired to
  scheduled targets. Scrapes go through the safe dialer; private targets
  need `CROWSNEST_ALLOW_PRIVATE_TARGETS=true`.
- Prometheus alert rules and supported Alertmanager destinations/routes are
  imported via `POST /api/v1/import/prometheus` or
  `crowsnest import prometheus`. Recording rules are skipped with a warning.
  See the [migration guide](migration.md#alertmanager) for limitations.
- Browser `GET /metrics` (`Accept: text/html` without `Authorization`) serves
  the embedded SPA shell while `GET /metrics` with `Authorization: Bearer cn_`
  continues to serve Prometheus text exposition.

## PostHog

Built today: capture into custom events (`docs/platform/telemetry.md`) with a
`cni_` events ingest key or a project-bound `cn_` key with `events:write`.
posthog-node 6.x uses Capture V1 (`/i/v1/analytics/events`, Bearer auth and
per-UUID results); legacy posthog-js/python/go paths remain accepted. Use the
host `https://<host>/ingest/posthog`. Persons, recordings, flags and the
bundled loader below arrive in v2.2, with full flag evaluation in optional
v2.3.

- `posthog.init('<project_key>', { api_host: 'https://<host>' })`. crowsnest
  serves the posthog-js bundle (MIT) from `/static/` so the snippet loader
  works without any PostHog domain.
- Events, `$identify`, `$create_alias`, `$set`/`$set_once`, `$groupidentify`,
  `$pageview`/`$pageleave`, autocapture, `$web_vitals`, `$exception`
  (also becomes an error event), `$rageclick`.
- Session recording: rrweb snapshots via `/s/`, chunked, compressed, stored
  as blobs; masking defaults to all inputs and text.
- `/decide` and `/flags` return recording configuration and, once the flags
  phase ships, flag values. Before that, flags evaluate to their SDK
  defaults.
- Not supported: PostHog plugins/CDP, surveys, data warehouse, HogQL. The
  query UI is crowsnest's.

## Segment

`@segment/analytics-node` 3.x treats its default `/v1/batch` path as absolute,
so a path component in `host` is discarded by URL resolution. Configure the
service origin as `host` and pass crowsnest's full path explicitly:

```ts
new Analytics({
  writeKey: "cni_...",
  host: "https://crowsnest.example.com",
  path: "/ingest/segment/v1/batch",
})
```

## Logs

Implemented on this branch when `CROWSNEST_CLICKHOUSE_URL` is configured:

- OTLP/HTTP logs (`POST /otlp/v1/logs`, protobuf or JSON, optional gzip).
- Loki push (`POST /loki/api/v1/push`, JSON+gzip or Snappy protobuf) so
  Grafana Alloy, Promtail, Vector and Fluent Bit work with an endpoint change;
  live Alloy/Promtail integration tests against external binaries remain open.
- Labels become resource attributes; structured metadata and JSON log fields
  become log attributes. `trace_id`, `span_id` and `level` are lifted for
  correlation.
- Syslog RFC 5424 and RFC 3164 over UDP, TCP (RFC 6587 octet-counting), TLS
  and mTLS, off by default. Requires `CROWSNEST_SYSLOG_ALLOWLIST` (fails closed).
- Optional host agent log tail (`CROWSNEST_AGENT_LOG_FILES` with dev/inode
  checkpointing, rename rotation, copytruncate and indented multiline,
  `CROWSNEST_AGENT_LOG_DOCKER` Unix socket tail, and
  `CROWSNEST_AGENT_LOG_JOURNALD` cursor tail).
- Read API (`GET /api/v1/logs` with facets and 60-bin stacked level histogram)
  and live SSE tail (`GET /api/v1/logs/tail` with bounded per-project channel
  and dropped-line counter).

## Agent protocol

- The candidate implements outbound CBOR WebSocket at
  `/api/v1/agent/connect` with `hello`/`welcome`, heartbeat and metric frames.
  The host authenticates with the per-host token returned once by
  `POST /hosts`; project, workspace and host identity come from that row and
  `hello.name` is ignored. The `hosts` module is checked at connect and on
  each write, and the token hash is re-checked on each write so rotation or
  deletion in another server process stops open sessions. Heartbeats record
  liveness only and are acknowledged with a heartbeat frame; metric frames
  store the reported host facts (OS, architecture, kernel, cores, memory,
  uptime, agent version) alongside the latest snapshot. The scheduler marks
  a host `down` after three reported intervals, never sooner than 60 seconds,
  and a heartbeat recovers it. The interval is stored per host by the
  `20261224020000` migration. It has an in-memory ring capped at 180 frames,
  but still takes no samples while disconnected, so an outage leaves a gap.
  Do not assume durable replay or that an on-wire frame has a server handler.
  The [example environment](../../.env.example) lists draft settings; the
  optional local UDP listener uses `CROWSNEST_STATSD_ADDR`, not
  `CROWSNEST_AGENT_STATSD_ADDR`.
- `CROWSNEST_AGENT_TOKEN` is now read only by `crowsnest agent`; the server
  no longer accepts a shared agent token. `POST /hosts` returns the exact
  one-line enrollment command built from `CROWSNEST_PUBLIC_URL`, and the
  token is shown once. The Beszel WebSocket route is unregistered until A4c
  implements the verified adapter.
- TSDB history, default alert rules and regional check dispatch remain
  release gates; the default-alert action returns `501 not_implemented`
  until A4b and the Hosts page disables its button. Agent logs are v2.0.
  Use the existing `probe` for regional checks.
- The Beszel decoding scaffold is not a verified migration path. Pin and
  test actual agents before advertising reuse of existing keys. See
  [A4](../completion-plan.md#a4-finish-v13-hosts).

## Limits and errors

| Condition | Response |
|---|---|
| Unknown or revoked key | `401` |
| Key lacks scope | `403` |
| Body over cap (default 20 MiB compressed, 100 MiB decompressed) | `413` |
| Rate limit or spool full | `429` with `Retry-After` |
| Malformed payload | `400` with a short reason; never echoes payload content |
| Module disabled (for example no ClickHouse) | `202` and dropped, counted per source, shown on the Sources page |

Every source shows on the Sources page: last seen, accepted, dropped and the
reason for drops.

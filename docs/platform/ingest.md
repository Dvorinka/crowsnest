# Ingest protocols

This page specifies the current and planned receiver paths, authentication
and compatibility. The [roadmap](../../ROADMAP.md#phase-handoffs) controls
when each ships. Use [custom events](telemetry.md) for the current PostHog,
Segment and native HTTP implementation and [OpenAPI](../../api/openapi.yaml)
for the current Core push contract.

The target `ingest` role shares one pipeline across protocol adapters:
authenticate, limit, decode, scrub, tag entities, spool, acknowledge.
See [platform architecture](architecture.md#ingest).

## Summary

| Protocol | Endpoint | Auth | Lands in | Phase |
|---|---|---|---|---|
| Sentry envelope | `POST /api/{project_id}/envelope/` | DSN public key (`X-Sentry-Auth` or `sentry_key`) | Errors (Postgres), spans (ClickHouse) | v1.4 |
| Sentry store (legacy) | `POST /api/{project_id}/store/` | Same | Errors | v1.4 |
| Sentry CSP / security reports | `POST /api/{project_id}/security/` | Same | Errors (as `csp` issues) | v1.4 |
| OTLP/HTTP traces | `POST /otlp/v1/traces` | `Authorization: Bearer <ingest key>` | ClickHouse `otel_traces` | v2.0 |
| OTLP/HTTP logs | `POST /otlp/v1/logs` | Same | ClickHouse `otel_logs` | v2.0 |
| OTLP/HTTP metrics | `POST /otlp/v1/metrics` | Bearer `cni_` (`metrics`) or `cn_` (`metrics:write`) | Embedded TSDB (`internal/metrics`) or remote store | built (local uncommitted) |
| Prometheus remote write | `POST /api/v1/write` | Bearer or Basic (`cni_` `metrics` or `cn_` `metrics:write`) | Embedded TSDB (`internal/metrics`) or remote store | built (local uncommitted) |
| Prometheus query API | `GET/POST /api/v1/query`, `query_range`, `series`, `labels`, `label/{name}/values`, `metadata` | Session or API key with `metrics:read` | Read (project-scoped) | built (local uncommitted) |
| Built-in scraper | `GET/POST /api/v1/metrics/targets`, `PATCH/DELETE /metrics/targets/{id}`, `POST /metrics/targets/{id}/scrape` | Session or API key (`metrics:read`/`metrics:write`) | Embedded TSDB via `safenet` | built (local uncommitted) |
| crowsnest agent | `GET /api/agent/ws` (WebSocket) | Per-host agent token | TSDB, ClickHouse logs, check results | v1.3 |
| beszel agents | Agent protocol adapter | Existing beszel key, mapped once | TSDB | v1.3 |
| PostHog capture | `/ingest/posthog/` + `i/v1/analytics/events`, `i/v1/ai/events`, `capture`, `batch`, `e`, `i/v0/e`, `track`, `engage` | Capture V1 Bearer `cni_`/`cn_`; legacy key in body or Bearer (`events:write`) | Postgres `app_events` via disk spool (local uncommitted); ClickHouse `events` and persons in v2.2 | built / v2.2 |
| PostHog flags and config | `/ingest/posthog/decide`, `/flags` (current empty flags and recording handshake); planned `GET /array/{key}/config` | Same | Read (recording on/off, flags) | handshake built / v2.2 |
| Segment Tracking API | `/ingest/segment/v1/` + `batch`, `import`, `track`, `page`, `screen`, `identify`, `group`, `alias` | `cni_` ingest key or `cn_` write key in body or Basic auth | Postgres `app_events` via disk spool (local uncommitted) | built |
| crowsnest events | `POST /api/v1/events` | Bearer `cn_` API key (`events:write`) or session | Postgres `app_events` via disk spool (local uncommitted) | built |
| Generic JSON webhook | `POST /ingest/webhook/{slug}` | Bearer `cni_` ingest key (`webhook`/`events`) or `cn_` API key (`events:write`) | Postgres `app_events` via disk spool (local uncommitted) | built (local uncommitted) |
| PostHog session recording | `POST /s/` | Project API key | Replay blobs + `session_replay_events` | v2.2 |
| Loki push | `POST /loki/api/v1/push` | Bearer ingest key or basic auth | ClickHouse `otel_logs` | v2.0 |
| Syslog | UDP/TCP/TLS listener, off by default | Source allow list, TLS client certs | ClickHouse `otel_logs` | v2.0 |
| StatsD / DogStatsD | Agent UDP `:8125` | Local only | Metrics TSDB | v1.3 |
| Uptime push heartbeats | `GET/POST /api/v1/push/{token}`, plus `/api/push/{token}` alias for Uptime Kuma URLs | Token in path | Check results | shipped (alias v1.1) |
| Sentry cron check-ins | Envelope `check_in` item | DSN | Push monitors | v1.4 |

## Sentry

- **DSN:** `https://<public_key>@<host>/<project_id>`. Created per project in
  the UI. Any Sentry SDK works by swapping the DSN; no fork, no wrapper.
- **Envelope items accepted:** `event`, `transaction` (spans go to ClickHouse
  when enabled, else summary metrics only), `attachment` (size-capped, to
  blob storage), `session` and `sessions` (release health: crash-free
  sessions and users), `client_report`, `check_in` (mapped to push
  monitors), `log` (to `otel_logs` when enabled), `user_report` (feedback).
- **Not accepted (answered `200` and dropped, counted):** `profile`,
  `replay_event`, `replay_recording`, `statsd`. Replays come through the
  PostHog path instead.
- **Grouping:** SDK `fingerprint` wins; otherwise stack-trace frames
  (in-app first, normalised function and module), then exception type and
  normalised message, then log message template. Grouping is versioned so
  changes never re-split existing issues silently.
- **Source maps and debug files:** upload API compatible with
  `sentry-cli sourcemaps upload` (artifact bundles, debug ids). Go and
  Python stack traces need none.
- **Spike protection:** per-project event-rate cap with sampling and a
  visible counter.
- **Two-phase ingest:** accept and spool, then group and write, so the SDK
  never waits on Postgres.

## OpenTelemetry

- OTLP over HTTP, protobuf or JSON, gzip. Set
  `OTEL_EXPORTER_OTLP_ENDPOINT=https://<host>/otlp`,
  `OTEL_EXPORTER_OTLP_PROTOCOL=http/protobuf`,
  `OTEL_EXPORTER_OTLP_HEADERS=Authorization=Bearer%20<key>`.
- gRPC (`:4317`) is a later option, off by default, because HTTP passes every
  reverse proxy unchanged.
- **Resource attributes** feed entities: `service.name`, `service.version`,
  `deployment.environment(.name)`, `host.name`, `container.id`,
  `k8s.pod.name`, `cloud.region`.
- **Span metrics:** a ClickHouse materialized view rolls spans into RED
  metrics per service, route and status; the same numbers are written to the
  TSDB as `crowsnest_span_*` series so PromQL alerts work without ClickHouse
  queries.
- **Metrics:** sums, gauges and histograms (explicit and exponential)
  converted to Prometheus series; delta temporality converted to cumulative
  per series.
- **Exemplars:** trace ids on histogram buckets link charts to traces.

## Prometheus

Built locally (uncommitted) in [internal/metrics](../../internal/metrics/) and
[internal/api/soundings.go](../../internal/api/soundings.go):

- Remote write 1.0 (snappy protobuf) and 2.0 (returning
  `X-Prometheus-Remote-Write-Written-Samples`). Compressed bodies are capped at
  20 MiB and decompressed payloads at 100 MiB before allocation.
- Query API compatible with Grafana's Prometheus data source and `promtool`,
  backed by Prometheus's own TSDB and PromQL engine with mandatory
  `__crowsnest_project__` write injection, query enforcement, and label
  stripping.
- Built-in scraper supports `static_configs` in the UI and DB, plus YAML
  import, relabeling (`replace`, `keep`, `drop`, `labeldrop`, `labelkeep`),
  and file/DNS SD helpers in `internal/metrics/scraper.go`. Scrapes go through
  the safe dialer; private targets need `CROWSNEST_ALLOW_PRIVATE_TARGETS=true`.
- Recording and alerting rules: imported from Prometheus rule YAML into
  `metric_alert_rules` (and Alertmanager receivers/routes into channels/rules)
  via `POST /api/v1/import/prometheus` or `crowsnest import prometheus`.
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

- Loki push (`/loki/api/v1/push`, protobuf or JSON) so Grafana Alloy,
  Promtail, Vector and Fluent Bit work with an endpoint change.
- Labels become resource attributes; structured metadata becomes log
  attributes. `trace_id` and `span_id` fields are lifted for correlation.
- Syslog RFC 5424 and RFC 3164, UDP, TCP and TLS, off by default.
- The agent tails Docker, files and journald and ships OTLP logs.

## Agent protocol

- WebSocket at `/api/agent/ws`, outbound from the agent, TLS required
  outside private networks; the same reverse-proxy rule as today's probes.
- Frames are CBOR: `hello` (version, host facts), `metrics` (batched
  samples), `logs`, `check_result`, `ack`; server sends `config` and
  `check_job`.
- The agent buffers up to `CROWSNEST_AGENT_BUFFER` (default 64 MiB) while
  disconnected and replays in order.
- beszel adapter: crowsnest accepts connections from beszel agents using
  their existing key pair for one major version, so a fleet moves without a
  reinstall (details in `migration.md`; exact protocol confirmed against the
  beszel version at port time).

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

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
| OTLP/HTTP metrics | `POST /otlp/v1/metrics` | Same | Metrics TSDB | v1.2 |
| Prometheus remote write | `POST /api/v1/write` | Bearer ingest key or basic auth | Metrics TSDB | v1.2 |
| Prometheus query API | `GET/POST /api/v1/query`, `query_range`, `series`, `labels`, `label/{name}/values`, `metadata` | API key with `metrics:read` | Read | v1.2 |
| Built-in scraper | Configured in UI or YAML | Per target | Metrics TSDB | v1.2 |
| crowsnest agent | `GET /api/agent/ws` (WebSocket) | Per-host agent token | TSDB, ClickHouse logs, check results | v1.3 |
| beszel agents | Agent protocol adapter | Existing beszel key, mapped once | TSDB | v1.3 |
| PostHog capture | `/ingest/posthog/` + `capture`, `batch`, `e`, `i/v0/e`, `track`, `engage` | API key with `events:write` in body or Bearer | Postgres `app_events` (built, see `telemetry.md`); ClickHouse `events` and persons in v2.2 | built / v2.2 |
| PostHog flags and config | `/ingest/posthog/decide`, `/flags` (current empty flags and recording handshake); planned `GET /array/{key}/config` | Same | Read (recording on/off, flags) | handshake built / v2.2 |
| Segment Tracking API | `/ingest/segment/v1/` + `batch`, `import`, `track`, `page`, `screen`, `identify`, `group`, `alias` | Write key in body or Basic auth | Postgres `app_events` | built |
| crowsnest events | `POST /api/v1/events` | Bearer API key with `events:write` | Postgres `app_events` | built |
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

- Remote write 1.0 (snappy protobuf) and 2.0. Native histograms stored when
  sent.
- Query API compatible with Grafana's Prometheus data source and
  `promtool`. The PromQL engine is Prometheus's own, so semantics match.
- Built-in scraper supports `static_configs`, `file_sd_configs`,
  `dns_sd_configs` and `docker_sd_configs`, relabeling, and per-target
  intervals. Scrapes go through the safe dialer; private targets need
  `CROWSNEST_ALLOW_PRIVATE_TARGETS` or an in-network agent.
- Recording and alerting rules: imported from Prometheus rule YAML into
  crowsnest alert rules (see `migration.md`).

## PostHog

Built today: capture into custom events (`docs/platform/telemetry.md`), with
the key as an API key with `events:write` and the host as
`https://<host>/ingest/posthog`. Persons, recordings, flags and the bundled
loader below arrive in v2.2, with full flag evaluation in optional v2.3.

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

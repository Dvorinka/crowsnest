# Platform architecture

This page describes the full platform target. The current [Core](../architecture.md)
runs on Postgres and embeds the metrics TSDB. The embedded TSDB, standalone ingest role, event spool, optional ClickHouse
telemetry plane (traces, logs, product events, replays, service map, query
rules, read-only SQL console), project-scoped custom events and a local/S3
blob adapter are integrated on this branch. S3-backed source-map and
attachment API reads remain follow-up; replay blobs and the resumable
`crowsnest blobs copy` command use the adapter. Use
[the project map](../project-map.md) for implemented paths and
[the roadmap](../../ROADMAP.md) for delivery order.

## Shape

```mermaid
flowchart TB
  subgraph clients["Your systems"]
    sdk["Sentry SDKs"]:::src
    otel["OpenTelemetry SDKs / Collector"]:::src
    prom["Prometheus / exporters"]:::src
    ph["posthog-js and PostHog SDKs"]:::src
    loki["Alloy / Promtail / Vector / syslog"]:::src
    agent["crowsnest agent (hosts, containers, logs, local checks)"]:::src
  end

  subgraph bin["crowsnest (one Go binary, several roles)"]
    ingest["ingest role: protocol receivers, auth, scrub, entity tagging"]
    spool[("disk spool")]
    serve["serve role: API, dashboard, public pages, PromQL API, MCP"]
    worker["worker role: scheduler, checks, intel, alert evaluation, rollups"]
    metrics["metrics store: embedded Prometheus TSDB + PromQL"]
  end

  pg[("PostgreSQL: control plane")]
  ch[("ClickHouse: logs, spans, events (optional)")]
  blob[("disk or S3: replays, screenshots, source maps")]

  sdk & otel & prom & ph & loki --> ingest
  agent -- "outbound WebSocket" --> ingest
  ingest --> spool
  spool --> ch & metrics & pg & blob
  serve --> pg & ch & metrics & blob
  worker --> pg & ch & metrics
  classDef src fill:#0F1F33,stroke:#3F8CEB,color:#E8EEF5
```

## Target roles

One build exposes commands and flags for each role.

| Command | Runs | Scale |
|---|---|---|
| `crowsnest serve` | API, dashboard, status pages, PromQL HTTP API, MCP; also `ingest` and `worker` unless disabled | One per install, or several behind a load balancer when metrics are remote |
| `crowsnest serve --metrics` | Owns the embedded TSDB (single writer) | Exactly one |
| `crowsnest ingest` | Protocol receivers, spool, batch writers | Stateless; scale out |
| `crowsnest worker` | Scheduler, checks, domain intel, alert evaluation, rollups, Sightline precompute | Stateless; scale out (Postgres `SKIP LOCKED` queue) |
| `crowsnest agent` | Host and container metrics, log tail, local checks, StatsD listener; replaces `crowsnest probe` | One per monitored host |
| `crowsnest migrate` | Postgres (goose) and ClickHouse migrations | One-shot |
| `crowsnest apply` | Config as code | One-shot |

The embedded TSDB is owned by the `serve` role. That process runs the scrape,
metric-alert and self-metric loops even with `--no-worker` (A2g);
`crowsnest ingest` opens no local TSDB and refuses metric writes with `503`
and a logged reason unless both remote metrics URLs are configured, in which
case it writes the shared remote store. A standalone `crowsnest worker` opens
only a remote metrics store and logs where embedded loops run. Separating
`serve --metrics` into its own owner role remains
[v2.4-1](../phases.md) work.

`crowsnest agent --checks-only` runs regional checks through the existing
probe API assignment and quorum code; `crowsnest probe` is an alias of that
command with the same `CROWSNEST_PROBE_*` configuration.

## Stores

### Postgres: control plane (unchanged role)

Users, sessions, API keys, settings, domains, snapshots, monitors, check
results and rollups, incidents, maintenance, notification channels and rules,
jobs, events (audit). New tables:

| Table | Purpose |
|---|---|
| `entities` | `id`, `kind` (`service`, `host`, `container`, `domain`, `monitor`, `environment`, `release`, `database`, `queue`, `rpc`, `http`), `key` (canonical name), `attrs jsonb`, `first_seen_at`, `last_seen_at` |
| `entity_links` | `from_id`, `to_id`, `kind` (`runs_on`, `calls`, `serves`, `checks`, `belongs_to`, `deployed_as`), `source`, `last_seen_at` |
| `ingest_keys` | Per-source keys, scopes (`errors:write`, `otlp:write`, `metrics:write`, `events:write`, `agent`), rate limits, created/rotated |
| `error_keys` | DSN public key and numeric DSN ID for an existing project. There is no second project table |
| `issues` | Error groups: fingerprint, title, culprit, level, status (`unresolved`, `resolved`, `ignored`), first/last seen, first/last release, counts, assignee |
| `error_events` | Monthly partitions; event id, issue id, timestamp, release, environment, trace id, user hash, tags `jsonb`, payload (compressed) |
| `releases` | Version, project, created, deploy markers, commit range |
| `alert_rules` | Kind (`promql`, `query`, `errors`, `uptime`, `domain`, `product`), definition `jsonb`, for-duration, severity, labels |
| `alerts` | Rule firing instances: state, started, resolved, labels, value, incident id |
| `schedules`, `schedule_layers`, `overrides` | On-call rotas |
| `escalation_policies`, `escalation_steps` | Who to page and when |
| `dashboards`, `panels` | Boards, variables, panel queries, layout |
| `saved_queries` | Logs, traces and analytics views |
| `deletion_requests` | Cross-store deletion status and per-store progress (`postgres`, `clickhouse`, `tsdb`, `blobs`) with retry |
| `feature_flags` | Reserved for the optional flags phase |

### Metrics: embedded Prometheus TSDB

- `github.com/prometheus/prometheus/tsdb` and `promql` imported as
  libraries (Apache-2.0). Pure Go, CGO-free. Data under
  `CROWSNEST_DATA_DIR/metrics`.
- Current writers: remote write receiver, OTLP/HTTP metrics, built-in
  scraper (static + file/DNS/Docker discovery), host agent (`node_*` and
  `crowsnest_host_*`), Proxmox VE poller (`crowsnest_proxmox_guest_*`),
  error ingest (`crowsnest_errors_total`), and internal check series
  (`crowsnest_check_duration_seconds`, `crowsnest_uptime_up`). Span rollups
  arrive in v2.0.
- Read by: PromQL HTTP API (`/api/v1/query`, `/query_range`, `/series`,
  `/labels`, `/label/{name}/values`, `/metadata`) so Grafana and any
  Prometheus client work; dashboards; alert evaluator; Sightline.
- Single writer: exactly one process owns the TSDB. For scale, set
  `CROWSNEST_METRICS_REMOTE_WRITE_URL` and `CROWSNEST_METRICS_REMOTE_QUERY_URL` to
  a Prometheus-compatible store (VictoriaMetrics, Mimir, Prometheus with
  remote-write receiver) and the embedded TSDB turns off.
- Retention default 30 days; size cap; per-metric series limit (default
  50,000) with a visible "dropped series" counter.

### ClickHouse: telemetry plane (optional)

Enabled by `CROWSNEST_CLICKHOUSE_URL` (and optional
`CROWSNEST_CLICKHOUSE_READ_URL` for a read-only user). `crowsnest migrate up`
applies ClickHouse table migrations after Postgres. Without the URL, Core
starts, migrates and passes its suite; traces, logs, analytics and replays are
hidden in the UI with a one-line explanation and setup link. An unreachable
ClickHouse leaves Core healthy and telemetry unavailable. `docker compose
--profile full up -d` includes ClickHouse; Helm passes the URL keys through
the existing Secret.

| Table | Schema basis | Default TTL |
|---|---|---|
| `otel_traces` | OpenTelemetry Collector ClickHouse exporter schema (Apache-2.0), plus `entity_ids` | 14 days |
| `otel_logs` | Same basis; Loki push and syslog mapped onto it | 14 days |
| `events` | PostHog-compatible: `uuid`, `event`, `distinct_id`, `person_id`, `properties` (JSON), `timestamp`, `session_id`, `$current_url` host as `domain_id` | 13 months |
| `persons`, `person_distinct_ids` | Identity merge (`$identify`, `$create_alias`) | Kept |
| `session_replay_events` | Session id, first/last timestamp, click count, error count, URLs, blob keys | 30 days |
| `span_metrics_1m` | Materialized view: RED per service, route, status | 90 days |
| `dependency_metrics_1m` | Materialized view: RED per calling service and dependency entity (type, system, capped target) | 90 days |

Writes use batched native inserts from a dedicated telemetry spool
(`$CROWSNEST_SPOOL_DIR/telemetry`, isolated from the Postgres events spool);
reads use a read-only ClickHouse user (`deploy/clickhouse-init.sql`) with
`readonly = 1`, `max_execution_time = 10` and `max_result_rows = 1000`.

Service topology is a read model over the same telemetry. Service and
dependency entities plus `calls` links provide stable inspector identity.
`span_metrics_1m` and `dependency_metrics_1m` provide whole-range RED
numbers for services and external dependencies. A bounded newest-span
sample (20,000 spans by default, 25,000 maximum) joins parent and child
spans for service-to-service edge numbers and carries explicit sample
metadata. Dependency targets come from OTel semantic attributes; full URLs,
credentials and query strings never become entity keys. Dependency entities
are capped at 500 per project, with overflow aggregated into type-specific
`other` nodes.

### Blob storage

Replay chunks use the `internal/blobstore` adapter: local disk by default,
or an S3-compatible HTTP endpoint selected by `CROWSNEST_BLOB_URL`
(`s3://access:secret@host/bucket?region=...`, path-style, AWS SigV4).
Credentials, bucket names and query strings are redacted from errors and logs.
`crowsnest blobs copy --from DIR --to URL [--prefix P] [--dry-run]` copies a
local data directory into the destination store with a resumable checkpoint
and skips existing keys. Source-map and error-attachment API reads still use
local files under the data directory and can be migrated with the same copy
command; wiring those two API paths to the adapter remains follow-up. Favicons
remain local by default and screenshots stay in PostgreSQL.

## Ingest

Detailed endpoint table: `docs/platform/ingest.md`.

Target pipeline for new protocol receivers. Native events, PostHog, Segment
and generic webhooks already use the event spool with Postgres as the sink;
see [the current contract](telemetry.md).

1. **Authenticate** with the protocol's native key (DSN public key, PostHog
   project key, bearer ingest key, agent token). Unknown key: `401`.
2. **Limit.** Token bucket per key and per remote address. Over limit: `429`
   with `Retry-After`, matching what SDKs already handle.
3. **Decode** with the standard protobuf/JSON definitions; reject over-size
   bodies (`413`) before decompressing beyond a cap.
4. **Scrub** PII by default: password-like keys, auth headers, card numbers,
   configurable regexes; IP truncation option.
5. **Tag entities.** Resolve `service.name`, `host.name`, release,
   environment, URL host and span dependency attributes to entity ids;
   apply the dependency cardinality cap before upserting `entities` and
   `entity_links` (debounced, in-memory LRU first).
6. **Spool** to an append-only segment file on local disk, `fsync` per batch,
   then acknowledge (`200`/`202`). A batch writer drains segments into
   ClickHouse, Postgres (`error_events`) or the TSDB. Crash-safe and
   back-pressured: when the spool exceeds `CROWSNEST_SPOOL_MAX_BYTES`, new
   requests get `429`.

No Kafka, no Redis. The spool is the buffer; the Postgres job queue stays the
work queue.

## Query

| Data | Language | Notes |
|---|---|---|
| Metrics | PromQL | Native engine; same in UI, alerts, dashboards and Grafana |
| Logs, spans | crowsnest search syntax | `service:api level:error "deadline" duration:>1s @host:app-2`; compiled to parameterised ClickHouse SQL; never string-concatenated |
| Product events | Structured queries | Trends, funnels, retention, paths, stickiness, defined as JSON, compiled server-side |
| Anything in ClickHouse | Read-only SQL (owner/admin only) | Timeouts, row limits, readonly user, audit-logged |
| Control plane | OpenAPI endpoints | Unchanged |

The search syntax has one parser (`internal/query`) shared by logs, traces,
saved views, alert rules and MCP.

## Alerting and incidents

One rule engine evaluates every signal on the worker role.

```mermaid
flowchart LR
  rules["alert rules: promql, query, errors, uptime, domain, product"] --> eval["evaluator (worker, per-rule interval)"]
  eval --> alerts["alerts (firing, resolved)"]
  alerts --> group["grouping: entity graph distance + 10 min window"]
  group --> inc["incidents (auto open, attach, close)"]
  inc --> route["routing rules (existing)"] --> esc["escalation policy + on-call schedule"] --> notify["channels (existing)"]
```

- Existing uptime and domain logic become rule kinds without behaviour
  change (retries, quorum, two-observation confirmation stay).
- Host thresholds are compiled to PromQL rules over agent metrics.
- Error rules: new issue, regression, issue volume over N in M minutes,
  crash-free rate under X.
- Grouping: alerts on entities within two `entity_links` hops, firing within
  ten minutes, attach to the same open incident. One page per incident and
  escalation step, not per alert.
- Maintenance windows suppress notifications, never state.

## Sightline

Computed on demand for an incident or any time range, cached per incident.

1. Collect the incident's entities and their neighbours (two hops).
2. For each entity, pick its key series: edge check latency and failure
   ratio, host CPU/memory/IO wait/disk, service p95 and error rate (span
   metrics or Prometheus), issue event rate, product conversion and traffic,
   change events (deploys, config applies, flag changes, DNS changes).
3. Baseline: median and MAD of the same minute-of-day over the previous
   seven days (robust z-score); bands drawn at +/- 3 MAD.
4. Onset: first minute where the series stays outside the band for three
   consecutive points.
5. Order layers by onset; name the earliest layer and the nearest preceding
   change event. Show "Ruled out" for layers with linked entities that did
   not move (for example DNS unchanged).

Deterministic and testable with fixture series; exposed over the API and MCP.

## Agent

`crowsnest agent` collects host/container telemetry and runs on `main`. It
persists host facts and container inventory in Postgres, writes host and
container time series to the project TSDB, buffers frames during disconnects
for replay, and optionally listens for StatsD/DogStatsD and local scrape
targets. Real-world fleet scale was verified against a live 2-core CT 913
instance with 50 connected agents (see [Budgets](#budgets)).

| Capability | Detail |
|---|---|
| Host | CPU (per core, steal, IO wait), load, memory, swap, disks (usage, IOPS, latency), network, temperatures, GPUs (NVIDIA, AMD, Intel), SMART, battery |
| Containers | Docker and Podman: CPU, memory, network, block IO, restarts, health, image, labels |
| Logs | Docker logs, files (glob), journald; multiline; ships as OTLP logs |
| Checks | Every existing check type from inside the network (today's `probe`), regional quorum unchanged |
| Metrics in | StatsD/DogStatsD listener; scrape local Prometheus targets; forwards via remote write |
| Transport | Outbound WebSocket to the ingest role, token auth, CBOR frames, local buffer during disconnects |
| Footprint | Target under 30 MB RSS, under 1% of one core at 10 s interval |
| Adoption | Accepts existing Beszel agent keys during migration (see `docs/platform/migration.md`). Beszel v0.21.2 agent handshake on `GET /api/beszel/agent-connect` (WebSocket, X-Token + X-Beszel headers, CheckFingerprint Ed25519 challenge, GetData polling). Wire format: CBOR keyasint pinned by compatibility tests |

## Target web architecture

The [project map](../project-map.md#product-areas) covers the current routes
and existing Pennant kit.

- One React app. Areas are route groups under `web/src/modules/<area>/`.
- Global context in the URL: environment, time range, selected entity.
  Every chart, table and link respects it; deep links reproduce a view.
- House chart kit in `web/src/components/charts/` (line, area, bars,
  strips, waterfall, heat cells, sparklines) with crosshair tooltips, table
  view and the validated palette from `docs/design/system.md`. No chart
  library dependency unless the kit cannot reasonably cover a case.
- Live updates through Server-Sent Events from `serve` for tail views and
  incident pages; everything else is TanStack Query polling.
- Modules can be turned off per project. Optional store availability also controls the rail.

## Security

- Ingest keys are separate from API keys and scoped per protocol. DSN and
  PostHog project keys are public by design (embedded in front ends) and can
  only write.
- PII scrubbing on by default; replay masks every input and text by default;
  per-project allow lists.
- Deletion: by `distinct_id`, by user hash, by time range; propagates to
  ClickHouse with lightweight deletes and to blobs.
- Read-only SQL runs as a ClickHouse user without write grants.
- Agents authenticate with per-host tokens; tokens rotate from the UI.
- Safe dialer rules apply to every outbound request (checks, webhooks,
  scrapes) as today.

## Configuration

New environment variables (existing ones in `docs/architecture.md` stay):

| Variable | Default | Purpose |
|---|---|---|
| `CROWSNEST_ROLES` | `serve,ingest,worker` | Roles in this process |
| `CROWSNEST_CLICKHOUSE_URL` | unset | Enables traces, logs, analytics, replays |
| `CROWSNEST_METRICS_RETENTION` | `30d` | Embedded TSDB retention |
| `CROWSNEST_METRICS_REMOTE_WRITE_URL`, `CROWSNEST_METRICS_REMOTE_QUERY_URL` | unset | Use an external Prometheus-compatible store instead |
| `CROWSNEST_SPOOL_DIR`, `CROWSNEST_SPOOL_MAX_BYTES` | `$DATA_DIR/spool`, `2GiB` | Ingest buffer |
| `CROWSNEST_BLOB_S3_URL` | unset | S3-compatible blob storage |
| `CROWSNEST_RETENTION_LOGS`, `_TRACES`, `_EVENTS`, `_REPLAYS` | `14d`, `14d`, `395d`, `30d` | Telemetry TTLs |
| `CROWSNEST_AGENT_TOKEN`, `CROWSNEST_SERVER` | unset | Agent side |

## Code layout (target)

New areas land in new packages; existing packages move only when a change
touches them anyway. No big-bang reshuffle.

| Path | Holds |
|---|---|
| `cmd/crowsnest/` | Role wiring and flags |
| `internal/api/` | Gin handlers, one file per feature (existing) |
| `internal/store/` | Postgres queries, one file per entity (existing) |
| `internal/entity/` | Entity resolution, links, LRU, graph queries |
| `internal/ingest/{sentry,otlp,promrw,posthog,loki,syslog,agentproto}/` | Protocol receivers |
| `internal/spool/` | Segment files, batch drain, back-pressure |
| `internal/telemetry/` | ClickHouse client, schema migrations, writers |
| `internal/metrics/` | Embedded TSDB, PromQL engine, Prometheus HTTP API, scraper |
| `internal/query/` | Search syntax parser, SQL builders, analytics query compiler |
| `internal/errors/` | Grouping, fingerprints, issues, releases, source maps, symbolication |
| `internal/alerting/` | Rule kinds, evaluator, grouping (absorbs routing from `internal/work/`) |
| `internal/oncall/` | Schedules, escalation |
| `internal/sightline/` | Baselines, onset detection, layer ordering |
| `internal/agent/` | Collectors, log tail, StatsD, transport |
| `internal/replay/` | Replay chunk storage and session index |
| existing `intel`, `track`, `check`, `notify`, `safenet`, `mcp`, `jobs`, `probe`, `configfile`, `work` | Unchanged until touched |
| `web/src/modules/<area>/` | One folder per area: pages, components, hooks |
| `web/src/components/charts/` | House chart kit |

## Verification

- Each protocol receiver has contract tests driven by the official SDK or
  client (sentry-go, @sentry/browser, OTel Go SDK, posthog-js in jsdom,
  Prometheus remote-write client) against a real binary.
- ClickHouse tests run against a container in CI (`-tags=chtest`), like the
  existing Postgres `testdb`.
- Sightline and baselines are tested with fixture series and golden output.
- Load tests for ingest (k6 or a Go harness) gate releases: published
  numbers per role and per core, not marketing claims.

## Budgets

| Shape | Target |
|---|---|
| Core, idle, 20 hosts, 50 checks | under 200 MB RSS for `serve`, Postgres excluded |
| Agent | under 30 MB RSS, under 1% CPU |
| Ingest | measured and published per core for errors, spans, logs, events |
| PromQL | p95 under 500 ms for 24 h range over 10k series on a 4-core node |

These are targets to measure against, not claims.

Local measurements (2026-12-24):

- **Error ingest** (shared AMD Ryzen 7 5800H, 16 logical cores, disposable
  Postgres 16): `tools/loadtest -protocol errors` with 4 workers and batch 25
  for 5 s accepted 9,775 events (1,953 events/s HTTP, 0 errors, p50 4.69 ms,
  p95 6.97 ms, p99 9.08 ms); all 9,775 events drained to issues in 15.64 s;
  `serve` used 64.9 MB RSS.
- **50-agent fleet** (live CT 913, 2 cores / 4 GB RAM, 31 Proxmox LXC guests
  actively polling alongside load): 50 real `crowsnest agent` processes
  connected and reported `up` with latest metrics and string `lastSeenAt`.
  Server RSS grew from 71.47 MB -> 83.35 MB (run 1, 3.76% of one core) and
  85.25 MB -> 87.81 MB (run 2, 2.97% of one core) over 30 s.
- **4-core pinned local capacity (2026-12-30, same shared AMD Ryzen 7 5800H
  host, scratch Postgres 18 not CPU-pinned, load average ~21):** server
  `taskset -c 0-3` + `GOMAXPROCS=4`, `tools/loadtest` `taskset -c 4-7` +
  `GOMAXPROCS=4`, concurrency 4, batch 25, 5 s, gzip. Accepted/s: traces
  1,099.7 (p95 138.1 ms), loki 1,059.8 (p95 139.3 ms), events 1,024.9
  (p95 142.3 ms), logs 799.9 (p95 415.2 ms), errors 40.0 (p50 1.67 s,
  fsync-bound under shared-disk contention; earlier shared-host sample
  1,953/s). Server CPU 12.6-17.4% average; server RSS peaked 186,568 KiB on
  traces and was 83,408 KiB after the runs. Full method/caveats in
  [d16-benchmark.md](../d16-benchmark.md). PromQL 10k-series 24 h p95 on 4
  cores was not re-measured; the 500 ms budget remains a target. A truly
  dedicated bare-metal 4-core run remains an owner gate for the capacity
  check.
- **Core idle footprint (2026-12-30, same AMD Ryzen 7 5800H host):** fresh
  migrated Postgres 18, `crowsnest serve` with worker loop started and settled
  12 s: 57,468 KiB (56.1 MiB) VmRSS, 1.1% CPU, 17 threads, 40 KiB data dir;
  15.5 MB database after 58 migrations; `/readyz` in 18 ms. After creating an
  HTTP monitor and running CLI reads, RSS was 192,344 KiB (187.8 MiB) and the
  database 15.9 MB. Both are under the 200 MB idle target, though the post-task
  number is close to the ceiling and the 31-host fixture was not loaded. Local
  Docker comparison numbers for alternatives are in
  [d16-benchmark.md](../d16-benchmark.md).


Local v2.0 telemetry baseline (2026-12-25, shared AMD Ryzen 7 5800H, 16
logical cores, disposable Postgres 16 + ClickHouse 24.8, dedicated telemetry
spool under `$CROWSNEST_SPOOL_DIR/telemetry`, 4 workers, batch 25, 5 s, gzip):
- `traces`: 147 req, 3,675 spans accepted by HTTP (734.9 spans/s, 0 errors, p50 123.5 ms, p95 201.2 ms, p99 228.3 ms); ClickHouse reached 3,960 rows (target 3,860, +100 from 4 in-flight client-deadline cancellations accepted server-side) in 80 ms drain wait.
- `logs`: 127 req, 3,175 logs accepted (634.9 logs/s, 0 errors, p50 152.6 ms, p95 200.3 ms, p99 278.6 ms); ClickHouse reached 3,241 rows (target 3,216) in 15 ms drain wait.
- `loki`: 92 req, 2,300 logs accepted (459.9 logs/s, 0 errors, p50 198.7 ms, p95 308.4 ms, p99 446.0 ms); ClickHouse reached 5,691 rows (target 5,541) in 15 ms drain wait.
- Server RSS: 137.2 MB peak after migrations/seeding, 75.9 MB after loadtest; zero `WARN`/`ERROR` log lines; `crowsnest_span_requests_total` mirrored into TSDB.
This is a shared-host sample with concurrent disk `fsync` draining, not a four-core capacity result.

Post-optimization v2.0 sample (2026-12-25, same host under load average 11.4, after spool group-commit `fsync`, lock-free `DrainBatch`, 100 ms / 256 KiB telemetry flush coalescing, debounced `LinkEntities`, coalesced ingest stats/key-touch writes, and 2 s invalidated module cache):
- `traces`: 387 req, 9,675 spans accepted (1,934.8 spans/s vs 734.9 baseline, +163%), 0 errors, p50 29.2 ms (-76%), p95 74.1 ms (-63%), p99 361.6 ms; ClickHouse 10,785 rows (target 10,685) in 230 ms drain wait. (An initial cold-window run hit a 3.08 s host-swap stall at 145.0 spans/s; warm repeat reported above.)
- `logs`: 240 req, 6,000 logs accepted (1,199.9 logs/s vs 634.9 baseline, +89%), 0 errors, p50 72.8 ms (-52%), p95 137.9 ms (-31%), p99 183.3 ms; ClickHouse 6,141 rows (target 6,041) in 280 ms drain wait.
- `loki`: 288 req, 7,200 logs accepted (1,439.7 logs/s vs 459.9 baseline, +213%), 0 errors, p50 66.7 ms (-66%), p95 112.3 ms (-64%), p99 125.2 ms; ClickHouse 13,366 rows (target 13,341) in 23 ms drain wait.
- Server RSS: 134.7 MB peak post-seed, 74.3 MB post-load; zero `WARN`/`ERROR` log lines. Shared-host sample, not a four-core capacity result.

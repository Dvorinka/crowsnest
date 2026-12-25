# crowsnest handoff

Updated: 2026-12-25. This is the single current checkpoint. The
[roadmap](ROADMAP.md) owns scope and exit criteria; the
[execution guide](docs/completion-plan.md) owns slices A1 to A4 and
[phases.md](docs/phases.md) owns v1.4 to v2.4+. This checkpoint records local
branch progress on `feat/roadmap-v1.5-onward`, branched from `origin/main`
`c5ff842` (tag v1.3.1). It does not authorize a merge, release, deployment or
changes to shared infrastructure.

## Current stage

| State | Evidence |
|---|---|
| Branch | `feat/roadmap-v1.5-onward`, clean working tree at v2.0 baseline closeout (local commits since v1.6 checkpoint: `16655e0` v1.6 leftovers, `52fc8e2` v2.0 foundation, `7587ee9` v2.0-4/9 backend, `272da9e` foundation checkpoint, `beb77b3` v2.0 read APIs/Loki/syslog/agent/query rules/SQL console/MCP, `c3cde82` v2.0 UI, plus this v2.0 closeout commit). |
| Schema | 44 SQL migrations through `20261225040000_query_rules.sql`. Append-only; fresh/populated round trip passed through `internal/testdb` migration tests. ClickHouse migrations: 2 versions (`2026122501_otel_tables`, `2026122502_span_dependency_metrics`). |
| Integrated `main` | `c5ff842` (tag v1.3.1 base). Nothing from this branch has been pushed, merged or published. |
| Worktree verification | Full `just check` passed (`JUST_CHECK_RC=0`, 6m34s) with `CROWSNEST_CLICKHOUSE_URL=""` and `CROWSNEST_CLICKHOUSE_READ_URL=""`, log `/home/tdvorak/.cache/crowsnest-checks/roadmap-v20-complete-just-check.log`. ClickHouse `-tags chtest ./internal/telemetry` passed 20/20 (2.298s) against disposable ClickHouse 24.8 alpine (`cn-test-ch`). Web checks passed (`check:generated`, `design` 93 files clean, `tsc -b`, `test:browser-status`, 81/81 node tests, `vite build`). |
| Browser QA | Disposable embedded binary `/var/tmp/crowsnest-v20` on `127.0.0.1:18082` (ClickHouse-enabled, `crowsnest_ro_qa`) passed 30/30 screenshots at 1440x900 and 390x844 light/dark (`/var/tmp/cn-qa-v20/shots/report.json`, zero console/page/overflow errors). Core-mode smoke on `127.0.0.1:18083` (`CROWSNEST_CLICKHOUSE_URL` unset) passed 6/6 (`/var/tmp/cn-qa-v20/shots-core/report.json`, `clickhouse.configured: false`, `.nav a.ch-hidden-note` wraps cleanly). |
| Latest spec input | v1.4 polish, v1.5, v1.6, v2.0-1..10 baseline closed; moving into performance sprint (group-commit spool + coalesced ingest stats) and v2.1 Alerting/On-Call/Silences/Sightline. |

## Completed on this branch

### v1.6 remaining (`16655e0`)

- `inboxRoutingRules:` and `inboxReplyTargets:` in `internal/configfile`
  with parse/static validation, additivity, dry-run zero writes, idempotent
  repeat apply, in-place updates and tests (`internal/configfile/inbox_test.go`).
  Updates `docs/config-as-code.md`.
- Worker jobs in `internal/work/inbox.go` registered in `Handlers`:
  `inbox.identify`, `inbox.context`, `inbox.link`, `inbox.route`,
  `inbox.notify`, `inbox.watch`, `inbox.outbox.retry`, `inbox.autoreply`,
  `inbox.imap.poll`, all safe to retry. Migration `inbox_miss_notices`
  dedupes missed-target alerts; `inbox.watch` with module setting
  `alertOnMiss` queues notifications; scheduler enqueues per-project inbox
  jobs with cadence and a global IMAP poll job only when
  `CROWSNEST_INBOX_IMAP_URL` is set (off by default).
- Optional IMAP poll client `internal/inbox/imap` (TLS `imaps://`, explicit
  plain `imap://` for local fixtures, RFC822 multipart/base64/text parsing,
  UID SEARCH UNSEEN/UID FETCH BODY.PEEK[]/UID STORE \Seen), recipient match
  against per-project inbox addresses, dedupe by Message-ID, mark seen only
  after ingest. Tests include fake IMAP server end-to-end.
- Project settings UI in Inbox Rules & Targets modal for
  `autoSendPreparedReply` and `alertOnMiss` (both off by default);
  `inbox.autoreply` only sends prepared replies once per conversation+entity
  when enabled; `inbox.notify` emails assignee once (deduped via context
  marker).
- Home (`web/src/pages/overview.tsx`) now reads `/projects/{id}/inbox/misses`
  per project when inbox is enabled and shows an Inbox missed-targets edge
  lane with count and worst overdue subject; i18n en/cs added.
- Docs: `docs/install.md`, `.env.example` list `CROWSNEST_INBOX_IMAP_URL`.

### v2.0 telemetry foundation (`52fc8e2`)

- `CROWSNEST_CLICKHOUSE_URL` and optional `CROWSNEST_CLICKHOUSE_READ_URL`
  (write/read-only users), `internal/telemetry` package: official
  `clickhouse-go/v2` v2.51.0 driver, URL parsing (clickhouse://, http(s)://,
  secure TLS), cached availability, status, migration tracking
  (`schema_migrations`), credential-scrubbed `TrimURL`.
- `crowsnest migrate up` applies ClickHouse migrations after Postgres when
  configured; `status` lists applied/pending ClickHouse versions. Core starts
  and passes with URL unset; configured but unreachable logs a warning and
  remains healthy/unavailable (`TestUnreachableLeavesServiceUnavailable`).
- ClickHouse tables `otel_traces` and `otel_logs` with Collector exporter
  columns, `ProjectId` first in sort key, workspace, `EntityIds`,
  `IngestDedupeToken`, 14-day TTL and `non_replicated_deduplication_window =
  1000`; plus `span_metrics_1m` and `dependency_metrics_1m` rollups (below).
- `internal/spool`: new `DrainBatch(ctx, max, fn)` commits the spool offset
  only after the batch callback/remote insert succeeds; keeps segment
  cleanup and pending accounting.
- `internal/telemetry.SpoolWriter`: durable spool streams `otel_traces` and
  `otel_logs`, batched native inserts, per-batch deterministic
  `insert_deduplication_token` via query settings, offset not advanced when
  ClickHouse unavailable (`TestSpoolWriterKeepsOffsetsWhenClickHouseUnavailable`).
- OTLP decoders (`DecodeOTLPTraces`, `DecodeOTLPLogs`): protobuf + JSON
  (hex trace/span IDs normalized to base64 for protojson), gzip, 20 MiB
  compressed / 100 MiB decompressed caps (`ErrTooLarge` -> 413), span/log
  limits, SpanKind preserved as written plus derived `EffectiveKind`,
  mixed-batch rejected counts, GenAI `gen_ai.*` custom events
  (`GenAIEvents`), `app_events` source constraint widened to include `otlp`.
- Receivers `POST /otlp/v1/traces` and `/otlp/v1/logs` in both `New` and
  `NewIngestOnly`; Bearer `cni_` ingest key protocols traces/logs or `cn_` API
  key scopes `traces:write` / `logs:write`; module gates `traces`/`logs`;
  disabled/unconfigured returns 202 with dropped count and source stats;
  configured-even-unreachable spools and acks durable (200, OTLP
  partialSuccess rejected count in protobuf or JSON); rate limit 429 with
  Retry-After; full spool 429 `spool_full`; GenAI events copied to Postgres.
- `-tags=chtest` harness `internal/telemetry/chtest_test.go` + CI ClickHouse
  24.8 job; CI also runs `FuzzCompile` 10s. Compose `full` profile includes
  ClickHouse; Helm existing Secret passes ClickHouse URL env and migrate
  initContainer has envFrom. Docs/env updated.
- Search schemas `TraceSchema`/`LogSchema` compile through delegated
  `internal/query`; `SearchTraces`/`SearchLogs` execute with mandatory
  project filter and bounded limit/timeout (timeout arg adapted to integer
  literal because clickhouse-go renders float64 as cast() which SETTINGS
  rejects). Real ClickHouse test inserts rows via spool+writer and verifies
  search + project isolation.

### v2.0-4 and v2.0-9 backend (`7587ee9`)

- Postgres migration adds `rpc` and `http` entity kinds beside `database` and
  `queue`. `internal/entity.ResolveDependencyEntity` enforces 500 distinct
  dependency entities per project and folds the 501st+ into type-specific
  `other:<kind>` nodes (`TestDependencyEntityCapFoldsIntoOther`).
- `telemetry.DeriveDependency`: accepts stable and legacy OTel attribute
  names; target precedence database namespace/name -> host -> system; queue
  destination -> host -> system; RPC service -> host -> system; HTTP host or
  peer service; GenAI host -> provider; strips credentials, paths, query
  strings and ports from target; classifies GenAI without more specific RPC/
  messaging as `http`. Tests cover every precedence and scrubbing.
- Receiver resolves service entities and dependency entities before spooling,
  stores dependency type/system/target/entity id on the span, appends entity
  ids, and writes `calls` entity links from service to dependency
  (`TestOTLPTracesResolveDependenciesAndCapEntities`).
- ClickHouse migration 2 adds dependency columns to `otel_traces` and views
  `span_metrics_1m` (entry spans: server, consumer, or inferred root; excludes
  internal/client/producer children) and `dependency_metrics_1m` with 90-day
  TTL and quantiles 0.5/0.95/0.99; `ServiceMetrics`/`DependencyMetrics` query
  `quantilesMerge` with project+time filters; chtest proves child internal
  span excluded and dependency rows exact.
- `internal/work/span_metrics.go` mirrors `crowsnest_span_requests_total`,
  `crowsnest_span_errors_total`, `crowsnest_span_duration_seconds_sum`,
  `crowsnest_span_duration_seconds_p95`, and
  `crowsnest_span_dependency_{calls_total,errors_total,duration_seconds_p95}`
  into the TSDB on a 30s tick via `StartMetricsLoops` (only when ClickHouse is
  configured/available; TSDB is alert mirror, ClickHouse authoritative).
- `GET /api/v1/service-map` (OpenAPI + generated client): scope
  `traces:read`, module gate `traces`, params `range` (1h/6h/24h/7d),
  `focus` (comma names/ids/entities), `hops` (1-2), `limit` (max 25000).
  `BuildServiceMap` merges whole-range service/dependency RED nodes with
  bounded newest-span sampled service edges (caller-side duration when client
  exists; written client/producer -> server/consumer pair filter, inferred
  cross-service fallback when a kind is absent), node health thresholds up/
  warn/down at 1%/5% errors, sparklines, sample metadata/truncation and
  project isolation via SQL. `FilterServiceMap` handles focus/hops. Pure
  fixture tests cover edge/API/worker/Postgres/Redis/queue/external HTTPS and
  200 nodes / 1000 edges timing. `services.tsx` still renders its labeled
  sample map (not yet wired to the endpoint).

## Verification

- v2.0 baseline full gate (`CROWSNEST_CLICKHOUSE_URL` unset):
  `DATABASE_URL=$(cat /tmp/cn-test-db-url) CROWSNEST_CLICKHOUSE_URL="" CROWSNEST_CLICKHOUSE_READ_URL="" TMPDIR=/var/tmp GOTMPDIR=/var/tmp/go-tmp just check`
  passed (`JUST_CHECK_RC=0`, 6m34s), log
  `/home/tdvorak/.cache/crowsnest-checks/roadmap-v20-complete-just-check.log`.
- ClickHouse integration (`-tags chtest ./internal/telemetry`): 20/20 PASS
  (2.298s) including fresh/repeat migration, writer+search round trip,
  entry-span/dependency metrics, spool crash/dedupe durability, DB-enforced
  read-only SQL user (`readonly = 1`), and traces/logs read APIs.
- v2.0 baseline bug fixes found during live QA:
  - Fixed `internal/store/project_modules.go:88` (`pm.module = $2` -> `$1`)
    so `crowsnest_span_requests_total` mirrors cleanly into the TSDB with
    zero `SQLSTATE 42P18` warnings (`TestProjectsWithModuleEnabled`).
  - Isolated telemetry spool at `$CROWSNEST_SPOOL_DIR/telemetry` in `serve`
    and `serveIngestOnly` (`cmd/crowsnest/main.go`), looped `Flush` for burst
    drains (`internal/telemetry/writer.go`), added non-double-counting
    `combinedSpoolStats()` (`TestCombinedSpoolStatsAndIsolatedSpools`), and
    fixed missing `*logs.Tailer` arg in `internal/agent/client_test.go`.
  - Fixed visual QA issues: `button.facet-row` 2-col grid and `.lrow`
    column widths, `TraceWaterfall` `spanId` deduplication and cycle guards,
    `ServiceMap` filter placeholder, labeled `Copy JSON`/`Copy CSV` buttons,
    SQL error-log preset casing, and `.nav a.ch-hidden-note` sidebar wrap.
- Baseline shared-host loadtest (`bash /var/tmp/cn-qa-v20/bench.sh`, AMD
  Ryzen 7 5800H 16 logical cores, disposable Postgres 16 + ClickHouse 24.8,
  4 workers, batch 25, 5 s, gzip):
  - `traces`: 147 req, 3,675 spans accepted (734.9 spans/s, 0 errors,
    p50 123.5 ms, p95 201.2 ms, p99 228.3 ms); ClickHouse 3,960 rows
    (target 3,860) in 80 ms drain wait.
  - `logs`: 127 req, 3,175 logs accepted (634.9 logs/s, 0 errors,
    p50 152.6 ms, p95 200.3 ms, p99 278.6 ms); ClickHouse 3,241 rows
    (target 3,216) in 15 ms drain wait.
  - `loki`: 92 req, 2,300 logs accepted (459.9 logs/s, 0 errors,
    p50 198.7 ms, p95 308.4 ms, p99 446.0 ms); ClickHouse 5,691 rows
    (target 5,541) in 15 ms drain wait.
  - Server RSS: 137.2 MB peak after migrations/seeding, 75.9 MB post-load;
    zero `WARN`/`ERROR` log lines; `crowsnest_span_requests_total` live in
    TSDB (`loadtest-api`, `api`, `storefront`, `worker`, `sentry`).
- Browser QA evidence: `/var/tmp/cn-qa-v20/shots/report.json` (30/30 full
  dark/light 1440x900 & 390x844) and `/var/tmp/cn-qa-v20/shots-core/report.json`
  (6/6 Core ClickHouse-unset), with visual inspections verified. Earlier
  v1.5/v1.6 QA remains at `/var/tmp/cn-qa-shots/report.json`.
- Not run / residual external gates: official OTel Go SDK / Collector
  `otlphttp` contract run, live Alloy/Promtail push, real ClickHouse
  cluster, dedicated 4-core capacity machine, CT 913 / nab9 Proxmox.

## Open work / next executable actions

1. **Finish v2.0 slices in order:**
   - v2.0-6/7 backend search endpoints for traces/logs (use
     `internal/query` + `telemetry.SearchTraces/SearchLogs`, list trace detail
     spans, logs tail SSE with bounded slow-client buffer), Loki push
     (`/loki/api/v1/push` protobuf/JSON), syslog UDP/TCP listener off by
     default with source allowlist, agent logs Docker/file/journald tail.
   - v2.0-6 replace `web/src/pages/traces.tsx` sample: search, duration
     histogram, waterfall (self time/critical path, repeated sibling
     collapse), per-trace service diagram, span detail, links to logs/errors
     by trace id, shared span-identity catalog with licence/trademark status
     fixture and fallback marks, keyboard tables, 5000-span usable, light/
     dark deterministic.
   - v2.0-7 replace `web/src/pages/logs.tsx`: facets, volume by level,
     detail, live SSE tail.
   - v2.0-8 query rules (count/absence) + owner/admin read-only SQL console
     with `readonly=2`, timeouts, row limits, audit row per query, store
     retention/size display, hidden-module explanation when ClickHouse absent;
     ensure DB user refuses writes/SETTINGS/other DBs (use read-only
     connection enforced by ClickHouse grants, string checks secondary).
   - v2.0-9 replace sample `web/src/pages/services.tsx` with real
     `/api/v1/service-map` graph: marks/product/language/type, health terms,
     throughput/error rate/p95/sparkline, log-scale edge width, neutral vs
     tinted degraded edges, hover/select upstream/downstream dimming,
     deterministic left-to-right depth layout, fit/zoom/pan, reduced motion,
     focus/hops/health/range/filter URL state, share link, JSON export of
     visible subgraph with range/sample metadata, PNG export, keyboard table
     fallback; node health defaults documented in endpoint contract (already
     in OpenAPI description).
   - v2.0-10 run OTel multi-service demo end to end; publish spans/logs per
     second + hardware in `docs/platform/architecture.md#budgets` (owner/
     external gates remain open).
2. **Then v2.1 Sightline/alerting/on-call, v2.2 Analytics & Replays, v2.4
   Scale & Governance, v2.3 Flags, v3.0 contract freeze/upgrade/localization.**
3. **Before final release gate:** run full `just check` with ClickHouse chtest
   CI-equivalent, `just web-check` (pinned Corepack pnpm@12.26.0;
   `check:generated` requires committed schema), `just sentry-contract` if
   feasible, and refresh browser QA for new UIs.

## Open gates and resume triggers

- Owner/publishing: branch is local only; no push, PR, merge, tag, release or
  deployment authorized beyond local commits on `feat/roadmap-v1.5-onward`.
- Live instance CT 913 / real Proxmox nab9: do not touch without explicit
  owner confirmation. Real Proxmox checks/actions on a separate test cluster
  remain open.
- External/unrun gates: real Sentry/OTel Collector/Loki/Grafana/email/IMAP/
  ClickHouse cluster/VictoriaMetrics/Mimir environments, real browser Web Push/
  Herald delivery, manual assistive-technology matrix, four-core capacity
  machine, 30-day trial, independent security review. Keep ROADMAP boxes open
  until evidence exists on integrated `main`.

## Local tooling note

Disposable Postgres `cn-test-pg` (`postgres:16-alpine`, URL in
`/tmp/cn-test-db-url`); disposable ClickHouse `cn-test-ch`
(`clickhouse/clickhouse-server:24.8-alpine`, URL in `/tmp/cn-test-ch-url`).
Stop/remove with `docker rm -f cn-test-pg cn-test-ch` when finished. Tests use
`TMPDIR=/var/tmp` because `/tmp` is small in this environment. QA screenshots
are in `/var/tmp/cn-qa-shots/`; stop any QA server on 127.0.0.1:18080 when
finished.

# Telemetry store (D2)

Crowsnest stores logs, traces, browser sessions, product events and rollups in
PostgreSQL by default. ClickHouse remains an optional high-volume backend that
implements the same interface when `CROWSNEST_CLICKHOUSE_URL` is set. No page
needs ClickHouse for a small or medium install.

## Backend selection

`cmd/crowsnest/main.go` calls `openTelemetryStore`:

- `CROWSNEST_CLICKHOUSE_URL` set -> `telemetry.Open` (ClickHouse, existing
  behavior).
- otherwise -> `telemetry.OpenPostgres(ctx, pool)` over the Core PostgreSQL
  pool.

Both implement `telemetry.TelemetryStore` in `internal/telemetry/store.go`,
grouped into `SessionsStore`, `EventsStore`, `LogsStore`, `TracesStore`,
`RollupsStore` and `LifecycleStore`. All data structs are plain Go values; no
ClickHouse driver type leaks through the interface. Shared sentinel errors are
`ErrDisabled`, `ErrUnavailable`, `ErrBadQuery` and `ErrTooLarge`.

`GET /api/v1/telemetry/status` reports `store.backend` (`postgres`,
`clickhouse` or `none`), availability, per-table disk/row usage, total bytes
and the 5 GiB `diskCeiling`. The legacy `clickhouse` block remains for
compatibility and reports `configured: false` when PostgreSQL is the store.

## PostgreSQL schema

Added by `migrations/20261229220000_telemetry_store.sql` (append-only):

| Table | Purpose | Key indexes |
| --- | --- | --- |
| `telemetry_sessions` | Replay session index, upserted by `(project_id, session_id)` keeping the newest `ended_at` | `(project_id, started_at DESC)`, `(project_id, distinct_id)`, `(project_id, person_id)` |
| `telemetry_product_events` | Normalized product events with `properties jsonb` | `(project_id, ts DESC)`, `(project_id, event, ts DESC)`, person/distinct indexes, GIN on `properties` |
| `telemetry_persons` | Identity profiles and merged properties | `(project_id, last_seen_at DESC)` |
| `telemetry_person_distinct_ids` | Distinct ID to person mapping | `(project_id, person_id)` |
| `telemetry_logs` | OTLP/Loki/syslog/agent logs, attributes and entities | `(project_id, ts DESC)`, `(project_id, lower(severity_text), ts DESC)`, `(project_id, service_name, ts DESC)`, `(project_id, trace_id)` |
| `telemetry_traces` | OTLP spans, nested events/links, dependency columns | `(project_id, ts DESC)`, `(project_id, service_name, ts DESC)`, `(project_id, trace_id, ts)`, dependency/status indexes |

Every query in `internal/telemetry/postgres*.go` binds `project_id` and fails
closed for an empty project. Spool retries are idempotent: traces use the
`(project_id, trace_id, span_id)` primary key, logs skip an already-stored
`(project_id, ingest_dedupe_token)` batch, and product events use
`(project_id, event_id)`.

Search uses the same grammar as ClickHouse through
`query.CompileWhere` with `DialectPostgres` (`internal/query/query.go`);
string `:` and free-text matching compile to case-insensitive `strpos`, and
trace `duration` compares nanoseconds divided by 1e6 (milliseconds).

Rollups (`ServiceMetrics`, `DependencyMetrics`, `ServiceSparklines`) are
computed on demand from `telemetry_traces` with entry-span filtering equivalent
to the ClickHouse materialized view (`server`/`consumer`, or root spans that
are not `client`/`producer`).

## Limits and retention

- Log query `limit` 1..1000 (default 200); trace list 1..200 (default 50);
  trace detail hard cap 5000 spans; analytics/person limits 1..200.
- OTLP body cap 20 MiB (`MaxBodyBytes`) and 100 MiB decompressed.
- Retention: `TelemetryStore.DropBefore(ctx, cutoff)` deletes older logs,
  traces, product events, sessions, persons and identity mappings in one
  transaction (PostgreSQL) or `ALTER TABLE ... DELETE` (ClickHouse).
  `retention.sweep` calls it with the settings retention window, and
  `POST /api/v1/telemetry/prune` (owner/admin) runs it on demand.
- Disk ceiling: `/telemetry/status` exposes the 5 GiB planning ceiling. The
  oldest-day drop on crossing the ceiling is documented as the next hook; the
  retention sweep currently uses the configured retention window.
- Text search on logs uses `strpos(lower(body), lower(?))` without a trigram
  extension requirement. PostgreSQL can still use the project/time index for
  the 24-hour window.

### Thresholds (planning estimates)

The measurements below are a planning envelope for a 2-core PostgreSQL 16/18
instance; the original daily-use plan estimates are kept where not yet
measured.

| Data | PostgreSQL default | ClickHouse pays off when |
| --- | --- | --- |
| Session index | flat table with upsert (well under 100k sessions) | never at small size |
| Product events / people | single table + GIN; rollups on demand | tens of millions of events/month |
| Logs | daily time index; ILIKE/`strpos` text filter | above about 5 GB/day or when sub-100 ms regex search over tens of millions of rows is required |
| Traces | time/service/trace indexes; on-demand RED | above about 1,000 spans/second sustained |
| SQL console | ClickHouse-only (`POST /telemetry/sql` returns 503 on PostgreSQL) | ClickHouse SQL stays available with ClickHouse |

### Measured 2026-12-29 (local Postgres 18, loopback scratch DB)

Seeded 1,000,000 `telemetry_logs` rows across ~11.5 days (about 87k rows in the
last 24 hours) with `COPY`, then ran `ANALYZE telemetry_logs`:

| Query over 24h, table of 1M rows | `QueryLogs` (API payload: total + histogram + 5 facets + list) | `SearchLogs` (structured search rows) |
| --- | --- | --- |
| `service:api level:error "deadline"` | 192 ms (87 matches) | 39 ms |
| `"deadline"` (free text) | 374 ms (87 matches) | 115 ms |

Both stay under the 500 ms target after planner statistics are present. On the
same seed before `ANALYZE`, the first 24h `QueryLogs` hit its 10 s timeout, so a
bulk import should run `ANALYZE telemetry_logs` (normal autovacuum does this on
an actively written table) and deployments with very slow disks should lower
the log range or retention window (`POST /api/v1/telemetry/prune`) to what
stays under 500 ms. `QueryLogs` with an empty query scans the full 24h window
for counts and facets; use a 1h range (the API default) for the live Logs page.

### Store usage and wide-range guidance (UI)

- `GET /api/v1/telemetry/status` returns `store.totalBytes`, `store.totalRows`
  and `store.diskCeiling` (5 GiB). Home and Settings show a compact notice when
  `totalBytes` passes 80% of `diskCeiling`, with a link to
  `/settings?tab=modules` where retention and ClickHouse are managed.
- Logs and Traces show a one-click "Use 1 hour" hint when the query is empty
  and the selected range is 24h, 7d or 30d. The pages keep their explicit
  range choice; the hint just switches the shared range to 1h.
- Both endpoints already enforce a 10 s server-side query timeout and bounded
  row limits (logs 1..1000, traces 1..200). For a store much larger than the
  measured 1M-row seed, lower retention or move to ClickHouse rather than
  widening the default window.

### Copying PostgreSQL to ClickHouse

When the install outgrows PostgreSQL, copy existing rows into ClickHouse
without dropping anything in PostgreSQL:

- API: `POST /api/v1/telemetry/copy` (owner/admin and `settings:write` scope).
  Body (optional): `{"dryRun":true}` for a row-count preview,
  `{"batchSize":500}` (1..5000), `{"limitBatches":10}` to stop after N write
  batches per signal (0 = copy until done). Query parameters `dryRun`,
  `batchSize` and `limitBatches` are accepted as well.
- CLI: `crowsnest telemetry copy --field dryRun=true` previews counts;
  repeat `--field limitBatches=10` runs (or omit it) until `remaining` is 0.
  Use `--project ID` to choose the project. The standard `--dry-run` global
  flag only previews the HTTP request; use `--field dryRun=true` for the
  server-side count preview.
- Scope: the copy is per resolved project (`X-Crowsnest-Project` / `--project`)
  and fails closed when no project resolves. It never reads or writes another
  project's rows.
- Signals, in order: `logs`, `traces`, `events`, `persons`, `distinct_ids`,
  `sessions`. Checkpoints live in
  `migrations/20261229234500_telemetry_copy_checkpoints.sql`
  (`telemetry_copy_checkpoints`, primary key `(target, project_id, signal)`)
  and only advance after a successful ClickHouse write. A failed batch stores
  `last_error` and keeps the previous cursor, so the next run resumes from the
  same row.
- Idempotency: log/trace batches send a deterministic ClickHouse
  `insert_deduplication_token` derived from the cursor, product events use the
  existing batch token, and sessions/persons use ReplacingMergeTree. ClickHouse
  still applies its own table TTLs (14 days for logs/traces, 30 days for
  sessions, 180 days for events, 365 days for persons), so rows older than the
  TTL are accepted and later expired by ClickHouse.
- Errors: if `CROWSNEST_CLICKHOUSE_URL` is unset the endpoint returns `400
  clickhouse_not_configured`; if it is set but unreachable `503
  clickhouse_unavailable`; a mid-run failure returns `503
  telemetry_copy_failed` with the failed checkpoint recorded. The copy is
  never destructive: no row is deleted or modified in PostgreSQL, and no
  ClickHouse table is truncated.
- Tested with an in-memory copy target (`internal/telemetry/copy_test.go`):
  dry-run counts, project isolation, limited-batch resume, and error handling
  that does not advance the failed signal's checkpoint. The API tests cover
  the 400 when ClickHouse is absent and 403 for a viewer.

## Switching to ClickHouse

1. Set `CROWSNEST_CLICKHOUSE_URL` (and optionally
   `CROWSNEST_CLICKHOUSE_READ_URL` for a read-only user).
2. Run `crowsnest migrate up` to apply ClickHouse migrations.
3. Restart `serve`, `ingest` and `worker`; `openTelemetryStore` selects
   ClickHouse automatically. Existing PostgreSQL rows remain in Postgres; copy
   them with `POST /api/v1/telemetry/copy` or `crowsnest telemetry copy` (see
   above). Keep Postgres as the source of record until the copy reports
   `remaining: 0` for every signal.
4. Clear or change the module gates only if needed: logs, traces, analytics and
   sessions work on both backends without ClickHouse.

## Shared contract tests

`internal/telemetry/store_contract_test.go` runs the same scenarios against
PostgreSQL via `testdb.New` and against ClickHouse only when a server is
reachable at `CROWSNEST_TEST_CLICKHOUSE_URL` (default
`clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest`). It covers
ingest-to-query for logs/traces/events/sessions, project isolation, empty
results versus invalid-query errors, limits/pagination and retention/disk
usage. `internal/api/telemetry_postgres_test.go` exercises the real OTLP log,
OTLP trace and PostHog page-view endpoints followed by `/logs`, `/traces`,
`/traces/{id}`, `/analytics/overview`, `/sessions` and `/telemetry/status`
with no ClickHouse configured.

## Cloudflare import (D10)

The companion Cloudflare connection uses
`migrations/20261229230000_cloudflare_import.sql`:

- `cloudflare_credentials` stores one encrypted token per project
  (AES-256-GCM keyed from `CROWSNEST_SECRET_KEY`) plus a short non-secret
  `token_hint` and optional `api_base`. The token is never returned by the API.
- `cloudflare_zones` records imported/tracked zones and links them to tracked
  domains (`domains.source = 'cloudflare'`, `source_id = zone_id`).

API routes (all module-gated by `domains`):

- `GET /api/v1/cloudflare/connection` -> `{configured, hint, apiBase,
  lastZoneSyncAt, lastError, updatedAt}`.
- `PUT /api/v1/cloudflare/connection` body `{token, apiBase?}` -> same summary.
- `DELETE /api/v1/cloudflare/connection` -> `{ok}`; imported domains stay.
- `GET /api/v1/cloudflare/zones` -> `{zones:[{id, name, status,
  nameServers, imported, domainId}]}`.
- `POST /api/v1/cloudflare/import` body `{zoneIds:[...]}` ->
  `{imported:[{zoneId, zoneName, domainId, created}], skipped:[...],
  domains:[...]}`; idempotent, duplicates return `created:false`.

The scheduler enqueues `cloudflare.sync` at most every six hours per project
with a stored token and tracked zones. The worker fetches each zone's DNS
records and passes them through `track.ConfirmSnapshot`, so a one-off change
stays pending and only the second matching observation confirms the change and
queues the existing domain-change notifications.

## Real single-node ClickHouse integration test (measured 2026-12-30)

`internal/telemetry` and `internal/api` contain `chtest`-build-tag integration
tests that run against a real ClickHouse server via
`CROWSNEST_TEST_CLICKHOUSE_URL` (default
`clickhouse://crowsnest:crowsnest@127.0.0.1:9000/crowsnest`). The API test
`TestClickHouseAPIE2EIngestQueryCopyPruneStatus` is the end-to-end path:

1. OTLP traces (`/otlp/v1/traces`), OTLP logs (`/otlp/v1/logs`) and Loki push
   (`/loki/api/v1/push`) with an API-created ingest key, drained through the
   telemetry spool into ClickHouse.
2. `GET /api/v1/logs` and `GET /api/v1/traces` + `/traces/{id}` read the real
   ClickHouse rows.
3. PostgreSQL -> ClickHouse copy (`POST /api/v1/telemetry/copy`): dry-run
   counts, batched `batchSize=2&limitBatches=1` resume across runs, idempotent
   rerun (zero new rows, no duplicates).
4. `POST /api/v1/telemetry/prune` with an explicit `before` removes old rows
   and keeps recent rows.
5. `GET /api/v1/telemetry/status` reports `store.backend = "clickhouse"`,
   `configured = true`, `available = true` and per-table stats.

Run it repeatably with the runner script (isolated `cn-verify-clickhouse`
container on `cn-verify-net`, removed on exit unless `KEEP=1`):

```sh
DATABASE_URL=postgres://user:pass@127.0.0.1:5432/postgres?sslmode=disable \
  scripts/e2e-clickhouse.sh
```

Measured 2026-12-30 on `tdub` (Ubuntu 26.04.1, Docker 29.10.2) with
`clickhouse/clickhouse-server:24.8-alpine` (ClickHouse 24.8.14.39, image id
`e452dca0f3e0`), scratch PostgreSQL 18:

- `go test -tags=chtest ./internal/telemetry -count=1` -> pass (12.3 s),
  covering migrations, writer/search round-trip, entry-span/dependency
  metrics, spool crash dedupe, read-only SQL user restrictions and the full
  store contract against ClickHouse and PostgreSQL.
- `go test -tags=chtest ./internal/api -run '^TestClickHouseAPIE2E' -count=1`
  -> pass (16.8 s).
- `scripts/backup-telemetry.sh` backup -> restore into a fresh database
  (`crowsnest_restore`) and a fresh TSDB directory: identical logical row
  counts (see [backup-restore.md](backup-restore.md)).

Bugs found by this real-ClickHouse run and fixed in the branch:

- Trace search `duration` comparisons used `Duration` (nanoseconds) against
  millisecond values, so `duration>=50ms` matched spans under 50 ms. The
  ClickHouse `TraceSchema` now uses `(Duration / 1000000.0)` (matches the
  PostgreSQL schema).
- `DeleteReplaySessionsByDistinctID` counted physical ReplacingMergeTree
  versions instead of distinct `SessionId` values; it now uses
  `uniqExact(SessionId)` so the return value matches PostgreSQL.
- `DiskUsage` scanned ClickHouse `sum(rows)`/`sum(bytes_on_disk)` (UInt64)
  into `int64`; the query now casts with `toInt64(...)`.
- The `chtest` spool crash test called a removed method (`w2.insertTraces`);
  it now calls `w2.Svc.InsertTraces`.
- The store contract retention fixture used a 30-day-old row, which
  ClickHouse's 14-day table TTL already expires; it now uses a 72-hour-old row
  (older than the 24h cutoff, inside the TTL) so `DropBefore` is exercised on
  both backends.

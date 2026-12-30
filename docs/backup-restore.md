# Backup and restore

A Crowsnest backup consists of its PostgreSQL database and the deployment
configuration needed to start the same version. The database archive contains
accounts, sessions, API keys, notification destinations and pending deliveries,
domain history, monitor results, screenshots, and the migration ledger. Treat
the archive as sensitive and store it with access controls and encryption at rest.
Postgres also covers tenancy rows and custom events already drained into the
database. Embedded metrics and any undrained spool live on disk and are not
in `pg_dump`. ClickHouse and object-storage recovery are future
[platform work](platform/architecture.md#stores).

Save the Compose file, environment settings, and certificates separately in
your deployment's secret storage. Preserve `CROWSNEST_SECRET_KEY` to keep
signed webhook deliveries compatible with existing receivers. Include the
worker and probe connection profiles, probe token, and any local GeoIP
databases. `CROWSNEST_DATA_DIR` holds the metrics TSDB, event spool and
regenerable favicon files by default. Preserve any configured state paths
outside it separately. Quiesce ingest and workers for a coordinated backup;
verify the spool is drained before the dump, or preserve the stopped spool
with the database snapshot and validate replay in isolation.

## Back up

For a same-major restore, use PostgreSQL client tools that match the
server major version. Test the specific client and server versions when
using a restore to upgrade PostgreSQL. Set the normal PostgreSQL connection variables
(`PGHOST`, `PGPORT`, `PGUSER`, `PGDATABASE`, and the TLS settings your database
requires). Use a protected `PGPASSFILE` for password authentication. The
database user needs read access to the entire application database.

```sh
umask 077
backup_dir=$(mktemp -d crowsnest-backup.XXXXXXXX)
pg_dump --no-password --format=custom --no-owner --no-privileges \
  --file "$backup_dir/crowsnest.dump"
pg_restore --list "$backup_dir/crowsnest.dump" > "$backup_dir/contents.txt"
```

Check that both commands succeed before copying the archive to backup
storage. The contents list is an archive readability check. A test restore
verifies the table data and constraints.

With the bundled Compose database, you can obtain the same custom archive
from the PostgreSQL client inside the database container:

```sh
umask 077
backup_dir=$(mktemp -d crowsnest-backup.XXXXXXXX)
docker compose exec -T db pg_dump --no-password --format=custom \
  --no-owner --no-privileges --username crowsnest --dbname crowsnest \
  > "$backup_dir/crowsnest.dump"
```

For a host installation with a data directory to preserve:

```sh
tar -C "${CROWSNEST_DATA_DIR:-./data}" -cf "$backup_dir/data.tar" .
```

### Embedded metrics TSDB

When running in embedded TSDB mode (default when
`CROWSNEST_METRICS_REMOTE_WRITE_URL` and `CROWSNEST_METRICS_REMOTE_QUERY_URL`
are unset), metrics blocks and WAL files live under
`CROWSNEST_METRICS_DIR` (default `${CROWSNEST_DATA_DIR:-./data}/metrics`).
Stop the single writer before archiving the directory with `tar`, or call
`Store.Snapshot(dir)` inside maintenance tooling to write a consistent TSDB
snapshot including head blocks. To restore, extract the archive into
`CROWSNEST_METRICS_DIR` owned by the service user before starting
`crowsnest serve`.

To evaluate historical backfill, generate blocks in an **empty scratch**
directory from a fixture whose series are already labeled for the target
project. Never direct the backfill command at a running store:

```sh
promtool tsdb create-blocks-from openmetrics project-fixture.txt ./scratch-metrics
```

Project-scoped queries will not see samples without a matching
`__crowsnest_project__` label. Verify visibility to the intended project and
isolation from another project, then prove restore before adopting this for
real history. For remote-store mode use the remote provider's backup procedure.

### ClickHouse telemetry plane (optional)

When `CROWSNEST_CLICKHOUSE_URL` is configured, traces, logs and derived span
metrics live in ClickHouse (`otel_traces`, `otel_logs`,
`span_metrics_1m`, `dependency_metrics_1m`, plus product-event tables when
present). Back them up alongside Postgres with a native `BACKUP` to a ClickHouse
`Disk('backups', ...)` or `S3` destination, or with `clickhouse-client` dumps:

```sh
clickhouse-client --host "$CLICKHOUSE_HOST" --query \
  "BACKUP DATABASE default TO Disk('backups', 'crowsnest-$(date -u +%F).zip')"
# or per-table logical dumps:
for table in otel_traces otel_logs span_metrics_1m dependency_metrics_1m; do
  clickhouse-client --host "$CLICKHOUSE_HOST" --query "SELECT * FROM $table FORMAT Native" \
    > "$backup_dir/clickhouse-$table.native"
done
```

Restore into an empty ClickHouse instance before starting `crowsnest serve`,
then verify row counts per signal with `GET /api/v1/telemetry/status` and a
trace/log query. If ClickHouse was unavailable or omitted, the PostgreSQL-first
telemetry tables remain the source of truth and restoring Postgres alone
restores logs, traces, events, persons and sessions. A helper that archives the
TSDB directory and ClickHouse tables with these commands is
[`scripts/backup-telemetry.sh`](../scripts/backup-telemetry.sh).

## Measured local round-trip (2026-12-30)

Scratch PostgreSQL 18, local TSDB directory and a single-node ClickHouse
24.8.14.39 container (`clickhouse/clickhouse-server:24.8-alpine`, isolated
`cn-verify-clickhouse`; removed after the run).

- **PostgreSQL:** created `cn_backup_src`, applied all migrations, seeded
  users, a domain, a monitor with 3 check results, 10 telemetry logs, 5
  telemetry traces, a runtime setting and a feature flag. `pg_dump
  --format=custom --no-owner --no-privileges` produced
  `crowsnest.dump` (858 `pg_restore --list` entries), restored with
  `pg_restore --single-transaction --no-owner --no-privileges` into a fresh
  `cn_backup_dst`. Every checked row count matched (1 user, 1 domain,
  1 monitor, 3 checks, 10 logs, 5 traces, 1 runtime setting, 1 flag). Starting
  the built server against the restored database returned `/readyz`
  `{"status":"ready"}` and `/openapi.yaml` HTTP 200.
- **TSDB:** `scripts/backup-telemetry.sh backup` archived the metrics directory
  to `metrics-tsdb.tar`; `restore` extracted it into a fresh directory with
  the marker file intact.
- **ClickHouse:** the script now dumps `otel_traces`, `otel_logs`,
  `span_metrics_1m`, `dependency_metrics_1m`, `product_events`, `persons`,
  `person_distinct_ids` and `session_replay_events` with
  `SELECT * ... FORMAT Native`. Backup -> restore into a fresh database
  (`crowsnest_restore`, schema migrated fresh) produced equal logical row
  counts: `otel_traces` 20/20, `otel_logs` 16/16, `product_events` 18/18,
  `session_replay_events` 6/6, `persons` 11/11 and `person_distinct_ids`
  13/13 (`count(... FINAL)` for the ReplacingMergeTree tables; raw physical
  `count()` on the source includes unmerged versions: 13 and 15). Restoring
  into another TSDB directory with the script used a host wrapper named
  `clickhouse-client` that execs `docker exec -i cn-verify-clickhouse
  clickhouse-client ...`; a normal install has `clickhouse-client` on PATH.
  A `clickhouse-client` free host can use the native `BACKUP DATABASE`
  command above instead.

Commands used for the local check are the same as the sections above plus
`just backup-check` for CI; the scratch databases, temporary backup
directory and ClickHouse container/database were removed afterwards.

## Restore

1. Provision an empty database owned by the account Crowsnest will use.
   Keep the destination instance and its workers stopped during restoration.
   Preserve the old database so you can switch back if validation fails.
2. Point the PostgreSQL client connection variables at the destination.
   Restore the archive into the empty database without running the app's
   migrations first. Restore trusted archives from your own deployment.
3. If you saved `data.tar`, extract it into a fresh data directory owned by
   the Crowsnest service user. Restore the deployment secrets and configuration.
4. Start the same Crowsnest version with `serve --no-worker` and check
   `/readyz`. Sign in as the owner. Check a known domain report, its monitor
   history, and a saved screenshot. If upgrading, apply migrations with the
   desired release before starting that release.
5. Before enabling workers, decide whether to resume the restored pending
   jobs and notification deliveries. A restore from an earlier point in time
   can replay deliveries that were sent after the archive was taken. Keep a
   test restore isolated from production notification destinations.

```sh
pg_restore --no-password --dbname "$PGDATABASE" --single-transaction \
  --no-owner --no-privileges "$backup_dir/crowsnest.dump"
tar -C "$restored_data_dir" -xf "$backup_dir/data.tar"  # only if saved
```

The restored application database is owned by the destination account.
Provision PostgreSQL cluster roles and privileges separately if you use
additional accounts.

## Exercise the procedure

Run `just backup-check` with `DATABASE_URL` set to a local test PostgreSQL
instance with `sslmode=disable` whose role may create databases. Use a Linux test runner with Docker and `tar`. The test runs PostgreSQL clients
from a container image matching the scratch server major version. The test creates two
scratch databases, populates application records, restores into the empty
database, and checks startup readiness, owner access, monitor history,
scheduled jobs, and image bytes. CI runs the same test. It does not prove
TSDB or undrained-spool recovery; run separate checks before v1.2 sign-off
and test coordinated recovery across stores in v2.4.

PostgreSQL references: [pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
and [pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html).

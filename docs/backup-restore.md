# Backup and restore

A Crowsnest backup consists of its PostgreSQL database and the deployment
configuration needed to start the same version. The database archive contains
accounts, sessions, API keys, notification destinations and pending deliveries,
domain history, monitor results, screenshots, and the migration ledger. Treat
the archive as sensitive and store it with access controls and encryption at rest.
For the current checkout, the Postgres backup also covers tenancy rows and
custom events. The [platform plan](platform/architecture.md#stores) adds
separate recovery for the TSDB, ClickHouse and object storage as those
stores ship.

Save the Compose file, environment settings, and certificates separately in
your deployment's secret storage. Preserve `CROWSNEST_SECRET_KEY` to keep
signed webhook deliveries compatible with existing receivers. Include the
worker and probe connection profiles, probe token, and any local GeoIP
databases. `CROWSNEST_DATA_DIR` holds regenerable favicon files. Archive it if
you want them available immediately after a restore.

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
scheduled jobs, and image bytes. CI runs the same test.

PostgreSQL references: [pg_dump](https://www.postgresql.org/docs/16/app-pgdump.html)
and [pg_restore](https://www.postgresql.org/docs/16/app-pgrestore.html).

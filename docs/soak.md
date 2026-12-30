# Soak and load runner

`scripts/soak-30d.sh` is the reproducible long-running soak harness. It cycles
`tools/loadtest` against a running crowsnest server, checks `/healthz` and
`/readyz` every cycle, samples the server process RSS/CPU from `/proc` when a
PID is supplied, and records data-directory size and PostgreSQL database size
when configured. Every sample is appended to `samples.csv` and `soak.log` in
the output directory.

## 30-day owner-gate run (not executed here; requires 30 days of wall time)

```sh
SOAK_SERVER_URL=https://crowsnest.example \
SOAK_API_KEY=cni_... \
SOAK_SERVER_PID=$(pidof crowsnest) \
SOAK_DATA_DIR=/var/lib/crowsnest \
SOAK_DATABASE_URL=postgres://crowsnest:***@db/crowsnest?sslmode=disable \
scripts/soak-30d.sh
```

Defaults: `SOAK_DURATION_SECONDS=2592000` (30 days), one cycle every 60 s
(`SOAK_INTERVAL_SECONDS=60`), 10 s of `tools/loadtest` per cycle
(`SOAK_LOAD_SECONDS=10`), protocol `http` (native events), concurrency 4,
batch 25, gzip. `SOAK_PROTOCOL` accepts the `tools/loadtest` protocols
(`http`, `posthog`, `segment`, `webhook`, `errors`, `traces`, `logs`, `loki`).
The script exits non-zero if any cycle has a loadtest error, non-200
`/healthz` or non-200 `/readyz`; health checks and samples continue across
cycles so a transient failure is recorded with its timestamp. The exact
30-day run remains an owner gate because it requires a real 30-day deployment
and wall-clock time.

## Short smoke run (measured 2026-12-30)

Fresh scratch PostgreSQL 18, local `crowsnest serve --no-worker` build,
analytics module enabled, `events` ingest key; script invoked with
`SOAK_DURATION_SECONDS=60 SOAK_INTERVAL_SECONDS=10 SOAK_LOAD_SECONDS=2
SOAK_CONCURRENCY=4 SOAK_BATCH=25`. Output:
`~/.cache/crowsnest-work/soak-smoke/{samples.csv,soak.log,load-*.out}`.

Result: **6 cycles, 0 failures, exit 0**; `/healthz` and `/readyz` returned
200 every cycle, accepted events 2675 / 0 / 5225 / 3325 / 2825 / 250, server
RSS 76,656-186,420 KiB, data dir grew 484 -> 2,392 KiB and database
16,193,215 -> 21,591,743 bytes over the 60 s smoke. (Cycle 2 accepted 0
with `load_rc=0`; that cycle's load output is kept in `load-2.out` for
inspection.) The smoke proves the harness builds, cycles, samples, writes both
artifacts and enforces its failure flag; it is not a 30-day capacity result.

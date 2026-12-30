# D16 timed comparison - measured local benchmark (2026-12-30)

The capability comparison is in [comparison.md](comparison.md). The timed
comparison in [daily-use-plan.md](daily-use-plan.md#d16-compare-on-real-work)
asks for the same workload timed in Crowsnest, Beszel, Uptime Kuma, Grafana
with Prometheus and Netdata on the same hardware, with memory and disk
recorded after a week.

## Method (reproducible, measured 2026-12-30 UTC)

- **Host:** `tdub`, AMD Ryzen 7 5800H, 16 vCPUs, 14,483,398,656 bytes RAM
  (13.5 GiB), ext4 root with 36 GiB free at run time, Ubuntu 26.04.1 LTS,
  Linux 7.0.0-56-generic, Docker 29.10.2. PostgreSQL 18 scratch server on
  127.0.0.1:55394 for Crowsnest.
- **Scope:** idle resource use, startup, image/data disk and setup steps for
  one small local deployment of each tool. This is a local time-boxed
  benchmark, not a 30-day or 31-host production run.
- **Containers:** each alternative ran alone in `docker run -d` with fixed
  `--memory` and `--cpus` limits, a loopback-only random port and a named
  data volume where the image writes state. Startup time is wall time from
  `docker run` until the tool's health endpoint returned a non-5xx status.
  RSS/CPU/PIDs are `docker stats --no-stream` taken 20 seconds after that.
  Image disk is the uncompressed Docker image size; volume disk is measured
  with `du -sk` after startup. All containers, volumes and networks were
  removed after measurement.
- **Crowsnest:** built binary from this checkout
  (`ui/daily-use-overhaul`), fresh Postgres 18 database, `crowsnest migrate up`
  (58 migrations), `crowsnest serve` with worker loop enabled, 12 s settle
  before `/proc/<pid>/status` VmRSS; CLI timings are wall time of the compiled
  binary against that server on the same host.
- **Not measured / caveats:** UI setup flows and time-to-first-monitor for
  third-party tools were not automated (setup steps list what an operator
  still has to do); Postgres memory is not counted inside Crowsnest's RSS;
  Docker image disk includes base images. The extended section at the end of
  this page records the local 31-host fixture API timings, 7-day simulated
  DB/TSDB growth, loopback notification latency and 4-core pinned loadtest;
  the 30-day production soak remains an owner gate. Anything not in the
  tables below is not measured.

## Crowsnest (this checkout, single binary + Postgres)

| Metric | Measured |
|---|---|
| Binary size | 110,629,075 bytes (105.5 MiB), `go build` 18.7 s |
| Migrations | 58 applied in 60.2 s; database 15,505,087 bytes (14.8 MiB) after migrate |
| Start to `/readyz` 200 | 18 ms |
| Idle RSS after 12 s (serve + worker) | 57,468 KiB (56.1 MiB), 1.1% CPU, 17 threads |
| Data dir after start | 40 KiB (spool/metrics directories) |
| RSS after creating one HTTP monitor, check task and CLI reads | 192,344 KiB (187.8 MiB); database 15,890,111 bytes |
| `crowsnest monitors list --json` | 40, 58, 71 ms (three runs) |
| `crowsnest health get --json` | 78 ms |
| `crowsnest monitors create` (one HTTP monitor) | 143 ms |
| Setup steps | 5 migrations env -> migrate -> serve -> setup owner -> create monitor (CLI/API) |

## Alternatives (Docker, fixed limits, same host)

| Tool (image digest) | Limits | Startup to healthy | Idle RSS | Idle CPU | PIDs | Image disk | Data volume after start | Setup steps |
|---|---|---|---|---|---|---|---|---|
| Beszel hub `henrygd/beszel@sha256:656c76dd6673ad5ae6455b1eb467f681145822bcaa9269bf7c6841e6241a9fe4` | 256 MiB, 0.5 CPU | 2,482 ms | 11.3 MiB | 0.03% | 7 | 37,554,951 B (35.8 MiB) | 1,020 KiB | docker run + create admin in first-run UI |
| Uptime Kuma `louislam/uptime-kuma@sha256:d4cc60d8f4f2b103425ae4206ddbb2f2cc8f01b3280c7b9f9b4f1a5dc9eb279e` (`:2`) | 512 MiB, 1.0 CPU | 14,358 ms | 186.7 MiB | 0.00% | 12 | 1,749,220,311 B (1.63 GiB) | 16 KiB | docker run + create admin + add monitor |
| Netdata `netdata/netdata@sha256:330ad9fd9f021b76be378980fbcbd3b0f9eecb7993b5ed7185b398640ffdd4c6` | 512 MiB, 1.0 CPU | 5,789 ms | 125.8 MiB | 2.24% | 153 | 1,164,552,367 B (1.08 GiB) | not measured (ephemeral) | docker run + open dashboard |
| Prometheus `prom/prometheus@sha256:a6f2ddb4d32d78318cb4b13444db5bc15121785be19b74599ae1067a9a20761c` | 256 MiB, 0.5 CPU | 2,692 ms | 59.3 MiB | 0.39% | 6 | 280,761,220 B (267.8 MiB) | 48 KiB | docker run + add scrape config |
| Grafana `grafana/grafana@sha256:5733544633c2af3000acf7cb689848aaa9a87f8562d15e3f27b3f0f1341263a7` | 512 MiB, 1.0 CPU | 64,093 ms | 178.8 MiB | 1.18% | 121 | 1,474,252,701 B (1.37 GiB) | 99,188 KiB (96.9 MiB) | docker run + admin login + add Prometheus datasource |
| Alertmanager `prom/alertmanager@sha256:4e3d029e69c7f61dd53a2b31a3dc427a2b81736cffca185c0854075e07969e36` | 128 MiB, 0.25 CPU | 2,150 ms | 43.1 MiB | 0.04% | 7 | 87,638,897 B (83.6 MiB) | 4 KiB | docker run + routing config |

Beszel agent, Uptime Kuma monitor history, Netdata parent/child and real
notification delivery were not measured in this time-boxed run.

## Readout

- **Idle memory:** Crowsnest Core measured 56.1 MiB RSS with its embedded
  worker (Postgres excluded); Uptime Kuma alone was 186.7 MiB idle, Netdata
  125.8 MiB, Grafana 178.8 MiB. The five-component Prometheus/Grafana/
  Alertmanager + Uptime Kuma + Netdata combination summed to about 593.7 MiB
  idle RSS (excluding Beszel's 11.3 MiB hub) with no shared process or UI.
- **Disk:** Crowsnest is one 105.5 MiB binary plus a 14.8 MiB migrated
  database (and an empty 40 KiB data dir) before data arrives. The container
  images alone total about 4.5 GiB, plus Grafana's ~97 MiB volume after first
  start.
- **Startup:** Crowsnest served `/readyz` in 18 ms on a warm migrated database
  (migrations took 60.2 s once). Prometheus 2.7 s, Beszel 2.5 s,
  Alertmanager 2.2 s, Netdata 5.8 s, Uptime Kuma 14.4 s, Grafana 64.1 s were
  measured on the same host under container limits.
- **Limits of these numbers:** single local run, no production fixture, no
  multi-host variance, and no 7-day growth. Treat them as order-of-magnitude
  local evidence, not a benchmark certificate. The 31-container / 5-site
  workload and 30-day soak remain an owner gate.

## Reproduce

The earlier Crowsnest task script is kept at
[`scripts/d16-benchmark.sh`](../scripts/d16-benchmark.sh). The container
measurement script used for the table above lives in the working notes
(`~/.cache/crowsnest-work/d16-containers.sh` on the benchmark host) and is
equivalent to the `docker run` / `docker stats --no-stream` / `du -sk`
commands described in Method. No third-party container is left running.

## D16 extended local measurements (2026-12-30)

Same host as above (`tdub`, AMD Ryzen 7 5800H, 16 vCPU, 13.5 GiB RAM,
Ubuntu 26.04.1, Docker 29.10.2), branch `ui/daily-use-overhaul`, scratch
PostgreSQL 18 on 127.0.0.1:55394, local build from this checkout. Host load
average was elevated by other processes during the capacity run (about 21 at
the time); treat all numbers as shared-host evidence, not a bare-metal
certificate.

### 31-host fixture API timing

Script: [`scripts/d16-extended-measure.py`](../scripts/d16-extended-measure.py)
(`DATABASE_URL=... CROWSNEST_BIN=... PSQL=psql scripts/d16-extended-measure.py`).
Fixture seeded through the HTTP API: 31 hosts, 62 containers (2 per host via
SQL insert because containers have no create API), 5 domains, 31 HTTP monitors;
hosts marked `up` with small latest metrics; fresh migrated DB 16,103,103 bytes
before growth.

Method: 5 warm-up requests, then 100 sequential authenticated requests per
task; p50/p95/p99 are nearest-rank over the 100 samples; the overview page
number is the sum of 10 sequential API calls the Home/Overview page issues
(`workspaces`, `project-modules`, `monitors`, `domains`, `hosts`,
`change-events`, `changes`, `health`, `incidents`, `oncall/current`).

| Task | n | p50 ms | p95 ms | p99 ms | avg ms |
|---|---|---|---|---|---|
| `GET /api/v1/hosts` (31 hosts, containers counted) | 100 | 14.014 | 37.689 | 42.540 | 17.229 |
| `GET /api/v1/hosts/{id}` (detail, 2 containers, series) | 100 | 9.846 | 28.290 | 32.228 | 12.103 |
| `GET /api/v1/health` (home health truth) | 100 | 10.475 | 23.528 | 43.951 | 12.805 |
| Overview page API total (10 calls, sequential) | 100 | 138.683 | 228.556 | 260.923 | 152.543 |

Individual overview endpoint p95 values ranged 23.3-35.4 ms (change-events
27.9, changes 35.4, domains 28.1, health 28.9, hosts 32.2, incidents 35.4,
monitors 28.2, oncall/current 32.1, project-modules 23.3, workspaces 35.3 ms).

### 7-day simulated growth

Same script, same scratch DB after the fixture: for each of 7 backdated days
(oldest first) it inserts 5,000 logs, 1,000 traces, 500 product events and 20
sessions with SQL `INSERT ... SELECT generate_series` into the PostgreSQL-first
telemetry tables, and sends 31 hosts x 4 gauges x 24 hourly points (2,976 metric
samples per day) through the real `POST /otlp/v1/metrics` endpoint. **This is
simulated backdated data, not live scrapes or production traffic.** PostgreSQL
rows are inserted with SQL rather than through ingest endpoints. Database size
is `pg_database_size(current_database())`; TSDB size is the byte sum of
`$CROWSNEST_DATA_DIR/metrics`.

| Day (UTC) | Logs/traces/events/sessions | DB bytes | DB delta | TSDB bytes | TSDB delta |
|---|---|---|---|---|---|
| 2026-12-24 | 5000/1000/500/20 | 20,805,311 | +4,669,440 | 73,656 | +73,656 |
| 2026-12-25 | 5000/1000/500/20 | 25,302,719 | +4,497,408 | 124,439 | +50,783 |
| 2026-12-26 | 5000/1000/500/20 | 29,595,327 | +4,292,608 | 537,048,849 | +536,924,410* |
| 2026-12-27 | 5000/1000/500/20 | 33,896,127 | +4,300,800 | 245,123 | -536,803,726* |
| 2026-12-28 | 5000/1000/500/20 | 38,180,543 | +4,284,416 | 298,614 | +53,491 |
| 2026-12-29 | 5000/1000/500/20 | 42,350,271 | +4,169,728 | 352,114 | +53,500 |
| 2026-12-30 | 5000/1000/500/20 | 46,905,023 | +4,554,752 | 417,711 | +65,597 |

- PostgreSQL grew **30,769,152 bytes (~29.3 MiB) over 7 days** (average
  ~4.40 MB/day; ~839 bytes per inserted row across all four signals). Final
  table sizes: `telemetry_logs` 22,380,544 B, `telemetry_traces` 6,037,504 B,
  `telemetry_product_events` 2,424,832 B, `telemetry_sessions` 122,880 B.
- TSDB net growth was **417,711 bytes (~408 KiB) for 20,832 metric samples**
  (~20 bytes/sample), with typical daily deltas of 50-74 KiB/day.
  *Transient caveat:* on 2026-12-26 the metrics directory temporarily held a
  537 MB file combination that disappeared the next day (head compaction or
  WAL temp artifact); the net 7-day value is unaffected.
- No index bloat or autovacuum tuning was applied; no `ANALYZE` was run in the
  loop.

### Notification latency (local loopback)

Tool: [`tools/d16latency`](../tools/d16latency/main.go) (100 sends per channel
kind after 5 warm-ups; in-process loopback HTTP sink and fake SMTP server; no
TLS, DNS or provider network). Channel delivery p50/p95 ms:

| Channel kind | p50 ms | p95 ms | p99 ms | max ms |
|---|---|---|---|---|
| email (fake SMTP) | 0.939 | 1.892 | 4.410 | 7.617 |
| webhook (generic signed) | 0.147 | 0.252 | 0.304 | 0.346 |
| webhook:slack | 0.157 | 0.291 | 0.618 | 0.654 |
| webhook:discord | 0.206 | 0.766 | 1.923 | 3.610 |
| webhook:teams | 0.186 | 0.287 | 0.463 | 0.830 |
| webhook:telegram | 0.170 | 0.289 | 0.421 | 2.100 |
| webhook:ntfy | 0.168 | 0.192 | 0.223 | 0.233 |
| webhook:gotify | 0.176 | 0.220 | 0.345 | 0.442 |
| webhook:pushover | 0.163 | 0.183 | 0.199 | 0.207 |
| matrix | 0.169 | 0.201 | 0.210 | 0.238 |
| herald | 0.199 | 0.244 | 0.365 | 0.493 |
| mattermost | 0.145 | 0.194 | 0.474 | 0.523 |
| googlechat | 0.150 | 0.180 | 0.188 | 0.200 |
| webpush (VAPID + encrypted payload, local endpoint) | 0.366 | 0.419 | 0.445 | 0.689 |

End-to-end alert -> notification through the queue:
`TestLocalAlertToNotificationQueueLatency` (`internal/work/latency_local_test.go`)
measures from `queueEventNotifications` (routing + outbox insert + `notify.drain`
job enqueue) through a real PostgreSQL `jobs` queue and a `work` worker to a
loopback webhook receiver: **n=30, p50 502.3 ms, p95 656.6 ms, p99 885.8 ms,
max 1293.5 ms**. The ~500 ms floor is the worker's 500 ms poll/LISTEN wake
cadence. This excludes alert evaluation cadence (rule for-duration and evaluator
interval) and all provider network/TLS/rate-limit latency; the provider-network
latency is **not measured**.

### 4-core pinned capacity run

Script: [`scripts/d16-capacity-4core.py`](../scripts/d16-capacity-4core.py).
Server pinned with `taskset -c 0-3` and `GOMAXPROCS=4`; `tools/loadtest` pinned
with `taskset -c 4-7` and `GOMAXPROCS=4`; concurrency 4, batch 25, 5 s measured
after a 1 s warm-up per protocol, gzip on. Scratch PostgreSQL was **not**
CPU-pinned (shared scratch server). Other projects' containers and desktop
processes were running; load average was about 21 during the run.

| Role / protocol | Accepted | accepted/s | p50 | p95 | p99 | Server CPU avg | Server max RSS (KiB) |
|---|---|---|---|---|---|---|---|
| errors (`/api/1/envelope/`) | 200 | 40.0 | 1,673.6 ms | 2,156.3 ms | 2,156.3 ms | 5.8% | 127,928 |
| traces (`/otlp/v1/traces`) | 5,500 | 1,099.7 | 83.6 ms | 138.1 ms | 157.1 ms | 17.4% | 186,568 |
| logs (`/otlp/v1/logs`) | 4,000 | 799.9 | 85.3 ms | 415.2 ms | 676.6 ms | 13.6% | 77,612 |
| loki (`/loki/api/v1/push`) | 5,300 | 1,059.8 | 94.0 ms | 139.3 ms | 161.5 ms | 13.0% | 79,876 |
| events (`/api/v1/events`) | 5,125 | 1,024.9 | 95.5 ms | 142.3 ms | 161.8 ms | 12.6% | 83,408 |

- Idle RSS before the runs (full `serve` + worker, after setup/settle):
  120,556 KiB; final RSS 83,408 KiB. Telemetry store backend `postgres`;
  spool after settle had 845,909 pending bytes (973 accepted, 810 drained, 0
  dropped) so the ingest path is spool-backed and the 5 s window measures HTTP
  acceptance, not complete PostgreSQL drain.
- **Errors caveat:** each Sentry event is one fsynced error-spool append (25
  per batch) and the shared disk was busy; this run reached only 40 events/s
  (p50 1.67 s). The earlier 2026-12-24 shared-host sample reached 1,953
  events/s with the same protocol. Treat the errors number as disk-contention
  evidence, not a capacity ceiling.
- PromQL over a 10k-series 24 h range on 4 cores was **not** re-measured in
  this pass; the budget stays a target.

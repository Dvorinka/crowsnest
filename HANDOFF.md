# crowsnest handoff

Updated: 2026-12-25. This is the single current checkpoint. The
[roadmap](ROADMAP.md) owns scope, exit criteria and the Wave 1-3 deep-upgrade
priorities; the [execution guide](docs/completion-plan.md) owns slices A1 to
A4 and [phases.md](docs/phases.md) owns v1.4 to v3.0. This checkpoint records
local branch progress on `feat/roadmap-v1.5-onward`, branched from
`origin/main` `c5ff842` (tag v1.3.1). It does not authorize a push, merge,
release, deployment or changes to shared infrastructure.

## Current stage

| State | Evidence |
|---|---|
| Branch | `feat/roadmap-v1.5-onward`, clean working tree in `/home/tdvorak/.t3/worktrees/crowsnest/feat-roadmap-v1.5-onwar-42b3c9f8b20be030` (base `c5ff842`). |
| Local commits since v1.6 checkpoint | `16655e0` (v1.6 leftovers), `52fc8e2` (v2.0 foundation), `7587ee9` (v2.0-4/9 backend), `272da9e` (foundation checkpoint), `beb77b3` (v2.0 read APIs/Loki/syslog/agent/query rules/SQL console/MCP), `c3cde82` (v2.0 UI), `7f2240f` (v2.0 baseline closeout), `91837ff` (1.9x-3.1x ingest speedup + slop cleanup), `221d536` (v2.1 silences, on-call, Sightline, dependency readiness), `a8dd4b4` (v2.1 polish: PagerDuty/Opsgenie schedule import, Sightline ruled-out layers + firing metric layer + MCP `get_incident` + Home hero/edge lane, `MonitorHostDown` dependency suppression, signed `/ack/:token` links, metric silence suppression, live `assign_oncall` inbox routing), `4365878` (mobile loading skeleton overflow fix + Core sidebar notice unclipping), `5637991` (direct Postgres reads on management/public/Sentry module gates + `ROADMAP.md` Wave 1-3 priorities + `docs/platform/modules.md` v2.1 update), `8a59dc4` (Wave 1), `37bb127` (Wave 2: ClickHouse product analytics/replay schema + reads/writes/deletion, root capture endpoints + lz64 + replay ingest + cookie-less pageview script + `$exception` to Issues + Web Vitals to TSDB/Sightline, live Analytics/Sessions UI with sandboxed replay player, product rules + conversion/vitals, Inbox Full context, PostHog SDK fixtures). |
| Schema | 46 Postgres SQL migrations through `20261225060000_alerting_engine.sql` (append-only). 3 ClickHouse migrations (`2026122501_otel_tables`, `2026122502_span_dependency_metrics`, `2026122503_product_analytics`). |
| Integrated `main` | `c5ff842` (tag v1.3.1 base). Nothing from this branch has been pushed, merged or published. |
| Verification | Wave 1 and Wave 2 focused `-race` suites passed with Postgres: `internal/events`, `internal/alerting`, `internal/sightline`, `internal/store`, `internal/work`, `internal/oncall` (`wave2-core-packages.log`), `internal/api` analytics/replays/capture/inbox/alert/oncall/Sightline/router/module-gate/hosts lane (`wave2-api-focused.log`), and `-tags chtest -race ./internal/telemetry` against `cn-test-ch` (`wave2-chtest.log`). `just lint` (`go vet ./...`, gofmt) clean. Web checks passed: `generate`/`check:generated`, design 142 files clean, `tsc -b`, `test:browser-status` 110/110, `vite build`. |
| Browser QA | Rebuilt embedded binary `/var/tmp/crowsnest-v20` and extended QA seed/checks to exercise Wave 2: Full QA 50/50 (`bad: 0`, `/var/tmp/cn-qa-v20/shots/report.json`) and Core QA 6/6 (`bad: 0`, `/var/tmp/cn-qa-v20/shots-core/report.json`) at 1440x900 and 390x844 light/dark. Seed verified 153 pageviews, 24 visitors, 48 vitals samples, 7 cohorts, 20 persons, 1 replay with 1 error/1 rage click and `$exception` landing in Issues. Inspected Analytics and Sessions screenshots showing live data, sanitized replay snapshot (script/onclick stripped) and markers. All servers stopped. |

## Measured ingest performance (`91837ff` vs `7f2240f` baseline)

Shared host AMD Ryzen 7 5800H (16 logical cores), disposable Postgres 16 +
ClickHouse 24.8, 4 workers, batch 25, 5s window, gzip, 100% drained, 0 errors,
0 `WARN`/`ERROR`, TSDB `crowsnest_span_requests_total` live:

| Protocol | Throughput before -> after | p50 before -> after | p95 before -> after | Drain wait |
|---|---|---|---|---|
| `traces` | 734.9 -> **1,934.8 spans/s (+163%)** | 123.5 -> **29.2 ms (-76%)** | 201.2 -> **74.1 ms (-63%)** | 230 ms |
| `logs` | 634.9 -> **1,199.9 logs/s (+89%)** | 152.6 -> **72.8 ms (-52%)** | 200.3 -> **137.9 ms (-31%)** | 280 ms |
| `loki` | 459.9 -> **1,439.7 logs/s (+213%)** | 198.7 -> **66.7 ms (-66%)** | 308.4 -> **112.3 ms (-64%)** | 23 ms |

Server RSS: 134.7 MB peak post-seed, **74.3 MB** post-load. Details recorded
in `docs/platform/architecture.md#budgets`.

## Completed on this branch (summary)

- **v1.6 remaining (`16655e0`):** `inboxRoutingRules`/`inboxReplyTargets`
  config-as-code, retryable inbox worker jobs, optional IMAP poll (off by
  default), Home missed-targets lane, and Inbox automation settings.
- **v2.0 telemetry plane (`52fc8e2`, `7587ee9`, `272da9e`, `beb77b3`, `c3cde82`, `7f2240f`):**
  optional ClickHouse migrations/writers/readers (`internal/telemetry`),
  isolated telemetry spool under `$CROWSNEST_SPOOL_DIR/telemetry`, OTLP traces
  and logs (protobuf/JSON/gzip), Loki push, syslog (off by default), agent log
  tail, Sentry transactions-to-spans, GenAI custom events, dependency entities
  with cardinality cap, `span_metrics_1m`/`dependency_metrics_1m` rollups,
  TSDB `crowsnest_span_*` mirror, query rules, DB-enforced read-only SQL
  console with audit log, interactive Service Map, Traces waterfall/diagram,
  Logs explorer + SSE tail, live v2.0 integration snippets, ClickHouse-aware
  sidebar hiding, `-tags chtest` CI job, Compose `full` profile, and
  `tools/loadtest` `-protocol traces|logs|loki`.
- **Performance and cleanup (`91837ff`, `5637991`):** group-commit spool
  `fsync`, lock-free `DrainBatch`, 100ms/256 KiB ClickHouse flush coalescing,
  1m LRU debounce on `entity.LinkEntities`, 500ms coalesced ingest stats and
  key touches, 2s `moduleCache` restricted strictly to hot ingest paths
  (management/public/Sentry gates read Postgres directly so out-of-band
  updates take effect immediately), deleted dead `web/src/sample/{data,entities}.ts`,
  and tuned `QueryClient` defaults.
- **v2.1 alerting, on-call, Sightline and self-hosting readiness (`221d536`, `a8dd4b4`, `4365878`):**
  migration `20261225050000_alert_silences_and_oncall.sql` (including
  `mcp_write_receipts` tool check update), DST-aware `internal/oncall` with
  RFC 5545 iCal feed and PagerDuty/Opsgenie JSON importer (`POST /api/v1/oncall/import`),
  deterministic EN/CS `internal/sightline` correlator with `ruledOut` quiet
  layers and firing `metric_alert_rules` layer, active silence suppression
  across routing/escalations/metric rules, `MonitorHostDown` dependency
  suppression, single-use public `GET/POST /ack/:token` pages (GET never
  mutates) embedded in monitor/escalation notifications, live `assign_oncall`
  inbox routing, MCP `get_incident` Sightline summary + `get_sightline` +
  `acknowledge_incident`, non-secret `dependencies` readiness list in
  `/api/v1/telemetry/status`, live Alerts/On-Call/Escalations/Silences UI
  (sample rota removed), Incident Detail Sightline card + Acknowledge/Resolve,
  Home hero Sightline + Edge On-Call lane, sidebar On watch responder line,
  Settings dependency table, mobile skeleton overflow fix (`query-state.tsx`,
  `main.tsx`), and unclipped Core `.ch-hidden-note` notice (`app-shell.tsx`,
  `pennant.css`).

## Verification logs and reports

- Go non-`api` full `just check` (ClickHouse unset):
  `/home/tdvorak/.cache/crowsnest-checks/roadmap-v21-final-just-check.log`
  (zero `--- FAIL:` lines; `internal/api` timed out at 20m under concurrent
  DB contention).
- Go `internal/api` solo `-race -timeout 25m` (ClickHouse unset):
  `/home/tdvorak/.cache/crowsnest-checks/roadmap-v21-api-solo.log`
  (`ok github.com/Dvorinka/crowsnest/internal/api 670.831s`, `RC=0`).
- Earlier `internal/api` module-gate fix verification: 8/8 PASS in 39.624s
  (commit `5637991`).
- ClickHouse integration (`-tags chtest -race ./internal/telemetry`): PASS
  (3.882s against `cn-test-ch`).
- Web checks (`check:generated`, `design` 91 files clean, `tsc -b`,
  `test:browser-status` 81/81, `vite build`): PASS. Note:
  `web/tests/service-map-layout.test.mjs` has a strict 50ms assertion that
  occasionally jitters to ~50.4ms when run concurrently with heavy CPU load;
  passes in ~11ms solo / normal run.
- Browser QA reports: `/var/tmp/cn-qa-v20/shots/report.json` (42/42 full) and
  `/var/tmp/cn-qa-v20/shots-core/report.json` (6/6 Core, ClickHouse unset).

## Wave 1 verification (`8a59dc4`)

- Unified `internal/alerting` engine with `alert_rules`/`alerts` migration 46,
  kinds `promql`, `query`, `errors`, `uptime`, `domain`, `product`, CRUD +
  evaluate + non-mutating 24-hour preview APIs, scheduler worker, alert list
  and editor UI.
- Runtime `escalation_policies` stepper with cumulative delays, repeatCount
  rounds, live on-call schedule resolution, unique single-use `/ack/:token`
  per step, and duplicate suppression; batched schedule/policy listing to one
  query each; per-project advisory-lock 2-hop / 10-minute entity grouping.
- Sightline 7-day rolling TSDB/ClickHouse z-score baselines and shared-clock
  layered timeline chart; pooled gzip readers on hot ingest paths; decode,
  spool and query-compile benchmarks; `hosts.go` and six page modules split;
  empty sidebar group headers hidden; EN/CS i18n parity test.
- Note: Mistral 5 Flash T3 delegates failed provider authentication
  (`Vibe couldn't authenticate you`); those lanes ran on OpenCode subagents
  instead. All verification above is local; branch remains unpushed.

## Wave 2 verification (`37bb127`)

- ClickHouse migration 3 adds `product_events`, `persons`,
  `person_distinct_ids` and `session_replay_events`; EventSpooler enriches
  Postgres event writes with ClickHouse product identity, `$exception` to
  the Sentry spool/Issues, and `$web_vitals` to the TSDB
  (`crowsnest_web_vitals_ms`/`_cls`). Root capture endpoints `/capture`,
  `/e/`, `/batch`, `/decide`, `/flags` and `/s/` replay
  ingest support `lz64`; `/script.js` is cookie-less.
- Analytics APIs (overview, trends, funnels, retention, persons, detail and
  distinct-ID deletion across ClickHouse, replay blobs and Postgres events)
  and Sessions replay list/detail back the live `/analytics` and `/sessions`
  pages, which replace the sample screens and removed
  `web/src/sample/inbox.ts`. The player renders a sanitized snapshot in a
  script-disabled sandboxed iframe with error and rage-click markers.
- Unified alerting product kind adds `conversion_drop` and
  `vitals_regression`; Inbox Full context adds bounded ClickHouse logs/traces
  plus recent product events with Lite fallback. PostHog SDK fixtures cover
  root paths, lz64, identify and alias with a local-host guard.
- QA seed verified capture -> ClickHouse/Postgres -> Analytics/Sessions APIs
  and `$exception` -> Issues. Mistral T3 delegates remained unavailable from
  Wave 1 provider authentication; all Wave 2 lanes ran on OpenCode subagents.

## Next executable queue (Wave 3 in `ROADMAP.md`)

See [ROADMAP.md](ROADMAP.md#audit-findings-and-deep-upgrade-priorities):

1. **Wave 3 - v2.4 Scale/Governance & v3.0 Polish:**
   - S3-compatible blob store adapter (local disk remains default) behind
     replay/source-map/attachment blob reads and writes.
   - Cross-store deletion requests across Postgres, ClickHouse, TSDB and
     blobs with visible progress and retry; expand the analytics deletion path
     to TSDB series and error/attachment tables.
   - Admin audit log view in Settings covering config changes, MCP writes,
     Proxmox actions, SQL console and deletions.
   - Fuzz targets for every ingest decoder and schedule/backup importer.
   - Full WCAG 2.2 AA audit and fixes across every route, plus frontend bundle
     chunk optimization.

## Open gates and constraints

- Local commits only on `feat/roadmap-v1.5-onward` (`Authored By: TDvorak <info@tdvorak.dev>`, zero emojis). No push, PR, merge, tag, release or deployment authorized.
- Never touch live CT 913 or nab9 Proxmox without explicit owner confirmation.
- Stay off sibling-owned files: `README.md`, `docs/images/*`, `CHANGELOG.md`, `CODE_OF_CONDUCT.md`, `.github/ISSUE_TEMPLATE/*`, `web/src/fixtures.ts`, `web/mock/plugin.ts`.
- Never flip `ROADMAP.md` boxes to `[x]` for branch-only work; checkboxes only flip on integrated `main`.
- External/unrun gates remain open: real OTel Go SDK / Collector `otlphttp`, Alloy/Promtail Loki push, Sentry SDK contract runs, real ClickHouse cluster, VictoriaMetrics/Mimir, real IMAP/SMTP/Web Push/Herald, manual assistive-technology matrix, 4-core capacity machine, 30-day trial, and independent security review.

## Local tooling note

- Disposable Postgres `cn-test-pg` (`postgres:16-alpine`, `127.0.0.1:32789`, URL in `/tmp/cn-test-db-url`).
- Disposable ClickHouse `cn-test-ch` (`clickhouse/clickhouse-server:24.8-alpine`, HTTP `127.0.0.1:32790`, native `127.0.0.1:32791`, URL in `/tmp/cn-test-ch-url`; read-only user `crowsnest_ro_qa`).
- Use `TMPDIR=/var/tmp`, `GOTMPDIR=/var/tmp/go-tmp`, and `corepack pnpm@12.26.0` in `web/`.
- Reusable QA scripts in `/var/tmp/cn-qa-v20/`: `qa-v21.sh`, `core-check.sh`, `bench.sh`, `seed.mjs`, `visual.cjs`; embedded binary `/var/tmp/crowsnest-v20`.

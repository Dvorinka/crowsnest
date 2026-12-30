# Handoff

Updated: 2026-12-30 (UTC), branch `ui/daily-use-overhaul` based on `7f0a7f8`.
Everything is uncommitted in the working tree (preserve dirty files; no
commit/push/reset/stash/PR). Nothing is checked off in `ROADMAP.md` (boxes are
checked only on integrated `main`).

## Latest pass (Sections 1-9, 2026-12-30, uncommitted)

All work below is in this dirty worktree on `ui/daily-use-overhaul` (based on
`7f0a7f8`); nothing was committed, pushed, reset, stashed or opened as a PR.
No ROADMAP box was checked. The scratch Postgres was restarted during this
pass (`pg_ctl ... -D ~/.cache/crowsnest-work/pg-overhaul.DuVPB3/tcp`).

### 1. PostHog flag export import (done; live-token pull remains owner gate)

- New `internal/flags/posthog.go` parses a PostHog JSON export (array or
  `{results:[...]}`) and maps boolean/multivariate active flags, normalised
  rollout percentages, property conditions where representable, variants,
  payloads, descriptions and `deleted` flags to crowsnest flag inputs; reports
  skipped unsupported constructs with reasons in `issues` (`skipped`).
- New `internal/api/flags_import.go` + route `POST /api/v1/flags/import`
  (`flags:write` + workspace role): request `{flags:[...], dryRun?: bool}`;
  response `{created, updated, skipped, flags:[...], issues:[...]}`; idempotent
  upsert by key, `dryRun` previews without writing; module gate `flags`.
  OpenAPI schemas `FlagImportRequest/Response` added first; `internal/surface/decisions.go`
  maps the operation to CLI `flags import`.
- New CLI `crowsnest flags import --file <path|-> [--dry-run] [--json]`
  (`internal/cli/flagsimport.go`) with stdin/file handling, dry-run, JSON output
  and clear errors.
- UI `/flags` has "Import from PostHog" button/dialog (`web/src/pages/flags.tsx`),
  preview/import actions, parsing/result/issue display, EN+CS keys; mock
  `POST /flags/import` and `useImportFlags` hook; `data-testid` hooks for
  keyboard/QA. Docs updated: `docs/platform/modules.md`,
  `docs/comparison.md` (gap row -> imported from export file; live token pull
  owner gate), `docs/platform/migration.md`.
- Tests: `internal/flags/posthog_test.go`,
  `internal/api/flags_import_test.go`, `internal/cli/flagsimport_test.go`
  (positive/negative/dry-run/idempotent/duplicate/invalid/unknown fields).

### 2. Real ClickHouse single-node E2E (done; cluster mode remains owner gate)

- Started pinned `clickhouse/clickhouse-server:24.8-alpine` on dedicated
  `cn-verify-net`; real `chtest` suite and new API E2E
  `TestClickHouseAPIE2EIngestQueryCopyPruneStatus` passed against it.
- Real-run bugs fixed: trace search duration `(Duration / 1000000.0)` (ns to
  ms), replay deletion counts `uniqExact(SessionId)`, `DiskUsage` scans
  `toInt64(sum(...))`, chtest crash test now calls `w2.Svc.InsertTraces`,
  retention contract fixture uses 72h.
- Verified OTLP/Loki logs+spans ingest/query, PG->ClickHouse copy batching,
  checkpoint resume and idempotence, row counts, retention/prune,
  `/telemetry/status` store backend=clickhouse; extended
  `scripts/backup-telemetry.sh` table list and verified ClickHouse backup +
  restore into a fresh DB with logical count parity (`otel_traces 20`,
  `otel_logs 16`, `product_events 18`, `sessions 6`, `persons FINAL 11`,
  `person_distinct_ids FINAL 13`). Repeatable runner `scripts/e2e-clickhouse.sh`;
  documented in `docs/telemetry-store.md`. Container/volume/network removed and
  verified gone afterwards.

### 3. Beszel agent v0.21.2 adoption E2E (done)

- Real pinned `henrygd/beszel-agent:0.21.2` connected to locally built crowsnest
  via `GET /api/beszel/agent-connect` WebSocket; host appeared up, 23-24
  containers reported with read-only Docker socket, `crowsnest_host_*` TSDB
  series populated, 4 default host alert rules created idempotently.
- Added optional `beszelToken` to `POST /hosts` (`HostInput` OpenAPI), returning
  `beszelHubKey` in `HostEnrollResponse`; duplicate token returns
  `409 beszel_token_in_use`; `TestBeszelHostTokenCreatedViaAPI` covers API path.
- Repeatable runner `scripts/e2e-beszel-agent.sh`; documented in
  `docs/platform/migration.md`. Container/server/db cleaned up.

### 4. D16 extended local measurements (done local; 30-day soak gate)

- `scripts/d16-extended-measure.py`: 31-host fixture API p95 hosts 37.7 ms,
  host detail 28.3 ms, health 23.5 ms, overview total 228.6 ms; 7-day simulated
  PG growth 30,769,152 B (~4.4 MB/day), TSDB net 417,711 B (simulated, not a
  live 7-day scrape).
- `tools/d16latency` + `internal/work/latency_local_test.go`: local channel
  delivery p95 ~0.18-1.89 ms against httptest/fake SMTP/webhook; queue
  end-to-end alert->notification p50 502 ms / p95 657 ms (loopback, no provider
  network). `docs/platform/architecture.md` budgets updated.
- `scripts/d16-capacity-4core.py` with `taskset -c 0-3`, GOMAXPROCS=4: pinned
  loadtest traces 1099.7/s, loki 1059.8/s, events 1024.9/s, logs 799.9/s,
  errors 40/s (fsync-bound; shared host/disk load caveat recorded).
- All numbers, host specs, method and caveats in `docs/d16-benchmark.md` and
  `docs/comparison.md`.

### 5. Upgrade/restore fixture and backup round-trip (done)

- `internal/testdb/earliest_upgrade_test.go`
  `TestEarliestToLatestUpgradePreservesData` seeds rows from every era and
  passes earliest-to-latest Postgres migration chain asserting preservation and
  row counts.
- Ran PG dump/restore + embedded TSDB restore + server `/readyz` readiness
  round-trip on scratch Postgres; documented commands/results in
  `docs/backup-restore.md`. (ClickHouse backup/restore parity measured in
  Section 2.) Earliest true v1.0 fixture is not representable beyond the
  earliest migration chain in this checkout; the earliest available chain is
  covered.

### 6. Breaking-OpenAPI gate (done; CI on main remains external)

- Added `internal/surface/breaking.go` + `breaking_test.go` and
  `tools/openapicheck`: detects removed/renamed operations, removed response
  codes, newly required request fields/params, type/enum narrowing and removed
  fields; response-only required additions and non-object property schemas are
  treated as non-breaking. Output comparisons run against `git cat-file` base
  commit `7f0a7f8` (or `origin/main`); current result **0 breaking changes,
  303 operations vs 265 base**.
- Wired into `.github/workflows/ci.yml` and documented in
  `docs/development.md`/`docs/api-versioning.md`. CI run on main requires an
  external push/PR (owner gate).

### 7. Internal security/quality sweep (done; not an independent review)

- Tools run: `govulncheck ./...` (clean), `staticcheck ./...` (pre-existing
  findings triaged), `semgrep scan --config p/golang --config p/security-audit`
  (24 triaged), `gitleaks detect --no-git` (13 fixture-only hits),
  `pnpm audit` (1 moderate dev minimatch advisory; prod audit clean), `go vet`,
  `go test -race`.
- Real fixes with tests in `internal/api/security_hardening_test.go` etc.:
  CSS escape/image-set/url sanitizer bypass (`internal/statuspage/css.go`),
  OIDC `next` open redirect (`internal/api/oidc.go`), public status
  unlock/subscribe rate limits (`internal/api/status_pages.go`),
  `O_EXCL` env backups (`internal/settings/envfile.go`), favicon write error
  handling, OTLP NaN sum handling, soundings channel-break check.
- Written `docs/security-review-internal.md`: tools, findings/fixes, residual
  risks, explicit statement that it is **not** an independent external review
  (owner gate).

### 8. Automated keyboard/focus and Czech-English sweep (done; manual SR gate)

- `scripts/keyboard-audit.mjs`: 6 routes x 4 configs = **28/28 checks passed**
  (Tab reaches visible nav/search/forms/buttons, visible focus indicator, no
  focus trap, Flags import dialog opens, Escape closes and focus returns).
  Evidence `~/.cache/crowsnest-work/keyboard-audit.json`.
- `scripts/cz-english-sweep.mjs`: **25 routes, 0 English hits** in final run
  (evidence `~/.cache/crowsnest-work/cz-english-sweep.json`). Fixes included
  localized boot/Suspense headings in `main.tsx`/`app-shell.tsx`, settings
  tabs, Live/Paused/project switcher/module-blocked copy, hosts loading/empty
  strings, Czech Flags/Cloudflare wording; extended
  `web/tests/i18n-coverage.test.mjs` to scan hosts/settings/flags/domains/
  cloudflare panel (145/145 pass).
- `docs/accessibility.md` records the route matrix, method and results; manual
  screen-reader closeout remains a human owner gate.

### 9. Soak harness and short smoke (harness done; 30-day run owner gate)

- `scripts/soak-30d.sh` cycles `tools/loadtest`, checks `/healthz` and
  `/readyz`, samples server RSS/CPU from `/proc`, data dir and DB size, writes
  `samples.csv` + `soak.log`, exits non-zero on any cycle failure.
- 60 s smoke (6 cycles, 0 failures, exit 0) captured at
  `~/.cache/crowsnest-work/soak-smoke/{samples.csv,soak.log,load-*.out}`;
  `/healthz` and `/readyz` 200 every cycle, accepted events and RSS/DB growth
  recorded in `docs/soak.md`.
- Exact 30-day owner-gate command documented in `docs/soak.md` and the script
  header; cannot be run here (requires real deployment + 30 days wall time).

## Earlier pass details (preserved)

Earlier daily-use work **A-F** (D1-D15, closed-checkout items) remains as
recorded in the previous handoff and in the worktree; the previous pass closed
**v3.1 settings**, **v2.3 flags and experiments**, **automated WCAG 2.2 AA
evidence**, **D16 local benchmark**, and documented/fuzzed feasible v2.4/v3.0
boxes. All changes are in this checkout.

### 1. v3.1 typed settings registry and ENV sync (done)

- Migration `migrations/20261230030000_runtime_settings.sql` adds
  `runtime_settings(key, sealed_value, updated_at, updated_by)`.
- New package `internal/settings/`:
  - `registry.go`: typed registry for every non-bootstrap runtime setting
    (`CROWSNEST_PUBLIC_URL`, `LOG_LEVEL`, `SECURE_COOKIES`, `CHROMIUM_PATH`,
    `DNS_RESOLVER`, `ALLOW_PRIVATE_TARGETS`, `MMDB_*`, `CRTSH_ENABLED`,
    `RDAP_ENABLED`, `BLOB_URL`, `SPOOL_*`, `METRICS_*`,
    `SCRAPE_*`, `CLICKHOUSE_*`, `INBOX_IMAP_URL`, `SYSLOG_*`, `SMTP_URL`,
    `OIDC_*`) with type/default/group/validation/secret/hot/restart flags and
    documented bootstrap-only exceptions (`DATABASE_URL`,
    `CROWSNEST_SECRET_KEY`, `ADDR`, `DATA_DIR`, `ROLES`, `ENV_FILE`,
    `PROBE_*`, `AGENT_*`, `SERVER`, `DOCKER_SOCKET`, `STATSD_ADDR`, client CLI
    vars).
  - `seal.go`: AES-256-GCM sealing (key derived from `CROWSNEST_SECRET_KEY`);
    all persisted values sealed at rest.
  - `envfile.go`: atomic managed ENV writeback to `CROWSNEST_ENV_FILE`
    (default `/etc/crowsnest/crowsnest.env`), flock per file, 0600 temp +
    fsync + rename, bounded backups (5), symlink refusal, preserves comments
    and unmanaged keys, drift detection.
  - `service.go`: resolver precedence persisted override > ENV > default,
    preview/set/unset/sync/diff/snapshot, `envSync` status
    (`synced`/`pending`/`error` with path/reason), secret redaction, typed
    getters (hot reload in API handlers via `settingString`/`settingBool`).
- `cmd/crowsnest/main.go`: startup loads overrides before validation, applies
  them to `config`, repairs managed ENV at startup, passes service to API;
  `apply` accepts `runtimeSettings:` YAML through the same service.
- API: `GET /api/v1/settings/schema`, `GET /settings/runtime`,
  `GET /settings/runtime/{key}`, `PATCH /settings/runtime` (batch,
  `dryRun` preview), `DELETE /settings/runtime/{key}`, `POST
  /settings/runtime/sync`, `GET /settings/diff`; writes require
  `settings:write` + owner/admin workspace role; reads `settings:read`; audit
  rows are `settings.update` with `runtimeKey`/`runtimeEnvSync` metadata and
  never secret values.
- CLI: `crowsnest settings list|get|set|unset|sync|diff|schema` (custom
  runner in `internal/cli/settings.go`; secrets read stdin only; destructive
  unset/sync require `--yes` or `--dry-run`; legacy `settings info`/`update`
  preserved).
- MCP: `get_settings`, `update_setting`, `reset_setting`,
  `sync_settings_env` (preview without `confirm=true`, audited `mcp.write` +
  `settings.update`) and `crowsnest://settings/schema` resource.
- UI: Settings > Runtime tab (`web/src/modules/settings/RuntimeSettings.tsx`)
  renders registry groups, source badges, secret write-only inputs, restart
  markers, preview/save/reset/sync/drift controls and ENV sync state; General
  and Modules tabs show the shared `App override` source badge. Mock endpoints
  added in `web/mock/plugin.ts`; EN+CS keys in both catalogues.
- Tests: `internal/settings/settings_test.go` (registry validation matrix,
  sealing/wrong key, atomic ENV file, backups, symlink, concurrent writers,
  precedence, drift, restart, unset, write failure/retry, secret redaction);
  `internal/api/settings_runtime_test.go` (roles/scope, validation, preview,
  audit, drift/sync/unset, fresh-install API flow, CLI and MCP end-to-end with
  stdin secret + schema resource); `cmd/crowsnest/settings_runtime_test.go`
  (registry covers all runtime env keys, config precedence, config-as-code
  apply). Docs updated: `docs/settings-contract.md`, `docs/install.md`,
  `docs/config-as-code.md`, generated `docs/cli.md`/`docs/mcp.md`/`llms.txt`.

### 2. v2.3 flags and experiments (done; export import added in latest pass)

- Migration `migrations/20261230040000_feature_flags.sql` adds `feature_flags`,
  `flag_exposures`, `experiments`, widens `project_module` check to include
  `flags` and seeds `flags` disabled for existing projects (always-off until
  enabled; new projects seed it disabled in `workspaces_projects.go`).
- New package `internal/flags/`:
  - `engine.go`: boolean/multivariate flags, PostHog-compatible SHA-1
    long-hash bucketing (`LONG_SCALE 0xFFFFFFFFFFFFFFF`), percentage rollout,
    property and group conditions (`equals`, `not_equals`, `contains`,
    `not_contains`, `regex`, `gt/gte/lt/lte`, `is_set/is_not_set`),
    per-environment overrides, variant payloads, validation.
  - `stats.go`: sequential experiment analysis using the beta-binomial Bayes
    factor with Beta(1,1) priors (optional-stopping/peeking safe), verdict
    threshold BF >= 10 with `minSample` guard, 95% Wilson intervals; A/A does
    not report a winner.
- Store `internal/store/flags.go`: project-scoped flag/experiment CRUD,
  first-exposure dedupe, exposure/conversion counts per variant over
  post-exposure `app_events`.
- API (`internal/api/flags.go`): `/flags` CRUD, `/flag-definitions`
  (local-evaluation payload), `/experiments` CRUD + `/experiments/{id}/results`,
  module gate `flags`, scopes `flags:read`/`flags:write`; flag create/update/
  delete record `change_events` kind `flag` (Sightline markers); PostHog
  `/ingest/posthog/decide` and `/flags` (plus root `/decide`,`/flags`) now
  evaluate real flags using `cni_` ingest keys or project-bound `cn_` keys,
  record exposures, return `featureFlags`, `flags`, `featureFlagPayloads` and
  keep recording privacy defaults; absent/foreign token keeps empty handshake,
  invalid crowsnest key 401.
- CLI: `crowsnest flags list|create|get|update|delete|local-eval` and
  `crowsnest experiments list|create|get|update|delete|results` (MCP mapping
  intentionally CLI-only; recorded in coverage).
- UI: `/flags` page (`web/src/pages/flags.tsx`) with flag list, editor
  (conditions, variants, per-environment JSON, rollout), experiments form and
  results table; module entry in `web/src/lib/modules.ts`; mock fixtures and
  endpoints; EN+CS keys.
- Tests: `internal/flags/flags_test.go` (bucketing/hash compatibility,
  distribution, deterministic rollout boundaries, conditions/group/env
  overrides, operators edge cases, multivariate weights, validation);
  `internal/flags/stats_test.go` (known BF values, A/A no winner, winner,
  small-sample guard, multi-variant, Wilson bounds); `internal/api/
  flags_test.go` (module gate, CRUD roles/scope/isolation, change events,
  decide evaluation/exposures/dedupe/invalid token/disabled module, experiment
  CRUD and sequential results over real decide + goal events).
- Docs: `docs/platform/modules.md` Flags section, `docs/platform/ingest.md`
  decide/flags contract, `docs/comparison.md` readiness gap row updated.
- Remaining gap after earlier pass: PostHog flag import; closed locally in latest
  pass via JSON export file import (`POST /flags/import`). Live-token pull still
  needs a PostHog project API token (owner gate).

### 3. Automated WCAG 2.2 AA evidence and fixes (done; manual gate open)

- Added `web` devDependency `axe-core@4.14.1` (lock updated) and
  `scripts/a11y-audit.mjs` (agent-browser + axe-core tags wcag2a..wcag22aa).
- Audited 15 key routes x 1440x940 / 390x844 x dark/light x EN/CS = **120
  checks**: **0 critical/serious violations, 0 total axe violations, 0
  horizontal overflow, h1/main present on all 120**. Evidence JSON:
  `~/.cache/crowsnest-work/a11y-desktop-dark.json`,
  `a11y-desktop-light.json`, `a11y-phone-dark.json`, `a11y-phone-light.json`.
- First pass fixes: sidebar `NavRow` aria-label only when railed (expanded
  links carry visible text + tail counts); site certificate links include
  visible expiry text in aria-label; light `--green-hi` changed `#147a38` ->
  `#0f6b30` (active nav contrast 4.43 -> 5.43 on wash; `docs/design/system.md`
  synced). One transient Vite dynamic-import check (`/flags` desktop light CS)
  was re-run clean and merged.
- Recorded route table + method + residual manual screen-reader closeout in
  `docs/accessibility.md`. No manual screen-reader claim is made.

### 4. D16 timed comparison (measured local benchmark; done)

- Host: AMD Ryzen 7 5800H, 16 vCPU, 13.5 GiB RAM, Ubuntu 26.04.1, Docker
  29.10.2, scratch Postgres 18, date 2026-12-30.
- Crowsnest from checkout: binary 110,629,075 B, 58 migrations in 60.2 s,
  DB 15.5 MB after migrate, `/readyz` 18 ms, idle RSS 57,468 KiB (56.1 MiB),
  1.1% CPU, data dir 40 KiB; after one monitor + checks 192,344 KiB (187.8
  MiB), DB 15.9 MB; monitors list 40/58/71 ms, health 78 ms, monitor create
  143 ms.
- Docker alternatives (fixed limits, idle after 20 s): Beszel hub 11.3 MiB /
  2,482 ms / 35.8 MiB image; Uptime Kuma :2 186.7 MiB / 14,358 ms / 1.63 GiB;
  Netdata 125.8 MiB / 5,789 ms / 1.08 GiB; Prometheus 59.3 MiB / 2,692 ms /
  267.8 MiB; Grafana 178.8 MiB / 64,093 ms / 1.37 GiB + ~97 MiB volume;
  Alertmanager 43.1 MiB / 2,150 ms / 83.6 MiB. All containers, volumes and
  networks were torn down after measurement; no benchmark service is running.
- Results/method/caveats written to `docs/d16-benchmark.md`, readiness row and
  `docs/daily-use-plan.md` updated. The extended local runs in latest pass
  cover 31-host API timings, simulated 7-day growth, local notification
  latency and a 4-core pinned loadtest; a 30-day live soak remains an owner
  gate.

### 5. Feasible remaining ROADMAP work (docs/fuzz/gates)

- v3.0-1: `docs/api-versioning.md` now lists supported ingest protocol
  versions and fixture/CI coverage; `docs/platform/ingest.md` links it.
- v3.0-2: `docs/install.md` has an Install shapes table (Core, Full, Split
  roles, Kubernetes) and upgrade path; existing upgrade test
  `TestV131ToLatestUpgradePreservesData` noted.
- v3.0-4: added fuzz targets `FuzzPostHogDecode`, `FuzzSegmentDecode`,
  `FuzzNativeDecode` in `internal/events/events_fuzz_test.go`; smoke ran
  `-fuzz=FuzzPostHogDecode -fuzztime=4s` (234,030 execs, PASS). Budgets
  updated in `docs/platform/architecture.md` with 2026-12-30 Core idle and
  post-task RSS vs the 200 MB target; existing published loadtest numbers
  remain.
- v2.4-1: existing `cmd/crowsnest/roles_test.go` startup/role matrix kept and
  install shapes document split roles; live multi-node failover remains an
  owner gate.
- v2.4-4: added `scripts/backup-telemetry.sh` plus ClickHouse/TSDB backup and
  restore section in `docs/backup-restore.md`.
- Mobile push recipe remains the documented ntfy/Gotify/Web Push path in
  `docs/dependencies.md`.

## Migrations added in this pass (all append-only)

- `migrations/20261230030000_runtime_settings.sql`
- `migrations/20261230040000_feature_flags.sql`
- Earlier worktree migrations preserved:
  `20261229201217_workspace_job_heartbeats.sql`, `20261229213000_user_preferences.sql`,
  `20261229220000_telemetry_store.sql`, `20261229230000_cloudflare_import.sql`,
  `20261229234500_telemetry_copy_checkpoints.sql`, `20261230000000_status_page_enhancements.sql`,
  `20261230010000_monitor_types_ntp_snmp_browser.sql`, `20261230020000_notification_types_mattermost_googlechat.sql`.

## New API / CLI / MCP surface

`go run ./tools/surfacegen` regenerated `internal/surface/table_gen.go`,
`docs/api-coverage.md`, `docs/cli.md`, `docs/mcp.md`, `llms.txt`. Totals:
**303 OpenAPI operations**, **282 CLI commands**, **98 operations mapped to
MCP tools**, **21 exclusions**; MCP catalog now **44 tools** with telemetry
(35 read, 9 write, 5 destructive) and **40** Core tools (31 read, 9 write).

New endpoints beyond the earlier D1-D15 work:

- Settings runtime: `GET /settings/schema`, `GET /settings/runtime`,
  `GET /settings/runtime/{key}`, `PATCH /settings/runtime`,
  `DELETE /settings/runtime/{key}`, `POST /settings/runtime/sync`,
  `GET /settings/diff`.
- Flags/experiments: `GET/POST /flags`, `GET/PATCH/DELETE /flags/{key}`,
  `GET /flag-definitions`, `GET/POST /experiments`,
  `GET/PATCH/DELETE /experiments/{id}`, `GET /experiments/{id}/results`.
- Flags import: `POST /flags/import` with `FlagImportRequest` (`flags[]`, `dryRun`)
  and `FlagImportResponse` (`created`, `updated`, `skipped`, `flags`, `issues`);
  CLI `crowsnest flags import --file <path|-> [--dry-run] [--json]`.
- Host creation `POST /hosts` accepts optional `beszelToken`; response adds
  `beszelHubKey`; duplicate token -> 409 `beszel_token_in_use`.
- Shapes: see `api/openapi.yaml` schemas `RuntimeSettings*`, `EnvSync`,
  `FlagImport*`,
  `Flag*`, `FlagDefinitionsResponse`, `Experiment*`, `ExperimentStats`;
  `GET /settings/runtime` returns `{settings:[{key,env,type,group,
  description,default,value,isSet,source,secret,overrideSet,hotReload,
  restartRequired,bootstrapOnly,drift,...}],envSync:{path,status,lastSyncedAt,
  lastError,driftedKeys,pendingKeys},restartRequired,bootstrapOnly}`.
- Ingest `/ingest/posthog/decide` and `/flags` now return evaluated
  `featureFlags`, `flags` and `featureFlagPayloads` (PostHog v3 shape).

## Verification (this checkout)

Scratch Postgres (`DATABASE_URL`):
`postgres://tdvorak:$(cat ~/.cache/crowsnest-work/pg-overhaul.DuVPB3/pw)@127.0.0.1:55394/postgres?sslmode=disable`.

Web gates (pass):
`cd web && pnpm design && pnpm typecheck && pnpm test:browser-status && pnpm build`
- design check 172 files clean; typecheck pass; browser-status 145/145; build pass.
- `pnpm generate` ran after OpenAPI edits.

Backend fast gates (pass): `gofmt -l cmd internal migrations scripts tools`
(no output), `go vet ./...`, `go build ./...`,
`go run ./tools/surfacegen --check`.

Targeted tests passed:
- `go test ./internal/settings -race -count=1` (envfile/seal/registry/service).
- `go test ./internal/flags -count=1` (engine/stats).
- `go test ./internal/api -run 'TestRuntimeSettings|TestFlags|TestPostHogDecide|TestExperiments' -race -count=1`.
- `go test ./cmd/crowsnest -run 'TestRegistryCovers|TestApplyRuntimeSettings|TestApplyConfigRuntimeSettings' -count=1`.
- `go test ./internal/surface ./internal/mcp ./cmd/crowsnest -count=1`.
- Fuzz smoke: `go test ./internal/events -run='^$' -fuzz=FuzzPostHogDecode -fuzztime=4s`.
- New pass tests: `internal/flags` `TestPostHog...`; `internal/api`
  `TestFlagsImport...`, `TestBeszelHostTokenCreatedViaAPI`,
  `TestClickHouseAPIE2EIngestQueryCopyPruneStatus` (with
  `CROWSNEST_TEST_CLICKHOUSE_URL`), `internal/api/security_hardening_test.go`;
  `internal/cli` `TestFlagsImport...`; `internal/testdb`
  `TestEarliestToLatestUpgradePreservesData`; `internal/surface`
  `TestBreakingChanges...`; `internal/work` `TestLocalAlertToNotificationQueueLatency`;
  real ClickHouse `go test -tags=chtest ./internal/telemetry` and `go test -tags=chtest ./internal/api -run TestClickHouseAPIE2E...`
  passed against `clickhouse/clickhouse-server:24.8-alpine` (container removed).
- `go run ./tools/openapicheck` (or surface breaking test): 0 breaking changes
  vs `7f0a7f8` (303 vs 265 operations).
- Browser QA new UI: `scripts/flags-import-qa.mjs` **4/4 configs passed**
  (desktop dark EN, desktop light CS, phone dark EN, phone light CS; 1440x940
  and 390x844; zero overflow at page/dialog preview/import/closed; preview
  summary and key rendered; imported flag appears in list; Escape closes).
  Evidence `~/.cache/crowsnest-work/flags-import-qa.json`, screenshots
  `~/.cache/crowsnest-work/shots/flags-import-*.png`.
- Keyboard `scripts/keyboard-audit.mjs`: 28/28 passed; Czech sweep
  `scripts/cz-english-sweep.mjs`: 25/25 routes, 0 hits; soak smoke
  `scripts/soak-30d.sh`: 60 s / 6 cycles / 0 failures.

Full suite (latest pass): **PASS exit 0** - `go test ./... -race -count=1
-timeout 25m` against the scratch Postgres: **46 packages ok**, log
`~/.cache/crowsnest-work/pg-overhaul.DuVPB3/check-final7.log`, exit file
`check-final7.exit` = 0. A first run (`check-final7-first.log`) hit two
loaded-host flakes: `TestHostAgentIdleSessionStaysConnectedPastDeadline`
(agent connect took 22.2 s against a 20 s test wait) and
`TestBrowserCheckRealHeadlessWhenAvailable` (Chromium startup 28.9 s against a
20 s monitor timeout). Both passed alone; test-only startup budgets were
raised (`hosts_test.go` wait 20 s -> 40 s, `new_types_test.go` test monitor
timeout 20 s -> 45 s; production deadlines unchanged) and the clean rerun
passed all packages with exit 0.

Accessibility: `scripts/a11y-audit.mjs` 120 checks clean; logs/JSON in
`~/.cache/crowsnest-work/a11y-*`.

D16: `docs/d16-benchmark.md` (measured 2026-12-30); all benchmark containers,
volumes and networks removed.

## Open work / owner gates (resume triggers)

- 30-day production soak (`scripts/soak-30d.sh` exact command in `docs/soak.md`).
- Independent external security review (internal sweep in
  `docs/security-review-internal.md` is not an external audit).
- Real Web Push / Herald delivery, real IMAP/SMTP mailbox, external SDK/
  Collector/PostHog contract runs, live ClickHouse cluster and live Proxmox
  cluster / split-role multi-node failover.
- Live PostHog project-token flag pull (export-file import works locally;
  live-token pull remains a provider gate).
- Manual screen-reader closeout (`docs/accessibility.md`; automated axe/keyboard
  and CZ sweep are done).
- Breaking-OpenAPI CI gate on `main` (local checker/CI step implemented and
  passes vs `7f0a7f8`; a real push/PR run needs external GitHub action).
- Native Windows/macOS/FreeBSD agent runs, Proxmox power actions, real Grafana
  and dedicated bare-metal 4-core benchmark.

- Keep ROADMAP boxes unchecked until work lands on integrated `main`.
- Preserve dirty worktree; no commits/pushes/PRs were made.

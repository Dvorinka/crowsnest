# crowsnest handoff

Updated: 2026-12-24. This is the single current checkpoint. The
[roadmap](ROADMAP.md) owns scope and exit criteria; the
[execution guide](docs/completion-plan.md) owns slices A1 to A4 and
[phases.md](docs/phases.md) owns v1.4 to v3.0. This checkpoint records local
progress through A4c and the v1.4 error foundation on the branch candidate. It does not authorize a merge,
release, deployment, or changes to shared infrastructure.

## Current stage

| State | Evidence |
|---|---|
| Integrated `main` | Remote `5cce39f`. `732218a` integrated tenancy/events/spool and embedded metrics; `5cce39f` adds the Cloudflare DNS CLI and layout changes. Core is usable, v1.1/v1.2 foundations are present, and the remaining release exits in `ROADMAP.md` are open. |
| Branch candidate | `feat/roadmap-complete` adds `a42c13e` (A2a Cloudflare CLI pagination/dry-run/partial failures and Kuma isolation), `b378206` (A2b scoped CLI `--project`, module gates/OpenAPI 403), `fe0622e` (interactive sign-in landing), `d0db0e7` (A3a per-series metric alert state, routing, maintenance and errors), `fb44748` (A3c metric-only Alertmanager import), `ffe8a45` (A2c/A2d Home signals, partitioned queries, shell context), `c44d669` (A2e chart kit, A2f entity signals/domain change errors, A2g metrics role ownership), `c3577d1` (A3b scrape discovery and parallel scrapes), `4c4ea03` (A3d durability tests and role/SQLite test stabilization), `1f8b418` (A4a partial: host/container TSDB series, agent remote_write frames, replay/backoff fixes, container expiry, agent scrape target env), and `b35c1a5` (A4b partial: host detail response/page, TSDB heatmap buckets, idempotent default host rules). Later commits add the default-rule local delivery proof, landing/auth rebrand, live Services page, release cross-build platforms, the `agent --checks-only` / `probe` alias, release installer systemd agent unit, Sentry envelope/error scrubbing/grouping storage and drainer, pinned Beszel v0.21.2 adoption (handshake, key persistence, SQLite adoption import), Sentry receivers, error-key/issue/release APIs and MCP issue tools. Inspect `git log --oneline origin/main..HEAD` for the live head. [PR #2](https://github.com/Dvorinka/crowsnest/pull/2) is open and must not be merged as complete. |
| Schema | 35 SQL migrations. Main has 27 through `20261222100000`; candidate adds `20261223010000`, `20261224010000`, `20261224020000`, `20261224030000_metric_alert_series.sql`, `20261224040000_metric_rule_routing.sql`, `20261224050000_scrape_discoveries.sql`, `20261224060000_beszel_adoption.sql` and `20261224070000_errors_core.sql`. Existing versions are append-only. Test fresh install and populated upgrades on disposable Postgres only. |
| Published versus deployed | No tags reported. A prior private Proxmox LXC v1.2.0 deployment was not probed or redeployed in this review. Rotate any previously exposed credentials through the operator's secret path before cutover. Local artifacts are not a published release. |
| Latest doc input | Loglane at `coreplanelabs/loglane` commit `7d3fb2e` (behaviour reference only, PolyForm Noncommercial) includes v2.0 dependency metrics/span identity; phase exit `v2.0-10`. A1-A3b are implemented locally; A2h manual exits and remaining A3/A4 are next. |
| Worktree state | Latest code pushed; checkpoint doc updates may be uncommitted. Landing/auth rebrand: `auth.tsx`, new `auth.css`, `auth-helpers.ts` with 10 unit tests, and expanded en/cs auth copy deliver a responsive two-column self-hosted showcase with interactive accessible tabs, live preview, staged reduced-motion-safe entrance, theme toggle and password/Caps Lock behavior. `just web-check` passed 82 files design-clean, 28/28 tests, typecheck and build. The worktree is expected clean; inspect Git + HANDOFF before trusting this checkpoint. A2e unified the chart kit in `web/src/components/charts/index.ts` (line, area, layer, heat, bars, histograms, uptime strips) with keyboard scrubbing, shared-clock crosshair, tooltips, table views, deploy/change markers and status/alert cursors; moved response-time chart and strips; 18 node tests. A2f records confirmed DNS/TLS changes as entity changes with surfaced errors and verifies cross-project links/change events; entity detail shows live signals for domains, checks, hosts and containers; Home chart markers use the shared helper. A2g makes the `serve` role own the embedded TSDB and its metrics loops even with `--no-worker`; `ingest` opens no local TSDB and returns 503 with logs unless remote metrics are configured; `worker` only opens remote metrics and logs why local loops run elsewhere; startup plan/smoke tests cover role combinations. A3b adds project-scoped scrape discovery configs (`/metrics/discoveries`), file/DNS/Docker resolution with operator allow-listed paths, relabeling, live target reconciliation and bounded parallel scrapes. A4a partial adds host/container TSDB series (`node_*`, `crowsnest_host_*`, `crowsnest_container_*`), server acceptance of agent remote_write frames through the project-scoped metrics path, offline sampling with ordered replay/backoff reset, container expiry after three intervals, and `CROWSNEST_AGENT_SCRAPE_TARGETS`. A4b partial adds the `GET /hosts/:id` detail envelope (containers + CPU/memory/IO/disk series), a Host detail page with charts and container table, TSDB-backed heatmap buckets, and idempotent default host alert rules (CPU, memory, `predict_linear` disk full, host silent) with `crowsnest_host_up`/last-seen series; the four rules now fire after their for-duration and drain to a local webhook receiver in tests, and `crowsnest agent --checks-only` (alias `crowsnest probe`) runs regional checks through the existing probe API, verified by a CLI websocket test. The landing/auth pages and the Services page are rebranded/polished and read real API data (Services uses `useEntityDetails` with 10 helper tests). `scripts/package-release.sh` adds linux/armv7 and freebsd/amd64; both cross-builds verified locally. A4c pins henrygd/beszel v0.21.2: CBOR keyasint CombinedData decoding, `/api/beszel/agent-connect` CheckFingerprint/GetData handshake, persistent `<dataDir>/id_ed25519` hub key, semver validation, scoped host persistence, and SQLite `systems`/`fingerprints`/`alerts`/`users`/`network_monitors` idempotent adoption import. Release packaging adds `crowsnest-agent.service`, agent installer mode, rollback/stop, scripts/units in archives, armv7 image target. A4d disposable Ubuntu KVM VM verified server install, start/ready, upgrade, rollback, stop, and agent install/connect; 50 real agent processes connected for a 30s fleet run (server 65.2 MB RSS / 4.80% of one core; agents avg 18.34 MB RSS / 0.338% CPU; all 50 up; log `a4d-vm-install.log`). v1.4-1/2/3 partial adds `error_keys`, `issues`, partitioned `error_events`, `releases`, `release_sessions`, `release_artifacts`, Sentry envelope/store/security receivers with scrubbing before fsynced spooling and CORS, fsynced error spool drainer (issues, sessions, release change markers), `/api/v1/error-keys`, `/api/v1/issues`, `/api/v1/releases` APIs, and MCP `list_issues`/`get_issue`. UI Issues page is still sample; source maps/upload, v1.4-5 rules/check-ins and phase exits remain. |

## Next executable action

**Continue A2h, A4d/A4e and v1.4, without marking roadmap boxes until accepted on integrated `main`.**

1. A2h: run the [manual accessibility matrix](docs/accessibility.md#manual-closeout) and v1.1 exits (spool crash, idle memory under 200 MB, Core with no optional adapter). Assistive-technology sign-off needs a person.
2. A3d Durability/backup remaining owner/install proof: `promtool` backfill with the project label on an installed candidate, TSDB backup/restore on deploy, and store-failure drill against a real remote store. A3e Explorer/exits: label autocomplete, compare-to-last-week and table are present in `web/src/pages/metrics.tsx`; still need real Grafana/test channel delivery and four-core capacity measurements (owner gate).
3. A4c/A4d/A4e: pinned Beszel agent live acceptance passed (container `henrygd/beszel-agent:0.21.2`, host `beszel-live` connected 18:41:14-18:53:43 UTC, 12m29s, one connection; linux/x86_64/8 cores/tdub, live CPU/memory/disk/network samples; infra stopped). Remaining A4d extensions: Docker image smoke and archive checksums verification, cross-build checks. A4e Proxmox fake API connector/read-only discovery remains.
4. v1.4 Errors: source map upload/artifact store and re-symbolication (v1.4-4), release/session aggregate import and UI, v1.4-5 rule kinds/metrics/check-ins, replace sample `issues.tsx` and add DSN setup UI, and fix the local pnpm version mismatch before final web gate.
5. A2g browser follow-up: exercise Events/PostHog/native/Sources screens on the embedded build with retention and personal-value hiding evidence; currently documented as pending visual proof.

Owner gates remain unchanged: real browser Web Push + Herald provider delivery, real Cloudflare zone, manual assistive-tech review, four-core capacity machine, native OS agents/Proxmox/Beszel test clusters, real provider cutovers, independent security review and 30-day trial. Record exact results and keep those boxes open.

## Main findings

| Priority | Finding | Slice / state |
|---|---|---|
| P1 | Metric rules had no resolve, skipped routing and maintenance, checked only the first series, and divided by zero after sub-ms step rounding. | A3a fixed locally (`d0db0e7`), tested firing/resolved/two series/maintenance/queue failure. |
| P1 | Alertmanager import matched every uptime `down` event and counted failures as imported. | A3c fixed locally (`fb44748`): metric-only routes, idempotent, real counts/failures, dry-run. |
| P1 | Service discovery helpers had no runtime caller. | A3b fixed locally (`c3577d1`): project `/metrics/discoveries` configs, allow-listed file/Docker paths, safenet DNS checks, relabeling, target reconciliation and bounded parallel scrapes; tests + migration round-trip pass. |
| P1 | The Beszel route rejects agent tokens and ignores later samples. | A4c fixed locally (`cc76df1`): pinned v0.21.2 handshake/key/import/scoped persistence; focused tests pass and a real pinned `beszel-agent:0.21.2` container reported for 12m29s on one connection with host facts and metrics. |
| P2 | `crowsnest ingest` opened its own TSDB; standalone `worker` had no metrics loops; `serve --no-worker` silently skipped metrics loops. | A2g fixed locally (`c44d669`): role plan, startup smoke tests, 503+log refusal, serve owns local loops. |
| P2 | Domain DNS/TLS change errors were discarded and entity detail showed only links/attrs/changes. | A2f fixed locally (`c44d669`): sync/record errors returned, signals card, chart marker helper + tests. |
| P2 | Hosts TSDB history, default rules, host detail and Docker/install packaging. | A4a/A4b partial (`1f8b418`, `b35c1a5`): host/container series, remote_write frames, offline replay/backoff, container expiry, scrape-target env, host detail API/page, TSDB heatmap buckets, idempotent default host rules, rule delivery/firing proof and the `agent --checks-only`/`probe` alias; install packaging and real hardware verification remain open. |
| P2 | Metric durability and backup proof was incomplete. | A3d test additions: acknowledged sample survives SIGKILL through TSDB WAL, snapshot restore reads the sample, remote-store failure returns 503. Real `promtool` backfill/installed candidate remains open (promtool not installed here). |
| P2 | Errors/Issues had only sample UI and no Sentry ingestion. | v1.4-1/2/3 partial locally: DSN keys, issues/events partitions, releases/sessions, Sentry receivers + scrub-before-spool spool and drainer, issue/release APIs, MCP issue tools; UI remains sample; v1.4-4/5 open. |

Dashboards, Inbox, Traces, Logs, Analytics and Sessions stay sample-labelled
until their phase ships a real path; Issues has real backend APIs/workers now
but its page remains sample-labelled until replaced. Events/ingest embedded
verification for A2g's screen/retention/personal-value/Sources list remains to
be exercised with browser evidence; the role split is covered by startup tests.

## Verification

- **A2e:** `just web-check` passed with 18/18 node tests
  (`browser-status.test.mjs`, `chart-kit.test.mjs`, `entity-signals.test.mjs`),
  design check 79 files clean, TypeScript and Vite build; charts are exported
  from `web/src/components/charts/index.ts` and all consumers import there.
- **A2f:** `go test ./internal/work -run TestRecordDomainChange -count=1`
  passed (project-scoped dns/tls markers survive, cross-project read empty,
  closed store error returned). `go test ./internal/api -run TestEntityGeneratedLinksStayInsideProject -count=1`
  passed (foreign domain/check/entity links return 404, foreign change events
  cannot be stored, lists are project-scoped). `go test ./internal/entity ...`
  existing lifecycle/isolation tests cover service links.
- **A2g:** `go test ./cmd/crowsnest -run 'TestRoleCombinationStartupPlans|TestOnlyServeOpensEmbeddedMetricsStore|TestRoleStartupSmoke' -count=1`
  passed: role matrix, local store exclusivity and real startup/shutdown for
  serve, serve --no-worker, ingest and worker (serve creates/open metrics dir,
  ingest/worker do not). `go test ./internal/api -run TestMetricsIngestRefusedWithoutStoreAndLogsWhy -count=1`
  passed: Remote Write and OTLP metric endpoints return 503 and log why when
  no store is configured.
- **A3b:** `go test ./internal/work -run 'TestFileDiscoveryAllowlistRelabelAndEscape|TestDNSDiscoveryChecksAnswersThroughSafenet|TestDockerDiscoveryAllowlist|TestDiscoveryRefreshAddsUpdatesAndRemovesTargets|TestSlowScrapeDoesNotDelayOtherTargets' -count=1`
  passed: allow-list and symlink-escape refusal, safenet-blocked DNS answer,
  Docker socket allow-list, target appear/update/remove and existing ID reuse,
  and a blocked slow scrape not delaying a fast one. `go test ./internal/api -run 'TestScrapeDiscoveriesAreProjectScopedAndValidated|TestRoutesAreInTheSpec' -count=1`
  passed. `go test ./internal/testdb -run TestMigrationRoundTrip -count=1`
  passed after the A3b migration (`a3b-mig3.log`); migration round-trip was
  also rerun after tuning the disposable Postgres container (`fsync=off`) and
  passed in 4.3s.
- **A4b partial focused:** `go test ./internal/api -run 'TestHostsManagement|TestHostAgent|TestHostsModuleGate|TestHostsManagementHonestSurface' -count=1` passed (including default-rule idempotency and detail envelope), `go test ./internal/api -run TestHostDetailAndHeatmapUseRealTSDBBuckets -count=1` passed (real TSDB samples fill heatmap buckets and host detail series), `go test ./internal/work -run TestDefaultHostRulesFireAndDeliverToLocalReceiver -count=1` passed (all four default rules become pending, then fire after their for-duration and drain to a local webhook receiver), and `just web-check` passed with design 80 files clean, 18/18 tests and Vite build (`a4b-web.log`).
- **A4a partial focused:** `go test ./internal/agent -count=1` passed (including
  replay-preserves-unsent and offline-sampling tests), `go test ./internal/work -run 'TestHostSampleMetrics|TestRemoteWriteFrameSamples' -count=1`
  passed, `go test ./internal/store -run TestExpireHostContainersRemovesStaleRowsAndEntities -count=1`
  passed, `go test ./cmd/crowsnest -run TestParseAgentScrapeTargets -count=1`
  passed, and `go test ./internal/api -run 'TestHostAgent|TestHostsManagement' -count=1`
  passed.
- **A3d focused:** `go test ./internal/metrics -run 'TestAcknowledgedSampleSurvivesSIGKILL|TestTSDBRestoreFromSnapshot' -count=1`
  passed; `go test ./internal/api -run TestRemoteMetricsStoreFailureReturnsRetryable503 -count=1`
  passed. `promtool` is not installed in this environment, so installed-candidate
  backfill and real remote-store drills remain open.
- **A4c real-agent check:** `go test ./internal/api -run 'Beszel|TestRoutesAreInTheSpec'` passed (14.9s) including header/semver rejection, fingerprint handshake, repeated GetData samples, adoption import/idempotent repeat, legacy import tests and OpenAPI parity; `go test ./internal/ingest/agentproto` passed; `go test ./internal/mcp` passed with new `list_issues`/`get_issue` tools. Real pinned `henrygd/beszel-agent:0.21.2` container connected to `/api/beszel/agent-connect`, finished CheckFingerprint, and reported linux/x86_64, 8 cores, hostname `tdub`, kernel, CPU/memory/disk network and temperature samples from 18:41:14 to 18:53:43 UTC (12m29s, one logon, live lastSeen/CPU updated each 60s poll); test server/container stopped afterward.
- **A4d VM and fleet evidence:** disposable Ubuntu noble KVM VM (`/home/tdvorak/.cache/crowsnest-vm/`): `scripts/install.sh` installed server, `/readyz` ready; upgrade to v1.2.4-test preserved previous binary; `--rollback` restored v1.2.3-test and service active; `--stop` stopped it; `--agent` installed agent service and it connected to the VM server as host `vm-host` (up). 50 real `crowsnest agent` processes against a fresh disposable Postgres database: all 50 hosts `up`, server 65.2 MB RSS / 4.80% one core, agents average 18.34 MB RSS / 0.338% CPU (total 16.90% one core). Log summary `/home/tdvorak/.cache/crowsnest-checks/a4d-vm-install.log`.
- **v1.4 errors foundation:** `go test ./internal/ingest/sentry ./internal/errors` passed (envelope parser/malformed/ID/DSN/auth, scrub secrets/cards/IP, grouping fixtures, release session health, spool scrubbing/reopen/full/failed drain, drainer idempotent issues/regression/release deploy markers). `go test ./internal/store -run 'TestErrorKeys|TestIssueLifecycle|TestReleases|TestPruneError'` and `go test ./internal/testdb -run TestMigrationRoundTrip` passed. `go test ./internal/api -run 'TestSentry|TestErrorKeysAndIssuesAPIWorkflow'` passed (401/403/202/413/429, CORS, scrub-before-disk, module gate, rate limit, spool full, store/security endpoints, key/issue/release API workflow, read-only key mutation denied).
- **A4b completion extras:** `go test ./cmd/crowsnest -run TestProbeCLIAndAgentChecksOnlyShareProbePath -count=1` passed (both `probe` and `agent --checks-only` connect with the same probe API hello and stop cleanly, and reject a missing probe token identically); `just web-check` passed on the Services page with 83 files clean, 38/38 tests and Vite build (`services-web-check.log`). FreeBSD amd64 and Linux armv7 cross-builds produced static ELF binaries before removal.
- **Final gates:** full `just check` passed on the latest code (`CHECK:0`, log `/home/tdvorak/.cache/crowsnest-checks/current-just-check-v14c.log`, all packages `ok`). The web gate sequence (`pnpm generate`, schema diff, `pnpm design`, `pnpm typecheck`, `pnpm test:browser-status` 38/38, `pnpm build`) passed (`current-web-check-v15.log`: 83 files design-clean, 38/38 tests, Vite build). `just web-check` itself currently trips Corepack's nested pnpm 12.21/12.26 version check in this shell, not a code failure; invoke the same sequence with the pinned pnpm. Earlier `just web-check` passed on `c3577d1` (log
  `/home/tdvorak/.cache/crowsnest-checks/current-web-check5.log`: generated
  schema matches, design clean, TypeScript, 18/18 node tests, Vite build).
  Full `just check` passed on `773f63a` including the A4a partial changes
  (`CHECK:0`, log `/home/tdvorak/.cache/crowsnest-checks/current-just-check7.log`);
  the A4b changes passed full `just check` (`CHECK:0`, log
  `/home/tdvorak/.cache/crowsnest-checks/current-just-check12.log`) at
  `9edb022` after the default host rule delivery test landed. Both used the
  disposable Postgres 16 container with `fsync=off` and `TMPDIR=/tmp`. Because shared-host ext4 fsync
  stalls made `/var/tmp` SQLite fixtures exceed timeouts, the disposable
  container was tuned with `fsync=off` and this gate used `TMPDIR=/tmp`; rerun
  with `TMPDIR=/var/tmp` on a quiet host before release. The Kuma public-page
  tests now explicitly enable the `status_pages` module, and the SQLite
  maintenance fixture disables synchronous commits for test speed.
- **Not run / owner gates:** real browser Web Push + Herald delivery, real
  Cloudflare zone operations, manual assistive-technology matrix, four-core
  capacity, native OS agent/Proxmox/Beszel clusters, real provider cutovers,
  independent security review, and the 30-day trial. Fixture tests are not
  provider or release acceptance.

## Open gates and resume triggers

- **Core and v1.1:** run real browser Web Push against an isolated install,
  verify Herald with a confirmed provider and authorized recipient, complete
  manual assistive-technology checks, and verify remaining scope/shell/signal
  exits.
- **v1.2:** finish [A3](docs/completion-plan.md#a3-finish-v12-metrics); bring
  real Grafana/test channel, scratch metrics store and four-core environment.
- **v1.3:** run supported OS/hardware, Beszel, collector, installer and fleet
  checks in [A4](docs/completion-plan.md#a4-finish-v13-hosts); native builds,
  four-core capacity, real Proxmox test-cluster verification, and remaining A4d
  image/archive verification remain owner gates. A4c real container 12-minute continuity passed locally; keep the container
  restart/reconnect check open.
- **v1.4:** finish source maps/releases, issue UI/DSN setup, rule kinds/metrics/
  check-ins and phase exit; then v1.5+ phases.
- **Publishing:** integration, tags, releases, provider actions and deployment
  require user authorization. Continue ready local work while blocked; keep
  roadmap boxes unchecked until acceptance on integrated `main`.

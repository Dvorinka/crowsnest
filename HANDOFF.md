# crowsnest handoff

Updated: 2026-12-24. This is the single current checkpoint. The
[roadmap](ROADMAP.md) owns scope and exit criteria; the
[execution guide](docs/completion-plan.md) owns slices A1 to A4 and
[phases.md](docs/phases.md) owns v1.4 to v3.0. This checkpoint records the
Hosts A1 closeout on the branch candidate. It does not authorize a merge,
release, deployment, or changes to shared infrastructure.

## Current stage

| State | Evidence |
|---|---|
| Integrated `main` | Remote `5cce39f`. `732218a` integrated tenancy/events/spool and embedded metrics; `5cce39f` adds the Cloudflare DNS CLI and layout changes. Core is usable, v1.1/v1.2 foundations are present, and the remaining release exits in `ROADMAP.md` are open. |
| Branch candidate | `feat/roadmap-complete` contains the review queue and Loglane roadmap updates through `f158f8a`, plus `4a8aca6` (A1a), `e961b23` (A1b), `32134bd` (A1c), `e748da5` (A1d) and `47a8321` (populated Hosts migration test). Inspect `git log --oneline origin/main..HEAD` for the live head and count rather than trusting a self-referential checkpoint hash. [PR #2](https://github.com/Dvorinka/crowsnest/pull/2) is open. GitHub checks on the live head must be inspected separately; mergeability and green CI are not acceptance. |
| Schema | Main has 27 SQL migrations through `20261222100000`; the candidate adds `20261223010000_core_v11_closeout.sql`, `20261224010000_hosts_engine_room.sql` and `20261224020000_hosts_liveness.sql` (30 total). Keep existing versions append-only. Test both fresh install and populated upgrade without changing the development database. |
| Published versus deployed | `git ls-remote origin 'refs/tags/*'` returned no tags. Prior handoff reports a private Proxmox LXC running a v1.2.0 binary via systemd and a tunnel; this review did not probe or redeploy it. Verify the actual installed revision and rotate any previously exposed credentials through the operator's approved secret path before any live cutover. The local RC artifact and LXC installation are not a published release or a Proxmox product integration. |
| Latest doc input | Loglane was reviewed at `coreplanelabs/loglane` commit `7d3fb2e` on 2026-12-23. It is a behaviour reference only under PolyForm Noncommercial. v2.0 now includes dependency metrics, span identity and service map slice `v2.0-9`; phase exit is `v2.0-10`. A1 is complete locally; A2 is next. |
| Worktree state | A1 closed locally. A1a scoped and module-gated all nine `/hosts` management routes with `404` for foreign host IDs. A1b replaced the shared agent token with per-host token auth, identity from the token row, module/token re-check on each write, session closure on rotate/delete, and removed `/agent/beszel` plus the server `CROWSNEST_AGENT_TOKEN`. A1c splits heartbeat from metrics, stores host facts, acknowledges heartbeats, persists `interval_seconds` and sweeps silent hosts down after three intervals with a 60-second floor. A1d returns one working enrollment command from `CROWSNEST_PUBLIC_URL`, drops `dockerCommand`, returns `501 not_implemented` for default alerts, serves only real heatmap points, and rebuilds the Hosts page with honest states and an Add host flow. The worktree is expected to be clean; inspect Git before trusting this checkpoint. |

## Next executable action

**A2a - Branch carry-over review and proofs. Do not mark phase exits complete on fixtures alone.**

1. Read [A2a](docs/completion-plan.md#a2-close-core-and-v11-against-real-data).
   Review `20261223010000`, probe dispatch, Kuma routing markers, event
   retention, Web Push, Herald and the Cloudflare CLI against `main`.
2. Prove two workspaces cannot see or claim each other's probe work (existing
   `TestProbeWorkspaceIsolationAndAPIKeyAuth`) and add a two-project Kuma
   import test showing the untouched project is unchanged.
3. Extend the Cloudflare CLI (`CLOUDFLARE_API_URL` override or equivalent) and
   test `cf` against a local fake API: dry behavior, pagination, partial
   failure, and no deletion of records it did not create.
4. Web Push opt-in/send/unsubscribe/expiry in a real browser and real Herald
   delivery or a real Cloudflare zone still need the owner gates; record
   exact results and keep those boxes open.

Then continue A2b (tenancy/module policy and OpenAPI `module_disabled`),
A2c-A2h, A3, A4 and [phases.md](docs/phases.md).

## Main findings

Full list with locations: [A1 defect table](docs/completion-plan.md#a1-make-hosts-safe-to-integrate).

| Priority | Finding | Slice |
|---|---|---|
| P1 | Metric rules send no resolve, skip routing and maintenance, and check only the first series. A tiny PromQL step rounds to zero, then is divided by. | A3a |
| P1 | Alertmanager import creates rules that match every uptime `down` event, and counts failures as imported. | A3c |
| P1 | Service discovery has helpers but no runtime caller. | A3b |
| P1 | The Beszel route rejects agent tokens and ignores later samples. | A4c |
| P2 | `crowsnest ingest` opens its own TSDB, and a standalone worker has none. | A2g |
| P2 | Hosts has no TSDB history, default rules, host detail or Docker/install packaging yet; the UI shows only the latest sample and a disabled default-alerts button. | A4a/A4b/A4d |

A1 is implemented and verified locally. Errors, Dashboards, Inbox, Traces,
Logs, Services, Analytics and Sessions are sample screens. Keep them labeled
until their phase ships a real path.

## Verification

Measured on 2026-12-24 at `47a8321` on this checkout:

- **A1a focused tests:** `go test ./internal/api -run 'TestHostsManagement' -count=1`
  passed on disposable Postgres 16 (`crowsnest-a1a-pg`, `postgres:16-alpine`).
  The tests cover all nine `/hosts` routes with two workspaces and two
  projects, module on/off/missing, viewer/admin roles and foreign IDs unchanged.
- **A1b focused tests:** `go test ./internal/api -run 'TestHostAgent|TestAgentConnect' -count=1`
  passed. They cover token identity ignoring `hello.name`, cross-project write
  isolation, rotation/delete revocation (including a direct DB rotation while
  a session is open), module disabled/missing at connect and writes, and the
  shared server token returning `401`.
- **A1c focused tests:** `go test ./internal/api -run 'TestHostAgentHeartbeatFactsAndReply|TestHostAgentSilentSweepAndRecovery' -count=1`,
  `go test ./internal/api -run TestHostAgentIdleSessionStaysConnectedPastDeadline -count=1`
  (48-second idle connection, one connect) and
  `go test ./internal/store -run 'TestHost|TestMarkSilentHostsDown' -count=1`
  passed. Threshold tests cover 5s/10s/30s intervals and the 60s floor.
- **A1d focused tests:** `go test ./internal/api -run TestHostsManagementHonestSurface -count=1`
  passed; default alerts `501 not_implemented`, command built from the public
  URL, no `dockerCommand`, and heatmap null buckets with only the reported
  point. `TestRoutesAreInTheSpec` passed after unregistering Beszel.
- **Populated migration:** `go test ./internal/testdb -run TestHostsMigrationPopulatedUpgrade -count=1`
  passed across `20261224010000` and `20261224020000` with rollback/reapply and
  preserved prior domain/monitor rows.
- **Backend gate:** `TMPDIR=/var/tmp just check` passed (exit 0) on `47a8321`
  on the disposable Postgres 16 container (port 32768 during this run).
  `/tmp` is a small tmpfs and the Go temp directory was recreated during the
  run; use `TMPDIR=/var/tmp` and ensure `/home/tdvorak/.cache/go-tmp` exists.
- **Dashboard gate:** `just web-check` passed on `e748da5` (web files unchanged
  since): generated schema matches, design checks, TypeScript, 7/7
  browser-status unit tests without skips, and Vite build.
- **Embedded browser proof:** built `just web-build` + `go build`, migrated a
  throwaway `crowsnest_ui` database, and exercised the embedded dashboard with
  `agent-browser`:
  - empty Hosts state: "No hosts report to this project yet." plus Add host;
  - Add host modal created `ui-node`, displayed the token once and the exact
    command `CROWSNEST_SERVER=http://127.0.0.1:18080 CROWSNEST_AGENT_TOKEN=... crowsnest agent`;
    running that exact command enrolled the host, which showed Up with CPU,
    memory, disk and IO wait values;
  - a second host with no agent showed missing values as `-` and "waiting for
    the first heartbeat";
  - "Default alerts" rendered disabled;
  - heatmap had 72 cells, 71 no-data and 1 real coloured point;
  - loading (`Loading...`) and error (`Failed to fetch`, via aborted API route)
    states rendered through `QueryState`;
  - disabling the `hosts` module rendered "Hosts is off" and blocked the page.
  Screenshots are local evidence under `/home/tdvorak/.cache/crowsnest-checks/ui-hosts-*.png`.
  The temporary server, agent, database and binary were removed after the run.
- **Not run / owner gates:** real browser Web Push delivery, real Herald
  delivery, real Cloudflare zone operations, real assistive-technology review,
  `just backup-check`, `just sdk-contract`, Helm lint, native OS agent runs,
  Beszel/Proxmox verification, and any release/deployment.

## Open gates and resume triggers

The [owner gates](docs/completion-plan.md#external-gates-and-start-conditions)
list what only the owner can supply.

- **Core and v1.1:** run real browser Web Push against an isolated install,
  verify Herald using a confirmed provider and authorized safe recipient,
  complete manual assistive-technology checks, and verify remaining scope,
  shell and signal exits. Fixture delivery is not provider sign-off.
- **v1.2:** finish [A3](docs/completion-plan.md#a3-finish-v12-metrics); bring a
  real Grafana instance and test channel, a scratch metrics store and a
  four-core environment. Do not mark the phase complete on contract tests alone.
- **v1.3:** run the supported OS/hardware, Beszel, collector, installer and
  fleet checks in [A4](docs/completion-plan.md#a4-finish-v13-hosts) after A1.
  Native builds and runtime on those targets, and authorized Proxmox
  test-cluster verification remain open.
- **Publishing:** user authorization is required for integration, tags,
  release publication, provider actions and deployment. Continue ready
  local work while these are blocked. A successor on another checkout must
  receive the complete authorized patch, including new documentation files.

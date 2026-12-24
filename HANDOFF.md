# crowsnest handoff

Updated: 2026-12-24. This is the single current checkpoint. The
[roadmap](ROADMAP.md) owns scope and exit criteria; the
[execution guide](docs/completion-plan.md) owns slices A1 to A4 and
[phases.md](docs/phases.md) owns v1.4 to v3.0. This checkpoint records the
Hosts A1a slice landing on the branch candidate. It does not authorize a
merge, release, deployment, or changes to shared infrastructure.

## Current stage

| State | Evidence |
|---|---|
| Integrated `main` | Remote `5cce39f`. `732218a` integrated tenancy/events/spool and embedded metrics; `5cce39f` adds the Cloudflare DNS CLI and layout changes. Core is usable, v1.1/v1.2 foundations are present, and the remaining release exits in `ROADMAP.md` are open. |
| Branch candidate | `feat/roadmap-complete` contains the review queue and Loglane roadmap updates through `f158f8a`, plus `4a8aca6` (A1a). Inspect `git log --oneline origin/main..HEAD` for the live head and count rather than trusting a self-referential checkpoint hash. [PR #2](https://github.com/Dvorinka/crowsnest/pull/2) is open. GitHub checks on the live head must be inspected separately; mergeability and green CI are not acceptance. |
| Schema | Main has 27 SQL migrations through `20261222100000`; the candidate adds `20261223010000_core_v11_closeout.sql` and `20261224010000_hosts_engine_room.sql` (29 total). Keep existing versions append-only. Test both fresh install and populated upgrade without changing the development database. |
| Published versus deployed | `git ls-remote origin 'refs/tags/*'` returned no tags. Prior handoff reports a private Proxmox LXC running a v1.2.0 binary via systemd and a tunnel; this review did not probe or redeploy it. Verify the actual installed revision and rotate any previously exposed credentials through the operator's approved secret path before any live cutover. The local RC artifact and LXC installation are not a published release or a Proxmox product integration. |
| Latest doc input | Loglane was reviewed at `coreplanelabs/loglane` commit `7d3fb2e` on 2026-12-23. It is a behaviour reference only under PolyForm Noncommercial. v2.0 now includes dependency metrics, span identity and service map slice `v2.0-9`; phase exit is `v2.0-10`. Immediate work remains A1. |
| Worktree state | `4a8aca6` scopes and module-gates all nine `/hosts` management routes, returns `404` for foreign host IDs, documents `404` on `/hosts/containers`, fixes `UpdateHost` parameter numbering and `DeleteHost` not-found handling, and fixes host-container reads against the landed schema (no `created_at`/`updated_at` columns). The worktree is expected to be clean; inspect Git before trusting this checkpoint. |

## Next executable action

**A1b - Per-host agent identity. Do not merge PR #2 as complete.**

1. Read [A1b](docs/completion-plan.md#a1-make-hosts-safe-to-integrate).
2. Add failing tests in [hosts_test.go](internal/api/hosts_test.go): a host token
   for project B cannot write project A, `hello.name` does not choose the host,
   a rotated or deleted token gets `401`, an already open session cannot write
   after rotation (including when the token change happens in the DB from
   another process), and disabling or missing the `hosts` module stops
   connect and writes.
3. Authenticate the agent WebSocket with `FindHostByToken`; derive project,
   workspace and host from that row; check the `hosts` module at connect and
   on each write; re-check the token hash on each write; close open sessions on
   rotate/delete. Remove the shared server `CROWSNEST_AGENT_TOKEN` (keep it for
   the agent process). Unregister the unusable Beszel route.
4. Run the focused tests on disposable Postgres 16, then the normal gates.

Then continue A1c, A1d, A2, A3, A4 and [phases.md](docs/phases.md).

## Main findings

Full list with locations: [A1 defect table](docs/completion-plan.md#a1-make-hosts-safe-to-integrate).

| Priority | Finding | Slice |
|---|---|---|
| P0 | Per-host tokens get `401`. Only one shared server token works, and an agent picks its host by name. | A1b |
| P0 | Heartbeats fail in the database with the error discarded, healthy agents drop every 45 seconds, and nothing marks a host down. | A1c |
| P1 | The shown install command is rejected by the CLI. Default alerts create nothing, the heatmap repeats one sample, and IO wait always reads 0. | A1d |
| P1 | Metric rules send no resolve, skip routing and maintenance, and check only the first series. A tiny PromQL step rounds to zero, then is divided by. | A3a |
| P1 | Alertmanager import creates rules that match every uptime `down` event, and counts failures as imported. | A3c |
| P1 | Service discovery has helpers but no runtime caller. | A3b |
| P1 | The Beszel route rejects agent tokens and ignores later samples. | A4c |
| P2 | `crowsnest ingest` opens its own TSDB, and a standalone worker has none. | A2g |

A1a is implemented and verified locally on `4a8aca6`. Errors, Dashboards,
Inbox, Traces, Logs, Services, Analytics and Sessions are sample screens.
Keep them labeled until their phase ships a real path.

## Verification

Measured on 2026-12-24 at `4a8aca6` on this checkout:

- **A1a focused tests:** `go test ./internal/api -run 'TestHostsManagement' -count=1`
  passed on disposable Postgres 16 (`crowsnest-a1a-pg`, `postgres:16-alpine`).
  The initial failing run showed the old default-project/ungated behavior;
  the three tests cover all nine `/hosts` routes with two workspaces and two
  projects, module on/off/missing, viewer/admin roles and foreign IDs unchanged.
- **Store:** `go test ./internal/store -run TestHost -count=1` passed.
- **Backend gate:** `TMPDIR=/var/tmp just check` passed (exit 0) on the same
  disposable Postgres 16, including `lint`, `go build ./...` and
  `go test ./... -race -count=1` for every package. `/tmp` is a small tmpfs;
  using `/var/tmp` avoided spurious TSDB disk-quota failures.
- **Dashboard gate:** `just web-check` passed after committing the generated
  client: generated schema matches, design checks, TypeScript, 7/7
  browser-status unit tests without skips, and Vite build.
- **Not run in this slice:** browser/assistive checks, real providers,
  populated upgrade beyond package tests, `just backup-check`, `just sdk-contract`,
  Helm lint, and real deployment.
- Prior review reproduced the remaining hosts defects with throwaway tests
  outside the repository; passing CI does not cover them.

Historical evidence, not reverified by this slice: the prior checkpoint in
`ed117f1` records a local v1.2.0-rc2 package (six binary archives plus Helm,
checksums verified), a Linux image smoke, Core backup/restore, live
PostHog/Segment SDK ingestion and live-domain/PromQL checks. It also records
a laptop TSDB microbenchmark; that does not satisfy the four-core live
capacity exit. The [accessibility matrix](docs/accessibility.md) predates
Hosts and does not prove WCAG conformance.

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
  Native builds and runtime on those targets, a populated Hosts migration
  regression, and authorized Proxmox test-cluster verification remain open.
- **Publishing:** user authorization is required for integration, tags,
  release publication, provider actions and deployment. Continue ready
  local work while these are blocked. A successor on another checkout must
  receive the complete authorized patch, including new documentation files.

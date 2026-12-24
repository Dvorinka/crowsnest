# crowsnest handoff

Updated: 2026-12-24. This is the single current checkpoint. The
[roadmap](ROADMAP.md) owns scope and exit criteria; the
[execution guide](docs/completion-plan.md) owns slices A1 to A4 and
[phases.md](docs/phases.md) owns v1.4 to v3.0. This checkpoint records the
review queue and the Loglane competitor documentation update. It does not
authorize a merge, release, deployment, or changes to shared infrastructure.

## Current stage

| State | Evidence |
|---|---|
| Integrated `main` | Remote `5cce39f`. `732218a` integrated tenancy/events/spool and embedded metrics; `5cce39f` adds the Cloudflare DNS CLI and layout changes. Core is usable, v1.1/v1.2 foundations are present, and the remaining release exits in `ROADMAP.md` are open. |
| Branch candidate | `feat/roadmap-complete` contains `d7d49e7` plus later checkpoint-only updates. Inspect `git log --oneline origin/main..HEAD` for the live head and count rather than trusting a self-referential checkpoint hash. [PR #2](https://github.com/Dvorinka/crowsnest/pull/2) is open. GitHub reported backend, web and chart checks passed and merge state clean on `aef09cc`; checks on the live head must be inspected separately. Mergeability and green CI are not acceptance. Branch changes include Web Push, Herald, probe/Kuma scope changes (`baa8aff`), agent transport and host inventory (`6f4ade2`, `fe52f03`), API-backed Hosts reads (`84ac155`), the review work queue (`3d3fead`), the systemd installer/package inclusion (`aef09cc`) and the Loglane roadmap documentation (`d7d49e7`). |
| Schema | Main has 27 SQL migrations through `20261222100000`; the candidate adds `20261223010000_core_v11_closeout.sql` and `20261224010000_hosts_engine_room.sql` (29 total). Keep existing versions append-only. Test both fresh install and populated upgrade without changing the development database. |
| Published versus deployed | `git ls-remote origin 'refs/tags/*'` returned no tags. Prior handoff reports a private Proxmox LXC running a v1.2.0 binary via systemd and a tunnel; this review did not probe or redeploy it. Verify the actual installed revision and rotate any previously exposed credentials through the operator's approved secret path before any live cutover. The local RC artifact and LXC installation are not a published release or a Proxmox product integration. |
| Latest doc input | Loglane was reviewed at `coreplanelabs/loglane` commit `7d3fb2e` on 2026-12-23. It is a behaviour reference only under PolyForm Noncommercial. v2.0 now includes dependency metrics, span identity and service map slice `v2.0-9`; phase exit is `v2.0-10`. Immediate work remains A1. |
| Worktree state | The formerly uncommitted installer files are integrated in `aef09cc`; do not run the installer on the workstation. The Loglane competitor analysis plus the v2.0 dependency-metrics, span-identity and service-map roadmap updates are integrated in `d7d49e7`. The worktree is expected to be clean; inspect Git before trusting this checkpoint. |

## Next executable action

**A1a - Scope and module gate for Hosts. Do not merge PR #2 as complete.**

1. Read [A1](docs/completion-plan.md#a1-make-hosts-safe-to-integrate) and the
   [slice recipe](docs/completion-plan.md#slice-recipe).
2. In [hosts_test.go](internal/api/hosts_test.go), using the fixture from
   [tenancy_isolation_test.go](internal/api/tenancy_isolation_test.go), add a
   test: a host created in project A must not appear for project B, and
   project B with the module off or missing must get `403 module_disabled`.
3. Run it on disposable Postgres 16 and see it fail.
4. Fix [hosts.go](internal/api/hosts.go) and
   [router.go](internal/api/router.go), then finish A1a's "Done when" line.

Then continue A1b, A1c, A1d, A2, A3, A4 and [phases.md](docs/phases.md).

## Main findings

Full list with locations: [A1 defect table](docs/completion-plan.md#a1-make-hosts-safe-to-integrate).

| Priority | Finding | Slice |
|---|---|---|
| P0 | Every Hosts route reads and writes the default project and skips the module gate. | A1a |
| P0 | Per-host tokens get `401`. Only one shared server token works, and an agent picks its host by name. | A1b |
| P0 | Heartbeats fail in the database with the error discarded, healthy agents drop every 45 seconds, and nothing marks a host down. | A1c |
| P1 | The shown install command is rejected by the CLI. Default alerts create nothing, the heatmap repeats one sample, and IO wait always reads 0. | A1d |
| P1 | Metric rules send no resolve, skip routing and maintenance, and check only the first series. A tiny PromQL step rounds to zero, then is divided by. | A3a |
| P1 | Alertmanager import creates rules that match every uptime `down` event, and counts failures as imported. | A3c |
| P1 | Service discovery has helpers but no runtime caller. | A3b |
| P1 | The Beszel route rejects agent tokens and ignores later samples. | A4c |
| P2 | `crowsnest ingest` opens its own TSDB, and a standalone worker has none. | A2g |

Errors, Dashboards, Inbox, Traces, Logs, Services, Analytics and Sessions are
sample screens. Keep them labeled until their phase ships a real path.

## Verification

Measured on 2026-12-23 at `ed117f1`; later commits `3d3fead`, `aef09cc` and `d7d49e7` did not change Go or dashboard runtime code:

- **Backend:** formatting, vet and build passed. Every Go package passed with
  the race detector on disposable Postgres 16, but not in one green
  `just check` run. `TestDockerCollectorUnixSocket` failed with
  `bind: invalid argument` because the temp path inside this checkout was too
  long; that package passed with the normal temp path. See
  [recovery](docs/development.md#recover-a-failed-run).
- **Hosts defects:** the per-host token, Beszel, heartbeat, 45-second drop and
  install-command findings were reproduced with throwaway tests outside the
  repository. The rest come from reading the only code path. Passing CI does
  not catch any of them.
- Git remote heads and PR #2 checks match the revisions above. No published
  tag was observed. This did not exercise a remote deployment.
- `just web-check` passed on the candidate: generated schema unchanged,
  72 files passed design checks (3 existing exemptions), TypeScript passed,
  7/7 browser-status unit tests passed without skips, and Vite built. This is
  not an end-to-end Hosts, integration, or assistive-technology test.
- `bash -n scripts/install.sh scripts/package-release.sh` passed. No
  installer, native platform run, local release workflow or production
  deployment was executed by this command.
- Not run: `just backup-check`, `just sdk-contract`, Helm lint (no `helm`
  here), browser checks, real providers and live capacity.
- **Docs consistency after the Loglane update:** 169 open roadmap boxes all
  carry known slice IDs; 574 local markdown links resolve. `docsync check`
  still exits 2 with 62 findings, but a baseline comparison shows this
  update adds none. These are static documentation checks, not product tests.

Historical evidence, not reverified by the review: the prior checkpoint in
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

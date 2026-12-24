# Agent notes - crowsnest

Start with [PROMPT.md](PROMPT.md), [ROADMAP.md](ROADMAP.md) and
[HANDOFF.md](HANDOFF.md). Use the [execution guide](docs/completion-plan.md)
(A1 to A4) and [phases.md](docs/phases.md) (v1.4 to v3.0) for the next
slice's steps and acceptance. Read [the project map](docs/project-map.md)
for the feature's entry points and tests, then the matching design in the
[docs index](docs/README.md). [Development](docs/development.md) gives
setup, gates and failure recovery. The [vision](docs/vision.md) defines scope.

## Non-negotiables

- Port from permitted sources in [docs/porting.md](docs/porting.md). Keep
  a one-line source header in each ported file and list its project in
  [NOTICE](NOTICE). FSL, BSL and AGPL sources are behavior references only.
  Exclude PostHog `ee/` from porting.
- Ship real routes with tested behavior. Keep unwired UI clearly labeled
  sample and its backend actions disabled.
- Keep a self-hosted Core path with one binary and Postgres. Optional
  adapters are off by default and features degrade when they are absent.
- Confirm domain changes with two matching observations. Change downtime
  state after retries and configured quorum. Maintenance suppresses
  delivery independently of state.
- Route user-supplied outbound destinations through [safenet](internal/safenet/).
  Operator settings control private destinations. Keep secrets in the
  configured secret paths, out of source, docs, fixtures and logs.
- Keep existing landed goose migrations append-only. Check earlier SQL
  dependencies before testing or transferring later migrations.
- Scope each project/workspace read, write, queued job and public token
  path to its resolved owner. Keep global access deliberate. Use parameters
  and parent checks in SQL and fail closed at scope boundaries.
- Postgres is the control plane. The target metrics store is the embedded
  TSDB. ClickHouse is optional for traces, logs, product events and
  replays. Preserve the existing Postgres custom-events contract while
  moving it behind the v1.1 ingestion boundary in its authorized slice.
- New protocol ingest authenticates to a project, validates/limits the
  payload, resolves entities and goes through the spool. Acknowledge only
  after durable acceptance. Use upstream wire formats and contract-test
  against official SDKs or fixtures.
- Use plain labels in the UI. Reuse shared components and tokens from the
  [Pennant design system](docs/design/system.md), with self-hosted fonts.

## Work a slice through the normal entry point

1. **Orient.** Inspect the current branch, dirty files, migrations, tests, and
   the handoff. Decide the narrow acceptance condition and dependencies.
2. **Contract.** Change [OpenAPI](api/openapi.yaml) first for API changes.
   Run `just web-generate`. Keep documented methods, statuses and payloads
   compatible. Update the mock when the dashboard consumes the operation.
3. **Runtime.** Add a migration when needed (`just migration <name>`), the
   scoped store and handler, and route it behind the correct role, scope and
   module. Follow jobs, CLI, public routes or SDK entry points where relevant.
4. **Verification.** Reuse the feature tests. Add a regression for uncovered
   behavior and exercise negative cases at trust boundaries. Test backend
   changes with `just check` on real Postgres and dashboard/API changes with
   `just web-check`. Use the [verification matrix](docs/development.md#required-evidence)
   for browser, migration, import, package and protocol evidence.
5. **Record.** Review the complete diff, including untracked dependencies.
   Update the relevant docs. Track work verified only in the checkout as local
   in [HANDOFF.md](HANDOFF.md). Check a roadmap item only when its acceptance
   is satisfied on integrated `main`.

## Continue and hand off

- Use the [execution order](ROADMAP.md#execution-order) to pick the next ready
  slice. Within authorized continuous work, continue after verification.
  Waiting on a provider, approval, test environment or another lane blocks
  the dependent slice. Name the dependency, record the resume trigger and
  work the next independent ready item in the active phase.
- On a failed gate, inspect the actual error, fix the in-scope cause or
  recover the environment, and rerun. After two failed recoveries with the
  same blocker, checkpoint it and switch ready work. Keep dependency and
  release checks open until the test runs and passes.
- Update the single canonical [HANDOFF.md](HANDOFF.md) before context
  exhaustion, a provider change, or a pause. Include exact state/commands and
  the next executable action. Continue the same thread when possible. If the
  user directs a new T3 Code thread on context exhaustion or a forced stop,
  transfer the checkpoint, revision and complete authorized patch if needed,
  and start the successor on that next action. Verify the successor can see
  its dependencies before settling the current lane.
- Stay inline unless parallel work is authorized. For delegated work, assign
  disjoint ownership and name the base, allowed files, checks and handback
  condition. Resolve overlaps before editing and verify the combined slice.
- Preserve the existing dirty workspace. No stashing someone else's work,
  destructive cleanup or commits, pushes, PRs, merges, and deployments
  without applicable authorization. When publishing is authorized, squash
  merge with the PR title as the commit subject. Follow the TDvorak
  attribution and PR workflow.

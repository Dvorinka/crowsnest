# Roadmap execution guide

> **Status note (2026-12-24):** PR #2 squash-merged to `main` (`e9d3ceb`) and
> shipped in `v1.3.0`, followed by live-test fixes (`c5ff842`, tagged
> `v1.3.1`). Slices A1 through A4 (including read-only Proxmox VE LXC
> discovery/metrics, Beszel v0.21.2 adoption, and core v1.4 Sentry ingest,
> source maps, and error rules) are implemented on `main`. Use this document
> for the slice recipe, repository traps, and remaining external owner gates,
> and see [HANDOFF.md](../HANDOFF.md) for current release state.

[ROADMAP.md](../ROADMAP.md) lists what must be true. This guide says what to
build next and how to prove it. [HANDOFF.md](../HANDOFF.md) says where the
last agent stopped. v1.4 and later slices are in [phases.md](phases.md).

## Pick the next slice

1. Read [AGENTS.md](../AGENTS.md) and the handoff. Run
   `git status --short --branch` and `git log --oneline origin/main..HEAD`.
   Uncommitted files are invisible in a fresh clone.
2. Take the slice named in the handoff. If it is done, take the next one in
   this order: A1a to A1d, A2a to A2h, A3a to A3e, A4a to A4e, then
   [phases.md](phases.md) from the top.
3. If a slice waits on the owner, write that in the handoff and take the next
   slice that does not depend on it. Never stop the whole queue for one gate.

Every open roadmap box ends with its slice ID. To see what a slice covers:

```sh
grep -n '(A2d)$' ROADMAP.md
```

## Slice recipe

Do these in order for every slice.

1. **Read** the linked spec, the code entry point and its tests.
2. **Fail first.** Write the smallest test that shows the missing behavior.
   Run it and see it fail for the right reason.
3. **Contract.** For HTTP, edit [OpenAPI](../api/openapi.yaml), then run
   `just web-generate`.
4. **Data.** Run `just migration <name>`. Never edit a landed migration. Add
   `project_id NOT NULL`, a foreign key and a leading `project_id` index.
5. **Server.** Store method, handler, route. The route needs a scope check
   and `h.requireModule(...)`. Take the project from `projectOf(c)`.
6. **Dashboard.** Build loading, empty, error, disabled and filled states.
   Update the [mock](../web/mock/).
7. **Prove it.** Run the focused test, then `just check` and
   `just web-check`. Use the [evidence table](development.md#required-evidence).
8. **Record.** Update the docs in
   [this table](development.md#keep-the-docs-aligned) and replace the state in
   the handoff. Check a roadmap box only when the behavior is accepted on
   `main`.

A slice is done when a real client, a stored row or a rendered page proves it.
A route, a helper or a passing unit test alone is not enough.

### Traps already hit in this repository

| Trap | Rule |
|---|---|
| Handlers used `store.DefaultProjectID`, so every project saw the same data. | In `internal/api`, use the resolved project. Search your diff for `DefaultProjectID`. |
| `_ = st.TouchHost(...)` hid a database error on every heartbeat. | Never discard a store error. Log it or return it, and assert the stored row in a test. |
| An endpoint returned `created: [...]` without creating anything. | Return only what was written. Test the row, not the response. |
| The heatmap repeated one sample six times. | Show gaps as gaps. Never invent history. A missing value is not zero. |
| The install command used flags the program rejects. | Run every command the UI or docs show, exactly as shown. |
| Helpers for service discovery had tests but no caller. | Trace from the running process to the helper before calling it done. |
| Tests lasted two seconds and missed a 45-second disconnect. | Test long-lived connections past their deadline. |
| The branch and handoff said "complete" on fixtures only. | Say what was run, on what revision, and what was not. |

## Immediate work

### A1. Make Hosts safe to integrate

PR #2 must not merge as complete until A1 passes. Every defect below was
confirmed on `ed117f1` on 2026-12-23, by a throwaway test (T) or by reading
the only code path (R).

| # | Defect | Where | Slice |
|---|---|---|---|
| 1 | Host list, create, edit, delete, rotate, containers, heatmap and both agent sockets use the default project. No module gate. (R) | [hosts.go](../internal/api/hosts.go), [router.go](../internal/api/router.go) | A1a |
| 2 | The per-host token returned by the API gets `401` on the agent socket. Only the shared server token works, and the host is chosen by the name the agent sends. (T) | `connectAgent` | A1b |
| 3 | Every heartbeat fails. It writes `NULL` into `latest_metrics`, which is `NOT NULL`, and the error is discarded. A checks-only agent stays `pending` forever. (T) | `TouchHost` in [store](../internal/store/hosts.go) | A1c |
| 4 | The agent drops a healthy connection every 45 seconds. It waits for server traffic, and the server sends nothing after `welcome`. (T) | [client.go](../internal/agent/client.go), `connectAgent` | A1c |
| 5 | Nothing ever marks a host down. A silent host stays `up`. (R) | no writer sets `down` | A1c |
| 6 | OS, kernel, cores, memory, uptime and agent version are sent but never stored. (T) | `TouchHost` | A1c |
| 7 | StatsD and scraped samples arrive as `remote_write` frames that the server ignores. (R) | `connectAgent` switch | A4a |
| 8 | No samples are taken while disconnected, so there is nothing to replay. If a replayed frame fails, the rest of the buffer is lost. Backoff never resets after a good session. (R) | `Run`, `session` in [client.go](../internal/agent/client.go) | A4a |
| 9 | The install command passes `--token` and `--name`, which `crowsnest agent` rejects, and it has no server address. The Docker command names an image nobody publishes. The page copies a third, hard-coded command. (T, R) | `installCommand`, `dockerCommand`, [hosts.tsx](../web/src/pages/hosts.tsx) | A1d |
| 10 | Default alerts report four rules and create none. The heatmap repeats the latest value. (R) | `installDefaultHostAlerts`, `getHostsHeatmap` | A1d, then A4a and A4b |
| 11 | The page reads `cpuiowaitPct`, the API sends `cpuIOWaitPct`, so IO wait is always 0. Missing values show as 0%. A failed request shows "All healthy". Last-seen is labelled as uptime. (R) | [hosts.tsx](../web/src/pages/hosts.tsx) | A1d |
| 12 | The Beszel route sits behind user login, so the agent token gets `401`. It also ignores every sample after the first. (T, R) | [router.go](../internal/api/router.go), `connectBeszelAgent` | A1d, then A4c |

**A1a Scope and module gate.** Replace `ForProject(store.DefaultProjectID)` in
every management handler with the resolved project. Put
`h.requireModule("hosts")` on every `/hosts` route. Return `404` for a host in
another project, including on delete. Validate that `hostId` in the container
filter belongs to the project.
*Done when:* a test in the style of
[tenancy_isolation_test.go](../internal/api/tenancy_isolation_test.go) covers
all nine `/hosts` routes with two workspaces and two projects, module on, off and
missing, viewer and admin, and shows foreign rows unchanged.

**A1b Per-host identity.** Authenticate the socket with `FindHostByToken`.
Take project, workspace and host from that row. Ignore the name in `hello` for
identity. Check the `hosts` module at connect and on each write. Rotation and
delete must close open sessions; re-check the token hash on each write so this
also holds across server processes. Remove the shared `CROWSNEST_AGENT_TOKEN`
on the server side; keep the variable for the agent.
*Done when:* a rotated token gets `401`, an already open session cannot write
after rotation, a token for project B cannot touch project A, and turning the
module off stops writes. `probe` and its shared token still pass their tests.

**A1c Liveness.** Split heartbeat from metrics so a heartbeat only updates
`last_seen_at` and status. Store the host facts from each sample. Reply to
each heartbeat, as [probes.go](../internal/api/probes.go) already does. Add a
worker sweep that marks a host `down` after three missed intervals and never
less than 60 seconds.
*Done when:* an idle session with a short test deadline stays connected past
that deadline, a checks-only agent becomes `up`, facts appear in the API, and
a stopped agent turns `down` and recovers.

**A1d Honest surface.** Make the API return one command that works, built from
`CROWSNEST_PUBLIC_URL`:
`CROWSNEST_SERVER=... CROWSNEST_AGENT_TOKEN=... crowsnest agent`. Drop the
Docker command until A4d publishes an image. Wire Add host to `POST /hosts`
and show the token once. Until A4 lands, the heatmap returns only real
points, default alerts return `501 not_implemented` and the button is
disabled, and the Beszel route is unregistered. Fix defect 11.
*Done when:* the exact copied command enrolls a host against the embedded
build, and the page shows distinct loading, error, empty, disabled and missing
value states.

Verify A1: the new tests, plus `go test ./internal/store -run TestHost
-count=1`, `just check`, `just web-check`, and a populated upgrade across
`20261224010000`.

### A2. Close Core and v1.1 against real data

**A2a Branch carry-over.** Review migration `20261223010000`, probe dispatch,
Kuma routing markers, event retention, Web Push, Herald and the Cloudflare
CLI, comparing each with `main`. Run opt-in, send, unsubscribe and expiry for
Web Push in a real browser. Test `cf` against a local fake API: dry behavior,
pagination, partial failure, no deletion of records it did not create.
*Done when:* two workspaces cannot see or claim each other's probe work, and a
Kuma import leaves an untouched project unchanged. Real Herald delivery and a
real Cloudflare zone need the owner.

**A2b Tenancy and module policy.** Finish the
[remaining inventory](platform/tenancy.md#remaining-inventory). Find every
fallback with `rg DefaultProjectID internal cmd`; each hit outside `store`
must be a documented legacy path or be removed. Give `import`, `apply` and
`mark` one consistent `--project` flag. Decide and test module defaults for a
fresh install and a new project. Document `403 module_disabled` in OpenAPI for
every gated operation; it is missing from the file today.
*Done when:* each gated route, job kind, public path and receiver has an
on, off and missing-row test.

**A2c Home.** Finish worst-first ordering, the services table, "runs out
next", and the edge lane in [overview.tsx](../web/src/pages/overview.tsx).
*Done when:* one failing project shows an error for that project only and the
page never calls a failed read healthy.

**A2d Shell and context.** Range and environment already live in the URL
through [state.tsx](../web/src/components/pennant/state.tsx). Add the selected
entity, make every ranged page read them, partition query keys by project, and
cancel or ignore responses from the previous project. Finish sidebar counts,
on-watch card and mobile menu. Move a page to `web/src/modules/<area>/` only
when a slice already changes it.
*Done when:* switching project during a delayed response never shows the old
project's data, and a copied URL restores the view.

**A2e Chart kit.** [charts/](../web/src/components/charts/) holds bar and
histogram; line, area, layer and heat charts still live in
[pennant/](../web/src/components/pennant/). Bring them behind one export.
Give each a crosshair, tooltip, table view, deploy markers and alert cursor.
Move the response-time chart and uptime strips onto it.
*Done when:* every chart has a keyboard path and table, and the palette passes
in both themes.

**A2f Entities and changes.** Add negative project tests for every generated
link. Show every known signal on
[entity detail](../web/src/pages/entity-detail.tsx). `apply` and confirmed DNS
changes already write change events but discard errors; handle those and prove
the marker reaches a chart. `apply` always marks the default project; use the
flag from A2b.

**A2g Events, ingest and roles.** Verify the events screen, PostHog and native
paths, retention, personal-value hiding and the Sources page on the embedded
build. Then fix the role split. Today `crowsnest ingest` opens its own TSDB, so
metrics sent there are invisible to `serve`. `crowsnest worker` has no metrics
store unless remote mode is set, so `serve --no-worker` plus `worker` silently
runs no scrapes and no metric alerts.
**Default:** the process that owns the TSDB runs the metrics loops, even with
`--no-worker`. `crowsnest ingest` refuses metrics with `503` and logs why,
unless remote metrics are configured.
*Done when:* each role combination has a startup test and no combination drops
a signal silently.

**A2h Accessibility and exits.** Run the
[manual matrix](accessibility.md#manual-closeout) and the v1.1 exits: spool
crash test, idle memory below 200 MB, Core with no optional adapter.
Screen-reader sign-off needs a person.

Commands for A2: `go test ./internal/testdb -run 'Test.*MigrationRoundTrip'
-count=1`, `go test ./internal/spool -run TestSpoolCrashRecoverySIGKILL
-count=1`, `just sdk-contract`.

### A3. Finish v1.2 metrics

**A3a Correct queries and alerts.** `step=0.0000000001` parses to a zero
duration, and [soundings.go](../internal/api/soundings.go) then divides by it.
Reject any step below one millisecond. In
[the evaluator](../internal/work/soundings.go), a firing rule sends nothing
when it resolves, ignores routing rules, ignores maintenance, and discards
notification errors. Track each result series separately; today only the
first is looked at.
*Done when:* firing, resolved, two series, maintenance, a routing rule and a
queue failure are each tested.

**A3b Service discovery.** `ResolveFileSD`, `ResolveDNSSD` and
`ResolveDockerSD` in [scraper.go](../internal/metrics/scraper.go) have no
runtime caller. Add discovery configs per project and refresh them in the
scrape loop with relabeling. Also scrape in parallel with a limit; one slow
target now delays all others and the alert loop.
**Default:** file and Docker discovery read the server's own machine, so they
work only when the operator enables them by environment variable and allow-lists
the paths. DNS discovery goes through safenet.
*Done when:* targets appear and disappear live, and a project cannot read a
path that is not allowed.

**A3c Import.** Importing Alertmanager routes creates rules that match every
`down` event, so unrelated uptime alerts start going to imported channels.
Create errors are discarded and the response still counts them as imported.
Keep receiver matching on the imported metric rules only, report real counts
and failures, and make a repeat a no-op. Fix both the API and the
[CLI](../cmd/crowsnest/import.go).
*Done when:* importing a sample config changes no existing uptime routing.

**A3d Durability and backup.** Remote write and OTLP metrics go straight to
the TSDB, not the spool. **Default:** keep that. Prove an acknowledged sample
survives `kill -9` through the TSDB log, and that store failure returns a
retryable status. Test TSDB snapshot, restore, and `promtool` backfill with the
project label on an installed candidate.

**A3e Explorer and exits.** Add label autocomplete and check graph, table and
compare-to-last-week on the embedded build. Verify internal series for checks,
jobs, ingest and spool. Run a real Grafana against the node_exporter full
dashboard, deliver one alert to a local test receiver, and publish four-core
capacity. The four-core machine needs the owner.

### A4. Finish v1.3 Hosts

**A4a Series and recovery.** Write host and container samples to the TSDB with
`node_*` names where a standard exists and `crowsnest_container_*` otherwise.
Accept `remote_write` frames through the same project-scoped write path and
limits as remote write. Keep sampling while disconnected, replay with original
timestamps, keep unsent frames when a send fails, and reset backoff after a
stable session. Expire containers that stop reporting. Nothing sets the
agent's scrape targets today; add the variable. Cover GPU, SMART and battery
with fixtures and absent hardware.
*Done when:* a five-minute outage leaves no gap within buffer limits, the
heatmap shows real buckets, and missing hardware reads as missing.

**A4b Usable Hosts and checks.** Build host detail, container table, Home lane
and the four default rules (CPU, memory, disk full by `predict_linear`, host
silent). Rules must be idempotent and must really fire. Let the agent run
regional checks through the existing [probe API](../internal/api/probes.go)
assignment and quorum code. Only then make `probe` an alias of
`agent --checks-only`.
*Done when:* existing probe tests pass unchanged through the alias, and each
rule delivers to a local receiver.

**A4c Beszel adoption.** Read a pinned Beszel release first and record its
connect path, headers and request flow; the current adapter invents its own
path and expects the agent to push. Implement that handshake outside user
login, then import systems, thresholds, users and `network_monitors`.
*Done when:* an unmodified pinned agent container reports for ten minutes, and
a repeated import changes nothing.

**A4d Distribution and scale.** Review the unfinished installer files listed in
the handoff. Build agent artifacts for Linux amd64, arm64 and armv7, Windows,
macOS and FreeBSD, plus an image, and put them in the checksums. Test install,
upgrade, stop and rollback in a disposable Linux VM. Run 50 simulated hosts and
publish server cost, agent memory and CPU.
*Done when:* the Linux path is proven here. Native Windows, macOS and FreeBSD
runs need the owner; a successful cross-build is not runtime evidence.

**A4e Proxmox.** Follow [the staged plan](platform/proxmox.md): read-only
discovery first, actions second. Build against a fake API server. Verification
on a real cluster needs the owner.

## Later phases

Continue in [phases.md](phases.md).

The planned configuration parity workstream (v3.1) lives in
[phases.md](phases.md#v31-configuration-parity-and-env-synchronization-planned)
and [ROADMAP.md](../ROADMAP.md#v31---configuration-parity-and-environment-synchronization);
its behavioral contract is [settings-contract.md](settings-contract.md).

## External gates and start conditions

Code can be finished without these, but the matching boxes stay open until the
owner supplies them. Build and test against a local fixture first, record the
gate in the handoff, and move on.

| Gate | What the owner must supply | Blocks |
|---|---|---|
| Publishing | Permission to push, merge, tag, publish images or deploy | Checking boxes on `main`, every release |
| Herald | Confirmed API contract, credentials, a safe recipient | A2a |
| Cloudflare | A disposable zone and a scoped token | A2a |
| Accessibility | A person with a real screen reader and browser | A2h, v3.0-3 |
| Capacity | A dedicated four-core machine | A3e, v1.4-6, v2.0-10, v2.4-5 |
| Native agents | Windows, macOS, FreeBSD and ARM machines, GPU and SMART hardware | A4a, A4d |
| Beszel fleet | A test hub with a backed-up database | A4c |
| Proxmox | A test cluster with separate read and action tokens | A4e |
| Real cutovers | A Sentry app, two team dashboards, a support mailbox, a trace install, a PostHog site | v1.4-6, v1.5-5, v1.6-4, v2.0-10, v2.2-7 |
| Security review | An independent reviewer | v3.0-4 |
| Trial | One team for 30 days | v3.0-5 |

Take credentials only through the operator's secret storage. Never put them in
source, docs, fixtures or logs. Use sanitised data and record versions, row
counts, duration, load, loss and rollback for every measurement. Follow the
[release policy](api-versioning.md#release-and-upgrade-policy) when publishing
is authorized.

## Handoff after each slice

Update the single checkpoint, replacing stale state rather than appending a
second queue. Include slice ID, exact base/head and dirty files, changed
paths, migration version and target, measured commands/evidence, unrun gates,
blocker and next action. Explicitly transfer the uncommitted patch and all
needed untracked files if the next agent will use a different checkout.

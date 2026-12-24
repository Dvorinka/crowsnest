# crowsnest handoff

Updated: 2026-12-25. This is the single current checkpoint. The
[roadmap](ROADMAP.md) owns scope and exit criteria; the
[execution guide](docs/completion-plan.md) owns slices A1 to A4 and
[phases.md](docs/phases.md) owns v1.4 to v3.0. This checkpoint records local
branch progress on `feat/roadmap-v1.5-onward`, branched from `origin/main`
`c5ff842` (tag v1.3.1). It does not authorize a merge, release, deployment or
changes to shared infrastructure.

## Current stage

| State | Evidence |
|---|---|
| Branch | `feat/roadmap-v1.5-onward`, clean working tree after commit `63b077b`. Local commits `5e1a7cb` (v1.4 SDK/error rules), `eefad25` (monitor_config), `dc7e624` (attachments), `9b41943` (A4e Proxmox actions/check), `3a98b32` (v1.5 Dashboards), `63b077b` (v1.6 Inbox Lite + internal/query parser). |
| Schema | 40 SQL migrations through `20261224231939_inbox.sql` (`20261224223934_error_attachments.sql`, `20261224225645_dashboards.sql`, `20261224230225_dashboard_shares.sql`, `20261224231939_inbox.sql` added this branch). Append-only; fresh and populated migration round trip passed. |
| Integrated `main` | `c5ff842` (tag v1.3.1 base). Nothing from this branch has been pushed, merged or published. |
| Worktree verification | Go focused packages passed on disposable Postgres 16 (`cn-test-pg`, `DATABASE_URL` from `/tmp/cn-test-db-url`, `TMPDIR=/var/tmp`). Web checks passed: `corepack pnpm@12.26.0 typecheck`, `test:browser-status` 75/75, `design` 86 files clean, `build`. Full `just check` completed log at `/home/tdvorak/.cache/crowsnest-checks/roadmap-v15-inbox-just-check.log` (see Verification below). |
| Latest spec input | v1.4 polish, v1.5 phases (all five slices), v1.6 Inbox Lite spec, v2.0-5 search parser spec; `docs/platform/proxmox.md`, `docs/config-as-code.md`, `docs/platform/inbox.md`. |

## Completed on this branch

### v1.4 remaining polish (`5e1a7cb`, `eefad25`, `dc7e624`)

- Issues UI now has the error-rule editor (list/create/edit/pause/delete) on
  the existing `/error-rules` API, platform SDK snippets for browser, Node,
  Python and Go with helper/unit tests (`5e1a7cb`).
- Sentry `monitor_config` schedule-to-interval adoption: interval and
  five-field crontab schedules with timezone, parsed in
  `internal/errors/checkin.go`, adopted on new and existing push monitors and
  preserved when a later check-in omits the config (`eefad25`). Tests cover
  interval units, crontab, invalid schedules and store adoption.
- Attachment blob storage: `error_attachments` table, SHA-256 content-addressed
  fsynced blobs under `<dataDir>/attachments/<project>/<aa>/<sha>`, 10 MiB cap
  with `413`, drainer linking late events to existing attachments, scoped
  `GET /issues/{id}/attachments` and `GET /attachments/{id}` download
  (`nosniff`, `attachment` disposition), and the Issues drawer list
  (`dc7e624`). Tests cover blob dedupe/permissions/path confinement, oversized
  refusal, replay idempotency, cross-project isolation and download headers.
- Remaining v1.4 items: real-browser visual QA for the Issues additions;
  `sentry-cli`/four-SDK contract and load numbers were already recorded in the
  previous handoff and not re-run here.

### A4e Proxmox VE second release (`9b41943`)

- `internal/proxmox`: `LXCStatusAction` (start/shutdown/reboot only, fixed
  endpoints, no parameters), `TaskStatus` (task node + UPID status), strict
  UPID/node/VMID validation and typed safe errors; fake-TLS tests.
- `internal/store`: policy `ProxmoxGuestAvailableActions` from connection
  config/state, separate action-token env ref requirement, action guest
  allowlist and action allowlist; `SubmitProxmoxAction` records denials in
  `proxmox_tasks`, deduplicates request keys, enforces one in-flight task per
  guest; dispatch/finish/list/get/history and check-outcome store methods.
- `internal/work`: `DispatchProxmoxTask` re-resolves the guest node/state with
  the monitoring credential, dispatches with the action credential, marks
  ambiguous outcomes `unknown`; `PollProxmoxTasks` polls UPID status at the
  task node until terminal, fails auth/missing tasks, expires abandoned pending
  dispatches after a minute, and resolves the connection for immediate
  reconcile on the next tick.
- API (`api/openapi.yaml` + generated client): `POST
  /proxmox/connections/{id}/check`, `POST /proxmox/guests/{id}/actions`,
  `GET /proxmox/tasks`, `GET /proxmox/tasks/{id}`; guests expose computed
  `availableActions`; enforced roles/CSRF/scopes/module gate and project
  isolation.
- UI: Proxmox connection create/edit with action credential/allowlist/guest
  scope and Check action + result; Host detail Proxmox card with Start/Shut
  down/Reboot confirmation, active-task status, task history and outcome.
- Tests: `internal/proxmox` (full package), `internal/store -run Proxmox`,
  `internal/work -run Proxmox`, `internal/api -run Proxmox` all passed.
- Real-cluster verification on a disposable/separate cluster, owner approval
  for actions on live CT 913/nab9, and native hardware checks remain owner
  gates. Do not touch live CT 913 or nab9 without explicit confirmation.

### v1.5 Dashboards (`3a98b32`)

- Migration `dashboards`/`panels` (12-column grid, versioned options JSON,
  variables JSON, `updated_at` conflict precondition returning `409`).
- Store/API CRUD with scoped queries, optimistic concurrency on dashboard and
  panel updates, panel PromQL validation at save (variables replaced with safe
  syntactically valid placeholders before parsing), OpenAPI contract and
  generated client.
- Config as code: `dashboards:` YAML parsed/validated through `internal/configfile`,
  dry run writes nothing, repeat apply is unchanged, updates reconcile in
  place and replace panels exactly. `crowsnest apply --builtins` applies the
  five embedded YAML boards (Hosts, Containers, node_exporter, Go runtime,
  Postgres exporter) through the same path; API `GET /dashboard-builtins` and
  `POST /dashboard-builtins/{id}` apply one embedded board.
- Grafana importer `internal/importer/grafana`: bare/wrapper/array/folder export
  JSON, rows -> sections, 24-to-12 column grid clamp, supported panel mapping
  (line/area/bars/stat/gauge/table/heatmap/text), thresholds/unit mapping,
  unsupported/invalid panels become note panels retaining original JSON, and
  warnings. `POST /dashboards/import/grafana` accepts JSON or a dashboard URL
  with read token through safenet (redirects refused), dry-run exact counts,
  re-import updates the same dashboard id in place.
- Shares: `dashboard_shares` table stores only SHA-256 token hashes, fixed
  variables; create/list/revoke API; public read-only endpoints
  `/api/v1/share/dashboards/{token}` and `.../data` execute only stored board
  queries in the share's project with fixed merged variables and bounded range
  (`1h/6h/24h/7d/30d`); revocation/deleted board/module disabled refuse at
  next refresh.
- UI `/dashboards` replaces sample data: board tabs, URL-addressable board,
  range, variable values, edit/view modes; 12-column grid with pointer
  drag/resize and keyboard move (arrows) / resize (Shift+arrows); panel
  create/edit/delete; all panel types (line, area, bars, stat, gauge, table,
  heatmap, text, note, section) with loading/empty/error/filled and table
  toggle; per-panel errors isolated; deploy/config/change and open incident
  annotation markers; built-ins, Grafana import, share modal with one-time TV
  link; public `/tv/:token` auto-refreshing TV page.
- Tests: `internal/store`/`internal/api` dashboard CRUD, validation, conflict,
  isolation, module gate, CSRF/read-only key; `internal/configfile` builtins
  and apply idempotency; `internal/importer/grafana`; `internal/dashboard`
  substitution/escaping; `web/tests/dashboard-helpers.test.mjs`; web
  typecheck/design/build passed.

### v1.6 Inbox Lite and v2.0-5 query parser (`63b077b`)

- Migration `customers`, `conversations`, `messages`, `routing_rules`,
  `reply_targets`, `inbox_addresses`, `inbox_outbox` with project/workspace
  scoping and dedupe/in-flight indexes.
- `internal/store/inbox.go`: customer merge by external id then email without
  merging distinct external ids sharing an email; report normalisation,
  markdown/HTML sanitisation, session/media validation; conversation create/
  reopen and snippet/sentry 24h window, email threading by `In-Reply-To`/
  `References`, message dedupe by channel message id; Lite context JSON;
  issue fingerprint/explicit link and incident URL/open-incident link;
  first-match routing (channel/keyword/subject/url/service/tier/linked
  issue/business hours) with assign member/team round-robin/on-call fallback to
  workspace owner/set priority/add label; reply/resolve targets with business
  hours and DST-aware `AddBusinessMinutes`; missed-target calculation; reply
  outbox with per-message idempotency and SMTP delivery marking; prepared
  close-the-loop reply for resolved releases/incidents; per-project inbound
  email address + hashed webhook token.
- Intake/API: `POST /api/v1/projects/{id}/conversations`,
  `/projects/{id}/reports`, authenticated conversation/message/links/context,
  rules CRUD, reply-targets CRUD, misses, customer view, inbox address.
  Public `POST /api/v1/ingest/reports` (ingest key `reports` protocol or API
  key), `POST /api/v1/ingest/email/{provider}` (recipient address + token,
  dedupe/threading, no tenant context), `GET /api/v1/snippet.js` and root
  `/snippet.js` first-party report snippet; Sentry `feedback` envelope items
  now accepted and drained into Inbox conversations; ingest keys accept
  `reports` protocol (OpenAPI updated).
- UI `/inbox` replaces sample data: three panes (queue, thread, context) with
  mobile pane switcher; filters (All/Mine/Unassigned/Waiting), search,
  j/k navigation, missed-target SLA labels, thread with customer/member/system
  messages, canned replies, prepared reply, composer with idempotency key,
  status/priority/assign/links controls, context with customer facts, URL/
  session/release/device, console errors, failed requests, safe image data-URL
  screenshot, linked issue/incident and prepared reply; Rules & Targets modal
  and Channels modal (create reports ingest key, snippet copy, email address
  + one-time webhook URL); module marked live in `web/src/lib/modules.ts`.
- Tests: `internal/store TestAddBusinessMinutesAcrossWeekendAndDST`,
  `TestSanitizeInboxBodyAndEmailAddress`; `internal/errors
  TestDrainerTurnsSentryFeedbackIntoInboxConversation`; `internal/api
  TestInboxReportRoutingEmailReplyAndContext` (routing first match, round
  robin, customer merge, project isolation, email webhook dedupe/threading,
  SMTP reply once with idempotent retry, prepared reply/context, misses,
  snippet key/oversize/403, snippet JS).
- Delegated package `internal/query` (v2.0-5): `Compile(input, Options)` with
  documented grammar (OR/AND/NOT/adjacent AND, typed fields, quoted escapes,
  comparisons, duration/bool semantics), trusted schema validation, mandatory
  project/time bound predicates, clamped limit/timeout, parameterised SQL
  only, table-driven tests and seeded `FuzzCompile`. Parent reviewed source
  and ran `go test ./internal/query`; subagent ran 5s fuzz (>100k execs).
  Not yet wired into a telemetry reader or CI fuzz job.

## Verification

- Full web gate (manual pinned sequence, Corepack pnpm 12.26.0):
  `cd web && corepack pnpm@12.26.0 typecheck` passed;
  `corepack pnpm@12.26.0 test:browser-status` passed 75/75;
  `corepack pnpm@12.26.0 design` passed 86 files clean (3 documented
  opt-outs); `corepack pnpm@12.26.0 build` passed.
- Go focused evidence on disposable Postgres 16:
  - `go test ./internal/proxmox ./internal/dashboard ./internal/importer/grafana ./internal/query -count=1`
    passed (including fake-TLS action/task tests).
  - `go test ./internal/store -run 'Proxmox|AddBusinessMinutes|SanitizeInbox|ReleaseArtifacts' -count=1`
    passed.
  - `go test ./internal/work -run Proxmox -count=1` passed (dispatch/poll/
    reconcile, state-change/unknown/auth/task failure/stale pending, Tick).
  - `go test ./internal/api -run 'Proxmox|Dashboards|DashboardShare|Inbox|TestRoutesAreInTheSpec' -count=1`
    passed (includes TestRoutesAreInTheSpec after each contract change).
  - `go test ./internal/errors -run 'TestParseCheckIn|TestMonitorConfig|TestDrainerAdoptsCheckInInterval|TestDrainerStoresSentryAttachment|TestSaveAttachment|TestDrainerTurnsSentryFeedback' -count=1`
    passed; `go test ./internal/store -run TestProxmoxActionPolicyAndTaskAudit` passed.
  - `go test ./internal/configfile -count=1` passed with DB env (including
    built-in dashboard parse/validate and example apply); `internal/testdb
    TestMigrationRoundTrip` passed after adding dashboard/inbox migrations.
- Full gate: `DATABASE_URL=$(cat /tmp/cn-test-db-url) TMPDIR=/var/tmp just check`
  passed (`CHECK:0`) on `63b077b`; log
  `/home/tdvorak/.cache/crowsnest-checks/roadmap-v15-inbox-just-check.log`
  includes gofmt/vet/build and `-race` tests for every package (errors,
  store, testdb, api, work, proxmox, query, importer/grafana, configfile,
  webui etc.). The disposable `cn-test-pg` container was removed after the run.
- Not run / residual risk: headless Chromium visual/accessibility checks at
  1440x900 and 390x844 dark/light for the new Dashboards and Inbox screens
  (plus Issues additions and Proxmox panels) are still pending. Real browser
  snippet execution on a third-party page, real IMAP/email provider webhook,
  real Grafana export/HTTP instance, real Prometheus/ClickHouse, and
  owner-gated checks below were not exercised. `just sentry-contract` was not
  re-run this branch (error ingest untouched except feedback item acceptance).

## Open work / next executable actions

1. **v1.6 remaining (small):**
   - Add Inbox routing rules and reply targets to `internal/configfile`
     (`inboxRoutingRules:` / `inboxReplyTargets:`) with dry-run/idempotent
     apply and tests; update `docs/config-as-code.md`.
   - Move intake/pipeline steps to Postgres job kinds (`inbox.identify`,
     `context`, `link`, `route`, `notify`, `watch`) or add a safe retryable
     worker job wrapper (current intake processes synchronously in the
     transaction); wire outbox delivery retry in worker if desired.
   - Optional IMAP poll (off by default until configured) and project setting
     for automatic prepared-reply sending (off default); add Home misses lane
     and optional alert on missed targets.
2. **Browser evidence for all UI slices this branch:** rebuild embedded
   (`just web-build`), run disposable server with seeded dashboards/inbox/issue/
   proxmox data, capture 1440x900 and 390x844 light/dark screenshots, verify
   zero overflow/console errors, keyboard drag/resize and TV share revocation.
   Check `just web-check` with pinned pnpm and `just sentry-contract`.
3. **v2.0 Telemetry plane (next phase, order v2.0-1 .. v2.0-10):**
   - optional `CROWSNEST_CLICKHOUSE_URL` + `internal/telemetry` ClickHouse
     migrator/writers/readers using delegated `internal/query`; Core must boot
     and pass with no ClickHouse; `-tags=chtest` harness + CI job; Compose
     `full` profile/Helm docs.
   - durable batched native writers draining spool offsets only after insert,
     dedupe tokens, OTLP/HTTP traces+logs protobuf/JSON/gzip, Sentry transaction
     -> span conversion, GenAI `gen_ai.*` custom events, span/dependency
     metrics + `crowsnest_span_*` series, service/dependency entities with
     caps, identity-rich Traces UI, Logs/Loki/syslog/agent tail, query rules +
     read-only SQL console, service map endpoint per `docs/phases.md` v2.0-9.
   - Add `FuzzCompile` CI fuzz step for `internal/query` (already passing
     locally; seed in `internal/query/fuzz_test.go`).
4. **v2.1 Sightline / alerting / on-call**, then **v2.2 Analytics & Replays**,
   **v2.4 Scale & Governance**, **v2.3 optional flags**, **v3.0 contract
   freeze/upgrade/localization**.

## Open gates and resume triggers

- Owner/publishing: branch is local only; no push, PR, merge, tag, release or
  deployment authorized beyond local commits on `feat/roadmap-v1.5-onward`.
- Live instance CT 913 / real Proxmox nab9: do not touch without explicit
  owner confirmation. Real Proxmox check/action verification on a separate
  test cluster with separate monitor/action tokens remains open.
- External/unrun gates: real Sentry/OTel/Grafana/email/IMAP/ClickHouse/
  VictoriaMetrics/Mimir test environments, real browser Web Push/Herald
  delivery, manual assistive-technology matrix, four-core capacity machine,
  30-day trial, independent security review. Keep ROADMAP boxes open until
  evidence exists on integrated `main`.

## Local tooling note

Disposable Postgres for verification: container `cn-test-pg` (`postgres:16-alpine`,
loopback random port written in `/tmp/cn-test-db-url`). Stop/remove with
`docker rm -f cn-test-pg` when finished. Tests use `TMPDIR=/var/tmp` and the
OpenCode/Go env; `/tmp` is a small tmpfs in this environment.

# Slices for v1.4 to v3.0

The work queue after [A1 to A4](completion-plan.md#immediate-work). Every
open box in [ROADMAP.md](../ROADMAP.md) ends with a slice ID such as
`(v1.4-3)`. Find that ID here, build it, prove it, then check the box.

- Work phases in order: v1.4, v1.5, v1.6, v2.0, v2.1, v2.2, v2.4, v2.3,
  v3.0. Work slices in number order inside a phase unless a slice says
  otherwise. Optional v2.3 is built late so it cannot hold up a release.
- **Default** lines settle choices the design leaves open. Follow them. Do
  not stop to ask, and do not redesign. Change one only if a test proves it
  wrong, and record why in the slice's design page.
- Each slice also needs the [slice recipe](completion-plan.md#slice-recipe)
  and its closing checks. The "Done when" lines below are additional.
- New packages and tables named here do not exist yet. Existing ones are
  linked.

## v1.4 Errors

Spec: [Sentry ingest](platform/ingest.md#sentry), [Issues module](platform/modules.md#issues-errors).
Module gate: `issues`. Needs v1.1 spool and v1.2 metrics. No ClickHouse.
Write original code from Sentry's public protocol docs and captured SDK
fixtures; never copy another project's source ([clean-room policy](porting.md)).

### v1.4-1 DSN keys and the receiver

- Add a migration for `error_keys`: owning `project_id`, a numeric
  `dsn_project_id` identity column, public key, enabled, rate limit, last
  used. **Default:** do not create the `projects` table shown in the
  architecture page. Errors belong to the existing `project` row. The DSN
  needs a numeric ID because the browser SDK rejects other forms.
- Add `internal/ingest/sentry` with `POST /api/{id}/envelope/`, `/store/`
  and `/security/`. Mount them in both `New` and `NewIngestOnly` in
  [router.go](../internal/api/router.go). Accept the key from
  `X-Sentry-Auth`, `sentry_key` and the envelope header DSN. Send CORS
  headers, because browsers post cross-origin.
- Apply the shared [limits and errors](platform/ingest.md#limits-and-errors).
  Append to the [spool](../internal/spool/) before answering `200` with the
  event ID. Drop and count unsupported items per source.
- UI: a setup panel with DSN, rotate, and one snippet each for Go, browser,
  Node and Python.
- **Done when:** captured envelopes from all four SDKs are accepted; unknown
  key gives `401`, oversize `413`, full spool `429`; an unsupported item
  still returns `200` and raises the drop counter; a key for project A can
  never write to project B; `kill -9` after the ack loses nothing.

### v1.4-2 Scrub, group and store

- Add `issues` and `error_events` (monthly partitions created ahead by the
  existing retention job, dropped by module retention). Add `internal/errors`
  with a drain worker that scrubs, groups and writes.
- Scrub before the spool write, so secrets never reach disk: keys matching
  password, secret, token, authorization, cookie; card numbers; optional IP
  truncation. Add a per-project event cap with sampling and a counter.
- Group in this order: SDK `fingerprint`, in-app frames, exception type plus
  normalised message, log template. Store `grouping_version` on the issue. A
  new version never re-splits existing issues.
- Put grouping fixtures in `internal/errors/testdata/grouping/` as input
  event plus expected key.
- **Done when:** the fixture suite passes; re-draining the same event ID
  writes one row; a secret in a header, body or breadcrumb is absent from
  the spool file, database and API; the partition round trip passes on
  populated data.

### v1.4-3 Issue list, detail and workflow

- API: list with filters and cursor, detail, events, and one update
  operation for resolve, resolve in next release, ignore until, assign.
  A new event after resolve marks the issue regressed.
- Replace the sample data in [issues.tsx](../web/src/pages/issues.tsx).
  Remove its `SampleNote`, set `live: true` in
  [modules.ts](../web/src/lib/modules.ts), and delete the now unused sample
  rows.
- Add MCP read tools `list_issues` and `get_issue` beside the existing ones
  in [server.go](../internal/mcp/server.go).
- **Done when:** a real browser SDK error appears with stack, breadcrumbs,
  tags and linked host; resolve then re-send flips it to regressed; viewers
  cannot mutate; two-project isolation holds for API and MCP.

### v1.4-4 Releases, release health and source maps

- Add `releases` and hourly session counts. Accept `session` and `sessions`
  items. Compute crash-free sessions and users per release. Emit a change
  event for each new release so charts get a marker.
- Implement the `sentry-cli` upload path: chunk upload, artifact bundle
  assemble, release create. Store bundles under the data directory, keyed by
  debug ID. Symbolicate JavaScript frames in the drain worker.
- **Default:** a missing source map stores the raw frame and marks it
  unmapped. Symbolicate again when the map arrives. Never drop the event.
- **Done when:** a pinned `sentry-cli` uploads a real Vite build and the
  minified error shows original file, line and source context; crash-free
  numbers match a hand-computed fixture.

### v1.4-5 Rules, metrics and check-ins

- Add rule kinds for new issue, regression, frequency and crash-free rate on
  the existing [routing](../internal/work/routing.go). Reuse the v1.2 rule
  state machine after A3a fixes it.
- Write `crowsnest_errors_total` by service, environment and level to the
  [metrics store](../internal/metrics/).
- Map `check_in` items to [push monitors](../internal/api/monitors.go).
- **Done when:** each rule kind sends one notification for one transition; a
  missed cron check-in opens an incident through the existing monitor path.

### v1.4-6 Phase exit

- Extend [the SDK contract harness](../tools/sdkcontract/) with pinned
  sentry-go, `@sentry/browser`, `@sentry/node` and sentry-python. Add an
  errors mode to [the load test](../tools/loadtest/).
- **Done when:** the contract run is a CI job; errors per second and the
  hardware are published in [architecture budgets](platform/architecture.md#budgets).
  Moving a real app needs the owner, see
  [owner gates](completion-plan.md#external-gates-and-start-conditions).

## v1.5 Dashboards

Spec: [Dashboards module](platform/modules.md#dashboards). Needs v1.2
PromQL. Module gate: `metrics`, as in the current navigation.

### v1.5-1 Boards, panels and config

- Add `dashboards` and `panels` with scoped CRUD, and `dashboards:` in
  [configfile](../internal/configfile/). Validate every PromQL query on save.
- **Default:** store layout as a 12-column grid (`x`, `y`, `w`, `h`) and
  panel options as versioned JSON. Last write wins, guarded by an
  `updated_at` precondition that returns `409`.
- **Done when:** applying the same YAML twice changes nothing; a dry run
  writes nothing; project B cannot read or link A's board.

### v1.5-2 Rendering and editing

- Replace the sample in [dashboards.tsx](../web/src/pages/dashboards.tsx).
  Build line, area, bars, stat, gauge, table, heatmap and text from the
  [chart kit](../web/src/components/charts/). Add drag and resize, with
  keyboard move and resize, plus sections and a view mode.
- **Default:** write drag and resize with pointer events. Add no grid or
  chart library.
- **Done when:** every panel type has loading, empty, error and filled
  states and a table view; one failing panel does not blank the board; it
  works at 390 px, by keyboard, in both themes.

### v1.5-3 Variables and annotations

- Add query (`label_values`), custom, interval, constant and entity
  variables. Keep the values in the URL. Escape every value for its PromQL
  position. Draw deploys and incidents on time panels.
- **Done when:** a variable holding quotes, braces or regex characters
  cannot change the query structure; a reload restores the same view.

### v1.5-4 Grafana import and built-in boards

- Add `internal/importer/grafana` for JSON upload, folder export and the
  HTTP API with a read token (through [safenet](../internal/safenet/)).
  Unsupported panels become note panels that keep the original JSON.
- Ship host, containers, node_exporter, Go runtime and Postgres exporter
  boards as embedded YAML through the same apply path.
- **Default:** agent series use `node_*` names (A4a), so the host board and
  the node_exporter board share panels.
- **Done when:** node_exporter full imports with every panel either rendered
  or listed as a note; re-import updates in place; the dry run reports the
  exact counts.

### v1.5-5 Sharing and phase exit

- Add revocable, hashed share tokens for one read-only board and a TV mode.
  The token fixes the project, queries and variables. A viewer cannot send
  arbitrary PromQL.
- **Done when:** a token reads only its own board, and revoking it cuts off
  an open TV within one refresh. The exit also needs two real team boards
  from the owner.

## v1.6 Inbox

Spec: [Inbox](platform/inbox.md). Needs v1.4 issue links and Core incidents.
Module gate: `inbox`. No ClickHouse.

### v1.6-1 Data model and API

- Add customers (per workspace), conversations, messages, routing rules and
  reply targets, plus the operations listed in the spec. Add rules and
  targets to config as code. Sanitise message markdown on the server.
- **Done when:** isolation covers every table; identity merge by external
  ID, then email, is tested, including two customers who share an email.

### v1.6-2 Intake

- Build one normalised report used by every channel, in this order: API,
  browser snippet, Sentry `feedback` items, inbound email webhook, IMAP poll.
- **Default:** serve the snippet as one small first-party file from the
  binary with no dependency. IMAP is off until configured. Deduplicate by
  channel message ID.
- **Done when:** the same email delivered twice creates one message;
  `In-Reply-To` and `References` thread correctly; oversize screenshots are
  refused; a disabled module returns the documented `403`.

### v1.6-3 Pipeline, routing and targets

- Add job kinds to [work handlers](../internal/work/handlers.go): identify,
  attach Lite context, link issues by fingerprint and open incidents by
  service or URL, route, notify, watch targets. Each job must be safe to
  retry.
- **Default:** "assign current on-call" falls back to the workspace owner
  until v2.1-5 ships schedules.
- **Done when:** first-match routing, fair round robin and business hours
  across a daylight-saving change are tested; a missed target shows on Home.

### v1.6-4 Reply, close the loop and UI

- Send replies over the original channel through the existing outbox. Offer a
  prepared reply when a linked issue's fix is deployed or an incident
  resolves. Automatic sending is a project setting, off by default.
- Replace the sample data in [inbox.tsx](../web/src/pages/inbox.tsx).
- **Done when:** a retried send never emails twice; the three panes work by
  keyboard and at 390 px; the phase exit passes with a local SMTP and IMAP
  fixture. A real mailbox needs the owner.

### v1.6-5 Full context (after v2.2)

- One bounded ClickHouse query over the five minutes before the report.
  Without ClickHouse, Lite context stays unchanged.

## v2.0 Traces and logs

Spec: [architecture](platform/architecture.md#clickhouse-telemetry-plane-optional),
[OpenTelemetry](platform/ingest.md#opentelemetry), [Logs](platform/ingest.md#logs).
Core must start, migrate and pass its whole suite with
`CROWSNEST_CLICKHOUSE_URL` unset. Check that in every slice.

### v2.0-1 ClickHouse foundation

- Add `CROWSNEST_CLICKHOUSE_URL`, `internal/telemetry` and ClickHouse
  migrations run by `crowsnest migrate`. Create `otel_traces` and `otel_logs`
  on the Collector exporter column names, with `ProjectId` first in the sort
  key, entity IDs, and TTLs. Add a Compose `full` profile and Helm values.
- **Default:** use the official `clickhouse-go` v2 driver and a single node.
  Clusters are v2.4-3. Use a separate read-only database user for queries.
- Add a `-tags=chtest` harness modelled on [testdb](../internal/testdb/) and
  a CI job for it.
- **Done when:** fresh and repeat migration pass; an unreachable ClickHouse
  leaves Core healthy and shows the telemetry modules as unavailable.

### v2.0-2 Durable writers

- Drain spool streams into batched native inserts. Commit the spool offset
  only after the insert succeeds. Set an insert deduplication token per
  batch, and set `non_replicated_deduplication_window` on the tables. Plain
  `MergeTree` ignores the token without it.
- **Done when:** stopping ClickHouse mid-load, then `kill -9` on crowsnest,
  then restarting both, yields every acknowledged row exactly once; a full
  spool answers `429`.

### v2.0-3 OTLP and Sentry spans

- Add `/otlp/v1/traces` and `/otlp/v1/logs` beside the existing metrics
  receiver, protobuf and JSON with gzip. Return OTLP partial success for
  rejected items. Convert Sentry transactions to spans. Copy `gen_ai.*`
  attributes to [custom events](platform/telemetry.md).
- **Done when:** the pinned OTel Go SDK and Collector `otlphttp` exporter
  pass contract tests; a mixed batch reports the exact rejected count.

### v2.0-4 Services, dependencies and span metrics

- Add the `span_metrics_1m` and `dependency_metrics_1m` views. Measure
  service RED on entry spans (server, consumer or an inferred root), not
  on every child span. Write `crowsnest_span_*` series to the TSDB.
  Upsert service entities and `calls` links through
  [entity](../internal/entity/). Replace the sample in
  [services.tsx](../web/src/pages/services.tsx).
- Preserve the OTLP span kind as written and derive the effective kind
  separately. Only when the kind is unspecified: treat a root or HTTP route
  span as server, a database, HTTP or RPC call as client, messaging receive
  or process as consumer, and other messaging as producer. Written-kind
  provenance is required by the service map.
- Normalise dependency calls from OTel semantic attributes (`db.*`,
  `messaging.*`, `rpc.*`, `server.address`, `url.full` and `gen_ai.*`)
  into type, system or product, and a low-cardinality target, accepting
  stable and legacy attribute names where OTel renamed them. Target
  precedence: database namespace or name, then host, then system; queue
  destination, then system; RPC service, then host, then system; HTTP
  host or peer service; GenAI host, then provider. Classify GenAI spans
  without a more specific RPC or messaging system as `http` dependencies.
  Add `rpc` and `http` entity kinds in a new migration beside `database`
  and `queue`. Cap dependency entities at 500 per project and aggregate
  overflow into
  type-specific `other` nodes; never store full URLs, credentials, paths
  or query strings as entity keys. Resolve the dependency entity before
  the span is spooled and store its entity id with the span, so rollups
  inherit the cap.
- **Done when:** request rate, error rate and p95 match a hand-computed
  fixture in both stores; links never cross projects; an OTLP fixture that
  uses PostgreSQL, Redis, a queue and one external HTTPS API creates the
  expected dependency entities without leaking URL query text; the 501st
  distinct dependency target folds into `other` without unbounded growth.

### v2.0-5 Search syntax

- Add `internal/query`: one parser that compiles to parameterised SQL with
  mandatory project, time range, row limit and timeout.
- **Done when:** a Go fuzz target runs in CI; no user text is ever
  concatenated into SQL; every query carries the project filter.

### v2.0-6 Traces UI and span identity

- Replace [traces.tsx](../web/src/pages/traces.tsx): search, duration
  histogram, waterfall, per-trace service diagram, span detail, links to
  logs and errors by trace ID.
- Add one shared span-identity mapper driven by OTel semantic
  conventions: service framework and language, HTTP method, route and
  host, database system, operation, collection and scrubbed query
  excerpt, messaging operation and destination, RPC service and method,
  GraphQL operation, and GenAI provider and model. Each identity is a
  licence-reviewed product, language or type mark plus operation, target
  and one bounded detail line. Keep one data-driven catalog for database,
  queue, RPC, framework, language, cloud, GenAI and well-known API host
  marks. Match hosts exactly or by a documented suffix. Use original
  crowsnest marks; any third-party mark requires license and trademark
  review. Unknown values fall back to text and generic type icons, with raw
  attributes one click away.
- Show span self time and critical path in the waterfall, collapse repeated
  sibling spans into counted groups, and add a diagram that merges repeated
  sibling calls with count, errors and duration range.
- **Done when:** a trace with 5,000 spans stays usable; missing parents and
  clock skew render without breaking; the waterfall and diagram have
  keyboard-accessible table equivalents; the mark catalog records asset
  licence and trademark status, covers a database, queue, RPC system,
  framework, language, GenAI provider and known API host in fixtures, and
  renders deterministic fallbacks in light and dark themes.

### v2.0-7 Logs, Loki, syslog and agent tail

- Replace [logs.tsx](../web/src/pages/logs.tsx): facets, volume by level,
  detail, live tail over Server-Sent Events. Add Loki push, a syslog listener
  (off by default, source allow list) and agent tails for Docker, files and
  journald.
- **Done when:** pinned Alloy and Promtail push successfully; log rotation
  and agent restart neither lose nor duplicate lines; a slow tail client
  cannot grow server memory.

### v2.0-8 Rules, console and settings

- Add `query` rules for count and absence. Add an owner and admin read-only
  SQL console with timeouts, row limits and an audit row per query. Show
  retention and size per store. Explain hidden modules when ClickHouse is
  absent.
- **Done when:** writes, `SETTINGS` overrides and other databases are
  refused by the database user, not only by string checks.

### v2.0-9 Service map

- Add `GET /api/v1/service-map` to OpenAPI before implementation, project
  scoped like every other read. Return `nodes`, `edges` and `sample`.
  Nodes carry id, type, entity id, name, system, language, request and
  error counts, error rate, throughput, p95, health and sparkline points.
  Edges carry source, target, call and error counts, error rate,
  throughput and mean duration.
- Build the response from telemetry in the selected range, using service,
  database, queue, RPC and HTTP dependency entities for stable inspector
  identity. Use `span_metrics_1m` and `dependency_metrics_1m` as the
  source of truth for whole-range service and external-dependency numbers;
  `crowsnest_span_*` TSDB series are an alert mirror, not a second
  authority. Entity links are correlation input, not proof that traffic
  happened in the selected range. For service-to-service edge call counts
  and durations, read a bounded newest-span window (20,000 spans by
  default, hard maximum 25,000) and join parent and child spans inside the
  project. When both spans carry a written kind, count only client or
  producer to server or consumer pairs; when either kind is absent, count
  cross-service parentage as an inferred edge. A client or producer span
  that names a dependency and has no child in another service creates an
  edge to that dependency. Do not also turn it into a dependency edge when
  it has such a child. Return the sample count, covered window and
  truncation flag.
- Replace the static sample map in [services.tsx](../web/src/pages/services.tsx)
  with the real graph. Nodes show a product, language or type mark, health
  in crowsnest status terms, throughput, error rate, p95 and a sparkline.
  Edge width follows call volume on a log scale; neutral edges stay neutral,
  degraded or failing edges tint. Edge labels show call count and error
  rate without hiding the path. Hover or selection keeps the upstream and
  downstream path lit and dims the rest; click opens the inspector. Use a
  deterministic left-to-right layout by call depth, with fit, zoom, pan
  and reduced-motion support.
- Support one or more focus nodes at one or two hops, health colouring,
  time range and filter state in the URL, a share link, JSON export of the
  visible graph with range and sample metadata, PNG export, and a
  keyboard-accessible table fallback. Node health is healthy at up to 1%
  errors, degraded up to 5%, and failing above, matching the UI's green,
  amber and red status vocabulary; document those defaults in the endpoint
  contract.
- **Done when:** the multi-service fixture crosses edge, API, worker,
  Postgres, Redis, a queue and an external HTTPS API; caller-side duration
  is used when a client span exists; two projects never share nodes or
  edges; 200 nodes and 1,000 sampled edges remain responsive; the UI
  discloses exactly which service-to-service edge numbers are sampled
  while node and dependency totals cover the selected range; JSON export
  matches the visible subgraph.

### v2.0-10 Phase exit

- Run a multi-service OTel demo end to end and publish spans and log lines
  per second with hardware. Replacing a real Maple or Jaeger needs the owner.

## v2.1 Alerting, on-call and Sightline

Spec: [alerting](platform/architecture.md#alerting-and-incidents),
[Sightline](platform/architecture.md#sightline), [on-call](platform/modules.md#on-call).

### v2.1-1 Golden tests first

- Before moving any code, capture today's behavior of
  [monitor.go](../internal/work/monitor.go), [domain.go](../internal/work/domain.go)
  and [routing.go](../internal/work/routing.go) as golden tests: retries,
  quorum, two-observation confirmation, expiry steps, maintenance, quiet
  hours, escalation.
- **Done when:** breaking any one of those rules on purpose fails a test.

### v2.1-2 One rule engine

- Add `internal/alerting`, `alert_rules` and `alerts`. Migrate
  `metric_alert_rules`, the v1.4 error rules and the v2.0 query rules without
  losing state, so an upgrade does not page again. Move uptime and domain
  kinds last. Register `product` as a kind; v2.2-5 implements it.
- **Done when:** the v2.1-1 golden tests pass unchanged.

### v2.1-3 Rule editor and silences

- Add the editor with a 24-hour would-have-fired preview computed by the same
  evaluator, plus silences with an expiry. Maintenance and silences suppress
  delivery, never state.
- **Done when:** the preview matches a replay of the same fixture.

### v2.1-4 Grouping and suppression

- Attach alerts to an open incident when their entities are within two links
  and ten minutes. Hide service alerts under a silent host.
- **Default:** take a per-project advisory lock while grouping, so two
  workers cannot open duplicate incidents.
- **Done when:** a 50-alert storm across two workers opens one incident and
  sends one page.

### v2.1-5 Schedules, escalation and acknowledgement

- Add `internal/oncall`: layers, overrides, policies, a per-person iCal feed.
  Acknowledge from email, push, Telegram and Slack through single-use signed
  links. Repeat until acknowledged. Import PagerDuty and Opsgenie schedules.
  Replace the sample rota in [alerts.tsx](../web/src/pages/alerts.tsx).
- **Default:** an acknowledge link opens a confirmation page and acts on
  `POST`, because mail scanners follow links.
- **Done when:** daylight-saving changes, overlapping overrides and an empty
  layer are tested; an acknowledged step sends nothing more.

### v2.1-6 Sightline

- Add `internal/sightline` exactly as the five steps in the spec. Layers:
  changes, edge, hosts, metrics, errors, plus traces and logs when present.
  Build the summary from English and Czech templates. No model calls.
- **Done when:** golden fixtures cover a clear cause, no cause, missing data,
  two simultaneous onsets and a seven-day baseline with gaps. With too little
  data it says so instead of naming a layer.

### v2.1-7 Incident page, Home and MCP

- Extend [incidents.tsx](../web/src/pages/incidents.tsx) with responders,
  timeline, notes, layers and status page updates. Show summaries and who is
  on watch on Home. Extend `get_incident`, add `get_sightline`, and add safe
  writes `acknowledge` and `resolve` using the receipt pattern in
  [writes.go](../internal/mcp/writes.go).
- **Done when:** the phase exit drill passes locally: a bad deploy marker
  followed by injected database IO wait names the right layer and change.

## v2.2 Analytics and replays

Spec: [Analytics](platform/modules.md#analytics), [Sessions](platform/modules.md#sessions-replays-and-web-vitals),
[PostHog](platform/ingest.md#posthog). Needs v2.0 and v2.1-2. Never read
PostHog `ee/`.

### v2.2-1 Capture and identity

- Add ClickHouse `events`, `persons` and `person_distinct_ids`. Serve the
  PostHog paths at the root as well as `/ingest/posthog`, with lz64. Handle
  identify, alias, `$set`, `$set_once` and groups.
- **Default:** Postgres `app_events` stays the source for `/events`. With
  ClickHouse present, the drain writes both. Do not migrate or drop
  `app_events`. Browser project keys are write-only ingest keys.
- **Done when:** the existing events contract tests pass unchanged; identity
  merges are correct when events arrive out of order.

### v2.2-2 SDK configuration and script

- Serve recording settings from `/decide` and `/flags`, the pinned
  `posthog-js` bundle from `/static/`, and a cookie-less pageview script.
- **Done when:** pinned posthog-js (jsdom), posthog-node and posthog-python
  pass with only the host changed, and no request leaves for a PostHog
  domain.

### v2.2-3 Analytics screens

- Replace [analytics.tsx](../web/src/pages/analytics.tsx): web overview,
  trends, funnels, retention, persons. Compile structured queries on the
  server through `internal/query`.
- **Done when:** results match small hand-computed fixtures, including
  project time zone and late events.

### v2.2-4 Vitals, exceptions and import

- Store web vitals as metrics and as a Sightline product layer. Send
  `$exception` into the v1.4 pipeline. Add `crowsnest import posthog --events`.
- **Done when:** the import streams, resumes after interruption and is
  idempotent by event UUID.

### v2.2-5 Product rules

- Implement the `product` rule kind: traffic drop, conversion drop, vitals
  regression.
- **Done when:** low-traffic periods do not page; the minimum sample size is
  tested.

### v2.2-6 Replays

- Accept `/s/`, store compressed chunks in blob storage on local disk, and
  index sessions in ClickHouse. Replace [sessions.tsx](../web/src/pages/sessions.tsx)
  with a list and an `rrweb-player` view. Link from issues, funnels and
  incidents.
- **Default:** play recordings in a sandboxed frame with scripts disabled.
  Recorded pages are untrusted input.
- **Done when:** missing and out-of-order chunks still play; a hostile
  recording cannot run script or load remote content.

### v2.2-7 Privacy and phase exit

- Mask all inputs and text by default. Add sampling, minimum duration and
  deletion by distinct ID across ClickHouse and blobs.
- **Done when:** a deletion job leaves no row or chunk for that person and
  can be retried after a crash. Then build v1.6-5. Switching a real site
  needs the owner.

## v2.4 Scale and governance

Spec: [target roles](platform/architecture.md#target-roles), [backup](backup-restore.md).

### v2.4-1 Split roles

- Prove N ingest, N worker and one metrics owner, then `serve` behind a load
  balancer in remote metrics mode. Test VictoriaMetrics and Mimir. Add Helm
  values and probes per role. Agent and probe sockets must work through any
  `serve` replica.
- **Default:** each ingest node keeps its spool on a persistent volume and
  replays it on return. State plainly in the docs that losing the disk
  itself loses undrained data.
- **Done when:** killing any ingest or worker under load loses no
  acknowledged record after its volume returns.

### v2.4-2 Blob storage

- Add an S3-compatible adapter behind the local disk store, covering
  replays, source maps and attachments, with a resumable copy command.
- **Done when:** the same test suite passes on disk and on a local S3
  server; tokens and bucket names never reach a client response.

### v2.4-3 ClickHouse cluster

- Add replicated and distributed table variants selected by configuration.
- **Done when:** a two-replica test survives losing one replica.

### v2.4-4 Deletion, audit and backup

- Make one deletion request cover Postgres, ClickHouse, TSDB and blobs with
  visible per-store progress. Audit every admin action. Script backup and
  restore for all stores.
- **Done when:** restore into an empty install reproduces counts in every
  store; a restore does not bring back deleted people, because deletion
  requests replay after it.

### v2.4-5 Capacity

- Publish load numbers per role with hardware, duration, latency and drops.

## v2.3 Flags (optional, build after v2.4)

Spec: [Flags](platform/modules.md#flags-optional). **Default:** build it. If
the owner says skip, record the skip in the roadmap and continue.

### v2.3-1 Flags and evaluation

- Add `feature_flags` with environments, percentage rollout, property
  conditions and variants. Answer `/decide`, `/flags` and the local
  evaluation payload. Write a change event for every flag edit.
- **Done when:** posthog-js and posthog-node agree with the published hashing
  fixtures for every rollout boundary.

### v2.3-2 Experiments and import

- Add goal metrics, exposures and sequential results, plus PostHog flag
  import.
- **Done when:** the statistics match a published worked example, and an
  A/A fixture does not report a winner.

## v3.0 Stable platform

### v3.0-1 Contract freeze

- Extend [the stability promise](api-versioning.md) to platform endpoints and
  list tested protocol and SDK versions. Fail CI on a breaking OpenAPI diff.

### v3.0-2 Upgrade and migrations

- Test v1.0 Core to v3.0 Full on populated data, plus restore and rollback.
  Run every [migration guide](platform/migration.md) from start to finish and
  fix what differs. Write install docs per shape.

### v3.0-3 Accessibility and languages

- Run the [manual matrix](accessibility.md#manual-closeout) on every module.
  Cover English and Czech with a CI check for missing keys.

### v3.0-4 Security and budgets

- Add a fuzz target for every ingest decoder. Fix findings from the external
  review. Meet or honestly restate every [budget](platform/architecture.md#budgets).

### v3.0-5 Trial and release

- Run the stable candidate as one team's only monitoring for 30 days. Record
  dates, incidents and misses. The owner decides and publishes.

## v3.1 Configuration parity and ENV synchronization (planned)

Contract: [settings contract](settings-contract.md). The roadmap checkboxes are
in [ROADMAP.md](../ROADMAP.md#v31---configuration-parity-and-environment-synchronization).

- **v3.1-1 Registry and schema.** Create `docs/settings-contract.md` registry
  and `/api/v1/settings/schema`; map all non-bootstrap `CROWSNEST_*` keys and
  document bootstrap-only exceptions.
- **v3.1-2 Persisted overrides and resolver.** Add migration, sealed secret
  storage, and effective precedence persisted override > ENV > default;
  refactor `cmd/crowsnest/config.go` consumers.
- **v3.1-3 API, ENV writeback and UI.** Add GET/PATCH/reset/sync routes,
  atomic `CROWSNEST_ENV_FILE` writeback and drift repair, and schema-driven
  Settings fields with source badges and restart markers.
- **v3.1-4 CLI/MCP parity and E2E.** Add the settings CLI noun and MCP
  read/write tools, update config-as-code apply to the shared service, and prove
  UI + CLI + MCP setup, restart, drift, unset and redaction end to end.

Exit: every non-bootstrap setup path works without ENV editing; managed ENV
matches persisted settings after every write and restart; bootstrap exceptions
are the only ENV-only entries in docs.

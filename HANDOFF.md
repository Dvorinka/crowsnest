# Crowsnest handoff

Owner: Crowsnest lead lane
Updated: 2026-12-22
Canonical artifact: this file

## Goal and scope

Continue the [roadmap](ROADMAP.md#execution-order) as verified vertical slices.
Use the [project map](docs/project-map.md) to trace entry points and tests and
[development](docs/development.md) to recover dependencies and run gates.

Work continues on `feat/roadmap-complete` (branched from `origin/main` at
`5cce39f`). Keep existing landed migrations (`20261219010000` through
`20261223010000`) append-only and untouched.

## Checkout and environment

- Shared project root: the crowsnest repo checkout. Active branch:
  `feat/roadmap-complete` (based on `origin/main` at `5cce39f`).
- Local Docker Postgres (dev container) is healthy on `127.0.0.1:5433`. The dev
  database was left untouched; Go tests and Playwright checks used disposable databases.
- Python Playwright runs with uv's Python 3.13 and cached Chromium.
- `just web-build` cleans stale files in `internal/webui/dist` (preserving `.gitkeep`)
  before copying `web/dist/.`.

## Implemented in the candidate

| Slice | What is present locally | What remains to close |
|---|---|---|
| Core/v1.1 closeout (Phase 1) | `migrations/20261223010000_core_v11_closeout.sql` (28 total migrations). Web Push (RFC 8291/8292) subscriptions, VAPID key storage, revoke/expire, delivery retry (`internal/notify/webpush.go`, `internal/store/webpush.go`, `internal/api/webpush.go`, `web/public/sw.js`). Opt-in Herald notification adapter (`internal/notify/herald.go`). Probe workspace isolation & `probes:write` API key auth (`internal/api/probes.go`, `internal/store/probes.go`, `SCOPE_CHOICES` with `metrics:write` + `probes:write`). Unix-socket Docker service discovery (`internal/metrics/scraper.go`). Project-scoped Kuma routing marker (`notification_routing_imports`) and `PruneEventsByModule` `AND pm.enabled` fix. `web/src/pages/entities.tsx` (`/entities` list), `web/src/components/charts/` (`BarChart`, `HistogramChart`), `ariaLabel` on `Seg` items, `headingLevel="h1"` on `ModuleOff` `EmptyState`, and `docs/accessibility.md`. | Integrate onto `main`; proceed to Phase 2 (v1.3 Engine room). |
| OpenAPI & tenancy/Core fixes | `MeResponse` tenant context, `WorkspaceListResponse` current IDs, `WorkspaceForUser` 404 check on non-member `GET /workspaces/{id}`, Core modules (`uptime`, `domains`, `status_pages`) enabled by default on `CreateOwner`/`CreateProject`, `UpdateProjectModule` preserves omitted `retentionDays`, `monitor_tags`/`monitor_groups` link parent checks, `PruneCheckResultsByModule` (keeping explicit-bound `PruneCheckResults`), `GET /api/v1/status-pages`, `GET/POST /api/push/:token` alias. | Commit/integrate on `main`. Probe registration workspace auth and Kuma routing marker ownership remain open. |
| Entities, changes & spool foundation | `migrations/20261221100000_entities_and_changes.sql` (`entities`, `entity_links`, `change_events` + backfill). `internal/entity`, `internal/api/entities.go`, `cmd/crowsnest/mark.go` (`crowsnest mark deploy`), `internal/spool` (CRC32 segments, `fsync` per `Append`, rotation, `ErrFull`, atomic `commit.meta`, torn-frame recovery, SIGKILL crash test). | Commit/integrate on `main`. |
| Ingest foundation, webhooks, measures & roles | `migrations/20261221110000_ingest_foundation.sql` (`ingest_keys`, `ingest_source_stats`, `saved_measures`, `event_field_roles`, `webhook_mappings`, `app_events.ingest_key_id`, widened `app_events_source_check` with `'webhook'`). `internal/store/ingest.go`, `internal/api/ingest_spool.go`, `internal/api/ingest.go`, `cni_` + `cn_` auth, PostHog Capture V1 analytics/AI and legacy endpoints, Segment Tracking API, native HTTP and generic JSON webhooks. Includes ingestion and spool metrics, split ingest role, and `tools/loadtest` and `tools/sdkcontract`. | Integrate on `main`; ClickHouse is later work (v2.0/v2.2). |
| Own UI primitives, code-splitting & Pennant craft pass | Deleted 13 unused ported shadcn files; rewrote `button`, `checkbox`, `dialog`, `dropdown-menu`, `input`, `lib/utils.ts` on `@base-ui/react`. Strict `useModuleEnabled()` query gating, `Frame` loading gate, `React.lazy` + Vite 8 `codeSplitting.groups` (zero >500 kB chunks), `niceCeil` 4-step chart axes + mast clearance, Table/Chart toggle & keyboard scrubbing, Home bridge layout, DNS TTL fix (`3600`), live Sources/Keys/Webhooks on `/integrations` (4x2 grid), Saved Measures/Field Roles on `/events`, mock parity. | Physical screen-reader WCAG 2.2 AA audit and `web/src/modules/<area>/` restructure. |
| Soundings (v1.2 metrics) | `go.mod` Apache-2.0 deps (`prometheus/prometheus@v0.317.0`, `golang/snappy@v1.0.0`, `go.opentelemetry.io/proto/otlp@v1.12.0`) + `NOTICE`. `migrations/20261222100000_metrics_soundings.sql` (`scrape_targets`, `metric_alert_rules`), `internal/store/metrics_soundings.go`. `internal/metrics` (`store.go` embedded Prometheus TSDB + PromQL + mandatory `__crowsnest_project__` isolation/stripping + remote store proxy with `X-Scope-OrgID` + `Snapshot` + `Cardinality`, `remotewrite.go` v1.0/v2.0 snappy protobuf, `otlp.go` protobuf/JSON/gzip + `DeltaConverter`, `scraper.go` `safenet` scraper + relabel + file/DNS SD, `import.go` Prometheus rules/scrape & Alertmanager YAML). OpenAPI contracts (`just web-generate` idempotent). `internal/api/soundings.go` (`POST /api/v1/write` with `X-Prometheus-Remote-Write-Written-Samples` on v2, `POST /otlp/v1/metrics`, Prometheus HTTP API, cardinality, targets CRUD/scrape, alert rules CRUD/evaluate, YAML import), `GET /metrics` HTML SPA vs Bearer Prometheus exposition disambiguation (+ TSDB series counters), `internal/work/soundings.go` + `monitor.go` self-metrics emission, MCP read-only `query_metrics` tool (nil-interface-guarded), `cmd/crowsnest` `CROWSNEST_METRICS_*` env vars (with `safenet.HTTPClient` in remote mode) + `crowsnest import prometheus`. Live `web/src/pages/metrics.tsx` (`metrics.live = true`): Explore (metric browser, PromQL editor + autocomplete, Compare last week, `SeriesChart` + Table, `Math.ceil` current-minute window, single-sample copy), Cardinality (`.kv.kv-4` / `.kv-i`), Targets, Alerts. | Commit/integrate on `main`. Check off `ROADMAP.md` v1.2 boxes only after integration on `main`. |
| Pennant polish, backend performance & hardening | Removed rejected `web/lab.html` and `web/src/lab/`. Light-mode `--amber` (`#9a5800`), `--amber-fill` (`#d97706` light / `var(--amber)` dark), `--color-warn-fill`, and `--shadow-card` in `web/src/index.css`. Home (`overview.tsx`): cross-project `/incidents` in `vitalsQ`, strict urgency ranking (incidents, down checks, degraded checks, expired, critical/warning expiries soonest-first), deduplication, project chips, Checks vitals caption, `ProjectCard` trimmed to top 2 urgent items, `placeholderData` to avoid skeleton flashes. Quiet healthy bars (`UptimeStrip` `bg-up/35`, `.strip i` `0.36` opacity) + 60-slot left-padding (`padRecent` in `monitors.tsx` / `monitor-detail.tsx`), single green CTA on `domains.tsx` (`Complete verification` switched to `outline`), Settings `Field` 2-column grid fix (`Start`/`End`/`Timezone` full width), structured `QueryState` skeleton, tighter sidebar fit (zero clipping at 900px), top-bar `.top-status` pill, `SeriesChart` legibility + single-point dot markers on `SeriesChart` and `AreaChart`. Backend: `migrations.SchemaHash()` + advisory-locked `crowsnest_tpl_<hash>` template cloning and `MaxConns = 6` in `internal/testdb/testdb.go`; batched LATERAL/ANY queries eliminating N+1 on `/domains`, `/monitors`, and `/public/status/:slug` (`internal/store/domains.go`, `internal/store/monitors.go`, `internal/api/present.go`, `domains.go`, `monitors.go`, `status_pages.go`); fixed pre-existing `subdomains.ip` `netip.Prefix` panic and `/32` formatting in `store.ListSubdomains`, `scanSubdomain`, and `UpsertSubdomain` via `coalesce(host(ip), '')`; pooled HTTP gzip compression (`compress/gzip`, skips `HEAD`/`204`/`304`/`Range`/`Upgrade`/`text/event-stream`, preserves `Hijacker`/`Flusher`) + global security headers (`X-Content-Type-Options`, `Referrer-Policy`, `X-Frame-Options`) in `internal/api/middleware.go` and `router.go`; DB pool defaults + startup `Ping` in `cmd/crowsnest/main.go`; `gofmt -w cmd/crowsnest/config.go`. | Commit/integrate on `main`. Optional future optimization: switch `testdb` clone path to `pg_advisory_lock_shared` and add `internal/api` DB-pool reuse. |
| v1.3 Engine room - agent foundation (COMMITTED, PR #2 updated) | `migrations/20261224010000_hosts_engine_room.sql` (hosts table). `internal/store/hosts.go` (Host store + HostContainer upsert/get/list). `internal/api/hosts.go` (connectAgent WebSocket + CBOR handshake, host entity upsert, container storage + runs_on links, host CRUD: list/create/get/update/delete/rotate-token/containers/heatmap/default-alerts, connectBeszelAgent). `internal/api/router.go` (AgentToken dep, GET /agent/connect, GET /agent/beszel, host CRUD routes, hosts:read/hosts:write scopes). `cmd/crowsnest/config.go` + `main.go` (agent subcommand, CROWSNEST_AGENT_TOKEN >=32 chars). `internal/agent/` (proto/frame.go CBOR, client.go ring buffer + replay, collect/, scrape.go, statsd/). `internal/ingest/agentproto/beszel.go` (Beszel decode adapter). `internal/api/keys.go` (hosts:read, hosts:write scopes). All tests pass: go build, go vet, gofmt, go test for internal/api, internal/store, internal/entity, internal/agent, internal/ingest, cmd/crowsnest. | Remaining v1.3 (deferred, require hardware/frontend toolchain or packaging): packages/systemd/install script, cross-platform builds. Hosts UI now fetches real data via useHosts/useHostsHeatmap/useHostContainers; GPU/SMART/battery, Docker/Podman deep metrics, and reconnect-with-jitter were already implemented in the agent collectors and client.

## Verification (measured 2026-12-22)

- **Release checks:** `just check` passed against dedicated disposable
  PostgreSQL after the shared-instance run hit Go's suite timeout.
  `just backup-check` and `just web-check` passed. `docsync check` against
  an `origin/main` baseline reported zero new findings (59 suppressed).
  The local `v1.2.0-rc2` build produced all six archives and a Helm chart;
  all seven checksums verified. Helm lint and render passed. The Linux
  archive reported the correct version. Docker smoke verified the version,
  a fresh migration and no-op rerun, readiness, dashboard shell, and a
  writable persistent `/data` with UID 65532 on a read-only root filesystem.
- **Official SDKs:** `just sdk-contract` verified PostHog Capture V1 analytics
  and AI and Segment Tracking API with the pinned Node clients and read
  back all three events from Postgres.
- **OpenAPI / generated TS:** `just web-generate` idempotent (`git hash-object web/src/api/schema.d.ts` = `47af23ba975e4a7a54f185a31f751d323e0f96c8` across two runs).
- **Frontend checks & embedded build (latest post-edit run, `task-325`):**
  - `pnpm design`: 68 files clean (3 original opt-outs in `app-shell.tsx` and `pennant/lib.ts`; 0 `lab` opt-outs).
  - `pnpm typecheck`: passed.
  - `pnpm test:browser-status`: 7/7 passed (0 skipped).
  - `just web-build`: built cleanly with **zero chunks over 500 kB** (`index-yaN93h65.js` 169.73 kB / 55.12 kB gzip, `vendor-ui-Jy49TbQU.js` 226.91 kB, `vendor-react-zfTlDdKI.js` 315.46 kB, `index-CK3eDDyt.css` 143.36 kB, `metrics-TxMapr2q.js` 26.99 kB, `domains-Di_natM8.js` 13.79 kB, `monitors-Qqhv-dKf.js` 13.55 kB).
- **TSDB throughput benchmark (non-race, AMD Ryzen 7 5800H):**
  - `BenchmarkWriteAndQuery-16`: `10000` batches, `269310 ns/op`, **`742,638 samples/s`** at **`200.0` active series**.
- **Go `-race -count=1` suite (schema-hashed template DB):**
  - Full run (`task-234`, prior to `store/domains.go` fix): 17/18 packages passed (`internal/api` dropped from `986.959s` to `331.998s` even under shared disk contention; only failure was new `TestBatchedListMatchesSingleAndStaysScoped` multi-statement `pool.Exec`).
  - Post-edit targeted regression (`task-263`): `TestSecurityHeadersAndGzipMiddleware` (0.02s), `TestBatchedListMatchesSingleAndStaysScoped` (0.76s, caught and fixed `subdomains.ip` `netip.Prefix` panic).
  - Post-edit full affected packages (`task-325`): `just lint` passed (`gofmt`, conflict markers, `go vet ./...`), `go build ./...` passed, `internal/store` passed (`111.722s`), `internal/api` passed (`519.645s`). Zero failures, zero skips.
- **Live compiled binary E2E with real domains (`task-282` + refresh `task-334`, disposable DBs dropped & temp dirs cleaned):**
  - Applied all 27 migrations to `crowsnest_e2e_live`.
  - Real domains (3 registered domains, incl. one on Cloudflare DNS/hosting): populated all 6 sections (`dns` 13 records, `headers` grade `F`, `hosting`, `registration`, `seo`, `tls`), real favicon.
  - Real HTTPS checks: up (419 ms), up (43 ms), up (152 ms).
  - Multi-project `Staging` failing check (`staging-api-404`): opened real incident `staging-api-404 is down`, ranked #1 on Home with `Staging` chip and `Open incident` CTA.
  - Real OTLP/HTTP JSON metrics (`200`), PromQL alert `CheckoutSlow` evaluated to `firing` (`182`), single-point `api_request_duration_ms{route="/healthz"}` rendered dot marker (`circles: 2`) and omitted `(was ... earlier in the window)`.
  - Real custom events via spool (`accepted: 4, dropped: 0, duplicates: 0`, `events_flushed: 4`), CLI `crowsnest mark deploy --version v1.2.0` (`chg_01MAEM7VZKQT77RVFGF323QG74`), public status page `/status/live` (`200`, SVG badge `611` bytes), real gzip on `/api/v1/domains` (`5396` wire bytes vs `21751` plain bytes, **75.2% reduction**).
  - 17/17 Playwright captures against the live binary (dark desktop, light desktop, phone `390x844`) + refreshed `domains.png` and `uptime.png`: `ov=0`, `errs=0`.
- **Go `-race -count=1` non-API suite (`task-446`, with `.env` loaded, schema-hashed template DB):** `NON_API_OK` across all packages: `cmd/crowsnest` (13.676s), `internal/check` (1.314s), `internal/cloudflare` (1.059s), `internal/configfile` (43.653s), `internal/entity` (13.673s), `internal/events` (1.084s), `internal/intel` (1.099s), `internal/jobs` (13.674s), `internal/mcp` (61.239s), `internal/metrics` (4.832s), `internal/notify` (1.079s), `internal/safenet` (1.038s), `internal/spool` (12.740s), `internal/store` (69.335s), `internal/testdb` (86.315s), `internal/track` (11.826s), `internal/work` (59.331s), `tools/loadtest` (1.345s).
- **Phase 1 `internal/api` + backup:** `go test ./internal/api -race -count=1 -timeout 20m` (234.125s) and `just backup-check` (68.720s) passed prior to restart.
- **Phase 1 Playwright WCAG 2.2 AA audit:** 13 routes x 2 viewports (1440x900, 390x844) x 2 themes (dark, light) passed with zero issues, zero console/page/API errors, and `webpushVisible: true` (documented in [docs/accessibility.md](docs/accessibility.md)).
- **Hygiene audit:** `git diff -- migrations/20261219* migrations/20261220* migrations/20261221* migrations/20261222*` untouched (only `migrations/migrations.go` added `SchemaHash()`). Dev `crowsnest` DB left untouched.

## Not run

- Physical screen-reader / assistive-technology WCAG 2.2 AA audit.
- macOS and Windows archives were cross-built and checksummed, not run on
  native hosts. The RC artifacts are local; no public release is implied.
- Live external Grafana server pointed at `crowsnest` (covered via HTTP contract test `TestGrafanaPrometheusDataSourceContractAndIsolation`).

## Deployment (complete)

Self-hosted on a dedicated Proxmox LXC.

- Binary: `/usr/local/bin/crowsnest` v1.2.0 (static Linux amd64), built from
  `release/v1.2-candidate` -> integrated on `main` (`732218a`), PR #1 closed.
- Database: Docker `postgres:16-alpine` container (`--restart unless-stopped`),
  durable volume, bound to `127.0.0.1` only (not exposed on the LAN). All 27
  migrations applied.
- Service: systemd `crowsnest.service` (enabled + onboot), runs as an
  unprivileged user, env in `/etc/crowsnest/crowsnest.env` (mode 600, secret
  key stored there — rotate before production), `CROWSNEST_ROLES=serve,ingest,worker`,
  `CROWSNEST_ALLOW_PRIVATE_TARGETS=false`, `CROWSNEST_DATA_DIR=/var/lib/crowsnest`.
- Listening: `:8080`. Verified `GET /` (200, crowsnest shell) and
  `GET /healthz` (200, `{"status":"ok"}`) privately on localhost; `GET /api/v1/workspaces` returns
  401 without a session (auth gating works).
- Public exposure: exposed via a Cloudflare Tunnel routed to `localhost:8080`
  (DNS CNAME proxied through Cloudflare). Tunnel credentials live only on the
  host (`/root/.cloudflared/<tunnel-id>.json`, mode 600) and config at
  `/etc/cloudflared/config.yml`. Rotate any Cloudflare connector token printed
  in earlier session history before relying on it for public access.
- NOT committed to the repo: no tunnel IDs, host IPs, domain names, or
  credentials are stored in source. Infra details live only on the host.

## Next executable action

1. PR #2 is open and updated for v1.3 hosts engine room (complete). Review and merge onto `main`.
2. After merge, continue with remaining v1.3 items: GPU/SMART/battery collectors, Docker/Podman deep metrics, reconnect with jitter, hosts UI, packages/systemd/install script, cross-platform builds, hosts lane on overview.
3. Remaining unverified: physical screen-reader WCAG 2.2 AA audit, native macOS/Windows binary execution, live external Grafana, release packaging (Helm/Docker archives already built and checksum-verified locally).

## Blockers and resume triggers

- Publication and deployment depend on the release and integration gates.
- Herald adapter: awaiting confirmed provider contract, credentials, and safe test target.
- Web Push: independent Core carry-over awaiting implementation and local browser verification.
- WCAG 2.2 AA: awaiting physical assistive-technology test environment.

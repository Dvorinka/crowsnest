# Changelog

All notable changes to crowsnest are documented here. Format follows
[Keep a Changelog](https://keepachangelog.com/en/1.1.0/) and versions follow
[Semantic Versioning](https://semver.org/spec/v2.0.0.html).

## [Unreleased]

### Changed

- Rewrote the DogStatsD parser (`internal/agent/statsd/`) as original
  crowsnest code with the existing wire semantics covered by tests; removed
  the legacy source header and notice entry.

### Documentation

- Overhauled the README and documentation sweep for the open-source release:
  adaptive dark/light hero, complete live-captured Pennant showcase gallery
  including the social preview card, current architecture and capability
  tables, community files (`CODE_OF_CONDUCT.md`, issue forms, refreshed
  contributing/security guides), and removal of the obsolete `preview/` mock
  app and stale production references. Development fixtures now use fictional
  Kestrel Supply data.
- Removed stale analysis/landscape pages and old fork/porting lineage
  references; replaced the porting map with a clean-room policy and refreshed
  `NOTICE`. Unused legacy CSS utilities were removed and documentation now
  reflects the actual bundled-basemap implementation and current
  build/package state.

## [v1.3.1] - 2026-12-24

Live-instance testing fixes verified against CT 913 (`nab9` Proxmox VE cluster,
50-agent scale run, headless Chromium UI pass, and authenticated Cloudflare CLI).

### Fixed

- Serialize `Host.lastSeenAt` as an RFC3339 string or `null` instead of Go's
  `sql.NullTime` struct, fixing `Invalid Date` on Host detail views and
  matching the OpenAPI schema (`internal/api/hosts.go`).
- Make `crowsnest cf sync` refuse active Cloudflare zones (preventing detected
  proxy edge IPs from being written back as DNS records), surface per-domain
  failure causes in CLI errors, and match exact content across duplicate
  name/type records instead of overwriting one (`cmd/crowsnest/cf.go`,
  `internal/cloudflare/client.go`).
- Reset the Proxmox poller's in-memory failure backoff and next-poll schedule
  when a connection configuration is updated so corrected origins or token
  references retry on the next 5 s tick (`internal/work/proxmox.go`).

## [v1.3.0] - 2026-12-24

First release combining Core monitoring, workspaces/modules, custom events,
embedded Prometheus-compatible metrics, host/container telemetry, Beszel
v0.21.2 adoption, read-only Proxmox VE LXC monitoring, and core v1.4
Sentry-compatible error tracking.

### Added

- **Hosts and agent (v1.3):** Project-scoped `/api/v1/hosts` CRUD, module
  gating (`403 module_disabled`), per-host revocable tokens with immediate
  session revocation, liveness heartbeats and automatic down/recovery sweep,
  host/container TSDB series (`node_*`, `crowsnest_host_*`,
  `crowsnest_container_*`), offline sample buffering and ordered replay,
  container expiry, optional StatsD/DogStatsD listener, local scrape target
  forwarding, Host detail page (`/hosts/:id`), TSDB-backed heatmap, and
  idempotent default alert rules (CPU, memory, `predict_linear` disk full,
  host silent).
- **Beszel v0.21.2 adoption:** Drop-in WebSocket handshake on
  `GET /api/beszel/agent-connect` with persistent Ed25519 hub key and
  idempotent PocketBase SQLite import (`systems`, `fingerprints`, `alerts`,
  `users`, `network_monitors`).
- **Proxmox VE (read-only):** `internal/proxmox` client with HTTPS origin and
  cluster CA validation, `safenet` dialing, redirect blocking, LXC discovery,
  counter-reset-safe rates, `crowsnest_proxmox_guest_*` TSDB series, mirrored
  Hosts rows, and Hosts UI filter/connection/LXC panel.
- **Errors / Issues (v1.4 core):** `error_keys`, `issues`, monthly partitioned
  `error_events`, `releases`, `release_sessions`, `release_artifacts`, and
  `error_rules`; Sentry envelope, store, and security receivers with PII
  scrubbing before fsynced spooling; grouping v1; live Issues UI with stack
  context, release health, workflow actions, and DSN setup; `sentry-cli`
  artifact-bundle upload and JavaScript source-map symbolication (including
  late re-symbolication); cron check-ins mapped to push monitors;
  `crowsnest_errors_total` series; error alert rules (`new_issue`,
  `regression`, `frequency`, `crash_free`); MCP `list_issues` and `get_issue`;
  and pinned four-SDK CI contract harness (`sentry-go`, `@sentry/node`,
  `@sentry/browser`, `sentry-sdk`).
- **Metrics service discovery (v1.2):** Project-scoped
  `/api/v1/metrics/discoveries` supporting file, DNS (`safenet`), and Docker
  target discovery with operator path allow-lists, relabeling, live
  reconciliation, and bounded parallel scrapes.
- **Packaging and distribution:** 8 release archive targets (Linux amd64,
  arm64, armv7; macOS amd64, arm64; Windows amd64, arm64; FreeBSD amd64),
  `crowsnest.service` and `crowsnest-agent.service` systemd units,
  `scripts/install.sh` (install, upgrade, rollback, stop, `--agent`), Helm
  chart, `SHA256SUMS`, and multi-platform container image
  `ghcr.io/dvorinka/crowsnest` (linux amd64, arm64, armv7).
- **UI and brand:** Responsive Pennant landing/sign-in showcase with
  accessible tabs, reduced-motion support, and English/Czech coverage;
  unified `web/src/components/charts/` kit with keyboard scrubbing, crosshair
  tooltips, table views, and deploy markers; Services entity-detail page; and
  full-width Pennant layouts.
- **Cloudflare DNS CLI:** `crowsnest cf zones|records|sync|sync-all|setup`.

### Fixed

- Enforced role ownership: `serve` owns the embedded TSDB and runs scrape,
  metric-alert, and self-metric loops even with `--no-worker`; `ingest` opens
  no local TSDB and refuses metric writes with `503` unless remote metrics are
  configured.
- Fixed metric alert rule resolution, per-series state tracking, maintenance
  suppression, notification routing, and sub-millisecond step validation.
- Scoped Alertmanager imported routes strictly to metric alerts with accurate
  import counts, failures, and idempotent repeats.
- Awaited worker goroutines cleanly on server shutdown.

## Earlier foundations (v0.1 - v1.2)

- **v1.2 Soundings (Metrics):** Embedded Prometheus TSDB, PromQL HTTP API
  (Grafana-compatible), Remote Write 1.0/2.0, OTLP/HTTP metrics with delta-to-cumulative
  conversion, static scraper, cardinality page, Explorer UI, remote-store mode,
  `crowsnest import prometheus`, and MCP `query_metrics`.
- **v1.1 Re-rig:** Pennant design system in `web/`, workspaces/projects/modules
  with fail-closed `requireModule` scoping, entity graph and deploy markers
  (`crowsnest mark deploy`), crash-safe fsync disk spool (`internal/spool`),
  dedicated `cni_` ingest keys, PostHog/Segment/native HTTP/generic webhook
  custom events (`/events`), saved measures, and per-project field roles.
- **v0.1 - v1.0 Core:** Domain intelligence (RDAP/WHOIS, DNS/DNSSEC, TLS,
  hosting geolocation, headers grade, SEO, screenshots, subdomains, provider
  detection, 2-observation change confirmation), 14 monitor types, regional
  probes with N-of-M quorum, public status pages, SVG badges, calendar + ICS,
  maintenance windows, notifications (SMTP, signed webhooks, Slack, Discord,
  Telegram, Teams, Matrix, ntfy, Gotify, Pushover, Web Push, optional Herald),
  config as code (`crowsnest apply`), MCP read and audited safe-write tools,
  Uptime Kuma JSON/SQLite and Beszel PocketBase SQLite importers, OIDC login
  with local fallback, CSV/JSON export, and backup/restore runbook.

[Unreleased]: https://github.com/Dvorinka/crowsnest/compare/v1.3.1...HEAD
[v1.3.1]: https://github.com/Dvorinka/crowsnest/releases/tag/v1.3.1
[v1.3.0]: https://github.com/Dvorinka/crowsnest/releases/tag/v1.3.0

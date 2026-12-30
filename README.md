<div align="center">

<picture>
  <source media="(prefers-color-scheme: dark)" srcset="docs/images/hero-dark.png">
  <source media="(prefers-color-scheme: light)" srcset="docs/images/hero-light.png">
  <img src="docs/images/hero-dark.png" alt="crowsnest - self-hosted monitoring platform in one Go binary" width="100%">
</picture>

<br>

[![Release](https://img.shields.io/github/v/release/Dvorinka/crowsnest?style=flat-square&color=22C55E&label=release)](https://github.com/Dvorinka/crowsnest/releases)
[![CI](https://img.shields.io/github/actions/workflow/status/Dvorinka/crowsnest/ci.yml?branch=main&style=flat-square&label=ci)](https://github.com/Dvorinka/crowsnest/actions/workflows/ci.yml)
[![License: MIT](https://img.shields.io/badge/license-MIT-4A86EC?style=flat-square)](LICENSE)
[![Go 1.27](https://img.shields.io/github/go-mod/go-version/Dvorinka/crowsnest?style=flat-square&label=go)](go.mod)
[![Container Image](https://img.shields.io/badge/ghcr.io-crowsnest-1E9FB5?style=flat-square)](https://github.com/Dvorinka/crowsnest/pkgs/container/crowsnest)
[![Helm Chart](https://img.shields.io/badge/helm-chart-8F6BE8?style=flat-square)](charts/crowsnest)

**One self-hosted lookout for domains, uptime, hosts, Proxmox VE, metrics, errors, and status pages.**<br>
One Go binary. One PostgreSQL database. Zero Kafka, zero Redis, zero hosted dependencies.

[Quick start](#quick-start) - [Showcase](#showcase) - [Capabilities](#capabilities) - [CLI and MCP](#cli-and-mcp) - [Architecture](#architecture) - [Roadmap](#platform-status) - [Documentation](#documentation)

</div>

---

## Why crowsnest

Domain tools know everything about a domain and nothing about whether the site
answers. Uptime tools know whether it answers and nothing about the certificate
about to expire under it. Observability stacks scatter hosts, metrics, errors,
and customer status across half a dozen installs with separate user lists and
clocks.

crowsnest puts them in one self-hosted binary with standard wire protocols
(Prometheus Remote Write, OTLP/HTTP, Sentry envelopes, PostHog capture,
Segment Tracking API, Beszel v0.21.2), so adopting it usually means changing
an endpoint instead of rewriting your apps.

## Quick start

### Docker Compose

Run the full server and PostgreSQL 16 locally in two commands:

```sh
git clone https://github.com/Dvorinka/crowsnest.git
cd crowsnest
docker compose up -d --build
```

Open `http://localhost:8080`, create the owner account, and start adding
domains, monitors, hosts, or ingest keys.

### One-line installs

CLI client only (no root, no database; installs into `~/.local/bin`):

```sh
curl -fsSL https://raw.githubusercontent.com/Dvorinka/crowsnest/main/scripts/install-cli.sh | bash
crowsnest login --server https://monitor.example.com --token-stdin
```

Self-hosted app with Docker Compose (PostgreSQL included; generates `CROWSNEST_SECRET_KEY`):

```sh
curl -fsSL https://raw.githubusercontent.com/Dvorinka/crowsnest/main/scripts/install-app.sh | bash
```

Edit `crowsnest-app/.env` before exposing the dashboard publicly. For systemd on a release archive use `scripts/install.sh` below.

### Release binary + systemd

Download the matching archive and `SHA256SUMS` from
[GitHub Releases](https://github.com/Dvorinka/crowsnest/releases) (8 targets:
Linux `amd64`/`arm64`/`armv7`, macOS `amd64`/`arm64`, Windows `amd64`/`arm64`,
FreeBSD `amd64`):

```sh
grep -F 'crowsnest-v2.0.1-linux-amd64.tar.gz' SHA256SUMS | sha256sum --check
tar -xzf crowsnest-v2.0.1-linux-amd64.tar.gz
cd crowsnest-v2.0.1-linux-amd64
sudo scripts/install.sh ./crowsnest
```

Edit `/etc/crowsnest.env` with `DATABASE_URL`, `CROWSNEST_SECRET_KEY`, and
`CROWSNEST_PUBLIC_URL`, then start the service. The same binary runs the host
agent with `sudo scripts/install.sh --agent ./crowsnest`. Upgrades and
rollbacks use `scripts/install.sh` and `scripts/install.sh --rollback`.

### Kubernetes with Helm

```sh
helm upgrade --install crowsnest ./crowsnest-2.0.1.tgz \
  --namespace monitoring --values values-production.yaml --wait
```

Full deployment notes, environment reference, and container image tags live in
[docs/install.md](docs/install.md) and [docs/dependencies.md](docs/dependencies.md).

## Showcase

Every image in the showcase is captured directly from the live compiled
dashboard running against PostgreSQL 16 and the embedded Prometheus TSDB,
using the Pennant design system and self-hosted Geist typography. The hero at
the top renders the Overview in dark and light modes from `hero-dark.png` and
`hero-light.png`; the panels below cover every other live surface.

| Showcase | What it demonstrates |
|---|---|
| Hero (dark and light) | Live Overview with host, domain, certificate, incident and expiry signals |
| Domains and uptime | Confirmed RDAP/WHOIS, DNS/DNSSEC, TLS chains, security headers, 14 monitor protocols, 90-day strips and regional quorum |
| Hosts and metrics | Host agent, Beszel-compatible v0.21.2 adoption, Proxmox VE LXC guests, embedded TSDB and PromQL Explorer |
| Errors and events | Sentry-compatible ingestion with source-mapped stack context, release health, cron check-ins, and PostHog/Segment/native custom events |
| Status pages | Public status pages, SVG badges, maintenance windows, and Pennant indicators in dark and light modes on desktop and 390 px mobile |
| Architecture | One binary, PostgreSQL control plane, embedded TSDB, crash-safe spool, and safe outbound networking |
| Social preview | Repository card used for GitHub and shared links (1280x640) |

![Domain intelligence and uptime showcase](docs/images/showcase-domains-uptime.png)

*Confirmed RDAP/WHOIS, DNS/DNSSEC, TLS chains, security header grades, and 15 uptime monitor protocols with 90-day strips and regional quorum.*

![Hosts, containers, and PromQL metrics showcase](docs/images/showcase-hosts-metrics.png)

*Agent and Beszel-compatible v0.21.2 host telemetry, mirrored Proxmox VE LXC guests, and an embedded Prometheus TSDB with PromQL Explorer and alerting.*

![Sentry-compatible error tracking and custom events showcase](docs/images/showcase-errors-events.png)

*Drop-in Sentry DSN ingestion with source-mapped stack context, release health, cron check-ins, and free-form custom events over PostHog or Segment.*

![Public status pages in dark and light mode](docs/images/showcase-status-themes.png)

*Public status pages and Pennant indicators where both colour and pennant angle convey health across dark and light modes, desktop and 390 px mobile.*

![crowsnest social preview card](docs/images/social-preview.png)

*The 1280x640 social card for GitHub and shared links.*

## Capabilities

| Area | What ships today |
|---|---|
| **Domains** | RDAP with WHOIS fallback, DNS/DNSSEC, full TLS chain, hosting ASN/geolocation (local MMDB), HTTP security headers grade, SEO & social previews, optional Chromium homepage screenshots, subdomain discovery, ownership verification, provider detection, two-observation change confirmation, and read-only Cloudflare zone import with DNS sync. |
| **Uptime and probes** | 18 check types: HTTP/S, keyword, JSON query, TCP, ping, DNS, TLS expiry, push heartbeat (`/api/push/{token}` compatible), WebSocket, SMTP, PostgreSQL, MySQL, Redis, gRPC health, MQTT, NTP, SNMP v2c GET, and optional real-browser checks via `CROWSNEST_CHROMIUM_PATH`. Regional probes (`crowsnest probe` / `agent --checks-only`) with N-of-M failure quorum. |
| **Status pages and calendar** | Public status pages with custom domains, subscribers with optional double opt-in and incident/maintenance emails, sanitized custom CSS, password/private gates, SVG badges (status, uptime, latency, expiry), one-off and recurring maintenance windows that suppress delivery without hiding state, and a unified expiry/maintenance/incident calendar with ICS feed. |
| **Hosts and Proxmox VE** | Lightweight Go host agent (`crowsnest agent`) with per-host revocable tokens, container inventory, offline sampling and ordered replay, StatsD/DogStatsD UDP listener, local scrape forwarding, Host detail charts, and idempotent default rules (CPU, memory, `predict_linear` disk full, silent host). Supports Beszel v0.21.2 agent adoption and read-only Proxmox VE LXC discovery and live rates. |
| **Metrics and PromQL** | Embedded Prometheus TSDB (or external Remote Write/Query store), Remote Write 1.0/2.0, OTLP/HTTP metrics with delta-to-cumulative conversion, Grafana-compatible PromQL HTTP API, Explorer, cardinality breakdown, static scraping, allow-listed file/DNS/Docker discovery, PromQL alert rules, and Prometheus/Alertmanager import. |
| **Errors / Issues** | Sentry-compatible envelope, store, and security endpoints; PII scrubbing before fsynced spooling; versioned grouping; issue list/detail/workflow; release health (crash-free sessions and users); `sentry-cli` source-map upload and JS symbolication; cron check-ins mapped to push monitors; `crowsnest_errors_total` series; and error alert rules (`new_issue`, `regression`, `frequency`, `crash_free`). Contract-tested in CI against pinned `sentry-go`, `@sentry/node`, `@sentry/browser`, and `sentry-sdk`. |
| **Custom events** | Project-scoped `app_events` receiver for PostHog capture, Segment Tracking API, native HTTP, and generic JSON webhooks with field mappings, saved measures, dotted-path queries (count, unique, sum, avg, min, max, p50/p95/p99), and per-project field roles with automatic masking of personal-looking values. |
| **Notifications and routing** | SMTP (HTML + plain text), signed webhooks, Slack, Discord, Microsoft Teams, Telegram, Matrix, ntfy, Gotify, Pushover, Web Push, and optional Herald adapter. Quiet hours, routing rules per tag/domain/monitor/metric, and escalation timers. |
| **Interop and automation** | Workspaces, projects, and per-project module gates (`403 module_disabled`). Roles (`owner`, `admin`, `viewer`), OIDC login with local fallback, scoped API and ingest keys, YAML config as code (`crowsnest apply`), Cloudflare DNS CLI (`crowsnest cf`) and in-dashboard zone import, Uptime Kuma JSON/SQLite and Beszel PocketBase SQLite importers, CSV/JSON export, a complete `<noun> <verb>` CLI with profiles, `--json`, exit codes and destructive guards, and 44 task-shaped MCP tools when the telemetry store is available (PostgreSQL by default: 40 core tools plus 4 telemetry tools, including runtime settings read/preview/confirmed writes) over stdio and streamable HTTP with scoped read-only defaults, previews, audit and docs resources. |
| **Flags and experiments** | Optional per-project `flags` module: boolean and multivariate flags with percentage rollout, property/group conditions and per-environment rules; real PostHog `/decide`/`/flags` evaluation and local-evaluation payload; exposures with sequential beta-binomial Bayes-factor experiment results; change-event markers and `/flags` UI. |
| **Runtime settings** | Typed runtime settings registry with schema, source badges, write-only sealed secrets, atomic managed ENV writeback with drift repair, Settings > Runtime UI, CLI `settings ...`, MCP read/preview/confirmed writes and schema resource, and config-as-code `runtimeSettings`. |
| **Traces, logs and analytics** | PostgreSQL-first telemetry store (logs, traces, product events, sessions, persons and analytics work with no ClickHouse) with an optional ClickHouse backend for high volume. OTLP/HTTP traces and logs, Loki push, opt-in syslog, live log tail, trace waterfall/diagram, service map, query rules, read-only ClickHouse SQL console, product analytics, funnels, retention, persons and sandboxed session replays with masking defaults. |
| **Incidents and on-call** | Unified alerting rules (`promql`, `query`, `errors`, `uptime`, `domain`, `product`) with 24-hour preview, silences, grouped incidents, Sightline layered correlation timeline, on-call schedules/overrides/iCal, escalation policies and single-use acknowledge links. |
| **Dashboards and Inbox** | Grid dashboards with panels, variables, built-in boards, Grafana JSON import and TV share links; customer conversations from web reports, email webhook/IMAP and Sentry feedback with routing rules, reply targets, outbox and telemetry context. |
| **Privacy and governance** | Cross-store distinct-ID deletion with per-store progress and retry, audit log for privileged actions, replay and attachment blobs on local disk or S3-compatible storage, and privacy masking defaults. |

## CLI and MCP

Every API operation is usable from a terminal and by an AI agent. The single
binary is also a typed API client with consistent `<noun> <verb>` commands,
`--json` output and stable exit codes (`0` ok, `2` usage/confirmation, `3` auth
or scope, `4` not found, `5` conflict, `130` interrupted). MCP clients get 36
core task-shaped tools (30 read, 6 opt-in write) plus 4 telemetry tools when
the telemetry store is available (40 configured, 34 read and 6 write;
PostgreSQL by default, ClickHouse optional) over stdio or streamable HTTP. Tool calls enforce the matching REST resource scope, module gate and
workspace role, including a project-pinned audit view.

```sh
# Store a scoped API key from stdin (tokens are never accepted as arguments)
crowsnest login --server http://localhost:8080 --token-stdin
crowsnest doctor --json

# Operator workflow: find a failing service, see why, acknowledge, silence
crowsnest monitors list --json
crowsnest incidents list --json
crowsnest incidents get <incident-id> --json
crowsnest incidents sightline <incident-id> --json
crowsnest incidents acknowledge <incident-id> --json
crowsnest silences create --data '{"name":"maintenance","matchers":{"monitor":"mon_id"},"durationMinutes":30}' --yes

# Connect an AI client, then verify the streamable HTTP or stdio MCP transport
crowsnest mcp install claude    # also codex, cursor, opencode, vscode
crowsnest mcp stdio --server http://localhost:8080
```

`--yes` is required for destructive commands and `--dry-run` shows the request
preview without sending it. `crowsnest profile list|use|show|remove` manages
several servers, and `crowsnest completion bash|zsh|fish` installs shell
completion. `logs tail` streams server-sent events with `--max-events N` for
scripts; `watch` follows overview changes.

In the dashboard, **Settings > Connect** creates a read-only or read+write agent
token, copies a config snippet for each client, and shows the last-connected
time for every agent token. MCP tools are annotated, paginated with continuation
cursors, expose docs and large-object resources, carry three workflow prompts,
mark external text as untrusted data, never return secrets, preview before
confirming risky writes, and record every successful write in the audit log with
the token identity.

![Settings Connect page for scoped agent tokens and client config snippets](docs/images/connect-desktop-dark.png)

*Settings > Connect: create a read-only or read+write agent token, copy client config snippets and see when each agent last connected.*

Coverage is enforced in CI by `go run ./tools/surfacegen --check`: all 303
OpenAPI operations are mapped in [docs/api-coverage.md](docs/api-coverage.md)
(282 CLI commands, 98 also mapped to task-shaped MCP tools, 21 deliberate
exclusions for login/session plumbing, receivers, agent/protocol streams and
browser-only endpoints; 100% of non-excluded operations have a CLI decision).
The full command and tool references are [docs/cli.md](docs/cli.md) and
[docs/mcp.md](docs/mcp.md), with an agent index at [llms.txt](llms.txt).

## Architecture

![crowsnest architecture and signal flow](docs/images/showcase-architecture.png)

One Go binary exposes role subcommands (`serve`, `ingest`, `worker`, `agent`,
`probe`, `migrate`, `apply`, `mark`, `import`, `cf`, `config check`,
`version`). PostgreSQL 16 is the control plane and `SKIP LOCKED` job queue;
the embedded Prometheus TSDB stores time series (with optional external
Remote Write/Query mode); and a crash-safe fsynced disk spool buffers event
and error ingest before draining. Every user-supplied outbound destination
passes through `internal/safenet/` to guard against SSRF and private-target
access unless explicitly allowed by the operator.

The dashboard is built with React 19, Vite, TypeScript strict mode, Tailwind
v4, Base UI/shadcn primitives, TanStack Query, and an OpenAPI-generated client
embedded directly in the binary. Localization ships in English and Czech.

Measured on live hardware (2026-12-24):

- **50-agent fleet on a shared 2-core / 4 GB RAM test host:** 50/50 agents connected
  and `up` alongside 31 actively polling Proxmox LXC guests; server CPU stayed
  under `3.8%` of one core and RSS grew by under `12 MB` (`71.5 -> 83.4 MB`).
- **Error ingest (shared 16-core host, disposable Postgres 16):** 9,775 events
  accepted in 5 s (`1,953 events/s`, `0` errors, p95 `6.97 ms`, p99 `9.08 ms`,
  `64.9 MB` RSS).

Full details: [docs/architecture.md](docs/architecture.md) and
[docs/platform/architecture.md](docs/platform/architecture.md).

## Platform status

crowsnest grows in vertical phases without breaking the single-binary Core
path. See [ROADMAP.md](ROADMAP.md) for acceptance criteria and open external
owner gates.

| Phase | Area | Status |
|---|---|---|
| Core (v0.1 - v1.0) | Domains, uptime, probes, status pages, notifications, interop, OIDC | Shipped (real Web Push/Herald, Cloudflare write zone, and manual screen-reader review remain open owner gates) |
| v1.1 Re-rig | Pennant UI, workspaces/projects/modules, entities, disk spool, custom events | Shipped |
| v1.2 Soundings | Embedded TSDB, PromQL, Remote Write, OTLP metrics, discovery, alerts | Shipped (real Grafana and 4-core benchmark remain open owner gates) |
| v1.3 Engine room | Host agent, Beszel v0.21.2 adoption, read-only Proxmox VE LXC, packaging | Shipped (native Win/macOS/FreeBSD runs and Proxmox power actions remain open) |
| v1.4 Flares | Sentry ingest, grouping, Issues UI, release health, source maps, error rules, attachments | Shipped (open: contract gates against live Sentry infrastructure) |
| v1.5 Charts | Dashboards, grid editor, variables, Grafana JSON import, TV share links | Shipped |
| v1.6 Inbox | Customer reports, feedback intake, issue/incident links, reply routing, context | Shipped (real IMAP/SMTP mailbox verification remains an owner gate) |
| v2.0 Telemetry | PostgreSQL-first telemetry store (optional ClickHouse for high volume), OTLP traces/logs, Loki push, syslog, service map, SQL console | Shipped (external SDK/Collector contract runs and ClickHouse cluster mode remain open) |
| v2.1 Sightline | Unified alerting engine, silences, on-call, escalation stepping, Sightline correlation | Shipped |
| v2.2 Tides and Spyglass | Product analytics, funnels, retention, persons, privacy deletion, replay player | Shipped (external PostHog SDK contract tests remain open) |
| v2.3 Pennants (optional) | Flags and experiments | Shipped on `ui/daily-use-overhaul` (uncommitted): flags CRUD/decide, experiments, PostHog export-file import; live-token pull remains an owner gate |
| v2.4 Scale and governance | S3 blobs, cross-store deletion, audit log, TSDB/source-map/attachment blob paths | Partial: split-role testing, ClickHouse cluster, remote-metrics deletion and TSDB backup remain open |
| Usability overhaul | Daily-use plan D1–D15: clearer Home, Sites, Hosts, server health truth, one-press cover, personal preferences, Cloudflare import, Czech/English across screens | Implemented on `ui/daily-use-overhaul` (uncommitted; pending merge) |
| v3.0 Stable platform | Fuzzing, WCAG, EN/CS, upgrade proof, budgets | Partial: earliest-to-latest Postgres migration chain with seeded data passed (58 Postgres + 3 ClickHouse migrations), 32 fuzz targets, WCAG/keyboard/Czech-English browser evidence, backup round-trip and breaking-OpenAPI gate landed; 30-day soak, live ClickHouse cluster and independent external security review remain owner gates |

External dependencies are listed in [docs/dependencies.md](docs/dependencies.md): PostgreSQL is required; ClickHouse, S3-compatible storage, Chromium, MMDB, OIDC, SMTP and outbound providers are optional.

## Documentation

| Start here | Guides and contracts |
|---|---|
| [Docs index](docs/README.md) | Complete map of repository docs |
| [Install](docs/install.md) | Release archives, systemd, Docker Compose, Helm, env vars |
| [Monitors and probes](docs/monitors-and-probes.md) | Accounts, regional quorum, DB/gRPC/MQTT checks, exports, GeoIP, screenshots |
| [Config as code](docs/config-as-code.md) | Declarative YAML reconciliation with `crowsnest apply` |
| [Ingest protocols](docs/platform/ingest.md) | Sentry, Prometheus, OTLP, PostHog, Segment, webhooks, agent, Beszel |
| [Proxmox VE](docs/platform/proxmox.md) | Read-only LXC monitoring and planned opt-in power controls |
| [Migration guide](docs/platform/migration.md) | Moving from Uptime Kuma, Beszel, Prometheus, Alertmanager, Sentry, and others |
| [CLI reference](docs/cli.md) | Every command, flags, profiles, exit codes, streaming and destructive guards |
| [MCP guide](docs/mcp.md) | Task-shaped tools, stdio and HTTP transports, resources, prompts, scopes and audit |
| [API coverage](docs/api-coverage.md) | Every OpenAPI operation mapped to CLI, MCP tool or exclusion |
| [llms.txt](llms.txt) | Agent-readable index of the docs and contracts |
| [Backup and restore](docs/backup-restore.md) | PostgreSQL and embedded TSDB backup/recovery procedures |
| [API versions](docs/api-versioning.md) | v1 compatibility promise and [OpenAPI spec](api/openapi.yaml) |
| [Pennant design system](docs/design/system.md) | Brand assets, colour tokens, typography, charts, and showcase captures |
| [Development](docs/development.md) | Local setup, verification gates, and troubleshooting |

## Contributing

Contributions are welcome. Read [CONTRIBUTING.md](CONTRIBUTING.md) for setup,
OpenAPI-first workflow, append-only migrations, and verification gates. Please
follow our [Code of Conduct](CODE_OF_CONDUCT.md) and report security issues
privately per [SECURITY.md](SECURITY.md). Release history is tracked in
[CHANGELOG.md](CHANGELOG.md).

## License

[MIT](LICENSE) - Copyright (c) 2026 TDvorak. Third-party dependency licenses
are recorded in [NOTICE](NOTICE).

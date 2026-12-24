<h1>
  <picture>
    <source media="(prefers-color-scheme: dark)" srcset="assets/logo-dark.svg">
    <img src="assets/logo.svg" alt="crowsnest" height="36">
  </picture>
</h1>

[![License: MIT](https://img.shields.io/badge/license-MIT-blue.svg)](LICENSE)

**Everything that keeps a domain alive, in one place.** Registration, DNS,
certificates, hosting, uptime, incidents and status pages. Self-hosted, open
source, one Go binary and one Postgres database.

Crowsnest is under active development. Core monitoring, scoped custom
events and embedded Prometheus-compatible metrics are available from
`main`. Hosts is a development candidate, not a supported install yet.
See the [roadmap](ROADMAP.md) for release gates and the
[install guide](docs/install.md) for available deployment paths.
Contributors and coding agents should start with the [handoff](HANDOFF.md),
then use the [execution guide](docs/completion-plan.md),
[later phases](docs/phases.md) and
[project map](docs/project-map.md).

**Where it is going:** one self-hosted lookout for everything you run, from
the registry to the rage click. crowsnest is growing from a domain and uptime
monitor (v1.0) into a monitoring platform that replaces beszel, Prometheus,
Grafana, Sentry, Maple, the telemetry slice of Loglane and PostHog for small
teams, speaking their protocols so moving in means changing an endpoint.
Read [docs/vision.md](docs/vision.md).

## Product preview

These are reference captures of `web/` from the mock/sample stage, not
screenshots of a deployed instance or the older `preview/` sketch. The
Metrics screen now uses the real API when enabled.

![Pennant Metrics dashboard, desktop dark, sample data](docs/images/pennant-metrics-desktop-dark.png)

![Pennant public status page, mobile light, mock data](docs/images/pennant-status-mobile-light.png)

## Why

Domain tools know everything about a domain and nothing about whether the site
answers. Uptime tools know whether it answers and nothing about the domain that
is about to expire under it. crowsnest is both, with one calendar of
everything that runs out:

- **Domain intelligence** - RDAP/WHOIS registration, DNS records, TLS chain,
  hosting and geolocation, HTTP headers, SEO and social previews, provider
  detection (registrar, DNS, host, email, CA).
- **Change and expiry alerts** - registrar, nameserver, certificate and
  record changes, confirmed before they alert; domain and certificate expiry
  thresholds.
- **Uptime** - HTTP/S, keyword, JSON, TCP, ping, DNS, TLS, push heartbeats,
  later databases, gRPC and more; incidents that open and close themselves.
- **Status pages** - public pages on your own domain, badges, maintenance
  windows.
- **Calendar** - domain expiry, certificate expiry, maintenance and incidents
  on one calendar, with an ICS feed.
- **Notifications** - email over SMTP, signed webhooks, Slack, Discord,
  Microsoft Teams, Telegram, Matrix, ntfy, Gotify and Pushover, with quiet hours.

## Platform plan

| Area | Phase | Availability |
|---|---|---|
| Domains, checks, status pages, Core alerts and incidents | Core | On `main`; accessibility and provider carry-over remain open |
| Workspaces, projects, shell and custom events | v1.1 | Foundations on `main`; phase exit open |
| Metrics (PromQL, remote write, OTLP/HTTP metrics) | v1.2 | On `main`; real-install and runtime discovery gates open |
| Hosts and containers (crowsnest agent) | v1.3 | Partial on candidate branch; not ready to deploy |
| Errors, Dashboards, Inbox | v1.4-v1.6 | Sample screens; Sentry ingest, Grafana import and customer workflows planned |
| Traces and logs, unified alerting, on-call and Sightline | v2.0-v2.1 | Planned; includes a first-class service map and identity-rich trace UI |
| Product analytics and replays | v2.2 | Sample screens; separate from live custom-events capture |
| Optional flags, scale and stability | v2.3-v3.0 | Planned |

Details: [docs/platform/](docs/platform/), the brand and UI direction in
[docs/design/system.md](docs/design/system.md). The Loglane competitor
review in [docs/analysis.md](docs/analysis.md#loglane-coreplanelabsloglane)
sets the v2.0 service-map and trace-readability bar while rejecting its
Cloudflare-only runtime and noncommercial licence.

## What it builds on

crowsnest rewrites the best parts of three MIT projects into one Go + React
codebase. Credits and terms are in [NOTICE](NOTICE).

| Source | What crowsnest takes |
|---|---|
| [domainstack.io](https://github.com/jakejarvis/domainstack.io) | The UI and the domain report, change detection and expiry rules |
| [Uptime Kuma](https://github.com/louislam/uptime-kuma) | The breadth of monitor types and notification providers |
| [Dvorinka/beszel](https://github.com/Dvorinka/beszel) | Go checkers, WHOIS/RDAP lookup, incidents, status pages, calendar |

The full analysis is in [docs/analysis.md](docs/analysis.md).

## Stack

Go + Gin + pgx/v5 + goose + slog, PostgreSQL, React 19 + Vite + Tailwind v4 +
shadcn/ui, OpenAPI-first. The dashboard is embedded in the binary. See
[docs/architecture.md](docs/architecture.md).

## Organisation accounts

The first-run setup creates the owner. In **Settings > Users**, the owner can
create, change, and remove admin and viewer accounts. Changing a user's role
ends their active sessions and revokes their API keys. Viewers can sign in to
read the dashboard.

## Regional probes

Set the same random `CROWSNEST_PROBE_TOKEN` of at least 32 characters on
the Crowsnest server and each trusted probe. Run the server with its
scheduler enabled. On each probe, set:

| Variable | Example |
|---|---|
| `CROWSNEST_PROBE_SERVER` | `https://monitor.example.com` |
| `CROWSNEST_PROBE_REGION` | `eu-west` |
| `CROWSNEST_PROBE_NAME` | `eu-west-1` (defaults to the region) |

Run `crowsnest agent --checks-only` (or its alias `crowsnest probe`) on the
remote machine. It needs no database and uses the existing probe API for
assignment and quorum. Remote connections use TLS and the HTTPS reverse proxy
must pass WebSocket upgrades.
A probe has the same private-target policy and optional connection profiles
as a worker. Set those on the probe for monitors that need them.

In **Settings > Probes**, check that the probes are connected. Assign region
labels when adding a monitor or in **Regional checks** on its detail page.
The server sends each round to one probe per assigned region. The minimum
report count and the failure quorum control when those results can change
the monitor's status. Recovery requires enough non-failing votes that the
missing regions could no longer meet the failure quorum. An inconclusive
round leaves the previous status and incident in place. Regional checks
are dispatched by the server that holds the probe connections.

## Database monitors

Create a PostgreSQL, MySQL, or Redis monitor and enter an uppercase connection
profile such as `APP`. Set the matching variable in the environment of the
process running the check. The dashboard and API store the profile name.

| Variable for profile `APP` | Example value |
|---|---|
| `CROWSNEST_MONITOR_POSTGRES_APP` | `postgres://monitor:PASSWORD@db.example.com:5432/app?sslmode=verify-full` |
| `CROWSNEST_MONITOR_MYSQL_APP` | `monitor:PASSWORD@tcp(db.example.com:3306)/app?tls=true` |
| `CROWSNEST_MONITOR_REDIS_APP` | `rediss://monitor:PASSWORD@cache.example.com:6379/0` |

Use a dedicated monitoring account. For targets on a private network, set
`CROWSNEST_ALLOW_PRIVATE_TARGETS=true` on a worker you trust to monitor that
network. If using Docker Compose, pass the profile variables into the
container environment.

## gRPC and MQTT monitors

For gRPC health, enter a target such as `grpcs://api.example.com:443`. Append
a service name, for example `/example.Api`, to check that service's health.
Use `grpc://` on a trusted network when the endpoint uses plaintext. The
default ports are 443 for TLS and 50051 for plaintext.

For MQTT, enter a connection profile such as `BROKER` and set
`CROWSNEST_MONITOR_MQTT_BROKER` on the worker, for example
`mqtts://monitor:PASSWORD@broker.example.com:8883`. The check opens a clean
MQTT 5 session and disconnects without publishing or subscribing. The
`mqtt://` and `mqtts://` schemes default to ports 1883 and 8883, respectively.

## Import, export and metrics

Import an Uptime Kuma backup JSON in **Settings > Import** or with
`POST /api/v1/import/uptime-kuma`. Supported monitor types are mapped to
crowsnest checkers, inactive monitors stay paused, duplicates are skipped,
and the response lists anything that could not be imported. Push monitors
receive new crowsnest push tokens.

The SQLite import commands and their supported records are documented in
the [migration guide](docs/platform/migration.md). Check your binary and
schema revision before following those procedures.

The domains page can export a spreadsheet CSV. `GET /api/v1/export` returns
the machine-readable JSON export; API keys need `domains:read` plus
`monitors:read` for JSON, while CSV needs only `domains:read`. Treat exports
as sensitive: they include domain verification tokens and monitor configs.

`GET /metrics` exposes Prometheus text metrics. It is outside the dashboard
API and requires a bearer API key with the `metrics:read` scope.

## Config as code

Track domains, monitors, notification channels, routing rules and status
pages in YAML and reconcile them with `crowsnest apply`. Secrets stay in environment variables;
`${NAME}` references in the YAML are read from the apply process. Use
`--dry-run` to validate and preview the reconciliation. See
[docs/config-as-code.md](docs/config-as-code.md) and
[examples/crowsnest.yaml](examples/crowsnest.yaml).

## MCP server

`POST /api/v1/mcp` gives an authorized agent MCP access to domain reports,
monitor state, incidents and status pages. Create an API key with `mcp:read` for
read-only inventory, or the opt-in `mcp:write` scope for the small audited
safe-write allowlist; request both for combined access. See
[docs/mcp.md](docs/mcp.md).

## Hosting geolocation

Set `CROWSNEST_MMDB_ASN` and `CROWSNEST_MMDB_CITY` to local ASN and city
MMDB files. In a container, mount the files read-only and use their paths
inside the container. Refresh a domain to populate its hosting report.
The map uses a bundled basemap and approximate IP locations from the city
database.

## Homepage screenshots

To enable capture, run crowsnest as a non-root user on a host with sandboxed
Chromium and set `CROWSNEST_CHROMIUM_PATH` to the browser executable. The
default container image runs with capture disabled. Existing images remain
viewable with capture disabled. The domain report captures HTTPS homepages on
port 443, and PNGs are included in PostgreSQL backups.

## Docs

| Doc | What |
|---|---|
| [docs/README.md](docs/README.md) | Index of every doc |
| [docs/vision.md](docs/vision.md) | What crowsnest becomes and why |
| [ROADMAP.md](ROADMAP.md) | What ships in which release and what to work on next |
| [Project map](docs/project-map.md) | Runtime paths, files and tests by feature |
| [Development](docs/development.md) | Local setup and verification |
| [Handoff](HANDOFF.md) | Current integration and work continuation |
| [docs/platform/architecture.md](docs/platform/architecture.md) | Platform roles, stores, ingest, alerting, Sightline |
| [docs/platform/modules.md](docs/platform/modules.md) | Every product area: scope, screens, MVP |
| [docs/platform/ingest.md](docs/platform/ingest.md) | Sentry, OTLP, Prometheus, PostHog, Loki, agent endpoints |
| [docs/platform/migration.md](docs/platform/migration.md) | Moving from each replaced tool |
| [docs/design/system.md](docs/design/system.md) | Brand, tokens, type, components |
| [Installation](docs/install.md) | Release binaries, systemd, Docker Compose, and Helm |
| [API versions and compatibility](docs/api-versioning.md) | HTTP contract, deprecation, and upgrades |
| [Backup and restore](docs/backup-restore.md) | Back up PostgreSQL and verify a recovery |
| [MCP server](docs/mcp.md) | Agent reads and scoped safe writes over streamable HTTP |
| [Config as code](docs/config-as-code.md) | YAML reconciliation with `crowsnest apply` |
| [docs/analysis.md](docs/analysis.md) | Source and competitor analysis |
| [docs/architecture.md](docs/architecture.md) | Core (v1.0) binary layout, data model, scheduler, probes |
| [docs/porting.md](docs/porting.md) | Source files to port, where they land, licence matrix |
| [AGENTS.md](AGENTS.md) / [PROMPT.md](PROMPT.md) | Rules for agents working in this repo |

## License

[MIT](LICENSE). Portions are derived from MIT-licensed projects; see [NOTICE](NOTICE).

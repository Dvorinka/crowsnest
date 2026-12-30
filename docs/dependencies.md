# External dependencies and outbound connections

Crowsnest is self-hosted. The default install needs one thing outside its own
binary and embedded dashboard: PostgreSQL. Everything else is optional and can
be left off. This page lists what each external dependency is for, whether it
is required, what data leaves the server, what happens when it is unavailable,
and how to turn it off or replace it.

## Required

| Dependency | Version | Data and purpose | When it is down | Replace or disable |
|---|---|---|---|---|
| PostgreSQL | 16 (earlier 14+ may work but is not tested) | Control plane: users, workspaces, projects, domains, monitors, incidents, issues, inbox, dashboards, config, jobs, audit, and the default telemetry store (logs, traces, product events, persons, sessions and analytics). Connection string is `DATABASE_URL`. | Crowsnest cannot start; `/readyz` reports not ready. | Use any compatible managed Postgres. There is no SQLite or embedded fallback. |

No telemetry is sent to the project maintainers. The embedded TSDB, web server
and dashboard need no other service.

## Optional platform components

| Dependency | Enable / configure | Data that leaves or crosses the boundary | When it is down | Turn off / replace |
|---|---|---|---|---|
| ClickHouse (optional high-volume telemetry) | `CROWSNEST_CLICKHOUSE_URL`, optional read-only `CROWSNEST_CLICKHOUSE_READ_URL` | When set, traces, logs, product analytics events, persons and the replay session index are written to ClickHouse instead of PostgreSQL. The SQL console sends operator queries to it. | The telemetry store (backend `clickhouse`) reports unavailable: traces, logs, analytics, sessions and query rules report `503 telemetry_unavailable` or drop ingest with a reason; `/api/v1/telemetry/status` shows the error. Core monitoring continues. | Leave the URL unset: PostgreSQL stores telemetry by default (see [telemetry store](telemetry-store.md) for measured limits). Remove the URL to fall back to PostgreSQL. Use any ClickHouse 24.8-compatible server. |
| S3-compatible blob storage | `CROWSNEST_BLOB_URL=s3://ACCESS:SECRET@HOST/BUCKET?region=...&path_style=1&insecure=0` | Replay chunks, Sentry source-map chunks and artifact bundles, and Sentry attachments are stored in the bucket. | Uploads and downloads of those blobs fail with `503` or `404`; other modules continue. | Leave unset for local disk under `CROWSNEST_DATA_DIR` (default). Any S3-compatible service (MinIO, R2, AWS S3) works. |
| Chromium (optional) | `CROWSNEST_CHROMIUM_PATH` | Headless Chromium visits the operator-requested domain to capture homepage screenshots, and runs `browser` monitors through the safenet proxy (reports status, title and optional rendered keyword). | Screenshot capture stays disabled and browser monitors fail with a clear setup reason; other domain sections and check types continue. | Leave unset to disable screenshots and browser checks. |
| MaxMind MMDB | `CROWSNEST_MMDB_ASN`, `CROWSNEST_MMDB_CITY` | Local lookup files map resolved IPs to ASN, city and coordinates. No network call leaves the process. | Hosting map shows IPs and provider names without geolocation. | Leave unset. Supply your own GeoLite2-compatible files. |
| Docker or Podman socket | Agent `CROWSNEST_DOCKER_SOCKET` or `CROWSNEST_AGENT_LOG_DOCKER=true` | The host agent reads local container stats/logs from the socket; the server receives aggregates over the agent WebSocket. | Agent runs without container metrics/logs. | Leave unset; host metrics still collect. |
| OIDC identity provider | `OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` | Browser redirects to the issuer for login and exchanges an authorization code for an ID token. Local email/password login remains available. | OIDC sign-in fails; local accounts keep working unless the workspace relies on OIDC. | Leave all three unset to use local auth only. |
| SMTP | `SMTP_URL` | Email notifications and configured reply emails leave through the configured relay. | Notification delivery retries and records the failure; other channels still deliver. | Leave unset to disable email. |
| IMAP inbox | `CROWSNEST_INBOX_IMAP_URL` | Optional poll reads customer email from the configured mailbox for Inbox. | Mail polling stops and logs the error; the email webhook and snippet intake still work. | Leave unset (off by default). |
| Shared probe token | `CROWSNEST_PROBE_TOKEN` | Regional probe nodes connect outbound to the server. | Regional checks fail to report; local checks still run. | Leave unset if you do not run regional probes. |

## Optional outbound features

These connections are made only when the feature is configured and used.

| Feature | Destination and configuration | Data that leaves | When unavailable | Switch or replacement |
|---|---|---|---|---|
| Domain intelligence: Certificate Transparency | `https://crt.sh` | The registrable domain name is sent as a query. | Subdomain discovery records `source unavailable: crt.sh ...` and still returns DNS results. | Set `CROWSNEST_CRTSH_ENABLED=false` to skip crt.sh; DNS brute-force and WHOIS still run. |
| Domain intelligence: RDAP | IANA bootstrap `https://data.iana.org/rdap/dns.json` and registry RDAP endpoints | The registrable domain name is sent to IANA and the authoritative registry RDAP server. | Falls back to WHOIS; if both are unavailable the registration snapshot shows `registration source unavailable` rather than empty data. | Set `CROWSNEST_RDAP_ENABLED=false` to skip RDAP and use WHOIS only. |
| Domain intelligence: WHOIS | Registry WHOIS server on TCP port 43 | The registrable domain name is sent to the registry WHOIS server. | Registration snapshot shows the combined source-unavailable error. | No separate switch; RDAP fallback covers the normal path. |
| Domain and uptime checks | User-entered domains, URLs, ports, DNS names and SNMP/database targets | The target receives normal HTTP, TLS, DNS, TCP, ICMP, SMTP, database, gRPC or MQTT probes from the server or regional probes. | The check is recorded as failed/timeout and follows retries and quorum. | Remove the monitor/domain. `CROWSNEST_ALLOW_PRIVATE_TARGETS` controls private destinations through safenet. |
| DNS resolver | `CROWSNEST_DNS_RESOLVER` (default `1.1.1.1:53`) | DNS queries for monitored names and discovery. | DNS checks fail; other monitor types continue. | Point at your recursive resolver. |
| Prometheus scrape targets | Monitor/target configuration | HTTP scrapes of configured exporters. File and Docker discovery stay disabled until allow-listed through `CROWSNEST_SCRAPE_FILE_SD_ROOTS` and `CROWSNEST_SCRAPE_DOCKER_SD_SOCKETS`. | Targets show scrape errors in Targets/Cardinality. | Remove targets or disable the Metrics module. |
| Cloudflare CLI | `CLOUDFLARE_API_TOKEN` with `crowsnest cf` | Domain names and selected DNS records are sent to the Cloudflare API to mirror records. | The command exits with the API error; nothing changes locally. | Do not run `crowsnest cf`; leave the token unset. |
| Notification channels: Telegram | Channel target and bot token in channel settings | Alert text and links go to the Telegram Bot API. | Delivery retries and records failure in the outbox. | Delete or disable the channel. |
| Pushover | Channel target and app token in channel settings | Alert text goes to the Pushover API. | Delivery retries and records failure. | Delete or disable the channel. |
| ntfy | Channel target URL | Alert text goes to the configured ntfy server. | Delivery retries and records failure. | Delete or disable the channel. |
| Slack, Discord, Microsoft Teams | Channel webhook URL | Alert text goes to the configured webhook. | Delivery retries and records failure. | Delete or disable the channel. |
| Mattermost, Google Chat | Incoming webhook URL in channel settings | Alert text (`{"text": "..."}`) goes to the Mattermost or Google Chat webhook. | Delivery retries and records failure. | Delete or disable the channel. |
| Generic webhooks, Matrix, Gotify, Herald, Web Push | Channel settings; Web Push uses VAPID keys and the browser's push service | Alert text and links, or a browser push payload, go to the configured endpoint/service. | Delivery retries and records failure. | Delete or disable the channel. |
| Salesforce/Inbox email reply | Configured reply target SMTP/IMAP or webhook | The customer reply body leaves through the configured target. | Reply stays in the outbox and can be retried. | Do not configure reply targets. |

## Mobile push via ntfy/Gotify; SMS/voice not built in

For alerts that reach a phone, use the built-in `ntfy` or `gotify` webhook
providers with the ntfy or Gotify mobile app, or Web Push in a supported
browser. Crowsnest does not ship SMS or voice calling and has no native mobile
app; those stay out of Core by design (no per-call billing or telephony
dependency). A generic signed webhook or Mattermost/Google Chat webhook covers
other chat apps.

## Build and CI dependencies

Builds use the Go toolchain from `go.mod`, Node 24 and pnpm 12.26.0 for the
dashboard, Docker for image and Compose workflows, and Helm 4 for chart
validation. CI also pulls Postgres 16, ClickHouse 24.8 and the pinned Sentry,
PostHog and Segment SDK packages for contract tests. None of these are runtime
requirements for the released binary.

## Inbound protocols

Sentry envelopes, OTLP/HTTP traces and logs, Prometheus remote write, Loki push,
syslog, PostHog/Segment/custom events, agent WebSockets and customer reports
are inbound receivers. They do not initiate outbound traffic. See
[ingest protocols](platform/ingest.md).

## CLI and MCP clients

The CLI and MCP server need no additional service: they talk to the same
Postgres-backed API. `crowsnest mcp install` writes only local client config
under the user's home directory (`~/.claude.json`, `~/.codex/config.toml`,
`~/.cursor/mcp.json`, `~/.config/opencode/opencode.json` or the editor's
`mcp.json`) with mode 0600. `crowsnest mcp stdio` bridges local stdio to the
server over HTTP using the stored profile or `CROWSNEST_TOKEN`; no hosted
broker or third-party MCP service is involved.

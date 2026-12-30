# Architecture

This describes the Postgres Core. Use the [project map](project-map.md) for
runtime paths in the current checkout, [tenancy](platform/tenancy.md) for
table scope and [platform architecture](platform/architecture.md) for
future roles, stores, ingest, alerting and Sightline.

## Shape

```mermaid
flowchart LR
  subgraph bin["crowsnest (one Go binary)"]
    api["API (Gin, OpenAPI)"] --- web["React SPA (embedded)"]
    sched["scheduler + Postgres job queue"] --> intel["domain intel: RDAP/WHOIS, DNS, TLS, hosting, headers, SEO, providers"]
    sched --> chk["checkers: http, keyword, json, tcp, ping, dns, tls, push..."]
    intel --> track["snapshots, change detection, expiry thresholds"]
    chk --> eval["state machine: up/down/degraded, retries, incidents"]
    track --> notify["notify: email, webhook, Slack, Discord, Telegram, ntfy, Matrix and other configured channels"]
    eval --> notify
  end
  bin --> pg[("PostgreSQL")]
  probe["crowsnest probe (remote region)"] -- "outbound WebSocket" --> api
  public["public status pages, badges, ICS"] --> api
```

The binary exposes these commands.

| Command | Runs |
|---|---|
| `crowsnest serve` | API, dashboard, status pages, embedded TSDB owner, and worker loops (unless `--no-worker`) |
| `crowsnest ingest` | Standalone ingest receiver role (events, webhooks, Sentry, and remote-mode metrics) |
| `crowsnest worker` | Scheduler and job workers only; run several for scale |
| `crowsnest agent` | Host and container agent with outbound CBOR WebSocket transport (`CROWSNEST_SERVER`, per-host `CROWSNEST_AGENT_TOKEN`) |
| `crowsnest agent --checks-only` | Remote check runner (alias `crowsnest probe`); uses the probe API and needs no database |
| `crowsnest migrate up\|down\|status` | Embedded goose schema migrations |
| `crowsnest apply [--dry-run] [--project ID] FILE` | YAML reconciliation into the selected project (default `proj_default`) |
| `crowsnest mark deploy --version V [--project ID]` | Deploy change marker in the selected project (default `proj_default`) |
| `crowsnest import uptime-kuma\|beszel --sqlite FILE [--dry-run] [--project ID]` | Supported SQLite import paths scoped to the selected project |
| `crowsnest import prometheus --rules\|--scrape\|--alertmanager FILE [--dry-run] [--project ID]` | Prometheus rules, scrape targets, and Alertmanager receivers scoped to the selected project |
| `crowsnest cf zones\|records\|sync\|sync-all\|setup [--dry-run]` | Publish detected DNS to Cloudflare (`CLOUDFLARE_API_TOKEN`, optional `CLOUDFLARE_API_URL`). Refuses active zones and never overwrites one of several same-name/type records. |
| `crowsnest config check` | Validate environment settings without connecting to PostgreSQL |
| `crowsnest version` | Print the build version |

## Backend

- **Go + Gin**, `pgx/v5` with handwritten queries in `internal/store`,
  `goose` migrations embedded in the binary, `slog` JSON logs.
- **Job queue on Postgres.** A `jobs` table polled with
  `FOR UPDATE SKIP LOCKED`; `LISTEN/NOTIFY` wakes idle workers. No Redis.
  Workers are stateless, so any number can run.
- **Scheduler.** Each domain section and each monitor has a `next_run_at`.
  The scheduler enqueues due work with jitter so checks do not stampede.
  Domain sections run on their own cadence (registration daily, DNS and TLS
  every 6 h, headers daily); monitors on their interval.
- **Safe outbound network.** Every request to a user-supplied host goes
  through `internal/safenet`: resolve, reject private/loopback/link-local/
  metadata ranges (unless allowed by `CROWSNEST_ALLOW_PRIVATE_TARGETS`), dial
  the checked IP, cap redirects, body size and time.
- **Auth.** First-run owner setup; email + password (argon2id); HTTP-only
  cookie sessions for the dashboard; scoped API keys for automation. Roles:
  owner, admin, viewer. Optional OIDC login with local password fallback.
- **MCP.** `POST /api/v1/mcp` is a stateless streamable-HTTP Model Context
  Protocol endpoint behind independent `mcp:read` and opt-in `mcp:write` API-key
  scopes. It exposes read-only inventory and a small allowlist of audited writes;
  monitor configs, raw check details and verification tokens remain withheld.

## Core data model

The diagram shows the original entities. The
[tenancy migration inventory](platform/tenancy.md#migration-from-v10) covers
scope columns and related tables. [Custom events](platform/telemetry.md)
describes the separate `app_events` table.

```mermaid
erDiagram
  users ||--o{ sessions : has
  users ||--o{ api_keys : owns
  domains ||--o{ domain_snapshots : "has per section"
  domains ||--o{ domain_changes : records
  domains ||--o{ monitors : "may own"
  monitors ||--o{ check_results : produces
  monitors ||--o{ incidents : opens
  notification_channels ||--o{ notification_rules : "targeted by"
  notifications }o--|| notification_channels : "sent via"
```

| Table | Notes |
|---|---|
| `domains` | ASCII (punycode) and Unicode name, registrable domain, tags, verification token and method, `verified_at`, `archived_at`, per-domain threshold overrides |
| `domain_snapshots` | `(domain_id, section)` latest row plus history: `data jsonb`, `hash`, `fetched_at`, `error`. Sections: `registration`, `dns`, `tls`, `hosting`, `headers`, `seo` |
| `domain_changes` | Field-level diffs between confirmed snapshots: `section`, `path`, `before`, `after`, `first_seen_at`, `confirmed_at` |
| `monitors` | Type, target, interval, timeout, retries, type-specific `config jsonb`, optional `domain_id` |
| `check_results` | Raw results with retention, plus per-day `check_rollups` |
| `incidents` | Auto and manual; `started_at`, `resolved_at`, timeline entries |
| `maintenance_windows` | One-off or RRULE; suppress alerts, show on calendar and status pages |
| `notification_channels`, `notification_rules`, `notifications` | Channel config, routing, and an outbox for retries |
| `jobs`, `events` | Queue; append-only audit log |

Calendar entries are not stored. They are a query over registration expiry,
certificate `not_after`, maintenance windows and incidents, shared by the
calendar view and the ICS feed.

## Domain intelligence

- **Registration:** RDAP first, using the IANA bootstrap files (cached,
  refreshed weekly). WHOIS over port 43 as fallback, following registrar
  referrals, with per-server rate limits. Raw responses kept for the raw data
  dialog.
- **DNS:** direct queries (`miekg/dns`) to a configurable resolver, not the
  OS resolver, so results are consistent; DNSSEC via the AD bit and DS lookup.
- **TLS:** handshake with SNI, full chain, no verification bypass in the
  stored verdict.
- **Hosting:** IP to ASN and country/city from local mmdb files (DB-IP Lite
  by default, GeoLite2 if the operator supplies a key).
- **Providers:** an embedded YAML catalog of registrars, DNS hosts, web hosts,
  email providers and CAs with match rules (nameserver suffixes, MX hosts, IP
  ranges, header fingerprints, issuer names). Operators can extend it.
- **Change detection:** a new snapshot whose hash differs is held as
  *pending*; the change is confirmed and alerted only when the next fetch
  matches it. Noisy fields (TTLs, rotating TXT tokens) are excluded per section.

## Notification routing

Notification channels subscribe to event types. Optional rules can then select
which subscribed channel receives a matching event. Rules are additive and
unordered: `all` matches the event type, `tag` matches tags on the event's
domain (including the domain linked to a monitor), and `domain` or `monitor`
match one object ID. When at least one enabled rule matches, only channels
selected by matching rules are eligible; duplicate channel selections are
deduplicated. When no enabled rule matches, delivery falls back to the legacy
broadcast to every subscribed channel so adding unrelated rules cannot silence
alerts. Maintenance windows suppress these notifications without suppressing
monitor state or incident history.

## Frontend

React 19 + Vite + TypeScript strict + Tailwind v4 + shadcn/ui (Base UI),
TanStack Query and Router, `openapi-fetch` client generated from the spec.
Built into `web/dist` and embedded with `embed.FS`; the API catch-all serves
it with SPA fallback. Hosting maps render original crowsnest dark/light SVG
basemaps with markers placed from the local GeoIP database; no tile service or
third-party geodata is required.

## Self-hosted architecture choices

| Typical hosted stack | crowsnest implementation |
|---|---|
| Managed blob storage | Local disk under `CROWSNEST_DATA_DIR`, or S3-compatible storage via an `s3://` blob URL (`internal/blobstore`) |
| Managed edge config | Embedded provider catalog YAML + settings table |
| Workflow SaaS / external cron | Go scheduler + Postgres queue |
| Managed Redis | Postgres (rate limits in memory per process) |
| Email API | SMTP (built in); optional Herald adapter (off by default, requires operator provider setup) |
| Billing SaaS | Not included |
| Hosted map tiles | Bundled original crowsnest dark/light SVG basemaps with markers from the local GeoIP database |
| IP intelligence SaaS | Local mmdb (DB-IP Lite / GeoLite2 if the operator supplies a key) |
| Logo API | Fetched favicons + bundled Simple Icons for known providers |
| AI gateway | Not in core; optional OpenAI-compatible endpoint later |
| Product analytics SaaS | None; optional OTel traces and Prometheus metrics |

## Configuration

Process configuration and secrets come from the environment. Domains,
monitors, notification channels, routing rules and status pages can additionally
be managed as YAML with `crowsnest apply` (see `docs/config-as-code.md`). Agents can read
inventory through the authenticated MCP endpoint (`docs/mcp.md`); only the
explicitly scoped, audited safe-write tools described there are exposed. Initial
environment set:

| Variable | Default |
|---|---|
| `DATABASE_URL` | required |
| `CROWSNEST_ADDR` | `:8080` |
| `CROWSNEST_PUBLIC_URL` | required for links in emails, ICS and status pages |
| `CROWSNEST_SECRET_KEY` | required; encrypts channel secrets, signs tokens |
| `CROWSNEST_DATA_DIR` | `./data` |
| `CROWSNEST_DNS_RESOLVER` | `1.1.1.1:53` |
| `CROWSNEST_ALLOW_PRIVATE_TARGETS` | `false` |
| `SMTP_URL` | unset (email channel disabled) |

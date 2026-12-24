# Analysis

What exists, what each project does well, and the gap crowsnest fills.
Sources were cloned and read in December 2026: `jakejarvis/domainstack.io`,
`Dvorinka/beszel` (fork of `henrygd/beszel`), `louislam/uptime-kuma` (v2/v3
line), and `Dvorinka/herald` for build conventions. Others are from their
public docs. Use this document for product and reuse context, the
[project map](project-map.md) for running code and the [roadmap](../ROADMAP.md)
for delivery status.

## domainstack.io

Next.js 16, tRPC, Drizzle + Postgres, Better Auth, Vercel Blob / Edge Config
/ AI Gateway / Workflows. MIT, Jake Jarvis.

**Best in class**

- The UI. Neutral shadcn look, Geist, tabular numbers, dense but calm. Every
  section has a skeleton, an empty state and an error state.
- Domain report sections: registration (with raw RDAP/WHOIS dialog), DNS,
  hosting with a map, certificates, HTTP headers, SEO with social previews,
  screenshot.
- Dashboard: grid/table toggle, filter dropdowns and chips, search, sort,
  bulk actions, health badges, provider cells with tooltips, hotkeys,
  archived list.
- Tracking: ownership verification (DNS TXT, HTML file, meta tag), change
  detection with two-observation confirmation, expiry thresholds (domain
  30/14/7/1 days, certificate 14/7/3/1 days), ICS calendar feed, in-app
  notifications popover.

**Limits for us**

- Bound to Vercel and several SaaS APIs (Blob, Edge Config, AI Gateway,
  Workflows, Upstash, Resend, Polar, CARTO, Logo.dev, IPLocate, PostHog).
- SaaS shape: tiers, quotas, upgrade banners, billing.
- No uptime checks, no incidents, no status pages; alerts are in-app and email only.

## Dvorinka/beszel (fork)

Go + PocketBase hub, React SPA. Upstream is a server-metrics tool; the fork
added domain and website monitoring.

**Worth porting**

- Checkers: HTTP/S, TCP, ping, DNS, keyword, JSON query, WebSocket, MySQL, SMTP.
- WHOIS/RDAP lookup (~1,800 lines of hard-won registry quirks), subdomain
  discovery, provider detection.
- Incidents, maintenance windows, status pages, badges, push heartbeats,
  PageSpeed, expiry map, calendar view.
- Notifications: email, webhook, Slack, Discord, Telegram, Pushover, Gotify,
  Web Push; quiet hours; thresholds. MCP server, CSV export.

**Leave behind**

- PocketBase coupling (collections, hooks, auth).
- The server-metrics agent product mixed into the same app.
- A flat, denormalised domain model (records stored as string arrays on the
  domain row) and several unfinished plan documents.

## Uptime Kuma

Node, Vue, SQLite/MariaDB, Socket.IO. MIT, Louis Lam. ~25 monitor types
(HTTP, keyword, JSON query, TCP, ping, DNS, push, Docker, gRPC, MQTT, Redis,
Postgres, MySQL, MongoDB, SQL Server, RADIUS, SNMP, real browser, group...),
over 100 notification providers, status pages, maintenance, badges.

**Takeaways:** the coverage list to grow into, and monitor option semantics
users already know (retries, resend interval, accepted codes, upside-down
mode). **Weak spots:** single user, socket-only internal API, no multi-region,
no domain intelligence, dated UI.

## Others

| Project | Learn from | Avoid |
|---|---|---|
| Gatus | Config as code, condition expressions (`[STATUS] == 200 && [RESPONSE_TIME] < 300`) | No dashboard editing |
| OpenStatus | Multi-region checks, status page polish | Hosted-first architecture |
| Upptime | Zero-infra status pages from history | GitHub Actions as a scheduler |
| OneUptime | Incident and on-call breadth | Size and operational weight |
| Better Stack | Incident timeline and escalation UX | Closed SaaS |

## Feature matrix

| | domainstack | beszel fork | Uptime Kuma | crowsnest target |
|---|---|---|---|---|
| Self-host without SaaS | no | yes | yes | yes |
| Registration / WHOIS / RDAP | yes | yes | no | v0.1 |
| DNS, TLS, hosting, headers report | yes | partial | no | v0.1 |
| Change detection | yes | partial | no | v0.1 |
| Expiry calendar + ICS | ICS | calendar | no | v0.1 |
| Uptime checks | no | yes | yes | v0.2 |
| Incidents | no | yes | no | v0.2 |
| Status pages | no | yes | yes | v0.3 |
| Multi-region | no | no | no | v0.4 |
| Multi-user + roles | yes (SaaS) | PocketBase | no | v0.1 |
| Public REST API | tRPC | PocketBase | no | v0.1 |
| Modern UI | best | good | dated | domainstack-grade |

## Platform sources (December 2026)

Read for the platform plan in `docs/vision.md`. Facts come from each
project's repository and public docs; licences are summarised in
`docs/porting.md`.

### Maple (MapleTechLabs/maple)

TypeScript on Bun with Effect, ClickHouse for telemetry, Postgres for
metadata, OTLP over HTTP on `:4318`. Several services in production; a
single `maple start` for local use. Alerting runs from a cron worker.
FSL-1.1-ALv2.

- **Learn from:** OTel-native from day one, ClickHouse layout for spans and
  logs, a fast local mode, service-centric navigation.
- **Leave:** several runtimes and services to operate; licence excludes
  competing use, so behaviour reference only.

### Loglane (coreplanelabs/loglane)

TypeScript on Bun with a Vue/Nuxt UI, running as Cloudflare Workers over
D1, Durable Objects, R2 with Apache Iceberg tables and Analytics Engine.
Ingest is OTLP/HTTP, OTLP/gRPC or JSON. Reviewed 2026-12-23 at `7d3fb2e`.
Sources: [site](https://loglane.dev/),
[trace screenshot](https://loglane.dev/screens/dark/trace.webp),
[service-map screenshot](https://loglane.dev/screens/dark/map.webp) and
[repository](https://github.com/coreplanelabs/loglane). PolyForm
Noncommercial 1.0.0 permits noncommercial purposes; commercial use needs a
separate licence. It is source-available, not OSI open source, and nothing
may be ported.

**What it does well.**

- **Service map.** Nodes cover services plus databases, queues, RPC
  services and external HTTP hosts. Parent and child spans are joined
  inside each trace to make service-to-service edges; client and producer
  spans that do not reach another service become dependency edges. Service
  node totals are exact when the services query covers them, while edges
  and dependency-node totals come from a bounded newest-span sample (20,000
  spans by default, 25,000 maximum) and the UI says when the sample is
  truncated. Nodes carry throughput, error rate, p90, sparklines, language
  and product marks. Health is healthy up to 1% errors, degraded up to 5%,
  and error above, shown as failing. Edge width follows traffic,
  neighbourhood focus dims unrelated paths, and the visible graph can be
  shared or exported as JSON or PNG.
- **Trace readability.** A span identity layer turns OTel semantic
  attributes into a product, framework or language logo, a short operation,
  the target and one detail line. Examples: SQL operation, table and query
  excerpt; messaging operation and destination; RPC method and service;
  GenAI provider and model; known API host logos. Waterfalls expose self
  time; a per-service diagram merges repeated sibling calls.
- **Investigation workflow.** One event model for logs, traces and metrics,
  full-text and structured queries, heatmaps with outlier comparison, log
  patterns, deploy markers, frozen snapshots and public dashboard embeds.
- **Alerting.** Threshold rules and cron heartbeats notify Slack, Discord,
  email or a webhook; one Durable Object per alert owns its schedule.
- **Agent surface.** MCP covers the whole API, is read-only by default, has
  separate ingest tokens and API keys, and ships agent onboarding prompts
  and skills.
- **Data controls.** Secret scrubbing and ingest rules before storage,
  hashed tokens, audit trail and retention jobs.

**Where it does not fit crowsnest users.**

- "Self-hosted" means the user's own Cloudflare account on Workers Paid
  with R2 and a domain, not a local one-binary install; core storage and
  execution depend on proprietary Cloudflare services.
- The licence excludes commercial use without a separate agreement. That
  conflicts with crowsnest's MIT, run-anywhere posture.
- It covers telemetry observability, not the wider lookout: no domain
  intelligence, general uptime checks, status pages, host and container
  agent, product analytics, session replay, support inbox or on-call.
  Heartbeats cover cron only.
- Errors come from OTel span events rather than the Sentry envelope
  protocol; metrics are not PromQL/Prometheus-compatible and Grafana
  migration is absent.
- Analytics Engine is a sampled fast path. That is a valid design, but
  sampled numbers and bounded map edges must be explicitly labelled.

**Decisions taken from the review.**

1. Adopt the service-map and trace-readability bar in v2.0 (`v2.0-4`,
   `v2.0-6`, `v2.0-9`), implemented from OTel semantic conventions and
   crowsnest's entity graph.
2. Do not port Loglane code or its logo package. Build an original mark
   catalog reviewed for licence and trademark status, with text and generic
   fallbacks.
3. Keep the architectural difference: one Go binary plus Postgres for Core,
   optional ClickHouse for high-volume telemetry, no required Cloudflare
   account.
4. Treat the MCP investigation tools, scrubbing, ingest rules, audit trail
   and retention jobs as validation of existing crowsnest plans, not as new
   v2.0 scope.

### Rustrak (rustrak/rustrak)

Rust, SQLite by default or Postgres, accepts the Sentry envelope protocol,
one container. Two-phase ingest: write to disk, then process into the
database. Alerts on new issue, regression and unmute. Server AGPL-3.0,
client MIT.

- **Learn from:** small footprint, disk-first ingest that never blocks the
  SDK, a focused issue model.
- **Leave:** errors only, no link to infrastructure or traces.

### beszel (henrygd/beszel)

Go hub on PocketBase plus a small Go agent. Host and container metrics,
GPUs, temperatures, SMART, simple alerts, multi-user. MIT.

- **Learn from:** the agent (tiny, one binary, sensible defaults), the
  one-command install, how little configuration it needs.
- **Leave:** PocketBase coupling, metrics only, no query language, no
  export to other tools.

### Sentry

Python/Django, Relay (Rust), Snuba over ClickHouse, Kafka, Redis,
Postgres, Symbolicator. Self-hosted install runs dozens of containers.
Server under FSL/BSL; SDKs MIT.

- **Learn from:** the envelope protocol and SDK ecosystem, grouping
  rules, release health, source maps, issue workflow.
- **Leave:** operational weight. The protocol is the asset; the server
  shape is the cost.

### Datadog

Proprietary SaaS. Agent is Apache-2.0.

- **Learn from:** one product across infrastructure, APM, logs, RUM and
  incidents; tags as the join key; service catalog; correlation from any
  graph to the related logs and traces.
- **Leave:** pricing per host, per GB and per span, which is why teams
  self-host.

### Prometheus

Go, Apache-2.0. TSDB, PromQL, pull-based scraping, Alertmanager.

- **Learn from:** PromQL as the lingua franca, remote write as the
  integration point, the exporter ecosystem.
- **Leave:** YAML-only rules and silences for most users; no long-term
  storage or UI beyond the basics.

### Grafana

TypeScript and Go, AGPL-3.0. Dashboards over any data source, alerting,
Loki, Tempo, Mimir, OnCall.

- **Learn from:** panel editor, variables, dashboard JSON as a sharing
  format.
- **Leave:** a separate product per signal, and the AGPL for us.

### PostHog

Python/Django, ClickHouse, Kafka, Redis, plugin server; MIT outside
`ee/`. Product analytics, web analytics, session replay, flags,
experiments, surveys, data warehouse.

- **Learn from:** capture API and SDKs, event and person model, funnels
  and retention UX, rrweb-based replay, `$exception` capture.
- **Leave:** self-hosting is a hobby deployment its docs size for small
  volumes, with the cloud as the recommended path; the breadth beyond
  analytics, replay and flags.

### Platform feature matrix

| | Maple | Rustrak | beszel | Sentry | Datadog | Prometheus | Grafana | PostHog | Loglane | crowsnest (v1.3 / target) |
|---|---|---|---|---|---|---|---|---|---|---|
| Self-host in one process | local mode | yes | hub + agent | no | no | yes | yes | no | no (Cloudflare) | shipped (Core) |
| Domains, TLS, DNS intel | no | no | no | no | no | no | no | no | no | shipped |
| Uptime checks, status pages | no | no | no | crons only | synthetics | blackbox exporter | no | no | heartbeats only | shipped |
| Host and container metrics | no | no | yes | no | yes | exporters | via Prometheus | no | no | shipped (v1.3) |
| PromQL and remote write | no | no | no | no | ingest only | yes | yes | no | no | shipped (v1.2) |
| Dashboards | basic | no | fixed | basic | yes | basic | best | insights | yes | v1.5 |
| Error tracking (Sentry protocol) | no | yes | no | yes | yes | no | no | partial | OTel only | shipped (v1.4 core) |
| Traces (OTLP) | yes | no | no | yes | yes | no | Tempo | no | yes | v2.0 |
| Logs | yes | no | no | partial | yes | no | Loki | no | yes | v2.0 |
| Product analytics | no | no | no | no | RUM | no | no | yes | no | v2.2 |
| Session replay | no | no | no | yes | yes | no | no | yes | no | v2.2 |
| Feature flags | no | no | no | no | yes | no | no | yes | no | v2.3 (optional) |
| On-call and escalation | no | no | no | no | yes | Alertmanager routing | OnCall | no | alerts only | v2.1 |
| Cross-layer correlation | traces and logs | no | no | traces and errors | yes | no | manual | no | telemetry only | v2.1 (Sightline) |
| Licence for us to port | no | no (server) | yes | SDKs only | agent only | yes | no | yes (not `ee/`) | no | - |

## The gap

Loglane validates the demand for agent-first OTel observability and shows
how much readability a service map can carry, but it narrows the problem to
telemetry and trades local control for Cloudflare dependencies and a
noncommercial licence.

No self-hosted tool covers the edge, the machines, the code and the people
using the product on one time axis. Each of the projects above is excellent
at one layer and blind to the others, and running all of them costs six to
eight installs, user lists and alert engines. crowsnest started as the
domain and uptime tool nobody had built; it becomes the one lookout across
every layer, with protocol compatibility so moving in costs an endpoint
change.

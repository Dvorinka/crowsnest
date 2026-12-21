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

| | Maple | Rustrak | beszel | Sentry | Datadog | Prometheus | Grafana | PostHog | crowsnest target |
|---|---|---|---|---|---|---|---|---|---|
| Self-host in one process | local mode | yes | hub + agent | no | no | yes | yes | no | yes (Core) |
| Domains, TLS, DNS intel | no | no | no | no | no | no | no | no | shipped |
| Uptime checks, status pages | no | no | no | crons only | synthetics | blackbox exporter | no | no | shipped |
| Host and container metrics | no | no | yes | no | yes | exporters | via Prometheus | no | v1.3 |
| PromQL and remote write | no | no | no | no | ingest only | yes | yes | no | v1.2 |
| Dashboards | basic | no | fixed | basic | yes | basic | best | insights | v1.5 |
| Error tracking (Sentry protocol) | no | yes | no | yes | yes | no | no | partial | v1.4 |
| Traces (OTLP) | yes | no | no | yes | yes | no | Tempo | no | v2.0 |
| Logs | yes | no | no | partial | yes | no | Loki | no | v2.0 |
| Product analytics | no | no | no | no | RUM | no | no | yes | v2.2 |
| Session replay | no | no | no | yes | yes | no | no | yes | v2.2 |
| Feature flags | no | no | no | no | yes | no | no | yes | v2.3 (optional) |
| On-call and escalation | no | no | no | no | yes | Alertmanager routing | OnCall | no | v2.1 |
| Cross-layer correlation | traces and logs | no | no | traces and errors | yes | no | manual | no | v2.1 (Sightline) |
| Licence for us to port | no | no (server) | yes | SDKs only | agent only | yes | no | yes (not `ee/`) | - |

## The gap

No self-hosted tool covers the edge, the machines, the code and the people
using the product on one time axis. Each of the projects above is excellent
at one layer and blind to the others, and running all of them costs six to
eight installs, user lists and alert engines. crowsnest started as the
domain and uptime tool nobody had built; it becomes the one lookout across
every layer, with protocol compatibility so moving in costs an endpoint
change.

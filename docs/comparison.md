# crowsnest compared with the tools it replaces

**Date:** 2026-12-29
**Method:** public product pages, pricing pages, release notes and independent
reviews retrieved in December 2026 (links at the end), checked against
crowsnest's own code, docs and roadmaps in this repository. This is a
capability and architecture review, **not** a timed benchmark: D16 asks for a
dated run of the alternatives on the same hardware, which still needs the
owner to approve installing and running them. Nothing on this page is a
measured latency or resource number for a competitor unless a linked source
states it.

## The claim under review

crowsnest's [vision](vision.md) says a small team should close one loop in one
app — **notice → understand → fix → tell** — instead of running eight to twelve
products for uptime, domains, servers, metrics, Grafana, errors, tracing, logs,
product analytics, status pages, paging and helpdesk.

The products on this page are the ones a team of 2–50 engineers typically
assembles for that loop. For each one, this page states what crowsnest covers
today, what that product still does better, and what the difference costs.

## What each product does that crowsnest replaces

| Product (Dec 2026) | Typical role | crowsnest equivalent | Where crowsnest is stronger | Where the product is still ahead |
|---|---|---|---|---|
| **Uptime Kuma 2.5.x** (MIT, self-hosted) | Uptime checks, ~30 monitor types, 90–100+ notification providers, status pages with custom domains, maintenance windows, Globalping probes | 18 check types (HTTP/S, keyword, JSON query, TCP, ping, DNS, TLS expiry, push, WebSocket, SMTP, PostgreSQL, MySQL, Redis, gRPC, MQTT, NTP, SNMP v2c GET, optional Chromium browser checks), regional probes with N-of-M quorum, status pages with subscribers/custom CSS/password gates, maintenance, incident history, push heartbeat compatible with Kuma's URL | Domain registry, RDAP/DNS/TLS/header/SEO evidence, host and container telemetry, PromQL, Sentry errors, product events, on-call, CLI and MCP on every operation, project isolation, workspaces, audit log | Kuma has more monitor types (SNMP, RabbitMQ, Kafka, NTP, SFTP, RADIUS, MongoDB, Oracle, browser checks, browser engine, game servers), 90–100+ notification services vs crowsnest's 15 channels, an official 2FA toggle on monitors, and a much larger community. crowsnest has no public monitor-management REST API? It does (`/monitors` via OpenAPI + CLI + MCP); Kuma itself still has **no monitor-management API** ([forestsnet.cloud](https://forestsnet.cloud/en/wiki/development/uptime-kuma)), a gap crowsnest does not have. |
| **Beszel v0.18.x** (MIT, PocketBase) | Lightweight hub + agent host monitoring: CPU, memory, disk, network, containers, GPU, SMART, alerts | crowsnest agent (per-host tokens, containers, offline replay, StatsD, scrape forwarding), ADS metrics, default host rules (CPU, memory, predicted disk fill, silent host), Beszel v0.21.2 agent adoption and PocketBase import | crowsnest adds domains, uptime, logs/traces/errors, status pages, dashboards, PromQL, on-call, and workspace isolation around hosts; single Postgres instead of PocketBase | Beszel can adopt as its own UX: fixed dashboard so no config, S3 backup UI, OAuth/OIDC multi-user, GPU/SMART on the binary path, a very small agent (~10–35 MB RSS per reviews), and one-line installs across Linux/macOS/Windows/FreeBSD/OpenBSD, Homebrew/WinGet/Syno/Home Assistant. |
| **Netdata (2026)** (GPLv3+ agent, free dashboard with NCUL1) | Per-second infrastructure monitoring, 2,000+ integrations, 1,100+ stock alerts, ML anomaly detection, logs, traces, SNMP/NetFlow, AI SRE | Agent metrics at host/container level, PromQL/TSDB, logs and traces (Postgres-first, optional ClickHouse), alert rules, one correlated incident timeline | Self-hosted everything without a cloud account; domain/uptime/errors/analytics/on-call in the same place; MIT; simpler deployment; no NCUL1 dashboard licence; project multi-tenancy built in | Per-second granularity across 2,000+ collectors, per-process and database-query views, network flows/SNMP topology, anomaly-detection ML, 1,100+ stock alerts, native mobile apps, and an AI SRE/MCP story. Netdata's ecosystem breadth is far beyond crowsnest's scope. |
| **Prometheus + Grafana + Alertmanager + Loki/Tempo** (open source) | Metrics TSDB + PromQL, dashboards, alerting, logs, traces | Embedded Prometheus TSDB (or external remote read/write), PromQL HTTP API, Explorer, dashboards with Grafana JSON import, alert rules with preview, silences, on-call, logs/traces on Postgres or ClickHouse, OTLP/Remote Write/Loki push | One binary and one Postgres instead of 5+ containers (community reports 600 MB–2.5 GiB for the small stacks); unified product pages, incidents, domains, errors and status pages around the same query data; alerts carry evidence; no per-tenant licensing gap | Grafana's data-source catalog (150+), mature PromQL recording rules, huge panel/visualisation library, alertmanager HA gossip clustering, Loki/Tempo scale and ecosystem, RBAC/enterprise features. Prometheus itself is more battle-tested at very high series cardinality and scales horizontally in ways crowsnest does not today. |
| **Sentry** (FSL, self-host requires 4 cores / 16 GB RAM / 20 GB disk, recommends 32 GB) | Error tracking, grouping, releases, source maps, replays, tracing, cron, per-issue alerts | Sentry-compatible envelope + security endpoints, PII scrubbing, grouping, release health, `sentry-cli` source maps, JS symbolication, cron check-ins to push monitors, error rules (new/regression/frequency/crash-free), replays, issues UI, trace links | Runs inside the same binary and database as uptime, hosts and analytics; no Kafka/ClickHouse required for core; no FSL restrictions; MIT; one identity, one alerting pipeline, customer inbox links to issues | Sentry's mobile-native symbolication, native crash handling, Replay Vision/AI Seer debugging, anomaly-detection metric alerts, SAML/SCIM, deep framework SDK coverage and the wider ecosystem. Sentry can absorb far larger error volumes. |
| **PostHog** (MIT core, self-host unsupported and needs ~4 vCPU / 16 GB RAM) | Product analytics, autocapture, funnels, retention, session replay, flags, experiments, surveys, data warehouse | Project-scoped `app_events` (PostHog capture, Segment, HTTP, webhooks), funnels, retention, persons, session replays with masking, saved measures, query rules, SQL console | Self-hosted core in one binary with Postgres; no unsupported-upgrade treadmill; events sit beside errors/traces/hosts for correlation; per-project module gates; works offline | PostHog's autocapture, surveys, paths/lifecycle insights, data warehouse, AI, and cloud scale; crowsnest's flags and experiments are implemented on the v2.3 branch (boolean/multivariate flags, rollout, conditions, `/decide`/`/flags`, local evaluation, sequential Bayes-factor experiments, PostHog flag import from JSON export; live-token pull remains an owner gate); its free tier is very generous (1M events, 100K errors, 5K replays). |
| **Better Stack** (SaaS) | Uptime monitoring, on-call, incident management, status pages, logs/metrics/traces, error tracking, replays, web events, Playwright transactions | The same categories on your own hardware: monitors, on-call and escalations, incidents, status pages, logs/traces/metrics, errors, replays, events | Self-hosted: no per-responder seat fee ($29–34/responder/month), no per-GB ingestion or status-page white-label add-ons ($208–250/mo), data stays local, no vendor lock-in, MIT | Better Stack's global probe network (30-second checks, multi-location, traceroute/MTR, screenshots), Playwright synthetic transactions, unlimited SMS/voice calls, mobile apps, SOC 2/ISO 27001 reports, crash-free mobile SDKs, and AI post-mortems. |
| **PagerDuty / Opsgenie / Grafana OnCall** (SaaS/OSS) | On-call schedules, escalation policies, phone/SMS/push paging | On-call schedules, overrides, escalation policies, iCal export, ack links, routing rules by tag/domain/monitor/metric, quiet hours, 15 notification channels | Included at no per-seat cost, same data as incidents; single-use ack links; CLI/MCP access | Phone calls, SMS, mobile push apps, deep escalation chains with live call routing and responder mobile apps, vendor integrations. crowsnest has no voice/SMS channel (not part of the 15 channels). |
| **Statuspage / Instatus** (SaaS) | Hosted status pages, subscribers, incident communication | Public status pages with custom domains, components, incidents and maintenance, subscriber emails with double opt-in, sanitized custom CSS, password/private gates, SVG badges, ICS calendar, RSS-style feeds via API | Self-hosted, no monthly per-page/per-subscriber fee, linked to the same incidents and checks | Custom JavaScript, IP allowlists, SSO, white-labelling, premium templates, mobile apps and hosted support. |
| **Helpdesk (Intercom / Help Scout / Front)** | Customer conversations, inbox, reply routing | Inbox with customer reports, Sentry feedback, email webhook/IMAP intake, routing rules, reply targets, outbox, context from ClickHouse/Postgres | Conversations sit next to the exact error, session, trace and host state they refer to; no separate bill; same project isolation | Full email sync, macros, collision detection, mobile apps, CRM fields, chat widgets, and the mature support workflow a dedicated helpdesk has. |

## Where crowsnest is different, not just cheaper

1. **One clock, one identity.** The correlated incident timeline (Sightline)
   joins alerts, domains, hosts, deploys/change events, traces, logs and
   customer messages deterministically. Better Stack and Grafana can build
   this only by integrating separate products.
2. **One binary, one Postgres, optional scale-out.** Docker Compose is two
   services (server + Postgres). The alternatives above each need their own
   database or cloud account; Sentry self-host needs 4 cores and 16–32 GB;
   PostHog self-host needs 16 GB and is officially unsupported.
3. **Standard wire protocols, not just imports.** Prometheus Remote Write
   1.0/2.0, Grafana PromQL API, OTLP/HTTP, Loki push, Sentry envelopes, PostHog
   capture, Segment Tracking API, Beszel v0.21.2, StatsD/DogStatsD and Uptime
   Kuma push. You can adopt crowsnest by changing an endpoint.
4. **Every operation has a CLI and most have task-shaped MCP tools.** All 283
   OpenAPI operations (Dec 2026; regenerated after this pass) are mapped in
   [docs/api-coverage.md](api-coverage.md), enforced by
   `go run ./tools/surfacegen --check`. None of the open-source tools above
   offers an equivalent first-class agent surface (Uptime Kuma has no
   monitoring-management API at all; Netdata has an MCP server but only for
   its infra data).
5. **Per-project modules and workspaces with real isolation.** Turn modules
   off per project and their ingest stops with an explicit error; queries are
   scoped at the store. Most of the above are single-tenant or organisation-level.
6. **No seats, no usage meter, no feature paywall.** MIT licence. The paid
   alternatives above charge per responder, per GB, per status-page page, or
   per monitor.

## Honest losses and gaps (readiness)

This is the list to close or explicitly accept before claiming "replaces
everything". It is ordered by how likely a team is to notice.

| # | Gap | Compared with | Severity | Plan |
|---|---|---|---|---|
| 1 | **Paging that reaches a phone**: no SMS/voice call, no native mobile app push beyond Web Push | Better Stack, PagerDuty, Opsgenie | High for production on-call | Out of scope for Core (no per-call billing); document the limit clearly and keep Web Push + 15 channels. ntfy/Gotify app push is documented as the mobile path in [dependencies.md](dependencies.md). |
| 2 | **Notification breadth**: 15 built-in channels vs Kuma's 90–100+ (via Apprise/Shoutrrr ecosystems) and Beszel's ~20 | Kuma, Beszel, Alertmanager | Medium-high | Generic signed webhook (already present) + Matrix/Teams/Slack/Discord/Telegram/ntfy/Gotify/Pushover/Herald, plus Mattermost and Google Chat added in this pass; a Shoutrrr-style URL channel could still be a future slice. |
| 3 | **Synthetic transactions**: single-page Chromium browser checks now exist (status, title, optional rendered keyword), but not multi-step Playwright journeys and no traceroute/MTR diagnostics | Better Stack, Kuma real-browser monitor, Checkly | Medium | Single-page browser check shipped via `CROWSNEST_CHROMIUM_PATH`; multi-step browser journeys remain a larger optional module later. |
| 4 | **Check type breadth**: 18 types vs Kuma's 30+ (RabbitMQ, Kafka, SFTP, RADIUS, MongoDB, Oracle, game servers), NetFlow absent | Kuma, Netdata | Medium | NTP, SNMP v2c GET and optional real-browser checks added in this pass; RabbitMQ/Kafka producers and the remaining niche types are not daily-use for the target team. |
| 5 | **Per-second, per-process depth and ML anomaly detection** | Netdata | Medium for performance work | crowsnest's agent is host/container level; keep anomaly detection as an alerting-rule feature rather than every-metric ML. Accept that Netdata is deeper for systems debugging. |
| 6 | **Telemetry scale without ClickHouse**: D2 makes logs/traces/events work on Postgres; very large volumes still need ClickHouse | Sentry, Better Stack, Grafana stack | Medium (handled by the D2 work in this pass; verify the published thresholds) | D2 PostgreSQL-first store + documented thresholds; ClickHouse remains the scale option. |
| 7 | **PostHog surveys** and full flag parity | PostHog | Low-medium; optional roadmap | Flags/experiments are implemented on branch `ui/daily-use-overhaul` (v2.3: evaluation, exposures, sequential results, local eval, PostHog flag import from a JSON export via API/CLI/UI with dry-run and skipped-construct reporting); live PostHog token pull and surveys remain open. Not yet integrated on `main`, so do not claim full replacement until merged. |
| 8 | **Status page custom JavaScript, IP allowlists, SSO/white-labelling** | Better Stack, Instatus | Medium | Subscriber emails (double opt-in, incident/maintenance notices), sanitized custom CSS, password gate and private pages shipped in this pass; custom JS and IP/SSO gates remain out of scope. |
| 9 | **Real browser/Playwright, mobile SDK crash capture, full SAML/SCIM, SOC 2 reports** | Sentry, Better Stack | Medium for enterprise | SAML/SCIM and certifications are not in the current roadmap; state this in sales-like comparisons honestly. |
| 10 | **Helpdesk maturity** | Intercom/Help Scout | Low for a monitoring tool | Inbox is a linked-customer channel beside the product, not a full helpdesk; document that clearly. |
| 11 | **Grafana ecosystem depth**: 150+ data source plugins, recording rules, visual alert annotations, enterprise RBAC | Grafana | Medium | crowsnest covers Prometheus/OTLP/Loki/Sentry/Postgres; accept narrower data sources and lean on the enforced OpenAPI/CLI client for anything else. |
| 12 | **Timed D16 benchmark is a local run on a shared host, not a 30-day soak** | All | Evidence gap (partially closed 2026-12-30) | Local Docker benchmark (idle RSS, startup, image/data disk, setup steps) plus extended local measurements: 31-host/5-domain/31-monitor fixture API p50/p95, 7-day simulated DB/TSDB growth, loopback notification latency per channel kind and queue end-to-end, and 4-core pinned loadtest per protocol; see [d16-benchmark.md](d16-benchmark.md). The 30-day production soak and a dedicated bare-metal 4-core run remain owner gates. |

## Where we win decisively for our target team

For a 2–50 person product team that wants one self-hosted app, the combination
below has no single-product equivalent at the same deployment cost:

- **Domain edge → uptime → host → error → trace → customer report** on one
  timeline, in one binary, on one Postgres.
- **Free forever and MIT**, with no per-seat, per-GB or per-monitor ladders.
- **Standard protocols** so adopting it is an endpoint change, and Uptime Kuma
  and Beszel imports are supported.
- **Agent-first surface**: complete CLI with exit codes/`--json`/destructive
  guards, plus MCP tools with scopes, previews and audit — for both humans and
  AI assistants.
- **English and Czech** UI with per-user preferences, and a daily-use Home
  built on one server-side health truth (after this pass).

## Readiness assessment (2026-12-29)

Evidence comes from the daily-use overhaul on `ui/daily-use-overhaul` plus the
repository's own gates:

| Area | Verified here? | Evidence / note |
|---|---|---|
| Domains, uptime 18 types, probes quorum, status pages (subscribers/CSS/password), calendar | Code + tests in repo; UI reviewed in this pass | `go test ./...` package suite; browser QA at 1280/360 px. |
| Hosts, agent, Beszel adoption, Proxmox LXC | Code + tests; UI reviewed | Default host rules now query `crowsnest_host_*` common series (verified). |
| Metrics TSDB, PromQL, dashboards, alerts, imports | Code + tests; UI reviewed | Mock dashboards + built-in hosts board verified in browser. |
| Errors/Issues, custom events, replays, analytics | Code + tests; i18n coverage added | Sentry contract tests are in repo (live SDK matrix remains a CI gate). |
| Logs/traces/sessions/events without ClickHouse (D2) | Implemented and covered by contract/API tests (`internal/telemetry`, `internal/api` telemetry tests); UI no longer gates these screens on ClickHouse; measured 1M-log 24h query 192–374 ms after ANALYZE (see [telemetry-store.md](telemetry-store.md)) | PostgreSQL-first telemetry store; ClickHouse optional via `CROWSNEST_CLICKHOUSE_URL`. |
| Notifications, quiet hours, routing, escalation | Code + tests; channel confirmed-test wired in UI | 15 channels including Mattermost and Google Chat; no SMS/voice (gap 1). |
| CLI, MCP, config-as-code, Cloudflare CLI, imports/exports | Surface check + generated docs | `go run ./tools/surfacegen --check` passes. |
| Workspaces/projects/modules, roles, OIDC, API/ingest keys | Code + tests; UI reviewed | Module gates and project switching verified in mock. |
| On-call, incidents, Sightline, silences | Code + tests; UI reviewed | On-call views verified. |
| Privacy: deletion, audit, masking, S3 blobs | Code + tests | Cross-store deletion exists; ClickHouse deletion remains for ClickHouse users. |
| EN/CS | All pages/modules + helper strings in this pass; parity test | `i18n-coverage.test.mjs`; design check catches missing literal keys. |
| WCAG 2.2 AA | Partial: automated checks and layout reflow verified (360 px); manual screen-reader pass is still an open owner gate | See [accessibility.md](accessibility.md). |
| D16 timed comparison | Local measured runs | Idle/startup/disk benchmark for alternatives plus 31-host fixture API timings, 7-day simulated DB/TSDB growth, loopback notification latency/queue end-to-end and 4-core pinned loadtest in [d16-benchmark.md](d16-benchmark.md); dedicated bare-metal 4-core and 30-day soak remain owner gates. |

## Sources (retrieved December 2026)

- Uptime Kuma releases and 2.x features: [GitHub releases](https://github.com/louislam/uptime-kuma/releases), [Uptime Kuma 2.5 Docker guide (Nov 2026)](https://blog.uptime.bet/uptime-kuma-2-self-hosted-uptime-monitoring-docker/), [OpenMSP review (Nov 2026)](https://www.openmsp.ai/vendor/uptime-kuma), [ForestsNet production notes (Sep 2026)](https://forestsnet.cloud/en/wiki/development/uptime-kuma), [Webfolio architecture review (Dec 2026)](https://www.webfolio.to/articles/uptime-kuma-review-architecture-v2-storage-scaling-limits-fit).
- Beszel: [Doolpa review (Apr 2026)](https://doolpa.com/article/beszel), [unsubbed review (Mar 2026)](https://unsubbed.co/tools/beszel/), [CloudHostReview Beszel vs Netdata vs Glances (Apr 2026)](https://cloudhostreview.com/article/beszel-vs-netdata-vs-glances-vps-monitoring-2026), [denshub self-hosted monitoring (Jun 2026)](https://denshub.com/en/self-hosted-monitoring/).
- Netdata: [Complete product description (Dec 2026)](https://learn.netdata.cloud/docs/welcome-to-netdata/complete-product-description), [What is free, open source and paid (Oct 2026)](https://www.netdata.cloud/blog/important-changes-to-the-netdata-agent-dashboard/), [Logs Management docs (Nov 2026)](https://learn.netdata.cloud/docs/logs-management).
- Better Stack: [Pricing (Dec 2026)](https://betterstack.com/pricing), [Uptime product page](https://betterstack.com/uptime), [Modern DataTools review (Dec 2026)](https://www.modern-datatools.com/tools/better-stack).
- Sentry / PostHog: [Sentry pricing](https://sentry.io/pricing/), [Sentry self-host pricing analysis (Dec 2026)](https://www.turbostarter.dev/blog/sentry-pricing), [PostHog pricing](https://posthog.com/pricing), [PostHog self-host docs](https://posthog.com/docs/self-host), [PostHog self-host disclaimer](https://posthog.com/docs/self-host/open-source/disclaimer), [PostHog vs Sentry comparison (Oct 2026)](https://posthog.com/compare/posthog-vs-sentry).
- Prometheus/Grafana stack: [Prometheus TSDB memory sizing (Apr 2026)](https://brandonwie.dev/posts/prometheus-tsdb-memory-sizing), [observability on two small VPSs (Oct 2026)](https://www.ashikmostofa.com/writing/observability-two-vps-grafana-lgtm), [Alertmanager vs Grafana Alerting (May 2026)](https://dev.to/alexandrev/prometheus-alertmanager-vs-grafana-alerting-2026-architecture-features-and-when-to-use-each-48d7), [Prometheus vs Grafana roles (Sep 2026)](https://abs.am/articles/prometheus-vs-grafana-guide).

Competitor pricing and feature claims move; treat figures as of the dates in
each source. Our own capabilities are best checked against [ROADMAP.md](../ROADMAP.md),
[HANDOFF.md](../HANDOFF.md) and the automated gates in
[development.md](development.md).

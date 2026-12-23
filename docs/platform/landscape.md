# Landscape: what we take, integrate or learn from

Reviewed 2026-12-23. Licences are as reported by each project's README or
public listings at that date; check the LICENSE file before porting a line.
Porting rules are in `docs/porting.md`: MIT, Apache and BSD code may be
ported with attribution; AGPL, FSL, BSL, ELv2, PolyForm Noncommercial and
other source-available projects are references for behaviour only. This is a
dated design input. The [roadmap](../../ROADMAP.md)
records which proposals have been adopted as delivery work.

## ClickHouse Observability and ClickStack

Source: clickhouse.com/observability and the ClickStack docs overview.

**What it is.** ClickStack is an open-source stack of three parts: the
ClickStack UI (formerly HyperDX), ClickHouse, and a preconfigured
OpenTelemetry Collector with an opinionated schema for logs, traces and
metrics. ClickHouse Observability is the managed version on ClickHouse
Cloud. The UI is MIT; ClickHouse and the Collector are Apache 2.0. All
ingest goes through the Collector (or straight into ClickHouse with Vector or
custom pipelines), and each part scales on its own.

**What it does well.**

| Idea | Why it matters to us |
|---|---|
| Wide events: request details, custom attributes and business context kept on each log line and span | One search answers "which customers were affected", which is exactly what Inbox enrichment needs |
| One search across logs, traces, metrics and session replays, with frontend replay linked to backend traces | Confirms our correlation-first principle; their unit is the event, ours adds the entity graph |
| Lucene-style filters (`level:err`) for everyday use, SQL for depth, same data for both | Two query layers instead of a bespoke language |
| Event deltas and log pattern recognition | Regression and anomaly hints without writing a query |
| Live tail for logs and traces | Expected baseline for any log UI |
| Schema-agnostic UI over existing ClickHouse tables | Lowers adoption cost for teams that already write OTel data to ClickHouse |
| Deep-linkable views, saved searches, dashboards and alerts created from an investigation | Every state of a view should be a URL |
| MCP tools that each encode an investigation step (search, waterfall, patterns, deltas, time series) and fall back to SQL | Better for agents than one generic query tool |
| Cost story: no sampling, no roll-ups, columnar compression (customer-reported 86-89 % at Mercado Libre) | Validates ClickHouse as the event store for Full shape |

**What it does not do.** Uptime and domain monitoring, status pages,
on-call, incidents with a timeline, customer conversations, host agent with
container views, release-aware error grouping (Sentry-style issues), product
analytics funnels. Its alerting and RBAC are thin in the open-source
edition. It is an observability workbench for engineers, not a command
center for a product team.

**Decisions taken from the review.**

1. **ClickHouse stays the event store, with OpenTelemetry-compatible
   tables.** Logs, spans, error events, product events and session indexes
   use the column names and types of the OpenTelemetry Collector ClickHouse
   exporter, plus `ProjectId` and `Environment` leading the sort key. Teams
   can send data with a stock Collector, and tools that read the exporter
   schema can read ours.
2. **Wide events everywhere.** Every event row carries project, environment,
   service, release, host, trace, span, session and user ids where known.
   Inbox context is one query: everything for this user and session in a
   time window.
3. **Two query layers.** A shared filter syntax (`service:api level:error
   duration:>1s`) in every explorer, translated to SQL on the server, and a
   read-only, project-scoped SQL view for power users. The HyperDX search
   parser (MIT) is a candidate to port to Go.
4. **Compare, not just filter.** Traces and Logs get "Compare": select a
   region (for example the slow hump of a latency heatmap) and see which
   attribute values are over-represented against the rest. Logs get
   Patterns (templated lines with counts).
5. **Metrics keep the embedded Prometheus engine.** ClickStack stores metrics
   in ClickHouse, but PromQL compatibility (Grafana dashboards, alert rules,
   exporters) is worth more to our users than one store. Revisit if ClickHouse
   PromQL support matures.
6. **MCP tools mirror investigation steps,** not one generic query tool.

## Other tools

### Take or integrate (permissive licence, use directly or port)

| Tool | Licence | What we take |
|---|---|---|
| OpenTelemetry Collector and SDKs | Apache 2.0 | Primary ingest for every language; the agent embeds Collector receivers where it helps |
| OpenTelemetry eBPF Instrumentation (from Grafana Beyla) | Apache 2.0 | Agent "no code" mode: HTTP, gRPC and SQL spans and RED metrics for any language |
| Sentry SDKs, including the user feedback widget | MIT | Errors, releases, replays and feedback reports land in Issues and Inbox with no new SDK |
| rrweb | MIT | Session recording and playback |
| PostHog SDKs and capture API | MIT (outside `ee/`) | Product events and survey responses |
| ClickStack UI (HyperDX) | MIT | Search syntax parser, event-deltas approach, chart ideas; port with attribution |
| Highlight.io | Apache 2.0 core | Go backend patterns for linking sessions, errors and logs; session timeline UX |
| Coroot | Apache 2.0 | eBPF service map and SLO inspection ideas for the agent |
| GlitchTip | MIT | Sentry-compatible grouping and ingest behaviour, a second reference beside Sentry docs |
| Chatwoot | MIT core | Conversation model, inbox assignment, email channel and widget behaviour for Inbox |
| Keep | MIT community edition | Alert deduplication, correlation and provider list for incoming alerts from other tools |
| Perses | Apache 2.0 | Open dashboard specification for dashboards-as-code import and export beside Grafana JSON |
| OpenFeature | Apache 2.0 | Flag change events as changes on the timeline, instead of building flags |
| Gatus | Apache 2.0 | Config-driven check conditions (already informs config as code) |
| Umami | MIT | Lightweight web analytics behaviour for sites that do not need product analytics |
| Vector, Fluent Bit | MPL 2.0, Apache 2.0 | Documented log shippers; no code needed |
| Parca | Apache 2.0 | Continuous profiling, if profiling becomes a module |

### Learn from (copyleft, source-available or commercial)

| Tool | What to learn |
|---|---|
| Better Stack (commercial) | Closest shape to ours: uptime, on-call, status pages, logs, errors in one product. Status components that flip from monitor results and show the logs behind the failure |
| incident.io, Rootly (commercial) | Incident roles, Slack-first workflows, post-incident follow-ups |
| Plain, Pylon, Intercom (commercial) | Support threads with live customer context pulled from the product; customer cards |
| Jam.dev, Marker.io, Gleap (commercial) | One-click bug reports with screenshot, console and network; Crikket (AGPL) is a self-hosted take |
| Honeycomb (commercial) | BubbleUp-style comparison of a selected region against the baseline |
| SigNoz (MIT outside `ee/`), Uptrace and OpenObserve (AGPL) | ClickHouse-backed OTel UIs; validate the store choice and show what a traces-first UI misses |
| Zammad, FreeScout (AGPL) | Helpdesk depth to deliberately not copy: we stay a product inbox |
| OpenStatus (AGPL), Checkly (commercial) | Monitoring as code; Playwright browser checks as a later check type |
| Netdata (GPL) | Per-second host views and zero-config collectors |
| Grafana, Loki, Tempo, Mimir (AGPL) | Behaviour only; dashboards import via JSON |
| Sentry server (FSL) | Behaviour only; protocol from public SDKs and docs |
| Loglane (PolyForm Noncommercial) | Service-map behaviour, span identity and agent-first MCP UX; behaviour reference only, no code or logo package |

## What this adds to the plan

- **Projects and modules** become the first platform migration (v1.1), before
  any new store or module.
- **Inbox** becomes a module with its own phase; its context features grow as
  Issues, Sessions, Logs and Traces ship.
- **Compare and Patterns** remain later Traces and Logs candidates; the
  v2.0 MVP does not depend on them.
- **Service map and span identity** join v2.0, implemented from OTel
  semantic conventions and licence-reviewed assets rather than Loglane
  source.
- **eBPF mode** joins the agent phase as an optional extra after the basic
  agent ships.
- Tables in ClickHouse follow the OpenTelemetry exporter schema from day one.

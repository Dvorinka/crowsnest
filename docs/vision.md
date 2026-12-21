# Vision

crowsnest is the self-hosted command center for the things a team ships.
Everything that can go wrong with a product - the domain, the servers, the
code, or a customer's experience of it - arrives in one place, already
linked to its cause and to the person who owns it. The team fixes it there
and tells everyone affected from there.

> From the registry to the rage click, one lookout.

This document says what crowsnest is for and how it is shaped.
`docs/platform/` says how it is built, `docs/platform/landscape.md` says what
we take from other tools, and `ROADMAP.md` says in which order.

## The final goal

One loop, closed inside one app:

```
 notice  ->  understand  ->  fix  ->  tell
 (a check, a metric,   (the cause, on one   (owner,     (status page,
  an error, a customer  clock, with the      issue,      customer reply,
  message)              first thing to move) incident)   release note)
```

Today a small team runs that loop across eight to twelve products: an uptime
checker, a domain tool, a server monitor, Prometheus and Grafana, Sentry, a
tracing UI, a log store, product analytics, a status page, a paging tool and a
helpdesk. Each has its own users, alerts, retention and time axis. A customer
writes "checkout is broken" into the helpdesk while the error sits in Sentry
and the cause sits in a host graph nobody has open.

crowsnest's goal is that the customer's message, the error, the slow query
and the deploy that caused it are one connected story, and that answering the
customer, fixing the bug and updating the status page happen from that story.

## Who it is for

- **Product teams of 2-50 engineers** that self-host for cost, data residency
  or principle.
- **Agencies, studios and freelancers** running many client products, each
  with its own domains, servers, apps and customers.
- **Indie and homelab operators** who want Uptime Kuma simplicity on day one
  and Sentry or Grafana depth when they need it.

Not for: petabyte log retention, per-seat billing, or a general BI tool.

## How it is organised

### Workspaces, projects, environments

```
Instance
  Workspace      a company or client: members, roles, SSO, shared channels and on-call
    Project      one product, app or site: its modules, ingest key, retention, data
      Environment  production, staging, preview: a filter on the same project
```

- A fresh install has one workspace and one project. The switchers appear but
  stay out of the way until a second one exists.
- An agency makes one workspace per client, or one workspace with a project
  per client; both work. Members can belong to several workspaces.
- Every row of telemetry, every check, conversation, issue and incident
  belongs to exactly one project. Isolation between workspaces is enforced in
  every query, not only in the UI.
- Workspace Home shows all of its projects side by side, worst first.

This replaces the earlier "single organisation, roles not tenants" rule.
Still no plans, quotas or billing: workspaces are for organisation and
isolation, not for selling seats.

### Modules: switch on what this project needs

Each project chooses its modules. A marketing site may need Uptime, Domains
and a Status page; a SaaS backend adds Hosts, Logs, Traces and Issues; a
consumer app adds Sessions, Analytics and Inbox.

| Module | What it watches or holds |
|---|---|
| Uptime | HTTP, keyword, TCP, ping, DNS, push and cron checks from regional probes |
| Domains | Registration, DNS, certificates, expiry, changes |
| Status pages | Public components, incidents and maintenance |
| Hosts | Servers and containers through the crowsnest agent |
| Metrics | Prometheus-compatible storage, PromQL, dashboards |
| Logs | OTLP, Loki, syslog and container logs |
| Traces | OpenTelemetry spans, service map, latency |
| Issues | Errors from Sentry and OTel SDKs, grouped, with releases |
| Sessions | Session replay and web vitals from the browser snippet |
| Analytics | Product events, funnels, retention |
| Inbox | Customer reports, feedback and support conversations |
| Incidents and on-call | Always on when any detecting module is on |

Turning a module off hides it from navigation, Home and search, stops its
ingest (with a clear error to the sender, never silent drops), and keeps
stored data until its retention ends unless the owner purges it.

### One home for every thing

The rule that keeps an all-in-one product simple: **every kind of thing has
exactly one home where it is created, changed and listed. Everywhere else
shows it as a link or a small embed that opens the home.**

| Thing | Its one home | Shown elsewhere as |
|---|---|---|
| A customer message or report | Inbox | Linked from an issue or incident; on the customer's profile |
| A bug (grouped errors and reports) | Issues | Span badge in a trace, marker in a session, card in a conversation |
| An outage | Incidents | Banner on Home, entry on the status page, link in affected conversations |
| A check and its results | Uptime | Strip on the service, evidence in an incident, component on a status page |
| A domain or certificate | Domains | Warning on a check, entry in the calendar |
| A server or container | Hosts | Lane in the incident chart, facts in the inspector |
| A service (what you run, who owns it) | Services | Every signal is attached to one |
| A log line, span, metric, session | Logs, Traces, Metrics, Sessions | Linked by trace, session and time from everything above |
| An alert rule, rota, escalation | Alerts and on-call | Named on the incident it opened |
| A source, SDK key, outbound integration | Integrations | Setup hints on empty modules |
| A change (deploy, flag, config, DNS) | Changes timeline on Home and on each service | Markers on every time chart |

Navigation follows what people are doing, not which tool the data came from:

```
Home                       what needs you, across every module
Respond    Inbox  Issues  Incidents          queues people work through
Monitor    Services  Uptime  Domains  Hosts  Calendar
Explore    Logs  Traces  Metrics  Dashboards
Product    Sessions  Analytics
Share      Status pages
           Alerts and on-call  Integrations  Settings
```

Only enabled modules appear. Three queues, never a fourth: **Inbox** is
conversations with people, **Issues** is engineering work, **Incidents** is
outages. A customer message can link to an issue and an incident; it never
becomes one.

## The command center

### Home

Home answers one question: what needs a person right now? One ranked list
across every module - an open incident, a conversation past its reply target,
a new issue after a release, a failing check, a certificate expiring - each
with its owner and one next action. Under it, the field: every monitored
thing as one small pennant, worst first, so 300 checks read at a glance.
Changes and what is coming (renewals, maintenance, rota handovers) sit beside
it.

### Inbox: customers become a signal

The piece no other self-hosted monitor has. Customers are the most reliable
probe a product has; today their reports land in a helpdesk with none of the
context engineers need.

**Intake, from anything the product already has:**

| Channel | How it arrives |
|---|---|
| In-app report button | The crowsnest browser snippet, or the Sentry SDK feedback widget pointed at crowsnest |
| Email | A per-project address (IMAP poll or an inbound webhook from any mail provider) |
| Chat | The same snippet as a chat bubble (later phase) |
| API | `POST /api/v1/reports` from any backend, mobile app or form, any language |
| Bridges | Slack or Discord channels, GitHub issues, webhooks from an existing helpdesk |

**What happens to each report, without a person:**

1. **Identify** the customer by user id or email, and the session if the
   report came from the app.
2. **Attach context** from the same project, from five minutes before the
   report to the report itself: the session replay, console errors, failed
   requests with their traces, the backend errors and slow spans on those
   traces, the release and device. Engineers open a conversation and see what
   the customer saw and what the servers did.
3. **Link** it to an existing issue when the session hit that issue's error,
   and to an open incident when the incident touches the same service or URL.
   Twenty customers reporting one bug become one issue with twenty voices.
4. **Route** it by rules: the service owner, the on-call person, round robin
   in a team, keywords, customer tier. Rules are plain conditions, no model
   required.
5. **Track** reply and resolve targets per priority.

**Closing the loop:** when the linked issue ships in a release or the
incident resolves, every customer in linked conversations gets the update
from the same thread. The status page links to the conversations it calmed.

### Issues

Issues are the engineering queue: errors grouped by fingerprint from Sentry
and OpenTelemetry SDKs, plus customer reports linked to them, with release
tracking, regressions, ownership and two-way sync to GitHub, GitLab, Linear
or Jira for teams that plan there. crowsnest is not a project management
tool; it is where a bug's evidence lives.

### Incidents and Sightline

An incident opens from an alert or a person. Sightline lines up every layer
the incident touches - changes, checks, hosts, services, errors, customer
reports, product metrics - on one clock, draws each layer's normal range from
the last seven days, and names the first one to leave it:

> db-1 left its normal range first, three minutes after api 2.14.0 shipped.
> Latency, errors and lost checkouts followed within four minutes; 23
> customers wrote in.

Computed, not generated: baselines, thresholds and ordering. No language
model is required. Agents can read and act on the same data over MCP.

## Connect anything, in any language

Moving to crowsnest means changing an endpoint, not rewriting code. Every
project has one ingest key; every protocol below accepts it.

| You have | You point it at crowsnest |
|---|---|
| Any OpenTelemetry SDK or Collector (every major language) | OTLP/HTTP and gRPC for traces, metrics and logs |
| Sentry SDKs (30+ platforms) | The DSN: errors, releases, user feedback, replays |
| Prometheus, exporters, Grafana Agent, Alloy | Remote write, or crowsnest scrapes them |
| Loki clients, Fluent Bit, Vector, syslog, Docker | Loki push, syslog, the agent's container log reader |
| PostHog SDKs | Capture API for product events and surveys |
| A plain HTTP client | Reports, events, deploy markers and heartbeats as JSON |
| Nothing at all | The agent's eBPF mode (later phase) sees HTTP, gRPC and SQL calls on a host without code changes |

Integrations shows one setup page per language and framework with the exact
snippet for this project, and a live "first event received" check.

Out of crowsnest: Slack, Discord, Teams, Matrix, email, ntfy, webhooks,
PagerDuty-compatible events, GitHub, GitLab, Linear and Jira.

## Principles

1. **Self-hosted first.** Every feature works with zero third-party accounts.
   External services are optional adapters, off by default.
2. **Speak existing protocols.** OTLP, Sentry, Prometheus, Loki, PostHog,
   syslog. Never invent a wire format where one exists.
3. **One home per thing, links everywhere else.** If two screens can edit the
   same thing, one of them is wrong.
4. **Answer first, detail on demand.** Every screen opens with one sentence
   that says what is wrong and why; evidence and full lists follow.
5. **Correlation is the product.** Every signal is attached to a project, a
   service and a time; most carry a trace, session or user. A signal that
   cannot be linked is a second-class signal.
6. **Wide events, one store per kind of data.** Postgres holds configuration
   and work (checks, conversations, issues, incidents). Metrics use the
   embedded Prometheus engine for full PromQL. Logs, spans, error events,
   product events and session data are wide events in ClickHouse, in
   OpenTelemetry-compatible tables. See `docs/platform/landscape.md`.
7. **One binary, roles not services.** `serve`, `worker`, `ingest`, `agent`,
   `migrate`, `apply`.
8. **Confirm before alerting, group before paging.**
9. **Plain words.** "Logs", "Inbox", "Hosts". Personality lives in the visual
   system and the writing, not in jargon or codenames.
10. **Budgets are features.** The Lite shape idles under 200 MB RAM. Every
    store shows its retention and size to the operator.

## Deployment shapes

This table is the platform target. The [current install guide](install.md)
covers the Postgres Core. [Roadmap exits](../ROADMAP.md#phase-handoffs) track
when each shape is verified.

| Shape | Runs | Modules |
|---|---|---|
| **Lite** | `crowsnest serve` + Postgres | Uptime, Domains, Status pages, Hosts, Metrics, Issues (short event retention), Inbox, Incidents |
| **Full** | Lite + ClickHouse | Adds Logs, Traces, Sessions, Analytics, long error history, full Inbox context |
| **Split** | N x `ingest`, N x `worker`, `serve`, ClickHouse cluster, S3-compatible storage | Same as Full, scaled |

Agents run on monitored hosts in every shape.

## What we will not build

- Billing, plans or quotas.
- Language-specific instrumentation agents; OpenTelemetry, Sentry SDKs and
  eBPF cover every language.
- A project management tool. Issues sync to the tracker a team already uses.
- A full helpdesk suite (knowledge base CMS, telephony, macros marketplace).
  Inbox is for the product's customers and their problems.
- An AI assistant as a core dependency. MCP tools let any agent work with
  crowsnest; an optional model endpoint may summarise later.
- Petabyte log retention.

## Risks

| Risk | Mitigation |
|---|---|
| Scope: twelve products in one | One home per thing; each phase replaces one tool end to end before the next starts; modules can stay off |
| ClickHouse is an operational dependency | Lite shape never needs it; compose profile and Helm values ship tested defaults |
| Tenancy added after v1.0 | Project and workspace ids added to every table in one migration before any new module ships (v1.1) |
| Inbox drifts into a helpdesk | Scope line above; every Inbox feature must use product context to earn its place |
| Protocol drift (Sentry, OTLP, PostHog) | Pinned versions, contract tests with official SDKs in CI |
| Licences | Port only MIT, Apache and BSD code; AGPL, FSL and BSL projects are behaviour references only (`docs/porting.md`) |

## Brand

**crowsnest**, lowercase: the lookout at the top of the mast. The visual
system is Pennant: near-black, one saturated colour (the logo's pennant green
`#22C55E`), status told by the pennant's colour and angle. See
`docs/design/system.md`. The design now lives in `web/`; `preview/` was the
sketch it grew from.

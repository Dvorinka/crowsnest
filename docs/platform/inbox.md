# Inbox

Customer reports, feedback and support conversations for one project, with
product context attached automatically. This is the v1.6 implementation
spec. The [current screen](../../web/src/pages/inbox.tsx) uses labeled sample
data. See [the vision](../vision.md#inbox-customers-become-a-signal) and
[roadmap](../../ROADMAP.md#v16---inbox-customer-reports-and-support).

Ship Lite on Postgres with Core incidents and v1.4 Issues. Full context
remains a follow-up after v2.0 trace/log and v2.2 product-event stores exist.
Do not require ClickHouse for Lite intake, routing or reply.

## Objects

| Object | Lives in | Notes |
|---|---|---|
| `customer` | Postgres, per workspace | `external_id` (the app's user id), email, name, company, tier, first and last seen. Merged by external id, then email |
| `conversation` | Postgres, per project | Subject, status (`open`, `waiting`, `resolved`), priority, assignee, team, channel, reply and resolve targets, linked issue ids, linked incident id |
| `message` | Postgres | Author (customer, member, system), body (markdown, sanitised), attachments in blob storage, channel message id for email threading |
| `context_snapshot` | Postgres (refs) + ClickHouse (events) | Session id, trace ids, release, device, URL, and the time window used. Built once on intake, refreshable |
| `routing_rule` | Postgres, per project | Ordered conditions and one action; first match wins |
| `reply_target` | Postgres, per project | Minutes to first reply and to resolve, per priority, with business hours |

A conversation never turns into an issue or incident. It links to them.

## Intake

| Channel | Endpoint or mechanism | Identity |
|---|---|---|
| Browser snippet | `POST /api/v1/ingest/reports` with the project ingest key; captures text, optional screenshot, session id, last console errors and failed requests | `crowsnest.identify(id, traits)` in the app |
| Sentry feedback | Sentry envelope item `feedback` on the existing Sentry ingest | Sentry user context |
| PostHog survey | Capture event `survey sent` | `distinct_id` |
| Email | Per-project address; IMAP poll (`internal/inbox/imap`) or inbound webhook (`POST /api/v1/ingest/email/{provider}`) | From address |
| API | `POST /api/v1/projects/{project}/reports` with an API key; any language | Fields in the body |
| Bridges (later) | Slack or Discord channel, GitHub issue webhook, generic helpdesk webhook | Mapped per bridge |

Every channel produces the same normalised report and goes through the same
pipeline. Unknown or disabled project: `403` with a message naming the
project and module.

## Pipeline

Runs in the worker as jobs on the Postgres queue.

1. **Normalise and store** the message; create or reopen a conversation
   (email threads by `In-Reply-To`, the snippet by customer and 24 h window).
2. **Identify** the customer; attach the session id when present.
3. **Build context** (Full shape) - one ClickHouse query over the project's
   wide events for this session or user from `T-5 min` to `T`: errors with
   their issue ids, failed requests with trace ids, slowest spans on those
   traces, console errors, release, device, page. Lite shape stores what the
   snippet sent and links to issues by fingerprint.
4. **Link**: to issues whose fingerprint occurred in the session; to the open
   incident whose affected services or URLs match.
5. **Route**: evaluate routing rules (conditions on channel, text keywords,
   URL, service, linked issue, customer tier, business hours; actions:
   assign member, assign team round robin, assign current on-call, set
   priority, add label).
6. **Notify** the assignee through their notification preferences.
7. **Watch targets**: a reply or resolve target that will be missed raises an
   item on Home and, if configured, an alert.

## Closing the loop

- Issue linked to the conversation is resolved in a release that is deployed:
  a system message offers a prepared reply ("Fixed in 5.3.2, live since
  15:10"); the member sends it, or a project setting sends it automatically.
- Linked incident resolves: the same, with the status page link.
- Replies go back through the channel the customer used (email, snippet).

## UI

`/inbox` - three panes on desktop, one at a time on phones:

1. Queue: filters (Mine, Unassigned, All, Waiting on customer), sort by
   target, priority or newest, each row with reply-target meter, channel and
   linked issue or incident chip.
2. Conversation: messages and system events in one thread, composer with
   canned replies.
3. Context: customer card, what they saw (session strip with errors marked),
   linked issue and incident, failed requests, device and release.

## API (additions to `api/openapi.yaml`)

- `GET/POST /projects/{project}/conversations`, `GET/PATCH /conversations/{id}`
- `POST /conversations/{id}/messages`
- `POST /conversations/{id}/links` (issue or incident)
- `GET /conversations/{id}/context`
- `GET/POST/PATCH/DELETE /projects/{project}/routing-rules`
- `GET/PATCH /projects/{project}/reply-targets`
- `GET /customers/{id}` with conversations, sessions and issues

## Verification

- Contract test: a Sentry SDK feedback envelope becomes a conversation.
- Pipeline test: a report with a session that hit a known fingerprint links
  to that issue; a second report links to the same issue.
- Routing test: first-match semantics, round robin fairness, on-call lookup.
- Email threading test with `In-Reply-To` and `References`.
- Isolation test: a report with project A's key never reads project B's
  events.

# Custom events and telemetry

Any app can send crowsnest any event with any properties and measure it
however it likes. crowsnest does not know what an app measures: a coding
assistant counting tokens per provider, a shop counting checkouts per plan
and a worker timing jobs per queue all use the same table, endpoints and
screen. This page is the contract.

The current checkout has Postgres storage, PostHog, Segment and native HTTP
receivers, a read API and the `/events` screen. See [the handoff](../../HANDOFF.md)
for integration state. [The roadmap](../../ROADMAP.md#custom-events) tracks
project isolation and adoption of the shared spool.

The current receivers write directly to `app_events`; the project column
uses the legacy default for those writes, and read/measure paths lack
complete project scoping. Keep this receiver limited to trusted single-project
use until the scoped data path lands. See [tenancy](tenancy.md#remaining-inventory).

## Data model

One row per event in `app_events` (the older `events` table is the internal
audit log):

| Column | Meaning |
|---|---|
| `name` | What happened, up to 200 characters: `turn completed`, `checkout completed` |
| `ts` | When it happened. Defaults to the receive time; more than an hour ahead is replaced by it |
| `distinct_id` | Who or what did it (user, install, device). Drives unique counts |
| `props` | Free-form JSON object, up to 500 keys and 64 KB |
| `source` | `posthog`, `segment` or `http` |
| `project_id` | Tenant column added by the tenancy migration. Current writers use the compatibility default until ingest is scoped. |
| `key_id` | The API key that sent it, which names the app in the UI |
| `dedupe_scope` | The sending API key id, or `user:<id>` for a signed-in dashboard user |
| `dedupe_id` | PostHog `uuid`, Segment `messageId` or native `id`. A repeat from the same scope is ignored; the same id from another app or user is stored independently |

Nothing is declared up front. Property names, types and example values are
discovered from the newest 20,000 events (`GET /api/v1/events/schema`).

## Connections accepted

Each app gets its own API key with the `events:write` scope. The key is the
PostHog project key, the Segment write key or a Bearer token. It is hashed
at rest and never stored with the events.

| Protocol | Endpoint | Key goes in | Notes |
|---|---|---|---|
| PostHog capture | `/ingest/posthog/batch`, `/capture`, `/e`, `/i/v0/e`, `/track`, `/engage` (with or without a trailing slash) | `api_key` or `token` in the body, `properties.token`, or Bearer | posthog-js, posthog-node, posthog-python, posthog-go and any app with a configurable PostHog host. gzip (`Content-Encoding` or `?compression=gzip-js`), base64 and form `data=` bodies. lz64 is refused with 400 |
| PostHog flags | `/ingest/posthog/decide`, `/flags` | same | Answers "no flags, no recording" so SDKs start cleanly |
| Segment Tracking API | `/ingest/segment/v1/batch`, `/import`, `/track`, `/page`, `/screen`, `/identify`, `/group`, `/alias` | `writeKey` in the body or Basic auth username | Segment and RudderStack libraries. `page` becomes `Page viewed`, `screen` becomes `Screen viewed`, `context` is kept under `props.context` |
| Native HTTP | `POST /api/v1/events` (OpenAPI: `ingestEvents`) | Bearer | `{"events":[{"id","name","time","distinctId","properties"}]}` or one event. Signed-in users can send too (the "Send a test event" button) |

CORS is open on `/ingest/*` so browser SDKs work from any origin.

Planned receivers and mappings

- **OTLP logs and spans with GenAI attributes** (v2.0): `gen_ai.usage.input_tokens`,
  `gen_ai.usage.output_tokens`, `gen_ai.provider.name`, `gen_ai.request.model`
  map to properties, so OpenTelemetry-instrumented LLM apps need no new SDK.
- **Generic JSON webhook with a field mapping** (v1.1, with ingest keys), for
  tools that can only post their own JSON.

## Limits and answers

| Limit | Value | Answer when exceeded |
|---|---|---|
| Events per request | 2,000 | 413 |
| Request body (decompressed) | 10 MB | 413 |
| Event size | 64 KB, 500 properties | Event dropped and counted |
| Name, distinct id, dedupe id | 200 characters | Event dropped and counted |
| Rate | 120,000 events per minute per key | 429 with `Retry-After` |

Other answers: 400 for a malformed body or when every event is invalid,
401 for a missing or unknown key, 403 for a key without `events:write`,
503 when storage is down (SDKs retry). A partial batch stores the valid
events and reports `dropped` with the first reason. PostHog answers
`{"status":1}` and Segment `{"success":true}` as their SDKs expect.

## Measuring

`POST /api/v1/events/query` answers one question:

- **Measure:** `count`, `unique` (distinct ids), `sum`, `avg`, `min`, `max`,
  `p50`, `p95`, `p99` of a numeric property.
- **Property paths** are dotted (`usage.input_tokens`, up to 5 levels), so
  nested JSON works without flattening.
- **Split by** any property; the top 8 groups come back, and for `count`
  and `sum` the rest fold into `Other`.
- **Filters:** up to 5, `eq` or `neq`.
- **Window:** up to 90 days, at most 500 buckets.

The `/events` screen writes the question as a sentence ("Total inputTokens
in turn completed split by provider"), keeps it in the URL so it can be
shared, and lets you click a group to keep only it and split it further
(provider, then model).

## Example: an AI coding assistant

An assistant that already reports usage to PostHog (provider, model,
reasoning effort, outcome, duration, input and output tokens) can report to
crowsnest with no code change. T3 Code, for example, sends PostHog
`/batch/` requests to `T3CODE_TELEMETRY_HOST` with `T3CODE_TELEMETRY_KEY`:

```sh
T3CODE_TELEMETRY_HOST=https://crowsnest.example.com/ingest/posthog
T3CODE_TELEMETRY_KEY=cn_...   # an API key with events:write
```

Its retries are deduplicated by event `uuid`, and 400, 401 and 413 are
treated as final, which matches the answers above. Then on `/events`:

- Total `inputTokens` in `turn completed` split by `provider`
- Click `anthropic`, the split moves to `model`
- p95 `durationMs` split by `provider`, filtered to `outcome is completed`

## Privacy

- Values under keys that look personal or secret (email, phone, password,
  token, API key, cookie, session id, card number, IBAN, address, IP, names)
  are stored so filters and unique counts still work. The recent-event and
  schema-example paths mask these values as `(hidden)`. Counts such as `inputTokens`
  are not caught: `token` only matches at the end of a key.
- The current cleanup follows global retention days in Settings. Per-project retention is pending.
- Per-project field roles (mark a property as personal, as money, as a
  duration) and saved measures remain v1.1 work. The current masking rules apply to every app.

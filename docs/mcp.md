# MCP server

crowsnest exposes read-only [Model Context Protocol](https://modelcontextprotocol.io/)
tools at `POST /api/v1/mcp` whenever `crowsnest serve` is running, plus a
small opt-in set of safe operational writes. The endpoint uses the
streamable HTTP transport in stateless mode. It lets an authorized agent
inspect inventory without receiving a dashboard session.

Create an API key in **Settings > API** with the `mcp:read` scope for inventory.
For writes, use a separate key with the opt-in `mcp:write` scope; request both
scopes when a client needs inventory and writes. The scopes are independent:
a write-only key receives only write tools, and a read-only key never receives
write tools. Write access requires the literal `mcp:write` scope; wildcard
scopes never grant it. Bearer keys must belong to an owner or admin to write. Cookie
dashboard sessions remain read-only; their POSTs still require
`X-Crowsnest-CSRF`. Bearer automation uses `Authorization` and does not use the
cookie CSRF header.

Client configuration formats vary; the important values are the URL and bearer
token:

```json
{
  "mcpServers": {
    "crowsnest": {
      "type": "http",
      "url": "https://monitor.example.com/api/v1/mcp",
      "headers": {
        "Authorization": "Bearer <api-key>"
      }
    }
  }
}
```

Store the API key in the client's secret mechanism. Do not commit it to the
crowsnest repository or a shared client configuration. Because the endpoint is
stateless, GET and DELETE deliberately return 405; MCP clients only need POST.

The server uses the official Go MCP SDK v1.9.1. That SDK supports protocol
revision `2026-07-28` and the legacy initialization-based revisions back to
`2024-11-05`.

## Read tools

| Tool | Read |
|---|---|
| `get_overview` | Domain, monitor-state and incident counts |
| `list_domains` | Tracked domains, tags, verification state and expiry thresholds |
| `get_domain` | One domain, latest confirmed intelligence snapshots, confirmed changes and linked monitors |
| `list_monitors` | Monitors, current state, scheduling and regional quorum settings |
| `get_monitor` | One monitor by exact `id` or `name`, recent local checks, latest regional checks, 90-day rollups and incidents |
| `list_incidents` | Incidents filtered by monitor, state and limit |
| `get_incident` | One incident with up to 100 newest timeline events |
| `get_status_page` | Status page groups resolved to current monitor states |
| `list_issues` | Error issues filtered by status, level, environment, release, and search query (requires `issues` module) |
| `get_issue` | One error issue with latest event details, frames, tags, and breadcrumbs (requires `issues` module) |
| `query_metrics` | Read-only PromQL instant or range query scoped to the active project (requires the `metrics` module enabled and a configured TSDB) |

`get_monitor` accepts `resultLimit` (1-100, default 20). Results contain only
status, latency, timestamps, region and whether an error was recorded.

## Safe write tools

Write tools are registered only for an authorized `mcp:write` bearer key. They
use IDs rather than ambiguous names and never accept monitor configuration,
notification targets, credentials, arbitrary SQL or an outbound request.

| Tool | Input | Confirmation |
|---|---|---|
| `pause_monitor` | `id`, `idempotencyKey`, `confirm: true` | Required; pausing suppresses checks and alerts |
| `resume_monitor` | `id`, `idempotencyKey` | Not required |
| `resolve_incident` | `id`, `text`, `idempotencyKey`, `confirm: true` | Required; resolves an open incident and adds its resolution note |
| `add_incident_event` | `id`, `text`, `idempotencyKey` | Not required; appends one timeline note |

Every write requires an `idempotencyKey` of 1-128 ASCII letters, digits, dot,
underscore, colon, tilde or hyphen. Repeating the same actor, key and request
returns the original result without another mutation or audit row. Reusing a
key for a different request is rejected. Timeline and resolution notes are
trimmed and limited to 2000 Unicode characters. Pause and resolve require
explicit confirmation. Write tools are annotated `readOnlyHint: false`,
`idempotentHint: true` and `openWorldHint: false`; pause and resolve also carry
`destructiveHint: true`.

Each successful write inserts an `mcp.write` record into the existing `events`
audit log and a receipt in `mcp_write_receipts` in one transaction. Receipts
make retries safe even if the original response was lost; failed or conflicting
calls roll back both the mutation and audit record.

## Data boundary

MCP is mounted under the authenticated v1 router and uses its resolved
project context. See [tenancy](platform/tenancy.md#api) for cookie, project
key and workspace-wide key selection. Verify scope with
[the HTTP tests](../internal/api/mcp_write_test.go).

The server never exposes secrets or low-value credentials:

- domain verification tokens are never returned;
- monitor configs are never returned, so push tokens, headers and authentication
  settings are not exposed;
- notification channel targets and configs are not exposed;
- URL userinfo, query strings and fragments are removed from monitor targets;
- write results contain only resource IDs, state, timestamps and retry/change
  metadata, never the submitted note or configuration.

Domain snapshots are report data and can include public DNS, certificate,
header, hosting and SEO content. Raw check detail JSON and free-text check
errors are never returned because they can echo target credentials, monitor
configuration or response data. Issue `mcp:read` keys only to clients and models
trusted with the operational inventory above, and issue `mcp:write` keys only
to clients that need the explicitly allowlisted operations. Revoke a key when
the client no longer needs it.

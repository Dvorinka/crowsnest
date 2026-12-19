# MCP server

crowsnest exposes read-only [Model Context Protocol](https://modelcontextprotocol.io/)
tools at `POST /api/v1/mcp` whenever `crowsnest serve` is running. The endpoint
uses the streamable HTTP transport in stateless mode. It lets an authorized
agent inspect inventory without receiving a dashboard session.

Create an API key in **Settings > API** with the `mcp:read` scope, then
configure the HTTPS endpoint in the MCP client. Client configuration formats
vary; the important values are the URL and bearer token:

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

## Tools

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

`get_monitor` accepts `resultLimit` (1-100, default 20). Results contain only
status, latency, timestamps, region and whether an error was recorded.

## Data boundary

The server is read-only. It exposes no write tools, does not enqueue checks,
and does not mutate inventory.

Even for reads, it deliberately withholds secrets and low-value credentials:

- domain verification tokens are never returned;
- monitor configs are never returned, so push tokens, headers and authentication
  settings are not exposed;
- notification channel targets and encrypted channel configs are not exposed;
- URL userinfo, query strings and fragments are removed from monitor targets.

Domain snapshots are report data and can include public DNS, certificate,
header, hosting and SEO content. Raw check detail JSON and free-text check
errors are never returned because they can echo target credentials, monitor
configuration or response data. Issue `mcp:read` keys only to clients and models
trusted with the operational inventory above, and revoke a key when the client
no longer needs it.

Safe write tools are intentionally absent in this slice. They need a separate
allowlist, audit trail and confirmation model before they belong in an agent
control surface.

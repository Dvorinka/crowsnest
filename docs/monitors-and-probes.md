# Monitors, probes, and operational features

This guide covers detailed configuration for Core monitoring capabilities,
regional probes, accounts, imports, exports, geolocation, and homepage
screenshots. See [docs/install.md](install.md) for deployment and
[docs/config-as-code.md](config-as-code.md) for managing resources as YAML.

## Organisation accounts

The first-run setup creates the owner. In **Settings > Users**, the owner can
create, change, and remove admin and viewer accounts. Changing a user's role
ends their active sessions and revokes their API keys. Viewers can sign in to
read the dashboard without mutation rights.

Optional OIDC single sign-on is configured with `OIDC_ISSUER`,
`OIDC_CLIENT_ID`, and `OIDC_CLIENT_SECRET` (all three set together) and keeps
local password login available as a fallback.

## Regional probes

Set the same random `CROWSNEST_PROBE_TOKEN` of at least 32 characters on the
crowsnest server and each trusted probe. Run the server with its scheduler
enabled. On each probe, set:

| Variable | Example |
|---|---|
| `CROWSNEST_PROBE_SERVER` | `https://monitor.example.com` |
| `CROWSNEST_PROBE_REGION` | `eu-west` |
| `CROWSNEST_PROBE_NAME` | `eu-west-1` (defaults to the region) |

Run `crowsnest agent --checks-only` (or its alias `crowsnest probe`) on the
remote machine. It needs no database and uses the probe API for assignment and
quorum. Remote connections use TLS and your HTTPS reverse proxy must pass
WebSocket upgrades. A probe applies the same private-target policy and optional
connection profiles as a worker; set those on the probe for monitors that need
them.

In **Settings > Probes**, verify that probes are connected. Assign region
labels when adding a monitor or in **Regional checks** on its detail page. The
server sends each round to one probe per assigned region. The minimum report
count and failure quorum control when those results can change the monitor's
status. Recovery requires enough non-failing votes that the missing regions
could no longer meet the failure quorum. An inconclusive round leaves the
previous status and incident in place. Regional checks are dispatched by the
server process holding the probe connections.

## Database monitors

Create a PostgreSQL, MySQL, or Redis monitor and enter an uppercase connection
profile such as `APP`. Set the matching variable in the environment of the
process running the check. The dashboard and API store only the profile name.

| Variable for profile `APP` | Example value |
|---|---|
| `CROWSNEST_MONITOR_POSTGRES_APP` | `postgres://monitor:PASSWORD@db.example.com:5432/app?sslmode=verify-full` |
| `CROWSNEST_MONITOR_MYSQL_APP` | `monitor:PASSWORD@tcp(db.example.com:3306)/app?tls=true` |
| `CROWSNEST_MONITOR_REDIS_APP` | `rediss://monitor:PASSWORD@cache.example.com:6379/0` |

Use a dedicated monitoring account with minimal read privileges. For targets
on a private network, set `CROWSNEST_ALLOW_PRIVATE_TARGETS=true` on a worker
you trust to reach that network. In Docker Compose, pass profile variables
into the container environment.

## gRPC and MQTT monitors

For gRPC health checks, enter a target such as `grpcs://api.example.com:443`.
Append a service name (for example `/example.Api`) to check that service's
health. Use `grpc://` on a trusted network when the endpoint uses plaintext.
Default ports are `443` for TLS and `50051` for plaintext.

For MQTT, enter a connection profile such as `BROKER` and set
`CROWSNEST_MONITOR_MQTT_BROKER` on the worker (for example
`mqtts://monitor:PASSWORD@broker.example.com:8883`). The check opens a clean
MQTT 5 session and disconnects without publishing or subscribing. The `mqtt://`
and `mqtts://` schemes default to ports `1883` and `8883`.

## NTP, SNMP and real-browser monitors

Crowsnest ships 18 check types: the 15 above plus NTP, SNMP and browser.

- **NTP** sends one SNTP client request over UDP through `internal/safenet`
  (default port `123`; target is `host` or `host:port`) and reports
  `offsetMs`, `roundTripMs`, `stratum`, `version`, `serverTime` and the leap
  indicator. No reply within the monitor timeout, a non-server mode or a
  stratum of 0/16 marks the check down.
- **SNMP** performs an SNMP v2c GET with an original minimal BER codec over
  UDP (default port `161`). Target syntax is either a full URL:
  `udp://switch.example:161/1.3.6.1.2.1.1.3.0?community=public`, or a plain
  `host[:port]` with `config.oid` and optional `config.community` (default
  `public`). Numeric (`integer`, `counter32`, `gauge32`, `timeticks`,
  `counter64`), octet-string, OID and IP address values are returned in the
  evidence fields; `config.expected` compares the string value. Non-zero
  error-status, exceptions, malformed BER and timeouts mark the check down.
  Community strings are never stored in check result details or logs.
- **Browser** loads the page in the optional headless Chromium configured by
  `CROWSNEST_CHROMIUM_PATH` on the worker/server. Browser traffic goes through
  a local proxy that routes every request and CONNECT tunnel through
  `internal/safenet`, so private destinations are still blocked by default.
  The check reports `statusCode`, `title`, `finalUrl` and optional rendered-DOM
  keyword presence (`config.keyword`); default success is any 2xx, or
  `config.acceptedStatuses`. Chromium is launched with argv only (no shell).
  The sandboxed launch is tried first; in unprivileged containers where the
  Chromium sandbox cannot create namespaces the check retries once without the
  sandbox and records `sandboxDisabled: true` in the result details. When
  `CROWSNEST_CHROMIUM_PATH` is unset the check fails with an explicit setup
  reason instead of passing silently.

## Chart range downsampling

`GET/POST /api/v1/query_range` accept optional `maxPoints` (or its alias
`pixels`) between 1 and 11,000. When present, the server raises the effective
step to `ceil((end - start) / maxPoints)` on whole seconds, never making it
finer than the requested `step`, and returns `X-Crowsnest-Step-Seconds`. The
Prometheus matrix response shape is unchanged; timestamps sit on the coarser
step and peaks remain visible at that resolution. Example: 200 series over
24h on a 1440 px chart with `pixels=1440` returns at most 1,441 points per
series (about 288 points for the default 5-minute step), well under the ~3,000
point budget. Without `maxPoints`, the existing exact-step contract and the
11,000-point guard are preserved. The dashboard hook passes `maxPoints=3000`
by default so a chart never receives more points than its canvas can draw.

## Import, export, and Prometheus metrics

Import an Uptime Kuma backup JSON in **Settings > Import** or with
`POST /api/v1/import/uptime-kuma`. Supported monitor types map to crowsnest
checkers, inactive monitors stay paused, duplicates are skipped, and the
response lists anything that could not be imported. Push monitors receive new
crowsnest push tokens.

For SQLite imports (Uptime Kuma and Beszel PocketBase), Prometheus rules and
scrape configs, and Alertmanager mappings, see
[docs/platform/migration.md](platform/migration.md).

The Domains page can export a spreadsheet CSV. `GET /api/v1/export` returns a
machine-readable JSON export; API keys need `domains:read` plus
`monitors:read` for JSON, while CSV needs only `domains:read`. Treat exports as
sensitive: they include domain verification tokens and monitor configs.

`GET /metrics` exposes Prometheus text metrics when called with a Bearer API
key carrying the `metrics:read` scope. Browser navigation to `GET /metrics`
with `Accept: text/html` serves the dashboard Explorer UI.

## Hosting geolocation

Set `CROWSNEST_MMDB_ASN` and `CROWSNEST_MMDB_CITY` to local ASN and city MMDB
files. In a container, mount the files read-only and pass their container
paths. Refresh a domain to populate its hosting report. The map uses original
crowsnest dark/light SVG basemaps and approximate IP locations from the city database.

## Homepage screenshots

To enable capture, run crowsnest as a non-root user on a host with sandboxed
Chromium and set `CROWSNEST_CHROMIUM_PATH` to the browser executable. The
default container image runs with capture disabled; existing screenshots
remain viewable when capture is disabled. Domain reports capture HTTPS
homepages on port 443, and PNGs are stored in PostgreSQL backups.

# Porting map

Which source file becomes which crowsnest file. Paths on the left are
relative to each source repository. Every ported file starts with a one-line
header naming its source (see `NOTICE`). Rewrite, do not transliterate: keep
the behaviour and the edge cases, use Go idioms on the server and our
component set on the client.

`D` = `jakejarvis/domainstack.io`, `B` = `Dvorinka/beszel`, `K` = `louislam/uptime-kuma`.
Platform sources (v1.1 onward): `H` = `henrygd/beszel` (upstream of `B`),
`PR` = `prometheus/prometheus`, `OC` = `open-telemetry/opentelemetry-collector-contrib`,
`P` = `PostHog/posthog`, `PJ` = `PostHog/posthog-js`, `R` = `rrweb-io/rrweb`,
`SD` = Sentry developer docs and SDKs (`getsentry/sentry-go`, `getsentry/sentry-javascript`),
`DD` = `DataDog/datadog-agent`.

Check the licence matrix at the end before reading any new source.

## Core destinations

Use the source header in the destination and [NOTICE](../NOTICE) to verify
attribution. Source paths below point to upstream behavior and may differ
by tag. See [the project map](project-map.md) for Go package and UI owners.

| Upstream source area | Current crowsnest destination | Behavior |
|---|---|---|
| Domainstack safe-fetch package | [Safe networking](../internal/safenet/) | Validate addresses before dialing, preserve redirect and size caps |
| Beszel fork domain WHOIS, domainstack registration and lookup | [Registration](../internal/intel/registration.go) | RDAP, WHOIS fallback and normalized response |
| Domainstack DNS, TLS, hosting, headers, favicon and verification | [Domain intelligence](../internal/intel/) | Direct DNS, TLS checks, local MMDB/cache, verification and HTTP grading |
| Domainstack and Beszel provider catalogs | [Embedded provider rules](../internal/intel/providers.yaml) | Name, header, certificate and IP matching |
| Domainstack change and expiry workflows | [Tracking](../internal/track/snapshots.go), [domain worker](../internal/work/domain.go) | Two-observation change confirmation, thresholds and deduplication |
| Beszel domain/monitor scheduling | [Scheduler](../internal/jobs/scheduler.go) | Per-section cadence, jitter, due-monitor scheduling |
| Domainstack shadcn components | [Shared UI](../web/src/components/ui/) | Base UI primitives and attributed wrappers |
| Domainstack layout, domain list/detail, shortcuts and calendar | [App shell](../web/src/components/app-shell.tsx), [pages](../web/src/pages/), [command palette](../web/src/components/pennant/Palette.tsx) | Domain and calendar workflows on the Pennant design |
| Beszel checkers and heartbeat; Kuma monitor option semantics | [Checkers](../internal/check/), [monitor handlers](../internal/api/monitors.go), [monitor worker](../internal/work/monitor.go) | Check options, push tokens, retries and regional checks |
| Beszel incident, maintenance, calendar, status page and badge behavior | [API handlers](../internal/api/), [store](../internal/store/) and [workers](../internal/work/) | Incident history, suppression, ICS and public status |
| Beszel and Kuma notification providers | [Delivery adapters](../internal/notify/), [worker](../internal/work/notify.go) | Event matching, provider payloads, outbox, tests and retries |
| Beszel subdomain discovery | [Subdomains](../internal/intel/subdomains.go) | Certificate transparency and DNS |
| Kuma backup JSON and SQLite layouts | [Import entry points](../internal/api/import.go), [SQLite tables](../internal/api/kuma_sqlite_tables.go), [CLI](../cmd/crowsnest/import.go) | Source identities and supported mapping rules in the [migration guide](platform/migration.md#uptime-kuma) |
| Beszel fork PocketBase domains and website monitors | [Domain importer](../internal/api/beszel_import.go), [website monitor importer](../internal/api/beszel_monitors.go) | Read-only input mapping and source-ID reconciliation |
| Beszel MCP behavior | [MCP server](../internal/mcp/) | Authorized inventory and later scoped operational writes |

## Platform (v1.1 and later)

The entries below propose destinations for upcoming work. Check the
[project map](project-map.md) and [roadmap](../ROADMAP.md) for what exists.
Confirm the upstream tag, path and licence before using source. Include the
reference in the file header.

| Source | Proposed destination | Notes |
|---|---|---|
| `H agent/` collectors (system, cpu, memory, disk, network, sensors, gpu, battery, smart) | `internal/agent/collect/` | Keep per-OS behaviour and quirks; drop the SSH server; port from upstream `H`, not the fork |
| `H agent/docker*.go` | `internal/agent/collect/docker.go` | Docker and Podman sockets, container stats deltas |
| `H internal/entities/` stats structs | `internal/agent/proto/` | Become CBOR frames; keep field meaning so the beszel adapter can translate |
| `H internal/hub/` agent connection handling | `internal/ingest/agentproto/beszel.go` | Adapter for existing agents during migration only |
| `PR tsdb/`, `promql/`, `storage/remote/`, `scrape/`, `prompb/`, `model/rulefmt/` | `internal/metrics/` | Imported as Go modules, not copied. `rulefmt` parses rule files for import |
| `OC exporter/clickhouseexporter/` table definitions | `internal/telemetry/migrations/` | Keep column names (`Timestamp`, `TraceId`, `SpanAttributes`, ...) so OTel tooling and queries carry over; add `EntityIds` |
| `go.opentelemetry.io/proto/otlp`, `OC pkg/pdata` | `internal/ingest/otlp/` | Dependencies |
| `SD` envelope, event payload, grouping and release-health docs | `internal/ingest/sentry/`, `internal/errors/` | Written from the documentation; envelope fixtures captured from real SDKs |
| `SD` SDKs | `internal/ingest/sentry/contract_test.go` | Drive contract tests, not shipped |
| `P` capture service (`rust/capture/` and the Python capture path) | `internal/ingest/posthog/` | Behaviour reference for payload variants (gzip, base64, lz64 compression, batch shapes); MIT parts only |
| `P` ClickHouse schema for events and persons | `internal/telemetry/migrations/` | Reference for column choices; never `ee/` |
| `PJ` dist bundle | `web/public/static/` | Vendored, version pinned, served for `api_host` users |
| `R packages/rrweb`, `packages/rrweb-player` | `web/src/modules/replays/` | npm dependencies |
| `DD comp/dogstatsd/` | `internal/agent/statsd/` | Parser semantics: tags, sample rates, distributions |
| Grafana dashboard JSON model (public docs) | `internal/importer/grafana/` | Written from the documented format; no Grafana code |
| Alertmanager config format (public docs) | `internal/importer/alertmanager/` | Format only |

## Do not port

- `D packages/polar`, `packages/auth` (Better Auth), `packages/redis`, `packages/blob`, `packages/email` (Resend), `apps/web/components/chat` (AI), `analytics`, `consent`, all `upgrade`/`quota`/`subscription` components.
- `B` PocketBase collections and hooks. Server-metrics code now comes from upstream `H` (see Platform).
- Anything under `P ee/` (PostHog Enterprise licence).
- Code from FSL, BSL or AGPL projects (Maple, Rustrak server, Sentry server and Relay, Grafana, Loki server). Read them for behaviour; write ours from specs and observed behaviour.
- `coreplanelabs/loglane` code and `@loglane/logos` assets. Read public behaviour only; write span identity and service-map behaviour from OTel semantic conventions and licence-reviewed assets.
- `K` Socket.IO server, Vue frontend, SQLite/MariaDB layer.

## Licence matrix

| Project | Licence | What we may do |
|---|---|---|
| domainstack (`D`) | MIT | Port with header and `NOTICE` entry |
| beszel (`H`, `B`) | MIT | Port agent collectors and hub logic |
| Uptime Kuma (`K`) | MIT | Port option semantics and payloads |
| Prometheus (`PR`), Alertmanager | Apache-2.0 | Import as libraries; keep `NOTICE` |
| OpenTelemetry Collector and proto (`OC`) | Apache-2.0 | Import; reuse schema definitions |
| PostHog (`P`) outside `ee/` | MIT | Port behaviour and schema ideas with header |
| PostHog `ee/` | PostHog Enterprise licence | Do not read for porting |
| posthog-js (`PJ`), rrweb (`R`) | MIT | Vendor or depend |
| Sentry SDKs | MIT | Depend in tests; capture fixtures |
| Sentry server, Relay | FSL or BSL, converting to Apache-2.0 after the change date | Behaviour reference only; a tag past its change date may be ported, after checking its own `LICENSE` |
| datadog-agent (`DD`) | Apache-2.0 | Port parser logic with header |
| Maple | FSL-1.1-ALv2 (competing use excluded) | Behaviour reference only |
| Loglane | PolyForm Noncommercial 1.0.0 | Behaviour reference only; no code or assets |
| Rustrak server | AGPL-3.0 | Behaviour reference only; its MIT client may be used in tests |
| Grafana, Loki server | AGPL-3.0 | Formats and public docs only; check the licence of any client package before use |
| Datadog SaaS | Proprietary | Public docs only |

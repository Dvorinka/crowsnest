# API versions and compatibility

The HTTP contract lives in [OpenAPI](../api/openapi.yaml). Every running
instance serves its copy at `/openapi.yaml`. The dashboard client is generated
from the same contract. An integration can use the document served by its
instance to discover which operations that installation supports.

## Stability promise

Starting with crowsnest 1.0, the documented `/api/v1` contract stays backward
compatible within that API major version:

- Existing HTTP methods, paths, operation IDs, authentication requirements,
  resource identifiers, and documented response status and error codes are
  preserved.
- Response fields retain their names, types, nullability and meaning. Closed
  enumerations retain their documented values. Clients should ignore additional
  response fields.
- Updates can add endpoints, response fields, or optional request fields.
  They can fix behavior that contradicts the documented contract. A
  security fix may also require immediately restricting unsafe behavior.
- Removing an operation, requiring a new input, or changing the meaning of
  a documented field requires a new API major version. A superseding API
  runs alongside the previous major until a published migration window ends.

When deprecating an operation, mark it `deprecated` in OpenAPI and document
its replacement, any known differences, and the planned removal version or
date. Keep the existing behavior during the deprecation window.

## Release and upgrade policy

Application releases and API majors are separate. A new application release
can continue serving `/api/v1`. The OpenAPI `info.version` identifies the
contract revision. A patch corrects the contract without adding capabilities,
a minor revision adds compatible capabilities, and a major revision accompanies
an incompatible API major.

Review changes to the OpenAPI contract alongside their handlers and tests.
Document the selector, scope and module-related errors on affected
operations. See [tenancy](platform/tenancy.md#api) for the current header,
API-key and resource resolution rules. CI checks that registered API routes match the contract and that regeneration
leaves the dashboard client unchanged. For compatible changes, keep exercising
existing request forms as well as the new ones.

Check the running instance's `/openapi.yaml` and the release notes for the
exact version deployed. A roadmap item, an unreleased commit on `main`, and a
published release tag are distinct states; verify the target tag and its
upgrade path before pinning integrations. See [CHANGELOG.md](../CHANGELOG.md)
and [HANDOFF.md](../HANDOFF.md) for current release state.

PostgreSQL tables, job payloads, and internal probe messages are implementation
details. Upgrade the server, workers, and probes together, take a
[backup](backup-restore.md) before applying migrations, and use the schema
supported by the deployed release.

## Automated breaking-change gate

`go run ./tools/openapicheck` (library: `internal/surface.BreakingChanges`)
compares `api/openapi.yaml` against the merge-base with `origin/main` (or
`7f0a7f8` when `origin/main` is unavailable; pass `-base <ref>` to choose) and
exits non-zero when it finds a backward-incompatible change:

- removed or renamed operations (`operation_removed`, `operation_renamed`)
- removed response codes or response media types
- newly required request fields, request bodies or query/path/header
  parameters (including required fields inside resolved request schemas)
- type changes, enum narrowing and min/max or length constraint narrowing
- removed fields from request/response/property schemas and removed named
  component schemas

Additive changes (new operations, optional request fields, new response
fields/codes, widened enums, optional parameters) pass. Unit coverage is in
`internal/surface/breaking_test.go`. CI runs the gate on every pull request
against its base branch (`Breaking OpenAPI gate` in
[ci.yml](../.github/workflows/ci.yml)); locally run:

```sh
go run ./tools/openapicheck
go run ./tools/openapicheck -base origin/main -json
```

Current branch (`ui/daily-use-overhaul`) vs `7f0a7f8`: **0 breaking changes**;
the contract grew from 265 to 303 operations (219 paths vs 192) through new
operations and additive fields only.

## Supported ingest protocol versions

Ingest receivers are versioned contracts of their upstream wire formats, not
`/api/v1` JSON operations. The tested and supported versions on this candidate
are:

| Protocol | Endpoint | Versions and clients exercised | Compatibility check |
|---|---|---|---|
| PostHog capture | `/ingest/posthog/*`, root `/capture`, `/e`, `/batch`, `/track`, `/engage` | Legacy capture (event array, `api_key`/`token` in body or query) and Capture V1 `/i/v1/analytics/events`, `/i/v1/ai/events` (`posthog-node` 6.x fixture, `posthog-js`, `posthog-python`, `posthog-go` paths); gzip/base64/lz64 bodies | `just sdk-contract` (pinned SDKs), `FuzzPostHogDecode` |
| PostHog flags/config | `/ingest/posthog/decide`, `/ingest/posthog/flags`, root `/decide`, `/flags` | Decide v3/v4 JSON (`featureFlags`, `flags`, `featureFlagPayloads`, recording config); posthog-js and posthog-node request shapes | `FuzzPostHogDecode`, API flags tests |
| Segment Tracking API | `/ingest/segment/v1/{batch,import,track,page,screen,identify,group,alias}` | Tracking API v1 with write key in body or Basic auth (`@segment/analytics-node` 3.x fixture) | `just sdk-contract`, `FuzzSegmentDecode` |
| Sentry envelopes and store | `/api/{project_id}/envelope/`, `/api/{project_id}/store/`, `/api/{project_id}/security/` | Envelope items `event`, `transaction`, `attachment`, `session`, `sessions`, `client_report`, `check_in`, `user_report`; legacy store; `sentry-go`, `@sentry/browser`, `@sentry/node`, `sentry-python` pinned fixtures; `sentry-cli` artifact bundles | `just sentry-contract`, error fuzz targets |
| OTLP/HTTP | `/otlp/v1/metrics`, `/otlp/v1/traces`, `/otlp/v1/logs` | OpenTelemetry protobuf and JSON over HTTP with gzip/identity; cumulative and delta metrics; gRPC is not exposed | OTLP fuzz targets (`internal/telemetry`, `internal/metrics`) |
| Prometheus remote write | `/write` | Remote write 1.0 and 2.0 | `FuzzDecodeRemoteWrite` |
| Prometheus HTTP query API | `/api/v1/query`, `/query_range`, `/series`, `/labels`, `/label/{name}/values`, `/metadata` | Prometheus data-source HTTP contract (Grafana Prometheus data source isolation test) | `internal/api/soundings_test.go` |
| Loki push | `/loki/api/v1/push` | Loki push API v1 JSON and protobuf snapshots | API log tests |
| Syslog | `CROWSNEST_SYSLOG_UDP_ADDR` / `TCP_ADDR` | RFC 5424 and RFC 3164 over UDP/TCP/TLS, allowlisted sources | `FuzzParseMessage`, `FuzzParseAllowlist` |
| StatsD / DogStatsD | agent `CROWSNEST_STATSD_ADDR` | Line protocol forwarded via agent remote-write frames | agent tests |
| crowsnest custom events | `POST /api/v1/events` | Native JSON batch (see OpenAPI and `events` contract) | `FuzzNativeDecode` |
| Importers | `crowsnest import uptime-kuma`, `beszel` | Uptime Kuma backup JSON and SQLite; Beszel PocketBase SQLite (tested fixture schemas) | importer tests and fuzz targets |

A receiving change that breaks an accepted upstream version needs a new
receiver path or an explicit compatibility window in the changelog; see
[development.md](development.md) for the evidence a new ingest protocol needs.

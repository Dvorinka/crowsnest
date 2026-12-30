# Configuration and settings contract

Status: implemented on branch `ui/daily-use-overhaul` (2026-12-30); roadmap
boxes stay unchecked until the work lands on integrated `main`. This document
defines the shared contract; the implementation lives in `internal/settings`
(registry, sealing, managed ENV file, resolver), migration
`20261230030000_runtime_settings.sql`, `internal/api/settings_runtime.go`,
`internal/cli/settings.go`, the MCP settings tools/resources, and the Settings
> Runtime UI. The roadmap remains in [ROADMAP.md](../ROADMAP.md).

## Registry (implemented)

The typed registry in `internal/settings/registry.go` is the single source of
truth for every non-bootstrap runtime setting. `GET /api/v1/settings/schema`
and the `crowsnest://settings/schema` MCP resource expose it. Each entry
declares key (the ENV variable name), type (`string`, `url`, `bloburl`,
`hostport`, `cidrlist`, `bool`, `int`, `duration`, `bytes`, `pathlist`,
`enum`), group, default, validation, secret flag, hot/restart behavior,
description and unit/min/max bounds. Stored overrides live in the
`runtime_settings` table and are sealed with AES-256-GCM using a key derived
from `CROWSNEST_SECRET_KEY`; secret values are redacted from API, CLI, MCP,
audit and UI output.

Covered runtime keys (also listed in [install.md](install.md)):

- General: `CROWSNEST_PUBLIC_URL`, `CROWSNEST_LOG_LEVEL`,
  `CROWSNEST_SECURE_COOKIES`, `CROWSNEST_CHROMIUM_PATH`
- Network and domains: `CROWSNEST_DNS_RESOLVER`,
  `CROWSNEST_ALLOW_PRIVATE_TARGETS`, `CROWSNEST_MMDB_ASN`,
  `CROWSNEST_MMDB_CITY`, `CROWSNEST_CRTSH_ENABLED`, `CROWSNEST_RDAP_ENABLED`
- Storage: `CROWSNEST_BLOB_URL`, `CROWSNEST_SPOOL_DIR`,
  `CROWSNEST_SPOOL_MAX_BYTES`, `CROWSNEST_METRICS_DIR`
- Metrics: `CROWSNEST_METRICS_RETENTION`, `CROWSNEST_METRICS_MAX_BYTES`,
  `CROWSNEST_METRICS_MAX_SERIES_PER_METRIC`,
  `CROWSNEST_METRICS_REMOTE_WRITE_URL`, `CROWSNEST_METRICS_REMOTE_QUERY_URL`,
  `CROWSNEST_SCRAPE_FILE_SD_ROOTS`, `CROWSNEST_SCRAPE_DOCKER_SD_SOCKETS`
- Telemetry: `CROWSNEST_CLICKHOUSE_URL`, `CROWSNEST_CLICKHOUSE_READ_URL`,
  `CROWSNEST_INBOX_IMAP_URL` (secret)
- Ingest: `CROWSNEST_SYSLOG_UDP_ADDR`, `CROWSNEST_SYSLOG_TCP_ADDR`,
  `CROWSNEST_SYSLOG_ALLOWLIST`, `CROWSNEST_SYSLOG_PROJECT`,
  `CROWSNEST_SYSLOG_TLS_CERT`, `CROWSNEST_SYSLOG_TLS_KEY`,
  `CROWSNEST_SYSLOG_TLS_CA`
- Notifications and auth: `SMTP_URL` (secret), `OIDC_ISSUER`,
  `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET` (secret)

Bootstrap-only ENV exceptions are `DATABASE_URL`, `CROWSNEST_SECRET_KEY`,
`CROWSNEST_ADDR`, `CROWSNEST_DATA_DIR`, `CROWSNEST_ROLES`,
`CROWSNEST_ENV_FILE`, per-probe `CROWSNEST_PROBE_*`, per-agent
`CROWSNEST_AGENT_*`, `CROWSNEST_SERVER`, `CROWSNEST_DOCKER_SOCKET`,
`CROWSNEST_STATSD_ADDR` and client CLI variables `CROWSNEST_CONFIG`,
`CROWSNEST_TOKEN`, `CROWSNEST_PROFILE`, `CROWSNEST_PROJECT`,
`CROWSNEST_EMAIL`.

Hot-reloadable settings (applied live in the serving API process) are
`CROWSNEST_PUBLIC_URL`, `CROWSNEST_SECURE_COOKIES`, `CROWSNEST_CHROMIUM_PATH`,
`CROWSNEST_DNS_RESOLVER`, `CROWSNEST_ALLOW_PRIVATE_TARGETS`, `SMTP_URL`, and
the OIDC trio. Everything else is marked restart-required in the schema and
shows a restart marker in the UI. Background workers read the resolved config
at process start, so worker-side changes take effect on restart.

## Implemented API surface

- `GET /api/v1/settings/schema` — registry metadata and bootstrap exceptions.
- `GET /api/v1/settings/runtime` — entries with `source`
  (`override`/`env`/`default`), redacted secret `value` (`null`), `isSet`,
  `overrideSet`, `drift`, `restartRequired`, validation errors and `envSync`
  (`path`, `status` `synced|pending|error`, `driftedKeys`, `pendingKeys`,
  `lastSyncedAt`, `lastError`).
- `GET /api/v1/settings/runtime/{key}` — one entry.
- `PATCH /api/v1/settings/runtime` — `{values, dryRun}`; validates types and
  cross-field rules, previews without writes when `dryRun`, audits each key as
  `settings.update` (no secret values), and reconciles the managed ENV file.
- `DELETE /api/v1/settings/runtime/{key}` — removes the override and managed
  ENV entry; falls back to ENV or default.
- `POST /api/v1/settings/runtime/sync` — `{dryRun}`; reconciles the managed ENV
  file idempotently and reports repaired keys.
- `GET /api/v1/settings/diff` — drift between overrides and the managed file.

Writes require `settings:write` plus an owner or admin workspace role. Reads
require `settings:read`. Preview, set and sync responses never report a failed
ENV writeback as synced: the stored override stays effective and `envSync`
reports `error` with the path and reason until `sync` succeeds.

CLI: `crowsnest settings list|get|set|unset|sync|diff|schema` with `--json`,
`--dry-run`, `--yes`, stdin-only secret values and the shared exit codes
(legacy `settings info` / `settings update` remain for the organisation
record). MCP: `get_settings`, `update_setting`, `reset_setting`,
`sync_settings_env` (preview without `confirm=true`, audited `mcp.write` and
`settings.update` rows) plus the `crowsnest://settings/schema` resource.
Config as code accepts a `runtimeSettings:` map in `crowsnest apply` that uses
the same validation and service layer.

## Goal

Operators must be able to configure and operate Crowsnest from the web Settings
page, the CLI, or MCP without editing ENV files or deployment manifests. ENV
remains supported as bootstrap and fallback input, but a setting saved from the
app, CLI, or MCP is authoritative: it wins over ENV and updates the matching
entry in the managed ENV file.

## Precedence and source of truth

Effective value order, highest first:

1. Persisted explicit override written through the app, CLI, or MCP.
2. Process ENV or the managed ENV file value, when no explicit override exists.
3. Typed schema default.

Rules:

- A `set` stores an explicit override, validates it, audits it, applies it
  immediately when hot-reloadable (otherwise marks `restart_required`), and
  writes the same value to the managed ENV file entry.
- An `unset` removes the explicit override and removes the managed ENV entry so
  ENV or the schema default can supply the value again.
- `sync` reconciles the managed ENV file from persisted overrides
  idempotently. Startup also applies persisted overrides after reading ENV and
  repairs managed ENV entries from stored settings.
- If someone edits a managed ENV entry that has an explicit override, the
  persisted override still wins. The UI, CLI, and API surface the drift and
  `sync` repairs it.
- Values marked `bootstrap_only` in the registry stay ENV-only because they are
  needed before the database or key store exists. They are shown read-only in
  settings surfaces and never written by the settings sync.
- Secret settings are sealed at rest in the database or secret store, never
  returned by read APIs, logs, CLI output, or MCP. The managed ENV file is mode
  `0600`; secret writes accept values from stdin/prompt, never positional CLI
  arguments.

## Managed ENV file

- Path: ``CROWSNEST_ENV_FILE`` (default: ``/etc/crowsnest/crowsnest.env` in production`), configurable for
  Compose, systemd, Helm, and development layouts.
- Writeback is atomic: hold a per-file lock, write a temporary file mode `0600`,
  fsync, rename over the target, and keep a bounded timestamped backup. Refuse
  symlinks and preserve comments, ordering, and unmanaged keys.
- The managed file contains only keys owned by the settings registry plus
  untouched lines. Writeback failure is reported as `env_sync: pending` or
  `error` with the path and reason; a failed write must not be reported as
  success. The stored override remains effective while sync is retried or the
  path is fixed.
- Bootstrap-only and release-lifecycle values are never rewritten by settings.

## One schema, all surfaces

One typed registry is the only list of settings. Each entry declares key, type,
scope, default, ENV variable, secret flag, validation, whether it is
hot-reloadable or restart-required, and whether it is bootstrap-only. The
registry feeds the UI form, API validation, generated CLI/MCP help, docs, and
tests. Adding a setting must be a one-place change plus tests.

### Web Settings

The Settings page renders registry groups and fields from the schema. Each field
shows the effective value, source badge (`App override`, `Environment`,
`Default`), ENV variable name, restart state, and validation errors. Secret
fields are write-only and show only `set` or `not set`. Actions: save, reset to
ENV/default, preview changes, and sync managed ENV file. The page reports
`env_sync` state and never requires a manual ENV file edit for normal setup.

### API

- `GET .../settings/schema`: registry metadata without secret values.
- `GET .../settings/runtime` (or app equivalent): effective values, source,
  scope, restart and `env_sync` state; secrets redacted.
- `PATCH` or `PUT .../settings/runtime`: validated batch or single-key update;
  optional dry-run preview; audit each key.
- `DELETE .../settings/runtime/:key`: unset explicit override and managed ENV
  entry.
- `POST .../settings/runtime/sync`: idempotent ENV writeback reconciliation.
- Authorization uses the app's owner/admin RBAC and write scope; mutations keep
  CSRF/origin checks and audit records. Every UI action calls these routes.

### CLI

``crowsnest` settings list|get|set|unset|sync|diff|schema` (names may add existing
noun aliases) with `--json`, `--dry-run`, `--yes` where applicable. Secrets use
stdin or an interactive prompt. Output distinguishes effective source, restart
state, and ENV sync status. Exit codes match the app's API/CLI conventions.

### MCP

Read and write tools use the same schema, scopes, RBAC, redaction, and audit as
the API. Reads return effective values and sources without secrets. Writes
support preview first with explicit confirmation, and destructive reset/sync
follow the same confirmation rules as CLI. A read-only token cannot write. A
`schema` resource exposes the registry for agents; no human-approval-only
action is added to MCP.

## Acceptance gates

1. Precedence matrix: ENV only, default only, explicit override, ENV edit under
   override, reset, reset with invalid ENV, secret values, restart-required vs
   hot-reloadable.
2. Every setup flow that previously required a hand-edited ENV file works from
   UI, CLI, and MCP on a fresh database, with managed ENV updated.
3. Round-trip: change via UI, CLI, and MCP; restart the process; value remains
   effective and ENV matches; unset falls back; sync repairs drift.
4. Atomic writeback tests for comments, unknown keys, mode `0600`, symlink
   refusal, concurrent writers, read-only path, failed write reporting and
   backup retention.
5. Secret redaction in API, CLI, MCP, logs, audit, HTML, and error paths.
6. Audit, RBAC, CSRF, scope, and MCP confirmation parity; docs generated and
   route parity checks green.

## Bootstrap boundary for Crowsnest

The following remain bootstrap-only in this workstream: `CROWSNEST_DATABASE_URL`, `CROWSNEST_SECRET_KEY`, `CROWSNEST_ADDR`, `CROWSNEST_DATA_DIR`, `CROWSNEST_ROLES`, and per-process agent/probe bootstrap variables (`CROWSNEST_AGENT_*`, `CROWSNEST_PROBE_*`).

Everything else that currently comes from ENV is registered as a runtime
setting and can be managed from Settings, CLI, and MCP.

## Current gap and target surfaces

`cmd/crowsnest/config.go` loads environment configuration and
`internal/store/settings.go` stores only orgName, publicUrl,
domainRecheckSeconds, retentionDays, and quietHours, exposed by
`internal/api/settings.go` and `web/src/pages/settings.tsx`. DNS resolver,
private-target allowance, ClickHouse, remote metrics, blob store, spool limits,
metrics retention, and ingest/Syslog settings are env-only (with legitimate
per-agent and per-probe process exceptions). `crowsnest config check` and
`apply` exist, while MCP has only read-only platform status. Add a typed
registry and migration (next timestamped migration after
`migrations/20261226010000_mcp_silence_writes.sql`), resolve DB settings over ENV, extend
Settings UI, add CLI `settings` managing all instance keys, and add MCP
read/preview/confirm-write settings tools. Keep config-as-code `apply` on the
same service layer.

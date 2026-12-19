# Agent notes - crowsnest

Read `PROMPT.md` first, then `ROADMAP.md` and `docs/`.

## Non-negotiables

- Ported code keeps attribution: a one-line source header in the file and the
  project listed in `NOTICE`. Port from MIT/Apache/BSD sources only.
- No fake endpoints - a route works end to end or does not exist.
- No hosted service in the core path. Optional adapters are off by default
  and the feature degrades cleanly without them.
- Changes alert only after two matching observations; downtime only after
  retries (and quorum, once probes exist).
- Outbound requests to user-supplied hosts go through the safe dialer
  (blocks private, loopback and link-local ranges unless the operator allows them).
- Secrets via env only; never committed, never logged.
- goose migrations are append-only once merged.

## Stack

Go + Gin + pgx/v5 + goose + slog + Docker Compose + just + direnv.
API-first. The dashboard in `web/` (React 19, Vite, Tailwind v4, shadcn/ui
on Base UI) only calls the public API; its client is generated from
`api/openapi.yaml`. Design: `docs/design/system.md`.

## Map (target layout)

| Where | What |
|---|---|
| `api/openapi.yaml` | The contract. Change it first. |
| `cmd/crowsnest/` | The binary: `serve [--no-worker]`, `worker`, `probe`, `migrate up\|down\|status`, `apply`. |
| `internal/api/` | Gin handlers, one file per feature; middleware, error shape (`fail`), auth. |
| `internal/store/` | pgx queries, one file per entity. |
| `internal/jobs/` | Postgres job queue and scheduler. |
| `internal/intel/` | Domain lookups: `rdap`, `whois`, `dns`, `tls`, `hosting`, `headers`, `seo`, `providers`. |
| `internal/track/` | Snapshots, change detection, expiry thresholds. |
| `internal/check/` | Uptime checkers (v0.2). |
| `internal/notify/` | Channels and dispatcher. |
| `internal/safenet/` | SSRF-safe dialer and HTTP client. |
| `internal/mcp/` | Read-only Model Context Protocol streamable HTTP tools. |
| `migrations/` | goose SQL, embedded, timestamped. |
| `web/` | Dashboard; `web/mock/` answers the API in dev; built `web/dist/` is embedded. |
| `docs/porting.md` | Which source file becomes which crowsnest file. |

## Adding an operation

1. **Contract.** Add it to `api/openapi.yaml`, then `just web-generate`.
2. **Backend.** Migration (`just migration <name>`), store file, handler,
   route behind the right scope. Test against `testdb.New(t)` that fails
   without the handler.
3. **Dashboard.** Mirror it in `web/mock/`, then build the screen.

## Merge

Squash-merge only (PR title = commit subject).

## Verify before push

Backend: `just check` (gofmt, vet, build, tests on real Postgres, migrations
up/down/up). Dashboard: `just web-check` (client in sync, lint, types,
vitest, build, Playwright at 1440 and 390 px in both themes).

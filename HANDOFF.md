# crowsnest handoff

**Next (2026-12-27):** the [daily-use plan](docs/daily-use-plan.md), items D1 to
D16 in the [roadmap](ROADMAP.md#next-daily-use). The examination changed
documentation only; none of these items has been built.

Updated: 2026-12-26. The [roadmap](ROADMAP.md) owns scope and acceptance and
the [execution guide](docs/completion-plan.md) owns slices A1 to A4.

## Current checkout and PR

- Branch: `feat/phase2-cli-mcp` stacked on `origin/feat/roadmap-v1.5-onward`
  (base `4a538cb`), PR [#4](https://github.com/Dvorinka/crowsnest/pull/4)
  against `feat/roadmap-v1.5-onward`.
- Phase 2 slice on this branch: complete CLI and task-shaped MCP surface.
  - `internal/surface/` and `tools/surfacegen/`: generated coverage table and
    docs (`docs/api-coverage.md`, `docs/cli.md`, `docs/mcp.md`, `llms.txt`)
    with `go run ./tools/surfacegen --check` in CI.
  - `internal/cli/`: typed `<noun> <verb>` client, `--json`, exit codes,
    profiles, token from env/stdin, login/logout/whoami/doctor/completion,
    destructive `--yes`, `--dry-run`, SSE `logs tail`, `watch`, MCP stdio
    bridge and `mcp install` for five clients.
  - `internal/mcp/`: 40 task-shaped tools when optional ClickHouse telemetry is configured (36 core, 34 read and 6 write; baseline names and `list_*` aliases kept for one release), stdio and streamable HTTP, resources, prompts, pagination/continuation, untrusted data markers, preview/confirm writes and transactional `create_silence` receipts (`migrations/20261226010000_mcp_silence_writes.sql`). Each tool enforces the REST resource scope, module gate and workspace role; project-pinned principals get a project-filtered audit view.
  - `internal/api/`: `agent.write` audit middleware for API-key mutations with safe actor/token identity, method, route template, HTTP status and request ID; audit projection exposes those fields and never raw credentials or header values. MCP write audit keeps `mcp.write`; real E2E in `cli_mcp_e2e_test.go` covers CLI-only, streamable HTTP MCP and stdio MCP workflows plus read-only and cross-workspace isolation. Permission parity and audit projection regression tests live in `mcp_parity_test.go`.
  - `internal/cli/`: phase-3 review follow-up adds safe structural `mcp install` summaries, same-origin redirect guards, bounded connect/login/header timeouts with cancellable stdio bridging, project selection in JSON and Codex TOML, early token-argument rejection and `/me` payload validation before saving credentials.
  - `web/src/modules/settings/ConnectSettings.tsx`: Settings > Connect page with scoped token creation, client snippets and last-connected agent tokens. Audit and Connect settings use wrapping responsive layouts without horizontal scroll regions; axe (WCAG 2A/AA and best-practice) is clean at 1440x900 and 390x844 in light and dark, keyboard focus targets are labelled and screenshots show no clipped detail/endpoint content.
- Schema: 48 Postgres migrations (append-only, through
  `20261226010000_mcp_silence_writes.sql`) and 3 ClickHouse migrations.

## Verification

- Full local backend gate passed on the scratch Postgres database:
  `just lint && go build ./... && go test ./... -race -count=1 -timeout 20m`
  exited 0 (`~/.cache/crowsnest-work/full-check.log`), including
  `internal/cli`, `internal/mcp`, `internal/surface` and the real CLI/stdio/HTTP
  MCP E2E suite in `internal/api`.
- Real E2E: `TestCLIAndMCPAgentWorkflowsWithRealServer` passed CLI-only,
  streamable HTTP MCP and stdio MCP workflows with failing service discovery,
  Sightline explanation, acknowledge, silence preview/confirm and audit
  identity, plus read-only token and cross-workspace isolation.
- Web: `cd web && pnpm design && pnpm typecheck && pnpm test:browser-status &&
  pnpm build` passed (117/117 browser-status tests, design clean); generated
  OpenAPI client diff clean. `just web-check` wrapper hits the local pnpm
  corepack/pnpm version mismatch on nested `pnpm generate`; the underlying
  commands match CI.
- Connect UI browser QA at 1440x900 and 390x844, light and dark: zero console
  errors, zero horizontal overflow, contrast ratios for primary headings and
  muted text measured >= 5.8:1, interactive token creation dialog fills the
  client snippet and client tab switching (including Codex TOML and VS Code
  `servers`) checked. Screenshots:
  `~/.cache/crowsnest-work/shots/connect-{desktop,phone}-{light,dark}.png`.
- PR #4 CI on the first pushed head `6da116a` passed backend, chart,
  clickhouse, sentry-contract and web; final head verification is recorded in
  the PR body and report.

## Known remaining gaps

- Optional v2.3 flags, ClickHouse cluster mode, split-role load proof, TSDB
  snapshot backup/restore, real 30-day deployment and independent security
  review remain open owner gates.
- MCP `search_analytics`, `search_sessions` and `search_metrics` return
  `available:false` or degrade cleanly when ClickHouse or the metrics store
  is absent; MCP host heatmap exposes the latest stored point while full
  historical history stays in the dashboard/CLI.
- Alias tool names `list_domains`, `list_monitors`, `list_incidents` and
  `list_issues` are scheduled for removal after one release.
- Known CI exception: `Mira` review service fails on every PR with "could not
  complete for any part of the diff".

## Local tooling and cleanup

- Shared heavy commands run through `heavy <minutes> <command>`; build output
  lived under `~/.cache/crowsnest-work/`.
- Scratch Postgres container `cn-phase2-pg`, its data directory, temporary
  server binary, auth/config/log scratch files and the dev server were stopped
  and removed. Evidence retained: `~/.cache/crowsnest-work/full-check.log`,
  `final-build.log`, `final-lint.log`, and `shots/connect-{desktop,phone}-{light,dark}.png`.

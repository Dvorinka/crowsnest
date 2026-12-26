# crowsnest handoff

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
  - `internal/mcp/`: 40 task-shaped tools (34 read, 6 write; baseline names
    and `list_*` aliases kept for one release), stdio and streamable HTTP,
    resources, prompts, pagination/continuation, untrusted data markers,
    preview/confirm writes and transactional `create_silence` receipts
    (`migrations/20261226010000_mcp_silence_writes.sql`).
  - `internal/api/`: `agent.write` audit middleware for API-key mutations;
    MCP write audit keeps `mcp.write`; real E2E in
    `cli_mcp_e2e_test.go` covers CLI-only, streamable HTTP MCP and stdio MCP
    workflows plus read-only and cross-workspace isolation.
  - `web/src/modules/settings/ConnectSettings.tsx`: Settings > Connect page
    with scoped token creation, client snippets and last-connected agent
    tokens. Screenshots in `~/.cache/crowsnest-work/shots/connect-*.png`
    (1440x900 and 390x844, light/dark, zero overflow, zero console errors).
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

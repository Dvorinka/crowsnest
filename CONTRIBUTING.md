# Contributing to crowsnest

Thank you for contributing to crowsnest. This guide covers local setup,
conventions, verification gates, and pull requests.

Please read the [Code of Conduct](CODE_OF_CONDUCT.md) before participating.
For security vulnerabilities, follow [SECURITY.md](SECURITY.md) instead of
opening a public issue.

## Prerequisites

- Go matching the version in [go.mod](go.mod)
- Node.js 24+ and pnpm `12.26.0` (matches `web/package.json`; use
  `corepack pnpm@12.26.0` if your global version differs)
- Docker (for disposable PostgreSQL 16 integration tests)
- `just` task runner (optional, wraps the commands in [justfile](justfile))

## Quick start

```sh
git clone https://github.com/Dvorinka/crowsnest.git
cd crowsnest
cp .env.example .env

just db        # Start PostgreSQL 16 in Docker
just migrate   # Apply embedded goose migrations
just dev       # Run API and embedded dashboard on http://localhost:8080
```

For frontend iteration against the fixture-backed mock API:

```sh
pnpm --dir web install --frozen-lockfile
just web-dev   # Vite dev server with web/mock on http://localhost:5173
```

See [docs/development.md](docs/development.md) for running against a real
database, disposable test containers, and troubleshooting.

## Where to start

1. Check [ROADMAP.md](ROADMAP.md) for current delivery order and open slices.
2. Read [docs/project-map.md](docs/project-map.md) to locate the package,
   route, store, and test owner for your area.
3. Read [AGENTS.md](AGENTS.md) for repository invariants (project scoping,
   outbound `safenet` checks, append-only migrations, Pennant UI rules).
4. Open an issue before starting large changes so scope and approach align.

## Repository conventions

- **Contract first.** Every HTTP API change begins in
  [api/openapi.yaml](api/openapi.yaml). Run `just web-generate` to regenerate
  `web/src/api/schema.d.ts`, and update `web/mock/plugin.ts` when the
  dashboard consumes the operation. `TestRoutesAreInTheSpec` enforces parity.
- **Append-only migrations.** Never edit a landed migration file under
  `migrations/`. Create new timestamped SQL files with
  `just migration <name>` and verify up/down/up round-trip on PostgreSQL 16.
- **Scoped boundaries.** Every project/workspace read, write, queued job,
  ingest path, and public token must enforce its resolved owner and fail closed
  (`403 module_disabled` for disabled modules, `404` for foreign IDs).
- **Safe outbound requests.** Route user-supplied outbound destinations
  through `internal/safenet/`. Never bypass private-target controls or leak
  secrets into logs, docs, fixtures, or API responses.
- **Pennant design system.** Reuse shared components and tokens from
  [docs/design/system.md](docs/design/system.md) and `web/src/components/charts/`.
  Keep fonts self-hosted, write labels in sentence case, and run
  `pnpm --dir web design` to enforce design rules.
- **Porting and licenses.** Only MIT, Apache-2.0, and BSD code may be ported
  or added as dependencies. See [docs/porting.md](docs/porting.md) for the
  license matrix. Every ported file keeps a one-line source header and lists
  its upstream project in [NOTICE](NOTICE). FSL, BSL, AGPL, PolyForm, and
  PostHog `ee/` sources are behavior references only.

## Verification gates

Run the checks matching your change before opening a pull request:

```sh
just check            # gofmt, go vet, go build, go test ./... -race on Postgres 16
just web-check        # OpenAPI diff check, design check, typecheck, node tests, build
just sentry-contract  # Pinned Go, Node, Browser, and Python Sentry SDK contract tests
helm lint charts/crowsnest --strict
```

Do not treat skipped integration tests as passing evidence. See the
[verification matrix](docs/development.md#required-evidence) for browser,
migration, import, packaging, and protocol evidence expectations.

## Pull requests

- Keep each PR focused on one change; the PR title becomes the squash-merge
  commit subject on `main`.
- Fill out [.github/PULL_REQUEST_TEMPLATE.md](.github/PULL_REQUEST_TEMPLATE.md)
  with the exact commands you ran and their results.
- Keep documentation aligned with behavior changes (see
  [docs/development.md](docs/development.md#keep-the-docs-aligned)).
- Maintain calm, direct language in issues, PRs, docs, and UI copy.

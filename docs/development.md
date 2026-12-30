# Development and verification

[AGENTS.md](../AGENTS.md) gives the working rules. Use the
[project map](project-map.md) to find owners, the
[execution guide](completion-plan.md) to choose a slice and
[HANDOFF.md](../HANDOFF.md) to resume it.

## Start in the existing checkout

```sh
git status --short --branch
git worktree list
git log -5 --oneline
git ls-files --others --exclude-standard
```

Look at the feature's tracked diff and untracked files before editing. A new
worktree sees a commit, so local handlers, tests, SQL and assets require an
explicit transfer with the intended base. Inspect both staged and unstaged
changes before preparing that transfer. Preserve other work in place.

### Backend and embedded UI

Use the Go version in [go.mod](../go.mod), Node 24 or newer, and the pnpm
version in [web/package.json](../web/package.json). If the global pnpm is
different, run the pinned release via Corepack, for example
`corepack pnpm@12.26.0 --version`. The supplied Compose DB is
PostgreSQL 16. The integration role needs permission to create databases.

```sh
test -f .env || cp .env.example .env
just db
docker compose ps db
just check
```

`just` loads `.env`. For direct Go commands, load development environment
variables through direnv or the shell first. Test databases use the
`crowsnest_test_*` prefix and are created and cleaned up by
[testdb](../internal/testdb/testdb.go). Tests fail if the DB is unavailable.
`just check` needs a healthy test database server. The named database that
backs your dev app does not need its schema changed to run this gate.

For release verification or a busy shared DB, use a new scratch server
inside a single shell session. The following example creates a Postgres 16
container with a random loopback-only port and disposable test credentials.
Do not substitute the workstation or production database hostname.

```sh
set -eu
scratch_db=$(docker run --rm -d \
  -e POSTGRES_USER=crowsnest -e POSTGRES_PASSWORD=crowsnest \
  -e POSTGRES_DB=crowsnest -p 127.0.0.1::5432 postgres:16-alpine)
trap 'docker stop "$scratch_db" >/dev/null' EXIT
tries=0
until docker exec "$scratch_db" pg_isready -h 127.0.0.1 -U crowsnest >/dev/null; do
  tries=$((tries + 1))
  test "$tries" -lt 30
  sleep 1
done
db_address=$(docker port "$scratch_db" 5432/tcp)
export DATABASE_URL="postgres://crowsnest:crowsnest@$db_address/crowsnest?sslmode=disable"
GOFLAGS=-json just check
just backup-check
```

Review JSON test events for skips. The spool crash helper returns immediately
in a normal run; its parent crash test executes it as a subprocess.
Required integration tests must not silently skip. Capture the first failure before
retrying. For fresh startup smoke on the same scratch server, use an empty
separate data directory, local bind address, test-only secret and the newly
built binary. Verify health, readiness, the OpenAPI document, the dashboard
and an anonymous API denial, then stop only that process.

For live UI/API work, use a disposable development database if the domain
state or migration history is uncertain:

```sh
cd web
pnpm install --frozen-lockfile
cd ..
just web-build
just migrate
just dev
```

Check `/healthz`, `/readyz` and `/openapi.yaml` on the selected development
address. `just migrate` applies migrations to the configured database. Check
the target before running it. Run the migration chain on a fresh and a
populated test database after schema changes. The compiler embeds
`internal/webui/dist`. Rebuild or restart the binary after changing that
tree. `just web-build` replaces prior embedded assets and retains only
`.gitkeep` plus the new build; use a clean candidate for release tests.

### Mock dashboard and real API

```sh
just web-dev
```

Vite uses [web/mock](../web/mock/) by default. It tests interactions against
fixtures. To verify true authorization, migrations and data, use the embedded
build against Postgres. `CROWSNEST_API_URL` configures the Vite real-API proxy.
The current [proxy rewrite](../web/vite.config.ts) removes `/api/v1` from the
forwarded path. Verify the upstream path if that mode returns 404 against a
plain Go server. `VITE_API_URL` is the dashboard client's build-time base URL.
Its default is the relative `/api/v1` path used by the embedded build. There are also deliberate sample views in `web/src/sample/`
that remain sample when Vite talks to a real API.

## Required evidence

| Change | Fast feedback | Completion evidence |
|---|---|---|
| Docs only | Review the diff, local links and referenced commands | Check the underlying code for all changed current-behavior claims. Record any executable checks separately. |
| App/API | Targeted Go tests, `TestRoutesAreInTheSpec` | `just check`, real Postgres, relevant response, authorization and side-effect assertions. Run `just web-check` when the contract/client changes. |
| Schema or data | `just test` or the two migration test names below | Fresh migrate, populated upgrade and rollback/reapply on scratch DBs. Compare old rows, constraints and defaults. Inspect the migration history before upgrades. |
| Web | `just web-check` | Exercise affected routes at 1440 and 390 px, light and dark. Cover loading, empty, error and filled states, keyboard/focus and horizontal overflow. Check scope transitions on a real API as applicable. |
| Import/config/notifications | Focused importer, store, work or config tests | Dry run leaves zero writes, repeat is idempotent, existing data is preserved, warnings redact secrets and optional adapters degrade cleanly. Test delivery on local fixtures. |
| Backup/distribution | `just backup-check`, `helm lint charts/crowsnest --strict` | See [CI](../.github/workflows/ci.yml), [release](../.github/workflows/release.yml) and [restore procedure](backup-restore.md) for render, image smoke and Postgres restore evidence. Verify TSDB/optional store restore and native runtime separately. |
| New ingest protocol | Decoder, limits, valid/invalid credentials, wrong project, disabled module | Official SDK or protocol fixtures, spool crash/replay and back-pressure tests, isolation and compatibility before enabling the receiver. |
| ClickHouse/TSDB | Package tests and the Core gate | Use real-store integration once implemented. Add the planned `-tags=chtest` CI gate in v2.0. Test availability, retention, recovery and Core without ClickHouse. |

Focused commands for the current foundations, after loading a local
`DATABASE_URL`:

```sh
go test ./internal/api -run '^TestRoutesAreInTheSpec$' -count=1
go test ./internal/api -run '^(TestWorkspacesAndProjectsAPI|TestProjectModulesAPI|TestWorkspaceAndProjectTenancyIsolation|TestProjectRoutesAreIsolatedAcrossWorkspaces|TestWorkspaceWideAPIKeyScope)$' -count=1
go test ./internal/testdb -run '^(TestMigrationRoundTrip|TestDefaultTenancyMigrationRoundTrip)$' -count=1 -v
# Pinned official Sentry SDKs against a disposable local server:
just sentry-contract
```

Breaking OpenAPI gate:

```sh
go run ./tools/openapicheck                                   # vs origin/main or 7f0a7f8 merge-base
go run ./tools/openapicheck -base 7f0a7f8 -json
go test ./internal/surface -run '^TestBreakingChanges' -count=1
```

The gate fails on removed/renamed operations, removed response codes, newly
required request fields/params, type/enum/constraint narrowing and removed
fields; additive operations pass. See [api-versioning.md](api-versioning.md).

### Separating generation from Git state

`just web-check` regenerates the client and checks the generated file against
the Git index before running design, TypeScript, browser-status unit tests and
the build, provided `web/node_modules/.bin/openapi-typescript` is installed.
Check that prerequisite explicitly; the local recipe otherwise skips
generation. An intentional unstaged schema change can fail that comparison.
Use this sequence on a working tree with contract changes:

```sh
just web-generate
expected=$(git hash-object web/src/api/schema.d.ts)
just web-generate
test "$(git hash-object web/src/api/schema.d.ts)" = "$expected"
(cd web && pnpm design && pnpm typecheck && pnpm test:browser-status && pnpm build)
```

Save or compare a pre-generation diff when investigating unexpected drift.
Review the contract alongside the generated delta. Report the full gate
separately if its Git comparison failed. Verify the full gate on the
authorized landed or staged slice. Generating the client is sufficient for
local validation without committing it.

## Recover a failed run

| Symptom | First diagnostic and recovery |
|---|---|
| Database unreachable or absent | Check Docker context, `docker compose ps db`, local `DATABASE_URL` host/port and CREATE DATABASE permission. Start only the local test service using `just db`. |
| Migration dependency missing | Check the exact file list in the checkout or candidate commit. Earlier SQL creates tables used by later migrations. Restore the complete authorized slice, then rerun on scratch Postgres. |
| `bind: invalid argument` in `internal/agent/collect` | The Unix socket path is too long, usually because `GOTMPDIR` or `TMPDIR` points into this checkout. Unset it, or use a short path on a disk with free space, then rerun. |
| TSDB tests fail with no space or a block error | `/tmp` may be a small memory disk. Check `df -h /tmp`. Set `TMPDIR` to a short path on a real disk. |
| Web packages unavailable | Check actual `web/node_modules/.bin`, Node, pnpm and lockfile. Try the frozen install in `web/`, inspect the registry or cache error and move to independent work while a dependency is unavailable. |
| Tests pass locally, CI install fails | Verify the manifest and lockfile from a clean install. Compare Node/pnpm and the exact candidate revision. Existing `node_modules` can satisfy a local run despite missing manifest changes. |
| Status/isolation test returns 403 | Identify the error code. Verify the route's required scope and which project's module row the fixture enabled. A manually inserted project needs its own module rows. Assert disabled behavior independently. |
| UI switches tenant but still shows old data | Check `X-Crowsnest-Project`, API error handling, query keys, invalidation and in-flight requests. Verify with two projects containing distinct data and different module states. |
| Test passes on a dirty worktree only | Enumerate dependency files, including untracked SQL, fixtures, styles and generated code. Verify the exact candidate or transfer the complete patch to a clean worktree before release claims. |

## Keep the docs aligned

Update the matching places when a change ships:

| Change | Docs and contracts |
|---|---|
| New or altered endpoint | OpenAPI, router parity tests, regenerated client, dev mock if the web uses it, [API versioning](api-versioning.md) for compatibility changes |
| New command, environment variable or store | [Install](install.md), [.env.example](../.env.example), [Core architecture](architecture.md), Compose/Helm where supported, [backup/restore](backup-restore.md) when persisted state changes |
| New UI module, route or empty state | [Project map](project-map.md), [module catalog](platform/modules.md), [design system](design/system.md), translations and clearly labeled screenshots when relevant |
| New importer or receiver | [Migration guide](platform/migration.md), [ingest plan](platform/ingest.md), [events contract](platform/telemetry.md) when applicable, repeat and compatibility tests |
| Landed slice, changed dependency or blocker | [Roadmap](../ROADMAP.md), [handoff](../HANDOFF.md) and the affected design doc. Record the command and outcome with the tested revision. |

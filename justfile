# crowsnest tasks. `just --list` shows everything.

set dotenv-load

# Postgres in Docker, for `just dev` and tests.
db:
    docker compose up -d --wait db

# The API and embedded dashboard on the host.
dev:
    go run ./cmd/crowsnest serve

# Apply pending migrations.
migrate:
    go run ./cmd/crowsnest migrate up

# Roll back the newest migration.
migrate-down:
    go run ./cmd/crowsnest migrate down

# New timestamped migration: just migration add_widgets
migration name:
    go run github.com/pressly/goose/v3/cmd/goose@v3.30.2 -dir migrations create {{name}} sql

# Unit and integration tests (needs `just db` and DATABASE_URL).
test:
    go test ./... -race -count=1 -timeout 20m

# Conflict markers, gofmt and go vet.
lint:
    @! git grep -nE '^(<<<<<<<|>>>>>>>) ' || (echo "resolve the merge-conflict markers above"; exit 1)
    @test -z "$(gofmt -l cmd internal migrations scripts)" || (gofmt -l cmd internal migrations scripts; echo "run gofmt -w on the files above"; exit 1)
    go vet ./...

# Backend gate: format, vet, build, tests, migration round trip.
check: lint
    go build ./...
    go test ./... -race -count=1 -timeout 20m

# Restore a scratch database and data-directory archive (requires Docker and tar).
backup-check:
    go test -tags backup ./internal/api -run '^TestBackupRestore$' -race -count=1

# Run official PostHog and Segment SDKs against a disposable local server.
sdk-contract:
    tools/sdkcontract/run-local.sh

# Run official Sentry SDKs (Go, Node, Browser, Python) against a disposable local server.
sentry-contract:
    tools/sentrycontract/run-local.sh

# Build the dashboard into web/dist.
web-build:
    cd web && pnpm build
    mkdir -p internal/webui/dist
    find internal/webui/dist -mindepth 1 ! -name '.gitkeep' -delete
    cp -a web/dist/. internal/webui/dist/

# Dashboard dev server.
web-dev:
    cd web && pnpm dev

# Regenerate the typed API client from api/openapi.yaml.
web-generate:
    cd web && pnpm generate

# Dashboard gate when its tooling is present.
web-check:
    cd web && if [ -f node_modules/.bin/openapi-typescript ]; then pnpm check:generated; fi && pnpm design && pnpm typecheck && pnpm test:browser-status && pnpm build

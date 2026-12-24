# Sentry SDK contract harness

Sends real error events through crowsnest's Sentry envelope/store receivers
using the official, pinned Sentry SDKs, then verifies the events were grouped
into issues by reading the crowsnest issues API.

Run everything against a disposable local server (docker Postgres, temp data
dir, unique database that is dropped afterwards):

```sh
just sentry-contract
# or directly:
tools/sentrycontract/run-local.sh
```

Covered SDKs (versions pinned in the manifests below):

| SDK | Version | Manifest | Sender |
| --- | --- | --- | --- |
| `github.com/getsentry/sentry-go` | v0.50.1 | `gosender/go.mod` + `gosender/go.sum` | `gosender/main.go` |
| `@sentry/node` | 11.29.0 | `package.json` + `pnpm-lock.yaml` | `send-node.mjs` |
| `@sentry/browser` | 11.29.0 | `package.json` + `pnpm-lock.yaml` | `send-browser.mjs` (real headless Chromium) |
| `sentry-sdk` (Python) | 3.1.0 | `pysender/requirements.txt` | `pysender/send.py` (temp uv venv) |

Flow in `run-local.sh`:

1. Starts the docker compose `db` service and creates a uniquely named
   disposable database (dropped on exit; existing data is never touched).
2. Builds `./cmd/crowsnest`, runs migrations, and serves on a free local port
   with `CROWSNEST_ROLES=serve,ingest,worker` and a temp data dir.
3. Runs auth setup, enables the `issues` module, and creates a project-bound
   error DSN key via `POST /api/v1/error-keys` (CSRF-protected), reading
   `publicKey` and `dsnProjectId` from the response.
4. Builds the DSN `http://<publicKey>@127.0.0.1:<port>/<dsnProjectId>` and
   hands it to each SDK sender; every sender captures one exception with a
   unique marker message and flushes its real HTTP transport.
5. Waits for the error spool drainer (1s tick) and verifies via
   `GET /api/v1/issues` + `GET /api/v1/issues/:id/events` that each marker
   produced an issue. Fails with diagnostics otherwise.
6. Cleans up the server process, headless Chromium, temp dir and the
   disposable database via an EXIT trap.

The browser sender bundles `@sentry/browser` with esbuild, serves a tiny page
from a local HTTP server, and drives it in headless Chromium
(`/usr/bin/google-chrome` or `/usr/bin/chromium`, override with
`CROWSNEST_CHROME`). The page signals completion through a `/done` beacon
after `Sentry.flush()` resolves, so a silent transport failure cannot pass.

Requirements: docker, go, pnpm, node, python3, uv, curl, jq, and a
chrome/chromium binary for the browser leg.

#!/usr/bin/env bash
# Run the official Sentry SDKs (Go, Node, Browser, Python) against a disposable
# local crowsnest server and verify the error events through the issues API.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
db_mode="compose"
printf -v db 'sentrycontract_%s_%s_%s' "$(date +%s)" "$$" "$RANDOM"
if [ -n "${CROWSNEST_SENTRYCONTRACT_DATABASE_URL:-}" ]; then
  # CI provides a disposable postgres service; skip compose port publishing
  # because KERN job containers cannot reach host-published loopback ports.
  db_mode="external"
  DATABASE_URL="$CROWSNEST_SENTRYCONTRACT_DATABASE_URL"
else
  docker compose up -d --wait db >/dev/null
  db_address=$(docker compose port db 5432)
  DATABASE_URL="postgres://crowsnest:crowsnest@$db_address/$db?sslmode=disable"
fi
export DATABASE_URL

mkdir -p "$root/.cache"
scratch=$(mktemp -d "$root/.cache/crowsnest-sentrycontract-XXXXXXX")
pid=""
if [ "$db_mode" = "compose" ]; then
  docker compose exec -T db createdb -U crowsnest "$db"
fi
cleanup() {
  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
  # Kill any headless chrome this run spawned (matched by its profile dir).
  pkill -f "$scratch/chrome-profile" 2>/dev/null || true
  rm -rf -- "$scratch"
  if [ "$db_mode" = "compose" ]; then
    docker compose exec -T db dropdb -U crowsnest "$db" 2>/dev/null || true
  fi
}
trap cleanup EXIT

mkdir -p "$scratch/data"
go build -o "$scratch/crowsnest" ./cmd/crowsnest
"$scratch/crowsnest" migrate up >/dev/null

port=$(python3 - <<'PY'
import socket
s = socket.socket()
s.bind(("127.0.0.1", 0))
print(s.getsockname()[1])
s.close()
PY
)
CROWSNEST_ADDR="127.0.0.1:$port" \
CROWSNEST_PUBLIC_URL="http://127.0.0.1:$port" \
CROWSNEST_SECRET_KEY='sentry-contract-test-secret-key-32chars' \
CROWSNEST_DATA_DIR="$scratch/data" \
CROWSNEST_SPOOL_DIR="$scratch/data/spool" \
CROWSNEST_METRICS_DIR="$scratch/data/metrics" \
CROWSNEST_METRICS_REMOTE_WRITE_URL='' \
CROWSNEST_METRICS_REMOTE_QUERY_URL='' \
CROWSNEST_ROLES=serve,ingest,worker \
CROWSNEST_SECURE_COOKIES=false \
CROWSNEST_ALLOW_PRIVATE_TARGETS=false \
"$scratch/crowsnest" serve >"$scratch/server.log" 2>&1 &
pid=$!

ready=0
for _ in $(seq 1 150); do
  if curl -fsS "http://127.0.0.1:$port/readyz" >/dev/null 2>&1; then
    ready=1
    break
  fi
  if ! kill -0 "$pid" 2>/dev/null; then
    echo "server exited; log follows" >&2
    cat "$scratch/server.log" >&2
    exit 1
  fi
  sleep 0.1
done
if [ "$ready" != 1 ]; then
  echo "server did not become ready; log follows" >&2
  cat "$scratch/server.log" >&2
  exit 1
fi

base="http://127.0.0.1:$port"
jar="$scratch/cookies.txt"
curl -fsS -c "$jar" -H 'Content-Type: application/json' \
  -d '{"name":"Sentry Contract","email":"sentry-contract@example.test","password":"sentry-contract-password"}' \
  "$base/api/v1/auth/setup" >/dev/null
csrf=$(awk '$6=="crowsnest_csrf" {v=$7} END {print v}' "$jar")
if [ -z "$csrf" ]; then
  echo "missing CSRF cookie after setup" >&2
  exit 1
fi

# The issues module gates both the error-keys API and Sentry acceptance.
curl -fsS -b "$jar" -H 'Content-Type: application/json' -H "X-Crowsnest-CSRF: $csrf" \
  -X PATCH -d '{"enabled":true}' \
  "$base/api/v1/project-modules/issues" >/dev/null

public_key="sentrycontract$(date +%s)$$"
key_json=$(curl -fsS -b "$jar" -H 'Content-Type: application/json' -H "X-Crowsnest-CSRF: $csrf" \
  -d "{\"publicKey\":\"$public_key\",\"rateLimitPerMin\":10000}" \
  "$base/api/v1/error-keys")
dsn_project_id=$(jq -r '.key.dsnProjectId' <<<"$key_json")
resolved_public_key=$(jq -r '.key.publicKey' <<<"$key_json")
if [ -z "$dsn_project_id" ] || [ "$dsn_project_id" = "null" ] || [ -z "$resolved_public_key" ] || [ "$resolved_public_key" = "null" ]; then
  echo "error-key response missing publicKey/dsnProjectId: $key_json" >&2
  exit 1
fi
dsn="http://$resolved_public_key@127.0.0.1:$port/$dsn_project_id"

read_token=$(curl -fsS -b "$jar" -H 'Content-Type: application/json' -H "X-Crowsnest-CSRF: $csrf" \
  -d '{"name":"Sentry contract reader","scopes":["monitors:read"]}' \
  "$base/api/v1/api-keys" | jq -r .token)

suffix="$(date +%s)$$${RANDOM}"
marker_node="sentry_contract_node_$suffix"
marker_browser="sentry_contract_browser_$suffix"
marker_go="sentry_contract_go_$suffix"
marker_python="sentry_contract_python_$suffix"

cd tools/sentrycontract
if [ ! -d node_modules ]; then
  pnpm install --frozen-lockfile
fi

echo "== node sender (@sentry/node) =="
CROWSNEST_SENTRY_DSN="$dsn" CROWSNEST_MARKER="$marker_node" \
  node send-node.mjs

echo "== browser sender (@sentry/browser, headless chromium) =="
CROWSNEST_SENTRY_DSN="$dsn" CROWSNEST_MARKER="$marker_browser" \
CROWSNEST_SCRATCH="$scratch" \
  node send-browser.mjs

echo "== go sender (sentry-go) =="
(
  cd gosender
  CROWSNEST_SENTRY_DSN="$dsn" CROWSNEST_MARKER="$marker_go" \
    go run .
)

echo "== python sender (sentry-sdk) =="
if [ ! -x "$scratch/venv/bin/python" ]; then
  uv venv "$scratch/venv" >/dev/null
  uv pip install --python "$scratch/venv/bin/python" -r pysender/requirements.txt >/dev/null
fi
CROWSNEST_SENTRY_DSN="$dsn" CROWSNEST_MARKER="$marker_python" \
  "$scratch/venv/bin/python" pysender/send.py

echo "== verify via issues API =="
CROWSNEST_BASE_URL="$base" \
CROWSNEST_READ_TOKEN="$read_token" \
CROWSNEST_MARKER_NODE="$marker_node" \
CROWSNEST_MARKER_BROWSER="$marker_browser" \
CROWSNEST_MARKER_GO="$marker_go" \
CROWSNEST_MARKER_PYTHON="$marker_python" \
  node verify.mjs

echo "Sentry SDK contract passed."

#!/usr/bin/env bash
# Run the official PostHog and Segment SDKs against a disposable local server.
set -euo pipefail

root=$(cd "$(dirname "$0")/../.." && pwd)
cd "$root"
docker compose up -d --wait db >/dev/null
db_address=$(docker compose port db 5432)
printf -v db 'sdkcontract_%s_%s_%s' "$(date +%s)" "$$" "$RANDOM"
DATABASE_URL="postgres://crowsnest:crowsnest@$db_address/$db?sslmode=disable"
export DATABASE_URL

scratch=$(mktemp -d /tmp/crowsnest-sdkcontract-XXXXXXX)
pid=""
docker compose exec -T db createdb -U crowsnest "$db"
cleanup() {
  if [ -n "$pid" ] && kill -0 "$pid" 2>/dev/null; then
    kill "$pid" 2>/dev/null || true
    wait "$pid" 2>/dev/null || true
  fi
  rm -f -- "$scratch/cookies.txt"
  docker compose exec -T db dropdb -U crowsnest "$db"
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
CROWSNEST_SECRET_KEY='sdk-contract-test-secret-key-32chars' \
CROWSNEST_DATA_DIR="$scratch/data" \
CROWSNEST_SPOOL_DIR="$scratch/data/spool" \
CROWSNEST_METRICS_DIR="$scratch/data/metrics" \
CROWSNEST_METRICS_REMOTE_WRITE_URL= \
CROWSNEST_METRICS_REMOTE_QUERY_URL= \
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

jar="$scratch/cookies.txt"
curl -fsS -c "$jar" -H 'Content-Type: application/json' \
  -d '{"name":"SDK Contract","email":"sdk-contract@example.test","password":"sdk-contract-password"}' \
  "http://127.0.0.1:$port/api/v1/auth/setup" >/dev/null
csrf=$(awk '$6=="crowsnest_csrf" {v=$7} END {print v}' "$jar")
if [ -z "$csrf" ]; then
  echo "missing CSRF cookie after setup" >&2
  exit 1
fi
posthog_key=$(curl -fsS -b "$jar" -H 'Content-Type: application/json' -H "X-Crowsnest-CSRF: $csrf" \
  -d '{"name":"PostHog contract","protocols":["events"],"rateLimitPerMin":10000}' \
  "http://127.0.0.1:$port/api/v1/ingest-keys" | jq -r .secret)
segment_key=$(curl -fsS -b "$jar" -H 'Content-Type: application/json' -H "X-Crowsnest-CSRF: $csrf" \
  -d '{"name":"Segment contract","protocols":["events"],"rateLimitPerMin":10000}' \
  "http://127.0.0.1:$port/api/v1/ingest-keys" | jq -r .secret)
read_token=$(curl -fsS -b "$jar" -H 'Content-Type: application/json' -H "X-Crowsnest-CSRF: $csrf" \
  -d '{"name":"SDK contract reader","scopes":["events:read"]}' \
  "http://127.0.0.1:$port/api/v1/api-keys" | jq -r .token)

cd tools/sdkcontract
if [ ! -d node_modules ]; then
  pnpm install --frozen-lockfile
fi
CROWSNEST_BASE_URL="http://127.0.0.1:$port" \
CROWSNEST_POSTHOG_KEY="$posthog_key" \
CROWSNEST_SEGMENT_KEY="$segment_key" \
CROWSNEST_READ_TOKEN="$read_token" \
node verify.mjs

echo "server log: $scratch/server.log"

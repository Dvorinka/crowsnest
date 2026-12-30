#!/usr/bin/env bash
# Single-node ClickHouse E2E runner for the chtest-gated integration suites.
# Starts an isolated cn-verify-clickhouse container on cn-verify-net, runs
# internal/telemetry chtest contract tests and the API E2E test, and removes
# only the container/volume/network it created unless KEEP=1.
#
# Requires: docker, go, DATABASE_URL pointing at a scratch PostgreSQL server
# whose role can create databases.
# Usage:
#   DATABASE_URL=... scripts/e2e-clickhouse.sh
#   KEEP=1 DATABASE_URL=... scripts/e2e-clickhouse.sh   # leave container up
set -euo pipefail

name="${CN_VERIFY_CH_NAME:-cn-verify-clickhouse}"
net="${CN_VERIFY_NET:-cn-verify-net}"
image="${CN_VERIFY_CH_IMAGE:-clickhouse/clickhouse-server:24.8-alpine}"
started=0
created_net=0

cleanup() {
  if [[ "${KEEP:-0}" == "1" ]]; then
    echo "KEEP=1: leaving $name running; URL: ${CROWSNEST_TEST_CLICKHOUSE_URL:-unset}"
    return
  fi
  if [[ "$started" == "1" ]]; then
    docker rm -f "$name" >/dev/null 2>&1 || true
    docker volume rm "${name}-data" >/dev/null 2>&1 || true
    if [[ "$created_net" == "1" ]]; then
      docker network rm "$net" >/dev/null 2>&1 || true
    fi
  fi
}
trap cleanup EXIT

if [[ -z "${DATABASE_URL:-}" ]]; then
  echo "DATABASE_URL must point at a scratch PostgreSQL server for the contract/API tests" >&2
  exit 2
fi
if ! docker ps -a --format '{{.Names}}' | grep -qx "$name"; then
  if ! docker network inspect "$net" >/dev/null 2>&1; then
    docker network create "$net" >/dev/null
    created_net=1
  fi
  docker volume create "${name}-data" >/dev/null
  docker run -d --name "$name" --network "$net" \
    -v "${name}-data:/var/lib/clickhouse" \
    -e CLICKHOUSE_USER=crowsnest -e CLICKHOUSE_PASSWORD=crowsnest \
    -e CLICKHOUSE_DB=crowsnest -e CLICKHOUSE_DEFAULT_ACCESS_MANAGEMENT=1 \
    -p 127.0.0.1::9000 -p 127.0.0.1::8123 "$image" >/dev/null
  started=1
fi

ready=0
for _ in $(seq 1 60); do
  if docker exec "$name" clickhouse-client --user crowsnest --password crowsnest --query 'SELECT 1' >/dev/null 2>&1; then
    ready=1
    break
  fi
  sleep 2
done
if [[ "$ready" != "1" ]]; then
  echo "ClickHouse did not become ready; recent logs:" >&2
  docker logs --tail 40 "$name" >&2 || true
  exit 1
fi

port="$(docker port "$name" 9000/tcp | head -1 | sed 's/.*://')"
export CROWSNEST_TEST_CLICKHOUSE_URL="clickhouse://crowsnest:crowsnest@127.0.0.1:${port}/crowsnest"
export GOMAXPROCS="${GOMAXPROCS:-4}"
export GOFLAGS="${GOFLAGS:--p=3}"
echo "ClickHouse ready on 127.0.0.1:${port}; running chtest suites..."

go test -tags=chtest ./internal/telemetry -count=1 -timeout 10m
go test -tags=chtest ./internal/api -run '^TestClickHouseAPIE2E' -count=1 -timeout 5m
echo "ClickHouse E2E suites passed."

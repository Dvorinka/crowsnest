#!/usr/bin/env bash
# E2E: unmodified pinned Beszel agent container against a freshly built
# crowsnest server using the GET /api/beszel/agent-connect WebSocket adapter.
#
# Requirements: docker, go, curl, psql matching the PostgreSQL server, and
# DATABASE_URL whose role may CREATE/DROP databases (a scratch server).
# The script creates only its own database (crowsnest_beszel_e2e_<pid>), its
# own server process, and a cn-verify-beszel-agent container. It reads the
# host Docker socket read-only to prove container discovery and stops only
# the container it started. Cleanup runs on exit unless KEEP=1.
#
# Usage:
#   DATABASE_URL=postgres://user:pass@127.0.0.1:5432/postgres?sslmode=disable \
#     scripts/e2e-beszel-agent.sh
set -euo pipefail

agent_name="${CN_VERIFY_BESZEL_AGENT_NAME:-cn-verify-beszel-agent}"
net="${CN_VERIFY_NET:-cn-verify-net}"
image="${CN_VERIFY_BESZEL_AGENT_IMAGE:-henrygd/beszel-agent:0.21.2}"
created_net=0
work=""
server_pid=""
db_name="crowsnest_beszel_e2e_$$"

cleanup() {
  if [[ "${KEEP:-0}" == "1" ]]; then
    echo "KEEP=1: leaving server pid ${server_pid:-none}, agent $agent_name, work dir ${work:-unset}"
    return
  fi
  docker rm -f "$agent_name" >/dev/null 2>&1 || true
  if [[ -n "$server_pid" ]]; then
    kill "$server_pid" >/dev/null 2>&1 || true
    wait "$server_pid" 2>/dev/null || true
  fi
  if [[ -n "${DATABASE_URL:-}" ]]; then
    local base="${DATABASE_URL%%\?*}"
    local query=""
    [[ "$DATABASE_URL" == *\?* ]] && query="?${DATABASE_URL#*\?}"
    local admin_url="${base%/*}/postgres${query}"
    psql "$admin_url" -v ON_ERROR_STOP=0 -c "DROP DATABASE IF EXISTS \"$db_name\"" >/dev/null 2>&1 || true
  fi
  if [[ "$created_net" == "1" ]]; then
    docker network rm "$net" >/dev/null 2>&1 || true
  fi
  [[ -n "$work" ]] && rm -rf "$work"
}
trap cleanup EXIT

if [[ -z "${DATABASE_URL:-}" ]]; then
  echo "DATABASE_URL must point at a scratch PostgreSQL server" >&2
  exit 2
fi
command -v docker >/dev/null || { echo "docker is required" >&2; exit 2; }
command -v psql >/dev/null || { echo "psql is required" >&2; exit 2; }

work="$(mktemp -d /tmp/cn-beszel-e2e.XXXXXX)"
# Derive admin database URL and create the isolated test database.
db_base="${DATABASE_URL%%\?*}"
db_query=""
[[ "$DATABASE_URL" == *\?* ]] && db_query="?${DATABASE_URL#*\?}"
admin_url="${db_base%/*}/postgres${db_query}"
db_url="${db_base%/*}/${db_name}${db_query}"
psql "$admin_url" -v ON_ERROR_STOP=1 -c "CREATE DATABASE \"$db_name\"" >/dev/null

# Build the server from this checkout.
go build -o "$work/crowsnest" ./cmd/crowsnest
mkdir -p "$work/data"
port="$(python3 - <<'PY'
import socket
s=socket.socket(); s.bind(('0.0.0.0',0)); print(s.getsockname()[1]); s.close()
PY
)"
secret="$(python3 -c 'import secrets; print(secrets.token_hex(32))')"
export DATABASE_URL="$db_url"
export CROWSNEST_SECRET_KEY="$secret"
export CROWSNEST_DATA_DIR="$work/data"
export CROWSNEST_ADDR="0.0.0.0:${port}"
export CROWSNEST_ENV_FILE="$work/crowsnest.env"
export CROWSNEST_PUBLIC_URL="http://host.docker.internal:${port}"
"$work/crowsnest" migrate up > "$work/migrate.log" 2>&1
setsid "$work/crowsnest" serve --no-worker > "$work/serve.log" 2>&1 &
server_pid=$!
for _ in $(seq 1 60); do
  curl -fsS "http://127.0.0.1:${port}/readyz" >/dev/null 2>&1 && break
  sleep 0.5
done
curl -fsS "http://127.0.0.1:${port}/readyz" >/dev/null || { echo "server not ready" >&2; tail -30 "$work/serve.log" >&2; exit 1; }

cookie_jar="$work/cookies.txt"
curl -fsS -c "$cookie_jar" -H 'Content-Type: application/json' \
  -d '{"name":"Owner","email":"owner@example.com","password":"correct horse battery"}' \
  "http://127.0.0.1:${port}/api/v1/auth/setup" >/dev/null
csrf="$(awk '$6=="crowsnest_csrf"{print $7}' "$cookie_jar")"
for module in hosts metrics; do
  curl -fsS -b "$cookie_jar" -H "X-Crowsnest-CSRF: $csrf" -H 'Content-Type: application/json' \
    -X PATCH -d '{"enabled":true}' "http://127.0.0.1:${port}/api/v1/project-modules/${module}" >/dev/null
done

beszel_token="beszel-e2e-${db_name}"
curl -fsS -b "$cookie_jar" -H "X-Crowsnest-CSRF: $csrf" -H 'Content-Type: application/json' \
  -d "{\"name\":\"beszel-e2e-host\",\"beszelToken\":\"${beszel_token}\"}" \
  "http://127.0.0.1:${port}/api/v1/hosts" > "$work/host.json"
host_id="$(python3 -c "import json;print(json.load(open('$work/host.json'))['host']['id'])")"
hub_key="$(python3 -c "import json;print(json.load(open('$work/host.json')).get('beszelHubKey',''))")"
file_key="$(cat "$work/data/id_ed25519.pub")"
[[ "$hub_key" == "$file_key" && "$hub_key" == ssh-ed25519* ]] || { echo "hub key mismatch" >&2; exit 1; }

if ! docker network inspect "$net" >/dev/null 2>&1; then
  docker network create "$net" >/dev/null
  created_net=1
fi
docker rm -f "$agent_name" >/dev/null 2>&1 || true
docker run -d --rm --name "$agent_name" --network "$net" \
  --add-host host.docker.internal:host-gateway \
  -e "HUB_URL=http://host.docker.internal:${port}" \
  -e "KEY=${hub_key}" \
  -e "TOKEN=${beszel_token}" \
  -v /var/run/docker.sock:/var/run/docker.sock:ro \
  "$image" >/dev/null

echo "Waiting for Beszel agent handshake and first samples..."
up=0
containers=0
for _ in $(seq 1 60); do
  status_json="$(curl -fsS -b "$cookie_jar" "http://127.0.0.1:${port}/api/v1/hosts/${host_id}" || true)"
  if [[ -n "$status_json" ]]; then
    read -r up containers hostname cores < <(python3 - "$status_json" <<'PY'
import json,sys
d=json.loads(sys.argv[1]); h=d["host"]
print(1 if h.get("status")=="up" else 0, h.get("containerCount") or 0, h.get("hostname") or "-", h.get("cores") or 0)
PY
)
    if [[ "$up" == "1" && "$containers" -gt 0 ]]; then break; fi
  fi
  sleep 2
done
if [[ "$up" != "1" ]]; then
  echo "agent did not report an up host" >&2
  docker logs --tail 30 "$agent_name" >&2 || true
  tail -30 "$work/serve.log" >&2
  exit 1
fi
echo "Host up: name=beszel-e2e-host hostname=${hostname} cores=${cores} containers=${containers}"

# Common crowsnest_host_* series written to the embedded TSDB.
metrics_ok=0
for _ in $(seq 1 30); do
  cpu_json="$(curl -fsS -b "$cookie_jar" "http://127.0.0.1:${port}/api/v1/query?query=crowsnest_host_cpu_percent" || true)"
  up_json="$(curl -fsS -b "$cookie_jar" "http://127.0.0.1:${port}/api/v1/query?query=crowsnest_host_up" || true)"
  if python3 - "$cpu_json" "$up_json" <<'PY'
import json,sys
cpu=json.loads(sys.argv[1]); up=json.loads(sys.argv[2])
ok = bool(cpu.get("data",{}).get("result")) and bool(up.get("data",{}).get("result"))
sys.exit(0 if ok else 1)
PY
  then
    metrics_ok=1
    break
  fi
  sleep 2
done
if [[ "$metrics_ok" != "1" ]]; then
  echo "crowsnest_host_* series not found in TSDB" >&2
  exit 1
fi
echo "Metrics: $(curl -fsS -b "$cookie_jar" "http://127.0.0.1:${port}/api/v1/query?query=crowsnest_host_cpu_percent" | head -c 300)"

# Default host rules are created idempotently from the API.
rules_first="$(curl -fsS -b "$cookie_jar" -H "X-Crowsnest-CSRF: $csrf" -H 'Content-Type: application/json' -X POST -d '{}' "http://127.0.0.1:${port}/api/v1/hosts/default-alerts")"
rules_second="$(curl -fsS -b "$cookie_jar" -H "X-Crowsnest-CSRF: $csrf" -H 'Content-Type: application/json' -X POST -d '{}' "http://127.0.0.1:${port}/api/v1/hosts/default-alerts")"
python3 - "$rules_first" "$rules_second" <<'PY'
import json,sys
a=json.loads(sys.argv[1]); b=json.loads(sys.argv[2])
names=[r.get("name") for r in a.get("rules",[])]
assert len(names)==4 and all("crowsnest_host_" in (r.get("expr") or r.get("query") or "") for r in a.get("rules",[])), names
assert a.get("created")==4 and a.get("existing")==0, (a.get("created"), a.get("existing"))
assert b.get("created")==0 and b.get("existing")==4, (b.get("created"), b.get("existing"))
print("Default rules:", ", ".join(names), "(idempotent rerun: existing=4)")
PY

# Containers reported through the read-only Docker socket.
curl -fsS -b "$cookie_jar" "http://127.0.0.1:${port}/api/v1/hosts?source=beszel" > "$work/list.json"
python3 - "$work/list.json" <<'PY'
import json,sys
d=json.load(open(sys.argv[1]))
h=[x for x in d["hosts"] if x["name"]=="beszel-e2e-host"]
assert h and h[0]["status"]=="up" and h[0]["containerCount"]>0, d["hosts"]
print("Host list:", h[0]["name"], "status", h[0]["status"], "containers", h[0]["containerCount"])
PY

echo "Beszel agent E2E passed."

#!/usr/bin/env bash
# Reproducible soak/load runner: cycles tools/loadtest against a running
# crowsnest server, periodically checks /healthz and /readyz, and samples the
# server process RSS/CPU plus data-directory/DB growth when configured.
#
# 30-day owner-gate command (defaults run for 30 days, one 60 s cycle):
#   SOAK_SERVER_URL=https://crowsnest.example SOAK_API_KEY=cni_... \
#   SOAK_SERVER_PID=$(pidof crowsnest) SOAK_DATA_DIR=/var/lib/crowsnest \
#   SOAK_DATABASE_URL=postgres://... scripts/soak-30d.sh
#
# Smoke test (a few minutes):
#   SOAK_DURATION_SECONDS=60 SOAK_INTERVAL_SECONDS=10 SOAK_LOAD_SECONDS=2 \
#   SOAK_SERVER_URL=http://127.0.0.1:18080 SOAK_API_KEY=cni_... \
#   scripts/soak-30d.sh
set -euo pipefail

url="${SOAK_SERVER_URL:-http://127.0.0.1:8080}"
key="${SOAK_API_KEY:-${CROWSNEST_TOKEN:-}}"
duration="${SOAK_DURATION_SECONDS:-2592000}"
interval="${SOAK_INTERVAL_SECONDS:-60}"
load_seconds="${SOAK_LOAD_SECONDS:-10}"
concurrency="${SOAK_CONCURRENCY:-4}"
batch="${SOAK_BATCH:-25}"
protocol="${SOAK_PROTOCOL:-http}"
pid="${SOAK_SERVER_PID:-}"
data_dir="${SOAK_DATA_DIR:-}"
db_url="${SOAK_DATABASE_URL:-}"
out="${SOAK_OUT_DIR:-soak-$(date -u +%Y%m%dT%H%M%SZ)}"

if [[ -z "$key" ]]; then
  echo "SOAK_API_KEY (or CROWSNEST_TOKEN) with a cni_ ingest key is required" >&2
  exit 2
fi
if ! command -v curl >/dev/null 2>&1; then echo "curl is required" >&2; exit 2; fi
mkdir -p "$out"
csv="$out/samples.csv"
log="$out/soak.log"
echo "timestamp,elapsed_s,load_rc,accepted,errors,healthz_code,readyz_code,ready_ms,rss_kib,cpu_ticks,data_dir_kb,db_bytes" > "$csv"

loadtest="$out/loadtest"
go build -o "$loadtest" ./tools/loadtest

start="$(date +%s)"
cycles=0
failures=0
while :; do
  now="$(date +%s)"
  elapsed=$((now - start))
  if [[ "$elapsed" -ge "$duration" ]]; then break; fi
  cycles=$((cycles + 1))
  cycle_start="$(date +%s)"
  load_out="$out/load-$cycles.out"
  set +e
  "$loadtest" -url "$url" -protocol "$protocol" -key "$key" -concurrency "$concurrency" -duration "${load_seconds}s" -batch "$batch" -gzip > "$load_out" 2>&1
  load_rc=$?
  set -e
  accepted="$(sed -n 's/.*accepted=\([0-9]*\).*/\1/p' "$load_out" | head -1)"
  errors="$(sed -n 's/.*errors=\([0-9]*\).*/\1/p' "$load_out" | head -1)"
  accepted="${accepted:-0}"; errors="${errors:-0}"

  ready_start="$(date +%s%3N)"
  health_code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 "${url%/}/healthz" || echo 000)"
  ready_code="$(curl -s -o /dev/null -w '%{http_code}' --max-time 10 "${url%/}/readyz" || echo 000)"
  ready_ms=$(( $(date +%s%3N) - ready_start ))

  rss_kib=""
  cpu_ticks=""
  if [[ -n "$pid" && -r "/proc/${pid}/status" ]]; then
    rss_kib="$(awk '/^VmRSS:/ {print $2}' "/proc/${pid}/status" 2>/dev/null || true)"
    cpu_ticks="$(awk '{print $14 + $15}' "/proc/${pid}/stat" 2>/dev/null || true)"
  fi
  data_dir_kb=""
  if [[ -n "$data_dir" && -d "$data_dir" ]]; then
    data_dir_kb="$(du -sk "$data_dir" 2>/dev/null | awk '{print $1}' || true)"
  fi
  db_bytes=""
  if [[ -n "$db_url" ]] && command -v psql >/dev/null 2>&1; then
    db_bytes="$(psql "$db_url" -At -c 'SELECT pg_database_size(current_database())' 2>/dev/null || true)"
  fi
  ts="$(date -u +%FT%TZ)"
  printf '%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s,%s\n' \
    "$ts" "$elapsed" "$load_rc" "$accepted" "$errors" "$health_code" "$ready_code" "$ready_ms" \
    "$rss_kib" "$cpu_ticks" "$data_dir_kb" "$db_bytes" >> "$csv"
  printf '%s cycle=%s elapsed=%ss load_rc=%s accepted=%s errors=%s healthz=%s readyz=%s ready_ms=%s rss_kib=%s data_kb=%s db_bytes=%s\n' \
    "$ts" "$cycles" "$elapsed" "$load_rc" "$accepted" "$errors" "$health_code" "$ready_code" "$ready_ms" \
    "${rss_kib:-}" "${data_dir_kb:-}" "${db_bytes:-}" | tee -a "$log"
  if [[ "$load_rc" != "0" || "$health_code" != "200" || "$ready_code" != "200" ]]; then
    failures=$((failures + 1))
  fi
  # Sleep for the remainder of the cycle (or interval minus load time).
  sleep_for=$((interval - ($(date +%s) - cycle_start)))
  if [[ "$sleep_for" -gt 0 ]]; then
    remaining=$((duration - ($(date +%s) - start)))
    if [[ "$remaining" -le 0 ]]; then break; fi
    if [[ "$sleep_for" -gt "$remaining" ]]; then sleep_for="$remaining"; fi
    sleep "$sleep_for"
  fi
done
summary="soak finished: cycles=$cycles failures=$failures output=$out csv=$csv log=$log"
echo "$summary" | tee -a "$log"
if [[ "$failures" -gt 0 ]]; then
  exit 1
fi

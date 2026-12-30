#!/usr/bin/env bash
# D16 reproducible Crowsnest timing script.
# Usage:
#   CROWNEST_BIN=crowsnest D16_PROJECT=proj_default ./scripts/d16-benchmark.sh out.csv
# Optional: CROWNEST_PID=<serve pid> records server VmRSS (KiB) after each task.
# The same task list and CSV columns can be filled for competitor tools by
# following docs/d16-benchmark.md; this script never installs anything.
set -euo pipefail

out="${1:-d16-crowsnest.csv}"
bin="${CROWNEST_BIN:-crowsnest}"
project_args=()
if [[ -n "${D16_PROJECT:-}" ]]; then
  project_args=(--project "$D16_PROJECT")
fi

printf 'task,tool,elapsed_ms,exit_code,rss_kib,timestamp\n' > "$out"

rss_kib() {
  if [[ -n "${CROWNEST_PID:-}" && -r "/proc/${CROWNEST_PID}/status" ]]; then
    awk '/^VmRSS:/ {print $2}' "/proc/${CROWNEST_PID}/status"
  else
    printf ''
  fi
}

run_task() {
  local name="$1"
  shift
  local start end rc
  start=$(date +%s%N)
  set +e
  "$@" >/dev/null 2>&1
  rc=$?
  set -e
  end=$(date +%s%N)
  local elapsed=$(( (end - start) / 1000000 ))
  printf '%s,%s,%s,%s,%s,%s\n' "$name" "crowsnest" "$elapsed" "$rc" "$(rss_kib)" "$(date -u +%FT%TZ)" >> "$out"
}

# Tasks from docs/daily-use-plan.md D16 (first useful screen, busiest host,
# notification path, incident evidence). Keep the list stable across tools.
run_task "health" "$bin" health get --json "${project_args[@]}"
run_task "sites_list" "$bin" monitors list --json "${project_args[@]}"
run_task "hosts_list" "$bin" hosts list --json "${project_args[@]}"
run_task "hosts_containers" "$bin" hosts containers --json "${project_args[@]}"
run_task "incidents_list" "$bin" incidents list --json "${project_args[@]}"
run_task "metrics_cardinality" "$bin" metrics cardinality --json "${project_args[@]}"
run_task "metrics_query" "$bin" metrics query --query "up" --json "${project_args[@]}"
run_task "logs_search_last_1h" "$bin" logs list --range 1h --limit 200 --json "${project_args[@]}"
run_task "traces_search_last_1h" "$bin" traces list --range 1h --limit 50 --json "${project_args[@]}"
run_task "status_page_public" "$bin" public status mock --json

echo "wrote $out"

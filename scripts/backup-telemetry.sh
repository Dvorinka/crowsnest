#!/usr/bin/env bash
# Backup (or restore with --restore) the embedded metrics TSDB directory and
# optional ClickHouse telemetry tables. Stop the single writer or accept a
# crash-consistent copy; this script never deletes source data.
# Usage:
#   CROWSNEST_DATA_DIR=./data CROWSNEST_METRICS_DIR=./data/metrics \
#     scripts/backup-telemetry.sh backup ./backup-dir
#   CLICKHOUSE_HOST=127.0.0.1 CROWSNEST_CLICKHOUSE_URL=... \
#     scripts/backup-telemetry.sh backup ./backup-dir
#   scripts/backup-telemetry.sh restore ./backup-dir ./restored-data-dir
set -euo pipefail

action="${1:-backup}"
dest="${2:-}"
data_dir="${CROWSNEST_DATA_DIR:-./data}"
metrics_dir="${CROWSNEST_METRICS_DIR:-${data_dir}/metrics}"
if [[ "$action" == "restore" ]]; then
  restore_dir="${3:-$data_dir}"
fi

if [[ "$action" == "backup" ]]; then
  mkdir -p "$dest"
  if [[ -d "$metrics_dir" ]]; then
    tar -C "$(dirname "$metrics_dir")" -cf "$dest/metrics-tsdb.tar" "$(basename "$metrics_dir")"
    echo "archived $metrics_dir -> $dest/metrics-tsdb.tar"
  else
    echo "no TSDB directory at $metrics_dir (skipped)" >&2
  fi
  if [[ -n "${CROWSNEST_CLICKHOUSE_URL:-}" || -n "${CLICKHOUSE_HOST:-}" ]]; then
    if ! command -v clickhouse-client >/dev/null 2>&1; then
      echo "ClickHouse configured but clickhouse-client is not installed; use native BACKUP or install the client" >&2
      exit 1
    fi
    for table in otel_traces otel_logs span_metrics_1m dependency_metrics_1m product_events persons person_distinct_ids session_replay_events; do
      if clickhouse-client ${CLICKHOUSE_HOST:+"--host" "$CLICKHOUSE_HOST"} --query "EXISTS TABLE $table" 2>/dev/null | grep -qx 1; then
        clickhouse-client ${CLICKHOUSE_HOST:+"--host" "$CLICKHOUSE_HOST"} --query "SELECT * FROM $table FORMAT Native" > "$dest/clickhouse-$table.native"
        echo "dumped ClickHouse table $table"
      fi
    done
  fi
  echo "backup complete in $dest"
elif [[ "$action" == "restore" ]]; then
  if [[ ! -f "$dest/metrics-tsdb.tar" ]]; then
    echo "missing $dest/metrics-tsdb.tar" >&2
    exit 1
  fi
  mkdir -p "$restore_dir"
  tar -C "$restore_dir" -xf "$dest/metrics-tsdb.tar"
  echo "restored TSDB into $restore_dir"
  for dump in "$dest"/clickhouse-*.native; do
    [[ -e "$dump" ]] || continue
    table="$(basename "$dump" .native | sed 's/^clickhouse-//')"
    clickhouse-client ${CLICKHOUSE_HOST:+"--host" "$CLICKHOUSE_HOST"} --query "INSERT INTO $table FORMAT Native" < "$dump"
    echo "restored ClickHouse table $table"
  done
else
  echo "usage: $0 backup <dest-dir> | restore <backup-dir> <data-dir>" >&2
  exit 2
fi

#!/usr/bin/env bash
set -euo pipefail

usage() {
  echo "Usage: $0 [--agent | --rollback | --stop] /path/to/crowsnest" >&2
  exit 2
}

if [[ $EUID -ne 0 ]]; then
  echo "Run as root" >&2
  exit 1
fi

mode=server
bin_path=
for arg in "$@"; do
  case "$arg" in
    --agent) mode=agent ;;
    --rollback) mode=rollback ;;
    --stop) mode=stop ;;
    -h|--help) usage ;;
    *)
      if [[ -n "$bin_path" ]]; then usage; fi
      bin_path=$arg
      ;;
  esac
done

unit_dir=$(cd "$(dirname "$0")/.." && pwd)/deploy/systemd
version_dir=/usr/local/lib/crowsnest
current=/usr/local/bin/crowsnest
previous=$version_dir/crowsnest.previous
service=crowsnest
env_file=/etc/crowsnest.env

if [[ $mode == stop ]]; then
  if systemctl list-unit-files "$service.service" >/dev/null 2>&1; then
    systemctl stop "$service" || true
  fi
  echo "Stopped $service"
  exit 0
fi

if [[ $mode == rollback ]]; then
  if [[ ! -x $previous ]]; then
    echo "No previous binary at $previous to roll back to" >&2
    exit 1
  fi
  was_active=false
  if systemctl is-active --quiet "$service"; then was_active=true; fi
  install -d -m 0755 "$version_dir"
  cp -p "$current" "$version_dir/crowsnest.rollback"
  mv -f "$previous" "$current"
  mv -f "$version_dir/crowsnest.rollback" "$previous"
  systemctl daemon-reload
  if $was_active; then systemctl restart "$service"; fi
  echo "Rolled back to $("$current" version)"
  exit 0
fi

if [[ -z "$bin_path" || ! -f "$bin_path" ]]; then usage; fi
if [[ $mode == agent ]]; then
  service=crowsnest-agent
  env_file=/etc/crowsnest-agent.env
  unit="$unit_dir/crowsnest-agent.service"
else
  unit="$unit_dir/crowsnest.service"
fi
if [[ ! -f "$unit" ]]; then
  echo "Missing systemd unit $unit; run from the release archive root" >&2
  exit 1
fi

install -d -m 0755 "$version_dir"
if [[ -x $current ]] && ! cmp -s "$current" "$bin_path"; then
  cp -p "$current" "$previous"
fi
install -m 0755 "$bin_path" "$version_dir/crowsnest.new"
mv -f "$version_dir/crowsnest.new" "$current"
echo "Installed $("$current" version) to $current"

if [[ $mode == agent ]]; then
  if ! id -u crowsnest-agent >/dev/null 2>&1; then
    useradd --system --home-dir /var/lib/crowsnest-agent --create-home --shell /usr/sbin/nologin crowsnest-agent
  fi
  install -d -o crowsnest-agent -g crowsnest-agent /var/lib/crowsnest-agent /var/log/crowsnest-agent
  if [[ ! -f $env_file ]]; then
    cat > "$env_file" <<'ENV'
# Crowsnest agent environment
# CROWSNEST_SERVER=https://monitor.example.com
# CROWSNEST_AGENT_TOKEN=
# CROWSNEST_AGENT_NAME=
# CROWSNEST_AGENT_REGION=
ENV
    chmod 0640 "$env_file"
    chown root:crowsnest-agent "$env_file"
  fi
  install -m 0644 "$unit" "/etc/systemd/system/$service.service"
  systemctl daemon-reload
  systemctl enable "$service"
  echo "Installed. Edit $env_file, then: systemctl start $service"
  exit 0
fi

if ! id -u crowsnest >/dev/null 2>&1; then
  useradd --system --home-dir /var/lib/crowsnest --create-home --shell /usr/sbin/nologin crowsnest
fi
install -d -o crowsnest -g crowsnest /var/lib/crowsnest /var/log/crowsnest
if [[ ! -f $env_file ]]; then
  cat > "$env_file" <<'ENV'
# Crowsnest service environment
# DATABASE_URL=postgres://crowsnest:crowsnest@localhost:5432/crowsnest?sslmode=disable
# CROWSNEST_SECRET_KEY=
# CROWSNEST_PUBLIC_URL=http://localhost:8080
# CROWSNEST_DATA_DIR=/var/lib/crowsnest
ENV
  chmod 0640 "$env_file"
  chown root:crowsnest "$env_file"
fi
install -m 0644 "$unit" "/etc/systemd/system/$service.service"
systemctl daemon-reload
systemctl enable "$service"
if [[ -f $env_file ]] && grep -q '^DATABASE_URL=' "$env_file"; then
  systemctl restart "$service"
  echo "Restarted $service with the installed configuration"
else
  echo "Installed. Edit $env_file, then: systemctl start $service"
fi

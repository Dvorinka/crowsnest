#!/usr/bin/env bash
set -euo pipefail

if [[ $EUID -ne 0 ]]; then
  echo "Run as root" >&2
  exit 1
fi

bin_path=${1:-}
if [[ -z "$bin_path" || ! -f "$bin_path" ]]; then
  echo "Usage: $0 /path/to/crowsnest" >&2
  exit 2
fi

install -m 0755 "$bin_path" /usr/local/bin/crowsnest

if ! id -u crowsnest >/dev/null 2>&1; then
  useradd --system --home-dir /var/lib/crowsnest --create-home --shell /usr/sbin/nologin crowsnest
fi

install -d -o crowsnest -g crowsnest /var/lib/crowsnest /var/log/crowsnest

if [[ ! -f /etc/crowsnest.env ]]; then
  cat > /etc/crowsnest.env <<'EOF'
# Crowsnest service environment
# DATABASE_URL=postgres://crowsnest:crowsnest@localhost:5432/crowsnest?sslmode=disable
# CROWSNEST_SECRET_KEY=
# CROWSNEST_PUBLIC_URL=http://localhost:8080
# CROWSNEST_DATA_DIR=/var/lib/crowsnest
EOF
  chmod 0640 /etc/crowsnest.env
  chown root:crowsnest /etc/crowsnest.env
fi

install -m 0644 "$(dirname "$0")/../deploy/systemd/crowsnest.service" /etc/systemd/system/crowsnest.service

systemctl daemon-reload
systemctl enable crowsnest
echo "Installed. Edit /etc/crowsnest.env, then: systemctl start crowsnest"

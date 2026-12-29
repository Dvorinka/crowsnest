#!/usr/bin/env bash
# Fixture tests for scripts/install-cli.sh and scripts/install-app.sh (no network).
set -euo pipefail
here="$(cd "$(dirname "${BASH_SOURCE[0]}")" && pwd)"
tmp="$(mktemp -d)"
trap 'rm -rf "$tmp"' EXIT
mkdir -p "$tmp/pkg" "$tmp/rel/v0.0.1"
printf '#!/bin/sh\necho "crowsnest 0.0.1"\n' > "$tmp/pkg/crowsnest"; chmod +x "$tmp/pkg/crowsnest"
tar -czf "$tmp/rel/v0.0.1/crowsnest-v0.0.1-linux-amd64.tar.gz" -C "$tmp/pkg" crowsnest
(cd "$tmp/rel/v0.0.1" && sha256sum crowsnest-v0.0.1-linux-amd64.tar.gz > SHA256SUMS)
CROWSNEST_RELEASE_BASE_URL="file://$tmp/rel" CROWSNEST_OS=linux CROWSNEST_ARCH=x86_64 \
  "$here/install-cli.sh" --version v0.0.1 --prefix "$tmp/pfx" >/dev/null
[[ -x "$tmp/pfx/bin/crowsnest" ]] || { echo "FAIL: install-cli did not install binary" >&2; exit 1; }
printf '%064d  crowsnest-v0.0.1-linux-amd64.tar.gz
' 0 > "$tmp/rel/v0.0.1/SHA256SUMS"
if CROWSNEST_RELEASE_BASE_URL="file://$tmp/rel" CROWSNEST_OS=linux CROWSNEST_ARCH=x86_64 \
  "$here/install-cli.sh" --version v0.0.1 --prefix "$tmp/bad" >/dev/null 2>&1; then
  echo "FAIL: install-cli accepted a bad checksum" >&2; exit 1
fi
[[ ! -e "$tmp/bad/bin/crowsnest" ]] || { echo "FAIL: installed after mismatch" >&2; exit 1; }

mkdir -p "$tmp/src/Crowsnest-0.0.1" "$tmp/app-rel"
printf 'services: {}\n' > "$tmp/src/Crowsnest-0.0.1/docker-compose.yml"
printf 'CROWSNEST_SECRET_KEY=change-me-to-at-least-32-random-bytes\nCROWSNEST_PUBLIC_URL=http://localhost:8080\n# CROWSNEST_PORT=8080\n' > "$tmp/src/Crowsnest-0.0.1/.env.example"
tar -czf "$tmp/app-rel/v0.0.1.tar.gz" -C "$tmp/src" Crowsnest-0.0.1
CROWSNEST_RELEASE_BASE_URL="file://$tmp/app-rel" "$here/install-app.sh" --version v0.0.1 --dir "$tmp/app" --no-start >/dev/null
[[ -f "$tmp/app/docker-compose.yml" && -f "$tmp/app/.env" ]] || { echo "FAIL: install-app did not prepare checkout" >&2; exit 1; }
grep -q '^CROWSNEST_SECRET_KEY=.' "$tmp/app/.env"
! grep -q 'change-me' "$tmp/app/.env"
grep -q '^CROWSNEST_PORT=8080' "$tmp/app/.env"
"$here/install-cli.sh" --help >/dev/null
"$here/install-app.sh" --help >/dev/null
echo "Crowsnest installer tests passed"

#!/usr/bin/env bash
# Crowsnest CLI installer (Linux, macOS and FreeBSD).
#
#   curl -fsSL https://raw.githubusercontent.com/Dvorinka/crowsnest/main/scripts/install-cli.sh | bash
#
# Downloads the matching release binary, verifies it against SHA256SUMS, and
# installs `crowsnest` into $HOME/.local/bin for CLI access to a running
# server. No root and no database are required for the client CLI. For the
# server app see scripts/install-app.sh (Docker) or scripts/install.sh (systemd).
# Options:
#   --version vX.Y.Z   install a pinned release instead of the latest
#   --prefix DIR       install into DIR/bin (default: $HOME/.local)
#   --bin-dir DIR      install directly into DIR
#   --dry-run          print the plan without downloading or installing
#   -h, --help         show this help
# Environment overrides:
#   CROWSNEST_VERSION, CROWSNEST_PREFIX, CROWSNEST_OS, CROWSNEST_ARCH,
#   CROWSNEST_RELEASE_BASE_URL (default: GitHub releases download URL)
set -euo pipefail

REPO="Dvorinka/crowsnest"
VERSION="${CROWSNEST_VERSION:-}"
PREFIX="${CROWSNEST_PREFIX:-$HOME/.local}"
BIN_DIR=""
DRY_RUN=0
RELEASE_BASE="${CROWSNEST_RELEASE_BASE_URL:-}"

die() { printf 'error: %s\n' "$*" >&2; exit 1; }
need() { command -v "$1" >/dev/null 2>&1 || die "required tool not found: $1"; }
usage() { sed -n '2,17p' "$0" | sed 's/^# \{0,1\}//'; exit 0; }

while [[ $# -gt 0 ]]; do
  case "$1" in
    --version) [[ $# -ge 2 ]] || die "--version needs a value, e.g. --version v2.0.1"; VERSION="$2"; shift ;;
    --version=*) VERSION="${1#--version=}" ;;
    --prefix) [[ $# -ge 2 ]] || die "--prefix needs a directory"; PREFIX="$2"; shift ;;
    --prefix=*) PREFIX="${1#--prefix=}" ;;
    --bin-dir) [[ $# -ge 2 ]] || die "--bin-dir needs a directory"; BIN_DIR="$2"; shift ;;
    --bin-dir=*) BIN_DIR="${1#--bin-dir=}" ;;
    --dry-run) DRY_RUN=1 ;;
    -h|--help) usage ;;
    *) die "unknown argument: $1 (try --help)" ;;
  esac
  shift
done

os=$(uname -s)
arch=$(uname -m)
[[ -n "${CROWSNEST_OS:-}" ]] && os="$CROWSNEST_OS"
[[ -n "${CROWSNEST_ARCH:-}" ]] && arch="$CROWSNEST_ARCH"
case "$os" in
  Linux) os=linux ;;
  Darwin) os=darwin ;;
  FreeBSD) os=freebsd ;;
  linux|darwin|freebsd) ;;
  *) die "unsupported OS '$os' - Crowsnest publishes Linux, macOS and FreeBSD archives; on Windows use the .zip release asset" ;;
esac
case "$arch" in
  x86_64|amd64) arch=amd64 ;;
  aarch64|arm64) arch=arm64 ;;
  armv7l|armv7) arch=armv7 ;;
  *) die "unsupported architecture '$arch' (amd64/arm64/armv7 only)" ;;
esac

need curl
need tar
if [[ -z "$VERSION" ]]; then
  if [[ $DRY_RUN -eq 1 ]]; then
    echo "dry-run: no version pinned (set CROWSNEST_VERSION or --version vX.Y.Z); skipping latest lookup"
    VERSION="vX.Y.Z"
  else
    loc=$(curl -fsSLI -o /dev/null -w '%{url_effective}' "https://github.com/$REPO/releases/latest" 2>/dev/null) ||
      die "could not resolve the latest Crowsnest release - check your network, or pin one: --version v2.0.1"
    VERSION=${loc##*/tag/}
    [[ -n "$VERSION" && "$VERSION" != "$loc" ]] || die "could not read version from '$loc'"
  fi
fi
case "$VERSION" in v*) vnum=${VERSION#v} ;; *) vnum="$VERSION"; VERSION="v$VERSION" ;; esac
asset_ver="crowsnest-v${vnum}-${os}-${arch}.tar.gz"
if [[ -n "$RELEASE_BASE" ]]; then
  url="${RELEASE_BASE%/}/$VERSION/$asset_ver"
  sumurl="${RELEASE_BASE%/}/$VERSION/SHA256SUMS"
else
  url="https://github.com/$REPO/releases/download/$VERSION/$asset_ver"
  sumurl="https://github.com/$REPO/releases/download/$VERSION/SHA256SUMS"
fi
if [[ -n "$BIN_DIR" ]]; then bin_dir="$BIN_DIR"; else bin_dir="$PREFIX/bin"; fi
target="$bin_dir/crowsnest"

if [[ $DRY_RUN -eq 1 ]]; then
  echo "dry-run: $url"
  echo "dry-run: checksums $sumurl"
  echo "dry-run: os=$os arch=$arch asset=$asset_ver target=$target"
  exit 0
fi

iphash() {
  if command -v sha256sum >/dev/null 2>&1; then sha256sum "$1" | awk '{print tolower($1)}';
  elif command -v shasum >/dev/null 2>&1; then shasum -a 256 "$1" | awk '{print tolower($1)}';
  else die "sha256sum or shasum is required to verify $1"; fi
}

tmp=$(mktemp -d)
trap 'rm -rf "$tmp"' EXIT INT TERM
echo "crowsnest $VERSION ($os/$arch) -> $url"
curl -fsSL -o "$tmp/$asset_ver" "$url" || die "download failed for $asset_ver (check that $VERSION publishes $os/$arch)"
curl -fsSL -o "$tmp/SHA256SUMS" "$sumurl" || die "could not download SHA256SUMS for $VERSION"
expected=$(awk -v name="$asset_ver" '
  {
    line = $0; sub(/^[ \t]+/, "", line)
    digest = substr(line, 1, 64); rest = substr(line, 65)
    if (length(digest) == 64 && digest ~ /^[0-9a-fA-F]+$/ && rest ~ /^[ \t]+\*?[^ \t]/) {
      sub(/^[ \t]+\*?/, "", rest)
      if (rest == name) { print tolower(digest); found = 1; exit }
    }
  }
  END { if (!found) exit 3 }
' "$tmp/SHA256SUMS") || die "SHA256SUMS has no entry for $asset_ver"
actual=$(iphash "$tmp/$asset_ver")
[[ "$actual" == "$expected" ]] || die "checksum mismatch for $asset_ver (expected $expected, got $actual); nothing installed"
echo "checksum verified for $asset_ver"

tar -tzf "$tmp/$asset_ver" > "$tmp/members" || die "could not list $asset_ver"
while IFS= read -r member; do
  [[ -n "$member" ]] || continue
  case "$member" in /*) die "unsafe archive member (absolute path): $member" ;; esac
  case "/$member/" in */../*) die "unsafe archive member (parent traversal): $member" ;; esac
done < "$tmp/members"
mkdir -p "$tmp/extract"
tar -xzf "$tmp/$asset_ver" -C "$tmp/extract" || die "could not extract $asset_ver"
binary=$(find "$tmp/extract" -type f -name crowsnest | head -n 1)
[[ -n "$binary" && -s "$binary" ]] || die "$asset_ver did not contain a crowsnest binary"

mkdir -p "$bin_dir" || die "cannot create $bin_dir"
install -m 0755 "$binary" "$target" || die "could not install to $target"
echo "installed $target ($VERSION)"
case ":$PATH:" in *":$bin_dir:"*) ;; *) echo "note: $bin_dir is not on your PATH - add it or run with the full path" ;; esac
"$target" --version 2>/dev/null || true
echo "next: crowsnest login --server https://monitor.example.com --token-stdin"
echo "completions: crowsnest completion bash|zsh|fish"

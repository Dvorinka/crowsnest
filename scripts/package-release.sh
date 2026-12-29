#!/usr/bin/env bash
set -euo pipefail

version=${1:-}
if [[ ! $version =~ ^v[0-9]+\.[0-9]+\.[0-9]+(-[0-9A-Za-z]+([.-][0-9A-Za-z]+)*)?$ ]]; then
  printf 'Usage: %s vMAJOR.MINOR.PATCH[-PRERELEASE]\n' "$0" >&2
  exit 2
fi

cd "$(dirname "$0")/.."
output="$PWD/dist/release/$version"
mkdir -p "$output"
scratch=$(mktemp -d)
trap 'rm -rf -- "$scratch"' EXIT

(cd web && pnpm build)
build="$scratch/source"
mkdir "$build"
tar --exclude='internal/webui/dist' -cf - go.mod go.sum api cmd docs internal migrations scripts deploy | tar -xf - -C "$build"
mkdir -p "$build/internal/webui/dist"
cp -a web/dist/. "$build/internal/webui/dist/"
for platform in linux/amd64 linux/arm64 linux/arm/v7 darwin/amd64 darwin/arm64 windows/amd64 windows/arm64 freebsd/amd64; do
  os=${platform%%/*}
  rest=${platform#*/}
  arch=${rest%%/*}
  variant=${rest#*/}
  if [[ $variant == "$rest" ]]; then variant=""; fi
  arch_label=$arch
  if [[ $arch == arm && -n $variant ]]; then arch_label="arm${variant}"; fi
  package="crowsnest-${version}-${os}-${arch_label}"
  work="$scratch/$package"
  binary=crowsnest
  if [[ $os == windows ]]; then
    binary=crowsnest.exe
  fi
  mkdir "$work"
  (
    cd "$build"
    env CGO_ENABLED=0 GOOS="$os" GOARCH="$arch" ${variant:+GOARM=${variant#v}} go build -trimpath \
      -ldflags="-s -w -X main.version=$version" \
      -o "$work/$binary" ./cmd/crowsnest
  )
  cp LICENSE NOTICE "$work/"
  install -d "$work/scripts" "$work/deploy/systemd" "$work/docs"
  install -m 0755 scripts/install.sh scripts/install-cli.sh scripts/install-app.sh "$work/scripts/"
  install -m 0644 deploy/systemd/crowsnest.service deploy/systemd/crowsnest-agent.service "$work/deploy/systemd/"
  install -m 0644 docs/install.md "$work/docs/install.md"
  tar -C "$scratch" -czf "$output/$package.tar.gz" "$package"
done

helm package charts/crowsnest --version "${version#v}" --app-version "$version" --destination "$output"
(
  cd "$output"
  sha256sum "crowsnest-${version#v}.tgz" crowsnest-"$version"-*.tar.gz > SHA256SUMS
)
printf '%s\n' "$output"

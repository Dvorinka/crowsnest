#!/usr/bin/env bash
set -euo pipefail

image=${1:?Usage: smoke-image.sh IMAGE VERSION}
version=${2:?Usage: smoke-image.sh IMAGE VERSION}
network="crowsnest-smoke-$$"
volume="crowsnest-smoke-data-$$"
pg=
app=
network_created=false
volume_created=false

cleanup() {
  if [[ -n $app ]]; then docker rm -f "$app" >/dev/null; fi
  if [[ -n $pg ]]; then docker rm -f "$pg" >/dev/null; fi
  if $volume_created; then docker volume rm "$volume" >/dev/null; fi
  if $network_created; then docker network rm "$network" >/dev/null; fi
}
trap cleanup EXIT

test "$(docker run --rm "$image" version)" = "crowsnest $version"
test "$(docker image inspect "$image" --format '{{.Config.User}}')" = 65532

docker network create "$network" >/dev/null
network_created=true
docker volume create "$volume" >/dev/null
volume_created=true
pg=$(docker run -d --network "$network" --network-alias db \
  --tmpfs /var/lib/postgresql/data -e POSTGRES_PASSWORD=release-test postgres:16-alpine)
for ((attempt=0; attempt<60; attempt++)); do
  if docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres >/dev/null 2>&1; then break; fi
  sleep 1
done
docker exec "$pg" pg_isready -h 127.0.0.1 -U postgres
export DATABASE_URL="postgres://postgres:release-test@db:5432/postgres?sslmode=disable"
docker run --rm --network "$network" -e DATABASE_URL "$image" migrate up >/dev/null
docker run --rm --network "$network" -e DATABASE_URL "$image" migrate up
# KERN job containers talk to the host Docker daemon, so a loopback-published
# port lives on the host loopback, not inside this container. Bind the
# host-gateway address when it is reachable (KERN) and keep loopback elsewhere.
bind_host=127.0.0.1
if getent hosts host.docker.internal >/dev/null 2>&1; then
  bind_host="$(getent hosts host.docker.internal | awk 'NR==1 {print $1}')"
fi
app=$(docker run -d --read-only --network "$network" -p "${bind_host}::8080" \
  -e DATABASE_URL -e CROWSNEST_PUBLIC_URL=http://localhost:8080 \
  -e CROWSNEST_SECRET_KEY=synthetic-runtime-secret-release-smoke -v "$volume:/data" "$image")
address=$(docker port "$app" 8080/tcp | head -n1)
for ((attempt=0; attempt<60; attempt++)); do
  if curl -fsS "http://$address/readyz" >/dev/null 2>&1; then break; fi
  if [[ $(docker inspect "$app" --format '{{.State.Running}}') != true ]]; then
    docker logs "$app"
    exit 1
  fi
  sleep 1
done
curl -fsS "http://$address/readyz"
curl -fsS "http://$address/" | grep 'id="root"'
# Docker copies the image directory ownership into an empty named volume.
docker cp "$app:/data" - | tar --numeric-owner -tvf - | grep '65532/65532'

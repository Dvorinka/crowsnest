# Install Crowsnest

Crowsnest needs PostgreSQL 16 or newer. The dashboard and database migrations
are embedded in the binary. Choose a release binary, Docker Compose, or the
Helm chart. This page covers the current Postgres deployment. See
[development](development.md) for running from a checkout and
[platform architecture](platform/architecture.md) for planned store and role
expansion.

## One-line installers

For the CLI client (no root, no database; installs into `~/.local/bin`):

```sh
curl -fsSL https://raw.githubusercontent.com/Dvorinka/crowsnest/main/scripts/install-cli.sh | bash
```

For a self-hosted Docker Compose stack (PostgreSQL included; generates
`CROWSNEST_SECRET_KEY` in `.env`):

```sh
curl -fsSL https://raw.githubusercontent.com/Dvorinka/crowsnest/main/scripts/install-app.sh | bash
```

Both scripts accept `--version vX.Y.Z`, `--dry-run` and `--help`. The CLI
installer verifies `SHA256SUMS`; the app installer needs Docker Compose v2.

## Release binaries

From [GitHub Releases](https://github.com/Dvorinka/crowsnest/releases), download the archive for your operating system and CPU architecture and the
matching `SHA256SUMS`. Release workflows build 8 targets: Linux (`amd64`,
`arm64`, `armv7`), macOS (`amd64`, `arm64`), Windows (`amd64`, `arm64`), and
FreeBSD (`amd64`). Cross-built archives do not replace native runtime checks.
On Linux, verify an archive before extracting it:

```sh
grep -F 'crowsnest-v2.0.1-linux-amd64.tar.gz' SHA256SUMS | sha256sum --check
```

Replace the example version with the one you downloaded. Set `DATABASE_URL`
and a unique `CROWSNEST_SECRET_KEY` of at least 32 characters in the service
environment. Set `CROWSNEST_PUBLIC_URL` to the public origin and
`CROWSNEST_DATA_DIR` to a directory the service can write to. Run
`crowsnest migrate up` followed by `crowsnest serve`, then open the dashboard
and create the owner account. Use `crowsnest.exe` on Windows.

## systemd service

A [systemd unit](../deploy/systemd/crowsnest.service) and an installer,
[scripts/install.sh](../scripts/install.sh), ship in release archives (with
the agent unit and `scripts/install.sh --agent`). As
root, from the extracted archive, run `scripts/install.sh /path/to/crowsnest`.
It installs the binary to `/usr/local/bin/crowsnest`, keeps the previous
binary at `/usr/local/lib/crowsnest/crowsnest.previous`, creates a `crowsnest`
system user with data under `/var/lib/crowsnest` and logs under
`/var/log/crowsnest`, writes a commented `/etc/crowsnest.env`, and enables the
unit. Edit that file before starting, or use `systemctl edit crowsnest` after
the first start. When `DATABASE_URL` is present in `/etc/crowsnest.env`,
re-running the installer restarts the service on the new binary.

The unit runs `crowsnest migrate up` in `ExecStartPre`, so a database with
pending migrations fails the start rather than serving. The installer writes
the unit with `0644` and does not configure PostgreSQL; install and point
`DATABASE_URL` at your cluster yourself. Check progress with
`systemctl status crowsnest` and logs with `journalctl -u crowsnest -f`.

Upgrade and rollback use the same script. Copy the new binary into place with
`scripts/install.sh /path/to/new/crowsnest`, and revert with
`scripts/install.sh --rollback`. `scripts/install.sh --stop` stops the service
without removing its data. The installer does not roll back PostgreSQL; take
a [backup](backup-restore.md) before upgrading across migrations.

### Host agent service

The same binary runs the host agent. From the extracted archive run
`sudo scripts/install.sh --agent /path/to/crowsnest`. It installs the
`crowsnest-agent` unit, creates a `crowsnest-agent` system user and writes a
commented `/etc/crowsnest-agent.env`. Set `CROWSNEST_SERVER` and the per-host
`CROWSNEST_AGENT_TOKEN` from **Hosts > Add host**, plus optional name/region
values, then `systemctl enable --now crowsnest-agent`. Add the agent user to
the `docker` group only when container metrics are required. Check logs with
`journalctl -u crowsnest-agent -f`.

## Docker Compose

For a local installation from a checkout, run `docker compose up -d --build`.
The bundled Compose file starts PostgreSQL, runs the migrations, and serves the
UI on `http://localhost:8080`. Set deployment secrets before making it
reachable to other machines.

Published image tags match the GitHub release tags. For a deployment with an
existing PostgreSQL database, set the connection and application environment
as above. Run the same image once with arguments `migrate up`, then start it
with `serve`. The image runs as UID/GID 65532 and listens on port 8080.
Mount a volume at `/data` for cached favicons. Give UID 65532 write access
when using a bind mount. The database holds screenshot images.

## Kubernetes with Helm

Download the chart archive from the release alongside `SHA256SUMS`. The
chart needs an existing PostgreSQL database and Kubernetes Secret in the
release namespace. Create the Secret with `DATABASE_URL` and
`CROWSNEST_SECRET_KEY` using your deployment's secret management. Optional
values such as `CROWSNEST_PROBE_TOKEN`, `SMTP_URL`, and the connection
profile variables can be added to the same Secret.

```yaml
# values-production.yaml
existingSecret: crowsnest-secrets
publicURL: https://monitor.example.com
ingress:
  enabled: true
  className: nginx
  host: monitor.example.com
  tlsSecret: monitor-tls
# Optional pre-existing volume for the favicon cache
# persistence:
#   existingClaim: crowsnest-cache
```

```sh
helm upgrade --install crowsnest ./crowsnest-2.0.1.tgz \
  --namespace monitoring --values values-production.yaml --wait
```

Replace the chart filename with the downloaded version. Install an Ingress
controller and provision the TLS Secret separately. Configure WebSocket
upgrades on the controller when using probes. Without Ingress, access the
ClusterIP service with `kubectl port-forward -n monitoring svc/crowsnest
8080:8080` and use `http://localhost:8080` as `publicURL`.

The chart runs one server replica with a migration init container. An
upgrade stops the old replica before starting the new one, so plan for a
short interruption. A Helm rollback changes Kubernetes resources and the
image tag. It does not roll back PostgreSQL. Read the
[backup and restore runbook](backup-restore.md) before upgrading.

## Install shapes

| Shape | When | Where | Notes |
|---|---|---|---|
| Core (default) | Small team, one Postgres | Docker Compose (`docker-compose.yml`), release binary + systemd, Helm chart | One binary runs `serve`, `ingest` and `worker`; logs/traces/events use the PostgreSQL-first telemetry store; no ClickHouse required. |
| Full | Traces/logs volume beyond Postgres comfort | Compose profile `full` (`docker compose --profile full up -d`) or Helm values | Adds ClickHouse (`CROWSNEST_CLICKHOUSE_URL`); `crowsnest migrate up` applies ClickHouse migrations; Postgres remains the control plane. |
| Split roles (`CROWSNEST_ROLES`) | Scale ingest and workers separately | systemd units or Helm replicas for `ingest`, `worker`, and one `serve` metrics owner | Each ingest node keeps its own persistent spool volume; in remote metrics mode (`CROWSNEST_METRICS_REMOTE_WRITE_URL`/`QUERY_URL`) any `serve` replica can sit behind a load balancer. Losing an ingest disk loses undrained spool data. |
| Kubernetes | Existing cluster | Helm chart (`charts/crowsnest`) | Migration init container, one Postgres, optional ClickHouse profile; upgrade stops the old replica first. |

Upgrade path: take a [backup](backup-restore.md), run the new release's
`crowsnest migrate up` (migrations and settings are append-only; earlier
v1.3 to current upgrade is covered by `TestV131ToLatestUpgradePreservesData`),
then start `serve --no-worker`, check `/readyz`, and enable workers. Runtime
settings stored from Settings/CLI/MCP live in `runtime_settings` and are
re-applied to the managed ENV file at startup.

## Runtime configuration

[The sample environment](../.env.example) contains safe development defaults.
Use `crowsnest config check` with the service environment before boot. It
validates settings without contacting the database.

Runtime settings are managed from **Settings > Runtime**, `crowsnest settings
list|get|set|unset|sync|diff|schema`, MCP tool calls, or a `runtimeSettings:`
block in config as code (`crowsnest apply`). A saved override is sealed in
PostgreSQL with `CROWSNEST_SECRET_KEY`, wins over ENV and the default, is
audited, and is written to the managed ENV file at `CROWSNEST_ENV_FILE`
(default `/etc/crowsnest/crowsnest.env`, mode `0600`, atomic rename with
bounded backups). See the [settings contract](settings-contract.md). Manage
DNS resolver, private-target allowance, metrics limits, ClickHouse and blob
URLs, spool limits, syslog and OIDC there instead of editing ENV files.

The variables below stay ENV-only: bootstrap values needed before the database
or settings key store exists, per-process agent/probe configuration, and
client-only CLI settings.

| ENV-only setting | Purpose |
|---|---|
| `DATABASE_URL`, `CROWSNEST_SECRET_KEY` | Database connection and the secret that decrypts stored settings and signs sessions |
| `CROWSNEST_ADDR`, `CROWSNEST_DATA_DIR`, `CROWSNEST_ROLES`, `CROWSNEST_ENV_FILE` | Bind address, writable cache path, process role split and managed ENV file path |
| `CROWSNEST_PROBE_TOKEN`, `CROWSNEST_PROBE_SERVER`, `CROWSNEST_PROBE_REGION`, `CROWSNEST_PROBE_NAME` | Per-probe process enrollment and metadata (`crowsnest probe` / `crowsnest agent --checks-only`) |
| `CROWSNEST_SERVER`, `CROWSNEST_AGENT_TOKEN`, `CROWSNEST_AGENT_NAME`, `CROWSNEST_AGENT_REGION`, `CROWSNEST_AGENT_INTERVAL`, `CROWSNEST_AGENT_CHECKS_ONLY` | Per-agent process connection and mode |
| `CROWSNEST_AGENT_STATSD_ADDR`, `CROWSNEST_STATSD_ADDR`, `CROWSNEST_AGENT_SCRAPE_TARGETS`, `CROWSNEST_DOCKER_SOCKET`, `DOCKER_HOST` | Per-agent local listeners, scrape targets and container runtime socket |
| `CROWSNEST_AGENT_LOG_FILES`, `CROWSNEST_AGENT_LOG_STATE`, `CROWSNEST_AGENT_LOG_DOCKER`, `CROWSNEST_AGENT_LOG_JOURNALD` | Per-agent log tailing |
| `CROWSNEST_CONFIG`, `CROWSNEST_PROFILE`, `CROWSNEST_SERVER`, `CROWSNEST_TOKEN`, `CROWSNEST_PROJECT`, `CROWSNEST_EMAIL` | Client-only CLI profile, token and project selection |
| `CLOUDFLARE_API_TOKEN`, `CLOUDFLARE_API_URL` | Cloudflare DNS CLI credentials (`DNS:Edit` permission for managed zones) and optional test API override |
| `CROWSNEST_DB_PORT`, `CROWSNEST_PORT` | Compose host port overrides. Default 5433 for Postgres and 8080 for the app |

The remaining runtime settings are registry-managed (`CROWSNEST_PUBLIC_URL`,
`CROWSNEST_LOG_LEVEL`, `CROWSNEST_SECURE_COOKIES`, `CROWSNEST_CHROMIUM_PATH`,
`CROWSNEST_DNS_RESOLVER`, `CROWSNEST_ALLOW_PRIVATE_TARGETS`,
`CROWSNEST_MMDB_ASN`, `CROWSNEST_MMDB_CITY`, `CROWSNEST_CRTSH_ENABLED`,
`CROWSNEST_RDAP_ENABLED`, `CROWSNEST_BLOB_URL`, `CROWSNEST_SPOOL_DIR`,
`CROWSNEST_SPOOL_MAX_BYTES`, `CROWSNEST_METRICS_DIR`,
`CROWSNEST_METRICS_RETENTION`, `CROWSNEST_METRICS_MAX_BYTES`,
`CROWSNEST_METRICS_MAX_SERIES_PER_METRIC`,
`CROWSNEST_METRICS_REMOTE_WRITE_URL`, `CROWSNEST_METRICS_REMOTE_QUERY_URL`,
`CROWSNEST_SCRAPE_FILE_SD_ROOTS`, `CROWSNEST_SCRAPE_DOCKER_SD_SOCKETS`,
`CROWSNEST_CLICKHOUSE_URL`, `CROWSNEST_CLICKHOUSE_READ_URL`,
`CROWSNEST_INBOX_IMAP_URL`, `CROWSNEST_SYSLOG_UDP_ADDR`,
`CROWSNEST_SYSLOG_TCP_ADDR`, `CROWSNEST_SYSLOG_ALLOWLIST`,
`CROWSNEST_SYSLOG_PROJECT`, `CROWSNEST_SYSLOG_TLS_CERT`,
`CROWSNEST_SYSLOG_TLS_KEY`, `CROWSNEST_SYSLOG_TLS_CA`, `SMTP_URL`,
`OIDC_ISSUER`, `OIDC_CLIENT_ID`, `OIDC_CLIENT_SECRET`). `crowsnest settings
schema --json` lists every key with its type, default, group, secret flag and
whether it is hot-reloadable or requires a restart. `CROWSNEST_PUBLIC_URL` is
still expected in ENV for `serve` boot links, but can be changed at runtime
afterward. ClickHouse and syslog settings apply after a restart; the API
applies DNS, private-target, SMTP, public URL, Chromium and OIDC changes live.

In Compose, leave the spool and metrics directories unset to keep both on
the `/data` volume. If you override either path, mount writable persistent
storage at that path inside the container. If the container user cannot write
`/etc/crowsnest/crowsnest.env`, the override still applies and Settings shows
`env_sync: error` with the path and reason; fix the mount or set
`CROWSNEST_ENV_FILE` to a writable path and run `crowsnest settings sync`.

In Compose, leave the spool and metrics directories unset to keep both on
the `/data` volume. If you override either path, mount writable persistent
storage at that path inside the container.

Both `crowsnest agent` (full host/container metrics) and
`crowsnest agent --checks-only` (alias `crowsnest probe`, regional checks)
ship in the single binary and release archives. For Proxmox VE LXC monitoring,
store the monitoring API token in the server environment under the variable
name configured in **Hosts > Proxmox VE** (for example
`CROWSNEST_PVE_MONITOR_TOKEN`) and ensure `CROWSNEST_ALLOW_PRIVATE_TARGETS=true`
when polling a private LAN origin. See [platform/proxmox.md](platform/proxmox.md)
for certificate SAN guidance and planned opt-in power actions.

## Upgrade and verify

Check the installed version, available migrations and
[backup/restore procedure](backup-restore.md) before upgrading. Keep the
server, worker and any probes on a compatible revision. Verify
`/healthz`, `/readyz` and the dashboard after startup. For a development
checkout with local migrations, use the whole migration chain that matches
the running code. See [development verification](development.md#required-evidence).

## Build a release locally

On Linux, install the project's Go, Node.js and pnpm versions plus Helm,
then install frontend dependencies with `pnpm --dir web install --frozen-lockfile`.
Run `scripts/package-release.sh v2.0.1` to assemble archives (Linux amd64,
arm64 and armv7; macOS amd64/arm64; Windows amd64/arm64; FreeBSD amd64), the
Helm chart and checksums in `dist/release/v2.0.1`. Each archive contains the
combined server/agent binary, both systemd units, installers and this guide.
The tagged GitHub workflow runs CI before building and smoke-testing the
Linux amd64 image and publishing archives, checksums and the Linux
amd64/arm64/armv7 image to GitHub Container Registry. Cross-built archives are not runtime evidence for
Windows, macOS, FreeBSD or ARM; run them on the matching OS before relying on
them.

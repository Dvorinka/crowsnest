# Documentation

[Vision](vision.md) defines product intent. [Roadmap](../ROADMAP.md) owns
release scope and acceptance. [CHANGELOG.md](../CHANGELOG.md) records
published releases. [HANDOFF.md](../HANDOFF.md) tracks the current checkout,
verification logs, and open external gates.

## Start and operate

| Doc | Use |
|---|---|
| [Install](install.md) | Release binaries, systemd units, Docker Compose, and Helm chart |
| [Monitors and probes](monitors-and-probes.md) | Accounts, regional probes, database/gRPC/MQTT monitors, exports, geolocation, screenshots |
| [Config as code](config-as-code.md) | YAML reconciliation with `crowsnest apply` |
| [External dependencies](dependencies.md) | Required Postgres, optional ClickHouse/S3, and every outbound feature |
| [Backup and restore](backup-restore.md) | PostgreSQL and embedded TSDB backup and recovery |
| [CLI reference](cli.md) | Generated list of every command, flag, profile, exit code and streaming mode |
| [MCP server](mcp.md) | Generated task-tool catalog, stdio and HTTP transports, resources, prompts and safety |
| [API coverage](api-coverage.md) | Generated map of every OpenAPI operation to CLI, MCP or an explicit exclusion |
| [API versions](api-versioning.md) and [OpenAPI](../api/openapi.yaml) | v1 compatibility policy and full HTTP contract |

## Modules and protocols

| Doc | Use |
|---|---|
| [Product modules](platform/modules.md) | Where each feature lives in the UI, live vs planned status, and MVP scope |
| [Ingest protocols](platform/ingest.md) | Sentry, Prometheus, OTLP, PostHog, Segment, webhooks, agent, Beszel, and planned Loki/syslog |
| [Custom events](platform/telemetry.md) | Postgres custom-events receiver, schema discovery, and measure query contract |
| [Proxmox VE](platform/proxmox.md) | Shipped read-only LXC discovery/metrics and planned opt-in power controls |
| [Migration guide](platform/migration.md) | Moving from Uptime Kuma, Beszel, Prometheus, Alertmanager, Grafana, Sentry, and others |
| [Inbox](platform/inbox.md) | v1.6 customer reports, context snapshots, routing, and reply spec |

## Architecture and design

| Doc | Use |
|---|---|
| [Core architecture](architecture.md) | Binary commands, data model, scheduler, safe networking, and configuration |
| [Platform architecture](platform/architecture.md) | Roles, stores, ingest pipeline, Sightline correlation, budgets, and target layout |
| [Tenancy](platform/tenancy.md) | Workspaces, projects, modules, scope boundaries, and isolation tests |
| [Pennant design system](design/system.md) | Brand mark, colour tokens, typography, charts, components, and showcase captures |
| [Accessibility evidence](accessibility.md) | Automated browser verification matrix and open manual screen-reader closeout |

## Contributing and maintainers

| Doc | Use |
|---|---|
| [Development and verification](development.md) | Local setup, mock vs real API, verification gates, and failure recovery |
| [Project map](project-map.md) | Package owners, HTTP/data flows, routes, tests, and migration chain |
| [Contributing](../CONTRIBUTING.md) and [Code of Conduct](../CODE_OF_CONDUCT.md) | Contribution workflow and community standards |
| [Security policy](../SECURITY.md) | Supported versions, scope, and private vulnerability reporting |
| [Clean-room policy](porting.md) and [NOTICE](../NOTICE) | Original-code rules, dependency licenses, and attribution |
| [Agent rules](../AGENTS.md) and [project brief](../PROMPT.md) | Rules for contributors and coding agents |
| [Execution guide](completion-plan.md) and [later phases](phases.md) | Slice recipes, owner gates, and v1.4 to v3.0 acceptance specs |

## Area codenames

The UI uses plain words. Docs, branches, and issue labels may use these phase
and area codenames:

| Codename | Area |
|---|---|
| Lookout | Overview |
| Sightline | Incident correlation |
| Registry, Beacons, Lighthouse | Domains, checks, status pages |
| Engine room | Hosts |
| Soundings | Metrics |
| Charts | Dashboards |
| Flares | Errors |
| Wake | Traces |
| Logbook | Logs |
| Tides | Analytics |
| Spyglass | Replays |
| Pennants | Flags |
| Signals, Watch, Bridge | Alerts, on-call, incidents |

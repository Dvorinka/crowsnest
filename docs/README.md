# Docs

[Vision](vision.md) defines the product. [Roadmap](../ROADMAP.md) defines
release scope and acceptance. [Handoff](../HANDOFF.md) records the current
stage. [Execution guide](completion-plan.md) gives the next agent the
current slices, and [later phases](phases.md) continues through v3.0.

## Work on the repository

| Doc | Use |
|---|---|
| [Agent rules](../AGENTS.md) and [project brief](../PROMPT.md) | Startup, invariants, execution and continuation |
| [Execution guide](completion-plan.md) | Slice recipe, known traps, slices A1 to A4, owner gates |
| [Later phases](phases.md) | Slices, defaults and proof for v1.4 to v3.0 |
| [Project map](project-map.md) | Package owners, route and data flow, real and sample screens, tests |
| [Development and verification](development.md) | Setup, real vs mock API, release gates, recovery, docs checklist |
| [Handoff](../HANDOFF.md) | Current checkout, local implementations, measured evidence, next action |
| [Accessibility evidence](accessibility.md) | Automated coverage and remaining manual acceptance |
| [Contributing](../CONTRIBUTING.md) and [security reporting](../SECURITY.md) | Contribution and reporting paths |
| [Porting map](porting.md) and [NOTICE](../NOTICE) | Allowed source files, permissions and attribution |
| [Pennant design system](design/system.md) and [preview](../preview/README.md) | Live design rules and historical reference app |

## Use and operate Core

| Doc | Use |
|---|---|
| [Core architecture](architecture.md) | Binary layout, data model, scheduler, probes |
| [Install](install.md) | Release binaries, systemd, Docker Compose, Helm |
| [Config as code](config-as-code.md) | YAML reconciliation with `crowsnest apply` |
| [API versions](api-versioning.md) and [OpenAPI](../api/openapi.yaml) | Compatibility policy and exact contract |
| [Backup and restore](backup-restore.md) | Backup and recovery verification |
| [MCP](mcp.md) | Agent access and scoped safe writes over streamable HTTP |

## Build the platform

| Doc | Use |
|---|---|
| [Platform architecture](platform/architecture.md) | Target roles, stores, ingest, query, alerting, Sightline and budgets |
| [Tenancy](platform/tenancy.md) | Current workspaces, projects and modules, scope inventory, remaining work |
| [Product modules](platform/modules.md) | Where things live in the UI and each module's MVP |
| [Ingest protocols](platform/ingest.md) | Current and planned wire formats and authentication |
| [Custom events](platform/telemetry.md) | Current Postgres receiver/measurement contract and remaining platform work |
| [Inbox](platform/inbox.md) | Intake, conversations, routing and reply delivery |
| [Proxmox](platform/proxmox.md) | Planned LXC discovery, metrics and opt-in operator controls |
| [Migration guide](platform/migration.md) | Supported and planned import paths |
| [Landscape](platform/landscape.md) and [source analysis](analysis.md) | Design and reuse research |

## Names

The product uses plain words. Docs, branches and issue labels may use the
area codenames:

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

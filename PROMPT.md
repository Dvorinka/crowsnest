# Crowsnest agent brief

Crowsnest is a self-hosted monitoring platform. The Core monitors domains,
uptime and status. The platform connects hosts, metrics, errors, traces, logs,
customer reports, product analytics and on-call on one timeline. Sightline
uses deterministic correlation. The project is `github.com/Dvorinka/crowsnest`.

Read [AGENTS.md](AGENTS.md) for operating rules,
[ROADMAP.md](ROADMAP.md) for release order, and [HANDOFF.md](HANDOFF.md) for
the current checkout, evidence and next action. Use the
[project map](docs/project-map.md) to trace a feature,
[development guide](docs/development.md) to run checks and
[docs index](docs/README.md) to find its design. On a cold start, inspect
the actual Git and environment state before trusting a historical checkpoint.

Choose the first ready task in the active roadmap phase. Close a small
vertical slice through its actual entry point, contract, store, runtime,
tests and UI as appropriate. Record evidence, then move to the next ready
task when continuous execution is authorized. Follow the dependency and
handoff rules in [AGENTS.md](AGENTS.md) when a slice is blocked.

Read [the vision](docs/vision.md) for product decisions,
[porting rules](docs/porting.md) for reuse, and
[the Pennant design system](docs/design/system.md) for UI.

# Crowsnest agent brief

Crowsnest is a self-hosted monitoring platform. The Core monitors domains,
uptime and status. The platform connects hosts, metrics, errors, traces, logs,
customer reports, product analytics and on-call on one timeline. Sightline
uses deterministic correlation. The project is `github.com/Dvorinka/crowsnest`.

Read [AGENTS.md](AGENTS.md) for operating rules,
[ROADMAP.md](ROADMAP.md) for release acceptance, [HANDOFF.md](HANDOFF.md) for
the current checkout, evidence and next action, the
[execution guide](docs/completion-plan.md) for the slice recipe and slices A1
to A4, and [phases.md](docs/phases.md) for v1.4 to v3.0. Use the
[project map](docs/project-map.md) to trace a feature,
[development guide](docs/development.md) to run checks and
[docs index](docs/README.md) to find its design. On a cold start, inspect
the actual Git and environment state before trusting a historical checkpoint.

Repeat this loop:

1. Take the slice named in the handoff. If it is done, take the next one.
   Every open roadmap box ends with its slice ID, such as `(A2d)`.
2. Follow the [slice recipe](docs/completion-plan.md#slice-recipe) and avoid
   the [traps already hit here](docs/completion-plan.md#traps-already-hit-in-this-repository).
3. Prove the slice's "Done when" line, then update the handoff.
4. If only the [owner](docs/completion-plan.md#external-gates-and-start-conditions)
   can unblock it, write that down and take the next independent slice.

Close a small vertical slice through its actual entry point, contract, store, runtime,
tests and UI as appropriate. Record evidence, then move to the next ready
task when continuous execution is authorized. Follow the dependency and
handoff rules in [AGENTS.md](AGENTS.md) when a slice is blocked.

Read [the vision](docs/vision.md) for product decisions,
[porting rules](docs/porting.md) for reuse, and
[the Pennant design system](docs/design/system.md) for UI.

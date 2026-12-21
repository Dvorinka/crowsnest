# Contributing

Crowsnest develops the domain and uptime Core alongside the platform
foundations. Check the [roadmap](ROADMAP.md) for current delivery order.

## Before you start

- Read [AGENTS.md](AGENTS.md), find the affected path in the
  [project map](docs/project-map.md), and use the
  [development guide](docs/development.md) for setup and evidence.
- For anything bigger than a bug fix, open an issue first so we agree on scope.
- Porting from domainstack, Uptime Kuma or beszel? Check
  [docs/porting.md](docs/porting.md) and add the source header to every
  ported file.

## Pull requests

- One change per PR; the title becomes the squash commit subject.
- Contract first: API changes start in `api/openapi.yaml`.
- Run the applicable [verification gates](docs/development.md#required-evidence) for the change.
- New dependencies must be MIT, Apache-2.0 or BSD licensed.

## Reporting security issues

See [SECURITY.md](SECURITY.md). Do not open public issues for vulnerabilities.

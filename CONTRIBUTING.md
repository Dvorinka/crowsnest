# Contributing

Thanks for helping. crowsnest is in planning; the first code lands with v0.1
(see [ROADMAP.md](ROADMAP.md)).

## Before you start

- Read [AGENTS.md](AGENTS.md) - the rules apply to people too.
- For anything bigger than a bug fix, open an issue first so we agree on scope.
- Porting from domainstack, Uptime Kuma or beszel? Check
  [docs/porting.md](docs/porting.md) and add the source header to every
  ported file.

## Pull requests

- One change per PR; the title becomes the squash commit subject.
- Contract first: API changes start in `api/openapi.yaml`.
- Tests for new or changed behaviour; `just check` and `just web-check` green.
- New dependencies must be MIT, Apache-2.0 or BSD licensed.

## Reporting security issues

See [SECURITY.md](SECURITY.md). Do not open public issues for vulnerabilities.

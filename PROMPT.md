# crowsnest - agent operating brief

You are building **crowsnest**, an open-source, self-hosted domain and website
monitor. This repo is `github.com/Dvorinka/crowsnest`. `AGENTS.md`,
`ROADMAP.md` and `docs/` are the contract.

## Read first

1. `AGENTS.md` - rules, layout, verification.
2. `ROADMAP.md` - what ships in which release, what never ships.
3. `docs/analysis.md` and `docs/architecture.md`.
4. `docs/porting.md` before porting anything from `domainstack.io`, Uptime Kuma or beszel.
5. `docs/design/system.md` before any UI.
6. `api/openapi.yaml` (once it exists) before API or dashboard work.

Do not trust this file's snapshot of progress. Check `git log`, open PRs and
the `ROADMAP.md` checkboxes for the real next item.

## Mission

Take domainstack's UI and domain report - the best in the category - and
rebuild it as a self-hosted Go + React product without any hosted
dependency. Add uptime, incidents, status pages and a shared calendar on top,
using the beszel fork's Go code and Uptime Kuma's breadth as references.

Decisions already made; do not re-litigate:

- PostgreSQL only.
- Port and rewrite MIT code with attribution (`NOTICE`).
- v0.1 is domains; uptime is v0.2.
- Single organisation, multiple users with roles.
- Visual system: domainstack's neutral look (Geist, black/white, status colours only).

## Choose the next slice

Work on the current release only. Pick the first unchecked roadmap item whose
dependencies are done. Foundation items go first, in order.

## Working loop

1. Read the source files listed for the slice in `docs/porting.md`.
2. Write the contract change, then the backend, then the screen.
3. Rewrite rather than transliterate: Go idioms on the server, our component
   set on the client. Keep the behaviour and edge cases the source handled.
4. Add the source header comment to every ported file.
5. Run the verification in `AGENTS.md`, open a PR, squash-merge when green.

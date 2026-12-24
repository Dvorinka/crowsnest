# Accessibility evidence

This document records measured automated accessibility checks against live
compiled `crowsnest` builds. It does not establish WCAG 2.2 AA conformance;
physical screen-reader verification remains an open manual closeout item.

## Live browser verification (measured 2026-12-24, v1.3.x, 36 migrations)

Tool: headless Chromium via `agent-browser` against the live deployed
`v1.3.0-local.20261224` build on CT 913 (`watcher.tdvorak.dev`, 36 migrations
through `20261224090000_error_rules.sql`, real Proxmox VE 31-guest mirror,
and live `@sentry/node` + `@sentry/browser` issue ingestion).

| Check | Result |
|---|---|
| Routes exercised | Overview (`/`), Hosts (`/hosts`, 31 Proxmox LXC guests + source filter), Host detail (`/hosts/:id`), Services (`/services`), Issues (`/issues`, live ingest + drawer + resolve/reopen), Integrations (`/integrations`), Settings/Modules (`/settings`) |
| Viewports & themes | `1440x900` and `390x844`, dark and light modes; zero horizontal overflow |
| Keyboard focus | First `Tab` focuses the skip link with a visible 2 px solid outline |
| Reduced motion | `0` active animations when `prefers-reduced-motion: reduce` is set |
| Console / page errors | `0` console errors, `0` uncaught page errors |

## Automated verification (measured 2026-12-22, 28 migrations)

Tool: Playwright Python with cached Chromium (`chromium_headless_shell-1254`)
against the embedded production build (`just web-build`).

Matrix checked per authenticated route:
- Viewports: desktop (`1440x900`) and phone (`390x844`)
- Themes: dark and light
- Assertions: single `<h1>`, `<main>` landmark, `<nav>` landmark, skip link
  present, keyboard `Tab` advances focus off `document.body`, zero horizontal
  overflow (`scrollWidth <= clientWidth`), zero visible unlabeled inputs, zero
  visible unnamed buttons/links, zero console errors, zero uncaught page errors,
  and zero HTTP `>= 400` responses under `/api/`.

| Route | Viewports & Themes | h1 | main | nav | skip | Tab | Overflow | Labels/Names | Notes |
|---|---|---|---|---|---|---|---|---|---|
| `/setup` | `1440x900` dark | 1 | yes | n/a | n/a | n/a | none | clean | Owner setup form validated end to end |
| `/` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Home shell |
| `/domains` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Fixed `Seg` view-toggle button `aria-label` |
| `/monitors` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Uptime checks list |
| `/incidents` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Incidents list |
| `/calendar` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Expiry and maintenance calendar |
| `/status-pages` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Public status pages config |
| `/alerts` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Rules, channels, and Browser push notifications visible |
| `/events` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Custom events explorer |
| `/metrics` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Disabled-module screen fixed to render `<h1>` (`Metrics is off`) |
| `/entities` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Entities directory |
| `/integrations` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Sources, ingest keys, webhook mappings |
| `/settings` | desktop & phone, dark & light | 1 | yes | yes | yes | yes | none | clean | Instance and project settings |

Console errors: `0`. Uncaught page errors: `0`. `/api/` HTTP `>= 400` errors: `0`.

## Fixes applied during this audit

- `web/src/components/pennant/kit.tsx` and `web/src/pages/domains.tsx`: moved
  accessible names from child SVG icons onto the `<button>` elements inside
  `Seg` via optional `ariaLabel`.
- `web/src/components/pennant/kit.tsx` and `web/src/components/app-shell.tsx`:
  added `headingLevel` to `EmptyState` so `ModuleOff` renders an `<h1>` when a
  disabled module route is visited directly.

## Not run

- Physical screen-reader / assistive-technology verification (VoiceOver, NVDA,
  or Orca) has not been executed in this environment.

## Manual closeout

1. Build the exact release candidate and use a disposable Postgres instance.
   Seed enabled/disabled modules, distinct projects, populated charts, a
   public status page, and representative empty/error states. Record SHA,
   schema version, OS, browser, assistive-technology version and viewport.
2. With keyboard only, cover setup/login, workspace switcher and mobile
   navigation, modal focus return, command palette, status-page editing,
   and charts including their table alternatives. Check visible/unobscured
   focus, selection state, error messages and reduced-motion behavior.
3. In both themes, check contrast of text/controls and non-color status
   cues, zoom/reflow, and target size. Exercise the live Metrics Explorer
   and the public status page, not only authenticated empty states.
4. Use a real screen-reader/browser pair. Check headings and landmarks,
   form labels/errors, chart table navigation, announcements on project
   changes, modal focus and live notifications. Test relevant populated
   and disabled routes, not just the initial page.
5. Record route, state, WCAG criterion, expected/actual and pass/fail.
   Retest fixes on the compiled candidate and mark only evidenced
   routes. Keep v1.0/v1.1 open until Core evidence is complete; extend the
   same matrix to new live modules for v3.0.

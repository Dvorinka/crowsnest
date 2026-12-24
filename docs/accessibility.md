# Accessibility evidence

This document records measured automated accessibility checks against the live
compiled `crowsnest` binary on a disposable PostgreSQL 16 database with all 28
migrations applied (`20261219010000` through `20261223010000`).
It is historical evidence from before the Hosts migration and does not
establish WCAG 2.2 AA conformance. The Metrics row checks the disabled
screen, not the live Explorer or chart interactions.

## Automated verification (measured 2026-12-22)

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

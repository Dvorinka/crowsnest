# Accessibility evidence

This document records measured automated accessibility checks against live
compiled `crowsnest` builds. It does not establish WCAG 2.2 AA conformance;
physical screen-reader verification remains an open manual closeout item.

## Automated WCAG 2.2 AA audit (measured 2026-12-30, branch `ui/daily-use-overhaul`)

Tool: `scripts/a11y-audit.mjs` driving `agent-browser` 0.32.2 with axe-core
4.14.1 (`web` devDependency) and tags `wcag2a`, `wcag2aa`, `wcag21a`,
`wcag21aa`, `wcag22aa`, against the Vite mock dashboard (all project modules
enabled in the mock for the run) at `http://127.0.0.1:5173`. Output:
`~/.cache/crowsnest-work/a11y-{desktop,phone}-{dark,light}.json`.

Matrix: 15 routes x 2 viewports (`1440x940`, `390x844`) x 2 themes
(dark/light via the app theme setting) x 2 locales (EN/CS) = **120 checks**.
Each check records axe violations (critical/serious and total), horizontal
overflow (`scrollWidth - clientWidth`), `<h1>` presence, `<main>` landmark and
the visited URL.

Result: **0 critical/serious violations, 0 total axe violations, 0 horizontal
overflow, h1 and main present on all 120 route checks**. Evidence per route
(each row is 8 checks: both viewports, both themes, EN and CS):

| Route | Checks | max overflow px | h1/main | axe critical+serious | axe total |
|---|---|---|---|---|---|
| `/` Home | 8 | 0 | 8/8 | 0 | 0 |
| `/sites` | 8 | 0 | 8/8 | 0 | 0 |
| `/domains` | 8 | 0 | 8/8 | 0 | 0 |
| `/hosts` | 8 | 0 | 8/8 | 0 | 0 |
| `/metrics` | 8 | 0 | 8/8 | 0 | 0 |
| `/incidents` | 8 | 0 | 8/8 | 0 | 0 |
| `/alerts` | 8 | 0 | 8/8 | 0 | 0 |
| `/status-pages` | 8 | 0 | 8/8 | 0 | 0 |
| `/status/mock` (public status page) | 8 | 0 | 8/8 | 0 | 0 |
| `/integrations` | 8 | 0 | 8/8 | 0 | 0 |
| `/settings` | 8 | 0 | 8/8 | 0 | 0 |
| `/settings?tab=runtime` (new) | 8 | 0 | 8/8 | 0 | 0 |
| `/flags` (new) | 8 | 0 | 8/8 | 0 | 0 |
| `/logs` | 8 | 0 | 8/8 | 0 | 0 |
| `/traces` | 8 | 0 | 8/8 | 0 | 0 |

Fixes applied from the first pass of this audit:

- `label-content-name-mismatch` (serious) on active sidebar links and site
  certificate links: `NavRow` in `web/src/components/app-shell.tsx` now
  applies `aria-label` only when the sidebar is railed (expanded links take
  their name from visible text plus tail counts); `web/src/components/site-list.tsx`
  site certificate links include the visible expiry text in the accessible
  name (`Domain report for <name>: <days>`).
- `color-contrast` (serious) in light theme: active nav text used
  `--green-hi: #147a38` on the green wash at 4.43:1. The light token is now
  `#0f6b30` (measured 5.43:1 on the wash and 6.63:1 on white; dark theme
  unchanged). `docs/design/system.md` updated.

Two initial runs had transient Vite dynamic-import/route-loading failures
under four parallel browsers; the script now polls for the expected route and
`<h1>` before running axe, and the single affected check (`/flags`, desktop
light CS) was re-run clean. The JSON evidence files above hold the merged 120
successful checks.

Reproduce (with `just web-dev` running in `web/`):

```sh
node scripts/a11y-audit.mjs --base http://127.0.0.1:5173
# or split across configs:
node scripts/a11y-audit.mjs --only desktop-dark-en,desktop-dark-cs --out ~/.cache/crowsnest-work/a11y-desktop-dark.json
```

This automated pass does not replace the manual screen-reader/keyboard matrix
below; that remains an owner gate and is not claimed as verified. Automated
axe checks cover detectable contrast, labeling, landmark, heading order and
ARIA issues on the mock build, not live production data or assistive
technology behaviour.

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

## Automated keyboard/focus audit (measured 2026-12-30, branch `ui/daily-use-overhaul`)

Tool: `scripts/keyboard-audit.mjs` (agent-browser 0.32.2, real Tab/Escape key
presses against the Vite mock dashboard at `http://127.0.0.1:5173`). Matrix
subset: 6 routes (`/`, `/flags`, `/settings`, `/integrations`,
`/status-pages`, `/status/mock`) x 4 configs (desktop dark EN, desktop light
CS, phone dark EN, phone light CS) = **28 checks**, plus the Flags
Import-from-PostHog dialog opening, Escape close and focus return on each
config. Evidence: `~/.cache/crowsnest-work/keyboard-audit.json`.

What each check verifies:

- repeated real `Tab` presses advance focus to distinct visible controls
  (no focus trap: no control repeats more than twice in a row), with early exit
  after 24 presses once every visible category has been reached (up to 110
  presses otherwise);
- focus reaches each visible category present on the route: navigation links,
  the top-bar search button, form controls and buttons;
- every focused interactive control shows a visible focus indicator (computed
  outline width >= 1 px or box shadow);
- on the Flags screen the Import dialog opens, focus is inside the dialog,
  `Escape` closes it and focus returns to the trigger button.

Result: **28/28 checks passed, 0 failures** (home, flags, settings,
integrations, status-pages, public status page; both viewports, both themes,
EN and CS). No application fix was needed for keyboard focus; the keyboard
audit did add `data-testid` hooks to the new Flags import trigger/dialog and
counted visible controls only (1x1 hidden checkbox inputs and off-canvas phone
sidebar controls are not counted as required reach targets).

## Czech visible-English sweep (measured 2026-12-30, branch `ui/daily-use-overhaul`)

Tool: `scripts/cz-english-sweep.mjs` loads all 25 main routes in Czech
(desktop 1440x940, dark theme) and walks visible DOM text nodes, flagging a
curated list of common English UI words (Loading, Save, Cancel, Delete,
Search, No results, Create, Edit, Add, Close, Enabled, Disabled, Settings,
Overview, Home, Filter, Refresh, Retry, Unknown, Error, Warning, Back, Next,
Previous, Apply, Reset, Copy, Download, Upload, Export, Import, Paused,
Running, Stopped, Active, Inactive, Never, Always, Today, Yesterday,
Description, Name, Type, Value, Actions, Details, Live, Privacy, SQL console,
Containers) with a small allowlist for product/technical names (PostHog,
Prometheus, ClickHouse, Grafana, Sentry, Slack, Discord, Telegram, etc.).
Routes: `/`, `/inbox`, `/issues`, `/incidents`, `/sites`, `/services`,
`/monitors`, `/domains`, `/entities`, `/hosts`, `/calendar`, `/logs`,
`/traces`, `/metrics`, `/events`, `/flags`, `/dashboards`, `/sessions`,
`/analytics`, `/status-pages`, `/alerts`, `/integrations`, `/settings`,
`/settings?tab=runtime`, `/status/mock`.

Final result: **25 routes checked, 0 routes with English hits** (evidence:
`~/.cache/crowsnest-work/cz-english-sweep.json`). Fixes from the sweep and
review:

- `main.tsx` and `app-shell.tsx` Suspense fallbacks used hardcoded English
  "Loading crowsnest", "Loading ..." headings; now localized (Czech boot labels
  and translated Suspense heading).
- `app-shell.tsx`: Live/Paused toggle text and titles, keyboard-shortcut
  aria/title, loading/no-projects/manage-projects switcher strings and the
  disabled-module screen are translated via `common.*` keys.
- `settings.tsx`: hardcoded SQL console / Privacy / Audit tab labels now use
  `settings.*` keys; Czech `settings.import` changed to `Importovat`.
- `hosts.tsx`: hardcoded loading heatmap/containers, error and empty-host
  strings now use `common.*` / `daily.addHostHint` keys.
- `flags.tsx`: Czech import trigger changed to `Importovat z PostHogu`.
- `domains` Czech Cloudflare subtitle changed to `Importujte zóny ...`.
- `web/tests/i18n-coverage.test.mjs` now also scans `hosts.tsx`,
  `settings.tsx`, `flags.tsx`, `domains.tsx` and `cloudflare-panel.tsx` for
  literal `t()` keys and catalogue parity (test suite remains 145/145).

Manual screen-reader verification is still an owner gate and is not claimed.

# Design system: Pennant

crowsnest is near-black with one saturated colour: the green of the pennant in
the logo. Status is told by that pennant, by its colour and by its angle, and
it replaces status dots everywhere. It replaces the domainstack neutral look
used up to v1.0.

- **Source of truth:** `web/`. Since 2026-12-20 the real app runs this
  system: tokens in `web/src/index.css`, components in
  `web/src/components/pennant/`, page CSS in `web/src/styles/pennant.css`.
  `preview/` was the sketch it grew from; don't add new screens there.
- **Status:** signed off by the owner 2026-12-20 and applied to every screen
  in `web/`, dark and light.
- **Superseded:** the "Night watch navy / chart magenta" proposal from the
  same week was rejected and its canvas sources removed. Don't revive it.

## Idea

The lookout at the top of the mast sees the whole ship. When everything is
fine the pennant flies; when something is wrong it dips or hangs. That one
object carries the brand and the state, so the rest of the screen can stay
quiet and dark.

- One green thing per screen region. If two unrelated things are green and
  saturated next to each other, one of them should be text-coloured.
- Spend boldness in one place per screen: the time-aligned layer chart on
  the overview and incident pages, the giant headline on the status page.
- Sentence case, plain words, real numbers. No decoration that isn't data.

## The pennant

| State | Angle | Colour | Reads as | Meaning |
|---|---|---|---|---|
| Flying | 0 deg | `--green` | Up | Passing, valid, far from expiry |
| Dipped | 34 deg | `--amber` | Degraded | Slow, retrying, inside a warning threshold |
| Hanging | 80 deg | `--red` | Down | Failing, expired, breaching |
| Lowered | 80 deg | `--text-3` | Paused | Not checked, maintenance, no data |

- Colour and angle both carry the state, so it reads in any colour vision,
  in grayscale and at 12 px. A status word goes next to it wherever there is
  room (pills, tables, the incident header).
- Geometry: mast `rect x=1.4 y=0.8 w=1.7 h=14.4 rx=0.85` in `--text-3`; flag
  `M3.1 1.2 Q8.6 0.2 14.4 3.9 Q8.6 7.4 3.1 7.9 Z`, rotated about `(3.1, 1.6)`
  by the angle above. Component: `Pennant` in `preview/src/ui/kit.tsx`.
- It replaces dots in the sidebar tails, tables, lane labels, evidence lists,
  pills and the browser tab. The favicon flies the worst open state, and the
  tab title gets a count: `(2) api is down`.
- **The mast at now.** Time charts end in a vertical line at the current
  time with the pennant flying the current state on top. It is the one
  waving animation in the product; `prefers-reduced-motion` stops it.

## Brand

| Asset | File | Use |
|---|---|---|
| Logo | `assets/logo.svg`, `assets/logo-dark.svg` | README, site header, emails, sidebar |
| Mark | `assets/icon.svg`, `assets/icon-white.svg`, `assets/icon-mono.svg` | Small placements, status page footer |
| App icon | `assets/app-icon.svg` | PWA, Docker Hub, social avatar |
| Favicon | `assets/favicon.svg`, `assets/favicon-32.png` | Browser tab; the pennant shows live status |

- **Name:** `crowsnest`, one word, always lowercase, including at the start
  of a sentence.
- **Mark:** mast, lookout basket and pennant on a 48-unit grid (mast
  `rect x=21 y=3 w=6 h=41 rx=3`, basket `M10 20 H38 L34.5 32 H13.5 Z`,
  pennant `M24 5 Q34 3 42 8 Q34 13 24 16 Z`). The pennant is `#22C55E`, the
  same green as the UI. That green is the brand.
- **Clear space:** the basket height on every side. Minimum size: mark 16 px,
  logo 20 px tall.
- **Don't:** recolour the mast or basket in a hue, put the pennant in any
  colour but green or a status colour, or add effects to the logo. On the
  brand sheet the hero mark may sit on a soft green glow; nowhere else.

## Colour

Dark is the default. The light variant uses the same token roles and must
pass the same contrast and reflow checks on dashboard, public status, and
auth screens.

### Grounds, lines, text

| Token | Value | Use |
|---|---|---|
| `--void` | `#050706` | Frame around the app, sidebar ground |
| `--bg` | `#0A0D0B` | Main panel (inset 8 px from the void, radius 14) |
| `--raise` | `#101411` | Cards, tables, popovers |
| `--raise-2` | `#151A16` | Inputs, selected nav item, nested surfaces |
| `--raise-3` | `#1B211C` | Meter tracks, the highest surface |
| `--line` | `#1A201C` | Row and panel lines |
| `--line-2` | `#252D27` | Input and button borders |
| `--line-3` | `#323B34` | Strong borders, marker lines |
| `--text` | `#EEF3EF` | Primary text |
| `--text-2` | `#B4BEB6` | Secondary text, table cells |
| `--text-3` | `#8A958D` | Labels, meta, axis text, the pennant mast |

A film grain (SVG `feTurbulence`, opacity 0.05) sits over everything so the
near-black reads as a material, not a void.

### Green and status

| Token | Value | Use |
|---|---|---|
| `--green` | `#22C55E` | Brand, flying pennant, primary button, focus ring, normal-range lines |
| `--green-hi` | `#4ADE80` | Hover, active nav icon, green text on dark washes |
| `--green-ink` | `#03140A` | Text on green |
| `--green-wash` / `--green-band` | green at 10% / 7% | Badge grounds, the normal band on charts |
| `--amber` | `#F7B32B` | Degraded |
| `--red` | `#FF5A52` | Down, error rows, the incident band |
| `--amber-wash` / `--red-wash` | 10% | Pill and row grounds |

Green means healthy and means us. It is never a data series colour and never
decoration. One primary (green) button per view.

### Data

| Slot | Value |
|---|---|
| `--d1` | `#4A86EC` (default single series) |
| `--d2` | `#D35FA0` |
| `--d3` | `#8F6BE8` |
| `--d4` | `#1E9FB5` |

- Passes the dataviz validator in dark mode against `--raise` `#101411`
  (lightness band, chroma floor, adjacent-pair CVD separation, normal-vision
  floor, contrast), run 2026-12-19.
- No green, amber or red among them: status colours are never data colours.
- Assign in fixed order and never cycle; a fifth series folds into "Other"
  or small multiples. Colour follows the entity, never its rank.
- Sequential: `--d1` light to dark. Search matches in logs use the green
  wash with `--text`.

### Checked contrast

WCAG 2.x, computed 2026-12-19. Text must stay at 4.5:1 or above on every
ground it sits on.

| Foreground | void / bg / raise / raise-2 / raise-3 |
|---|---|
| `--text` | 18.0 / 17.4 / 16.5 / 15.7 / 14.6 |
| `--text-2` | 10.6 / 10.2 / 9.7 / 9.2 / 8.6 |
| `--text-3` | 6.5 / 6.3 / 6.0 / 5.7 / 5.3 |
| `--green` | 8.9 / 8.6 / 8.2 / 7.7 / 7.2 |
| `--green-hi` | 11.6 / 11.2 / 10.7 / 10.1 / 9.4 |
| `--amber` | 11.0 / 10.6 / 10.1 / 9.6 / 8.9 |
| `--red` | 6.6 / 6.4 / 6.0 / 5.7 / 5.3 |

`--green-ink` on `--green` is 8.3, on `--green-hi` 10.9. Data colours on
`--raise`: 5.2 / 5.2 / 4.8 / 5.9.

## Type

| Family | Role |
|---|---|
| **Geist** (variable) | Everything that is words |
| **Geist Mono** (variable) | Data only: queries, IDs, hosts, log lines, code, trace IDs |

- Self-hosted from `@fontsource-variable/geist` and `geist-mono`, the same
  packages `web/` already uses. No font CDN.
- `font-variant-numeric: tabular-nums` on the body.
- Headlines are big, tight and sentence case: status page h1 52 px, overview
  hero 38 px, page titles 24 px, all at weight 600 with -0.03 to -0.045 em
  tracking. Body 14 px, tables 13 px, labels 12 px.
- No all-caps labels, no tracked-out eyebrows, no middle-dot meta strings.

## Layout

- **Shell:** a 252 px sidebar on `--void`, and the main area as an inset
  panel on `--bg` (8 px margin, radius 14, 1 px `--line`). The sticky top bar
  blurs the content under it and holds the breadcrumb, the time range and
  the Live pulse. The range control only appears on pages it changes; other
  pages state their fixed window ("Last hour", "14:02 to now") instead.
- **Worst state:** the favicon flag and the tab title (`(1) ...`) follow the
  worst open state. There is no coloured line or edge on the panel itself.
- **Rail:** `[` collapses the sidebar to a 64 px icon rail; the choice is
  kept.
- **Sidebar:** logo, project switcher, search (`Ctrl K`), then groups named
  by intent, in sentence case: Home; Respond (Inbox, Issues, Incidents);
  Monitor (Services, Uptime, Domains, Hosts, Calendar); Explore (Logs,
  Traces, Metrics, Dashboards); Product (Sessions, Analytics); Share (Status
  pages). Pinned below: Alerts and on-call, Integrations, Settings, and the
  account menu. Items of switched-off modules are hidden. A nav item with a
  real problem shows a pennant tail and a count; sample data never does.
  The list lives in `NAV` in `web/src/lib/modules.ts`; add screens there.
- **Content:** 24-28 px page padding, 14-18 px between panels. Two-column
  pages use `minmax(0,1fr) 380px`.
- **Radius follows size:** 6 px for buttons, inputs and tags; 10 px for
  cards; 14 px for the main panel and hero cards.
- **Tables:** plain rows with 1 px lines, headers in sentence case in
  `--text-3` (never uppercase with letter spacing), numbers right-aligned and
  never wrapped. A selected or failing row gets a red wash across the whole
  row.
- **No side stripes:** selection, focus and state are shown with a fill or a
  full 1 px ring, never a coloured bar on the left or right edge of a row,
  card or message. This applies to every new component.
- **Mobile:** below 860 px the sidebar becomes a drawer behind a menu
  button and the inspector becomes a bottom sheet; two-column grids stack
  below 1100 px. Below 560 px tables drop secondary columns (`hide-sm`),
  truncate names with an ellipsis and never scroll sideways.

## Components

Built on shadcn/ui (Base UI) in `web/`. The preview implements each one in
plain CSS for reference.

| Component | Notes |
|---|---|
| Button | Default: `--raise-2` with `--line-2`. Primary: green with `--green-ink` text and a soft green glow, one per view. Ghost: no border |
| Status pill | Pennant plus word on the status wash |
| Uptime strip | One bar per interval, 2 px gaps, green, amber or red; hover names the interval |
| Sparkline | 1.6-2 px line, optional gradient fill, last point marked |
| Meter | 6 px track on `--raise-3`, fill turns amber then red at the thresholds |
| Layer chart | One lane per layer on one clock. Green inside the normal band, the layer's status colour after it leaves it, an onset ring where it left. Deploy markers dashed with knocked-out labels. Incident band in red wash. The mast at now. Ranks (1st, 2nd) on the incident page |
| Waterfall | Span bars in the service's data colour. The row starts with its span identity mark and reads operation plus target; self time is visible inside the bar, repeated sibling groups collapse, and labels sit inside, after, or before the bar when it ends near the edge |
| Stack trace | Mono on `--bg`, failing line in red wash, library frames dimmed |
| Inspector | Side panel (bottom sheet on phones) that opens any entity from anywhere: status, facts, a chart, related entities and the next action. The page underneath stays put |
| Command palette | `Ctrl K` or `/`. Searches every entity, screen and action in one list, grouped, keyboard first |
| Fleet field | Every monitored thing as one small pennant tile, grouped by kind, worst first. Hover reads it, click opens the inspector. A "Needs you" filter cuts the field to the problems |
| Heatmap | One row per host, one cell per interval, a single-hue ramp; no-data is hatched, not black. Rows open the inspector |
| Series chart | Many lines on one axis. Up to four get a data colour, the rest stay grey for shape. Hover brings a line forward, click pins it |
| Virtual list | Logs and other long lists render only the rows in view and keep their scroll position while live rows arrive |
| Toast | Bottom-right confirmation named after the action ("Incident resolved"), with Undo when the action can be reversed |
| Empty state | The area's icon with a lowered pennant, one headline, one sentence, the snippet that makes data appear, one primary action |
| Error state | What failed and what to check, in the interface's voice; no apology |
| Sample note | `SampleNote` at the top of a screen whose module has no API yet; `SampleTag` on any card or entity that is sample data |
| Service map | Real project graph as SVG nodes with product, language or type marks plus pennant health. Edge width follows traffic, degraded and failing edges carry the status colour, and the slow path keeps the red flowing dash when reduced motion is not requested. Hover or selection dims what is not on the upstream/downstream path; click opens the inspector. State is in the URL, the visible graph exports as JSON or PNG, and a table fallback keeps it keyboard usable |
| Span identity | Licence-reviewed product, language or type mark beside operation, target and one bounded detail line from OTel attributes. Unknown systems fall back to text and generic icons; raw attributes stay one click away |
| Routing map | Events, rules and channels in three columns joined by curves, from real rules. Hover follows one path; a list replaces it on phones |
| Session track | The five minutes before a report as a line of dots; errors red, slow requests amber, the report at the end in green |
| Rota | Shifts per layer as filled bars on a week axis, with the green mast at now |
| Switch | 36 x 20, green when on; used for modules and anything else that is plainly on or off |

Every data view ships four states: skeleton, empty, error, filled.

## Handling a lot of data

Answer first, detail on demand. Every page opens with one sentence that
says what is wrong and why, then the evidence, then the full list.

- **Shape over rows:** 145 entities read as a field of tiles, 18 hosts as a
  heatmap, 48 containers as a grey series bundle with the movers in colour.
  The full table is still there, below, sortable.
- **Short lists, then more:** lists show the first 8-10 rows sorted worst
  first, then "Show 34 more, all fine". The button says what is hidden.
- **Facets with counts:** filters show how many rows each value would
  leave, computed without their own facet. Active filters show as chips with
  one "Clear all".
- **Brush to narrow:** histograms (log volume, trace duration) take a drag
  to set a window; double-click clears it.

## Charts

Follow the dataviz method: pick the form first, colour by job, validate,
then marks.

- Hand-rolled SVG; no chart library in the preview.
- One y-axis per chart. Layers with different units share a clock, not a
  scale: each lane is shown as distance from its own normal range, log
  compressed, and the tooltip shows raw values.
- Crosshair tooltip on line and area charts; per-mark tooltips elsewhere.
- Series are named at their line ends where there is room; legends for two
  or more series otherwise.
- Axis ticks never collide with the "now" label; labels that cross a line
  get a knock-out stroke in the surface colour. Marker labels are placed
  newest first, right of their line if they fit, left otherwise, and dropped
  rather than overlapped.
- **One clock per page:** charts on a page share the hover time, so
  hovering the layer chart also lights the timeline event at that minute.
- **Drag to zoom** on time charts; double-click, or the window chip with
  the zoom-reset icon, returns.
  A zoom never outlives a range change.
- **Colour the answer:** in a many-series chart only the series that moved
  (a quarter or more, and big enough to see) or the top four by value get a
  colour. Colour follows the series, not its rank, so filtering never
  repaints a line.
- Ticks come from a fixed set of nice steps (1 min to 7 days) chosen by
  pixels per tick, so 1 h, 24 h, 7 d and 30 d all read cleanly.

## Keyboard

`Ctrl K` or `/` palette, `?` shortcut sheet, `[` rail, `g` then a letter to
jump (`o` overview, `i` incident, `d` domains, `s` status, `h` hosts, `m`
metrics, `e` errors, `t` traces, `l` logs, `a` analytics, `b` brand), `j`
and `k` to move through lists, `Esc` closes the top layer. Scrollable code
and calendar regions are focusable and named. The mobile navigation drawer
moves focus into the drawer, traps Tab while open, closes on Escape, and
restores focus to its trigger (or to `main` after a breakpoint change).

## Motion

- The pennant at the mast waves (3.2 s ease-in-out). Live and events
  indicators pulse, and loading skeletons may pulse while data is pending.
  Other motion is interaction-driven.
- 150-200 ms ease-out for menus, popovers and row expansion.
- `prefers-reduced-motion`: all decorative loops and nonessential animations
  stop, including the Live/events indicators, loading skeletons, and
  dialog/toast transitions.

## Voice

- Plain words, sentence case. "Logs", "Hosts", "Incidents". Codenames stay
  in docs.
- Say what happened, with the cause when known: "Checkout has been slow
  since api 2.14.0 shipped at 13:58." Not "Anomaly detected in service
  performance metrics."
- Name actions after their result and reuse the word: "Resolve incident",
  then "Incident resolved".
- Errors point at the fix: "db-1 stopped reporting at 14:01. Check the agent
  on that host."
- No exclamation marks, no emojis, no arrows appended to button text.

## Sample data

Screens for modules without an API render sample data from `web/src/sample/`
so the product can be judged and built against. They must say so:

- `SampleNote module="..."` is the first child of `.page`; it names the
  roadmap phase from `MODULES` in `web/src/lib/modules.ts`.
- Sample entities carry `sample: true`. They show `SampleTag` in the
  inspector, never count towards nav tails, favicon or "Needs you".
- A control whose backend does not exist is disabled with a `title` that
  names the phase ("Board editing arrives with roadmap v1.5"). No fake
  success toasts for anything that would call a missing endpoint.
- When a module connects: replace the sample import with the API hook, drop
  the `SampleNote`, flip `live: true` in `MODULES`.

Use the [project map](../project-map.md#product-areas) to locate the screen
and its current API or sample data. In the live app, module visibility comes
from the project-module API. Verify the disabled state and the direct route
alongside the rail.

## Verify a screen

1. Match the relevant screen in `preview/` using the shared Pennant components
   and tokens. Use the generated API hooks when the backend is available.
2. Run `cd web && pnpm design`. The same check runs in `just web-check` and CI.
   An exception needs a line-level `design-ok(rule): reason` comment explaining
   the constraint that requires it.
3. Exercise the page at 1440 and 390 px in light and dark. Check keyboard focus,
   the primary action, and applicable loading, empty, error, and sample states.
   Wide tables and calendars can scroll within their surface. Automated axe
   checks are necessary but not sufficient: also check dialogs, error
   announcements, touch targets, zoom/reflow, and reduced motion. Record
   screen-reader/AT verification gaps explicitly rather than claiming AA from
   a lint pass alone.

## Where things live in web/

| What | File |
|---|---|
| Tokens, light and dark | `web/src/index.css` |
| Page and component CSS | `web/src/styles/pennant.css` |
| Pennant, pills, strip, spark, card, segmented control | `web/src/components/pennant/kit.tsx` |
| Charts | `AreaChart`, `SeriesChart`, `LayerChart`, `Heatmap` in `web/src/components/pennant/` |
| Inspector, palette, toasts, app state | [Pennant components](../../web/src/components/pennant/) |
| Entity type for anything watched | `web/src/components/pennant/entity.ts`; API mappers in `web/src/lib/entities.ts` |
| Modules, nav, module switches | `web/src/lib/modules.ts` |
| Older shadcn-based primitives (PageHeader, Section, badges) restyled to Pennant | `web/src/components/status.tsx` |

New screens: wrap content in `<div className="page">`, open with `.ph`
(h1 plus one sentence that answers first), use `Card` from the kit, and
link to the one screen that owns a thing instead of rebuilding it.

## Tokens (implemented)

`web/src/index.css` maps these onto the shadcn variable names
(`--background` = `--bg`, `--card` = `--raise`, `--primary` = `--green`,
`--primary-foreground` = `--green-ink`, `--border` = `--line`, `--input` =
`--line-2`, `--ring` = `--green`, `--muted-foreground` = `--text-3`,
`--destructive` = `--red`) and adds `--void`, `--raise-2`, `--raise-3`,
`--line-3`, `--text-2`, `--green-hi`, the washes, `--amber` and `--d1..4`.
The `Pennant` component replaces status dots (`StatusDot` now renders it),
the inset-panel shell replaced the old app shell, and the favicon follows the
worst open state. Fonts and icons did not change.

Browser status uses the monitor-list order: down, degraded, up, then paused.
Empty, loading and error states use the lowered pennant. Sample entities and
disabled modules do not contribute. The document title keeps the page label,
prefixes `(N)` for unique open needs, and names `Loading` or `Status
unavailable` when data is not ready. The favicon reuses the Pennant geometry
and status colours; a data URL cannot inherit page CSS variables, so its
literal colours remain a documented exception.

## Public status, badges, and email

- The public status page uses the shared `Mark`, `Pennant`, `StatusPill`, and
  `UptimeStrip` components. Down and degraded states take precedence over
  maintenance; maintenance, paused-only, unknown, and empty states use the
  lowered pennant with explicit headlines. Public URLs and JSON fields stay
  unchanged.
- SVG badges keep their routes, labels, values, 20 px height, `role="img"`,
  `aria-label`, and `<title>`. Their flat two-segment geometry remains stable
  for consumers; the dark Pennant palette and Geist-first font stack are
  literal because a standalone SVG cannot inherit page CSS variables.
  Maintenance uses the lowered/text-3 state.
- Email uses `internal/notify/email_template.html` as an embedded HTML
  alternative with inline, email-client-safe Pennant colours and no external
  assets. SMTP sends `multipart/alternative`: the original subject and
  plain-text body remain the fallback, while the HTML part escapes user text
  and preserves line breaks. Notification payloads and provider behavior are
  unchanged.

## Reference UI captures

These PNGs are historical captures of `web/` at 1440×900 (desktop) and
390×844 (mobile), not of the older `preview/` sketch. They show the visual
language, not current runtime status. The Metrics screen now reads the
metrics API when enabled; these captures show its earlier sample state.
The public status captures show the `crowsnest mock` label.

### Metrics — sample data

![Pennant Metrics dashboard, desktop dark, sample data](../images/pennant-metrics-desktop-dark.png)

![Pennant Metrics dashboard, desktop light, sample data](../images/pennant-metrics-desktop-light.png)

![Pennant Metrics dashboard, mobile dark, sample data](../images/pennant-metrics-mobile-dark.png)

![Pennant Metrics dashboard, mobile light, sample data](../images/pennant-metrics-mobile-light.png)

### Public status — mock data

![Pennant public status page, desktop dark, mock data](../images/pennant-status-desktop-dark.png)

![Pennant public status page, desktop light, mock data](../images/pennant-status-desktop-light.png)

![Pennant public status page, mobile dark, mock data](../images/pennant-status-mobile-dark.png)

![Pennant public status page, mobile light, mock data](../images/pennant-status-mobile-light.png)

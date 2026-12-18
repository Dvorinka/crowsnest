# Design system

crowsnest uses domainstack's visual language: neutral, black and white, Geist,
tabular numbers, shadcn components. Colour carries status and nothing else.

## Brand

| Asset | File | Use |
|---|---|---|
| Logo | `assets/logo.svg`, `assets/logo-dark.svg` | README, site header, emails |
| Mark | `assets/icon.svg`, `assets/icon-white.svg`, `assets/icon-mono.svg` | In-app header, small placements |
| App icon | `assets/app-icon.svg` | PWA, Docker Hub, social avatar |
| Favicon | `assets/favicon.svg` (follows colour scheme), `assets/favicon-32.png` | Browser tab |

- **Name:** `crowsnest`, one word, always lowercase, including at the start of a sentence.
- **Mark:** a mast, a lookout basket and a waving pennant joined to the top of
  the mast. Drawn on a 48-unit grid: mast 6 wide, basket 28 wide at the top.
  The pennant is the only colour and stands for live status.
- **Wordmark:** Geist SemiBold, tracking -0.045 em, outlined in the SVG so it
  needs no font.
- **Clear space:** the basket height on every side. Minimum size: mark 16 px,
  logo 20 px tall.
- **Don't:** recolour the mast, add effects or gradients, put the pennant on
  any colour other than status green, or set the name in another typeface.

## Colour

shadcn neutral tokens, taken from domainstack (`oklch`).

| Token | Light | Dark |
|---|---|---|
| `--background` | `oklch(1 0 0)` | `oklch(0.145 0 0)` |
| `--foreground` | `oklch(0.145 0 0)` | `oklch(0.985 0 0)` |
| `--card` | `oklch(1 0 0)` | `oklch(0.205 0 0)` |
| `--primary` | `oklch(0.205 0 0)` | `oklch(0.87 0 0)` |
| `--muted` | `oklch(0.97 0 0)` | `oklch(0.269 0 0)` |
| `--muted-foreground` | `oklch(0.556 0 0)` | `oklch(0.708 0 0)` |
| `--accent` | `oklch(0.97 0 0)` | `oklch(0.371 0 0)` |
| `--border` | `oklch(0.922 0 0)` | `oklch(1 0 0 / 10%)` |
| `--ring` | `oklch(0.708 0 0)` | `oklch(0.556 0 0)` |
| `--destructive` | `oklch(0.58 0.22 27)` | `oklch(0.704 0.191 22.216)` |
| `--radius` | `0.625rem` | |

Status colours, used for dots, strips, badges and the pennant only:

| Status | Colour | Meaning |
|---|---|---|
| up / healthy | `#22c55e` (green-500) | Passing, valid, far from expiry |
| degraded / soon | `#f59e0b` (amber-500) | Slow, retrying, inside a warning threshold |
| down / expired | `#ef4444` (red-500) | Failing, expired, inside the last threshold |
| paused / unknown | `--muted-foreground` | Not checked, maintenance, archived |

Never rely on colour alone: every status also has an icon or a label.

## Type

- **Geist Sans** for UI, **Geist Mono** for domains, IPs, record values, IDs
  and timestamps. Self-hosted from the `geist` package; no font CDN.
- `font-variant-numeric: tabular-nums` on the body; mono uses slashed zero.
- Sizes: 12 (meta), 13 (table), 14 (body), 16 (section titles), 20/24 (page
  titles). Weights 400, 500, 600.

## Layout and components

- App shell: top header (72 px) with search/command palette, notifications,
  user menu; content max width 1280 px; section cards with 1 px borders, no shadows.
- Components come from shadcn/ui on Base UI. Order of preference: existing
  house component, shadcn component, new component.
- Every data view ships four states: skeleton, empty, error, filled.
- Uptime strips: 2-6 px bars with 2-3 px gaps, rounded 2 px, one bar per
  interval, hover shows the interval and result.
- Light and dark from day one; follow the system setting, allow override.
- Responsive down to 390 px; tables collapse to cards below 768 px.
- Motion: 150-200 ms ease-out for popovers and hovers; respect
  `prefers-reduced-motion`.

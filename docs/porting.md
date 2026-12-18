# Porting map

Which source file becomes which crowsnest file. Paths on the left are
relative to each source repository. Every ported file starts with a one-line
header naming its source (see `NOTICE`). Rewrite, do not transliterate: keep
the behaviour and the edge cases, use Go idioms on the server and our
component set on the client.

`D` = `jakejarvis/domainstack.io`, `B` = `Dvorinka/beszel`, `K` = `louislam/uptime-kuma`.

## v0.1 - server

| Source | crowsnest | Notes |
|---|---|---|
| `D packages/safe-fetch/src/*` | `internal/safenet/` | IP range checks, resolve-then-dial, redirect and size caps |
| `B internal/hub/domains/whois/lookup.go` | `internal/intel/rdap/`, `internal/intel/whois/` | Split RDAP and WHOIS; keep registry quirks and date formats; table-driven tests from real responses |
| `D packages/core/src/whois/*`, `D packages/core/src/lookup/*` | `internal/intel/rdap/` | Normalised registration shape the UI expects |
| `D packages/core/src/dns/*` | `internal/intel/dns/` | Record groups, TTLs; `miekg/dns` instead of DoH |
| `D packages/core/src/tls/*` | `internal/intel/tls/` | Chain and validity |
| `D packages/core/src/hosting/*` | `internal/intel/hosting/` | IP, ASN, geo from local mmdb instead of IPLocate |
| `D packages/core/src/headers/*` | `internal/intel/headers/` | Security header grading |
| `D packages/core/src/favicon/*` | `internal/intel/favicon/` | Store on local disk instead of Blob |
| `D packages/edge-config`, `B internal/hub/domains/detect/providers.go` | `internal/intel/providers/` + `providers.yaml` | Merge both catalogs into one embedded YAML |
| `D packages/core/src/verification/*` | `internal/track/verify.go` | DNS TXT, HTML file, meta tag |
| `D packages/workflows/src/lib/change-detection.ts`, `D packages/workflows/src/detect-changes/*` | `internal/track/changes.go` | Two-observation confirmation, ignored fields |
| `D packages/workflows/src/expiry/*` | `internal/track/expiry.go` | Thresholds and dedupe of sent notices |
| `D packages/workflows/src/initialize-snapshot`, `warm-domains` | `internal/jobs/` handlers | Become queue jobs, not workflows |
| `B internal/hub/domains/scheduler.go` | `internal/jobs/scheduler.go` | Per-section cadence, jitter |
| `B internal/hub/notifications/dispatcher.go`, `providers/email.go`, `providers/webhook.go` | `internal/notify/` | Outbox with retries; HMAC-signed webhooks; quiet hours |
| `B internal/hub/expirymap/expirymap.go` | `internal/store/calendar.go` | One query feeds calendar and ICS |

## v0.1 - dashboard

| Source | crowsnest | Notes |
|---|---|---|
| `D packages/ui/src/*` | `web/src/components/ui/` | Base shadcn set; check against current shadcn before copying |
| `D apps/web/app/globals.css` | `web/src/styles.css` | Tokens, see `docs/design/system.md` |
| `D apps/web/components/layout/*` | `web/src/components/layout/` | Drop GitHub stars, upgrade and account-billing bits |
| `D apps/web/components/dashboard/*` | `web/src/features/domains/` | Grid, table, filters, chips, bulk actions, health badge, hotkeys. Drop `quota-*`, `upgrade-*`, `subscription-*` |
| `D apps/web/components/dashboard/add-domain/*` | `web/src/features/domains/add/` | Plus bulk paste |
| `D apps/web/components/domain/*` | `web/src/features/report/` | Registration, DNS, hosting (MapLibre), certificates, headers, SEO; raw data dialog; skeletons |
| `D apps/web/components/dashboard/calendar-feed-popover.tsx`, `D apps/web/components/calendar-instructions.tsx` | `web/src/features/calendar/feed.tsx` | ICS token create/revoke |
| `B internal/site/src/components/calendar/calendar-view.tsx`, `routes/calendar.tsx` | `web/src/features/calendar/` | Month, week, agenda; restyled to the domainstack look |
| `D apps/web/components/notifications/*` | `web/src/features/notifications/` | In-app popover and list |
| `D apps/web/components/search/*`, `keyboard-shortcuts.tsx` | `web/src/components/command/` | Command palette |

## v0.2 and later - server

| Source | crowsnest | Notes |
|---|---|---|
| `B internal/hub/monitors/checks/checker.go` | `internal/check/` | One file per type; shared result type |
| `B internal/hub/monitors/scheduler.go` | `internal/jobs/` | Same queue as domains |
| `B internal/hub/heartbeat/heartbeat.go` | `internal/check/push.go` | Push URL tokens |
| `B internal/hub/incidents/*` | `internal/incident/` | Auto open/close, timeline |
| `B internal/hub/maintenance/*` | `internal/maintenance/` | Add RRULE recurrence |
| `B internal/hub/statuspages/*`, `badges/*` | `internal/statuspage/`, `internal/badge/` | |
| `B internal/hub/notifications/providers/*` | `internal/notify/` | Slack, Discord, Telegram, Pushover, Gotify, Web Push |
| `K server/notification-providers/*` | `internal/notify/` | Reference for payloads of further providers |
| `K server/monitor-types/*`, `server/model/monitor.js` | `internal/check/` | Option semantics: retries, resend interval, accepted codes, upside-down |
| `B internal/hub/domains/subdomain_discovery.go` | `internal/intel/subdomains/` | v0.4 |
| `B internal/hub/mcp/*` | `internal/mcp/` | v0.5 |

## Do not port

- `D packages/polar`, `packages/auth` (Better Auth), `packages/redis`, `packages/blob`, `packages/email` (Resend), `apps/web/components/chat` (AI), `analytics`, `consent`, all `upgrade`/`quota`/`subscription` components.
- `B` agent, systems, containers, SMART and other server-metrics code; PocketBase collections and hooks.
- `K` Socket.IO server, Vue frontend, SQLite/MariaDB layer.

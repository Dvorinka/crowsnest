# Analysis

What exists, what each project does well, and the gap crowsnest fills.
Sources were cloned and read in December 2026: `jakejarvis/domainstack.io`,
`Dvorinka/beszel` (fork of `henrygd/beszel`), `louislam/uptime-kuma` (v2/v3
line), and `Dvorinka/herald` for build conventions. Others are from their
public docs.

## domainstack.io

Next.js 16, tRPC, Drizzle + Postgres, Better Auth, Vercel Blob / Edge Config
/ AI Gateway / Workflows. MIT, Jake Jarvis.

**Best in class**

- The UI. Neutral shadcn look, Geist, tabular numbers, dense but calm. Every
  section has a skeleton, an empty state and an error state.
- Domain report sections: registration (with raw RDAP/WHOIS dialog), DNS,
  hosting with a map, certificates, HTTP headers, SEO with social previews,
  screenshot.
- Dashboard: grid/table toggle, filter dropdowns and chips, search, sort,
  bulk actions, health badges, provider cells with tooltips, hotkeys,
  archived list.
- Tracking: ownership verification (DNS TXT, HTML file, meta tag), change
  detection with two-observation confirmation, expiry thresholds (domain
  30/14/7/1 days, certificate 14/7/3/1 days), ICS calendar feed, in-app
  notifications popover.

**Limits for us**

- Bound to Vercel and several SaaS APIs (Blob, Edge Config, AI Gateway,
  Workflows, Upstash, Resend, Polar, CARTO, Logo.dev, IPLocate, PostHog).
- SaaS shape: tiers, quotas, upgrade banners, billing.
- No uptime checks, no incidents, no status pages; alerts are in-app and email only.

## Dvorinka/beszel (fork)

Go + PocketBase hub, React SPA. Upstream is a server-metrics tool; the fork
added domain and website monitoring.

**Worth porting**

- Checkers: HTTP/S, TCP, ping, DNS, keyword, JSON query, WebSocket, MySQL, SMTP.
- WHOIS/RDAP lookup (~1,800 lines of hard-won registry quirks), subdomain
  discovery, provider detection.
- Incidents, maintenance windows, status pages, badges, push heartbeats,
  PageSpeed, expiry map, calendar view.
- Notifications: email, webhook, Slack, Discord, Telegram, Pushover, Gotify,
  Web Push; quiet hours; thresholds. MCP server, CSV export.

**Leave behind**

- PocketBase coupling (collections, hooks, auth).
- The server-metrics agent product mixed into the same app.
- A flat, denormalised domain model (records stored as string arrays on the
  domain row) and several unfinished plan documents.

## Uptime Kuma

Node, Vue, SQLite/MariaDB, Socket.IO. MIT, Louis Lam. ~25 monitor types
(HTTP, keyword, JSON query, TCP, ping, DNS, push, Docker, gRPC, MQTT, Redis,
Postgres, MySQL, MongoDB, SQL Server, RADIUS, SNMP, real browser, group...),
over 100 notification providers, status pages, maintenance, badges.

**Takeaways:** the coverage list to grow into, and monitor option semantics
users already know (retries, resend interval, accepted codes, upside-down
mode). **Weak spots:** single user, socket-only internal API, no multi-region,
no domain intelligence, dated UI.

## Others

| Project | Learn from | Avoid |
|---|---|---|
| Gatus | Config as code, condition expressions (`[STATUS] == 200 && [RESPONSE_TIME] < 300`) | No dashboard editing |
| OpenStatus | Multi-region checks, status page polish | Hosted-first architecture |
| Upptime | Zero-infra status pages from history | GitHub Actions as a scheduler |
| OneUptime | Incident and on-call breadth | Size and operational weight |
| Better Stack | Incident timeline and escalation UX | Closed SaaS |

## Feature matrix

| | domainstack | beszel fork | Uptime Kuma | crowsnest target |
|---|---|---|---|---|
| Self-host without SaaS | no | yes | yes | yes |
| Registration / WHOIS / RDAP | yes | yes | no | v0.1 |
| DNS, TLS, hosting, headers report | yes | partial | no | v0.1 |
| Change detection | yes | partial | no | v0.1 |
| Expiry calendar + ICS | ICS | calendar | no | v0.1 |
| Uptime checks | no | yes | yes | v0.2 |
| Incidents | no | yes | no | v0.2 |
| Status pages | no | yes | yes | v0.3 |
| Multi-region | no | no | no | v0.4 |
| Multi-user + roles | yes (SaaS) | PocketBase | no | v0.1 |
| Public REST API | tRPC | PocketBase | no | v0.1 |
| Modern UI | best | good | dated | domainstack-grade |

## The gap

No self-hosted tool knows everything about a domain *and* whether the site
is up, with incidents, status pages and one calendar of everything that
expires. That is crowsnest.

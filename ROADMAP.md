# crowsnest roadmap

What ships in which release, and what does not ship. Check a box only when
the item works end to end on `main` with tests. Change this file in its own
PR when scope changes.

## Vision

One self-hosted tool that knows everything about a domain - registration,
DNS, TLS, hosting, headers, SEO - **and** whether the site behind it is up,
with incidents, status pages and one calendar of everything that expires.
One Go binary, one Postgres database, nothing hosted required.

## Principles

1. **Domains first, uptime second, same product.** A monitor belongs to a
   domain when it can; a domain report shows its monitors.
2. **No SaaS in the core.** Every feature works with zero third-party
   accounts. External services (S3, herald, an LLM endpoint) are optional
   adapters, off by default.
3. **Confirm before alerting.** Changes need two matching observations;
   downtime needs retries (and, with probes, a quorum).
4. **API-first.** `api/openapi.yaml` is the contract; the dashboard uses only
   the public API.
5. **Single organisation, many users.** Roles, not tenants. No tiers, quotas
   or billing.

## v0.1 - Domains

Foundation

- [ ] Go module, `cmd/crowsnest` (`serve`, `worker`, `migrate`), env config, slog
- [ ] goose migrations (timestamped, embedded), `internal/testdb`
- [ ] `api/openapi.yaml` skeleton, `TestRoutesAreInTheSpec`, error shape
- [ ] Postgres job queue (`FOR UPDATE SKIP LOCKED`), scheduler loop
- [x] Auth: first-run owner setup, email + password (argon2id), cookie sessions, roles owner/admin/viewer
- [ ] API keys with scopes (`domains:read`, `domains:write`, ...)
- [ ] Web: Vite + React 19 + Tailwind v4 + shadcn, generated client, mock plugin, embedded build
- [ ] Design system: tokens, Geist, light/dark, app shell, command palette
- [ ] Dockerfile, `docker-compose.yml` (crowsnest + Postgres), `justfile`, CI

Domain intelligence

- [ ] Add domain (single + bulk paste), normalisation (IDN, public suffix), archive, tags
- [ ] Registration: RDAP via IANA bootstrap, WHOIS port 43 fallback with referrals, raw data dialog
- [ ] DNS: A, AAAA, CNAME, MX, TXT, NS, SOA, CAA, SRV; DNSSEC status
- [ ] TLS: chain, issuer, SANs, validity, expiry
- [x] Hosting: IPs, ASN, geolocation (local mmdb), map
- [ ] HTTP headers: security headers grade, redirects, server
- [ ] Provider detection: registrar, DNS, host, email, CA from an embedded YAML catalog
- [ ] Favicons fetched and stored (local disk; S3 adapter optional)

Tracking

- [ ] Ownership verification: DNS TXT, HTML file, meta tag
- [ ] Snapshots per section with content hash; change detection with 2-observation confirmation
- [ ] Expiry thresholds: domain 30/14/7/1 days, certificate 14/7/3/1 days (configurable per domain)
- [ ] Dashboard: grid/table toggle, filters, sort, chips, bulk actions, health badges
- [ ] Domain report page with all sections and skeletons
- [ ] Calendar view (month/week/agenda) + ICS feed with a revocable token
- [ ] Notifications: email (SMTP) and signed webhooks; channel test button; quiet hours

## v0.2 - Uptime

- [ ] Monitors: HTTP/S, keyword, JSON query, TCP, ping (ICMP/unprivileged), DNS, TLS expiry, push heartbeat
- [ ] Intervals, timeouts, retries, accepted status codes, custom headers/body, auth
- [ ] Check results stored with daily rollups; retention setting
- [ ] Uptime strips (24 h / 7 d / 30 d / 90 d), response-time chart, event log
- [ ] Incidents auto-open on confirmed down, auto-close on recovery, timeline
- [ ] Monitors linked to domains; domain report shows them; overview "what breaks next"

## v0.3 - Status pages and notifications

- [ ] Public status pages: groups, history, incident posts, custom domain (ACME via Caddy or built-in)
- [ ] SVG badges (status, uptime, response time, expiry)
- [ ] Maintenance windows (one-off and recurring) that suppress alerts and show on pages and calendar
- [x] Providers: Slack, Discord, Telegram, ntfy, Microsoft Teams, Pushover, Gotify
- [x] Native Matrix provider
- [ ] Providers: Web Push, herald
- [ ] Routing rules per tag/monitor/domain, escalation after N minutes

## v0.4 - Reach

- [x] Probe mode: same binary, dials home over WebSocket, region label
- [x] Quorum: a monitor is down only when N of M regions agree
- [x] SEO section: meta tags, robots, sitemap, social previews
- [x] Screenshots (optional local Chromium via chromedp)
- [ ] Subdomain discovery (CT logs + DNS)
- [x] More monitor types: WebSocket, SMTP, MySQL, Postgres, Redis, gRPC health, MQTT

## v0.5 - Interop

- [x] Import from Uptime Kuma backup JSON
- [ ] Import from Uptime Kuma SQLite and the beszel fork
- [x] Config as code (YAML), `crowsnest apply`
- [x] Prometheus `/metrics`
- [x] MCP server read tools
- [ ] MCP server safe writes
- [x] CSV/JSON export

## v1.0 - Stable

- [x] API stability promise and versioning policy
- [ ] OIDC login
- [x] Backup and restore docs, tested
- [x] Packaging: Docker image, release binaries, Helm chart
- [ ] English and Czech UI, WCAG 2.2 AA

## Not planned

- Billing, plans, quotas, multi-tenant SaaS mode.
- Server metrics agents (that is beszel's job).
- Hosted dependencies in the core path (Vercel, Upstash, Resend, Polar, Logo.dev, IPLocate, CARTO).
- An AI assistant as a core feature. An optional OpenAI-compatible endpoint may come later.

## Open questions

- Check result storage at scale: plain partitioned tables vs. TimescaleDB as an optional extension.
- Built-in ACME for status page custom domains vs. documenting a reverse proxy.
- Domain pricing and availability lookups: worth it without a paid API?

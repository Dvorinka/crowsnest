# Daily-use plan

Examined 2026-12-27 on v2.0.0 (`ffa329b`) with a copy of a small working install: one workspace, 31 hosts from Proxmox, 5 domains. This is the evidence and target for roadmap items D1 to D16. No application code was changed while writing it.

## The short version

1. **The install watches a lot and says little.** 31 hosts and 5 domains, but no checks, no alert rules, no channels and no dashboards. Home says "Everything is answering, 0 of 0 checks" while Hosts says "31 need you". One screen must tell the truth, and one press must set up the usual cover.
2. **ClickHouse is not needed here.** PostgreSQL becomes the default store for logs, traces, sessions and analytics. ClickHouse stays as an option for large volumes.
3. **The heatmap is empty because it asks for the wrong series**, not because data is missing. The layout is then also shifted by one row.
4. **The database fills with empty work.** Three housekeeping jobs run every 5 seconds and each leaves a row for 90 days: about 34,000 rows a day were seen, which is three million kept.
5. **Metrics need names, units and a starting point.** Today the page opens the first metric in the alphabet and prints raw numbers.

## Screens

Pennant tokens, invented data. Source: [mockups.html](design/v3/mockups.html).

| Screen | Dark | Light |
| --- | --- | --- |
| Home | [home](design/v3/img/home.png) | [home](design/v3/img/home-light.png) |
| Hosts | [hosts](design/v3/img/hosts.png) | [hosts](design/v3/img/hosts-light.png) |
| Metrics | [metrics](design/v3/img/metrics.png) | [metrics](design/v3/img/metrics-light.png) |

![Home](design/v3/img/home.png)

What the pictures decide:

- The page title is the answer: "Two things need you", "3 of 31 hosts are close to a limit". It is computed from one shared rule, so two pages can never disagree.
- What is wrong is large. What is calm is small and folded. No page gives 31 calm things the same weight as one that is failing.
- A number always has its unit, and at most three significant digits: 1.2 GB, 88%, 142 ms, 6 h.
- Green, amber and red mean fine, soon, now. A stale value is grey with its age. It never shows as fine and never as down.

## Is ClickHouse needed?

**No, not for this install or any small one.** Uptime, domains, hosts, metrics, incidents, alerts, status pages, custom events and the inbox already run on PostgreSQL and the built-in metric store. ClickHouse serves only logs, traces, sessions, analytics, the live service map and the SQL console. Without it, those pages show setup text and incoming logs and traces are accepted and dropped with a 202.

| Data | PostgreSQL by default | When ClickHouse pays off |
| --- | --- | --- |
| Session index | Plain table with upsert | Never for this size |
| Product events, people | Monthly partitions, daily rollups | Tens of millions of events a month |
| Logs | Daily partitions, time index, text index on the message | Above about 5 GB a day |
| Traces | Daily partitions, one-minute rollups per service | Above about 1,000 spans a second |
| SQL console | Read-only role over fixed views | ClickHouse SQL stays available with ClickHouse |

The thresholds are planning estimates. D2 has to measure them and replace these numbers.

What it costs: the ClickHouse service is used directly as `*telemetry.Service`; only `alerting.TelemetrySource` (`internal/alerting/engine.go:64-69`) and a private inbox interface exist. `internal/query` writes ClickHouse SQL. So the work is an interface, a second SQL writer and one shared test suite for both stores.

## Page map

| Today | Becomes | Why |
| --- | --- | --- |
| Overview | Home | Truthful headline, needs, sites, hosts |
| Domains, Monitors | Sites | One site has a check, certificate, registration and DNS. Other checks (port, ping, heartbeat) stay in the same list with a filter |
| Hosts | Hosts | Rebuilt, see D5 |
| Metrics, Dashboards | Metrics, with Boards | Same data. A chart is saved to a board in one press |
| Incidents, Alerts | Incidents | Now, history, who is told |
| Calendar, Status pages | Stay | |
| Logs, Traces, Services, Sessions, Analytics, Errors, Events, Inbox | Appear when they have data, or when switched on | An empty product should not be in the way |
| Entities | Goes into search | It has no menu entry and repeats other pages |
| Integrations | Connections | Sources in, messages out, agents |

## Work items

### D1 Stop recording empty work

- **Evidence.** `internal/jobs/scheduler.go` scans every 5 seconds and enqueues alert evaluation, notification drain and escalation check for each workspace. In five days: 75,660 and 75,611 rows for two of them. `PruneCompletedJobs` (`internal/store/extra.go:237`) keeps 90 days and has no index for its filter.
- **Do.** Run these three as timers with a database advisory lock, not as job rows. Record a run only when it did something or failed; keep the last success time in one row per job. Keep finished jobs 7 days, failed 30. Add an index on `completed_at` concurrently and prune in small batches.
- **Accept.** An idle install adds fewer than 100 job rows a day. A stopped evaluator still raises "Crowsnest itself is not checking".

### D2 One store interface, PostgreSQL first

- **Do.** Interface for logs, traces, sessions, product events and rollups. Order: session index, product events, logs, traces and service map. Same contract tests run on both stores. Retention drops partitions. A disk ceiling (default 5 GB) drops the oldest day first and says so on Home. A command copies PostgreSQL to ClickHouse for those who outgrow it.
- **Accept.** With no ClickHouse setting, send a log, a trace and a page view and see each on its page. No page asks for ClickHouse. A one-million-row log search over 24 hours answers under 500 ms on a 2-core machine, or the documented limit is lowered to what does.

### D3 Set up the usual cover in one press

- **Evidence.** Default host rules exist (`internal/work/host_rules.go:8-26`) behind a button, are not installed, and ask for agent metrics that Proxmox containers do not have.
- **Do.** After domains or hosts are found, Home offers: check every site each minute, tell me by e-mail when one is down, warn before a disk is full, warn 14 days before a certificate ends. Each line can be unticked. If outgoing mail is not set up, ask for that first, in place. Send one test message and wait for "I got it".
- **Accept.** From the examined state to checks, rules and a confirmed channel in one press plus the confirmation. Repeating it creates no duplicates. Rules work for agents, Proxmox and Beszel.

### D4 One truth about health

- **Evidence.** "Everything is answering" with 0 checks; "Paused" beside "all fine"; "No checks or domains yet" beside 5 domains.
- **Do.** One server function returns needs, soon, stale, unwatched and calm. Home, the menu, Hosts, status page preview, CLI and MCP all read it. "Not watched" is its own state and is never counted as fine.
- **Accept.** A table test over all combinations. No client code decides health.

### D5 Hosts

![Hosts](design/v3/img/hosts.png)

- **Evidence.** The heatmap asks for `node_cpu_usage_percent` with `host_id` (`internal/api/hosts_series.go:19-37`), while Proxmox values are stored with `connection_id`, `vmid` and `kind` (`internal/work/proxmox.go:178-198`), so 71 of 72 columns are hatched. Row labels start 26 px above the cells because the chart switch sits inside the grid. 2,232 rectangles are drawn for that.
- **Do.**
  - Write one common set of series for every source: `crowsnest_host_cpu_percent`, `_memory_percent`, `_disk_percent`, `_net_bytes`, with `host_id`, `source` and `node`. Read old names for the length of the retention.
  - Default view is Pressure: hosts near a limit first with a 6-hour line and three bars, then the calm ones as small tiles. Other views: By node, Table. The choice is remembered per person.
  - Heatmap stays as "Compare over time" in the table view: labels and cells in the same grid row, drawn on canvas, with a scale, exact values on hover and focus, and only for hosts that have history.
  - "Disk full tomorrow around 14:00" comes from a straight-line forecast with at least 6 hours of data, and says "about".
  - Host page shows only what the source can know. For a Proxmox container: node, limits, CPU, memory, disk, network, power actions. No row of dashes. For agents, show the disks, interfaces, temperatures, GPU and disk health that are collected today and never shown.
- **Accept.** With the 31-container fixture every host shows six hours of history. No "-" in a host's facts. The list needs at most 3 queries; detail at most 4 in parallel.

### D6 Metrics

![Metrics](design/v3/img/metrics.png)

- **Evidence.** The page opens the alphabetically first metric after one wasted query (`web/src/modules/metrics/ExploreView.tsx:33-51`). It says Live but does not refresh. Raw values run over their cells.
- **Do.** Start from named questions: CPU, memory, disk, network by host; response time and uptime by site. Keep "All metrics" and the query editor one press away. Draw the top 5 series in colour and the rest as quiet lines, with "27 others". One number formatter for axes, tooltips, tables and exports, chosen by the metric's unit. "Tell me when" makes an alert from the chart, with the threshold drawn on it. "Add to board" saves it.
- **Accept.** Unit tests for bytes, percent, seconds, counts, rates and very small numbers. 200 series over 30 days pans at 60 frames per second. Live really refreshes, and stops when the tab is hidden.

### D7 Charts that do not redraw everything

- **Do.** Move the pointer line and tooltip out of the chart's render. Memoise paths. Use canvas above 2,000 points. Let the server return at most as many points as the chart has pixels, keeping peaks (min and max per bucket).
- **Accept.** Moving the pointer over a board with 12 charts keeps frames under 16 ms.

### D8 Shell and lists

- **Evidence.** Up to 11 requests on every page before its own data, and 15-second polling. `/hosts/containers` asks per host (`internal/api/hosts_crud.go:206-217`). `/hosts` returns every stored detail.
- **Do.** One boot request. One event stream says what changed; no polling while it is connected. Lists return list fields. Fix the per-row queries in containers, host detail, inbox and shared boards. Compress assets with brotli and split by page.
- **Accept.** Home needs at most 3 requests after sign-in. No list endpoint above 5 queries or 100 ms with 200 hosts.

### D9 Every setting that is shown must work

- **Evidence.** Environment and Live appear on pages that ignore them. `30d` on Services quietly means one hour. The check panel has a permanent disabled "Silence" button (`web/src/components/pennant/Inspector.tsx:139`). Settings show 21600 seconds.
- **Do.** Show a control only where it changes the page. Silence works. Durations are typed and shown as "6 h". Unknown range is an error, not a silent change.
- **Accept.** A browser test presses every global control on every page and expects a changed request or no control.

### D10 Connections in one press

| Source | Today | Target |
| --- | --- | --- |
| Agent on a server | 4 presses and 1 to 4 commands | Copy one command. The page waits and turns green when the first report arrives |
| Proxmox | 4 presses, edit the environment, restart | Paste address, copy one command for the Proxmox shell that creates a read-only token, paste the result, connected. No restart. The token is stored encrypted |
| Cloudflare domains | No page | Paste a read-only token, choose zones, import. Stays in step |
| Runway, Herald, DiffOtter | Webhook by hand | "Connect" opens a consent page on the other app and returns |
| Messages out | Several forms | E-mail, Telegram, Slack, Discord, ntfy, web push, Herald; each ends with a received test |
| AI agents | Settings, tokens | One address, sign in in the browser |

- **Accept.** Record presses and commands for each source on a fresh install and publish them in `docs/install.md`.

### D11 Own controls

- **Evidence.** About 45 native selects, plain checkboxes on 7 screens, native date, time and date-time fields, a datalist, a slider, `<details>` markers, and `title` tooltips. `ui/checkbox.tsx` exists and is often not used.
- **Do.** Select with search, date and time, duration, slider, disclosure and tooltip on the Base UI already installed. Replace every use. File choice may open the system window.
- **Accept.** A lint rule keeps native ones out.

### D12 Make it yours

- **Do.** Home sections can be hidden, ordered and pinned. Hosts can be named, grouped and tagged. Thresholds per host or tag. Menu entries can be pinned. Comfortable and compact spacing. Saved per person, reset in one press, included in the config export.
- **Accept.** Layout follows the person to another browser. A new person gets the default, not a blank page.

### D13 Boards that are ready

- **Do.** Make boards for Hosts, Sites and Containers when their data first arrives. The built-in ones ask for node exporter names; add versions for the common series from D5. A panel that cannot have data here is not added.
- **Accept.** On the examined install the Hosts board opens with every panel filled.

### D14 Phones

- **Do.** Bottom bar with Home, Sites, Hosts, Incidents, More. Host rows become two lines. Charts keep a readable axis at 360 px. Acknowledge an incident with one thumb.
- **Accept.** No sideways scrolling at 360 px in either language.

### D15 Two languages, all the way

- **Evidence.** 24 of 107 TSX files use the catalogue.
- **Do.** Move all visible text into it, including units, dates and plurals. **Accept.** A test finds no loose text in `web/src/pages` and `web/src/modules`.

### D16 Compare on real work

- **Do.** With the same 31 containers and 5 sites, time these tasks in Crowsnest, Beszel, Uptime Kuma, Grafana with Prometheus, and Netdata: first useful screen, find the busiest host an hour ago, be told a site is down, see why. Record memory and disk after a week.
- **Accept.** A dated table in `docs/`, with losses included. "Better than" is only written where the table shows it. A dated local 2026-12-30 benchmark covering idle RSS, startup, image/data disk and setup steps for Beszel, Uptime Kuma, Netdata, Prometheus, Grafana and Alertmanager versus this checkout is in [d16-benchmark.md](d16-benchmark.md); the 31-container task timings and 7-day memory/disk growth there remain an owner gate and are not claimed.

## Order and hand-over

- **First, independent:** D1, D4, D9, D11, and the series part of D5.
- **Then:** D3 (needs D4), rest of D5, D6 with D7, D8.
- **Then:** page map with D10, D12, D13, D14, D15.
- **Alongside:** D2, one store at a time. It blocks nothing else.
- **Last:** D16.

One agent owns `web/src/components/ui` and `components/charts`; one owns migrations. Follow the slice recipe in [completion-plan.md](completion-plan.md). Compare finished screens with the pictures at the same size.

Not checked: Beszel import with a real Beszel, agents on Windows or macOS, ClickHouse at volume, a Kubernetes install. In the copy, polling was stopped, so staleness seen there says nothing about the live install.

Real screenshots and the code sweep behind this plan show a private install, so they are not in the repository. On the owner's computer they are in `.examination/2026-12-27/` of the main checkout, which git ignores.

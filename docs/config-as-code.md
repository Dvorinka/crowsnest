# Config as code

`crowsnest apply` reconciles domains, monitors, notification channels,
notification routing rules, settings and status pages from one YAML file. It uses the same validation as
the HTTP API and writes directly to the configured PostgreSQL database.

```sh
crowsnest apply --dry-run crowsnest.yaml
crowsnest apply crowsnest.yaml
crowsnest apply --project proj_123 crowsnest.yaml
```

`--project ID` reconciles into that project and its workspace (defaulting to
`proj_default` for existing scripts); a missing project fails before writing.
Domains and monitors are project-scoped while channels, rules, workspace
settings and status pages follow that project's workspace.

`--dry-run` performs the same validation and reconciliation planning without
writing. The output names the objects that would be created, updated or left
unchanged; it does not print targets or secrets.

The command expects migrations to be current. Run `crowsnest migrate up`
first after installing or upgrading.

## Reconciliation model

Apply is additive and repeatable:

- Domains are identified by normalized domain name.
- Monitors, notification channels and notification rules are identified by exact name.
- Status pages are identified by slug.
- Existing matching objects are updated in place; missing objects are created.
- Objects absent from the file are left untouched. There is no prune mode.
- Renaming a monitor or channel creates the new name and leaves the old one.
- The file can manage a subset of the installation. Omit a section to leave it
  alone.

A failed apply can be rerun after the cause is fixed. Already reconciled
objects are then reported as unchanged.

## Environment references

Use `${NAME}` inside any YAML string to read a non-empty environment variable
from the `crowsnest apply` process. Missing or empty variables fail validation
before anything is written. This keeps webhook URLs, provider tokens and other
secrets out of the committed YAML file.

```yaml
notificationChannels:
  - name: operations-slack
    kind: webhook
    target: ${SLACK_WEBHOOK_URL}
    events: [down]
    config:
      provider: slack
  - name: operations-matrix
    kind: matrix
    target: https://matrix.example.org
    events: [down]
    config:
      roomId: "!ops:example.org"
      accessToken: ${MATRIX_ACCESS_TOKEN}
```

Only the braced `${NAME}` form is expanded. Substitution happens in parsed
YAML strings, so secrets containing whitespace or punctuation do not alter the
YAML structure.

## Format

See [examples/crowsnest.yaml](../examples/crowsnest.yaml) for a complete
file. The top-level fields are optional unless shown otherwise:

```yaml
version: 1
settings:
  orgName: Example Operations
  publicUrl: https://status.example.com
  domainRecheckSeconds: 21600
  retentionDays: 90
  quietHours:
    enabled: false
domains:
  - name: example.com
    tags: [production]
    domainThresholds: [30, 14, 7, 1]
    certThresholds: [14, 7, 3, 1]
monitors:
  - name: example-homepage
    type: http
    target: https://example.com
    domainName: example.com
    intervalSeconds: 60
    timeoutSeconds: 10
    retries: 2
    regions: [eu-west, us-east]
    minRegions: 2
    requiredRegions: 2
    config:
      acceptedStatuses: ["200-299"]
notificationChannels:
  - name: operations-email
    kind: email
    target: operations@example.com
    events: [down, expiry, change]
    enabled: true
notificationRules:
  - name: homepage-down
    event: down
    matchType: monitor
    matchValue: example-homepage
    channel: operations-email
    enabled: true
statusPages:
  - slug: public
    title: Example status
    groups:
      - name: Websites
        monitors: [example-homepage]
```

Field semantics match the dashboard and API:

- `version` must be `1`.
- `settings` fields are partial. Omitted settings keep their current values.
- `runtimeSettings` is a map of runtime setting key (for example
  `CROWSNEST_DNS_RESOLVER: "9.9.9.9:53"`) to value. Values are validated with
  the same registry, stored sealed as explicit overrides and written to the
  managed ENV file; `--dry-run` previews changes without writing. See the
  [settings contract](settings-contract.md).
- Domain `tags`, `domainThresholds` and `certThresholds` are optional. When
  present they replace the current lists.
- Monitor `type` accepts the same types as the API: `http`, `keyword`,
  `json`, `tcp`, `ping`, `dns`, `tls`, `push`, `websocket`, `smtp`,
  `postgres`, `mysql`, `redis`, `grpc` and `mqtt`.
- `intervalSeconds` is required for monitors. `timeoutSeconds` defaults to
  10; `minRegions` and `requiredRegions` default to 1. Omit `regions` for a
  local server-side check.
- `domainName` may reference a domain already tracked by crowsnest or one
  defined earlier in the same file.
- Monitor `config` is type-specific and uses the same shape as the API. If it
  is omitted for an existing monitor, the current config is preserved. For a
  push monitor, the generated `pushToken` is preserved and is created when
  missing.
- Notification channel `kind` is `email`, `webhook` or `matrix`. `events`
  defaults to `[down, expiry, change]`; `enabled` defaults to true. Webhook
  `config` uses the provider shapes documented in the settings UI. Matrix
  `config` requires `roomId` (for example `!ops:example.org`) and
  `accessToken` whenever a Matrix channel is managed. If config is omitted
  for an existing email or webhook channel, the current config is preserved.
- Notification rule `event` is `down`, `expiry` or `change`; `matchType` is
  `all`, `tag`, `domain` or `monitor`; and `channel` names the notification
  channel. `matchValue` is empty for `all`, a tag for `tag`, a domain name
  for `domain`, or a monitor name for `monitor`. Apply stores resolved
  internal IDs for domain, monitor and channel references. Rules are additive:
  there is no ordering or precedence.
- When one or more enabled rules match an event, only their channels are
  eligible for delivery. Multiple rules selecting the same channel produce one
  notification. If no enabled rule matches, the event keeps the legacy
  broadcast behavior and uses every subscribed channel. Channel event
  subscriptions still apply in both modes, and tags for monitor events are
  inherited from the linked domain.
- Status page groups reference monitors by name. Apply stores the resolved
  internal monitor IDs, so the public page keeps working with the same
  objects on subsequent applies.

Unknown keys are rejected. This catches indentation mistakes and typos rather
than silently ignoring them.

## Operational notes

- Apply reads `DATABASE_URL` and reconciles into `--project ID` (defaulting
  to `proj_default` when omitted). Domains and monitors are scoped to that
  project; channels, rules, workspace settings, and status pages follow its
  workspace. A missing project fails before any write.
- Created domains are scheduled for their first intelligence refresh
  automatically. Created or changed monitors are scheduled for their next
  check automatically.
- Apply does not delete objects and does not archive domains. Use the API or
  dashboard for destructive lifecycle operations.
- Monitor, channel and rule names must be unique in the file. If duplicate
  names already exist in the database, apply refuses to guess which object to
  reconcile.

## Dashboards

`dashboards:` reconciles project-scoped boards and their panels by name. Apply
validates each panel's grid position (`x`, `y`, `w`, `h` on the 12-column
grid), allowed panel kind, and PromQL query before writing. Reapplying the same
file reports every board unchanged; changing a board updates it in place and
replaces its panels with the exact layout in the file. Omitted dashboard fields
use empty lists/defaults. Dry run reports the same create/update/unchanged
counts without writing.

```yaml
dashboards:
  - name: Checkout
    description: Request rate and errors
    tags: [team]
    variables:
      - name: env
        type: custom
        options: [prod, staging]
        default: prod
    panels:
      - title: Requests
        kind: line
        query: sum(rate(http_requests_total{env="$env"}[5m]))
        unit: ""
        x: 0
        y: 0
        w: 8
        h: 7
```

`crowsnest apply --builtins [--dry-run] [--project ID]` applies the embedded
hosts, containers, node_exporter, Go runtime and Postgres exporter boards
through the same parse/validate/apply path. The API exposes the same built-ins
at `/api/v1/dashboard-builtins` and imports Grafana JSON at
`/api/v1/dashboards/import/grafana`.

## Inbox routing rules and reply targets

`inboxRoutingRules:` and `inboxReplyTargets:` reconcile project-scoped Inbox
configuration by name through the same validation as the API. Rules are
ordered by `position` and first match wins. An omitted `conditions` object
matches every report; `action.type` must be one of `assign_member`,
`assign_team`, `assign_oncall`, `set_priority` or `add_label` with an optional
`value`. Targets accept `priority` (`low`, `normal`, `high`, `urgent`),
`minutesToReply` (1-43200), `minutesToResolve` (1-86400) and optional
`businessHours`. Apply is additive and idempotent: repeating the same file
reports unchanged, a dry run writes nothing, and updates reconcile in place.

```yaml
inboxRoutingRules:
  - name: Billing urgent
    position: 0
    conditions:
      keyword: billing
      channel: email
    action:
      type: set_priority
      value: urgent
  - name: Support round robin
    position: 1
    conditions:
      subjectKeyword: help
    action:
      type: assign_team
      value: support
    enabled: false
inboxReplyTargets:
  - name: Default
    priority: normal
    minutesToReply: 30
    minutesToResolve: 120
    businessHours:
      enabled: true
      timezone: America/New_York
      days: [1, 2, 3, 4, 5]
      start: "09:00"
      end: "17:00"
```

Worker jobs `inbox.watch` and `inbox.outbox.retry` run from the scheduler per
project with Inbox enabled. `inbox.autoreply` only sends when the project
Inbox module setting `autoSendPreparedReply` is true (default false).
`alertOnMiss` is also off by default; when enabled, newly missed reply or
resolve targets queue an alert notification. `CROWSNEST_INBOX_IMAP_URL`
enables the optional IMAP poll (off when empty).

# Proxmox VE integration

Planned follow-up to the Hosts module (v1.3). An operator can connect a
self-hosted Proxmox VE cluster, see which LXC containers are running and
what resources they use, and optionally run a small set of power actions.
The design uses the Proxmox API directly. Begin after the v1.3 Hosts data
path and identity model are usable. See the [roadmap dependency](../../ROADMAP.md#proxmox-ve-follow-up)
and the [Hosts map](../project-map.md#product-areas).

The Hosts candidate includes preliminary database tables plus the read-only
client package `internal/proxmox` (HTTPS origin and cluster CA validation,
safenet dial policy, redirect blocking, bounded responses, typed safe errors,
LXC discovery with VMID/pool filters, current-status polling and pure
counter-delta rates), project-scoped connection/guest store (`internal/store/proxmox.go`)
and `/api/v1/proxmox/connections` + `/api/v1/proxmox/guests` CRUD/read APIs
(module-gated). The worker metrics loop polls due connections with 5s
scheduling ticks, jitter, exponential failure backoff capped at 15 minutes,
4-way per-cluster status concurrency, stale/unavailable/retired state tracking
and counter-reset-safe rates. Project TSDB series use bounded labels
(`connection_id`, `vmid`, `kind`, plus `disk_scope` for disk):
`crowsnest_proxmox_guest_up`, `_cpu_usage_ratio`, `_cpu_used_cores`,
`_memory_used_bytes`, `_memory_limit_bytes`, `_swap_used_bytes`,
`_swap_limit_bytes`, `_disk_used_bytes`, `_disk_limit_bytes`,
`_uptime_seconds`, plus `_network_receive_bytes_per_second`,
`_network_transmit_bytes_per_second`, `_disk_read_bytes_per_second` and
`_disk_write_bytes_per_second`. Active guests are mirrored into the Hosts
table (`source=proxmox`) so the Hosts grid, source filter and detail route
show them; retired guests remove their mirrored Hosts row and recreated VMIDs
start unlinked. The Hosts page has a Proxmox source filter, connection/guest
panel with create/edit/delete and an explicit check action, and Proxmox host
detail reads guest fields plus project TSDB series. Opt-in operator actions
are disabled by default and require a separate action token env ref
(`actionTokenEnv`, distinct from the monitoring ref), an action allowlist and
an explicit guest allowlist. Start, graceful shutdown and reboot dispatch only
to the fixed Proxmox status endpoints after re-resolving the guest node and
state with the monitoring credential. One in-flight action per guest is
enforced, request keys deduplicate retries, the returned UPID is polled at the
task's node until a terminal outcome, ambiguous dispatches become unknown, and
every submission, denial, failure and outcome is recorded in `proxmox_tasks`
with the initiating actor. Real-cluster verification remains an owner gate. An
existing crowsnest server running inside a Proxmox LXC is not evidence of this
feature.

## First release - discovery and metrics

Operational notes for the shipped read-only slice: the HTTPS origin must
match a subject alternative name in the Proxmox certificate (use the node's
DNS name when the certificate carries one instead of an IP not listed in
its SANs). Updating a connection clears that connection's failure backoff
so the worker retries the new origin or credential on its next 5s scheduling
tick. Active guests mirror into Hosts, while retired guests remove their
mirrored row.

- Add Proxmox VE in Integrations. Configure a display name, an HTTPS API
  origin, a monitoring credential reference, and the VMIDs or resource
  pool this connection can see. Show the result of a connection check,
  last successful poll, and any certificate or permission problem.
- Discover LXC guests with `GET /cluster/resources?type=vm` under
  `/api2/json`. Filter to allowed LXC guests. Record the connection, VMID,
  name, current node, and lifecycle state. Use connection + kind + VMID
  as the provider identity across node migrations. Track retired inventory
  and require verification before reusing service links for a recreated VMID.
- Poll `GET /nodes/{node}/lxc/{vmid}/status/current` for direct guest
  measurements. Show running or stopped state, uptime, CPU utilization
  relative to allocated capacity, memory used and limit in bytes, and
  swap, disk and network data when reported. Label the disk scope Proxmox
  actually reports. Calculate rates from counter deltas only when valid
  samples exist across the interval, and handle resets.
- Preserve the last successful observation with its timestamp when a
  guest or API becomes unreachable. Distinguish stale, unavailable, and
  stopped states from a measured zero. Establish a normal polling interval
  of 30 seconds with jitter, timeouts, a per-cluster concurrency limit, and
  backoff. Tune the interval against the supported cluster sizes.
- Store inventory, connection settings and explicit links to Hosts and
  Services in Postgres. Store time series in the embedded TSDB with bounded
  labels. Use existing dashboards and alert rules for CPU, memory, or guest
  availability. Consider the LXC `rrddata` endpoint later for opt-in
  historical import with explicit source and resolution.
- Add a Proxmox source filter to Hosts and an LXC detail view with the
  current node, configured capacity, recent usage and a freshness indicator.
  Use Pennant loading, stale, permission and empty states. Guest-internal
  logs, processes and custom application metrics remain available through
  the existing agent or telemetry ingest paths.

[Proxmox VE API viewer](https://pve.proxmox.com/pve-docs/api-viewer/) ·
[Proxmox LXC status API](https://github.com/proxmox/pve-container/blob/master/src/PVE/API2/LXC/Status.pm)

## Second release - operator controls

- Leave control disabled by default. Allow an administrator to configure
  a separate action credential, action allowlist and an explicit guest
  scope. Compute available actions on the server from the connection
  configuration, guest state, actor permissions, and provider capabilities.
- Offer **Start**, **Shut down gracefully**, and **Reboot** in LXC detail.
  Confirm the action with the cluster, guest name, VMID and expected
  impact. Keep the task status visible after navigation. Wait for the
  provider task outcome before reporting success.
- Define the Crowsnest connection, guest detail, action submission, and
  task status contracts in OpenAPI. Use the generated client from the UI.
  Accept a Crowsnest guest ID and a named action on submission, and return
  an operation ID for tracking. Keep provider node resolution and credential
  selection on the server.
- Use only the corresponding `POST /nodes/{node}/lxc/{vmid}/status/start`,
  `…/shutdown`, and `…/reboot` routes with fixed input. Re-resolve the
  guest's current node and state before dispatch. Reserve one in-flight
  action per guest, deduplicate repeated submissions by request key,
  and poll the returned task ID (UPID) at
  `GET /nodes/{task-node}/tasks/{upid}/status`. Use the task's node for
  polling even if the guest moves.
- Persist the initiating actor, scoped target, action, timestamps, state,
  and sanitized provider outcome. Record authorization denials and
  failures. If submission may have reached Proxmox but the response is
  lost, show an unknown outcome and ask the operator to verify provider
  state before another attempt. Reconcile guest state after a task ends.
- Defer forced stop, backups, migration and configuration changes to
  separately scoped capabilities with their own permissions and review.
  Start with operator-initiated actions. Alerts can link to the affected
  guest and its recent tasks.

[Proxmox LXC power-management API](https://github.com/proxmox/pve-container/blob/master/src/PVE/API2/LXC/Status.pm) ·
[Proxmox VE API viewer](https://pve.proxmox.com/pve-docs/api-viewer/)

## Permissions and connections

Use privilege-separated Proxmox API tokens with `VM.Audit` for guest
monitoring and `VM.PowerMgmt` only for approved guests on the action
credential. Verify discovery, task visibility and any additional endpoint
permissions against each supported Proxmox version. Separate the Crowsnest
permission to configure a connection from permission to view metrics or
act on a guest. Scope reads and mutations to the connection's owning
workspace and any configured project or environment.

Resolve credentials from server-side environment references. Validate TLS
with the system trust store or the configured cluster CA. Permit only the
operator-configured HTTPS origin through a dedicated outbound policy,
including when it uses a private address. Block redirects and bind address
validation to the dial. Keep credentials server-side and out of logs,
telemetry, exports, and audit records.

[Proxmox API token permissions](https://pve.proxmox.com/pve-docs-9-beta/pve-admin-guide.pdf#page=401)

## Further integrations

Reuse scoped connections, external entity references, metric ingestion
and action history where the next provider needs them. Keep route mappings,
units and permissions with each adapter. QEMU guests, TrueNAS and
Kubernetes can add capabilities independently. Each action needs an
explicit target schema, permission check and audit record before the UI
can offer it. Arbitrary application telemetry, including model, provider
and token usage, continues through the configurable event sources.

## Verification before release

- Compare discovered inventory and CPU, memory and disk readings to an
  authorized Proxmox test cluster. Exercise stopped and missing guests,
  migration, expired tokens, stale samples, counter resets and invalid TLS.
- Test different workspaces and guest scopes. Verify that a read-only
  credential cannot act, an actor without permission cannot dispatch a
  task, and scope changes take effect before submission.
- Exercise all three power actions on disposable LXCs, including provider
  failures, duplicate requests, and an ambiguous timeout. Verify audit
  records, task status after reload, and recovery after a Crowsnest restart.

import { IconArrowLeft, IconBrandDocker, IconCpu, IconServer2 } from "@tabler/icons-react";
import { Link, useParams } from "react-router";

import { useHost, useProxmoxConnections, useProxmoxGuests, useProxmoxTasks, useSubmitProxmoxGuestAction, type Host, type HostContainer } from "@/api/hooks";
import { AreaChart } from "@/components/charts";
import { QueryState } from "@/components/query-state";
import { Card, Meter, Pennant, StatusPill, type Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { minutesOf } from "@/components/pennant/lib";
import { NotFound } from "@/pages/not-found";
import { sanitizeText } from "@/lib/issues-helpers";
import {
  actionImpact,
  actionLabel,
  cpuPercent,
  formatBytes,
  formatRate,
  freshnessLabel,
  isActiveTaskState,
  proxmoxGuestLabel,
  proxmoxGuestTone,
  ratioPercent,
  taskStateLabel,
  taskStateTone,
} from "@/lib/proxmox-helpers";

const pct = (v: number | null | undefined) => (v == null || !Number.isFinite(v) ? "-" : `${Math.round(v)}%`);
const bytes = (v: number | null | undefined) => {
  if (v == null || !Number.isFinite(v) || v <= 0) return "-";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let n = v;
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return `${n >= 10 || i === 0 ? Math.round(n) : n.toFixed(1)} ${units[i]}`;
};
const duration = (s: number | null | undefined) => {
  if (s == null || !Number.isFinite(s) || s <= 0) return "-";
  const days = Math.floor(s / 86400);
  const hours = Math.floor((s % 86400) / 3600);
  const mins = Math.floor((s % 3600) / 60);
  if (days > 0) return `${days} d ${hours} h`;
  if (hours > 0) return `${hours} h ${mins} m`;
  return `${mins} m`;
};
const when = (iso: string | null | undefined) => (iso ? new Date(iso).toLocaleString("en", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false }) : "-");

function hostStatus(status: Host["status"]): Status {
  return status === "up" || status === "warn" || status === "down" ? status : "off";
}

function metric(h: Host, key: string): number {
  const m = h.latestMetrics as Record<string, unknown> | null | undefined;
  const v = m?.[key];
  return typeof v === "number" ? v : Number.NaN;
}

function SeriesCard({ host, metricKey, title, unit, points }: {
  host: Host;
  metricKey: string;
  title: string;
  unit: (v: number) => string;
  points: { timestamp: number; value: number | null }[] | undefined;
}) {
  const list = points ?? [];
  const values = list.map((p) => (p.value == null ? Number.NaN : p.value));
  const hasData = values.some((v) => Number.isFinite(v));
  return (
    <Card title={title} action={<span className="sub">Last 6 hours, 5 minute buckets</span>}>
      {hasData ? (
        <AreaChart
          values={values}
          t0={minutesOf((list[0]?.timestamp ?? 0) * 1000)}
          step={5}
          unit={unit}
          color={hostStatus(host.status) === "up" ? "var(--green)" : hostStatus(host.status) === "warn" ? "var(--amber)" : "var(--red)"}
          label={title}
          h={130}
          status={hostStatus(host.status)}
        />
      ) : (
        <p className="empty-line">No TSDB samples for {metricKey} yet. Start the agent and allow a scrape interval.</p>
      )}
    </Card>
  );
}

function ContainerTable({ containers }: { containers: HostContainer[] }) {
  if (containers.length === 0) return <p className="empty-line">No containers reported yet. The agent only reports containers when Docker or Podman is available.</p>;
  return (
    <div className="tw">
      <table className="t">
        <thead>
          <tr>
            <th scope="col">Container</th>
            <th scope="col">State</th>
            <th scope="col" className="r">CPU</th>
            <th scope="col" className="r hide-sm">Memory</th>
            <th scope="col" className="r hide-sm">Restarts</th>
            <th scope="col" className="hide-sm">Image</th>
            <th scope="col" className="r hide-sm">Last seen</th>
          </tr>
        </thead>
        <tbody>
          {containers.map((c) => (
            <tr key={c.id}>
              <th scope="row">
                {c.entityId ? (
                  <Link to={`/entities/${encodeURIComponent(c.entityId)}`} className="font-medium hover:underline">{c.name}</Link>
                ) : <span className="font-medium">{c.name}</span>}
                <span className="sub mono">{c.runtime}{c.containerId ? ` · ${c.containerId.slice(0, 12)}` : ""}</span>
              </th>
              <td>
                <span className="inline-flex items-center gap-1.5">
                  <Pennant status={c.state === "running" ? "up" : c.state === "paused" ? "off" : "warn"} size={13} />
                  {c.state || "-"}{c.health && c.health !== "none" ? ` (${c.health})` : ""}
                </span>
              </td>
              <td className="r tabular-nums">{pct(c.cpuPercent)}</td>
              <td className="r tabular-nums hide-sm">{bytes(c.memoryBytes)} / {bytes(c.memoryLimitBytes)}</td>
              <td className="r tabular-nums hide-sm">{c.restarts}</td>
              <td className="mono hide-sm">{c.image || "-"}</td>
              <td className="r sub hide-sm">{when(c.lastSeenAt)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function HostDetailPage() {
  const { id } = useParams();
  const query = useHost(id);
  const isProxmox = query.data?.host.source === "proxmox";
  const proxmoxGuests = useProxmoxGuests(undefined, isProxmox);
  if (query.isPending) {
    return (
      <div className="page">
        <h1 className="sr-only">Host</h1>
        <QueryState loading error={null}>{null}</QueryState>
      </div>
    );
  }
  if (query.error) {
    if ((query.error as { status?: number }).status === 404) return <NotFound />;
    return (
      <div className="page">
        <h1 className="sr-only">Host</h1>
        <QueryState loading={false} error={query.error}>{null}</QueryState>
      </div>
    );
  }
  const { host, containers, series } = query.data;
  const status = hostStatus(host.status);
  const cpu = metric(host, "cpuPct");
  const mem = metric(host, "memPct");
  const disk = metric(host, "diskPct");
  const io = metric(host, "cpuIOWaitPct");

  return (
    <div className="page">
      <Link to="/hosts" className="back">
        <IconArrowLeft size={15} aria-hidden /> Hosts
      </Link>
      <header className="ph">
        <div className="min-w-0">
          <div className="ph-t">
            <h1 className="truncate">{host.name}</h1>
            <StatusPill status={status}>{host.status}</StatusPill>
            {host.role ? <span className="tag">{host.role}</span> : null}
            <span className="tag">{host.source || "agent"}</span>
          </div>
          <p className="ph-m">
            <span className="mono">{host.hostname || host.name}</span>
            <span>last seen {when(host.lastSeenAt)}</span>
            {host.agentVersion ? <span>agent {host.agentVersion}</span> : null}
          </p>
        </div>
        <span className="grow" />
        <div className="flex flex-wrap gap-2">
          {host.entityId ? <Link className="btn" to={`/entities/${encodeURIComponent(host.entityId)}`}>Entity page</Link> : null}
          <Link className="btn ghost" to="/alerts">Alert rules</Link>
        </div>
      </header>

      {isProxmox && (
        <ProxmoxGuestCard
          host={host}
          query={proxmoxGuests}
        />
      )}

      <dl className="stats">
        <div>
          <dt>CPU</dt>
          <dd><span className="inline-flex items-center gap-2"><Meter value={Number.isFinite(cpu) ? cpu : 0} color={cpu >= 85 ? "var(--red)" : cpu >= 70 ? "var(--amber)" : "var(--text-3)"} />{pct(cpu)}</span></dd>
        </div>
        <div>
          <dt>Memory</dt>
          <dd><span className="inline-flex items-center gap-2"><Meter value={Number.isFinite(mem) ? mem : 0} color={mem >= 85 ? "var(--red)" : mem >= 70 ? "var(--amber)" : "var(--text-3)"} />{pct(mem)}</span></dd>
        </div>
        <div>
          <dt>Disk</dt>
          <dd><span className="inline-flex items-center gap-2"><Meter value={Number.isFinite(disk) ? disk : 0} color={disk >= 85 ? "var(--red)" : disk >= 70 ? "var(--amber)" : "var(--text-3)"} />{pct(disk)}</span></dd>
        </div>
        <div>
          <dt>IO wait</dt>
          <dd>{pct(io)}</dd>
        </div>
        <div>
          <dt>Uptime</dt>
          <dd>{duration(host.uptimeSeconds)}</dd>
        </div>
        <div>
          <dt>Containers</dt>
          <dd>{containers.length}</dd>
        </div>
      </dl>

      <div className="grid2">
        <Card title="Host facts" pad={false}>
          <dl className="rows-kv m-0">
            <div><dt>OS</dt><dd>{host.os || "-"}</dd></div>
            <div><dt>Arch</dt><dd>{host.arch || "-"}</dd></div>
            <div><dt>Kernel</dt><dd className="mono">{host.kernel || "-"}</dd></div>
            <div><dt>Cores</dt><dd>{host.cores || "-"}</dd></div>
            <div><dt>Memory</dt><dd>{bytes(host.memoryBytes)}</dd></div>
            <div><dt>Region</dt><dd>{host.region || "-"}</dd></div>
            <div><dt>Labels</dt><dd className="mono">{Object.keys((host.labels as Record<string, string> | undefined) ?? {}).length ? Object.entries(host.labels as Record<string, string>).map(([k, v]) => `${k}=${v}`).join(", ") : "-"}</dd></div>
          </dl>
        </Card>
        <Card title="Collection">
          <div className="space-y-2 text-[13px]">
            <p className="sub m-0">Samples arrive over the outbound agent WebSocket. The latest snapshot feeds the Hosts cards; TSDB history below fills as samples arrive.</p>
            <p className="sub m-0">CPU and memory are gauges. Disk is the fullest mount. GPU, SMART and battery series appear only on hardware that reports them, so missing hardware stays blank.</p>
          </div>
        </Card>
      </div>

      <div className="grid2">
        <SeriesCard host={host} metricKey="cpu" title="CPU usage" unit={(v) => `${Math.round(v)}%`} points={series.cpu} />
        <SeriesCard host={host} metricKey="mem" title="Memory usage" unit={(v) => `${Math.round(v)}%`} points={series.mem} />
        <SeriesCard host={host} metricKey="io" title="CPU IO wait" unit={(v) => `${Math.round(v)}%`} points={series.io} />
        <SeriesCard host={host} metricKey="disk" title="Filesystem usage" unit={(v) => `${Math.round(v)}%`} points={series.disk} />
      </div>

      <Card title="Containers" pad={false} action={<span className="sub"><IconBrandDocker size={14} aria-hidden /> host {containers.length}</span>}>
        <ContainerTable containers={containers} />
      </Card>

      <p className="sub inline-flex items-center gap-1.5">
        <IconCpu size={14} aria-hidden /> CPU, memory and IO metrics are reported by the agent.
        <IconServer2 size={14} aria-hidden /> Host facts come from the latest heartbeat.
      </p>
    </div>
  );
}

function ProxmoxGuestCard({ host, query }: { host: Host; query: ReturnType<typeof useProxmoxGuests> }) {
  const app = useApp();
  const { toast } = app;
  const guest = query.data?.find((g) => g.hostId === host.id);
  const connsQuery = useProxmoxConnections(!!guest);
  const tasksQuery = useProxmoxTasks({ guestId: guest?.id, limit: 10 }, !!guest);
  const submit = useSubmitProxmoxGuestAction();
  const now = Date.now();
  const connName = guest ? (connsQuery.data?.find((c) => c.id === guest.connectionId)?.name ?? guest.connectionId) : "";
  const tasks = tasksQuery.data ?? [];
  const active = tasks.find((t) => isActiveTaskState(t.state));
  const available = guest?.availableActions ?? [];
  const requestKey = () => (typeof crypto !== "undefined" && "randomUUID" in crypto
    ? crypto.randomUUID()
    : `${Date.now().toString(36)}-${Math.random().toString(36).slice(2)}`);

  if (query.isPending) {
    return (
      <Card title="Proxmox LXC guest">
        <p className="sub" role="status" style={{ margin: 0 }}>Loading Proxmox guest details...</p>
      </Card>
    );
  }
  if (query.error) {
    return (
      <Card title="Proxmox LXC guest">
        <div role="alert" className="callout down" style={{ margin: 0 }}>
          {query.error instanceof Error ? query.error.message : "Could not load Proxmox guest details."}
        </div>
      </Card>
    );
  }
  if (!guest) {
    return (
      <Card title="Proxmox LXC guest">
        <p className="sub" style={{ margin: 0 }}>No Proxmox guest record is linked to this host yet.</p>
      </Card>
    );
  }

  const onAction = async (action: "start" | "shutdown" | "reboot") => {
    if (!(await app.confirm({
      title: `${actionLabel(action)} ${guest.name}?`,
      body: actionImpact(action, guest.name, guest.vmid, guest.node, connName),
      action: actionLabel(action),
      danger: action !== "start",
    }))) return;
    submit.mutate({ id: guest.id, action, requestKey: requestKey() }, {
      onSuccess: (res) => {
        const tone = taskStateTone(res.task.state) === "down" ? "down" : "up";
        toast(`${actionLabel(action)}: ${taskStateLabel(res.task.state).toLowerCase()}.`, { tone });
      },
      onError: (err) => toast(err instanceof Error ? err.message : "Could not submit the guest action.", { tone: "down" }),
    });
  };

  return (
    <Card
      title="Proxmox LXC guest"
      action={
        <span className="inline-flex items-center gap-1.5">
          <Pennant status={proxmoxGuestTone(guest.status)} size={13} />
          {proxmoxGuestLabel(guest.status)}
        </span>
      }
    >
      <dl className="stats" style={{ margin: 0 }}>
        <div><dt>VMID</dt><dd className="mono">{guest.vmid}</dd></div>
        <div><dt>Node</dt><dd className="mono">{guest.node}</dd></div>
        <div><dt>CPU</dt><dd>{cpuPercent(guest)} of {guest.cpus} cores</dd></div>
        <div><dt>Memory</dt><dd>{formatBytes(guest.memoryBytes)} / {formatBytes(guest.maxMemoryBytes)}</dd></div>
        <div><dt>Swap</dt><dd>{formatBytes(guest.swapBytes)} / {formatBytes(guest.maxSwapBytes)}</dd></div>
        <div><dt>Disk ({guest.diskScope || "rootfs"})</dt><dd>{formatBytes(guest.diskBytes)} / {formatBytes(guest.maxDiskBytes)} ({ratioPercent(guest.diskBytes, guest.maxDiskBytes)})</dd></div>
        <div><dt>Network</dt><dd>in {formatRate(guest.netInRate)} · out {formatRate(guest.netOutRate)}</dd></div>
        <div><dt>Disk I/O</dt><dd>read {formatRate(guest.diskReadRate)} · write {formatRate(guest.diskWriteRate)}</dd></div>
        <div><dt>Freshness</dt><dd>{freshnessLabel(guest.lastSampleAt, now)}</dd></div>
        <div><dt>Uptime</dt><dd>{duration(guest.uptimeSeconds)}</dd></div>
      </dl>

      <div style={{ marginTop: 14, display: "grid", gap: 8 }}>
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          <h3 className="sub" style={{ margin: 0 }}>Power actions</h3>
          {available.length === 0 ? (
            <span className="sub">Power actions are not enabled for this guest.</span>
          ) : available.map((action) => (
            <button
              key={action}
              type="button"
              className={`btn sm ${action === "start" ? "pri" : ""}`}
              disabled={submit.isPending || !!active}
              onClick={() => void onAction(action as "start" | "shutdown" | "reboot")}
            >
              {actionLabel(action)}
            </button>
          ))}
        </div>
        {available.length > 0 && !active && !submit.isPending && (
          <p className="sub" style={{ margin: 0 }}>
            Actions use the separate action credential and wait for the Proxmox task outcome.
          </p>
        )}
        {active && (
          <p className="sub" role="status" style={{ margin: 0 }}>
            {actionLabel(active.action)} task is {taskStateLabel(active.state).toLowerCase()}. Waiting for Proxmox to report the outcome.
          </p>
        )}
        {submit.error && (
          <p role="alert" className="callout down" style={{ margin: 0 }}>
            {submit.error instanceof Error ? submit.error.message : "Could not submit the guest action."}
          </p>
        )}
      </div>

      {tasks.length > 0 && (
        <div style={{ marginTop: 14, display: "grid", gap: 6 }}>
          <h3 className="sub" style={{ margin: 0 }}>Recent actions</h3>
          {tasks.slice(0, 5).map((t) => (
            <div
              key={t.id}
              role="group"
              aria-label={`${actionLabel(t.action)} ${taskStateLabel(t.state)}`}
              style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 12px", borderRadius: 8, background: "var(--raise-2)" }}
            >
              <Pennant status={taskStateTone(t.state)} size={12} />
              <span>{actionLabel(t.action)}</span>
              <span className="pill">{taskStateLabel(t.state)}</span>
              <span className="sub">{sanitizeText(t.actorEmail || t.actorId, 80)}</span>
              <span className="sub" style={{ marginLeft: "auto" }}>{when(t.createdAt)}</span>
              {t.outcome && (
                <span className="sub" style={{ flexBasis: "100%", color: t.state === "unknown" ? "var(--amber)" : undefined }}>
                  {sanitizeText(t.outcome, 320)}
                </span>
              )}
            </div>
          ))}
        </div>
      )}
      {tasksQuery.error && (
        <div role="alert" className="callout down" style={{ marginTop: 10 }}>
          {tasksQuery.error instanceof Error ? tasksQuery.error.message : "Could not load Proxmox action history."}
        </div>
      )}
    </Card>
  );
}

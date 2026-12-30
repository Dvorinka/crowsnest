import { IconArrowLeft, IconBrandDocker } from "@tabler/icons-react";
import { Link, useParams } from "react-router";

import { useHost, useProxmoxConnections, useProxmoxGuests, useProxmoxTasks, useSubmitProxmoxGuestAction, type Host, type HostContainer } from "@/api/hooks";
import { AreaChart } from "@/components/charts";
import { QueryState } from "@/components/query-state";
import { Card, Meter, Pennant, StatusPill, type Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { minutesOf } from "@/components/pennant/lib";
import { NotFound } from "@/pages/not-found";
import { useTranslate } from "@/lib/i18n";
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
const when = (iso: string | null | undefined, locale = "en") => (iso ? new Date(iso).toLocaleString(locale, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false }) : "-");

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
  const { t } = useTranslate();
  const list = points ?? [];
  const values = list.map((p) => (p.value == null ? Number.NaN : p.value));
  const hasData = values.some((v) => Number.isFinite(v));
  return (
    <Card title={title} action={<span className="sub">{t("hostDetail.seriesSub")}</span>}>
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
        <p className="empty-line">{t("hostDetail.waitingHistory", { metric: metricKey })}</p>
      )}
    </Card>
  );
}

function ContainerTable({ containers }: { containers: HostContainer[] }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  if (containers.length === 0) return <p className="empty-line">{t("hostDetail.noContainers")}</p>;
  return (
    <div className="tw">
      <table className="t">
        <thead>
          <tr>
            <th scope="col">{t("hostDetail.colContainer")}</th>
            <th scope="col">{t("hostDetail.colState")}</th>
            <th scope="col" className="r">{t("daily.cpu")}</th>
            <th scope="col" className="r hide-sm">{t("daily.memory")}</th>
            <th scope="col" className="r hide-sm">{t("hostDetail.colRestarts")}</th>
            <th scope="col" className="hide-sm">{t("hostDetail.colImage")}</th>
            <th scope="col" className="r hide-sm">{t("hostDetail.colLastSeen")}</th>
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
              <td className="r sub hide-sm">{when(c.lastSeenAt, locale)}</td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

export function HostDetailPage() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const { id } = useParams();
  const query = useHost(id);
  const isProxmox = query.data?.host.source === "proxmox";
  const proxmoxGuests = useProxmoxGuests(undefined, isProxmox);
  if (query.isPending) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("hostDetail.host")}</h1>
        <QueryState loading error={null}>{null}</QueryState>
      </div>
    );
  }
  if (query.error) {
    if ((query.error as { status?: number }).status === 404) return <NotFound />;
    return (
      <div className="page">
        <h1 className="sr-only">{t("hostDetail.host")}</h1>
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
  const facts = [
    [t("hostDetail.os"), host.os], [t("hostDetail.arch"), host.arch], [t("hostDetail.kernel"), host.kernel],
    [t("hostDetail.cores"), host.cores || ""], [t("daily.memory"), host.memoryBytes ? bytes(host.memoryBytes) : ""],
    [t("hostDetail.region"), host.region], [t("hostDetail.labels"), Object.entries(host.labels ?? {}).map(([key, value]) => key + "=" + value).join(", ")],
  ].filter(([, value]) => value);

  return (
    <div className="page">
      <Link to="/hosts" className="back">
        <IconArrowLeft size={15} aria-hidden /> {t("nav.hosts")}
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
            {host.lastSeenAt && <span>{t("hostDetail.lastSeen", { time: when(host.lastSeenAt, locale) })}</span>}
            {host.agentVersion ? <span>{t("hostDetail.agentVersion", { version: host.agentVersion })}</span> : null}
          </p>
        </div>
        <span className="grow" />
        <div className="flex flex-wrap gap-2">
          {host.entityId ? <Link className="btn" to={`/entities/${encodeURIComponent(host.entityId)}`}>{t("hostDetail.entityPage")}</Link> : null}
          <Link className="btn ghost" to="/alerts">{t("hostDetail.alertRules")}</Link>
        </div>
      </header>

      {isProxmox && (
        <ProxmoxGuestCard
          host={host}
          query={proxmoxGuests}
        />
      )}

      <dl className="stats">
        {Object.entries({ [t("daily.cpu")]: cpu, [t("daily.memory")]: mem, [t("daily.disk")]: disk, [t("hostDetail.ioWait")]: io }).map(([label, value]) =>
          Number.isFinite(value) && <div key={label}>
            <dt>{label}</dt>
            <dd><span className="inline-flex items-center gap-2"><Meter value={value}
              color={value >= 85 ? "var(--red)" : value >= 75 ? "var(--amber)" : "var(--text-3)"} />{pct(value)}</span></dd>
          </div>)}
        {host.uptimeSeconds > 0 && <div><dt>{t("hostDetail.uptime")}</dt><dd>{duration(host.uptimeSeconds)}</dd></div>}
        {!isProxmox && <div><dt>{t("daily.containers")}</dt><dd>{containers.length}</dd></div>}
      </dl>
      {facts.length > 0 && <Card title={t("hostDetail.hostFacts")} pad={false}>
        <dl className="rows-kv m-0">
          {facts.map(([label, value]) => <div key={label}><dt>{label}</dt><dd className="break-all">{value}</dd></div>)}
        </dl>
      </Card>}

      <div className="grid2">
        <SeriesCard host={host} metricKey="cpu" title={t("hostDetail.cpuUsage")} unit={(v) => `${Math.round(v)}%`} points={series.cpu} />
        <SeriesCard host={host} metricKey="mem" title={t("hostDetail.memoryUsage")} unit={(v) => `${Math.round(v)}%`} points={series.mem} />
        {!isProxmox && <SeriesCard host={host} metricKey="io" title={t("hostDetail.cpuIoWait")} unit={(v) => `${Math.round(v)}%`} points={series.io} />}
        <SeriesCard host={host} metricKey="disk" title={t("hostDetail.filesystemUsage")} unit={(v) => `${Math.round(v)}%`} points={series.disk} />
      </div>

      {!isProxmox && <Card title={t("daily.containers")} pad={false} action={<span className="sub"><IconBrandDocker size={14} aria-hidden /> {t("hostDetail.hostCount", { count: containers.length })}</span>}>
        <ContainerTable containers={containers} />
      </Card>}
    </div>
  );
}

function ProxmoxGuestCard({ host, query }: { host: Host; query: ReturnType<typeof useProxmoxGuests> }) {
  const app = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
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
      <Card title={t("hostDetail.proxmoxGuest")}>
        <p className="sub" role="status" style={{ margin: 0 }}>{t("hostDetail.loadingGuest")}</p>
      </Card>
    );
  }
  if (query.error) {
    return (
      <Card title={t("hostDetail.proxmoxGuest")}>
        <div role="alert" className="callout down" style={{ margin: 0 }}>
          {query.error instanceof Error ? query.error.message : t("hostDetail.loadGuestError")}
        </div>
      </Card>
    );
  }
  if (!guest) {
    return (
      <Card title={t("hostDetail.proxmoxGuest")}>
        <p className="sub" style={{ margin: 0 }}>{t("hostDetail.noGuest")}</p>
      </Card>
    );
  }

  const onAction = async (action: "start" | "shutdown" | "reboot") => {
    if (!(await app.confirm({
      title: t("hostDetail.actionConfirm", { action: actionLabel(action, t), name: guest.name }),
      body: actionImpact(action, guest.name, guest.vmid, guest.node, connName, t),
      action: actionLabel(action, t),
      danger: action !== "start",
    }))) return;
    submit.mutate({ id: guest.id, action, requestKey: requestKey() }, {
      onSuccess: (res) => {
        const tone = taskStateTone(res.task.state) === "down" ? "down" : "up";
        toast(t("hostDetail.actionResult", { action: actionLabel(action, t), state: taskStateLabel(res.task.state, t).toLowerCase() }), { tone });
      },
      onError: (err) => toast(err instanceof Error ? err.message : t("hostDetail.submitActionError"), { tone: "down" }),
    });
  };

  return (
    <Card
      title={t("hostDetail.proxmoxGuest")}
      action={
        <span className="inline-flex items-center gap-1.5">
          <Pennant status={proxmoxGuestTone(guest.status)} size={13} />
          {proxmoxGuestLabel(guest.status, t)}
        </span>
      }
    >
      <dl className="stats" style={{ margin: 0 }}>
        <div><dt>{t("hostDetail.vmid")}</dt><dd className="mono">{guest.vmid}</dd></div>
        <div><dt>{t("hostDetail.node")}</dt><dd className="mono">{guest.node}</dd></div>
        <div><dt>{t("daily.cpu")}</dt><dd>{t("hostDetail.cpuOfCores", { cpu: cpuPercent(guest), cores: guest.cpus })}</dd></div>
        <div><dt>{t("daily.memory")}</dt><dd>{formatBytes(guest.memoryBytes)} / {formatBytes(guest.maxMemoryBytes)}</dd></div>
        <div><dt>{t("hostDetail.swap")}</dt><dd>{formatBytes(guest.swapBytes)} / {formatBytes(guest.maxSwapBytes)}</dd></div>
        <div><dt>{t("hostDetail.diskScope", { scope: guest.diskScope || "rootfs" })}</dt><dd>{formatBytes(guest.diskBytes)} / {formatBytes(guest.maxDiskBytes)} ({ratioPercent(guest.diskBytes, guest.maxDiskBytes)})</dd></div>
        <div><dt>{t("hostDetail.network")}</dt><dd>{t("hostDetail.netInOut", { in: formatRate(guest.netInRate), out: formatRate(guest.netOutRate) })}</dd></div>
        <div><dt>{t("hostDetail.diskIo")}</dt><dd>{t("hostDetail.diskReadWrite", { read: formatRate(guest.diskReadRate), write: formatRate(guest.diskWriteRate) })}</dd></div>
        <div><dt>{t("hostDetail.freshness")}</dt><dd>{freshnessLabel(guest.lastSampleAt, now, t)}</dd></div>
        <div><dt>{t("hostDetail.uptime")}</dt><dd>{duration(guest.uptimeSeconds)}</dd></div>
      </dl>

      <div style={{ marginTop: 14, display: "grid", gap: 8 }}>
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          <h3 className="sub" style={{ margin: 0 }}>{t("hostDetail.powerActions")}</h3>
          {available.length === 0 ? (
            <span className="sub">{t("hostDetail.powerDisabled")}</span>
          ) : available.map((action) => (
            <button
              key={action}
              type="button"
              className={`btn sm ${action === "start" ? "pri" : ""}`}
              disabled={submit.isPending || !!active}
              onClick={() => void onAction(action as "start" | "shutdown" | "reboot")}
            >
              {actionLabel(action, t)}
            </button>
          ))}
        </div>
        {available.length > 0 && !active && !submit.isPending && (
          <p className="sub" style={{ margin: 0 }}>
            {t("hostDetail.actionsDesc")}
          </p>
        )}
        {active && (
          <p className="sub" role="status" style={{ margin: 0 }}>
            {t("hostDetail.taskProgress", { action: actionLabel(active.action, t), state: taskStateLabel(active.state, t).toLowerCase() })}
          </p>
        )}
        {submit.error && (
          <p role="alert" className="callout down" style={{ margin: 0 }}>
            {submit.error instanceof Error ? submit.error.message : t("hostDetail.submitActionError")}
          </p>
        )}
      </div>

      {tasks.length > 0 && (
        <div style={{ marginTop: 14, display: "grid", gap: 6 }}>
          <h3 className="sub" style={{ margin: 0 }}>{t("hostDetail.recentActions")}</h3>
          {tasks.slice(0, 5).map((task) => (
            <div
              key={task.id}
              role="group"
              aria-label={t("hostDetail.actionAria", { action: actionLabel(task.action, t), state: taskStateLabel(task.state, t) })}
              style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 12px", borderRadius: 8, background: "var(--raise-2)" }}
            >
              <Pennant status={taskStateTone(task.state)} size={12} />
              <span>{actionLabel(task.action, t)}</span>
              <span className="pill">{taskStateLabel(task.state, t)}</span>
              <span className="sub">{sanitizeText(task.actorEmail || task.actorId, 80)}</span>
              <span className="sub" style={{ marginLeft: "auto" }}>{when(task.createdAt, locale)}</span>
              {task.outcome && (
                <span className="sub" style={{ flexBasis: "100%", color: task.state === "unknown" ? "var(--amber)" : undefined }}>
                  {sanitizeText(task.outcome, 320)}
                </span>
              )}
            </div>
          ))}
        </div>
      )}
      {tasksQuery.error && (
        <div role="alert" className="callout down" style={{ marginTop: 10 }}>
          {tasksQuery.error instanceof Error ? tasksQuery.error.message : t("hostDetail.loadActionHistoryError")}
        </div>
      )}
    </Card>
  );
}

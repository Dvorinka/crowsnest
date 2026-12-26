import { IconArrowLeft, IconGitCommit, IconLink, IconPlus } from "@tabler/icons-react";
import { useState, type ReactNode } from "react";
import { Link, useParams } from "react-router";

import {
  useCreateChangeEvent,
  useDomain,
  useEntity,
  useHost,
  useHostContainers,
  useHosts,
  useMonitor,
  type EntityRecord,
} from "@/api/hooks";
import { AreaChart, type AreaMarker } from "@/components/charts";
import { QueryState } from "@/components/query-state";
import { Card, StatusPill, type Status } from "@/components/pennant/kit";
import { hm, minutesOf } from "@/components/pennant/lib";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { NotFound } from "@/pages/not-found";

function when(iso: string) {
  const m = minutesOf(iso);
  if (Math.floor(m / 1440) === 0) return hm(m);
  return new Date(iso).toLocaleString("en", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

function MarkDeployDialog({ entityId, open, onOpenChange }: { entityId: string; open: boolean; onOpenChange: (o: boolean) => void }) {
  const { toast } = useApp();
  const create = useCreateChangeEvent();
  const [version, setVersion] = useState("");
  const [title, setTitle] = useState("");
  const [environment, setEnvironment] = useState("production");
  const submit = async () => {
    const cleanTitle = title.trim() || (version.trim() ? `Deploy ${version.trim()}` : "");
    if (!cleanTitle) return;
    await create.mutateAsync({
      entityId,
      kind: "deploy",
      title: cleanTitle,
      version: version.trim() || undefined,
      environment: environment.trim() || undefined,
    });
    toast("Deploy marker recorded", { tone: "up" });
    setVersion("");
    setTitle("");
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Mark deploy</DialogTitle>
          <DialogDescription>Record a deploy event attached to this entity. It appears on time charts.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">
            Version
            <Input value={version} onChange={(e) => setVersion(e.target.value)} placeholder="v1.2.3" className="font-mono" />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            Title (optional)
            <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Roll out connection pool fix" />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            Environment
            <Input value={environment} onChange={(e) => setEnvironment(e.target.value)} placeholder="production" className="font-mono" />
          </label>
          {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button disabled={(!title.trim() && !version.trim()) || create.isPending} onClick={() => void submit()}>
            {create.isPending ? "Saving" : "Record deploy"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}


function bytes(v: number | null | undefined) {
  if (v == null || !Number.isFinite(v)) return "-";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let n = v;
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return `${n >= 10 || i === 0 ? Math.round(n) : n.toFixed(1)} ${units[i]}`;
}

const monitorStatus: Record<string, Status> = { up: "up", degraded: "warn", down: "down", paused: "off" };
const domainStatus: Record<string, Status> = { healthy: "up", soon: "warn", critical: "down", expired: "down", unverified: "off", unknown: "off" };
const hostStatus: Record<string, Status> = { up: "up", warn: "warn", down: "down", off: "off", pending: "off" };

function SignalRows({ rows }: { rows: { label: string; value: ReactNode }[] }) {
  return (
    <dl className="rows-kv m-0">
      {rows.map((r) => (
        <div key={r.label}>
          <dt>{r.label}</dt>
          <dd>{r.value}</dd>
        </div>
      ))}
    </dl>
  );
}

/** Live signals known for this entity kind: check state and uptime, domain health,
 *  host metrics or container stats. Unknown kinds show only their links and attrs. */
function EntitySignals({ entity }: { entity: EntityRecord }) {
  const attrs = (entity.attrs ?? {}) as Record<string, unknown>;
  const monitorQ = useMonitor(entity.key, entity.kind === "monitor");
  const domainQ = useDomain(entity.key, entity.kind === "domain");
  const hostsQ = useHosts(entity.kind === "host" || entity.kind === "container");
  const host = hostsQ.data?.find((h) => h.entityId === entity.id || h.name === entity.key);
  const hostId = entity.kind === "container" ? (typeof attrs.hostId === "string" ? attrs.hostId : host?.id) : host?.id;
  const containersQ = useHostContainers(hostId, (entity.kind === "host" || entity.kind === "container") && !!hostId);
  const container = containersQ.data?.find((c) => c.entityId === entity.id || c.containerId === entity.key || c.id === entity.key);

  if (entity.kind === "monitor") {
    const m = monitorQ.data?.monitor;
    const open = (monitorQ.data?.incidents ?? []).filter((i) => i.state === "open");
    const latest = monitorQ.data?.results?.[0];
    const rows: { label: string; value: ReactNode }[] = [];
    if (m) {
      rows.push(
        { label: "Check status", value: <StatusPill status={monitorStatus[m.status] ?? "off"}>{m.status}</StatusPill> },
        { label: "Target", value: <span className="mono">{m.target}</span> },
        { label: "Interval", value: `${m.intervalSeconds}s, ${m.retries} ${m.retries === 1 ? "retry" : "retries"}` },
        { label: "Last check", value: m.lastCheckAt ? when(m.lastCheckAt) : "never" },
        { label: "Latest result", value: latest ? `${latest.status}${latest.latencyMs != null ? `, ${Math.round(latest.latencyMs)} ms` : ""}${latest.error ? `: ${latest.error}` : ""}` : "no check results yet" },
        { label: "Average response", value: m.avgMs != null ? `${Math.round(m.avgMs)} ms` : "-" },
        { label: "Uptime 24 h / 30 d", value: `${m.uptime?.d1 != null ? `${m.uptime.d1.toFixed(2)}%` : "-"} / ${m.uptime?.d30 != null ? `${m.uptime.d30.toFixed(2)}%` : "-"}` },
        { label: "Open incidents", value: open.length ? open.map((i) => i.title).join(", ") : "none" },
      );
    }
    return (
      <Card title="Signals">
        {monitorQ.isPending ? <p className="sub m-0">Loading check signals...</p> : monitorQ.error ? <p role="alert" className="sub m-0 text-danger-foreground">Could not load check signals: {monitorQ.error.message}</p> : rows.length ? <SignalRows rows={rows} /> : <p className="sub m-0">No live signals for this check yet.</p>}
      </Card>
    );
  }
  if (entity.kind === "domain") {
    const d = domainQ.data;
    const rows: { label: string; value: ReactNode }[] = [];
    if (d) {
      rows.push(
        { label: "Health", value: <StatusPill status={domainStatus[d.health] ?? "off"}>{d.health}</StatusPill> },
        { label: "Domain expiry", value: d.expiry ? when(d.expiry) : "-" },
        { label: "Certificate expiry", value: d.certExpiry ? when(d.certExpiry) : "-" },
        { label: "Registrar / DNS / hosting", value: [d.providers.registrar, d.providers.dns, d.providers.hosting].map((v) => v ?? "-").join(" / ") },
        { label: "Snapshots", value: Object.entries(d.snapshots).map(([section, s]) => `${section}: ${s.state}`).join(", ") || "none" },
        { label: "Tracked checks", value: String(d.monitors.length) },
        { label: "Confirmed changes", value: String(d.changes.length) },
      );
    }
    return (
      <Card title="Signals">
        {domainQ.isPending ? <p className="sub m-0">Loading domain signals...</p> : domainQ.error ? <p role="alert" className="sub m-0 text-danger-foreground">Could not load domain signals: {domainQ.error.message}</p> : rows.length ? <SignalRows rows={rows} /> : <p className="sub m-0">No live signals for this domain yet.</p>}
      </Card>
    );
  }
  if (entity.kind === "host") {
    const m = host?.latestMetrics;
    const rows: { label: string; value: ReactNode }[] = [];
    if (host) {
      rows.push(
        { label: "Host status", value: <StatusPill status={hostStatus[host.status] ?? "off"}>{host.status}</StatusPill> },
        { label: "Last seen", value: host.lastSeenAt ? when(host.lastSeenAt) : "never" },
        { label: "System", value: [host.os, host.arch, host.kernel].filter(Boolean).join(" ") || "-" },
        { label: "CPU", value: `${host.cores} cores${m?.cpuPct != null ? `, ${m.cpuPct.toFixed(1)}% used` : ""}${m?.cpuIOWaitPct != null ? `, ${m.cpuIOWaitPct.toFixed(1)}% IO wait` : ""}${m?.cpuStealPct != null ? `, ${m.cpuStealPct.toFixed(1)}% steal` : ""}` },
        { label: "Memory", value: `${bytes(m?.memUsedBytes)} / ${bytes(m?.memTotalBytes ?? host.memoryBytes)}${m?.memPct != null ? ` (${m.memPct.toFixed(1)}%)` : ""}${m?.swapPct != null ? `, swap ${m.swapPct.toFixed(1)}%` : ""}` },
        { label: "Disk", value: m?.diskPct != null ? `${m.diskPct.toFixed(1)}% used` : "-" },
        { label: "Load 1 / 5 / 15", value: m?.load1 != null ? `${m.load1.toFixed(2)} / ${m.load5?.toFixed(2) ?? "-"} / ${m.load15?.toFixed(2) ?? "-"}` : "-" },
        { label: "Network in / out", value: m?.netRxBPS != null || m?.netTxBPS != null ? `${bytes(m?.netRxBPS)}/s in, ${bytes(m?.netTxBPS)}/s out` : "-" },
        { label: "Agent / region", value: [host.agentVersion, host.region].filter(Boolean).join(", ") || "-" },
        { label: "Containers", value: containersQ.data ? `${containersQ.data.length} reporting` : `${host.containerCount} reported` },
      );
    }
    return (
      <Card title="Signals">
        {hostsQ.isPending ? <p className="sub m-0">Loading host signals...</p> : hostsQ.error ? <p role="alert" className="sub m-0 text-danger-foreground">Could not load host signals: {hostsQ.error.message}</p> : rows.length ? <SignalRows rows={rows} /> : <p className="sub m-0">This host entity has no matching host record yet.</p>}
      </Card>
    );
  }
  if (entity.kind === "container") {
    const rows: { label: string; value: ReactNode }[] = [];
    if (container) {
      rows.push(
        { label: "Container state", value: `${container.state}${container.health ? `, ${container.health}` : ""}` },
        { label: "Host", value: container.hostName ?? container.hostId },
        { label: "Image / runtime", value: `${container.image || "-"} (${container.runtime || "-"})` },
        { label: "CPU", value: `${container.cpuPercent.toFixed(1)}%` },
        { label: "Memory", value: `${bytes(container.memoryBytes)} / ${bytes(container.memoryLimitBytes)}` },
        { label: "Restarts", value: String(container.restarts) },
        { label: "Last seen", value: when(container.lastSeenAt) },
      );
    }
    return (
      <Card title="Signals">
        {containersQ.isPending ? <p className="sub m-0">Loading container signals...</p> : containersQ.error ? <p role="alert" className="sub m-0 text-danger-foreground">Could not load container signals: {containersQ.error.message}</p> : rows.length ? <SignalRows rows={rows} /> : <p className="sub m-0">No live container sample for this entity yet.</p>}
      </Card>
    );
  }
  return null;
}

function changeMarkers(changes: EntityDetailChange[], t0: number, step: number, count: number): AreaMarker[] {
  return changes
    .map((c) => {
      const at = minutesOf(c.occurredAt);
      if (!Number.isFinite(at)) return null;
      const i = Math.round((at - t0) / step);
      if (i < 0 || i >= count) return null;
      return { i, label: c.version ? `${c.kind} ${c.version}` : c.title };
    })
    .filter((m): m is AreaMarker => m !== null)
    .sort((a, b) => a.i - b.i)
    .slice(0, 12);
}

type EntityDetailChange = { occurredAt: string; kind: string; title: string; version?: string | null };

function hostSeriesValues(points: { timestamp: number; value: number | null }[] | undefined, t0: number, step: number, count: number): number[] {
  const out = new Array<number>(count).fill(Number.NaN);
  for (const point of points ?? []) {
    const seconds = point.timestamp > 1e12 ? point.timestamp / 1000 : point.timestamp;
    const min = new Date(seconds * 1000).getHours() * 60 + new Date(seconds * 1000).getMinutes();
    const i = Math.round((min - t0) / step);
    if (i >= 0 && i < count && point.value != null && Number.isFinite(point.value)) out[i] = point.value;
  }
  return out;
}

function EntityTimeline({ entity, changes }: { entity: EntityRecord; changes: EntityDetailChange[] }) {
  const attrs = (entity.attrs ?? {}) as Record<string, unknown>;
  const monitorQ = useMonitor(entity.key, entity.kind === "monitor");
  const hostsQ = useHosts(entity.kind === "host" || entity.kind === "container");
  const host = hostsQ.data?.find((h) => h.entityId === entity.id || h.name === entity.key);
  const hostDetailQ = useHost(host?.id, entity.kind === "host" && !!host?.id);
  const domainQ = useDomain(entity.key, entity.kind === "domain");
  const domainChanges = (domainQ.data?.changes ?? []).map((c) => ({
    occurredAt: c.confirmedAt,
    kind: c.section,
    title: `${c.section} ${c.path}`,
    version: null,
  }));
  const allChanges: EntityDetailChange[] = [...changes, ...domainChanges];
  const now = new Date();
  const nowMin = now.getHours() * 60 + now.getMinutes() + now.getSeconds() / 60;
  const step = 15;
  const monitor = monitorQ.data?.monitor;
  const latency = (monitor?.latency ?? []).filter((v) => Number.isFinite(v));
  const getValue = (key: string) => {
    const series = hostDetailQ.data?.series?.[key] ?? [];
    const count = 288;
    const hStep = 5;
    const h0 = nowMin - (count - 1) * hStep;
    return { values: hostSeriesValues(series, h0, hStep, count), t0: h0, step: hStep, count };
  };

  if (entity.kind === "monitor" && latency.length > 1) {
    const t0 = nowMin - (latency.length - 1) * step;
    const markers = changeMarkers(allChanges, t0, step, latency.length);
    return (
      <Card title="Timeline" sub="Response time over the last 24 hours with deploy and configuration markers on the shared time axis.">
        <AreaChart
          values={latency}
          t0={t0}
          step={step}
          unit={(v) => `${Math.round(v)} ms`}
          label="Response time"
          markers={markers}
          floor={0}
          h={160}
          status={monitor?.status === "down" ? "down" : monitor?.status === "degraded" ? "warn" : "up"}
        />
      </Card>
    );
  }
  if (entity.kind === "host" && hostDetailQ.data) {
    const metrics: { key: string; label: string; unit: (v: number) => string }[] = [
      { key: "cpu", label: "CPU used", unit: (v) => `${v.toFixed(1)}%` },
      { key: "mem", label: "Memory used", unit: (v) => `${v.toFixed(1)}%` },
      { key: "io", label: "IO wait", unit: (v) => `${v.toFixed(1)}%` },
      { key: "disk", label: "Disk used", unit: (v) => `${v.toFixed(1)}%` },
    ];
    const rendered = metrics.map((m) => ({ ...m, ...getValue(m.key) })).filter((m) => m.values.some((v) => Number.isFinite(v)));
    if (rendered.length) {
      const base = rendered[0]!;
      const markers = changeMarkers(allChanges, base.t0, base.step, base.count);
      return (
        <Card title="Timeline" sub="Host metrics on one shared time axis. Every chart carries the same deploy and configuration markers.">
          <div className="grid gap-4 [grid-template-columns:repeat(auto-fit,minmax(280px,1fr))]">
            {rendered.map((m) => (
              <div key={m.key}>
                <div className="mb-1 text-[13px] font-medium">{m.label}</div>
                <AreaChart values={m.values} t0={m.t0} step={m.step} unit={m.unit} label={m.label} markers={markers} floor={0} h={130} />
              </div>
            ))}
          </div>
        </Card>
      );
    }
  }
  if (entity.kind === "domain" && domainQ.data) {
    const marks = changeMarkers(allChanges, nowMin - 6 * 60, 5, 73);
    return (
      <Card title="Timeline" sub="Configuration and DNS change markers for this domain on the shared clock.">
        {marks.length === 0 ? (
          <p className="sub m-0">No confirmed domain changes in the last six hours.</p>
        ) : (
          <ol className="rows m-0">
            {marks.map((m, i) => (
              <li key={`${m.i}-${i}`} className="row" style={{ cursor: "default" }}>
                <span className="row-ico"><IconGitCommit size={14} /></span>
                <span className="row-t">{m.label}</span>
              </li>
            ))}
          </ol>
        )}
      </Card>
    );
  }
  void attrs;
  return null;
}

/** Entity detail: every known link, signal and recorded change event for one tracked entity. */
export function EntityDetailPage() {
  const { id } = useParams();
  const q = useEntity(id);
  const [markOpen, setMarkOpen] = useState(false);

  if (q.isPending) {
    return (
      <div className="page">
        <h1 className="sr-only">Entity</h1>
        <QueryState loading error={null}>{null}</QueryState>
      </div>
    );
  }
  if (q.error) {
    if ((q.error as { status?: number }).status === 404) return <NotFound />;
    return (
      <div className="page">
        <h1 className="sr-only">Entity</h1>
        <QueryState loading={false} error={q.error}>{null}</QueryState>
      </div>
    );
  }
  const { entity, links, changes } = q.data;
  const attrs = Object.entries(entity.attrs ?? {});
  const domainName = entity.kind === "domain" ? entity.key : null;
  const monitorId = entity.kind === "monitor" ? entity.key : null;

  return (
    <div className="page">
      <Link to="/entities" className="back">
        <IconArrowLeft size={15} aria-hidden /> Entities
      </Link>
      <header className="ph">
        <div className="min-w-0">
          <div className="ph-t">
            <h1 className="truncate">{entity.name}</h1>
            <span className="tag">{entity.kind}</span>
          </div>
          <p className="ph-m">
            <span className="mono">{entity.key}</span>
            <span>first seen {when(entity.firstSeenAt)}, last seen {when(entity.lastSeenAt)}</span>
          </p>
        </div>
        <span className="grow" />
        <div className="flex flex-wrap gap-2">
          {domainName && <Link className="btn" to={`/domains/${encodeURIComponent(domainName)}`}>Open domain</Link>}
          {monitorId && <Link className="btn" to={`/monitors/${encodeURIComponent(monitorId)}`}>Open check</Link>}
          {(entity.kind === "host" || entity.kind === "container") && <Link className="btn" to="/hosts">Open hosts</Link>}
          <Button onClick={() => setMarkOpen(true)}>
            <IconPlus size={15} /> Mark deploy
          </Button>
        </div>
      </header>

      <EntitySignals entity={entity} />
      <EntityTimeline entity={entity} changes={changes} />

      <div className="grid2">
        <Card title="Change events" pad={false}>
          {changes.length === 0 ? (
            <p className="empty-line">No change events recorded for this entity yet.</p>
          ) : (
            <ul className="rows">
              {changes.map((c) => (
                <li key={c.id} className="row" style={{ cursor: "default" }}>
                  <span className="row-ico">
                    <IconGitCommit size={14} />
                  </span>
                  <span style={{ minWidth: 0 }}>
                    <span className="row-t">{c.title}</span>
                    <span className="sub">
                      {c.kind}
                      {c.version ? `, ${c.version}` : ""}
                      {c.environment ? `, ${c.environment}` : ""}
                    </span>
                  </span>
                  <span className="row-time">{when(c.occurredAt)}</span>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <div className="stack">
          <Card title="Links" pad={false}>
            {links.length === 0 ? (
              <p className="empty-line">No linked entities yet.</p>
            ) : (
              <ul className="rows">
                {links.map((l) => {
                  const outgoing = l.fromId === entity.id;
                  const peerId = outgoing ? l.toId : l.fromId;
                  const peerName = outgoing ? l.toName || l.toId : l.fromName || l.fromId;
                  const peerKind = outgoing ? l.toKind : l.fromKind;
                  return (
                    <li key={`${l.fromId}:${l.toId}:${l.kind}`}>
                      <Link to={`/entities/${encodeURIComponent(peerId)}`} className="row">
                        <span className="row-ico">
                          <IconLink size={14} />
                        </span>
                        <span style={{ minWidth: 0 }}>
                          <span className="row-t">{peerName}</span>
                          <span className="sub">
                            {outgoing ? l.kind : `${l.kind} (incoming)`}
                            {peerKind ? `, ${peerKind}` : ""}
                          </span>
                        </span>
                      </Link>
                    </li>
                  );
                })}
              </ul>
            )}
          </Card>

          <Card title="Attributes">
            {attrs.length === 0 ? (
              <p className="sub" style={{ margin: 0 }}>No attributes recorded.</p>
            ) : (
              <dl className="rows-kv m-0">
                {attrs.map(([k, v]) => (
                  <div key={k}>
                    <dt className="mono">{k}</dt>
                    <dd className="mono">{typeof v === "string" ? v : JSON.stringify(v)}</dd>
                  </div>
                ))}
              </dl>
            )}
          </Card>
        </div>
      </div>

      <MarkDeployDialog entityId={entity.id} open={markOpen} onOpenChange={setMarkOpen} />
    </div>
  );
}

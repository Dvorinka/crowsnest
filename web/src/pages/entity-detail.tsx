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
import { useTranslate } from "@/lib/i18n";
import { NotFound } from "@/pages/not-found";

function when(iso: string, locale = "en") {
  const m = minutesOf(iso);
  if (Math.floor(m / 1440) === 0) return hm(m);
  return new Date(iso).toLocaleString(locale, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

function MarkDeployDialog({ entityId, open, onOpenChange }: { entityId: string; open: boolean; onOpenChange: (o: boolean) => void }) {
  const { toast } = useApp();
  const { t } = useTranslate();
  const create = useCreateChangeEvent();
  const [version, setVersion] = useState("");
  const [title, setTitle] = useState("");
  const [environment, setEnvironment] = useState("production");
  const submit = async () => {
    const cleanTitle = title.trim() || (version.trim() ? t("entities.deployTitle", { version: version.trim() }) : "");
    if (!cleanTitle) return;
    await create.mutateAsync({
      entityId,
      kind: "deploy",
      title: cleanTitle,
      version: version.trim() || undefined,
      environment: environment.trim() || undefined,
    });
    toast(t("entities.deployRecorded"), { tone: "up" });
    setVersion("");
    setTitle("");
    onOpenChange(false);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("entities.markDeploy")}</DialogTitle>
          <DialogDescription>{t("entities.markDeployDesc")}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("entities.version")}
            <Input value={version} onChange={(e) => setVersion(e.target.value)} placeholder="v1.2.3" className="font-mono" />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("entities.titleOptional")}
            <Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t("entities.deployTitlePlaceholder")} />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("entities.environment")}
            <Input value={environment} onChange={(e) => setEnvironment(e.target.value)} placeholder="production" className="font-mono" />
          </label>
          {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>
          <Button disabled={(!title.trim() && !version.trim()) || create.isPending} onClick={() => void submit()}>
            {create.isPending ? t("common.saving") : t("entities.recordDeploy")}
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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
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
        { label: t("entities.checkStatus"), value: <StatusPill status={monitorStatus[m.status] ?? "off"}>{m.status}</StatusPill> },
        { label: t("entities.target"), value: <span className="mono">{m.target}</span> },
        { label: t("entities.interval"), value: m.retries === 1 ? t("entities.intervalRetryOne", { interval: m.intervalSeconds }) : t("entities.intervalRetries", { interval: m.intervalSeconds, retries: m.retries }) },
        { label: t("entities.lastCheck"), value: m.lastCheckAt ? when(m.lastCheckAt, locale) : t("common.never") },
        { label: t("entities.latestResult"), value: latest ? `${latest.status}${latest.latencyMs != null ? `, ${Math.round(latest.latencyMs)} ms` : ""}${latest.error ? `: ${latest.error}` : ""}` : t("entities.noCheckResults") },
        { label: t("entities.averageResponse"), value: m.avgMs != null ? `${Math.round(m.avgMs)} ms` : "-" },
        { label: t("entities.uptimeRange"), value: `${m.uptime?.d1 != null ? `${m.uptime.d1.toFixed(2)}%` : "-"} / ${m.uptime?.d30 != null ? `${m.uptime.d30.toFixed(2)}%` : "-"}` },
        { label: t("entities.openIncidents"), value: open.length ? open.map((i) => i.title).join(", ") : t("common.none") },
      );
    }
    return (
      <Card title={t("entities.signals")}>
        {monitorQ.isPending ? <p className="sub m-0">{t("entities.loadingCheckSignals")}</p> : monitorQ.error ? <p role="alert" className="sub m-0 text-danger-foreground">{t("entities.loadCheckSignalsError", { message: monitorQ.error.message })}</p> : rows.length ? <SignalRows rows={rows} /> : <p className="sub m-0">{t("entities.noCheckSignals")}</p>}
      </Card>
    );
  }
  if (entity.kind === "domain") {
    const d = domainQ.data;
    const rows: { label: string; value: ReactNode }[] = [];
    if (d) {
      rows.push(
        { label: t("entities.health"), value: <StatusPill status={domainStatus[d.health] ?? "off"}>{d.health}</StatusPill> },
        { label: t("entities.domainExpiry"), value: d.expiry ? when(d.expiry, locale) : "-" },
        { label: t("entities.certExpiry"), value: d.certExpiry ? when(d.certExpiry, locale) : "-" },
        { label: t("entities.registrarDnsHosting"), value: [d.providers.registrar, d.providers.dns, d.providers.hosting].map((v) => v ?? "-").join(" / ") },
        { label: t("entities.snapshots"), value: Object.entries(d.snapshots).map(([section, s]) => `${section}: ${s.state}`).join(", ") || t("common.none") },
        { label: t("entities.trackedChecks"), value: String(d.monitors.length) },
        { label: t("entities.confirmedChanges"), value: String(d.changes.length) },
      );
    }
    return (
      <Card title={t("entities.signals")}>
        {domainQ.isPending ? <p className="sub m-0">{t("entities.loadingDomainSignals")}</p> : domainQ.error ? <p role="alert" className="sub m-0 text-danger-foreground">{t("entities.loadDomainSignalsError", { message: domainQ.error.message })}</p> : rows.length ? <SignalRows rows={rows} /> : <p className="sub m-0">{t("entities.noDomainSignals")}</p>}
      </Card>
    );
  }
  if (entity.kind === "host") {
    const m = host?.latestMetrics;
    const rows: { label: string; value: ReactNode }[] = [];
    if (host) {
      rows.push(
        { label: t("entities.hostStatus"), value: <StatusPill status={hostStatus[host.status] ?? "off"}>{host.status}</StatusPill> },
        { label: t("entities.lastSeen"), value: host.lastSeenAt ? when(host.lastSeenAt, locale) : t("common.never") },
        { label: t("entities.system"), value: [host.os, host.arch, host.kernel].filter(Boolean).join(" ") || "-" },
        { label: t("entities.cpu"), value: `${t("entities.coresCount", { count: host.cores })}${m?.cpuPct != null ? t("entities.cpuUsedSuffix", { pct: m.cpuPct.toFixed(1) }) : ""}${m?.cpuIOWaitPct != null ? t("entities.ioWaitSuffix", { pct: m.cpuIOWaitPct.toFixed(1) }) : ""}${m?.cpuStealPct != null ? t("entities.stealSuffix", { pct: m.cpuStealPct.toFixed(1) }) : ""}` },
        { label: t("entities.memory"), value: `${bytes(m?.memUsedBytes)} / ${bytes(m?.memTotalBytes ?? host.memoryBytes)}${m?.memPct != null ? ` (${m.memPct.toFixed(1)}%)` : ""}${m?.swapPct != null ? t("entities.swapSuffix", { pct: m.swapPct.toFixed(1) }) : ""}` },
        { label: t("daily.disk"), value: m?.diskPct != null ? t("entities.diskUsed", { pct: m.diskPct.toFixed(1) }) : "-" },
        { label: t("entities.loadAvg"), value: m?.load1 != null ? `${m.load1.toFixed(2)} / ${m.load5?.toFixed(2) ?? "-"} / ${m.load15?.toFixed(2) ?? "-"}` : "-" },
        { label: t("entities.networkInOut"), value: m?.netRxBPS != null || m?.netTxBPS != null ? t("entities.netInOut", { in: bytes(m?.netRxBPS), out: bytes(m?.netTxBPS) }) : "-" },
        { label: t("entities.agentRegion"), value: [host.agentVersion, host.region].filter(Boolean).join(", ") || "-" },
        { label: t("daily.containers"), value: containersQ.data ? t("entities.reporting", { count: containersQ.data.length }) : t("entities.reported", { count: host.containerCount }) },
      );
    }
    return (
      <Card title={t("entities.signals")}>
        {hostsQ.isPending ? <p className="sub m-0">{t("entities.loadingHostSignals")}</p> : hostsQ.error ? <p role="alert" className="sub m-0 text-danger-foreground">{t("entities.loadHostSignalsError", { message: hostsQ.error.message })}</p> : rows.length ? <SignalRows rows={rows} /> : <p className="sub m-0">{t("entities.noHostRecord")}</p>}
      </Card>
    );
  }
  if (entity.kind === "container") {
    const rows: { label: string; value: ReactNode }[] = [];
    if (container) {
      rows.push(
        { label: t("entities.containerState"), value: `${container.state}${container.health ? `, ${container.health}` : ""}` },
        { label: t("entities.host"), value: container.hostName ?? container.hostId },
        { label: t("entities.imageRuntime"), value: `${container.image || "-"} (${container.runtime || "-"})` },
        { label: t("entities.cpu"), value: `${container.cpuPercent.toFixed(1)}%` },
        { label: t("entities.memory"), value: `${bytes(container.memoryBytes)} / ${bytes(container.memoryLimitBytes)}` },
        { label: t("entities.restarts"), value: String(container.restarts) },
        { label: t("entities.lastSeen"), value: when(container.lastSeenAt, locale) },
      );
    }
    return (
      <Card title={t("entities.signals")}>
        {containersQ.isPending ? <p className="sub m-0">{t("entities.loadingContainerSignals")}</p> : containersQ.error ? <p role="alert" className="sub m-0 text-danger-foreground">{t("entities.loadContainerSignalsError", { message: containersQ.error.message })}</p> : rows.length ? <SignalRows rows={rows} /> : <p className="sub m-0">{t("entities.noContainerSample")}</p>}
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
  const { t } = useTranslate();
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
      <Card title={t("entities.timeline")} sub={t("entities.timelineMonitorSub")}>
        <AreaChart
          values={latency}
          t0={t0}
          step={step}
          unit={(v) => `${Math.round(v)} ms`}
          label={t("daily.response")}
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
      { key: "cpu", label: t("entities.cpuUsed"), unit: (v) => `${v.toFixed(1)}%` },
      { key: "mem", label: t("entities.memoryUsed"), unit: (v) => `${v.toFixed(1)}%` },
      { key: "io", label: t("entities.ioWait"), unit: (v) => `${v.toFixed(1)}%` },
      { key: "disk", label: t("entities.diskUsedLabel"), unit: (v) => `${v.toFixed(1)}%` },
    ];
    const rendered = metrics.map((m) => ({ ...m, ...getValue(m.key) })).filter((m) => m.values.some((v) => Number.isFinite(v)));
    if (rendered.length) {
      const base = rendered[0]!;
      const markers = changeMarkers(allChanges, base.t0, base.step, base.count);
      return (
        <Card title={t("entities.timeline")} sub={t("entities.timelineHostSub")}>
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
      <Card title={t("entities.timeline")} sub={t("entities.timelineDomainSub")}>
        {marks.length === 0 ? (
          <p className="sub m-0">{t("entities.noDomainChanges")}</p>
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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const { id } = useParams();
  const q = useEntity(id);
  const [markOpen, setMarkOpen] = useState(false);

  if (q.isPending) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("entities.entityTitle")}</h1>
        <QueryState loading error={null}>{null}</QueryState>
      </div>
    );
  }
  if (q.error) {
    if ((q.error as { status?: number }).status === 404) return <NotFound />;
    return (
      <div className="page">
        <h1 className="sr-only">{t("entities.entityTitle")}</h1>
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
        <IconArrowLeft size={15} aria-hidden /> {t("entities.title")}
      </Link>
      <header className="ph">
        <div className="min-w-0">
          <div className="ph-t">
            <h1 className="truncate">{entity.name}</h1>
            <span className="tag">{entity.kind}</span>
          </div>
          <p className="ph-m">
            <span className="mono">{entity.key}</span>
            <span>{t("entities.seenRange", { first: when(entity.firstSeenAt, locale), last: when(entity.lastSeenAt, locale) })}</span>
          </p>
        </div>
        <span className="grow" />
        <div className="flex flex-wrap gap-2">
          {domainName && <Link className="btn" to={`/domains/${encodeURIComponent(domainName)}`}>{t("entities.openDomain")}</Link>}
          {monitorId && <Link className="btn" to={`/monitors/${encodeURIComponent(monitorId)}`}>{t("entities.openCheck")}</Link>}
          {(entity.kind === "host" || entity.kind === "container") && <Link className="btn" to="/hosts">{t("entities.openHosts")}</Link>}
          <Button onClick={() => setMarkOpen(true)}>
            <IconPlus size={15} /> {t("entities.markDeploy")}
          </Button>
        </div>
      </header>

      <EntitySignals entity={entity} />
      <EntityTimeline entity={entity} changes={changes} />

      <div className="grid2">
        <Card title={t("entities.changeEvents")} pad={false}>
          {changes.length === 0 ? (
            <p className="empty-line">{t("entities.noChangeEvents")}</p>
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
                  <span className="row-time">{when(c.occurredAt, locale)}</span>
                </li>
              ))}
            </ul>
          )}
        </Card>

        <div className="stack">
          <Card title={t("entities.links")} pad={false}>
            {links.length === 0 ? (
              <p className="empty-line">{t("entities.noLinks")}</p>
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
                            {outgoing ? l.kind : t("entities.incoming", { kind: l.kind })}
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

          <Card title={t("entities.attributes")}>
            {attrs.length === 0 ? (
              <p className="sub" style={{ margin: 0 }}>{t("entities.noAttributes")}</p>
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

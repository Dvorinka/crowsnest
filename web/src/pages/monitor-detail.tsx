import {
  IconActivity,
  IconAlertTriangle,
  IconArrowLeft,
  IconBell,
  IconChartAreaLine,
  IconExternalLink,
  IconPlayerPause,
  IconRefresh,
  IconSettings,
} from "@tabler/icons-react";
import { useState } from "react";
import { Link, useParams } from "react-router";

import { useChannels, useCheckMonitor, useDomains, useIncident, useMe, useMonitor, usePatchMonitor, usePauseMonitor, type Incident, type Monitor } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { localChecks, parseRegions, RegionalCheckFields } from "@/components/regional-check-fields";
import { Favicon, GLOW, KeyValue, MonitorBadge, monitorTone, Section, ToneText, UptimeStrip } from "@/components/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import type { Schema } from "@/api/client";
import { DAY, daysUntil, formatDate, formatShort, parseDate, pct, relativeDays } from "@/lib/format";
import type { Bar } from "@/lib/types";
import { cn } from "@/lib/utils";
import { NotFound } from "@/pages/not-found";
import { every, typeLabel } from "@/pages/monitors";

const W = 960;
const H = 200;

function LatencyChart({ points, threshold }: { points: number[]; threshold?: number }) {
  const [hover, setHover] = useState<number | null>(null);
  const safe = points.length ? points : [0];
  const max = Math.max(...safe, threshold ?? 0, 1) * 1.15;
  const x = (i: number) => (i / Math.max(1, safe.length - 1)) * W;
  const y = (v: number) => H - (v / max) * H;
  const line = safe.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join("");
  const sorted = [...safe].sort((a, b) => a - b);
  const p95 = sorted[Math.floor(sorted.length * 0.95)] ?? 0;
  const at = (i: number) => new Date(Date.now() - (safe.length - 1 - i) * 15 * 60_000).toISOString().slice(11, 16);
  const v = hover == null ? null : safe[hover];

  return (
    <div>
      <div className="mb-3 flex flex-wrap gap-x-6 gap-y-1 text-[13px]">
        <span><span className="text-muted-foreground">Avg </span>{Math.round(safe.reduce((a, b) => a + b, 0) / safe.length)} ms</span>
        <span><span className="text-muted-foreground">p95 </span>{p95} ms</span>
        <span><span className="text-muted-foreground">Max </span>{sorted.at(-1)} ms</span>
      </div>
      <div
        className="relative"
        onPointerLeave={() => setHover(null)}
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setHover(Math.max(0, Math.min(safe.length - 1, Math.round(((e.clientX - r.left) / r.width) * (safe.length - 1)))));
        }}
      >
        <svg viewBox={`0 0 ${W} ${H}`} preserveAspectRatio="none" className="h-48 w-full overflow-visible" role="img" aria-label={`Response time, last 24 hours, p95 ${p95} ms`}>
          <defs>
            <linearGradient id="lat-fill" x1="0" x2="0" y1="0" y2="1">
              <stop offset="0%" stopColor="var(--color-green-500)" stopOpacity="0.25" />
              <stop offset="100%" stopColor="var(--color-green-500)" stopOpacity="0" />
            </linearGradient>
          </defs>
          {[0.25, 0.5, 0.75].map((f) => (
            <line key={f} x1="0" x2={W} y1={H * f} y2={H * f} className="stroke-border" strokeDasharray="4 4" vectorEffect="non-scaling-stroke" />
          ))}
          {threshold && <line x1="0" x2={W} y1={y(threshold)} y2={y(threshold)} className="stroke-amber-500" strokeDasharray="6 4" vectorEffect="non-scaling-stroke" />}
          <path d={`${line}L${W},${H}L0,${H}Z`} fill="url(#lat-fill)" />
          <path d={line} fill="none" className="stroke-green-500" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
          {hover != null && <line x1={x(hover)} x2={x(hover)} y1="0" y2={H} className="stroke-foreground/30" vectorEffect="non-scaling-stroke" />}
        </svg>
        {hover != null && v != null && (
          <div className="pointer-events-none absolute top-0 z-20 -translate-x-1/2 rounded-md border bg-popover px-2.5 py-1.5 text-xs whitespace-nowrap shadow-md" style={{ left: `${(hover / Math.max(1, safe.length - 1)) * 100}%` }}>
            <div className="font-medium">{v} ms</div>
            <div className="text-muted-foreground">{at(hover)} UTC</div>
          </div>
        )}
        <div className="mt-2 flex justify-between text-xs text-muted-foreground">
          <span>24 h ago</span><span>12 h ago</span><span>now</span>
        </div>
      </div>
    </div>
  );
}

function duration(incident: Incident) {
  if (incident.durationSeconds != null) {
    const minutes = Math.max(1, Math.round(incident.durationSeconds / 60));
    return minutes >= 60 ? `${Math.floor(minutes / 60)} h ${minutes % 60} min` : `${minutes} min`;
  }
  const started = parseDate(incident.startedAt);
  if (!started) return "-";
  const minutes = Math.max(1, Math.round((Date.now() - started.getTime()) / 60_000));
  return minutes >= 60 ? `${Math.floor(minutes / 60)} h ${minutes % 60} min` : `${minutes} min`;
}

function padBars(bars: Bar[] | undefined, len: number) {
  const out = Array.from({ length: len }, () => "none" as Bar);
  if (!bars?.length) return out;
  return out.map((_, i) => bars[i - (len - bars.length)] ?? "none");
}

function OpenIncident({ incident }: { incident: Incident }) {
  const detail = useIncident(incident.id);
  const events = detail.data?.events ?? [];
  return (
    <div>
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <span className="font-medium">{incident.title}</span>
        <span className="text-[13px] text-muted-foreground">{formatShort(parseDate(incident.startedAt))}, {duration(incident)}</span>
      </div>
      <ol className="relative space-y-3 border-l pl-4">
        {events.length === 0 ? (
          <li className="relative text-[13px] text-muted-foreground">
            <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/40" />
            Incident opened after the configured retries failed.
          </li>
        ) : (
          events.map((event) => (
            <li key={event.id} className="relative text-[13px]">
              <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/40" />
              <span className="mr-2 font-mono text-xs text-muted-foreground">{formatShort(parseDate(event.createdAt))}</span>
              {event.text}
            </li>
          ))
        )}
      </ol>
    </div>
  );
}

function RegionalEditor({ monitor, close }: { monitor: Monitor; close: () => void }) {
  const edit = usePatchMonitor();
  const [routing, setRouting] = useState({
    labels: (monitor.regions ?? []).join(", "),
    minRegions: monitor.minRegions ?? 1,
    requiredRegions: monitor.requiredRegions ?? 1,
  });
  return (
    <Dialog open onOpenChange={(open) => { if (!open) close(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Regional checks</DialogTitle>
          <DialogDescription>Each region contributes one result per round. A round without enough reports leaves the last monitor status in place.</DialogDescription>
        </DialogHeader>
        <form className="space-y-3" onSubmit={(event) => {
          event.preventDefault();
          const regions = parseRegions(routing.labels);
          const { minRegions, requiredRegions } = regions.length ? routing : localChecks;
          edit.mutate({ id: monitor.id, body: { regions, minRegions, requiredRegions } }, { onSuccess: close });
        }}>
          <RegionalCheckFields value={routing} onChange={setRouting} />
          {edit.error && <p role="alert" className="text-sm text-danger-foreground">{edit.error.message}</p>}
          <DialogFooter><Button type="submit" disabled={edit.isPending}>Save regions</Button></DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function RegionalStatus({ monitor, results, editable }: { monitor: Monitor; results: Schema<"CheckResult">[]; editable: boolean }) {
  const [open, setOpen] = useState(false);
  const regions = monitor.regions ?? [];
  if (monitor.type === "push") return null;
  return (
    <Section id="probe-regions" title="Regional checks" icon={IconActivity} actions={editable && <Button variant="outline" size="sm" onClick={() => setOpen(true)}>Edit regions</Button>}>
      {open && <RegionalEditor monitor={monitor} close={() => setOpen(false)} />}
      {regions.length === 0 ? <p className="text-sm text-muted-foreground">Checks run locally.</p> : (
        <>
          <p className="mb-3 text-sm text-muted-foreground">{monitor.requiredRegions} of {regions.length} regions must fail to mark down. Minimum reports: {monitor.minRegions}.</p>
          <ul className="divide-y">
            {regions.map((region) => {
              const result = results.find((item) => item.probeRegion === region);
              return (
                <li key={region} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
                  <span className="font-mono break-all">{region}</span>
                  {result ? (
                    <span className="flex items-center gap-2">
                      <time className="text-xs text-muted-foreground" dateTime={result.createdAt}>{formatShort(parseDate(result.createdAt))}</time>
                      <MonitorBadge status={result.status} />
                    </span>
                  ) : <span className="text-xs text-muted-foreground">No result yet</span>}
                </li>
              );
            })}
          </ul>
        </>
      )}
    </Section>
  );
}

export function MonitorDetail() {
  const { id } = useParams();
  const detail = useMonitor(id);
  const role = useMe().data?.user.role;
  const domainsQuery = useDomains();
  const channelsQuery = useChannels();
  const check = useCheckMonitor();
  const monitor = detail.data?.monitor;
  const pause = usePauseMonitor(monitor?.status === "paused");

  if (detail.isPending || domainsQuery.isPending || channelsQuery.isPending) return <QueryState loading error={null}>{null}</QueryState>;
  if (detail.error) {
    if ((detail.error as { status?: number }).status === 404) return <NotFound />;
    return <QueryState loading={false} error={detail.error}>{null}</QueryState>;
  }
  if (!monitor) return <NotFound />;

  const tone = monitorTone[monitor.status];
  const domainName = monitor.domainName ?? null;
  const domain = (domainsQuery.data ?? []).find((item) => item.domain.name === domainName);
  const own = detail.data?.incidents ?? [];
  const results = detail.data?.results ?? [];
  const threshold = typeof monitor.config.latencyWarningMs === "number" ? monitor.config.latencyWarningMs : undefined;
  const certExpiry = parseDate(domain?.certExpiry);
  const lastCheck = parseDate(monitor.lastCheckAt);
  const history = monitor.history?.length ? monitor.history : Array.from({ length: 90 }, () => "none" as Bar);
  const recent = padBars(monitor.recent, 60);
  const latency = monitor.latency?.length ? monitor.latency : results.slice().reverse().map((r) => r.latencyMs).filter((v): v is number => typeof v === "number");

  return (
    <>
      <Link to="/monitors" className="mb-4 inline-flex items-center gap-1 text-[13px] text-muted-foreground hover:text-foreground">
        <IconArrowLeft className="size-4" aria-hidden /> Monitors
      </Link>

      <Card className="relative mb-4 gap-0 overflow-hidden px-5 py-5 md:px-6">
        <div aria-hidden className={cn("pointer-events-none absolute -inset-x-20 -top-28 h-64", GLOW[tone])} />
        <div className="relative flex flex-wrap items-center gap-4">
          <div className="min-w-0 flex-1 basis-full sm:basis-0">
            <div className="flex flex-wrap items-center gap-2">
              <h1 className="truncate text-2xl font-semibold tracking-tight">{monitor.name}</h1>
              <MonitorBadge status={monitor.status} />
              <Badge variant="outline" className="text-muted-foreground">{typeLabel(monitor.type)}</Badge>
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-x-3 font-mono text-[13px] text-muted-foreground">
              {monitor.target.startsWith("http") ? (
                <a href={monitor.target} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 hover:text-foreground">
                  {monitor.target} <IconExternalLink className="size-3.5" aria-hidden />
                </a>
              ) : (
                <span>{monitor.target}</span>
              )}
              <span className="font-sans">every {every(monitor.intervalSeconds)}, last check {lastCheck ? relativeDays(lastCheck) : "never"}</span>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm" disabled={check.isPending || monitor.status === "paused"} onClick={() => check.mutate(monitor.id)}>
              <IconRefresh /> Check now
            </Button>
            <Button variant="outline" size="sm" disabled={pause.isPending} onClick={() => pause.mutate(monitor.id)}>
              <IconPlayerPause /> {monitor.status === "paused" ? "Resume" : "Pause"}
            </Button>
          </div>
        </div>
      </Card>

      {check.error && <p role="alert" className="mb-4 text-sm text-danger-foreground">{check.error.message}</p>}
      <div className="mb-6 grid grid-cols-2 gap-3 md:grid-cols-4">
        <KeyValue label="Uptime 24 h" value={pct(monitor.uptime?.d1)} />
        <KeyValue label="Uptime 30 d" value={pct(monitor.uptime?.d30)} />
        <KeyValue label="Avg response" value={monitor.type === "push" ? "-" : `${monitor.avgMs ?? 0} ms`} />
        {domain ? (
          <KeyValue
            label="Certificate"
            value={formatShort(certExpiry)}
            leading={<Favicon domain={domain.domain.name} />}
            trailing={<ToneText tone={daysUntil(certExpiry) <= 14 ? "red" : daysUntil(certExpiry) <= 45 ? "orange" : "green"} className="text-xs">{relativeDays(certExpiry)}</ToneText>}
          />
        ) : (
          <KeyValue label="Uptime 90 d" value={pct(monitor.uptime?.d90)} />
        )}
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-3">
        <div className="space-y-6 lg:col-span-2">
          {own.some((i) => i.state === "open") && (
            <Section title="Open incident" icon={IconAlertTriangle} tone={tone}>
              {own.filter((i) => i.state === "open").map((i) => <OpenIncident key={i.id} incident={i} />)}
            </Section>
          )}

          {monitor.type !== "push" && (
            <Section title="Response time" description="Last 24 hours" icon={IconChartAreaLine} tone={tone}>
              <LatencyChart points={latency} threshold={threshold} />
            </Section>
          )}

          <Section title="Availability" description="One bar per day, last 90 days" icon={IconActivity} tone={tone}>
            <UptimeStrip bars={history} label={(i) => formatShort(new Date(Date.now() - (89 - i) * DAY))} />
            <div className="mt-2 flex justify-between text-xs text-muted-foreground"><span>90 d ago</span><span>today</span></div>
            <div className="mt-5 grid grid-cols-2 gap-3 sm:grid-cols-4">
              {(["d1", "d7", "d30", "d90"] as const).map((key) => (
                <div key={key} className="rounded-lg border bg-background/60 px-3 py-2">
                  <div className="text-[10px] tracking-[0.08em] text-foreground/75 uppercase">{{ d1: "24 h", d7: "7 d", d30: "30 d", d90: "90 d" }[key]}</div>
                  <div className="mt-1 font-semibold">{pct(monitor.uptime?.[key])}</div>
                </div>
              ))}
            </div>
          </Section>
        </div>

        <div className="space-y-6">
          <Section title="Recent checks" description="Last 60, newest on the right" icon={IconActivity}>
            <UptimeStrip bars={recent} height="h-8" label={(i) => `${60 - i} checks ago`} />
          </Section>

          <Section title="Incident history" icon={IconAlertTriangle}>
            {own.length === 0 ? (
              <p className="text-[13px] text-muted-foreground">No incidents recorded.</p>
            ) : (
              <ul className="space-y-2">
                {own.map((i) => (
                  <li key={i.id} className="rounded-lg border bg-background/60 px-3 py-2.5 text-[13px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium">{i.title}</span>
                      <ToneText tone={i.state === "open" ? "red" : "green"} className="shrink-0 text-xs">{i.state === "open" ? "Open" : "Resolved"}</ToneText>
                    </div>
                    <div className="mt-0.5 text-xs text-muted-foreground">{formatDate(parseDate(i.startedAt))}, lasted {duration(i)}</div>
                  </li>
                ))}
              </ul>
            )}
          </Section>

          <Section title="Alerts" icon={IconBell}>
            <ul className="space-y-2">
              {(channelsQuery.data ?? []).length === 0 ? (
                <p className="text-[13px] text-muted-foreground">No notification channels configured.</p>
              ) : (
                (channelsQuery.data ?? []).map((channel) => (
                  <li key={channel.id} className="flex items-center justify-between gap-2 rounded-lg border bg-background/60 px-3 py-2 text-[13px]">
                    <span className="truncate">{channel.name}</span>
                    <span className="shrink-0 text-xs text-muted-foreground">{channel.events.join(", ")}</span>
                  </li>
                ))
              )}
            </ul>
          </Section>

          <RegionalStatus monitor={monitor} results={detail.data?.regionalResults ?? []} editable={role === "owner" || role === "admin"} />

          <Section title="Check settings" icon={IconSettings}>
            <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-[13px]">
              <dt className="text-muted-foreground">Interval</dt><dd className="text-right">{every(monitor.intervalSeconds)}</dd>
              <dt className="text-muted-foreground">Retries</dt><dd className="text-right">{monitor.retries}, then incident</dd>
              <dt className="text-muted-foreground">Timeout</dt><dd className="text-right">{monitor.timeoutSeconds} s</dd>
              {threshold && <><dt className="text-muted-foreground">Degraded above</dt><dd className="text-right">{threshold} ms</dd></>}
              {domainName && <><dt className="text-muted-foreground">Domain</dt><dd className="text-right"><Link to={`/domains/${domainName}`} className="font-mono hover:underline">{domainName}</Link></dd></>}
            </dl>
          </Section>
        </div>
      </div>
    </>
  );
}

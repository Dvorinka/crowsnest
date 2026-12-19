import {
  IconActivity,
  IconAlertTriangle,
  IconArrowLeft,
  IconBell,
  IconChartAreaLine,
  IconExternalLink,
  IconPencil,
  IconPlayerPause,
  IconRefresh,
  IconSettings,
} from "@tabler/icons-react";
import { useState } from "react";
import { Link, useParams } from "react-router";

import { Favicon, GLOW, KeyValue, MonitorBadge, monitorTone, Section, ToneText, UptimeStrip } from "@/components/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { channels, daysUntil, domains, incidents, monitors, NOW } from "@/fixtures";
import { formatShort, pct, relativeDays } from "@/lib/format";
import { cn } from "@/lib/utils";
import { NotFound } from "@/pages/not-found";
import { every } from "@/pages/monitors";

const W = 960;
const H = 200;

/** Response time over the last 24 h. One shared crosshair, no chart library. */
function LatencyChart({ points, threshold }: { points: number[]; threshold?: number }) {
  const [hover, setHover] = useState<number | null>(null);
  const max = Math.max(...points, threshold ?? 0) * 1.15;
  const x = (i: number) => (i / (points.length - 1)) * W;
  const y = (v: number) => H - (v / max) * H;
  const line = points.map((v, i) => `${i ? "L" : "M"}${x(i).toFixed(1)},${y(v).toFixed(1)}`).join("");
  const sorted = [...points].sort((a, b) => a - b);
  const p95 = sorted[Math.floor(sorted.length * 0.95)] ?? 0;
  const at = (i: number) => new Date(NOW.getTime() - (points.length - 1 - i) * 15 * 60_000).toISOString().slice(11, 16);
  const v = hover == null ? null : points[hover];

  return (
    <div>
      <div className="mb-3 flex flex-wrap gap-x-6 gap-y-1 text-[13px]">
        <span>
          <span className="text-muted-foreground">Avg </span>
          {Math.round(points.reduce((a, b) => a + b, 0) / points.length)} ms
        </span>
        <span>
          <span className="text-muted-foreground">p95 </span>
          {p95} ms
        </span>
        <span>
          <span className="text-muted-foreground">Max </span>
          {sorted.at(-1)} ms
        </span>
      </div>
      <div
        className="relative"
        onPointerLeave={() => setHover(null)}
        onPointerMove={(e) => {
          const r = e.currentTarget.getBoundingClientRect();
          setHover(Math.max(0, Math.min(points.length - 1, Math.round(((e.clientX - r.left) / r.width) * (points.length - 1)))));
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
          {threshold && (
            <line x1="0" x2={W} y1={y(threshold)} y2={y(threshold)} className="stroke-amber-500" strokeDasharray="6 4" vectorEffect="non-scaling-stroke" />
          )}
          <path d={`${line}L${W},${H}L0,${H}Z`} fill="url(#lat-fill)" />
          <path d={line} fill="none" className="stroke-green-500" strokeWidth="1.5" vectorEffect="non-scaling-stroke" />
          {hover != null && <line x1={x(hover)} x2={x(hover)} y1="0" y2={H} className="stroke-foreground/30" vectorEffect="non-scaling-stroke" />}
        </svg>
        {hover != null && v != null && (
          <div
            className="pointer-events-none absolute top-0 z-20 -translate-x-1/2 rounded-md border bg-popover px-2.5 py-1.5 text-xs whitespace-nowrap shadow-md"
            style={{ left: `${(hover / (points.length - 1)) * 100}%` }}
          >
            <div className="font-medium">{v} ms</div>
            <div className="text-muted-foreground">{at(hover)} UTC</div>
          </div>
        )}
        <div className="mt-2 flex justify-between text-xs text-muted-foreground">
          <span>24 h ago</span>
          <span>12 h ago</span>
          <span>now</span>
        </div>
      </div>
    </div>
  );
}

export function MonitorDetail() {
  const { id } = useParams();
  const m = monitors.find((x) => x.id === id);
  if (!m) return <NotFound />;
  const tone = monitorTone[m.status];
  const d = domains.find((x) => x.name === m.domain);
  const own = incidents.filter((i) => i.monitorId === m.id);
  const threshold = m.type === "Keyword" ? 1500 : undefined;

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
              <h1 className="truncate text-2xl font-semibold tracking-tight">{m.name}</h1>
              <MonitorBadge status={m.status} />
              <Badge variant="outline" className="text-muted-foreground">
                {m.type}
              </Badge>
            </div>
            <div className="mt-1 flex flex-wrap items-center gap-x-3 font-mono text-[13px] text-muted-foreground">
              {m.target.startsWith("http") ? (
                <a href={m.target} target="_blank" rel="noreferrer" className="inline-flex items-center gap-1 hover:text-foreground">
                  {m.target} <IconExternalLink className="size-3.5" aria-hidden />
                </a>
              ) : (
                <span>{m.target}</span>
              )}
              <span className="font-sans">
                every {every(m.interval)}, last check {m.lastCheck}
              </span>
            </div>
          </div>
          <div className="flex flex-wrap gap-2">
            <Button variant="outline" size="sm">
              <IconRefresh /> Check now
            </Button>
            <Button variant="outline" size="sm">
              <IconPlayerPause /> {m.status === "paused" ? "Resume" : "Pause"}
            </Button>
            <Button variant="outline" size="sm">
              <IconPencil /> Edit
            </Button>
          </div>
        </div>
      </Card>

      <div className="mb-6 grid grid-cols-2 gap-3 md:grid-cols-4">
        <KeyValue label="Uptime 24 h" value={pct(m.uptime.d1)} />
        <KeyValue label="Uptime 30 d" value={pct(m.uptime.d30)} />
        <KeyValue label="Avg response" value={m.type === "Push" ? "-" : `${m.avgMs} ms`} />
        {d ? (
          <KeyValue
            label="Certificate"
            value={formatShort(d.certExpiresAt)}
            leading={<Favicon domain={d.name} />}
            trailing={
              <ToneText tone={daysUntil(d.certExpiresAt) <= 14 ? "red" : daysUntil(d.certExpiresAt) <= 45 ? "orange" : "green"} className="text-xs">
                {relativeDays(d.certExpiresAt)}
              </ToneText>
            }
          />
        ) : (
          <KeyValue label="Uptime 90 d" value={pct(m.uptime.d90)} />
        )}
      </div>

      <div className="grid grid-cols-1 gap-6 lg:grid-cols-3">
        <div className="space-y-6 lg:col-span-2">
          {own.some((i) => i.state === "open") && (
            <Section title="Open incident" icon={IconAlertTriangle} tone={tone}>
              {own
                .filter((i) => i.state === "open")
                .map((i) => (
                  <div key={i.id}>
                    <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
                      <span className="font-medium">{i.title}</span>
                      <span className="text-[13px] text-muted-foreground">
                        {i.startedAt}, {i.duration}
                      </span>
                    </div>
                    <ol className="relative space-y-3 border-l pl-4">
                      {i.timeline.map((t, k) => (
                        <li key={k} className="relative text-[13px]">
                          <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background bg-foreground/40" />
                          <span className="mr-2 font-mono text-xs text-muted-foreground">{t.at}</span>
                          {t.text}
                        </li>
                      ))}
                    </ol>
                    <div className="mt-4 flex gap-2">
                      <Button size="sm" variant="outline">
                        Acknowledge
                      </Button>
                      <Button size="sm" variant="ghost">
                        Post update to status page
                      </Button>
                    </div>
                  </div>
                ))}
            </Section>
          )}

          {m.type !== "Push" && (
            <Section title="Response time" description="Last 24 hours, 15 minute buckets" icon={IconChartAreaLine} tone={tone}>
              <LatencyChart points={m.latency} threshold={threshold} />
            </Section>
          )}

          <Section title="Availability" description="One bar per day, last 90 days" icon={IconActivity} tone={tone}>
            <UptimeStrip bars={m.history} label={(i) => formatShort(new Date(NOW.getTime() - (89 - i) * 86_400_000))} />
            <div className="mt-2 flex justify-between text-xs text-muted-foreground">
              <span>90 d ago</span>
              <span>today</span>
            </div>
            <div className="mt-5 grid grid-cols-2 gap-3 sm:grid-cols-4">
              {(
                [
                  ["24 h", m.uptime.d1],
                  ["7 d", m.uptime.d7],
                  ["30 d", m.uptime.d30],
                  ["90 d", m.uptime.d90],
                ] as const
              ).map(([label, v]) => (
                <div key={label} className="rounded-lg border bg-background/60 px-3 py-2">
                  <div className="text-[10px] tracking-[0.08em] text-foreground/75 uppercase">{label}</div>
                  <div className="mt-1 font-semibold">{pct(v)}</div>
                </div>
              ))}
            </div>
          </Section>
        </div>

        <div className="space-y-6">
          <Section title="Recent checks" description="Last 60, newest on the right" icon={IconActivity}>
            <UptimeStrip bars={m.recent} height="h-8" label={(i) => `${60 - i} checks ago`} />
          </Section>

          <Section title="Incident history" icon={IconAlertTriangle}>
            {own.length === 0 ? (
              <p className="text-[13px] text-muted-foreground">No incidents in the last 90 days.</p>
            ) : (
              <ul className="space-y-2">
                {own.map((i) => (
                  <li key={i.id} className="rounded-lg border bg-background/60 px-3 py-2.5 text-[13px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium">{i.title}</span>
                      <ToneText tone={i.state === "open" ? "red" : "green"} className="shrink-0 text-xs">
                        {i.state === "open" ? "Open" : "Resolved"}
                      </ToneText>
                    </div>
                    <div className="mt-0.5 text-xs text-muted-foreground">
                      {i.startedAt}, lasted {i.duration}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </Section>

          <Section title="Alerts" icon={IconBell}>
            <ul className="space-y-2">
              {channels.map((c) => (
                <li key={c.name} className="flex items-center justify-between gap-2 rounded-lg border bg-background/60 px-3 py-2 text-[13px]">
                  <span className="truncate">{c.name}</span>
                  <span className="shrink-0 text-xs text-muted-foreground">{c.events}</span>
                </li>
              ))}
            </ul>
          </Section>

          <Section title="Check settings" icon={IconSettings}>
            <dl className="grid grid-cols-[auto_1fr] gap-x-4 gap-y-2 text-[13px]">
              <dt className="text-muted-foreground">Interval</dt>
              <dd className="text-right">{every(m.interval)}</dd>
              <dt className="text-muted-foreground">Retries</dt>
              <dd className="text-right">2, then incident</dd>
              <dt className="text-muted-foreground">Timeout</dt>
              <dd className="text-right">10 s</dd>
              {threshold && (
                <>
                  <dt className="text-muted-foreground">Degraded above</dt>
                  <dd className="text-right">{threshold} ms</dd>
                </>
              )}
              {d && (
                <>
                  <dt className="text-muted-foreground">Domain</dt>
                  <dd className="text-right">
                    <Link to={`/domains/${d.name}`} className="font-mono hover:underline">
                      {d.name}
                    </Link>
                  </dd>
                </>
              )}
            </dl>
          </Section>
        </div>
      </div>
    </>
  );
}

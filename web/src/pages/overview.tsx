import {
  IconAlertTriangle,
  IconArrowRight,
  IconCalendarDue,
  IconCertificate,
  IconGitCompare,
  IconHeartbeat,
  IconPlus,
  IconTool,
  IconWorld,
} from "@tabler/icons-react";
import { Link } from "react-router";

import { useCalendar, useChanges, useDomains, useIncidents, useMonitors } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import {
  Favicon,
  GLOW,
  healthTone,
  PageHeader,
  Section,
  StatusDot,
  ToneText,
  UptimeStrip,
  type Tone,
} from "@/components/status";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { daysUntil, formatShort, parseDate, pct, relativeDays } from "@/lib/format";
import { cn } from "@/lib/utils";

function Stat({ label, value, hint, tone, to }: { label: string; value: React.ReactNode; hint: React.ReactNode; tone: Tone; to: string }) {
  return (
    <Link to={to} className="group rounded-xl outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
      <Card className="relative gap-0 overflow-hidden px-5 py-4 transition-colors group-hover:bg-muted/30">
        <div aria-hidden className={cn("pointer-events-none absolute -inset-x-16 -top-24 h-44", GLOW[tone])} />
        <div className="relative text-[10px] tracking-[0.08em] text-foreground/75 uppercase">{label}</div>
        <div className="relative mt-2 text-3xl font-semibold tracking-tight">{value}</div>
        <div className="relative mt-1 text-[13px] text-muted-foreground">{hint}</div>
      </Card>
    </Link>
  );
}

const kindIcon = { domain: IconWorld, cert: IconCertificate, maintenance: IconTool, incident: IconAlertTriangle };
const toneMap = { red: "red", amber: "orange", green: "green", slate: "slate" } as const;
const noBars = Array.from({ length: 60 }, () => "none" as const);

export function Overview() {
  const domainsQuery = useDomains();
  const monitorsQuery = useMonitors();
  const incidentsQuery = useIncidents();
  const calendarQuery = useCalendar();
  const changesQuery = useChanges();
  const loading = domainsQuery.isPending || monitorsQuery.isPending || incidentsQuery.isPending || calendarQuery.isPending || changesQuery.isPending;
  const error = domainsQuery.error ?? monitorsQuery.error ?? incidentsQuery.error ?? calendarQuery.error ?? changesQuery.error;

  if (loading || error) {
    return <QueryState loading={loading} error={error}>{null}</QueryState>;
  }

  const domains = domainsQuery.data ?? [];
  const monitors = monitorsQuery.data ?? [];
  const incidents = incidentsQuery.data ?? [];
  const calendar = (calendarQuery.data ?? []).map((event) => ({ ...event, date: parseDate(event.startsAt) ?? new Date(0) }));
  const changes = changesQuery.data ?? [];

  const attention = domains.filter((d) => ["critical", "expired", "soon"].includes(d.health));
  const expiring30 = calendar.filter((e) => e.kind !== "maintenance" && daysUntil(e.date) >= 0 && daysUntil(e.date) <= 30);
  const live = monitors.filter((m) => m.status !== "paused");
  const up = live.filter((m) => m.status === "up").length;
  const down = live.filter((m) => m.status === "down").length;
  const open = incidents.filter((i) => i.state === "open");
  const next = calendar.filter((e) => daysUntil(e.date) >= -7).slice(0, 7);

  return (
    <>
      <PageHeader
        title="Overview"
        description={
          down > 0 ? (
            <span>
              <ToneText tone="red">{down} monitor down</ToneText>, {attention.length} domains need attention.
            </span>
          ) : (
            "Everything is operational."
          )
        }
        actions={
          <>
            <Button variant="outline" size="sm" render={<Link to="/monitors?add=1" />} nativeButton={false}>
              <IconHeartbeat /> Add monitor
            </Button>
            <Button size="sm" render={<Link to="/domains?add=1" />} nativeButton={false}>
              <IconPlus /> Add domain
            </Button>
          </>
        }
      />

      <div className="grid grid-cols-2 gap-4 lg:grid-cols-4">
        <Stat label="Domains" value={domains.length} hint={`${attention.length} need attention`} tone={attention.length ? "orange" : "green"} to="/domains" />
        <Stat label="Expiring in 30 days" value={expiring30.length} hint="domains and certificates" tone={expiring30.length ? "orange" : "green"} to="/calendar" />
        <Stat
          label="Monitors up"
          value={
            <>
              {up}
              <span className="text-xl text-muted-foreground">/{live.length}</span>
            </>
          }
          hint={`${monitors.length - live.length} paused`}
          tone={down ? "red" : "green"}
          to="/monitors"
        />
        <Stat label="Open incidents" value={open.length} hint={open.length ? `oldest ${formatShort(parseDate(open.at(-1)?.startedAt))}` : "none"} tone={open.length ? "red" : "green"} to="/monitors" />
      </div>

      <div className="mt-6 grid grid-cols-1 gap-6 lg:grid-cols-3">
        <div className="space-y-6 lg:col-span-2">
          {open.length > 0 && (
            <Section title="Open incidents" icon={IconAlertTriangle} tone="red">
              <div className="space-y-2">
                {open.map((i) => {
                  const m = monitors.find((x) => x.id === i.monitorId);
                  return (
                    <Link
                      key={i.id}
                      to={`/monitors/${i.monitorId}`}
                      className="flex items-center gap-3 rounded-lg border bg-background/60 px-4 py-3 transition-colors hover:bg-muted/50"
                    >
                      <StatusDot status={m?.status ?? "down"} />
                      <div className="min-w-0 flex-1">
                        <div className="truncate font-medium">{i.title}</div>
                        <div className="truncate text-[13px] text-muted-foreground">{i.monitorName ?? m?.name ?? "Monitor incident"}</div>
                      </div>
                      <div className="shrink-0 text-right text-[13px] text-muted-foreground">since {formatShort(parseDate(i.startedAt))}</div>
                    </Link>
                  );
                })}
              </div>
            </Section>
          )}

          <Section
            title="Monitors"
            description="Last 60 checks"
            icon={IconHeartbeat}
            tone={down ? "red" : "green"}
            actions={
              <Button variant="ghost" size="sm" render={<Link to="/monitors" />} nativeButton={false}>
                All monitors <IconArrowRight />
              </Button>
            }
          >
            <div className="divide-y rounded-lg border bg-background/60">
              {monitors.length === 0 ? (
                <p className="px-4 py-6 text-center text-[13px] text-muted-foreground">No monitors yet.</p>
              ) : (
                monitors.slice(0, 7).map((m) => (
                  <Link key={m.id} to={`/monitors/${m.id}`} className="grid grid-cols-[auto_minmax(0,1fr)_auto] items-center gap-x-3 gap-y-2 px-4 py-3 transition-colors hover:bg-muted/40 sm:grid-cols-[auto_minmax(0,12rem)_1fr_auto]">
                    <StatusDot status={m.status} />
                    <div className="min-w-0">
                      <div className="truncate font-medium">{m.name}</div>
                      <div className="truncate font-mono text-xs text-muted-foreground">{m.target}</div>
                    </div>
                    <UptimeStrip bars={m.recent?.length ? m.recent : noBars} height="h-6" className="col-span-3 row-start-2 sm:col-span-1 sm:row-start-auto" label={(i) => `${60 - i} checks ago`} />
                    <div className="col-start-3 row-start-1 w-16 text-right text-[13px] sm:col-start-auto sm:row-start-auto">{m.status === "paused" ? <span className="text-muted-foreground">Paused</span> : pct(m.uptime?.d1)}</div>
                  </Link>
                ))
              )}
            </div>
          </Section>
        </div>

        <div className="space-y-6">
          <Section
            title="What breaks next"
            icon={IconCalendarDue}
            tone="orange"
            actions={
              <Button variant="ghost" size="icon-sm" render={<Link to="/calendar" aria-label="Open calendar" />} nativeButton={false}>
                <IconArrowRight />
              </Button>
            }
          >
            <ol className="space-y-2">
              {next.length === 0 ? (
                <p className="rounded-lg border border-dashed px-4 py-6 text-center text-[13px] text-muted-foreground">No expiry or incident entries in the next week.</p>
              ) : (
                next.map((e) => {
                  const Icon = kindIcon[e.kind];
                  const n = daysUntil(e.date);
                  const to = e.domainName ? `/domains/${e.domainName}` : e.monitorId ? `/monitors/${e.monitorId}` : "/calendar";
                  return (
                    <li key={e.id}>
                      <Link to={to} className="flex items-center gap-3 rounded-lg border bg-background/60 px-3 py-2.5 transition-colors hover:bg-muted/50">
                        <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                        <div className="min-w-0 flex-1">
                          <div className="truncate text-[13px] font-medium">{e.title}</div>
                          <div className="text-xs text-muted-foreground">{formatShort(e.date)}</div>
                        </div>
                        <ToneText tone={toneMap[e.tone]} className="shrink-0 text-[13px] font-medium">
                          {n < 0 ? `${-n} d overdue` : relativeDays(e.date)}
                        </ToneText>
                      </Link>
                    </li>
                  );
                })
              )}
            </ol>
          </Section>

          <Section title="Recent changes" icon={IconGitCompare}>
            <ol className="relative space-y-4 border-l pl-4">
              {changes.length === 0 ? (
                <p className="text-[13px] text-muted-foreground">No confirmed changes yet. The first snapshot is the baseline.</p>
              ) : (
                changes.slice(0, 8).map((c) => {
                  const item = domains.find((x) => x.domain.name === c.domainName);
                  return (
                    <li key={c.id} className="relative">
                      <span className={cn("absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-background", healthTone[item?.health ?? "unknown"] === "red" ? "bg-red-500" : "bg-foreground/40")} />
                      <Link to={`/domains/${c.domainName}#changes`} className="flex items-center gap-1.5 font-mono text-[13px] font-medium hover:underline">
                        <Favicon domain={c.domainName} /> {c.domainName}
                      </Link>
                      <p className="mt-0.5 text-[13px] text-muted-foreground">{c.section} changed at {c.path}</p>
                      <p className="mt-0.5 text-xs text-muted-foreground/80">{formatShort(parseDate(c.confirmedAt))}</p>
                    </li>
                  );
                })
              )}
            </ol>
          </Section>
        </div>
      </div>
    </>
  );
}

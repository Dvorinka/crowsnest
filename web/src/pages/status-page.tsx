import { IconAlertTriangle, IconCheck, IconCircleCheck, IconCopy, IconTool } from "@tabler/icons-react";
import { useState } from "react";
import { useParams } from "react-router";

import { usePublicStatus } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { GLOW, Mark, StatusDot, ToneText, UptimeStrip, type Tone } from "@/components/status";
import type { Bar, MonitorStatus } from "@/lib/types";
import { Card } from "@/components/ui/card";
import { DAY, formatDate, pct, parseDate } from "@/lib/format";
import { cn } from "@/lib/utils";

const dayLabel = (i: number) => formatDate(new Date(Date.now() - (89 - i) * DAY)).replace(/, \d{4}$/, "");


function BadgeRow({ label, url }: { label: string; url: string }) {
  const [copied, setCopied] = useState(false);
  const markdown = `![${label}](${url})`;
  return (
    <div className="flex items-center gap-3">
      <img src={url} alt={label} className="h-5 shrink-0" loading="lazy" />
      <span className="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground">{markdown}</span>
      <button type="button" aria-label={`Copy ${label} badge markdown`} className="shrink-0 rounded-md p-1 text-muted-foreground hover:text-foreground" onClick={() => { void navigator.clipboard?.writeText(markdown); setCopied(true); setTimeout(() => setCopied(false), 1400); }}>
        {copied ? <IconCheck className="size-4 text-success-foreground" /> : <IconCopy className="size-4" />}
      </button>
    </div>
  );
}

export function StatusPage() {
  const { slug } = useParams();
  const query = usePublicStatus(slug);
  if (query.isPending || query.error) {
    return (
      <div className="flex min-h-dvh items-center justify-center px-4">
        <div className="w-full max-w-md"><QueryState loading={query.isPending} error={query.error}>{null}</QueryState></div>
      </div>
    );
  }
  const page = query.data;
  if (!page) return null;
  const groups = page.groups ?? [];
  const shown = groups.flatMap((group) => group.monitors ?? []);
  const down = shown.filter((monitor) => monitor.status === "down").length;
  const degraded = shown.filter((monitor) => monitor.status === "degraded").length;
  const maintenance = shown.filter((monitor) => monitor.maintenance).length;
  const tone: Tone = down ? "red" : degraded ? "orange" : maintenance ? "slate" : "green";
  const headline = down ? "Partial outage" : degraded ? "Degraded performance" : maintenance ? "Maintenance in progress" : "All systems operational";
  const incidents = page.incidents ?? [];
  const active = incidents.filter((incident) => incident.state === "open");
  const resolved = incidents.filter((incident) => incident.state === "resolved");
  const updated = parseDate(page.updatedAt);

  return (
    <div className="min-h-dvh">
      <header className="mx-auto flex max-w-3xl items-center gap-3 px-4 pt-10 pb-6">
        <span className="inline-flex size-9 items-center justify-center rounded-lg bg-foreground text-sm font-semibold text-background">{page.title.slice(0, 2).toUpperCase()}</span>
        <div className="flex-1">
          <div className="font-semibold">{page.title}</div>
          <div className="text-[13px] text-muted-foreground">Service status</div>
        </div>
      </header>

      <main className="mx-auto max-w-3xl space-y-6 px-4 pb-16">
        <Card className="relative gap-0 overflow-hidden px-6 py-6">
          <div aria-hidden className={cn("pointer-events-none absolute -inset-x-20 -top-28 h-64", GLOW[tone])} />
          <div className="relative flex items-center gap-3">
            {tone === "green" ? <IconCircleCheck className="size-7 text-success-foreground" aria-hidden /> : tone === "slate" ? <IconTool className="size-7 text-muted-foreground" aria-hidden /> : <IconAlertTriangle className={cn("size-7", tone === "red" ? "text-danger-foreground" : "text-warning-foreground")} aria-hidden />}
            <div>
              <h1 className="text-xl font-semibold tracking-tight">{headline}</h1>
              <p className="text-[13px] text-muted-foreground">Updated {updated?.toISOString().slice(11, 16) ?? "--:--"} UTC</p>
            </div>
          </div>
        </Card>

        {active.length > 0 && (
          <Card className="gap-3 px-6 py-5">
            <h2 className="text-[10px] tracking-[0.08em] text-foreground/75 uppercase">Active incidents</h2>
            {active.map((incident) => (
              <div key={incident.id}>
                <div className="font-medium">{incident.title}</div>
                <p className="mt-1 text-[13px] text-muted-foreground"><ToneText tone="orange" className="font-medium">Investigating</ToneText> - Started {formatDate(parseDate(incident.startedAt))}.</p>
              </div>
            ))}
          </Card>
        )}

        {groups.map((group) => (
          <Card key={group.name} className="gap-0 divide-y overflow-hidden py-0">
            <h2 className="px-6 py-3 text-[10px] tracking-[0.08em] text-foreground/75 uppercase">{group.name}</h2>
            {(group.monitors ?? []).map((monitor, index) => {
              const bars = (monitor.history ?? []) as Bar[];
              return (
                <div key={monitor.id ?? `${group.name}-${index}`} className="px-6 py-4">
                  <div className="mb-2 flex items-center gap-2.5">
                    <StatusDot status={(monitor.status ?? "paused") as MonitorStatus} />
                    <span className="flex-1 truncate font-medium">{monitor.name}</span>
                    {monitor.maintenance && <span className="rounded-full border px-2 py-0.5 text-[11px] text-muted-foreground">Maintenance</span>}
                    <span className="text-[13px] text-muted-foreground">{pct(monitor.uptime?.d90)} uptime</span>
                  </div>
                  <UptimeStrip bars={bars} height="h-8" label={dayLabel} />
                </div>
              );
            })}
          </Card>
        ))}
        {groups.length > 0 && <div className="-mt-3 flex justify-between px-1 text-xs text-muted-foreground"><span>90 days ago</span><span>Today</span></div>}

        <Card className="gap-4 px-6 py-5">
          <h2 className="text-[10px] tracking-[0.08em] text-foreground/75 uppercase">Past incidents</h2>
          {resolved.map((incident) => (
            <div key={incident.id} className="border-l-2 border-success-border pl-3">
              <div className="font-medium">{incident.title}</div>
              <p className="mt-0.5 text-[13px] text-muted-foreground">{incident.resolvedAt ? `Resolved ${formatDate(parseDate(incident.resolvedAt))}.` : "Resolved."} Started {formatDate(parseDate(incident.startedAt))}.</p>
            </div>
          ))}
          {resolved.length === 0 && <p className="text-[13px] text-muted-foreground">No incidents in the last 90 days.</p>}
        </Card>

        <Card className="gap-3 px-6 py-5">
          <h2 className="text-[10px] tracking-[0.08em] text-foreground/75 uppercase">Badges</h2>
          <BadgeRow label="status" url={`${window.location.origin}/api/v1/public/badge/status/${page.slug}.svg`} />
          {shown.map((monitor) => monitor.id && <BadgeRow key={monitor.id} label={`${monitor.name} uptime`} url={`${window.location.origin}/api/v1/public/badge/monitor/${monitor.id}.svg`} />)}
        </Card>

        <footer className="flex items-center justify-center gap-1.5 pt-4 text-xs text-muted-foreground">
          Powered by
          <a href="https://github.com/Dvorinka/crowsnest" className="inline-flex items-center gap-1 font-medium text-foreground/80 hover:text-foreground"><Mark className="size-3.5" /> crowsnest</a>
        </footer>
      </main>
    </div>
  );
}

import {
  IconAlertTriangle,
  IconCircleCheck,
  IconCircleDashed,
  IconCircleX,
  IconClockExclamation,
  IconPlayerPause,
} from "@tabler/icons-react";
import { useState } from "react";

import { Badge } from "@/components/ui/badge";
import { Card, CardTitle } from "@/components/ui/card";
import type { Bar, Health, MonitorStatus } from "@/lib/types";
import { cn } from "@/lib/utils";

/** crowsnest mark. Mast and basket follow the text colour; the pennant is always status green. */
export function Mark({ className }: { className?: string }) {
  return (
    <svg viewBox="0 0 48 48" aria-hidden className={className}>
      <path d="M24 5 Q34 3 42 8 Q34 13 24 16 Z" fill="#22c55e" />
      <rect x="21" y="3" width="6" height="41" rx="3" fill="currentColor" />
      <path d="M10 20 H38 L34.5 32 H13.5 Z" fill="currentColor" />
    </svg>
  );
}

/** Stored domain favicon with a letter fallback while the first fetch is pending. */
export function Favicon({ domain, className }: { domain: string; className?: string }) {
  const [failed, setFailed] = useState(false);
  const src = `${import.meta.env.VITE_API_URL ?? "/api/v1"}/domains/${encodeURIComponent(domain)}/favicon`;
  return (
    <span
      aria-hidden
      className={cn(
        "relative inline-flex size-4 shrink-0 items-center justify-center overflow-hidden rounded-[4px] border bg-muted font-mono text-[9px] font-semibold text-foreground/80 uppercase",
        className,
      )}
    >
      {domain[0]}
      {!failed && <img src={src} alt="" className="absolute inset-0 size-full object-cover" loading="lazy" onError={() => setFailed(true)} />}
    </span>
  );
}

// Glow behind cards and sections, keyed by status (ported idea: domainstack GLOW_CLASSES).
export const GLOW = {
  green: "glow-accent-green/15",
  orange: "glow-accent-orange/15",
  red: "glow-accent-red/15",
  slate: "glow-accent-slate/15",
} as const;
export type Tone = keyof typeof GLOW;

export const healthTone: Record<Health, Tone> = {
  healthy: "green",
  soon: "orange",
  critical: "red",
  expired: "red",
  unverified: "slate",
  unknown: "slate",
};
export const monitorTone: Record<MonitorStatus, Tone> = { up: "green", degraded: "orange", down: "red", paused: "slate" };

const toneText: Record<Tone, string> = {
  green: "text-success-foreground",
  orange: "text-warning-foreground",
  red: "text-danger-foreground",
  slate: "text-muted-foreground",
};
const toneBadge: Record<Tone, string> = {
  green: "border-success-border bg-success text-success-foreground",
  orange: "border-warning-border bg-warning text-warning-foreground",
  red: "border-danger-border bg-danger text-danger-foreground",
  slate: "border-border bg-muted text-muted-foreground",
};

const healthMeta: Record<Health, { label: string; icon: typeof IconCircleCheck }> = {
  healthy: { label: "Healthy", icon: IconCircleCheck },
  soon: { label: "Expiring soon", icon: IconClockExclamation },
  critical: { label: "Critical", icon: IconAlertTriangle },
  expired: { label: "Expired", icon: IconCircleX },
  unverified: { label: "Unverified", icon: IconCircleDashed },
  unknown: { label: "No data", icon: IconCircleDashed },
};

export function HealthBadge({ health }: { health: Health }) {
  const { label, icon: Icon } = healthMeta[health];
  return (
    <Badge variant="outline" className={toneBadge[healthTone[health]]}>
      <Icon aria-hidden />
      {label}
    </Badge>
  );
}

const monitorMeta: Record<MonitorStatus, { label: string; icon: typeof IconCircleCheck }> = {
  up: { label: "Up", icon: IconCircleCheck },
  degraded: { label: "Degraded", icon: IconAlertTriangle },
  down: { label: "Down", icon: IconCircleX },
  paused: { label: "Paused", icon: IconPlayerPause },
};

export function MonitorBadge({ status }: { status: MonitorStatus }) {
  const { label, icon: Icon } = monitorMeta[status];
  return (
    <Badge variant="outline" className={toneBadge[monitorTone[status]]}>
      <Icon aria-hidden />
      {label}
    </Badge>
  );
}

const dotColor: Record<Tone, string> = {
  green: "bg-green-500",
  orange: "bg-amber-500",
  red: "bg-red-500",
  slate: "bg-muted-foreground/50",
};

/** Live status dot. Up pulses gently; the label is for screen readers (never colour alone). */
export function StatusDot({ status, className }: { status: MonitorStatus; className?: string }) {
  const tone = monitorTone[status];
  return (
    <span className={cn("relative inline-flex size-2.5 shrink-0", className)}>
      {status !== "paused" && (
        <span className={cn("absolute inset-0 rounded-full opacity-40 motion-safe:animate-ping", dotColor[tone], status === "up" && "[animation-duration:2.5s]")} />
      )}
      <span className={cn("relative inline-flex size-2.5 rounded-full", dotColor[tone])} />
      <span className="sr-only">{monitorMeta[status].label}</span>
    </span>
  );
}

export function ToneText({ tone, className, children }: { tone: Tone; className?: string; children: React.ReactNode }) {
  return <span className={cn(toneText[tone], className)}>{children}</span>;
}

const barColor: Record<Bar, string> = {
  up: "bg-green-500",
  degraded: "bg-amber-500",
  down: "bg-red-500",
  none: "bg-muted-foreground/20",
};
const barLabel: Record<Bar, string> = { up: "Operational", degraded: "Degraded", down: "Outage", none: "No data" };

/**
 * One bar per interval, one shared hover label (a tooltip per bar would mount
 * thousands of popups on the monitors page).
 */
export function UptimeStrip({
  bars,
  label,
  className,
  height = "h-7",
}: {
  bars: Bar[];
  label: (i: number) => string;
  className?: string;
  height?: string;
}) {
  const [hover, setHover] = useState<number | null>(null);
  const bar = hover == null ? null : bars[hover];
  return (
    <div className={cn("relative", className)} onPointerLeave={() => setHover(null)}>
      <div
        className={cn("flex items-stretch gap-px sm:gap-[2px]", height)}
        role="img"
        aria-label={`${bars.filter((b) => b === "up").length} of ${bars.length} intervals operational`}
      >
        {bars.map((b, i) => (
          <span
            key={i}
            onPointerEnter={() => setHover(i)}
            className={cn(
              "min-w-[2px] flex-1 rounded-[2px] transition-opacity duration-150",
              barColor[b],
              hover != null && hover !== i && "opacity-40",
            )}
          />
        ))}
      </div>
      {bar && hover != null && (
        <div
          className="pointer-events-none absolute bottom-full z-20 mb-2 -translate-x-1/2 rounded-md border bg-popover px-2.5 py-1.5 text-xs whitespace-nowrap text-popover-foreground shadow-md"
          style={{ left: `${((hover + 0.5) / bars.length) * 100}%` }}
        >
          <div className="font-medium">{barLabel[bar]}</div>
          <div className="text-muted-foreground">{label(hover)}</div>
        </div>
      )}
    </div>
  );
}

/** Label/value row used inside dashboard cards (domainstack InfoRow). */
export function InfoRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div className="flex items-center justify-between gap-3 rounded-lg border bg-background/60 px-3 py-2">
      <span className="flex shrink-0 items-center text-[10px] leading-[1.2] tracking-[0.08em] text-foreground/75 uppercase dark:text-foreground/80">
        {label}
      </span>
      <span className="flex min-w-0 items-center justify-end gap-1.5 truncate text-[13px] leading-[1.2] text-foreground/95">
        {children}
      </span>
    </div>
  );
}

/** Report key/value tile (domainstack KeyValue). */
export function KeyValue({
  label,
  value,
  leading,
  trailing,
  mono,
}: {
  label: string;
  value: React.ReactNode;
  leading?: React.ReactNode;
  trailing?: React.ReactNode;
  mono?: boolean;
}) {
  return (
    <div className="flex h-16 min-w-0 items-center justify-between gap-4 rounded-lg border bg-background/60 px-4 py-3 backdrop-blur-lg">
      <div className="flex min-w-0 flex-col space-y-1.5">
        <div className="pt-1 text-[10px] leading-none tracking-[0.08em] text-foreground/75 uppercase dark:text-foreground/80">
          {label}
        </div>
        <div className={cn("inline-flex min-w-0 items-center gap-1.5 text-[13px] text-foreground/95", mono && "font-mono")}>
          {leading}
          <span className="min-w-0 truncate">{value}</span>
        </div>
      </div>
      {trailing ? <div className="flex shrink-0 items-center gap-2">{trailing}</div> : null}
    </div>
  );
}

/** Card with a status glow and an icon title (domainstack ReportSection). */
export function Section({
  id,
  title,
  description,
  icon: Icon,
  tone = "slate",
  actions,
  children,
  className,
}: {
  id?: string;
  title: string;
  description?: string;
  icon?: React.ElementType;
  tone?: Tone;
  actions?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <section id={id} className="scroll-mt-32">
      <Card className={cn("relative gap-0 overflow-hidden py-0", className)}>
        <div aria-hidden className={cn("pointer-events-none absolute -inset-x-20 -top-20 h-52", GLOW[tone])} />
        <div className="relative flex items-center gap-2 p-5">
          {Icon && (
            <span className="inline-flex size-8 shrink-0 items-center justify-center rounded-full bg-primary/5 [&_svg]:size-4">
              <Icon aria-hidden />
            </span>
          )}
          <div className="min-w-0 flex-1">
            <CardTitle className="text-base">{title}</CardTitle>
            {description && <p className="mt-1 text-[13px] text-muted-foreground">{description}</p>}
          </div>
          {actions}
        </div>
        <div className="relative px-5 pb-5">{children}</div>
      </Card>
    </section>
  );
}

export function PageHeader({ title, description, actions }: { title: string; description?: React.ReactNode; actions?: React.ReactNode }) {
  return (
    <div className="mb-6 flex flex-wrap items-end justify-between gap-4">
      <div>
        <h1 className="text-2xl font-semibold tracking-tight">{title}</h1>
        {description && <p className="mt-1 text-muted-foreground">{description}</p>}
      </div>
      {actions && <div className="flex flex-wrap items-center gap-2">{actions}</div>}
    </div>
  );
}

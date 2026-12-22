import {
  IconAlertTriangle,
  IconCircleCheck,
  IconCircleDashed,
  IconCircleX,
  IconClockExclamation,
  IconPlayerPause,
} from "@tabler/icons-react";
import { useState } from "react";

import { Mark as KitMark, Pennant, type Status } from "@/components/pennant/kit";
import type { Bar, Health, MonitorStatus } from "@/lib/types";
import { cn } from "@/lib/utils";

/** crowsnest mark sized by class (standalone screens). The shell uses Mark from the kit directly. */
export function Mark({ className }: { className?: string }) {
  return (
    <span className={cn("inline-flex [&>svg]:size-full", className)}>
      <KitMark size={48} />
    </span>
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
        "relative inline-flex size-4 shrink-0 items-center justify-center overflow-hidden rounded-[4px] border bg-muted font-mono text-[9px] font-semibold text-foreground/80",
        className,
      )}
    >
      {domain[0]?.toUpperCase()}
      {!failed && <img src={src} alt="" className="absolute inset-0 size-full object-cover" loading="lazy" onError={() => setFailed(true)} />}
    </span>
  );
}

/** Status tone of the v1.0 helpers. Maps onto the pennant states. */
export type Tone = "green" | "orange" | "red" | "slate";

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
// Pennant pills: wash background plus the status ink; the flag carries state for colour-blind readers.
const tonePill: Record<Tone, string> = { green: "pill up", orange: "pill warn", red: "pill down", slate: "pill" };
const toneFlag: Record<Tone, Status> = { green: "up", orange: "warn", red: "down", slate: "off" };

const healthMeta: Record<Health, { label: string; icon: typeof IconCircleCheck }> = {
  healthy: { label: "Healthy", icon: IconCircleCheck },
  soon: { label: "Expiring soon", icon: IconClockExclamation },
  critical: { label: "Critical", icon: IconAlertTriangle },
  expired: { label: "Expired", icon: IconCircleX },
  unverified: { label: "Unverified", icon: IconCircleDashed },
  unknown: { label: "No data", icon: IconCircleDashed },
};

export function HealthBadge({ health }: { health: Health }) {
  const { label } = healthMeta[health];
  const tone = healthTone[health];
  return (
    <span className={tonePill[tone]}>
      <Pennant status={toneFlag[tone]} size={11} />
      {label}
    </span>
  );
}

const monitorMeta: Record<MonitorStatus, { label: string; icon: typeof IconCircleCheck }> = {
  up: { label: "Up", icon: IconCircleCheck },
  degraded: { label: "Degraded", icon: IconAlertTriangle },
  down: { label: "Down", icon: IconCircleX },
  paused: { label: "Paused", icon: IconPlayerPause },
};

export function MonitorBadge({ status }: { status: MonitorStatus }) {
  const { label } = monitorMeta[status];
  const tone = monitorTone[status];
  return (
    <span className={tonePill[tone]}>
      <Pennant status={toneFlag[tone]} size={11} />
      {label}
    </span>
  );
}

/** Status flag: colour plus angle, so state never relies on colour alone. The label is for screen readers. */
export function StatusDot({ status, className }: { status: MonitorStatus; className?: string }) {
  return (
    <span className={cn("inline-flex shrink-0", className)}>
      <Pennant status={toneFlag[monitorTone[status]]} size={13} wave={status === "down"} label={monitorMeta[status].label} />
    </span>
  );
}

export function ToneText({ tone, className, children }: { tone: Tone; className?: string; children: React.ReactNode }) {
  return <span className={cn(toneText[tone], className)}>{children}</span>;
}

const barColor: Record<Bar, string> = {
  up: "bg-up/35 hover:bg-up/85",
  degraded: "bg-warn-fill",
  down: "bg-down",
  none: "bg-raise-3",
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
              hover === i && b === "up" && "bg-up opacity-100",
            )}
          />
        ))}
      </div>
      {bar && hover != null && (
        <div
          className="pointer-events-none absolute bottom-full z-20 mb-2 -translate-x-1/2 rounded-lg border border-line-2 bg-raise-3 px-2.5 py-1.5 text-xs whitespace-nowrap text-foreground shadow-lg"
          style={{ left: `${((hover + 0.5) / bars.length) * 100}%` }}
        >
          <div className="font-medium">{barLabel[bar]}</div>
          <div className="text-text-3">{label(hover)}</div>
        </div>
      )}
    </div>
  );
}

/** One fact per row with a 1px line between rows. Wrap a group in <dl className="rows-kv">. */
export function InfoRow({ label, children }: { label: string; children: React.ReactNode }) {
  return (
    <div>
      <dt>{label}</dt>
      <dd>{children}</dd>
    </div>
  );
}

/** One fact in a grid of cells. Wrap a group in <dl className="kv">. */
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
    <div className="kv-i">
      <dt>{label}</dt>
      <dd className={mono ? "mono" : undefined}>
        {leading}
        <span className="min-w-0 truncate">{value}</span>
        {trailing ? <span className="ml-auto flex shrink-0 items-center gap-2">{trailing}</span> : null}
      </dd>
    </div>
  );
}

/** A Card with an id for in-page links. Same markup as Card in components/pennant/kit. */
export function Section({
  id,
  title,
  description,
  actions,
  children,
  className,
}: {
  id?: string;
  title: string;
  description?: React.ReactNode;
  actions?: React.ReactNode;
  children: React.ReactNode;
  className?: string;
}) {
  return (
    <section id={id} className={cn("card scroll-mt-32", className)}>
      <header className="card-h">
        <div className="min-w-0">
          <h2>{title}</h2>
          {description && <p className="card-d">{description}</p>}
        </div>
        <span className="grow" />
        {actions}
      </header>
      <div className="card-b">{children}</div>
    </section>
  );
}

/** Page title row: h1 plus one sentence that answers first. Same as <header className="ph">. */
export function PageHeader({ title, description, actions }: { title: string; description?: React.ReactNode; actions?: React.ReactNode }) {
  return (
    <header className="ph">
      <div>
        <h1>{title}</h1>
        {description && <p>{description}</p>}
      </div>
      {actions && (
        <>
          <span className="grow" />
          <div className="flex flex-wrap items-center gap-2">{actions}</div>
        </>
      )}
    </header>
  );
}

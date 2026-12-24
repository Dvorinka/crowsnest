// Pure helpers for the Home page signals. Deliberately no runtime imports so
// node --experimental-strip-types can exercise them directly in web/tests.

export type SignalStatus = "up" | "warn" | "down" | "off";

export type SignalEntity = {
  id: string;
  kind: string;
  name: string;
  status: SignalStatus;
  value: string;
};

/** Lower numbers sort first: down, warn, up, then paused or no data. */
export const signalRank: Record<SignalStatus, number> = { down: 0, warn: 1, up: 2, off: 3 };

/**
 * Days until expiry read from an entity value such as "expires in 12 days".
 * Negative means already expired. Null when no date is known ("no expiry data",
 * "unverified"), so a missing value is never treated as zero or as healthy.
 */
export function expiryDays(value: string): number | null {
  const match = value.match(/(-?\d+)\s*days?/);
  if (match) return Number(match[1]);
  return null;
}

/**
 * "Runs out next": domain and certificate entities with a known expiry date,
 * soonest first, overdue before upcoming. Entities without a date are excluded
 * rather than ranked as if they expired last.
 */
export function runsOutNext<T extends SignalEntity>(list: readonly T[], limit = 6): { entity: T; days: number }[] {
  return list
    .filter((e) => e.kind === "domain" || e.kind === "cert")
    .map((e) => ({ entity: e, days: expiryDays(e.value) }))
    .filter((r): r is { entity: T; days: number } => r.days !== null)
    .sort((a, b) => a.days - b.days || a.entity.name.localeCompare(b.entity.name))
    .slice(0, limit);
}

/**
 * Worst-first rank for the project cards. A project whose signals failed to
 * load ranks with "warn" (it needs a person) instead of sinking below healthy
 * projects, and it is never rendered as healthy.
 */
export function projectOrderRank(status: SignalStatus, readFailed: boolean): number {
  if (readFailed) return signalRank.warn;
  return signalRank[status];
}

export type ChartChange = { occurredAt: string; kind: string; version?: string | null; title: string };
export type DomainChange = { confirmedAt: string; domainName: string; section: string };
export type ChartMark = { min: number; label: string };

/**
 * Deploy and confirmed-domain change markers on the Home response-time chart.
 * Minutes share the local-day axis used by `minutesOf`; events before the
 * chart window are dropped so old markers never pile up on the left edge.
 */
export function chartMarks(events: readonly ChartChange[], domains: readonly DomainChange[], t0: number, limit = 6): ChartMark[] {
  const day = new Date();
  day.setHours(0, 0, 0, 0);
  const base = day.getTime();
  const marks: ChartMark[] = [
    ...events.map((c) => ({ min: (new Date(c.occurredAt).getTime() - base) / 60000, label: c.version ? `${c.kind} ${c.version}` : c.title })),
    ...domains.map((c) => ({ min: (new Date(c.confirmedAt).getTime() - base) / 60000, label: `${c.domainName} ${c.section}` })),
  ];
  return marks
    .filter((m) => Number.isFinite(m.min) && m.min >= t0)
    .sort((a, b) => a.min - b.min || a.label.localeCompare(b.label))
    .slice(0, limit);
}

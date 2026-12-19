import { NOW, daysUntil } from "@/fixtures";

const dateFmt = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" });
const shortFmt = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", timeZone: "UTC" });

export const formatDate = (d: Date) => dateFmt.format(d);
export const formatShort = (d: Date) => shortFmt.format(d);

export function relativeDays(d: Date) {
  const n = daysUntil(d);
  if (n === 0) return "today";
  if (n < 0) return `${-n} d ago`;
  if (n < 60) return `in ${n} d`;
  if (n < 365) return `in ${Math.round(n / 30)} mo`;
  return `in ${(n / 365).toFixed(1)} y`;
}

export const isToday = (d: Date) => d.toISOString().slice(0, 10) === NOW.toISOString().slice(0, 10);

export const pct = (n: number) => `${n >= 99.995 ? "100" : n.toFixed(2)}%`;

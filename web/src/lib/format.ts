const dateFmt = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" });
const shortFmt = new Intl.DateTimeFormat("en", { month: "short", day: "numeric", timeZone: "UTC" });

export const DAY = 86_400_000;
export const daysUntil = (d: Date | null | undefined) => (d ? Math.ceil((d.getTime() - Date.now()) / DAY) : Number.POSITIVE_INFINITY);
export const formatDate = (d: Date | null | undefined) => (d ? dateFmt.format(d) : "-");
export const formatShort = (d: Date | null | undefined) => (d ? shortFmt.format(d) : "-");

export function relativeDays(d: Date | null | undefined) {
  if (!d) return "-";
  const n = daysUntil(d);
  if (n === 0) return "today";
  if (n < 0) return `${-n} d ago`;
  if (n < 60) return `in ${n} d`;
  if (n < 365) return `in ${Math.round(n / 30)} mo`;
  return `in ${(n / 365).toFixed(1)} y`;
}

export const isToday = (d: Date) => d.toISOString().slice(0, 10) === new Date().toISOString().slice(0, 10);
export const pct = (n: number | null | undefined) => (n == null ? "-" : `${n >= 99.995 ? "100" : n.toFixed(2)}%`);
export const parseDate = (value: string | null | undefined) => (value ? new Date(value) : null);

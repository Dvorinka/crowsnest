import { pluralCategory, tr, type Translate } from "./translate.ts";

const dateFormats = new Map<string, { date: Intl.DateTimeFormat; short: Intl.DateTimeFormat; month: Intl.DateTimeFormat }>();

function formats(locale: string) {
  let entry = dateFormats.get(locale);
  if (!entry) {
    entry = {
      date: new Intl.DateTimeFormat(locale, { month: "short", day: "numeric", year: "numeric", timeZone: "UTC" }),
      short: new Intl.DateTimeFormat(locale, { month: "short", day: "numeric", timeZone: "UTC" }),
      month: new Intl.DateTimeFormat(locale, { month: "long", year: "numeric", timeZone: "UTC" }),
    };
    dateFormats.set(locale, entry);
  }
  return entry;
}

export const DAY = 86_400_000;
export const daysUntil = (d: Date | null | undefined) => (d ? Math.ceil((d.getTime() - Date.now()) / DAY) : Number.POSITIVE_INFINITY);
export const formatDate = (d: Date | null | undefined, locale = "en") => (d ? formats(locale).date.format(d) : "-");
export const formatShort = (d: Date | null | undefined, locale = "en") => (d ? formats(locale).short.format(d) : "-");
export const formatMonthYear = (d: Date | null | undefined, locale = "en") => (d ? formats(locale).month.format(d) : "-");

export function relativeDays(d: Date | null | undefined, t?: Translate) {
  if (!d) return "-";
  const n = daysUntil(d);
  if (n === 0) return tr(t, "calendar.relativeToday", "today");
  if (n < 0) {
    const count = -n;
    const category = pluralCategory(count);
    const fallback = `${count} d ago`;
    return category === "one"
      ? tr(t, "calendar.relativeAgoDayOne", fallback, { n: count })
      : category === "few"
        ? tr(t, "calendar.relativeAgoDaysFew", fallback, { n: count })
        : tr(t, "calendar.relativeAgoDaysMany", fallback, { n: count });
  }
  if (n < 60) {
    const category = pluralCategory(n);
    const fallback = `in ${n} d`;
    return category === "one"
      ? tr(t, "calendar.relativeInDayOne", fallback, { n })
      : category === "few"
        ? tr(t, "calendar.relativeInDaysFew", fallback, { n })
        : tr(t, "calendar.relativeInDaysMany", fallback, { n });
  }
  if (n < 365) {
    const months = Math.round(n / 30);
    const category = pluralCategory(months);
    const fallback = `in ${months} mo`;
    return category === "one"
      ? tr(t, "calendar.relativeInMonthOne", fallback, { n: months })
      : category === "few"
        ? tr(t, "calendar.relativeInMonthsFew", fallback, { n: months })
        : tr(t, "calendar.relativeInMonthsMany", fallback, { n: months });
  }
  const years = (n / 365).toFixed(1);
  return Number(years) < 1.5
    ? tr(t, "calendar.relativeInYear", `in ${years} y`, { n: years })
    : tr(t, "calendar.relativeInYears", `in ${years} y`, { n: years });
}

export const isToday = (d: Date) => d.toISOString().slice(0, 10) === new Date().toISOString().slice(0, 10);
export const pct = (n: number | null | undefined) => (n == null ? "-" : `${n >= 99.995 ? "100" : n.toFixed(2)}%`);
export const parseDate = (value: string | null | undefined) => (value ? new Date(value) : null);

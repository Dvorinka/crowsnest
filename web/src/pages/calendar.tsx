import { DateTimeField } from "@/components/ui/date-time-field";
import { Select } from "@/components/ui/select";
import { IconAlertTriangle, IconCalendarPlus, IconCertificate, IconCheck, IconChevronLeft, IconChevronRight, IconCopy, IconPlus, IconTool, IconTrash, IconWorld } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";

import { useCalendar, useCreateAPIKey, useCreateMaintenanceWindow, useDeleteMaintenanceWindow, useDomains, useMonitors, type CalendarEvent } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { PageHeader, ToneText } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Card, Seg } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { DAY, daysUntil, formatMonthYear, formatShort, isToday, parseDate, relativeDays } from "@/lib/format";
import { cn } from "@/lib/utils";
import { useTranslate } from "@/lib/i18n";

const KINDS = [
  { key: "domain", labelKey: "calendar.domainExpiry", icon: IconWorld },
  { key: "cert", labelKey: "calendar.certificates", icon: IconCertificate },
  { key: "maintenance", labelKey: "calendar.maintenanceLabel", icon: IconTool },
  { key: "incident", labelKey: "calendar.incidents", icon: IconAlertTriangle },
] as const;
const kindIcon = { domain: IconWorld, cert: IconCertificate, maintenance: IconTool, incident: IconAlertTriangle };
const toneMap = { red: "red", amber: "orange", green: "green", slate: "slate" } as const;
const chip: Record<CalendarEvent["tone"], string> = {
  red: "border-danger-border bg-danger text-danger-foreground",
  amber: "border-warning-border bg-warning text-warning-foreground",
  green: "border-success-border bg-success text-success-foreground",
  slate: "border-border bg-muted text-muted-foreground",
};
function weekdaysFor(locale: string) {
  const fmt = new Intl.DateTimeFormat(locale, { weekday: "short", timeZone: "UTC" });
  const monday = Date.UTC(2024, 0, 1);
  return Array.from({ length: 7 }, (_, i) => fmt.format(new Date(monday + i * DAY)));
}
const key = (d: Date) => d.toISOString().slice(0, 10);
const eventLink = (e: CalendarEvent) => (e.domainName ? `/domains/${e.domainName}` : e.monitorId ? `/monitors/${e.monitorId}` : "/calendar");

function SubscribeButton() {
  const { t } = useTranslate();
  const create = useCreateAPIKey();
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const token = create.data?.token ?? "";
  const feedURL = token ? `${window.location.origin}/api/v1/calendar.ics?token=${encodeURIComponent(token)}` : "";
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        <IconCalendarPlus /> {t("calendar.subscribeICS")}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("calendar.calendarFeed")}</DialogTitle>
            <DialogDescription>{t("calendar.feedDesc")}</DialogDescription>
          </DialogHeader>
          {token ? (
            <div className="space-y-3">
              <div className="flex items-center gap-1 rounded-md bg-muted px-2.5 py-2 font-mono text-xs">
                <span className="min-w-0 flex-1 truncate">{feedURL}</span>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  aria-label={t("calendar.copyFeedUrl")}
                  onClick={() => {
                    void navigator.clipboard?.writeText(feedURL);
                    setCopied(true);
                    setTimeout(() => setCopied(false), 1400);
                  }}
                >
                  {copied ? <IconCheck /> : <IconCopy />}
                </Button>
              </div>
              <span className="sr-only" role="status" aria-live="polite">{copied ? t("common.copied") : ""}</span>
              <p className="text-[13px] text-muted-foreground">{t("calendar.storeURL")}</p>
            </div>
          ) : (
            <p className="text-[13px] text-muted-foreground">{t("calendar.generateKey")}</p>
          )}
          {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>{t("common.close")}</Button>
            {!token && (
              <Button disabled={create.isPending} onClick={() => create.mutate({ name: `calendar-feed-${new Date().toISOString().slice(0, 10)}`, scopes: ["calendar:read"] })}>
                {create.isPending ? t("calendar.generating") : t("calendar.generateFeedURL")}
              </Button>
            )}
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

const selectClass = "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

function MaintenanceDialog() {
  const { t } = useTranslate();
  const create = useCreateMaintenanceWindow();
  const domains = useDomains();
  const monitors = useMonitors();
  const [open, setOpen] = useState(false);
  const [title, setTitle] = useState("");
  const [domainId, setDomainId] = useState("");
  const [monitorId, setMonitorId] = useState("");
  const [startsAt, setStartsAt] = useState("");
  const [endsAt, setEndsAt] = useState("");
  const [repeat, setRepeat] = useState<"none" | "DAILY" | "WEEKLY">("none");
  const [count, setCount] = useState(4);
  const valid = title.trim() !== "" && startsAt !== "" && endsAt !== "" && new Date(endsAt) > new Date(startsAt);
  const submit = async () => {
    await create.mutateAsync({
      title: title.trim(),
      domainId: domainId || null,
      monitorId: monitorId || null,
      startsAt: new Date(startsAt).toISOString(),
      endsAt: new Date(endsAt).toISOString(),
      rrule: repeat === "none" ? null : `FREQ=${repeat};COUNT=${Math.max(1, count)}`,
    });
    setOpen(false);
    setTitle("");
  };
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        <IconPlus /> {t("calendar.maintenance")}
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("calendar.newMaintenanceWindow")}</DialogTitle>
            <DialogDescription>{t("maintenance.desc")}</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">{t("maintenance.title")}<Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder={t("calendar.maintenanceTitlePlaceholder")} /></label>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">{t("maintenance.domainOptional")}
                <Select className={selectClass} value={domainId} onChange={(e) => setDomainId(e.target.value)}>
                  <option value="">{t("maintenance.anyDomain")}</option>
                  {(domains.data ?? []).map((d) => <option key={d.domain.id} value={d.domain.id}>{d.domain.name}</option>)}
                </Select>
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">{t("maintenance.monitorOptional")}
                <Select className={selectClass} value={monitorId} onChange={(e) => setMonitorId(e.target.value)}>
                  <option value="">{t("maintenance.anyMonitor")}</option>
                  {(monitors.data ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
                </Select>
              </label>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">{t("maintenance.starts")}<DateTimeField value={startsAt} onChange={(e) => setStartsAt(e.target.value)} /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">{t("maintenance.ends")}<DateTimeField value={endsAt} onChange={(e) => setEndsAt(e.target.value)} /></label>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">{t("maintenance.repeat")}
                <Select className={selectClass} value={repeat} onChange={(e) => setRepeat(e.target.value as "none" | "DAILY" | "WEEKLY")}>
                  <option value="none">{t("maintenance.oneOff")}</option>
                  <option value="DAILY">{t("maintenance.daily")}</option>
                  <option value="WEEKLY">{t("maintenance.weekly")}</option>
                </Select>
              </label>
              {repeat !== "none" && <label className="grid gap-1.5 text-[13px] font-medium">{t("maintenance.occurrences")}<Input type="number" min={1} max={366} value={count} onChange={(e) => setCount(Number(e.target.value))} /></label>}
            </div>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>{t("common.cancel")}</Button>
            <Button disabled={!valid || create.isPending} onClick={() => void submit()}>{t("maintenance.createWindow")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

export function CalendarPage() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const weekdays = useMemo(() => weekdaysFor(locale), [locale]);
  const app = useApp();
  const query = useCalendar();
  const [cursor, setCursor] = useState(() => new Date());
  const [view, setView] = useState<"month" | "week" | "agenda">("month");
  const [kinds, setKinds] = useState<Set<CalendarEvent["kind"]>>(new Set(["domain", "cert", "maintenance", "incident"]));
  const deleteWindow = useDeleteMaintenanceWindow();

  if (query.isPending || query.error) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("calendar.title")}</h1>
        <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>
      </div>
    );
  }
  const events = (query.data ?? []).map((event) => ({ ...event, date: parseDate(event.startsAt) ?? new Date(0) })).filter((e) => kinds.has(e.kind));
  const first = new Date(Date.UTC(cursor.getUTCFullYear(), cursor.getUTCMonth(), 1));
  const lead = (first.getUTCDay() + 6) % 7;
  const inMonth = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
  const cells = Array.from({ length: Math.ceil((lead + inMonth) / 7) * 7 }, (_, i) => new Date(first.getTime() + (i - lead) * DAY));
  const byDay = Map.groupBy(events, (e) => key(e.date));
  const upcoming = events.filter((e) => daysUntil(e.date) >= -7);
  const weekLead = (cursor.getUTCDay() + 6) % 7;
  const weekStart = new Date(Date.UTC(cursor.getUTCFullYear(), cursor.getUTCMonth(), cursor.getUTCDate() - weekLead));
  const weekDays = Array.from({ length: 7 }, (_, i) => new Date(weekStart.getTime() + i * DAY));
  const weekEnd = new Date(weekStart.getTime() + 7 * DAY);
  const weekEvents = events.filter((e) => e.date >= weekStart && e.date < weekEnd);
  const shiftPeriod = (direction: number) => {
    const next = new Date(cursor);
    if (view === "month") {
      next.setUTCDate(1);
      next.setUTCMonth(next.getUTCMonth() + direction);
    } else {
      next.setUTCDate(next.getUTCDate() + direction * 7);
    }
    setCursor(next);
  };
  const isCurrentPeriod = view === "month"
    ? first.getUTCFullYear() === new Date().getUTCFullYear() && first.getUTCMonth() === new Date().getUTCMonth()
    : weekStart.getTime() <= Date.now() && Date.now() < weekEnd.getTime();

  return (
    <div className="page">
      <PageHeader
        title={t("calendar.title")}
        description={t("calendar.pageDesc")}
        actions={<><MaintenanceDialog /><SubscribeButton /></>}
      />

      <div className="mb-5 flex flex-wrap items-center gap-2">
        <div className="flex flex-wrap gap-1.5" role="group" aria-label={t("calendar.eventTypes")}>
          {KINDS.map(({ key: k, labelKey, icon: Icon }) => (
              <button
                key={k}
                type="button"
                aria-pressed={kinds.has(k)}
                onClick={() =>
                  setKinds((s) => {
                    const n = new Set(s);
                    if (n.has(k)) n.delete(k);
                    else n.add(k);
                    return n;
                  })
                }
                className="filter-chip"
              >
              <Icon aria-hidden /> {t(labelKey)}
            </button>
          ))}
        </div>
        <div className="ml-auto">
          <Seg
            items={[
              { value: "month", label: t("calendar.month") },
              { value: "week", label: t("calendar.week") },
              { value: "agenda", label: t("calendar.agenda") },
            ]}
            value={view}
            onChange={setView}
            label={t("common.view")}
            size="sm"
          />
        </div>
      </div>

      {deleteWindow.error && <p role="alert" className="text-sm text-danger-foreground">{deleteWindow.error.message}</p>}
      {view === "week" ? (
        <Card pad={false} className="gap-0 overflow-hidden py-0">
          <div className="flex items-center gap-2 border-b px-4 py-3">
            <h2 className="flex-1 font-semibold">{t("calendar.weekOf", { date: formatShort(weekStart, locale) })}</h2>
            <Button variant="outline" size="sm" onClick={() => setCursor(new Date())} disabled={isCurrentPeriod}>{t("calendar.today")}</Button>
            <Button variant="ghost" size="icon-sm" aria-label={t("calendar.previousPeriod")} onClick={() => shiftPeriod(-1)}><IconChevronLeft /></Button>
            <Button variant="ghost" size="icon-sm" aria-label={t("calendar.nextPeriod")} onClick={() => shiftPeriod(1)}><IconChevronRight /></Button>
          </div>
          <div className="overflow-x-auto" role="region" aria-label={t("calendar.week")} tabIndex={0}>
            <div className="grid min-w-[720px] grid-cols-7">
              {weekDays.map((d) => {
                const list = weekEvents.filter((e) => key(e.date) === key(d));
                return (
                  <div key={key(d)} className="min-h-72 border-b p-2 [&:not(:nth-child(7n))]:border-r">
                    <div className={cn("mb-3 flex items-center justify-between", isToday(d) && "text-success-foreground")}>
                      <span className="text-xs text-text-3">{weekdays[(d.getUTCDay() + 6) % 7]}</span>
                      <span className={cn("inline-flex size-7 items-center justify-center rounded-full text-sm", isToday(d) && "bg-primary font-semibold text-primary-foreground")}>{d.getUTCDate()}</span>
                    </div>
                    <div className="space-y-1.5">
                      {list.length === 0 ? <div className="rounded-md border border-dashed px-2 py-4 text-center text-xs text-muted-foreground">{t("calendar.noEvents")}</div> : list.map((e) => {
                        const Icon = kindIcon[e.kind];
                        return (
                          <Link key={e.id} to={eventLink(e)} title={e.title} className={cn("flex min-h-6 flex-col justify-center rounded-md border px-2 py-1.5 text-[12px] font-medium transition-opacity hover:opacity-80", chip[e.tone])}>
                            <span className="flex items-center gap-1.5"><Icon className="size-3.5 shrink-0" aria-hidden /><span className="truncate">{e.title}</span></span>
                            <span className="mt-0.5 block text-[10px] font-normal opacity-75">{e.kind === "incident" ? t("calendar.started") : t("calendar.due")} {e.date.toISOString().slice(11, 16)} UTC</span>
                          </Link>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </Card>
      ) : view === "month" ? (
        <Card pad={false} className="gap-0 overflow-hidden py-0">
          <div className="flex items-center gap-2 border-b px-4 py-3">
            <h2 className="flex-1 font-semibold">{formatMonthYear(first, locale)}</h2>
            <Button variant="outline" size="sm" onClick={() => setCursor(new Date())} disabled={isCurrentPeriod}>{t("calendar.today")}</Button>
            <Button variant="ghost" size="icon-sm" aria-label={t("calendar.previousPeriod")} onClick={() => shiftPeriod(-1)}><IconChevronLeft /></Button>
            <Button variant="ghost" size="icon-sm" aria-label={t("calendar.nextPeriod")} onClick={() => shiftPeriod(1)}><IconChevronRight /></Button>
          </div>
          <div className="overflow-x-auto" role="region" aria-label={t("calendar.month")} tabIndex={0}>
            <div className="grid min-w-[720px] grid-cols-7">
              {weekdays.map((w) => <div key={w} className="border-b px-2 py-2 text-xs text-text-3">{w}</div>)}
              {cells.map((d, i) => {
                const out = d.getUTCMonth() !== first.getUTCMonth();
                const list = byDay.get(key(d)) ?? [];
                return (
                  <div key={i} className={cn("min-h-28 border-b p-1.5 [&:not(:nth-child(7n))]:border-r", out && "bg-muted/30")}>
                    <div className={cn("mb-1 inline-flex size-6 items-center justify-center rounded-full text-xs", out && "text-muted-foreground", isToday(d) && "bg-primary font-semibold text-primary-foreground")}>{d.getUTCDate()}</div>
                    <div className="space-y-1">
                      {list.map((e) => {
                        const Icon = kindIcon[e.kind];
                        return (
                          <Link key={e.id} to={eventLink(e)} title={e.title} className={cn("flex min-h-6 items-center gap-1 truncate rounded-md border px-1.5 py-0.5 text-[11px] font-medium transition-opacity hover:opacity-80", chip[e.tone])}>
                            <Icon className="size-3 shrink-0" aria-hidden />
                            <span className="truncate">{e.domainName ?? e.title}</span>
                          </Link>
                        );
                      })}
                    </div>
                  </div>
                );
              })}
            </div>
          </div>
        </Card>
      ) : (
        <Card pad={false} className="gap-0 divide-y overflow-hidden py-0">
          {upcoming.length === 0 ? (
            <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">{t("calendar.noEventsSelected")}</p>
          ) : (
            upcoming.map((e) => {
              const Icon = kindIcon[e.kind];
              const n = daysUntil(e.date);
              return (
                <div key={e.id} className="flex items-center gap-2 px-4 py-3">
                  <Link to={eventLink(e)} className="flex min-w-0 flex-1 flex-wrap items-center gap-x-3 gap-y-1 rounded-md hover:text-foreground">
                    <span className="w-16 shrink-0 text-[13px] text-muted-foreground">{formatShort(e.date, locale)}</span>
                    <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                    <span className="min-w-0 flex-1 break-words text-[13px] font-medium">{e.title}</span>
                    <ToneText tone={toneMap[e.tone]} className="shrink-0 text-[13px] font-medium">{n < 0 ? t("calendar.dOverdue", { n: -n }) : relativeDays(e.date, t)}</ToneText>
                  </Link>
                  {e.kind === "maintenance" && e.windowId && (
                    <Button type="button" variant="ghost" size="icon-sm" aria-label={t("calendar.deleteMaintenanceWindow", { title: e.title })} disabled={deleteWindow.isPending} onClick={async () => {
                      const id = e.windowId;
                      if (id && await app.confirm({ title: t("calendar.deleteMaintenanceWindow", { title: e.title }), action: t("common.delete"), danger: true })) deleteWindow.mutate(id);
                    }}>
                      <IconTrash />
                    </Button>
                  )}
                </div>
              );
            })
          )}
        </Card>
      )}
    </div>
  );
}

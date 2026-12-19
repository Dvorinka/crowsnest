import { IconAlertTriangle, IconCalendarPlus, IconCertificate, IconCheck, IconChevronLeft, IconChevronRight, IconCopy, IconPlus, IconTool, IconTrash, IconWorld } from "@tabler/icons-react";
import { useState } from "react";
import { Link } from "react-router";

import { useCalendar, useCreateAPIKey, useCreateMaintenanceWindow, useDeleteMaintenanceWindow, useDomains, useMonitors, type CalendarEvent } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { PageHeader, ToneText } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { DAY, daysUntil, formatDate, isToday, parseDate, relativeDays } from "@/lib/format";
import { cn } from "@/lib/utils";

const KINDS = [
  { key: "domain", label: "Domain expiry", icon: IconWorld },
  { key: "cert", label: "Certificates", icon: IconCertificate },
  { key: "maintenance", label: "Maintenance", icon: IconTool },
  { key: "incident", label: "Incidents", icon: IconAlertTriangle },
] as const;
const kindIcon = { domain: IconWorld, cert: IconCertificate, maintenance: IconTool, incident: IconAlertTriangle };
const toneMap = { red: "red", amber: "orange", green: "green", slate: "slate" } as const;
const chip: Record<CalendarEvent["tone"], string> = {
  red: "border-danger-border bg-danger text-danger-foreground",
  amber: "border-warning-border bg-warning text-warning-foreground",
  green: "border-success-border bg-success text-success-foreground",
  slate: "border-border bg-muted text-muted-foreground",
};
const WEEKDAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const monthFmt = new Intl.DateTimeFormat("en", { month: "long", year: "numeric", timeZone: "UTC" });
const key = (d: Date) => d.toISOString().slice(0, 10);
const eventLink = (e: CalendarEvent) => (e.domainName ? `/domains/${e.domainName}` : e.monitorId ? `/monitors/${e.monitorId}` : "/calendar");

function SubscribeButton() {
  const create = useCreateAPIKey();
  const [open, setOpen] = useState(false);
  const [copied, setCopied] = useState(false);
  const token = create.data?.token ?? "";
  const feedURL = token ? `${window.location.origin}/api/v1/calendar.ics?token=${encodeURIComponent(token)}` : "";
  return (
    <>
      <Button variant="outline" size="sm" onClick={() => setOpen(true)}>
        <IconCalendarPlus /> Subscribe (ICS)
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Calendar feed</DialogTitle>
            <DialogDescription>The feed uses a revocable API key with only the calendar:read scope. The token is shown once.</DialogDescription>
          </DialogHeader>
          {token ? (
            <div className="space-y-3">
              <div className="flex items-center gap-1 rounded-md bg-muted px-2.5 py-2 font-mono text-xs">
                <span className="min-w-0 flex-1 truncate">{feedURL}</span>
                <Button
                  variant="ghost"
                  size="icon-xs"
                  aria-label="Copy feed URL"
                  onClick={() => {
                    void navigator.clipboard?.writeText(feedURL);
                    setCopied(true);
                    setTimeout(() => setCopied(false), 1400);
                  }}
                >
                  {copied ? <IconCheck /> : <IconCopy />}
                </Button>
              </div>
              <p className="text-[13px] text-muted-foreground">Store this URL in your calendar client. Revoke the key in Settings when it is no longer needed.</p>
            </div>
          ) : (
            <p className="text-[13px] text-muted-foreground">Generate a dedicated feed key. Existing calendar keys are not shown again for security.</p>
          )}
          {create.error && <p className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>Close</Button>
            {!token && (
              <Button disabled={create.isPending} onClick={() => create.mutate({ name: `calendar-feed-${new Date().toISOString().slice(0, 10)}`, scopes: ["calendar:read"] })}>
                {create.isPending ? "Generating..." : "Generate feed URL"}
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
        <IconPlus /> Maintenance
      </Button>
      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>New maintenance window</DialogTitle>
            <DialogDescription>Alerts for the chosen domain or monitor are suppressed while the window is active. Checks and incidents still record.</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">Title<Input value={title} onChange={(e) => setTitle(e.target.value)} placeholder="Hetzner network maintenance" /></label>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">Domain (optional)
                <select className={selectClass} value={domainId} onChange={(e) => setDomainId(e.target.value)}>
                  <option value="">Any domain</option>
                  {(domains.data ?? []).map((d) => <option key={d.domain.id} value={d.domain.id}>{d.domain.name}</option>)}
                </select>
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">Monitor (optional)
                <select className={selectClass} value={monitorId} onChange={(e) => setMonitorId(e.target.value)}>
                  <option value="">Any monitor</option>
                  {(monitors.data ?? []).map((m) => <option key={m.id} value={m.id}>{m.name}</option>)}
                </select>
              </label>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">Starts<Input type="datetime-local" value={startsAt} onChange={(e) => setStartsAt(e.target.value)} /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">Ends<Input type="datetime-local" value={endsAt} onChange={(e) => setEndsAt(e.target.value)} /></label>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">Repeat
                <select className={selectClass} value={repeat} onChange={(e) => setRepeat(e.target.value as "none" | "DAILY" | "WEEKLY")}>
                  <option value="none">One-off</option>
                  <option value="DAILY">Daily</option>
                  <option value="WEEKLY">Weekly</option>
                </select>
              </label>
              {repeat !== "none" && <label className="grid gap-1.5 text-[13px] font-medium">Occurrences<Input type="number" min={1} max={366} value={count} onChange={(e) => setCount(Number(e.target.value))} /></label>}
            </div>
            {create.error && <p className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
            <Button disabled={!valid || create.isPending} onClick={() => void submit()}>Create window</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </>
  );
}

export function CalendarPage() {
  const query = useCalendar();
  const [cursor, setCursor] = useState(() => new Date());
  const [view, setView] = useState<"month" | "week" | "agenda">("month");
  const [kinds, setKinds] = useState<Set<CalendarEvent["kind"]>>(new Set(["domain", "cert", "maintenance", "incident"]));
  const deleteWindow = useDeleteMaintenanceWindow();

  if (query.isPending || query.error) return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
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
    if (view === "month") next.setUTCMonth(next.getUTCMonth() + direction);
    else next.setUTCDate(next.getUTCDate() + direction * 7);
    setCursor(next);
  };
  const isCurrentPeriod = view === "month"
    ? first.getUTCFullYear() === new Date().getUTCFullYear() && first.getUTCMonth() === new Date().getUTCMonth()
    : weekStart.getTime() <= Date.now() && Date.now() < weekEnd.getTime();

  return (
    <>
      <PageHeader
        title="Calendar"
        description="Every domain renewal, certificate expiry, incident and maintenance window in one place."
        actions={<><MaintenanceDialog /><SubscribeButton /></>}
      />

      <div className="mb-5 flex flex-wrap items-center gap-2">
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="Event types">
          {KINDS.map(({ key: k, label, icon: Icon }) => (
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
              className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-full border px-3 text-[13px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground [&_svg]:size-3.5"
            >
              <Icon aria-hidden /> {label}
            </button>
          ))}
        </div>
        <ToggleGroup value={[view]} onValueChange={(v) => v[0] && setView(v[0] as "month" | "week" | "agenda")} variant="outline" size="sm" className="ml-auto" aria-label="View">
          <ToggleGroupItem value="month" className="px-3">Month</ToggleGroupItem>
          <ToggleGroupItem value="week" className="px-3">Week</ToggleGroupItem>
          <ToggleGroupItem value="agenda" className="px-3">Agenda</ToggleGroupItem>
        </ToggleGroup>
      </div>

      {view === "week" ? (
        <Card className="gap-0 overflow-hidden py-0">
          <div className="flex items-center gap-2 border-b px-4 py-3">
            <h2 className="flex-1 font-semibold">Week of {formatDate(weekStart).replace(/, \d{4}$/, "")}</h2>
            <Button variant="outline" size="sm" onClick={() => setCursor(new Date())} disabled={isCurrentPeriod}>Today</Button>
            <Button variant="ghost" size="icon-sm" aria-label="Previous period" onClick={() => shiftPeriod(-1)}><IconChevronLeft /></Button>
            <Button variant="ghost" size="icon-sm" aria-label="Next period" onClick={() => shiftPeriod(1)}><IconChevronRight /></Button>
          </div>
          <div className="overflow-x-auto">
            <div className="grid min-w-[720px] grid-cols-7">
              {weekDays.map((d) => {
                const list = weekEvents.filter((e) => key(e.date) === key(d));
                return (
                  <div key={key(d)} className="min-h-72 border-b p-2 [&:not(:nth-child(7n))]:border-r">
                    <div className={cn("mb-3 flex items-center justify-between", isToday(d) && "text-primary")}>
                      <span className="text-[10px] tracking-[0.08em] text-foreground/75 uppercase">{WEEKDAYS[weekDays.indexOf(d)]}</span>
                      <span className={cn("inline-flex size-7 items-center justify-center rounded-full text-sm", isToday(d) && "bg-primary font-semibold text-primary-foreground")}>{d.getUTCDate()}</span>
                    </div>
                    <div className="space-y-1.5">
                      {list.length === 0 ? <div className="rounded-md border border-dashed px-2 py-4 text-center text-xs text-muted-foreground/60">No events</div> : list.map((e) => {
                        const Icon = kindIcon[e.kind];
                        return (
                          <Link key={e.id} to={eventLink(e)} title={e.title} className={cn("block rounded-md border px-2 py-1.5 text-[12px] font-medium transition-opacity hover:opacity-80", chip[e.tone])}>
                            <span className="flex items-center gap-1.5"><Icon className="size-3.5 shrink-0" aria-hidden /><span className="truncate">{e.title}</span></span>
                            <span className="mt-0.5 block text-[10px] font-normal opacity-75">{e.kind === "incident" ? "started" : "due"} {e.date.toISOString().slice(11, 16)} UTC</span>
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
        <Card className="gap-0 overflow-hidden py-0">
          <div className="flex items-center gap-2 border-b px-4 py-3">
            <h2 className="flex-1 font-semibold">{monthFmt.format(first)}</h2>
            <Button variant="outline" size="sm" onClick={() => setCursor(new Date())} disabled={isCurrentPeriod}>Today</Button>
            <Button variant="ghost" size="icon-sm" aria-label="Previous period" onClick={() => shiftPeriod(-1)}><IconChevronLeft /></Button>
            <Button variant="ghost" size="icon-sm" aria-label="Next period" onClick={() => shiftPeriod(1)}><IconChevronRight /></Button>
          </div>
          <div className="overflow-x-auto">
            <div className="grid min-w-[720px] grid-cols-7">
              {WEEKDAYS.map((w) => <div key={w} className="border-b px-2 py-2 text-[10px] tracking-[0.08em] text-foreground/75 uppercase">{w}</div>)}
              {cells.map((d, i) => {
                const out = d.getUTCMonth() !== first.getUTCMonth();
                const list = byDay.get(key(d)) ?? [];
                return (
                  <div key={i} className={cn("min-h-28 border-b p-1.5 [&:not(:nth-child(7n))]:border-r", out && "bg-muted/30")}>
                    <div className={cn("mb-1 inline-flex size-6 items-center justify-center rounded-full text-xs", out && "text-muted-foreground/60", isToday(d) && "bg-primary font-semibold text-primary-foreground")}>{d.getUTCDate()}</div>
                    <div className="space-y-1">
                      {list.map((e) => {
                        const Icon = kindIcon[e.kind];
                        return (
                          <Link key={e.id} to={eventLink(e)} title={e.title} className={cn("flex items-center gap-1 truncate rounded-md border px-1.5 py-0.5 text-[11px] font-medium transition-opacity hover:opacity-80", chip[e.tone])}>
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
        <Card className="gap-0 divide-y overflow-hidden py-0">
          {upcoming.length === 0 ? (
            <p className="px-4 py-8 text-center text-[13px] text-muted-foreground">No events in the selected categories.</p>
          ) : (
            upcoming.map((e) => {
              const Icon = kindIcon[e.kind];
              const n = daysUntil(e.date);
              return (
                <Link key={e.id} to={eventLink(e)} className="flex items-center gap-4 px-4 py-3 transition-colors hover:bg-muted/40">
                  <div className="w-20 shrink-0 text-[13px] text-muted-foreground">{formatDate(e.date).replace(/, \d{4}$/, "")}</div>
                  <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                  <div className="min-w-0 flex-1 truncate text-[13px] font-medium">{e.title}</div>
                  <ToneText tone={toneMap[e.tone]} className="shrink-0 text-[13px] font-medium">{n < 0 ? `${-n} d overdue` : relativeDays(e.date)}</ToneText>
                  {e.kind === "maintenance" && e.windowId && (
                    <button type="button" aria-label={`Delete ${e.title}`} className="shrink-0 rounded-md p-1 text-muted-foreground hover:text-danger-foreground" onClick={(ev) => { ev.preventDefault(); if (window.confirm(`Delete maintenance window ${e.title}?`)) deleteWindow.mutate(e.windowId ?? ""); }}>
                      <IconTrash className="size-4" />
                    </button>
                  )}
                </Link>
              );
            })
          )}
        </Card>
      )}
    </>
  );
}

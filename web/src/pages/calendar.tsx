import { IconCalendarPlus, IconCertificate, IconCheck, IconChevronLeft, IconChevronRight, IconTool, IconWorld } from "@tabler/icons-react";
import { useState } from "react";
import { Link } from "react-router";

import { PageHeader, ToneText } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { ToggleGroup, ToggleGroupItem } from "@/components/ui/toggle-group";
import { calendar, daysUntil, NOW, type CalEvent } from "@/fixtures";
import { formatDate, isToday, relativeDays } from "@/lib/format";
import { cn } from "@/lib/utils";

const KINDS = [
  { key: "domain", label: "Domain expiry", icon: IconWorld },
  { key: "cert", label: "Certificates", icon: IconCertificate },
  { key: "maintenance", label: "Maintenance", icon: IconTool },
] as const;
const kindIcon = { domain: IconWorld, cert: IconCertificate, maintenance: IconTool };
const toneMap = { red: "red", amber: "orange", green: "green", slate: "slate" } as const;
const chip: Record<CalEvent["tone"], string> = {
  red: "border-danger-border bg-danger text-danger-foreground",
  amber: "border-warning-border bg-warning text-warning-foreground",
  green: "border-success-border bg-success text-success-foreground",
  slate: "border-border bg-muted text-muted-foreground",
};
const WEEKDAYS = ["Mon", "Tue", "Wed", "Thu", "Fri", "Sat", "Sun"];
const monthFmt = new Intl.DateTimeFormat("en", { month: "long", year: "numeric", timeZone: "UTC" });
const key = (d: Date) => d.toISOString().slice(0, 10);

function SubscribeButton() {
  const [done, setDone] = useState(false);
  return (
    <Button
      variant="outline"
      size="sm"
      onClick={() => {
        void navigator.clipboard?.writeText("https://crowsnest.example/api/v1/calendar.ics?token=cal_9fQ2xK7m");
        setDone(true);
        setTimeout(() => setDone(false), 1500);
      }}
    >
      {done ? <IconCheck /> : <IconCalendarPlus />} {done ? "Feed URL copied" : "Subscribe (ICS)"}
    </Button>
  );
}

export function CalendarPage() {
  const [offset, setOffset] = useState(0);
  const [view, setView] = useState<"month" | "agenda">("month");
  const [kinds, setKinds] = useState<Set<CalEvent["kind"]>>(new Set(["domain", "cert", "maintenance"]));
  const events = calendar.filter((e) => kinds.has(e.kind));

  const first = new Date(Date.UTC(NOW.getUTCFullYear(), NOW.getUTCMonth() + offset, 1));
  const lead = (first.getUTCDay() + 6) % 7;
  const inMonth = new Date(Date.UTC(first.getUTCFullYear(), first.getUTCMonth() + 1, 0)).getUTCDate();
  const cells = Array.from({ length: Math.ceil((lead + inMonth) / 7) * 7 }, (_, i) => new Date(first.getTime() + (i - lead) * 86_400_000));
  const byDay = Map.groupBy(events, (e) => key(e.date));
  const upcoming = events.filter((e) => daysUntil(e.date) >= -7);

  return (
    <>
      <PageHeader
        title="Calendar"
        description="Every domain renewal, certificate expiry and maintenance window in one place."
        actions={<SubscribeButton />}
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
        <ToggleGroup value={[view]} onValueChange={(v) => v[0] && setView(v[0] as "month" | "agenda")} variant="outline" size="sm" className="ml-auto" aria-label="View">
          <ToggleGroupItem value="month" className="px-3">
            Month
          </ToggleGroupItem>
          <ToggleGroupItem value="agenda" className="px-3">
            Agenda
          </ToggleGroupItem>
        </ToggleGroup>
      </div>

      {view === "month" ? (
        <Card className="gap-0 overflow-hidden py-0">
          <div className="flex items-center gap-2 border-b px-4 py-3">
            <h2 className="flex-1 font-semibold">{monthFmt.format(first)}</h2>
            <Button variant="outline" size="sm" onClick={() => setOffset(0)} disabled={offset === 0}>
              Today
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label="Previous month" onClick={() => setOffset((o) => o - 1)}>
              <IconChevronLeft />
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label="Next month" onClick={() => setOffset((o) => o + 1)}>
              <IconChevronRight />
            </Button>
          </div>
          <div className="overflow-x-auto">
            <div className="grid min-w-[720px] grid-cols-7">
              {WEEKDAYS.map((w) => (
                <div key={w} className="border-b px-2 py-2 text-[10px] tracking-[0.08em] text-foreground/75 uppercase">
                  {w}
                </div>
              ))}
              {cells.map((d, i) => {
                const out = d.getUTCMonth() !== first.getUTCMonth();
                const list = byDay.get(key(d)) ?? [];
                return (
                  <div key={i} className={cn("min-h-28 border-b p-1.5 [&:not(:nth-child(7n))]:border-r", out && "bg-muted/30")}>
                    <div
                      className={cn(
                        "mb-1 inline-flex size-6 items-center justify-center rounded-full text-xs",
                        out && "text-muted-foreground/60",
                        isToday(d) && "bg-primary font-semibold text-primary-foreground",
                      )}
                    >
                      {d.getUTCDate()}
                    </div>
                    <div className="space-y-1">
                      {list.map((e, k) => {
                        const Icon = kindIcon[e.kind];
                        return (
                          <Link
                            key={k}
                            to={`/domains/${e.domain}`}
                            title={e.title}
                            className={cn("flex items-center gap-1 truncate rounded-md border px-1.5 py-0.5 text-[11px] font-medium transition-opacity hover:opacity-80", chip[e.tone])}
                          >
                            <Icon className="size-3 shrink-0" aria-hidden />
                            <span className="truncate">{e.kind === "maintenance" ? e.title : e.domain}</span>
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
          {upcoming.map((e, i) => {
            const Icon = kindIcon[e.kind];
            const n = daysUntil(e.date);
            return (
              <Link key={i} to={`/domains/${e.domain}`} className="flex items-center gap-4 px-4 py-3 transition-colors hover:bg-muted/40">
                <div className="w-20 shrink-0 text-[13px] text-muted-foreground">{formatDate(e.date).replace(/, \d{4}$/, "")}</div>
                <Icon className="size-4 shrink-0 text-muted-foreground" aria-hidden />
                <div className="min-w-0 flex-1 truncate text-[13px] font-medium">{e.title}</div>
                <ToneText tone={toneMap[e.tone]} className="shrink-0 text-[13px] font-medium">
                  {n < 0 ? `${-n} d overdue` : relativeDays(e.date)}
                </ToneText>
              </Link>
            );
          })}
        </Card>
      )}
    </>
  );
}

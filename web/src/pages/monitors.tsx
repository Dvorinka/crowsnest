import { IconDots, IconPlayerPause, IconPlus, IconRefresh, IconSearch, IconTrash } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import { PageHeader, StatusDot, UptimeStrip } from "@/components/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty";
import { Input } from "@/components/ui/input";
import { monitors, type Monitor, type MonitorStatus } from "@/fixtures";
import { pct } from "@/lib/format";

const FILTERS: { key: "all" | MonitorStatus; label: string }[] = [
  { key: "all", label: "All" },
  { key: "down", label: "Down" },
  { key: "degraded", label: "Degraded" },
  { key: "up", label: "Up" },
  { key: "paused", label: "Paused" },
];

// Worst first, so problems sit at the top of the list.
const ORDER: Record<MonitorStatus, number> = { down: 0, degraded: 1, up: 2, paused: 3 };

export const TYPES: { type: Monitor["type"]; hint: string; placeholder: string }[] = [
  { type: "HTTPS", hint: "Status code, redirects, response time", placeholder: "https://example.com/healthz" },
  { type: "Keyword", hint: "Page must (or must not) contain text", placeholder: "https://example.com/login" },
  { type: "TCP", hint: "Port accepts connections", placeholder: "mx.example.com:587" },
  { type: "Ping", hint: "ICMP round trip", placeholder: "10.0.0.10" },
  { type: "DNS", hint: "Record resolves to an expected value", placeholder: "MX example.com" },
  { type: "TLS", hint: "Certificate chain and expiry", placeholder: "example.com:443" },
  { type: "Push", hint: "Your job calls crowsnest on a schedule", placeholder: "heartbeat every 24 h" },
];

export const every = (s: number) => (s >= 3600 ? `${s / 3600} h` : s >= 60 ? `${s / 60} min` : `${s} s`);

function RowMenu({ m }: { m: Monitor }) {
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="ghost" size="icon-sm" aria-label={`Actions for ${m.name}`} className="text-muted-foreground" />}>
        <IconDots />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem>
          <IconRefresh /> Check now
        </DropdownMenuItem>
        <DropdownMenuItem>
          <IconPlayerPause /> {m.status === "paused" ? "Resume" : "Pause"}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem variant="destructive">
          <IconTrash /> Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function AddMonitorDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const [type, setType] = useState<Monitor["type"]>("HTTPS");
  const [target, setTarget] = useState("");
  const [interval, setInterval] = useState(60);
  const meta = TYPES.find((t) => t.type === type)!;
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Add monitor</DialogTitle>
          <DialogDescription>Checks run from this crowsnest server. A failed check is retried twice before an incident opens.</DialogDescription>
        </DialogHeader>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4" role="radiogroup" aria-label="Monitor type">
          {TYPES.map((t) => (
            <button
              key={t.type}
              type="button"
              role="radio"
              aria-checked={type === t.type}
              onClick={() => setType(t.type)}
              className="cursor-pointer rounded-lg border px-3 py-2 text-left text-[13px] font-medium transition-colors hover:bg-muted aria-checked:border-primary aria-checked:bg-primary aria-checked:text-primary-foreground"
            >
              {t.type}
            </button>
          ))}
        </div>
        <p className="-mt-1 text-[13px] text-muted-foreground">{meta.hint}</p>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {type === "Push" ? "Name" : "Target"}
          <Input value={target} onChange={(e) => setTarget(e.target.value)} placeholder={meta.placeholder} className="font-mono" />
        </label>
        <div className="grid gap-1.5 text-[13px] font-medium">
          Check every
          <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label="Interval">
            {[30, 60, 300, 900, 3600].map((s) => (
              <button
                key={s}
                type="button"
                role="radio"
                aria-checked={interval === s}
                onClick={() => setInterval(s)}
                className="inline-flex h-8 cursor-pointer items-center rounded-full border px-3 font-normal text-muted-foreground transition-colors hover:bg-muted hover:text-foreground aria-checked:border-primary aria-checked:bg-primary aria-checked:text-primary-foreground"
              >
                {every(s)}
              </button>
            ))}
          </div>
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button disabled={!target.trim()} onClick={() => onOpenChange(false)}>
            Add monitor
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function MonitorsPage() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<(typeof FILTERS)[number]["key"]>("all");
  const list = useMemo(() => {
    const term = q.trim().toLowerCase();
    return monitors
      .filter((m) => (filter === "all" || m.status === filter) && `${m.name} ${m.target}`.toLowerCase().includes(term))
      .sort((a, b) => ORDER[a.status] - ORDER[b.status]);
  }, [q, filter]);
  const live = monitors.filter((m) => m.status !== "paused");

  return (
    <>
      <PageHeader
        title="Monitors"
        description={`${live.filter((m) => m.status === "up").length} of ${live.length} up. Problems first.`}
        actions={
          <Button size="sm" onClick={() => setParams({ add: "1" })}>
            <IconPlus /> Add monitor
          </Button>
        }
      />

      <div className="mb-5 flex flex-wrap items-center gap-2">
        <div className="relative w-full sm:w-64">
          <IconSearch className="pointer-events-none absolute top-1/2 left-2.5 size-4 -translate-y-1/2 text-muted-foreground" aria-hidden />
          <Input value={q} onChange={(e) => setQ(e.target.value)} placeholder="Filter monitors" aria-label="Filter monitors" className="h-8 pl-8" />
        </div>
        <div className="flex flex-wrap gap-1.5" role="group" aria-label="Status filter">
          {FILTERS.map((f) => (
            <button
              key={f.key}
              type="button"
              aria-pressed={filter === f.key}
              onClick={() => setFilter(f.key)}
              className="inline-flex h-8 cursor-pointer items-center gap-1.5 rounded-full border px-3 text-[13px] text-muted-foreground transition-colors hover:bg-muted hover:text-foreground aria-pressed:border-primary aria-pressed:bg-primary aria-pressed:text-primary-foreground"
            >
              {f.label}
              <span className="text-xs opacity-70">{monitors.filter((m) => f.key === "all" || m.status === f.key).length}</span>
            </button>
          ))}
        </div>
      </div>

      {list.length === 0 ? (
        <Empty className="border">
          <EmptyHeader>
            <EmptyTitle>No monitors match</EmptyTitle>
            <EmptyDescription>Clear the filters or add a monitor.</EmptyDescription>
          </EmptyHeader>
        </Empty>
      ) : (
        <Card className="gap-0 divide-y overflow-hidden py-0">
          <div className="hidden grid-cols-[auto_minmax(0,14rem)_1fr_4.5rem_4.5rem_2rem] gap-x-4 px-4 py-3 text-[10px] tracking-[0.08em] text-foreground/75 uppercase md:grid">
            <span className="w-2.5" />
            <span>Monitor</span>
            <span>Last 60 checks</span>
            <span className="text-right">24 h</span>
            <span className="text-right">Avg</span>
            <span />
          </div>
          {list.map((m) => (
            <div
              key={m.id}
              onClick={(e) => (e.target as HTMLElement).closest("button,a") || navigate(`/monitors/${m.id}`)}
              className="grid cursor-pointer grid-cols-[auto_1fr_auto_2rem] items-center gap-x-4 gap-y-2 px-4 py-3 transition-colors hover:bg-muted/40 md:grid-cols-[auto_minmax(0,14rem)_1fr_4.5rem_4.5rem_2rem]"
            >
              <StatusDot status={m.status} />
              <div className="min-w-0">
                <Link to={`/monitors/${m.id}`} className="flex items-center gap-2 font-medium hover:underline">
                  <span className="truncate">{m.name}</span>
                  <Badge variant="outline" className="text-muted-foreground">
                    {m.type}
                  </Badge>
                </Link>
                <div className="truncate font-mono text-xs text-muted-foreground">
                  {m.target} - every {every(m.interval)}
                </div>
              </div>
              <UptimeStrip bars={m.recent} height="h-6" className="col-span-4 row-start-2 md:col-span-1 md:row-start-auto" label={(i) => `${60 - i} checks ago`} />
              <div className="text-right text-[13px]">{m.status === "paused" ? <span className="text-muted-foreground">Paused</span> : pct(m.uptime.d1)}</div>
              <div className="hidden text-right text-[13px] text-muted-foreground md:block">{m.type === "Push" ? "-" : `${m.avgMs} ms`}</div>
              <RowMenu m={m} />
            </div>
          ))}
        </Card>
      )}

      <AddMonitorDialog open={params.get("add") === "1"} onOpenChange={(o) => !o && setParams({})} />
    </>
  );
}

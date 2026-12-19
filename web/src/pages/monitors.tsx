import { IconDots, IconPlayerPause, IconPlus, IconRefresh, IconSearch, IconTrash } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import { useCheckMonitor, useCreateMonitor, useDeleteMonitor, useMonitors, usePauseMonitor, type Monitor } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { localChecks, parseRegions, RegionalCheckFields } from "@/components/regional-check-fields";
import { PageHeader, StatusDot, UptimeStrip } from "@/components/status";
import { Badge } from "@/components/ui/badge";
import { Button } from "@/components/ui/button";
import { Card } from "@/components/ui/card";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Empty, EmptyDescription, EmptyHeader, EmptyTitle } from "@/components/ui/empty";
import { Input } from "@/components/ui/input";
import { pct } from "@/lib/format";

const FILTERS: { key: "all" | Monitor["status"]; label: string }[] = [
  { key: "all", label: "All" },
  { key: "down", label: "Down" },
  { key: "degraded", label: "Degraded" },
  { key: "up", label: "Up" },
  { key: "paused", label: "Paused" },
];

const ORDER: Record<Monitor["status"], number> = { down: 0, degraded: 1, up: 2, paused: 3 };

export const TYPES: { type: Monitor["type"]; label: string; hint: string; placeholder: string; profile?: boolean }[] = [
  { type: "http", label: "HTTPS", hint: "Status code, redirects, response time", placeholder: "https://example.com/healthz" },
  { type: "keyword", label: "Keyword", hint: "Page must contain text", placeholder: "https://example.com/login" },
  { type: "json", label: "JSON", hint: "JSON response value matches", placeholder: "https://example.com/health.json" },
  { type: "tcp", label: "TCP", hint: "Port accepts connections", placeholder: "mx.example.com:587" },
  { type: "ping", label: "Ping", hint: "ICMP round trip", placeholder: "10.0.0.10" },
  { type: "dns", label: "DNS", hint: "Record resolves to an expected value", placeholder: "MX example.com" },
  { type: "tls", label: "TLS", hint: "Certificate chain and expiry", placeholder: "example.com:443" },
  { type: "websocket", label: "WebSocket", hint: "Completes the WebSocket handshake", placeholder: "wss://example.com/socket" },
  { type: "smtp", label: "SMTP", hint: "Checks the SMTP greeting and EHLO reply", placeholder: "mail.example.com:25" },
  { type: "postgres", label: "PostgreSQL", hint: "Connects and pings a PostgreSQL database.", placeholder: "APP", profile: true },
  { type: "mysql", label: "MySQL", hint: "Connects and pings MySQL or MariaDB.", placeholder: "APP", profile: true },
  { type: "redis", label: "Redis", hint: "Connects and sends PING to Redis or Valkey.", placeholder: "CACHE", profile: true },
  { type: "grpc", label: "gRPC", hint: "Checks the standard gRPC health service. Append a service name to check it separately.", placeholder: "grpcs://example.com:443/api.Service" },
  { type: "mqtt", label: "MQTT", hint: "Checks that an MQTT 5 broker accepts connections.", placeholder: "BROKER", profile: true },
  { type: "push", label: "Push", hint: "Your job calls crowsnest on a schedule", placeholder: "nightly-backup" },
];

export const every = (s: number) => (s >= 3600 ? `${s / 3600} h` : s >= 60 ? `${s / 60} min` : `${s} s`);
export const typeLabel = (type: Monitor["type"]) => TYPES.find((t) => t.type === type)?.label ?? type.toUpperCase();
const noBars = Array.from({ length: 60 }, () => "none" as const);

function RowMenu({ m }: { m: Monitor }) {
  const check = useCheckMonitor();
  const pause = usePauseMonitor(m.status === "paused");
  const del = useDeleteMonitor();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="ghost" size="icon-sm" aria-label={`Actions for ${m.name}`} className="text-muted-foreground" />}>
        <IconDots />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem disabled={check.isPending} onClick={() => check.mutate(m.id)}>
          <IconRefresh /> Check now
        </DropdownMenuItem>
        <DropdownMenuItem disabled={pause.isPending} onClick={() => pause.mutate(m.id)}>
          <IconPlayerPause /> {m.status === "paused" ? "Resume" : "Pause"}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          variant="destructive"
          onClick={() => {
            if (window.confirm(`Delete ${m.name}? Check history and incidents are removed.`)) del.mutate(m.id);
          }}
        >
          <IconTrash /> Delete
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function AddMonitorDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const create = useCreateMonitor();
  const navigate = useNavigate();
  const [type, setType] = useState<Monitor["type"]>("http");
  const [target, setTarget] = useState("");
  const [keyword, setKeyword] = useState("");
  const [jsonPath, setJsonPath] = useState("status");
  const [expectedValue, setExpectedValue] = useState("ok");
  const [expectedDns, setExpectedDns] = useState("");
  const [interval, setInterval] = useState(60);
  const [regionalChecks, setRegionalChecks] = useState(localChecks);
  const meta = TYPES.find((t) => t.type === type)!;
  const profileValid = !meta.profile || /^[A-Z][A-Z0-9_]{0,62}$/.test(target.trim());
  const submit = async () => {
    const name = type === "push" ? target.trim() : target.trim().replace(/^(?:https?|wss?|grpcs?):\/\//, "").split("/")[0] || target.trim();
    const config: Record<string, unknown> = {};
    if (type === "keyword") config.keyword = keyword;
    if (type === "json") {
      config.jsonPath = jsonPath;
      config.expectedValue = expectedValue;
    }
    if (type === "dns" && expectedDns.trim()) config.expected = expectedDns.trim();
    const regions = type === "push" ? [] : parseRegions(regionalChecks.labels);
    const { minRegions, requiredRegions } = regions.length ? regionalChecks : localChecks;
    const result = await create.mutateAsync({ name, type, target: target.trim(), intervalSeconds: interval, timeoutSeconds: 10, retries: 2, config, regions, minRegions, requiredRegions }).catch(() => undefined);
    if (!result) return;
    setTarget("");
    setRegionalChecks(localChecks);
    onOpenChange(false);
    navigate(`/monitors/${result.monitor.id}`);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent className="sm:max-w-xl">
        <DialogHeader>
          <DialogTitle>Add monitor</DialogTitle>
          <DialogDescription>Checks run locally or from the probe regions you select. Failed checks are retried twice.</DialogDescription>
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
              {t.label}
            </button>
          ))}
        </div>
        <p className="-mt-1 text-[13px] text-muted-foreground">{meta.hint}</p>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {meta.profile ? "Connection profile" : type === "push" ? "Name" : "Target"}
          <Input value={target} onChange={(e) => setTarget(e.target.value)} placeholder={meta.placeholder} className="font-mono" />
          {meta.profile && <span className="text-xs font-normal text-muted-foreground">Set <code className="break-all">CROWSNEST_MONITOR_{type.toUpperCase()}_{profileValid && target.trim() ? target.trim() : "PROFILE"}</code> on the worker.</span>}
        </label>
        {type === "keyword" && (
          <label className="grid gap-1.5 text-[13px] font-medium">
            Required keyword
            <Input value={keyword} onChange={(e) => setKeyword(e.target.value)} placeholder="Sign in" />
          </label>
        )}
        {type === "json" && (
          <div className="grid gap-2 sm:grid-cols-2">
            <label className="grid gap-1.5 text-[13px] font-medium">
              JSON path
              <Input value={jsonPath} onChange={(e) => setJsonPath(e.target.value)} className="font-mono" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Expected value
              <Input value={expectedValue} onChange={(e) => setExpectedValue(e.target.value)} className="font-mono" />
            </label>
          </div>
        )}
        {type === "dns" && (
          <label className="grid gap-1.5 text-[13px] font-medium">
            Expected value (optional)
            <Input value={expectedDns} onChange={(e) => setExpectedDns(e.target.value)} placeholder="mx.example.com" className="font-mono" />
          </label>
        )}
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
        {type !== "push" && (
          <details className="rounded-lg border p-3">
            <summary className="cursor-pointer text-sm font-medium">Regional checks</summary>
            <div className="mt-3"><RegionalCheckFields value={regionalChecks} onChange={setRegionalChecks} /></div>
          </details>
        )}
        {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            Cancel
          </Button>
          <Button disabled={!target.trim() || !profileValid || (type === "keyword" && !keyword.trim()) || create.isPending} onClick={() => void submit()}>
            {create.isPending ? "Adding..." : "Add monitor"}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function MonitorsPage() {
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const query = useMonitors();
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<(typeof FILTERS)[number]["key"]>("all");

  const monitors = query.data ?? [];
  const list = useMemo(() => {
    const term = q.trim().toLowerCase();
    return monitors
      .filter((m) => (filter === "all" || m.status === filter) && `${m.name} ${m.target}`.toLowerCase().includes(term))
      .sort((a, b) => ORDER[a.status] - ORDER[b.status]);
  }, [monitors, q, filter]);

  if (query.isPending || query.error) return <QueryState loading={query.isPending} error={query.error}>{null}</QueryState>;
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
                    {typeLabel(m.type)}
                  </Badge>
                </Link>
                <div className="truncate font-mono text-xs text-muted-foreground">
                  {m.target} - every {every(m.intervalSeconds)}
                </div>
              </div>
              <UptimeStrip bars={m.recent?.length ? m.recent : noBars} height="h-6" className="col-span-4 row-start-2 md:col-span-1 md:row-start-auto" label={(i) => `${60 - i} checks ago`} />
              <div className="text-right text-[13px]">{m.status === "paused" ? <span className="text-muted-foreground">Paused</span> : pct(m.uptime?.d1)}</div>
              <div className="hidden text-right text-[13px] text-muted-foreground md:block">{m.type === "push" ? "-" : `${m.avgMs ?? 0} ms`}</div>
              <RowMenu m={m} />
            </div>
          ))}
        </Card>
      )}

      <AddMonitorDialog open={params.get("add") === "1"} onOpenChange={(o) => !o && setParams({})} />
    </>
  );
}

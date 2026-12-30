import { IconActivityHeartbeat, IconDots, IconLayoutSidebarRightExpand, IconPlayerPause, IconPlus, IconRefresh, IconSearch, IconTrash } from "@tabler/icons-react";
import { useEffect, useMemo, useState } from "react";
import { Link, useNavigate, useSearchParams } from "react-router";

import { useCheckMonitor, useCreateMonitor, useDeleteMonitor, useMonitors, usePauseMonitor, type Monitor } from "@/api/hooks";
import { UptimeStrip } from "@/components/charts";
import { EmptyState, Seg } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { QueryState } from "@/components/query-state";
import { localChecks, parseRegions, RegionalCheckFields } from "@/components/regional-check-fields";
import { PageHeader, StatusDot } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { DropdownMenu, DropdownMenuContent, DropdownMenuItem, DropdownMenuSeparator, DropdownMenuTrigger } from "@/components/ui/dropdown-menu";
import { Input } from "@/components/ui/input";
import { pct } from "@/lib/format";
import { useTranslate } from "@/lib/i18n";
import { monitorAverageLabel } from "@/lib/monitor-helpers";

const FILTERS: { key: "all" | Monitor["status"]; labelKey: string }[] = [
  { key: "all", labelKey: "monitors.filterAll" },
  { key: "down", labelKey: "monitors.filterDown" },
  { key: "degraded", labelKey: "monitors.filterDegraded" },
  { key: "up", labelKey: "monitors.filterUp" },
  { key: "paused", labelKey: "monitors.filterPaused" },
];

const ORDER: Record<Monitor["status"], number> = { down: 0, degraded: 1, up: 2, paused: 3 };

export const TYPES: { type: Monitor["type"]; labelKey: string; hintKey: string; placeholder: string; profile?: boolean }[] = [
  { type: "http", labelKey: "monitorTypes.https", hintKey: "monitorTypes.hintHttps", placeholder: "https://example.com/healthz" },
  { type: "keyword", labelKey: "monitorTypes.keyword", hintKey: "monitorTypes.hintKeyword", placeholder: "https://example.com/login" },
  { type: "json", labelKey: "monitorTypes.json", hintKey: "monitorTypes.hintJson", placeholder: "https://example.com/health.json" },
  { type: "tcp", labelKey: "monitorTypes.tcp", hintKey: "monitorTypes.hintTcp", placeholder: "mx.example.com:587" },
  { type: "ping", labelKey: "monitorTypes.ping", hintKey: "monitorTypes.hintPing", placeholder: "192.0.2.10" },
  { type: "dns", labelKey: "monitorTypes.dns", hintKey: "monitorTypes.hintDns", placeholder: "MX example.com" },
  { type: "tls", labelKey: "monitorTypes.tls", hintKey: "monitorTypes.hintTls", placeholder: "example.com:443" },
  { type: "websocket", labelKey: "monitorTypes.websocket", hintKey: "monitorTypes.hintWebsocket", placeholder: "wss://example.com/socket" },
  { type: "smtp", labelKey: "monitorTypes.smtp", hintKey: "monitorTypes.hintSmtp", placeholder: "mail.example.com:25" },
  { type: "postgres", labelKey: "monitorTypes.postgres", hintKey: "monitorTypes.hintPostgres", placeholder: "APP", profile: true },
  { type: "mysql", labelKey: "monitorTypes.mysql", hintKey: "monitorTypes.hintMysql", placeholder: "APP", profile: true },
  { type: "redis", labelKey: "monitorTypes.redis", hintKey: "monitorTypes.hintRedis", placeholder: "CACHE", profile: true },
  { type: "grpc", labelKey: "monitorTypes.grpc", hintKey: "monitorTypes.hintGrpc", placeholder: "grpcs://example.com:443/api.Service" },
  { type: "mqtt", labelKey: "monitorTypes.mqtt", hintKey: "monitorTypes.hintMqtt", placeholder: "BROKER", profile: true },
  { type: "ntp", labelKey: "monitorTypes.ntp", hintKey: "monitorTypes.hintNtp", placeholder: "pool.ntp.org or ntp.example.com:123" },
  { type: "snmp", labelKey: "monitorTypes.snmp", hintKey: "monitorTypes.hintSnmp", placeholder: "udp://switch.example:161/1.3.6.1.2.1.1.3.0?community=public" },
  { type: "browser", labelKey: "monitorTypes.browser", hintKey: "monitorTypes.hintBrowser", placeholder: "https://example.com/checkout" },
  { type: "push", labelKey: "monitorTypes.push", hintKey: "monitorTypes.hintPush", placeholder: "nightly-backup" },
];

export const every = (s: number) => (s >= 3600 ? `${s / 3600} h` : s >= 60 ? `${s / 60} min` : `${s} s`);
export const typeLabel = (type: Monitor["type"]) => TYPES.find((t) => t.type === type)?.labelKey ?? type.toUpperCase();
const noBars = Array.from({ length: 60 }, () => "none" as const);
export const padRecent = (bars?: Monitor["recent"]) => {
  if (!bars?.length) return noBars;
  return bars.length >= 60 ? bars.slice(-60) : [...noBars.slice(0, 60 - bars.length), ...bars];
};

function RowMenu({ m }: { m: Monitor }) {
  const { t } = useTranslate();
  const app = useApp();
  const check = useCheckMonitor();
  const pause = usePauseMonitor(m.status === "paused");
  const del = useDeleteMonitor();
  return (
    <DropdownMenu>
      <DropdownMenuTrigger render={<Button variant="ghost" size="icon-sm" aria-label={t("monitors.actions", { name: m.name })} className="text-muted-foreground" />}>
        <IconDots />
      </DropdownMenuTrigger>
      <DropdownMenuContent align="end">
        <DropdownMenuItem disabled={check.isPending} onClick={() => check.mutate(m.id)}>
          <IconRefresh /> {t("monitors.checkNow")}
        </DropdownMenuItem>
        <DropdownMenuItem disabled={pause.isPending} onClick={() => pause.mutate(m.id)}>
          <IconPlayerPause /> {m.status === "paused" ? t("monitors.resume") : t("monitors.pause")}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem
          variant="destructive"
          onClick={async () => {
            if (await app.confirm({ title: t("monitors.deleteConfirm", { name: m.name }), action: t("common.delete"), danger: true })) del.mutate(m.id);
          }}
        >
          <IconTrash /> {t("common.delete")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function AddMonitorDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslate();
  const create = useCreateMonitor();
  const navigate = useNavigate();
  const [params] = useSearchParams();
  const [type, setType] = useState<Monitor["type"]>(params.get("type") === "push" ? "push" : "http");
  const [target, setTarget] = useState("");
  const [keyword, setKeyword] = useState("");
  const [jsonPath, setJsonPath] = useState("status");
  const [expectedValue, setExpectedValue] = useState("ok");
  const [expectedDns, setExpectedDns] = useState("");
  const [snmpCommunity, setSnmpCommunity] = useState("");
  const [snmpOid, setSnmpOid] = useState("");
  const [interval, setInterval] = useState(60);
  const [regionalChecks, setRegionalChecks] = useState(localChecks);
  const meta = TYPES.find((t) => t.type === type)!;
  const profileValid = !meta.profile || /^[A-Z][A-Z0-9_]{0,62}$/.test(target.trim());
  const submit = async () => {
    const name = type === "push" ? target.trim() : target.trim().replace(/^(?:https?|wss?|grpcs?|udp):\/\//, "").split("/")[0] || target.trim();
    const config: Record<string, unknown> = {};
    if (type === "keyword") config.keyword = keyword;
    if (type === "browser" && keyword.trim()) config.keyword = keyword.trim();
    if (type === "json") {
      config.jsonPath = jsonPath;
      config.expectedValue = expectedValue;
    }
    if (type === "dns" && expectedDns.trim()) config.expected = expectedDns.trim();
    if (type === "snmp") {
      if (snmpCommunity.trim()) config.community = snmpCommunity.trim();
      if (snmpOid.trim()) config.oid = snmpOid.trim();
    }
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
          <DialogTitle>{t("monitors.addMonitor")}</DialogTitle>
          <DialogDescription>{t("monitors.checkDesc")}</DialogDescription>
        </DialogHeader>
        <div className="grid grid-cols-2 gap-2 sm:grid-cols-4" role="radiogroup" aria-label={t("monitors.monitorType")}>
          {TYPES.map((typeItem) => (
              <button
                key={typeItem.type}
                type="button"
                role="radio"
                aria-checked={type === typeItem.type}
                onClick={() => setType(typeItem.type)}
                className="choice"
              >
              {t(typeItem.labelKey)}
            </button>
          ))}
        </div>
        <p className="-mt-1 text-[13px] text-muted-foreground">{t(meta.hintKey)}</p>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {meta.profile ? t("monitors.connectionProfile") : type === "push" ? t("monitors.name") : t("monitors.target")}
          <Input value={target} onChange={(e) => setTarget(e.target.value)} placeholder={meta.placeholder} className="font-mono" />
          {meta.profile && <span className="text-xs font-normal text-muted-foreground">Set <code className="break-all">CROWSNEST_MONITOR_{type.toUpperCase()}_{profileValid && target.trim() ? target.trim() : "PROFILE"}</code> on the worker.</span>}
        </label>
        {type === "keyword" && (
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("monitors.requiredKeyword")}
            <Input value={keyword} onChange={(e) => setKeyword(e.target.value)} placeholder="Sign in" />
          </label>
        )}
        {type === "json" && (
          <div className="grid gap-2 sm:grid-cols-2">
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("monitors.jsonPath")}
              <Input value={jsonPath} onChange={(e) => setJsonPath(e.target.value)} className="font-mono" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("monitors.expectedValue")}
              <Input value={expectedValue} onChange={(e) => setExpectedValue(e.target.value)} className="font-mono" />
            </label>
          </div>
        )}
        {type === "dns" && (
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("monitors.expectedDns")}
            <Input value={expectedDns} onChange={(e) => setExpectedDns(e.target.value)} placeholder="mx.example.com" className="font-mono" />
          </label>
        )}
        {type === "snmp" && (
          <div className="grid gap-2 sm:grid-cols-2">
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("monitors.snmpOid")}
              <Input value={snmpOid} onChange={(e) => setSnmpOid(e.target.value)} placeholder="1.3.6.1.2.1.1.3.0" className="font-mono" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("monitors.snmpCommunity")}
              <Input value={snmpCommunity} onChange={(e) => setSnmpCommunity(e.target.value)} placeholder="public" className="font-mono" />
            </label>
          </div>
        )}
        {type === "browser" && (
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("monitors.browserKeyword")}
            <Input value={keyword} onChange={(e) => setKeyword(e.target.value)} placeholder="Checkout" className="font-mono" />
          </label>
        )}
        <div className="grid gap-1.5 text-[13px] font-medium">
          {t("monitors.checkEvery")}
          <div className="flex flex-wrap gap-1.5" role="radiogroup" aria-label={t("monitors.interval")}>
            {[30, 60, 300, 900, 3600].map((s) => (
                <button
                key={s}
                type="button"
                role="radio"
                aria-checked={interval === s}
                onClick={() => setInterval(s)}
                className="choice"
              >
                {every(s)}
              </button>
            ))}
          </div>
        </div>
        {type !== "push" && (
          <details className="rounded-[10px] border border-line-2 p-3">
            <summary className="cursor-pointer text-sm font-medium focus-visible:outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">{t("monitors.regionalChecks")}</summary>
            <div className="mt-3"><RegionalCheckFields value={regionalChecks} onChange={setRegionalChecks} /></div>
          </details>
        )}
        {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>
            {t("common.cancel")}
          </Button>
          <Button disabled={!target.trim() || !profileValid || (type === "keyword" && !keyword.trim()) || create.isPending} onClick={() => void submit()}>
            {create.isPending ? t("common.creating") : t("monitors.addMonitor")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

export function MonitorsPage() {
  const { t } = useTranslate();
  const app = useApp();
  const [params, setParams] = useSearchParams();
  const navigate = useNavigate();
  const query = useMonitors();
  const [q, setQ] = useState("");
  const [filter, setFilter] = useState<(typeof FILTERS)[number]["key"]>("all");
  const [kbIndex, setKbIndex] = useState<number>(-1);

  const monitors = query.data ?? [];
  const list = useMemo(() => {
    const term = q.trim().toLowerCase();
    return monitors
      .filter((m) => (filter === "all" || m.status === filter) && `${m.name} ${m.target}`.toLowerCase().includes(term))
      .sort((a, b) => ORDER[a.status] - ORDER[b.status]);
  }, [monitors, q, filter]);

  useEffect(() => {
    setKbIndex((i) => (i >= list.length ? Math.max(-1, list.length - 1) : i));
  }, [list.length]);

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if (!list.length) return;
      const el = e.target as HTMLElement;
      if (el.closest("input, textarea, select, [contenteditable]") || e.ctrlKey || e.metaKey || e.altKey || document.querySelector("dialog[open], [role=dialog]")) return;
      if (e.key === "j") {
        e.preventDefault();
        setKbIndex((i) => (i < 0 ? 0 : Math.min(list.length - 1, i + 1)));
      } else if (e.key === "k") {
        e.preventDefault();
        setKbIndex((i) => (i < 0 ? list.length - 1 : Math.max(0, i - 1)));
      } else if (e.key === "Enter" && kbIndex >= 0 && list[kbIndex] && !el.closest("button, a")) {
        e.preventDefault();
        navigate(`/monitors/${list[kbIndex].id}`);
      } else if (e.key === "i" && kbIndex >= 0 && list[kbIndex]) {
        e.preventDefault();
        app.inspect(`check:${list[kbIndex].id}`);
      }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [list, kbIndex, navigate, app]);

  if (query.isPending || query.error) {
    return (
      <div className="page">
        <h1 className="sr-only">{t("monitors.title")}</h1>
        <QueryState
          loading={query.isPending}
          error={query.error}
          onRetry={() => void query.refetch()}
          help={t("common.loadErrorHelp")}
          retryLabel={t("common.tryAgain")}
        >
          {null}
        </QueryState>
      </div>
    );
  }
  const live = monitors.filter((m) => m.status !== "paused");

  return (
    <div className="page">
      <PageHeader
        title={t("monitors.title")}
        description={t("monitors.upSummary", { up: live.filter((m) => m.status === "up").length, total: live.length })}
        actions={
          <Button onClick={() => setParams({ add: "1" })}>
            <IconPlus /> {t("monitors.addMonitor")}
          </Button>
        }
      />

      <div className="bar">
        <label className="input" style={{ width: 260, maxWidth: "100%" }}>
          <IconSearch size={15} aria-hidden />
          <input value={q} onChange={(e) => setQ(e.target.value)} placeholder={t("monitors.filter")} aria-label={t("monitors.filter")} />
        </label>
        <Seg
          label={t("monitors.statusFilter")}
          value={filter}
          onChange={setFilter}
          items={FILTERS.map((f) => ({
            value: f.key,
            label: (
              <>
                {t(f.labelKey)} <span className="text-text-3">{monitors.filter((m) => f.key === "all" || m.status === f.key).length}</span>
              </>
            ),
          }))}
        />
      </div>

      {list.length === 0 ? (
        <section className="card">
          <EmptyState
            icon={IconActivityHeartbeat}
            title={monitors.length ? t("monitors.noMonitors") : t("monitors.noMonitorsYet")}
            action={
              monitors.length ? (
                <button type="button" className="btn" onClick={() => { setQ(""); setFilter("all"); }}>
                  {t("domains.resetFilters")}
                </button>
              ) : (
                <button type="button" className="btn pri" onClick={() => setParams({ add: "1" })}>
                  <IconPlus size={15} /> {t("monitors.addMonitor")}
                </button>
              )
            }
          >
            {monitors.length ? null : t("monitors.noMonitorsYetDesc")}
          </EmptyState>
        </section>
      ) : (
        <section className="card list-rows overflow-hidden">
          <div className="hidden grid-cols-[auto_minmax(0,14rem)_1fr_4.5rem_4.5rem_4.25rem] gap-x-4 px-4 py-2.5 text-xs text-text-3 md:grid">
            <span className="w-3.5" />
            <span>{t("monitors.monitor")}</span>
            <span>{t("monitors.last60Checks")}</span>
            <span className="text-right">{t("monitors.h24")}</span>
            <span className="text-right">{t("monitors.avg")}</span>
            <span />
          </div>
          {list.map((m, idx) => (
            <div
              key={m.id}
              data-status={m.status === "down" ? "down" : m.status === "degraded" ? "warn" : undefined}
              data-kb-active={idx === kbIndex ? "true" : undefined}
              onClick={(e) => (e.target as HTMLElement).closest("button,a") || navigate(`/monitors/${m.id}`)}
              className="mon-row grid cursor-pointer grid-cols-[auto_1fr_auto_auto] items-center gap-x-4 gap-y-2 px-4 py-3 transition-colors hover:bg-raise-2 md:grid-cols-[auto_minmax(0,14rem)_1fr_4.5rem_4.5rem_4.25rem]"
            >
              <StatusDot status={m.status} />
              <div className="min-w-0">
                <Link to={`/monitors/${m.id}`} className="flex min-h-6 items-center gap-2 font-medium hover:underline">
                  <span className="truncate">{m.name}</span>
                  <span className="tag">{t(typeLabel(m.type))}</span>
                </Link>
                <div className="truncate font-mono text-xs text-text-3">
                  {m.target} - every {every(m.intervalSeconds)}
                </div>
              </div>
              <UptimeStrip bars={padRecent(m.recent)} height={24} className="col-span-4 row-start-2 md:col-span-1 md:row-start-auto" label={(i) => `${60 - i} checks ago`} />
              <div className="text-right text-[13px]">{m.status === "paused" ? <span className="text-text-3">{t("monitors.paused")}</span> : pct(m.uptime?.d1)}</div>
              <div className="hidden text-right text-[13px] text-text-3 md:block">{monitorAverageLabel(m)}</div>
              <div className="flex items-center justify-end gap-0.5">
                <Button variant="ghost" size="icon-sm" aria-label={`Inspect ${m.name}`} title="Inspect (i)" className="hidden text-muted-foreground sm:inline-flex" onClick={() => app.inspect(`check:${m.id}`)}>
                  <IconLayoutSidebarRightExpand size={15} />
                </Button>
                <RowMenu m={m} />
              </div>
            </div>
          ))}
        </section>
      )}

      <AddMonitorDialog open={params.get("add") === "1"} onOpenChange={(o) => !o && setParams({})} />
    </div>
  );
}

import { Checkbox } from "@/components/ui/checkbox";
import { IconBrandDocker, IconCopy, IconLayoutGrid, IconLayoutList, IconPencil, IconPlus, IconTable, IconTrash } from "@tabler/icons-react";
import { Link, useNavigate, useSearchParams } from "react-router";
import { useEffect, useMemo, useState, type FormEvent } from "react";
import { useApp } from "@/components/pennant/state";
import { HeatLegend, Heatmap } from "@/components/charts";
import { Card, Meter, Pennant, Seg, Spark, StatusPill } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { SortTh, useSort } from "@/components/pennant/sort";
import { QueryState } from "@/components/query-state";
import { Input } from "@/components/ui/input";
import {
  useMe,
  useCheckProxmoxConnection,
  useCreateHost,
  useCreateProxmoxConnection,
  useDeleteProxmoxConnection,
  useHealth,
  useHosts,
  useHostsHeatmap,
  useHostContainers,
  useInstallDefaultHostAlerts,
  useProxmoxConnections,
  useProxmoxGuests,
  useUpdateHost,
  useUpdateProxmoxConnection,
} from "@/api/hooks";
import type { Host, HostContainer, ProxmoxConnection, ProxmoxGuest } from "@/api/hooks";
import { useTranslate } from "@/lib/i18n";
import { sanitizeText } from "@/lib/issues-helpers";
import {
  cpuPercent,
  formatBytes,
  formatRate,
  freshnessLabel,
  parseVmids,
  proxmoxGuestLabel,
  proxmoxGuestTone,
  ratioPercent,
} from "@/lib/proxmox-helpers";

const fallbackText = (t: (key: string, vars?: Record<string, string | number>) => string, key: string, fallback: string, vars?: Record<string, string | number>) => {
  const v = t(key, vars);
  return v === key ? fallback.replace(/\{\{(\w+)\}\}/g, (_m, k: string) => String(vars?.[k] ?? "")) : v;
};

type Metric = "cpu" | "mem" | "io";
const metrics: Record<Metric, { label: string; long: string; max: number }> = {
  cpu: { label: "CPU", long: "CPU used", max: 100 },
  mem: { label: "Memory", long: "Memory used", max: 100 },
  io: { label: "IO wait", long: "Time waiting on disk", max: 40 },
};
const pct = (v: number) => (Number.isFinite(v) ? `${Math.round(v)}%` : "-");
const tone = (v: number, warnAt = 75) => (v >= warnAt + 10 ? "var(--red)" : v >= warnAt ? "var(--amber)" : "var(--text-3)");
const heatStatus = (s: string): "up" | "warn" | "down" | "off" => (s === "up" || s === "warn" || s === "down" ? s : "off");

type HostRow = {
  id: string;
  name: string;
  role: string;
  os: string;
  cores: number;
  status: "up" | "warn" | "down" | "off";
  cpu: number;
  mem: number;
  disk: number;
  io: number;
  lastSeen: string;
  containers: number;
  labels: Record<string, string>;
  note?: string;
};

const tagText = (labels: Record<string, string>) => Object.entries(labels).map(([k, v]) => (v ? `${k}=${v}` : k)).join(", ");
const parseTags = (text: string) => {
  const labels: Record<string, string> = {};
  for (const part of text.split(",")) {
    const trimmed = part.trim();
    if (!trimmed) continue;
    const eq = trimmed.indexOf("=");
    const key = (eq >= 0 ? trimmed.slice(0, eq) : trimmed).trim();
    if (key) labels[key] = eq >= 0 ? trimmed.slice(eq + 1).trim() : "";
  }
  return labels;
};

function hostStatus(h: Host): HostRow["status"] {
  if (h.status === "up" || h.status === "warn" || h.status === "down") return h.status;
  return "off";
}

function metricValue(h: Host, key: string): number {
  const m = h.latestMetrics as Record<string, unknown> | null | undefined;
  if (!m) return Number.NaN;
  const v = m[key];
  return typeof v === "number" ? v : Number.NaN;
}

function hostToRow(h: Host, locale = "en-GB"): HostRow {
  const status = hostStatus(h);
  return {
    id: `host:${h.id}`,
    name: h.name,
    role: h.role || h.source || "Host",
    os: h.os || "unknown",
    cores: h.cores || 0,
    status,
    cpu: metricValue(h, "cpuPct"),
    mem: metricValue(h, "memPct"),
    disk: metricValue(h, "diskPct"),
    io: metricValue(h, "cpuIOWaitPct"),
    lastSeen: h.lastSeenAt ? new Date(h.lastSeenAt).toLocaleString(locale) : "",
    containers: h.containerCount ?? 0,
    labels: (h.labels ?? {}) as Record<string, string>,
    note: status === "down" ? "Agent has not checked in." : h.status === "pending" ? "Waiting for the first heartbeat." : undefined,
  };
}

type Enrolled = { id: string; name: string; token: string; installCommand: string };

export function HostsPage() {
  const { inspect, toast } = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-GB";
  const navigate = useNavigate();
  const [params, setParams] = useSearchParams();
  const user = useMe().data?.user.id;
  const preference = "cn.host-view." + user;
  const [view, setView] = useState(() => {
    const saved = localStorage.getItem(preference);
    return saved === "heat" || saved === "table" || saved === "cards" ? saved : "pressure" as const;
  });
  const selected = params.get("source");
  const source = selected === "proxmox" || selected === "agent" || selected === "beszel" ? selected : "";
  const [metric, setMetric] = useState<Metric>("cpu");
  const adding = params.get("add") === "1";
  const setAdding = (open: boolean) => {
    const next = new URLSearchParams(params);
    if (open) next.set("add", "1");
    else {
      next.delete("add");
      setEnrolled(null);
    }
    setParams(next, { replace: true });
  };
  const [hostName, setHostName] = useState("");
  const [enrolled, setEnrolled] = useState<Enrolled | null>(null);
  const [tag, setTag] = useState("");
  const [editing, setEditing] = useState<HostRow | null>(null);
  const hostsQuery = useHosts();
  const heatmapQuery = useHostsHeatmap(view === "pressure" ? "cpu" : metric, view === "pressure" || view === "heat");
  const containersQuery = useHostContainers(undefined);
  const createHost = useCreateHost();
  const installAlerts = useInstallDefaultHostAlerts();
  const hosts = useMemo(() => (hostsQuery.data ?? [])
    .filter((host) => !source || host.source === source)
    .filter((host) => !tag || Object.prototype.hasOwnProperty.call(host.labels ?? {}, tag)), [hostsQuery.data, source, tag]);
  const tags = useMemo(() => [...new Set((hostsQuery.data ?? []).flatMap((host) => Object.keys(host.labels ?? {})))].sort(), [hostsQuery.data]);
  const connected = enrolled && hostsQuery.data?.find((h) => h.id === enrolled.id && h.lastSeenAt);
  const rows = useMemo(() => hosts.map((h) => hostToRow(h, locale)).sort((a, b) => a.name.localeCompare(b.name)), [hosts, locale]);
  const hostNames = useMemo(() => new Map(hosts.map((h) => [h.id, h.name])), [hosts]);
  const m = metrics[metric]!;

  const heatmap = heatmapQuery.data;
  const heatmapStart = heatmap ? new Date(heatmap.start * 1000) : null;
  const heatmapT0 = heatmapStart ? heatmapStart.getHours() * 60 + heatmapStart.getMinutes() : 0;
  const heatmapStep = heatmap ? Math.max(1, Math.round(heatmap.stepSeconds / 60)) : 5;
  const hostIds = useMemo(() => new Set(hosts.map((h) => h.id)), [hosts]);
  const heatmapRows = useMemo(() => (heatmap?.rows ?? [])
    .filter((r) => hostIds.has(r.id) && r.values.some((v) => v != null))
    .map((r) => ({
      id: r.id,
      name: r.name,
      sub: r.role,
      status: heatStatus(r.status),
      values: r.values.map((v) => (v == null ? Number.NaN : v)),
      now: pct(r.now ?? Number.NaN),
    })), [heatmap, hostIds]);

  if (hostsQuery.isPending) {
    return (
      <div className="page">
        <h1 className="sr-only">Hosts</h1>
        <QueryState loading error={null}>{null}</QueryState>
      </div>
    );
  }
  if (hostsQuery.error) {
    return (
      <div className="page">
        <h1 className="sr-only">Hosts</h1>
        <QueryState loading={false} error={hostsQuery.error}>{null}</QueryState>
      </div>
    );
  }

  const health = useHealth().data;
  const hostHealth = health ? {
    attention: [...health.needs, ...health.soon].filter((i) => i.kind === "host").length,
    pending: [...health.unwatched, ...health.stale].filter((i) => i.kind === "host").length,
  } : null;
  const attention = hostHealth ? hostHealth.attention : hosts.filter((h) => h.status === "down" || h.status === "warn").length;
  const pending = hostHealth ? hostHealth.pending : hosts.filter((h) => h.status === "pending" || h.status === "off").length;
  const summary = [
    t("daily.hostCount", { count: hosts.length }),
    attention ? t("daily.attentionCount", { count: attention }) : "",
    pending ? t("daily.noReport", { count: pending }) : "",
  ].filter(Boolean).join(" / ");

  const openAdd = () => {
    setHostName("");
    setEnrolled(null);
    createHost.reset();
    setAdding(true);
  };
  const copyText = (text: string, message: string) => {
    navigator.clipboard?.writeText(text).then(() => toast(message)).catch(() => toast("Could not copy automatically. Select the text and copy it."));
  };
  const onCreate = async (e: FormEvent) => {
    e.preventDefault();
    const name = hostName.trim();
    if (!name) return;
    try {
      const result = await createHost.mutateAsync({ name });
      setEnrolled({ id: result.host.id, name: result.host.name, token: result.token, installCommand: result.installCommand });
    } catch {
      // The mutation error is rendered inside the dialog.
    }
  };

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.hosts")}</h1>
          <p>{summary}</p>
        </div>
        <span className="grow" />
        <button
          type="button"
          className="btn ghost"
          disabled={installAlerts.isPending}
          onClick={() => installAlerts.mutate(undefined, {
            onSuccess: (data) => toast(`Default alerts ready: ${data.created} created, ${data.existing} existing.`, { tone: "up" }),
            onError: (err) => toast(err instanceof Error ? err.message : "Could not install default host alerts.", { tone: "down" }),
          })}
        >
          {installAlerts.isPending ? t("common.loading") : t("daily.defaultAlerts")}
        </button>
        <button type="button" className="btn pri" onClick={openAdd}>
          <IconPlus size={15} />
          {t("daily.addHost")}
        </button>
      </div>

      <div className="bar">
        <Seg
          size="sm"
          label="Source"
          items={[
            { value: "", label: "All" },
            { value: "agent", label: "Agent" },
            { value: "beszel", label: "Beszel" },
            { value: "proxmox", label: "Proxmox" },
          ]}
          value={source}
          onChange={(v) => setParams(v ? { source: v } : {})}
        />
        <span className="grow" />
        <Seg
          label="View"
          items={[
            { value: "pressure", label: t("daily.pressure") },
            { value: "heat", label: <><IconLayoutList size={14} />{t("daily.history")}</> },
            { value: "table", label: <><IconTable size={14} />{t("daily.table")}</> },
            { value: "cards", label: <><IconLayoutGrid size={14} />{t("daily.cards")}</> },
          ]}
          value={view}
          onChange={(v) => { setView(v); localStorage.setItem(preference, v); }}
        />
      </div>

      {tags.length > 0 && (
        <div className="bar">
          <Seg size="sm" label="Tag" value={tag} onChange={setTag}
            items={[{ value: "", label: "All tags" }, ...tags.map((name) => ({ value: name, label: name }))]} />
        </div>
      )}

      {source === "proxmox" && <ProxmoxPanel />}

      {hosts.length === 0 && source !== "proxmox" ? (
        <Card>
          <div className="py-8 text-center">
            <p style={{ margin: 0, color: "var(--text-2)" }}>{t("daily.noHostsYet")}</p>
            <p className="sub" style={{ margin: "6px 0 16px" }}>{t("daily.addHostHint")}</p>
            <button type="button" className="btn pri" onClick={openAdd}>
              <IconPlus size={15} />
              {t("daily.addHost")}
            </button>
          </div>
        </Card>
      ) : null}

      {hosts.length > 0 && view === "pressure" && (
        <Pressure rows={rows} history={heatmapRows} failed={!!heatmapQuery.error} onEdit={setEditing} />
      )}
      {hosts.length > 0 && view === "heat" && (
        <Card
          title={`${m.long}, last ${heatmap?.hours ?? 6} hours`}
          action={
            <>
              <HeatLegend max={m.max} unit={pct} />
              <Seg size="sm" label="Metric" items={(Object.keys(metrics) as Metric[]).map((k) => ({ value: k, label: metrics[k].label }))} value={metric} onChange={setMetric} />
            </>
          }
        >
          {heatmapQuery.isPending ? (
            <p className="sub" role="status">{t("common.loadingHeatmap")}</p>
          ) : heatmapQuery.error ? (
            <div role="alert" className="callout down">
              {heatmapQuery.error instanceof Error ? heatmapQuery.error.message : t("common.hostHeatmapError")}
            </div>
          ) : heatmapRows.length === 0 ? (
            <p className="sub">{t("common.noHostPoints")}</p>
          ) : (
            <>
              <p className="sub" style={{ margin: "-4px 0 12px" }}>{t("daily.heatHint", { count: heatmapStep })}</p>
              <Heatmap
                rows={heatmapRows}
                t0={heatmapT0}
                step={heatmapStep}
                max={m.max}
                unit={pct}
                metric={m.long}
                onRow={(id) => navigate("/hosts/" + encodeURIComponent(id))}
              />
            </>
          )}
        </Card>
      )}

      {hosts.length > 0 && view === "table" && <HostTable rows={rows} onOpen={inspect} onEdit={setEditing} />}

      {hosts.length > 0 && view === "cards" && (
        <div className="host-cards">
          {rows.map((h) => (
            <HostCard key={h.id} h={h} onOpen={() => inspect(h.id)} onEdit={() => setEditing(h)} />
          ))}
        </div>
      )}

      {hosts.length > 0 && (
        <Containers
          containers={(containersQuery.data ?? []).filter((c) => hostIds.has(c.hostId))}
          loading={containersQuery.isPending}
          error={containersQuery.error}
          hostNames={hostNames}
          onOpen={inspect}
        />
      )}

      <Modal open={adding} onClose={() => setAdding(false)} label="Add a host" className="add-host">
        <div style={{ padding: 22 }}>
          {connected ? (
            <div role="status"><h2 className="up">{connected.name} connected</h2>
              <Link className="btn pri mt-4" to={"/hosts/" + connected.id}>Open host</Link></div>
          ) : enrolled ? (
            <>
              <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>Waiting for the first report</h2>
              <p className="dim" style={{ margin: "0 0 14px" }}>
                {enrolled.name} is registered. Copy the token now: it is shown once and cannot be read again.
              </p>
              <div style={{ display: "grid", gap: 12 }}>
                <div>
                  <span className="sub" style={{ display: "block", marginBottom: 6 }}>Agent token (shown once)</span>
                  <div className="code">
                    <pre className="mono" role="region" aria-label="Host agent token" tabIndex={0}>{enrolled.token}</pre>
                    <button type="button" className="icon-btn" aria-label="Copy agent token" onClick={() => copyText(enrolled.token, "Token copied.")}>
                      <IconCopy size={15} />
                    </button>
                  </div>
                </div>
                <div>
                  <span className="sub" style={{ display: "block", marginBottom: 6 }}>Run this on the host</span>
                  <div className="code">
                    <pre className="mono" role="region" aria-label="Host installation command" tabIndex={0}>{enrolled.installCommand}</pre>
                    <button type="button" className="icon-btn" aria-label="Copy command" onClick={() => copyText(enrolled.installCommand, "Command copied. The host appears here after its first heartbeat.")}>
                      <IconCopy size={15} />
                    </button>
                  </div>
                </div>
              </div>
              <p className="sub" style={{ margin: "12px 0 0" }}>The agent dials out, so no port needs to be open. It connects to the server's configured public URL.</p>
              <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 18 }}>
                <button type="button" className="btn pri" onClick={() => setAdding(false)}>Close</button>
              </div>
            </>
          ) : (
            <form onSubmit={(e) => void onCreate(e)}>
              <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>Add a host</h2>
              <p className="dim" style={{ margin: "0 0 14px" }}>Name the host, then run the one-line command from the server on it. The agent dials out, so no port needs to be open.</p>
              <label className="grid gap-1.5 text-[13px] font-medium">
                Host name
                <Input
                  autoFocus
                  value={hostName}
                  onChange={(e) => setHostName(e.target.value)}
                  placeholder="prod-api-1"
                  maxLength={120}
                  required
                />
              </label>
              {createHost.error ? (
                <p role="alert" className="callout down" style={{ marginTop: 12 }}>
                  {createHost.error instanceof Error ? createHost.error.message : "Could not create the host."}
                </p>
              ) : null}
              <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 18 }}>
                <button type="button" className="btn ghost" onClick={() => setAdding(false)}>
                  Cancel
                </button>
                <button type="submit" className="btn pri" disabled={createHost.isPending || hostName.trim() === ""}>
                  {createHost.isPending ? "Creating..." : "Create host"}
                </button>
              </div>
            </form>
          )}
        </div>
      </Modal>

      <EditHostDialog host={editing} onClose={() => setEditing(null)} />
    </div>
  );
}

function EditHostDialog({ host, onClose }: { host: HostRow | null; onClose: () => void }) {
  const { t } = useTranslate();
  const { toast } = useApp();
  const update = useUpdateHost();
  const [name, setName] = useState("");
  const [role, setRole] = useState("");
  const [tagsText, setTagsText] = useState("");
  useEffect(() => {
    if (!host) return;
    setName(host.name);
    setRole(host.role);
    setTagsText(tagText(host.labels));
    update.reset();
  }, [host]);
  const submit = (e: FormEvent) => {
    e.preventDefault();
    if (!host || !name.trim()) return;
    update.mutate(
      { id: host.id.replace(/^host:/, ""), body: { name: name.trim(), role: role.trim(), labels: parseTags(tagsText) } },
      {
        onSuccess: () => { toast(fallbackText(t, "daily.hostUpdated", "Host updated."), { tone: "up" }); onClose(); },
        onError: (err) => toast(err instanceof Error ? err.message : fallbackText(t, "daily.hostUpdateFailed", "Could not update the host."), { tone: "down" }),
      },
    );
  };
  return (
    <Modal open={!!host} onClose={onClose} label={fallbackText(t, "daily.editHost", "Edit host")} className="add-host">
      <form onSubmit={submit} style={{ padding: 22, display: "grid", gap: 12 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>{fallbackText(t, "daily.editHost", "Edit host")}</h2>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {fallbackText(t, "daily.hostName", "Name")}
          <Input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} required />
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {fallbackText(t, "daily.hostRole", "Role / group")}
          <Input value={role} onChange={(e) => setRole(e.target.value)} maxLength={80} placeholder="API, Database, Proxy" />
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          {fallbackText(t, "daily.hostTags", "Tags")}
          <Input value={tagsText} onChange={(e) => setTagsText(e.target.value)} maxLength={240} placeholder="env=prod, team=payments, critical" />
          <span className="sub">{fallbackText(t, "daily.hostTagsHint", "Comma-separated key=value tags. A bare word is a tag with no value.")}</span>
        </label>
        {update.error ? (
          <p role="alert" className="callout down">{update.error instanceof Error ? update.error.message : fallbackText(t, "daily.hostUpdateFailed", "Could not update the host.")}</p>
        ) : null}
        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 6 }}>
          <button type="button" className="btn ghost" onClick={onClose}>{t("common.cancel")}</button>
          <button type="submit" className="btn pri" disabled={update.isPending || !name.trim()}>
            {update.isPending ? t("common.loading") : t("common.save")}
          </button>
        </div>
      </form>
    </Modal>
  );
}

type ProxmoxAction = "start" | "shutdown" | "reboot";

function ProxmoxPanel() {
  const app = useApp();
  const { toast } = app;
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-GB";
  const ft = (key: string, fallback: string, vars?: Record<string, string | number>) => fallbackText(t, key, fallback, vars);
  const connectionsQuery = useProxmoxConnections();
  const guestsQuery = useProxmoxGuests();
  const createConnection = useCreateProxmoxConnection();
  const updateConnection = useUpdateProxmoxConnection();
  const checkConnection = useCheckProxmoxConnection();
  const deleteConnection = useDeleteProxmoxConnection();
  const [params, setParams] = useSearchParams();
  const [adding, setAdding] = useState(params.get("connect") === "1");
  const [editingId, setEditingId] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [origin, setOrigin] = useState("");
  const [monitorTokenEnv, setMonitorTokenEnv] = useState("");
  const [allowedVmids, setAllowedVmids] = useState("");
  const [allowedPool, setAllowedPool] = useState("");
  const [actionTokenEnv, setActionTokenEnv] = useState("");
  const [actionsEnabled, setActionsEnabled] = useState(false);
  const [allowedActions, setAllowedActions] = useState<ProxmoxAction[]>(["start", "shutdown", "reboot"]);
  const [actionGuestVmids, setActionGuestVmids] = useState("");
  const [checkResults, setCheckResults] = useState<Record<string, { ok: boolean; message: string }>>({});
  const now = Date.now();
  const connections = connectionsQuery.data ?? [];
  const guests = guestsQuery.data ?? [];
  const connectionNames = useMemo(() => new Map(connections.map((c) => [c.id, c.name])), [connections]);
  const saving = createConnection.isPending || updateConnection.isPending;
  const saveError = createConnection.error ?? updateConnection.error;

  const resetForm = () => {
    setEditingId(null);
    setName("");
    setOrigin("");
    setMonitorTokenEnv("");
    setAllowedVmids("");
    setAllowedPool("");
    setActionTokenEnv("");
    setActionsEnabled(false);
    setAllowedActions(["start", "shutdown", "reboot"]);
    setActionGuestVmids("");
    createConnection.reset();
    updateConnection.reset();
  };
  const closeForm = () => {
    if (params.has("connect")) setParams({ source: "proxmox" }, { replace: true });
    setAdding(false);
    resetForm();
  };
  const openEdit = (conn: ProxmoxConnection) => {
    setEditingId(conn.id);
    setName(conn.name);
    setOrigin(conn.origin);
    setMonitorTokenEnv(conn.monitorTokenEnv);
    setAllowedVmids((conn.allowedVmids ?? []).join(", "));
    setAllowedPool(conn.allowedPool ?? "");
    setActionTokenEnv(conn.actionTokenEnv ?? "");
    setActionsEnabled(!!conn.actionsEnabled);
    const connActions = (conn.allowedActions ?? []).filter((a): a is ProxmoxAction => a === "start" || a === "shutdown" || a === "reboot");
    setAllowedActions(connActions.length ? connActions : ["start", "shutdown", "reboot"]);
    setActionGuestVmids((conn.actionGuestVmids ?? []).join(", "));
    createConnection.reset();
    updateConnection.reset();
    setAdding(true);
  };
  const toggleAction = (action: ProxmoxAction) => {
    setAllowedActions((prev) => (prev.includes(action) ? prev.filter((a) => a !== action) : [...prev, action]));
  };
  const onCreate = async (e: FormEvent) => {
    e.preventDefault();
    const vmids = parseVmids(allowedVmids);
    if (vmids === null) {
      toast(ft("daily.pxBadVmids", "Use positive numeric VMIDs separated by commas."), { tone: "down" });
      return;
    }
    const actionVmids = parseVmids(actionGuestVmids);
    if (actionVmids === null) {
      toast(ft("daily.pxBadActionVmids", "Use positive numeric action guest VMIDs separated by commas."), { tone: "down" });
      return;
    }
    if (actionsEnabled && (!actionTokenEnv.trim() || actionTokenEnv.trim() === monitorTokenEnv.trim())) {
      toast(ft("daily.pxNeedActionToken", "Set a separate action token env variable when power actions are enabled."), { tone: "down" });
      return;
    }
    const input = {
      name: name.trim(),
      origin: origin.trim(),
      monitorTokenEnv: monitorTokenEnv.trim(),
      allowedVmids: vmids,
      allowedPool: allowedPool.trim(),
      actionTokenEnv: actionTokenEnv.trim(),
      actionsEnabled,
      allowedActions: actionsEnabled ? allowedActions : [],
      actionGuestVmids: actionVmids,
    };
    try {
      if (editingId) {
        await updateConnection.mutateAsync({ id: editingId, body: input });
        toast(ft("daily.pxSaved", "Proxmox connection saved."), { tone: "up" });
      } else {
        await createConnection.mutateAsync(input);
        toast("Proxmox connection saved.", { tone: "up" });
      }
      closeForm();
    } catch {
      // Mutation error is rendered in the form.
    }
  };
  const onCheck = (conn: ProxmoxConnection) => {
    checkConnection.mutate(conn.id, {
      onSuccess: (res) => {
        const message = res.ok
          ? ft("daily.pxCheckOk", "Connection ok. Proxmox {{version}}{{release}}.", { version: res.version ?? "", release: res.release ? ` (${res.release})` : "" })
          : ft("daily.pxCheckFailed", "Connection check failed: {{error}}", { error: res.error ?? ft("daily.pxUnknownError", "unknown error") });
        setCheckResults((prev) => ({ ...prev, [conn.id]: { ok: res.ok, message } }));
        toast(message, { tone: res.ok ? "up" : "down" });
      },
      onError: (err) => {
        const message = err instanceof Error ? err.message : ft("daily.pxCheckError", "Could not check the Proxmox connection.");
        setCheckResults((prev) => ({ ...prev, [conn.id]: { ok: false, message } }));
        toast(message, { tone: "down" });
      },
    });
  };
  const onDelete = async (conn: ProxmoxConnection) => {
    if (!(await app.confirm({
      title: ft("daily.pxDeleteTitle", "Delete Proxmox connection {{name}}?", { name: conn.name }),
      body: ft("daily.pxDeleteBody", "Its discovered guests and mirrored Hosts rows are removed. The remote Proxmox cluster is not changed."),
      action: ft("daily.pxDelete", "Delete"),
      danger: true,
    }))) return;
    deleteConnection.mutate(conn.id, {
      onSuccess: () => toast(ft("daily.pxDeleted", "Proxmox connection deleted."), { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : ft("daily.pxDeleteError", "Could not delete the Proxmox connection."), { tone: "down" }),
    });
  };
  const connTone = (c: ProxmoxConnection): "up" | "warn" | "off" => c.lastError ? "warn" : c.lastPollAt ? "up" : "off";

  return (
    <Card
      title={ft("daily.pxTitle", "Proxmox VE")}
      sub={ft("daily.pxSub", "Read-only LXC discovery and status polls. Token values resolve from server environment variables; only the variable name is stored here.")}
      action={
        <button type="button" className="btn sm" onClick={() => (adding ? closeForm() : setAdding(true))}>
          <IconPlus size={14} />
          {adding ? ft("daily.pxClose", "Close") : ft("daily.pxAdd", "Add connection")}
        </button>
      }
    >
      {adding && (
        <form onSubmit={(e) => void onCreate(e)} style={{ display: "grid", gap: 12, marginBottom: 16 }}>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(180px, 1fr))", gap: 12 }}>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {ft("daily.pxDisplayName", "Display name")}
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={ft("daily.pxNamePlaceholder", "Home cluster")} maxLength={120} required />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {ft("daily.pxOrigin", "HTTPS origin")}
              <Input value={origin} onChange={(e) => setOrigin(e.target.value)} placeholder="https://pve.example.test:8006" required />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {ft("daily.pxMonitorTokenEnv", "Monitoring token env")}
              <Input value={monitorTokenEnv} onChange={(e) => setMonitorTokenEnv(e.target.value)} placeholder="CROWSNEST_PVE_TOKEN" required />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {ft("daily.pxAllowedVmids", "Allowed VMIDs")}
              <Input value={allowedVmids} onChange={(e) => setAllowedVmids(e.target.value)} placeholder="101, 102" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {ft("daily.pxAllowedPool", "Allowed pool")}
              <Input value={allowedPool} onChange={(e) => setAllowedPool(e.target.value)} placeholder={ft("daily.pxOptional", "optional")} />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {ft("daily.pxActionTokenEnv", "Action token env (optional)")}
              <Input value={actionTokenEnv} onChange={(e) => setActionTokenEnv(e.target.value)} placeholder="CROWSNEST_PVE_ACTION_TOKEN" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {ft("daily.pxActionGuests", "Action guest VMIDs")}
              <Input value={actionGuestVmids} onChange={(e) => setActionGuestVmids(e.target.value)} placeholder="101" />
            </label>
          </div>
          <div style={{ display: "flex", gap: 14, alignItems: "center", flexWrap: "wrap" }}>
            <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
              <Checkbox checked={actionsEnabled} onCheckedChange={(checked) => setActionsEnabled(checked === true)} />
              {ft("daily.pxEnableActions", "Enable opt-in power actions")}
            </label>
            {actionsEnabled && (
              <fieldset style={{ display: "flex", gap: 12, alignItems: "center", border: 0, padding: 0, margin: 0, flexWrap: "wrap" }}>
                <legend className="sub" style={{ padding: 0 }}>{ft("daily.pxAllowedActions", "Allowed actions")}</legend>
                {(["start", "shutdown", "reboot"] as const).map((action) => (
                  <label key={action} style={{ display: "flex", gap: 6, alignItems: "center", fontSize: 13 }}>
                    <Checkbox checked={allowedActions.includes(action)} onCheckedChange={() => toggleAction(action)} />
                    {action === "shutdown" ? ft("daily.pxShutdown", "Shutdown") : action === "reboot" ? ft("daily.pxReboot", "Reboot") : ft("daily.pxStart", "Start")}
                  </label>
                ))}
              </fieldset>
            )}
          </div>
          <p className="sub" style={{ margin: 0 }}>{ft("daily.pxTokenHint", "Set the monitoring token env variable on the server to tokenid=secret (for example monitor@pam!crowsnest=...). The value never goes to the browser or database. Power actions use a separate action token env (VM.PowerMgmt) and only apply to the action guest allowlist.")}</p>
          {saveError && (
            <p role="alert" className="callout down" style={{ margin: 0 }}>
              {saveError instanceof Error ? saveError.message : ft("daily.pxSaveError", "Could not save the Proxmox connection.")}
            </p>
          )}
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
            <button type="button" className="btn ghost" onClick={closeForm}>{t("common.cancel")}</button>
            <button type="submit" className="btn pri" disabled={saving || !name.trim() || !origin.trim() || !monitorTokenEnv.trim()}>
              {saving ? ft("daily.pxSaving", "Saving...") : editingId ? ft("daily.pxSaveChanges", "Save changes") : ft("daily.pxSaveConnection", "Save connection")}
            </button>
          </div>
        </form>
      )}

      {connectionsQuery.isPending ? (
        <p className="sub" role="status">{ft("daily.pxLoadingConnections", "Loading connections...")}</p>
      ) : connectionsQuery.error ? (
        <div role="alert" className="callout down">
          {connectionsQuery.error instanceof Error ? connectionsQuery.error.message : ft("daily.pxLoadError", "Could not load Proxmox connections.")}
        </div>
      ) : connections.length === 0 ? (
        <p className="sub" style={{ margin: 0 }}>
          {ft("daily.pxEmpty", "No Proxmox connections yet. Add a connection to discover LXC guests and start polling their status.")}
        </p>
      ) : (
        <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 10 }}>
          {connections.map((conn) => {
            const check = checkResults[conn.id];
            return (
            <li key={conn.id} style={{ padding: 12, borderRadius: 10, border: "1px solid var(--line)", display: "grid", gap: 6 }}>
              <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                <Pennant status={connTone(conn)} size={12} />
                <b>{sanitizeText(conn.name, 120)}</b>
                <span className="mono sub">{sanitizeText(conn.origin, 200)}</span>
                <span className="tag">{ft("daily.pxPoll", "{{count}}s poll", { count: conn.pollIntervalSeconds })}</span>
                {conn.allowedPool && <span className="tag">{ft("daily.pxPool", "pool {{name}}", { name: sanitizeText(conn.allowedPool, 80) })}</span>}
                {conn.allowedVmids.length > 0 && <span className="tag">{ft("daily.pxVmids", "VMIDs {{list}}", { list: conn.allowedVmids.join(", ") })}</span>}
                <span className="tag">{conn.actionsEnabled ? ft("daily.pxActionsOn", "actions on") : ft("daily.pxActionsOff", "actions off")}</span>
                <span className="sub" style={{ marginLeft: "auto" }}>
                  {conn.lastPollAt ? ft("daily.pxLastPoll", "Last poll {{time}}", { time: new Date(conn.lastPollAt).toLocaleString(locale) }) : ft("daily.pxNotPolled", "Not polled yet")}
                </span>
                <button
                  type="button"
                  className="btn sm ghost"
                  disabled={checkConnection.isPending}
                  aria-label={ft("daily.pxCheckAria", "Check Proxmox connection {{name}}", { name: conn.name })}
                  onClick={() => onCheck(conn)}
                >
                  {ft("daily.pxCheck", "Check")}
                </button>
                <button
                  type="button"
                  className="btn sm ghost"
                  aria-label={ft("daily.pxEditAria", "Edit Proxmox connection {{name}}", { name: conn.name })}
                  onClick={() => openEdit(conn)}
                >
                  <IconPencil size={13} />
                  {ft("daily.pxEdit", "Edit")}
                </button>
                <button
                  type="button"
                  className="btn sm ghost"
                  style={{ color: "var(--red)" }}
                  disabled={deleteConnection.isPending}
                  aria-label={ft("daily.pxDeleteAria", "Delete Proxmox connection {{name}}", { name: conn.name })}
                  onClick={() => void onDelete(conn)}
                >
                  <IconTrash size={13} />
                  {ft("daily.pxDelete", "Delete")}
                </button>
              </div>
              <div className="sub" style={{ display: "flex", gap: 10, flexWrap: "wrap" }}>
                <span>{ft("daily.pxTokenEnv", "token env")} <span className="mono">{sanitizeText(conn.monitorTokenEnv, 80)}</span></span>
                {conn.actionTokenEnv && <span>{ft("daily.pxActionEnv", "action env")} <span className="mono">{sanitizeText(conn.actionTokenEnv, 80)}</span></span>}
                {conn.actionsEnabled && <span>{ft("daily.pxAllowlist", "action allowlist {{list}}", { list: conn.actionGuestVmids?.length ? conn.actionGuestVmids.join(", ") : ft("daily.pxEmptyList", "empty") })}</span>}
                {conn.lastError && <span role="alert" style={{ color: "var(--red)" }}>{sanitizeText(conn.lastError, 240)}</span>}
                {check && (
                  <span role={check.ok ? "status" : "alert"} style={{ color: check.ok ? "var(--green-hi)" : "var(--red)" }}>
                    {sanitizeText(check.message, 240)}
                  </span>
                )}
              </div>
            </li>
            );
          })}
        </ul>
      )}

      <div style={{ marginTop: 18 }}>
        <div style={{ display: "flex", alignItems: "center", gap: 8, marginBottom: 8 }}>
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>{ft("daily.pxGuests", "LXC guests")}</h3>
          <span className="sub">{ft("daily.pxDiscovered", "{{count}} discovered", { count: guests.length })}</span>
        </div>
        {guestsQuery.isPending ? (
          <p className="sub" role="status">{ft("daily.pxLoadingGuests", "Loading guests...")}</p>
        ) : guestsQuery.error ? (
          <div role="alert" className="callout down">
            {guestsQuery.error instanceof Error ? guestsQuery.error.message : ft("daily.pxGuestsError", "Could not load Proxmox guests.")}
          </div>
        ) : guests.length === 0 ? (
          <p className="sub" style={{ margin: 0 }}>{ft("daily.pxGuestsEmpty", "No LXC guests discovered yet. The worker polls on save and every interval.")}</p>
        ) : (
          <GuestTable guests={guests} connectionNames={connectionNames} now={now} />
        )}
      </div>
    </Card>
  );
}

function GuestTable({ guests, connectionNames, now }: { guests: ProxmoxGuest[]; connectionNames: Map<string, string>; now: number }) {
  const { t } = useTranslate();
  const ft = (key: string, fallback: string, vars?: Record<string, string | number>) => fallbackText(t, key, fallback, vars);
  return (
    <div className="tw">
      <table className="t">
        <thead>
          <tr>
            <th scope="col">{ft("daily.pxColGuest", "Guest")}</th>
            <th scope="col" className="hide-sm">{ft("daily.pxColConnection", "Connection")}</th>
            <th scope="col">{ft("daily.pxColNode", "Node")}</th>
            <th scope="col">{ft("daily.pxColStatus", "Status")}</th>
            <th scope="col" className="r">CPU</th>
            <th scope="col" className="r hide-sm">{ft("daily.pxColMemory", "Memory")}</th>
            <th scope="col" className="r hide-sm">Disk</th>
            <th scope="col" className="hide-sm">{ft("daily.pxColNetwork", "Network")}</th>
            <th scope="col" className="hide-sm">{ft("daily.pxColFreshness", "Freshness")}</th>
          </tr>
        </thead>
        <tbody>
          {guests.map((g) => (
            <tr key={g.id}>
              <th scope="row">
                <b>{sanitizeText(g.name, 120)}</b>
                <span className="sub mono">{ft("daily.pxGuestMeta", "CT {{vmid}} · {{count}} cores", { vmid: g.vmid, count: g.cpus ?? 0 })}</span>
              </th>
              <td className="hide-sm">{connectionNames.get(g.connectionId) ?? g.connectionId}</td>
              <td className="mono">{sanitizeText(g.node, 80)}</td>
              <td>
                <span className="inline-flex items-center gap-1.5">
                  <Pennant status={proxmoxGuestTone(g.status)} size={12} />
                  {proxmoxGuestLabel(g.status, t)}
                </span>
              </td>
              <td className="r tabular-nums">{cpuPercent(g)}</td>
              <td className="r tabular-nums hide-sm">{formatBytes(g.memoryBytes)} / {formatBytes(g.maxMemoryBytes)} ({ratioPercent(g.memoryBytes, g.maxMemoryBytes)})</td>
              <td className="r tabular-nums hide-sm">{formatBytes(g.diskBytes)} / {formatBytes(g.maxDiskBytes)} ({ratioPercent(g.diskBytes, g.maxDiskBytes)})</td>
              <td className="hide-sm mono" style={{ whiteSpace: "nowrap" }}>{ft("daily.pxNetRates", "in {{in}} · out {{out}}", { in: formatRate(g.netInRate), out: formatRate(g.netOutRate) })}</td>
              <td className="hide-sm">
                <span className="sub">{freshnessLabel(g.lastSampleAt, now, t)}</span>
                {g.hostId && (
                  <>
                    {" "}
                    <Link to={`/hosts/${encodeURIComponent(g.hostId)}`} className="sub" style={{ textDecoration: "underline" }}>{ft("daily.pxHostPage", "Host page")}</Link>
                  </>
                )}
              </td>
            </tr>
          ))}
        </tbody>
      </table>
    </div>
  );
}

function Pressure({ rows, history, failed, onEdit }: {
  rows: HostRow[];
  history: { id: string; values: number[] }[];
  failed: boolean;
  onEdit: (host: HostRow) => void;
}) {
  const { t } = useTranslate();
  const navigate = useNavigate();
  const series = new Map(history.map((h) => ["host:" + h.id, h.values]));
  const peak = (h: HostRow) => Math.max(-1, ...[h.cpu, h.mem, h.disk].filter(Number.isFinite));
  const order = { down: 0, warn: 1, up: 2, off: 3 };
  const ranked = [...rows].sort((a, b) => order[a.status] - order[b.status] || peak(b) - peak(a));
  return (
    <section className="card pressure">
      {failed && <p role="alert" className="callout warn">CPU history is unavailable. Showing the last report.</p>}
      <div className="pressure-row pressure-labels">
        <span>{t("nav.hosts")}</span><span>{t("daily.cpu")} / 6 h</span>
        <span>{t("daily.cpu")}</span><span>{t("daily.memory")}</span><span>{t("daily.disk")}</span>
      </div>
      {ranked.map((h) => {
        const points = series.get(h.id);
        const dest = "/hosts/" + encodeURIComponent(h.id.slice(5));
        return (
          <div className="pressure-row" key={h.id} onClick={() => navigate(dest)}>
            <span className="site-name"><Pennant status={h.status} size={16} label={h.status === "off" ? t("daily.waiting") : undefined} />
              <span><Link to={dest} onClick={(e) => e.stopPropagation()}><b>{h.name}</b></Link>
                <small>{h.status === "up" ? h.role : h.status === "off" ? (h.lastSeen || t("daily.waiting")) : t(h.status === "warn" ? "daily.review" : "home.down")}
                  {Object.keys(h.labels).length > 0 && <span className="host-tags">{Object.entries(h.labels).map(([k, v]) => <i key={k}>{v ? `${k}=${v}` : k}</i>)}</span>}
                </small>
              </span>
            </span>
            <span className="pressure-history">{points && points.filter(Number.isFinite).length > 1 &&
              <Spark values={points} w={144} h={34} color="var(--d1)" />}</span>
            {(["cpu", "mem", "disk"] as const).map((key) => (
              <span className="pressure-value" key={key}>
                <small>{t(key === "mem" ? "daily.memory" : "daily." + key)}</small>
                {Number.isFinite(h[key]) && <>
                  {pct(h[key])}<Meter value={h[key]} color={h.status === "up" || h.status === "warn" ? tone(h[key]) : "var(--line-3)"} />
                </>}
              </span>
            ))}
            <button type="button" className="icon-btn pressure-edit" aria-label={fallbackText(t, "daily.editHostNamed", "Edit {{name}}", { name: h.name })}
              onClick={(e) => { e.stopPropagation(); onEdit(h); }}><IconPencil size={14} /></button>
          </div>
        );
      })}
    </section>
  );
}

function HostTable({ rows, onOpen, onEdit }: { rows: HostRow[]; onOpen: (id: string) => void; onEdit: (h: HostRow) => void }) {
  const { t } = useTranslate();
  const rank = { down: 0, warn: 1, off: 2, up: 3 };
  const { sorted, sort, toggle } = useSort(rows, { key: "status", dir: 1 }, (h, k) => {
    if (k === "status") return rank[h.status];
    if (k === "name") return h.name;
    if (k === "ctr") return h.containers;
    const v = h[k as "cpu" | "mem" | "disk" | "io"];
    return Number.isFinite(v) ? v : -1;
  });
  return (
    <Card pad={false}>
      <div className="tw">
        <table className="t">
          <thead>
            <tr>
              <SortTh k="name" sort={sort} toggle={toggle} first={1} style={{ width: "28%" }}>Host</SortTh>
              <SortTh k="status" sort={sort} toggle={toggle} first={1}>Status</SortTh>
              <SortTh k="cpu" sort={sort} toggle={toggle}>CPU</SortTh>
              <SortTh k="mem" sort={sort} toggle={toggle}>Memory</SortTh>
              <SortTh k="disk" sort={sort} toggle={toggle}>Disk</SortTh>
              <SortTh k="io" sort={sort} toggle={toggle} className="r">IO wait</SortTh>
              <SortTh k="ctr" sort={sort} toggle={toggle} className="r hide-sm">Containers</SortTh>
            </tr>
          </thead>
          <tbody>
            {sorted.map((h) => (
              <tr key={h.id} className="click" onClick={() => onOpen(h.id)}>
                <th scope="row">
                  <button type="button" className="cell-btn" onClick={(e) => { e.stopPropagation(); onOpen(h.id); }}>
                    <b>{h.name}</b>
                    <span className="sub">{h.role}. {h.os}, {h.cores} cores</span>
                  </button>
                  <Link to={`/hosts/${encodeURIComponent(h.id.replace(/^host:/, ""))}`} onClick={(e) => e.stopPropagation()} className="sub" style={{ marginLeft: 8 }}>
                    {fallbackText(t, "daily.hostPage", "Host page")}
                  </Link>
                  <button type="button" className="icon-btn" style={{ marginLeft: 4 }} aria-label={fallbackText(t, "daily.editHostNamed", "Edit {{name}}", { name: h.name })}
                    onClick={(e) => { e.stopPropagation(); onEdit(h); }}><IconPencil size={13} /></button>
                  {Object.keys(h.labels).length > 0 && <span className="host-tags">{Object.entries(h.labels).map(([k, v]) => <i key={k}>{v ? `${k}=${v}` : k}</i>)}</span>}
                </th>
                <td><StatusPill status={h.status}>{h.status === "off" ? t("daily.waiting") : undefined}</StatusPill></td>
                {(["cpu", "mem", "disk"] as const).map((k) => (
                  <td key={k}>
                    <span className="meter-cell">
                      <Meter value={Number.isFinite(h[k]) ? h[k] : 0} color={tone(h[k])} />
                      <span>{pct(h[k])}</span>
                    </span>
                  </td>
                ))}
                <td className="r" style={{ fontWeight: 550, color: h.io >= 20 ? "var(--red)" : undefined }}>{pct(h.io)}</td>
                <td className="r hide-sm">{h.containers}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}

function HostCard({ h, onOpen, onEdit }: { h: HostRow; onOpen: () => void; onEdit: () => void }) {
  const { t } = useTranslate();
  return (
    <div className="card host-card" data-status={h.status} role="button" tabIndex={0} onClick={onOpen} onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpen(); } }}>
      <span className="host-card-h">
        <Pennant status={h.status} size={16} label={h.status === "off" ? t("daily.waiting") : undefined} />
        <b>{h.name}</b>
        <button type="button" className="icon-btn" aria-label={fallbackText(t, "daily.editHostNamed", "Edit {{name}}", { name: h.name })} onClick={(e) => { e.stopPropagation(); onEdit(); }} onKeyDown={(e) => e.stopPropagation()}><IconPencil size={13} /></button>
        <span className="sub" style={{ marginLeft: "auto" }}>{h.lastSeen ? `Last seen ${h.lastSeen}` : "Never seen"}</span>
      </span>
      <span className="sub" style={{ display: "block", marginTop: 2 }}>{h.role}{h.os ? `, ${h.os}` : ""}</span>
      <span className="host-meters">
        {(
          [
            ["CPU", h.cpu, 75],
            ["Memory", h.mem, 75],
            ["Disk", h.disk, 75],
            ["IO wait", h.io, 15],
          ] as const
        ).map(([k, v, at]) => (
          <span key={k} className="hm-row">
            <span className="sub">{k}</span>
            <Meter value={Number.isFinite(v) ? Math.min(100, k === "IO wait" ? v * 2.5 : v) : 0} color={tone(v, at)} />
            <b style={{ color: Number.isFinite(v) && v >= at ? tone(v, at) : undefined }}>{pct(v)}</b>
          </span>
        ))}
      </span>
      <span className="host-card-f">
        <span className="sub">{Number.isFinite(h.cpu) ? "Latest sample" : "No metric sample yet"}</span>
        <span className="sub" style={{ marginLeft: "auto", display: "inline-flex", alignItems: "center", gap: 10 }}>
          <Link to={`/hosts/${encodeURIComponent(h.id.replace(/^host:/, ""))}`} onClick={(e) => e.stopPropagation()} className="btn sm ghost">
            Host page
          </Link>
          <span style={{ display: "inline-flex", alignItems: "center", gap: 5 }}>
            <IconBrandDocker size={14} />
            {h.containers}
          </span>
        </span>
      </span>
      {h.note && <span className="host-note">{h.note}</span>}
    </div>
  );
}

function Containers({
  containers,
  loading,
  error,
  hostNames,
  onOpen,
}: {
  containers: HostContainer[];
  loading: boolean;
  error: unknown;
  hostNames: Map<string, string>;
  onOpen: (id: string) => void;
}) {
  const { t } = useTranslate();
  const { sorted, sort, toggle } = useSort(containers, { key: "cpuPercent", dir: -1 }, (r, k) => (k === "name" ? r.name : k === "host" ? (hostNames.get(r.hostId) ?? r.hostId) : r.cpuPercent));
  const hostCount = new Set(containers.map((c) => c.hostId)).size;
  return (
    <Card title={t("common.containers")} action={<span className="sub">{t("common.containersOn", { count: containers.length, hosts: `${hostCount} ${t(hostCount === 1 ? "common.host" : "common.hosts")}` })}</span>} pad={false}>
      {loading ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>{t("common.loadingContainers")}</p>
      ) : error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {error instanceof Error ? error.message : t("common.containersError")}
        </div>
      ) : containers.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>{t("common.noContainersReported")}</p>
      ) : (
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <SortTh k="name" sort={sort} toggle={toggle} first={1} className="ctr-col">Container</SortTh>
                <SortTh k="host" sort={sort} toggle={toggle} first={1} className="hide-sm">Host</SortTh>
                <th scope="col">Status</th>
                <SortTh k="cpu" sort={sort} toggle={toggle} className="r">CPU now</SortTh>
              </tr>
            </thead>
            <tbody>
              {sorted.map((c) => (
                <tr key={c.id} className="click" onClick={() => onOpen(c.id)}>
                  <th scope="row">
                    <button type="button" className="cell-btn" onClick={(ev) => { ev.stopPropagation(); onOpen(c.id); }}>
                      <b>{c.name}</b>
                      <span className="sub mono">{c.image}</span>
                    </button>
                  </th>
                  <td className="hide-sm">{hostNames.get(c.hostId) ?? c.hostId}</td>
                  <td><StatusPill status={c.state === "running" ? "up" : "down"} /></td>
                  <td className="r" style={{ fontWeight: 550 }}>{pct(c.cpuPercent)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
    </Card>
  );
}

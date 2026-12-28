import { Checkbox } from "@/components/ui/checkbox";
import { IconBrandDocker, IconCopy, IconLayoutGrid, IconLayoutList, IconPencil, IconPlus, IconTable, IconTrash } from "@tabler/icons-react";
import { Link } from "react-router";
import { useMemo, useState, type FormEvent } from "react";
import { useApp } from "@/components/pennant/state";
import { HeatLegend, Heatmap } from "@/components/charts";
import { Card, Meter, Pennant, Seg, StatusPill } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { SortTh, useSort } from "@/components/pennant/sort";
import { QueryState } from "@/components/query-state";
import { Input } from "@/components/ui/input";
import {
  useCheckProxmoxConnection,
  useCreateHost,
  useCreateProxmoxConnection,
  useDeleteProxmoxConnection,
  useHosts,
  useHostsHeatmap,
  useHostContainers,
  useInstallDefaultHostAlerts,
  useProxmoxConnections,
  useProxmoxGuests,
  useUpdateProxmoxConnection,
} from "@/api/hooks";
import type { Host, HostContainer, HostSource, ProxmoxConnection, ProxmoxGuest } from "@/api/hooks";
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
  note?: string;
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

function hostToRow(h: Host): HostRow {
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
    lastSeen: h.lastSeenAt ? new Date(h.lastSeenAt).toLocaleString() : "",
    containers: h.containerCount ?? 0,
    note: status === "down" ? "Agent has not checked in." : h.status === "pending" ? "Waiting for the first heartbeat." : undefined,
  };
}

type Enrolled = { name: string; token: string; installCommand: string };

export function HostsPage() {
  const { inspect, toast } = useApp();
  const [view, setView] = useState<"heat" | "table" | "cards">("heat");
  const [source, setSource] = useState<HostSource | "">("");
  const [metric, setMetric] = useState<Metric>("cpu");
  const [adding, setAdding] = useState(false);
  const [hostName, setHostName] = useState("");
  const [enrolled, setEnrolled] = useState<Enrolled | null>(null);
  const hostsQuery = useHosts(true, source);
  const heatmapQuery = useHostsHeatmap(metric);
  const containersQuery = useHostContainers(undefined);
  const createHost = useCreateHost();
  const installAlerts = useInstallDefaultHostAlerts();
  const hosts = hostsQuery.data ?? [];
  const rows = useMemo(() => hosts.map(hostToRow).sort((a, b) => a.name.localeCompare(b.name)), [hosts]);
  const hostNames = useMemo(() => new Map(hosts.map((h) => [h.id, h.name])), [hosts]);
  const m = metrics[metric]!;

  const heatmap = heatmapQuery.data;
  const heatmapStart = heatmap ? new Date(heatmap.start * 1000) : null;
  const heatmapT0 = heatmapStart ? heatmapStart.getHours() * 60 + heatmapStart.getMinutes() : 0;
  const heatmapStep = heatmap ? Math.max(1, Math.round(heatmap.stepSeconds / 60)) : 5;
  const hostIds = useMemo(() => new Set(hosts.map((h) => h.id)), [hosts]);
  const heatmapRows = useMemo(() => (heatmap?.rows ?? [])
    .filter((r) => !source || hostIds.has(r.id))
    .map((r) => ({
      id: r.id,
      name: r.name,
      sub: r.role,
      status: heatStatus(r.status),
      values: r.values.map((v) => (v == null ? Number.NaN : v)),
      now: pct(r.now ?? Number.NaN),
    })), [heatmap, source, hostIds]);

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

  const attention = hosts.filter((h) => h.status === "down" || h.status === "warn").length;
  const pending = hosts.filter((h) => h.status === "pending").length;
  const sourceName = source === "proxmox" ? "Proxmox guests" : source === "agent" ? "agent hosts" : source === "beszel" ? "Beszel hosts" : "hosts";
  const summary = hosts.length === 0
    ? `No ${source ? sourceName.toLowerCase() : "hosts"} report to this project yet.`
    : `${hosts.length} ${hosts.length === 1 ? source.replace(/^./, (c) => c.toUpperCase()) + " host" : source ? sourceName : "hosts"} report${hosts.length === 1 ? "s" : ""} to this project.` +
      (attention > 0 ? ` ${attention} need attention.` : pending > 0 ? ` ${pending} waiting for the first heartbeat.` : " All are up.");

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
      setEnrolled({ name: result.host.name, token: result.token, installCommand: result.installCommand });
    } catch {
      // The mutation error is rendered inside the dialog.
    }
  };

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Hosts</h1>
          <p>{summary}</p>
        </div>
        <span className="grow" />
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
          onChange={(v) => setSource(v as HostSource | "")}
        />
        <Seg
          label="View"
          items={[
            { value: "heat", label: <><IconLayoutList size={14} />Heatmap</> },
            { value: "table", label: <><IconTable size={14} />Table</> },
            { value: "cards", label: <><IconLayoutGrid size={14} />Cards</> },
          ]}
          value={view}
          onChange={setView}
        />
        <button
          type="button"
          className="btn ghost"
          disabled={installAlerts.isPending}
          onClick={() => installAlerts.mutate(undefined, {
            onSuccess: (data) => toast(`Default alerts ready: ${data.created} created, ${data.existing} existing.`, { tone: "up" }),
            onError: (err) => toast(err instanceof Error ? err.message : "Could not install default host alerts.", { tone: "down" }),
          })}
        >
          {installAlerts.isPending ? "Installing..." : "Default alerts"}
        </button>
        <button type="button" className="btn pri" onClick={openAdd}>
          <IconPlus size={15} />
          Add host
        </button>
      </div>

      {source === "proxmox" && <ProxmoxPanel />}

      {hosts.length === 0 && source !== "proxmox" ? (
        <Card>
          <div className="py-8 text-center">
            <p style={{ margin: 0, color: "var(--text-2)" }}>No hosts yet.</p>
            <p className="sub" style={{ margin: "6px 0 16px" }}>Add a host, run the one-line command on it, and it will appear here when the agent checks in.</p>
            <button type="button" className="btn pri" onClick={openAdd}>
              <IconPlus size={15} />
              Add host
            </button>
          </div>
        </Card>
      ) : null}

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
            <p className="sub" role="status">Loading heatmap...</p>
          ) : heatmapQuery.error ? (
            <div role="alert" className="callout down">
              {heatmapQuery.error instanceof Error ? heatmapQuery.error.message : "Could not load the host heatmap."}
            </div>
          ) : heatmapRows.length === 0 ? (
            <p className="sub">No host points yet.</p>
          ) : (
            <>
              <p className="sub" style={{ margin: "-4px 0 12px" }}>One row per host, one cell per {heatmapStep} minutes. Brighter is busier. Only reported samples are coloured; empty cells have no data. Hover or focus a cell to read it; click a row or press Enter for details.</p>
              <Heatmap
                rows={heatmapRows}
                t0={heatmapT0}
                step={heatmapStep}
                max={m.max}
                unit={pct}
                metric={m.long}
                onRow={inspect}
              />
            </>
          )}
        </Card>
      )}

      {hosts.length > 0 && view === "table" && <HostTable rows={rows} onOpen={inspect} />}

      {hosts.length > 0 && view === "cards" && (
        <div className="host-cards">
          {rows.map((h) => (
            <HostCard key={h.id} h={h} onOpen={() => inspect(h.id)} />
          ))}
        </div>
      )}

      {hosts.length > 0 && (
        <Containers
          containers={containersQuery.data ?? []}
          loading={containersQuery.isPending}
          error={containersQuery.error}
          hostNames={hostNames}
          onOpen={inspect}
        />
      )}

      <Modal open={adding} onClose={() => setAdding(false)} label="Add a host" className="add-host">
        <div style={{ padding: 22 }}>
          {enrolled ? (
            <>
              <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>Host registered</h2>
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
    </div>
  );
}

type ProxmoxAction = "start" | "shutdown" | "reboot";

function ProxmoxPanel() {
  const app = useApp();
  const { toast } = app;
  const connectionsQuery = useProxmoxConnections();
  const guestsQuery = useProxmoxGuests();
  const createConnection = useCreateProxmoxConnection();
  const updateConnection = useUpdateProxmoxConnection();
  const checkConnection = useCheckProxmoxConnection();
  const deleteConnection = useDeleteProxmoxConnection();
  const [adding, setAdding] = useState(false);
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
      toast("Use positive numeric VMIDs separated by commas.", { tone: "down" });
      return;
    }
    const actionVmids = parseVmids(actionGuestVmids);
    if (actionVmids === null) {
      toast("Use positive numeric action guest VMIDs separated by commas.", { tone: "down" });
      return;
    }
    if (actionsEnabled && (!actionTokenEnv.trim() || actionTokenEnv.trim() === monitorTokenEnv.trim())) {
      toast("Set a separate action token env variable when power actions are enabled.", { tone: "down" });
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
        toast("Proxmox connection saved.", { tone: "up" });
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
          ? `Connection ok. Proxmox ${res.version}${res.release ? ` (${res.release})` : ""}.`
          : `Connection check failed: ${res.error ?? "unknown error"}`;
        setCheckResults((prev) => ({ ...prev, [conn.id]: { ok: res.ok, message } }));
        toast(message, { tone: res.ok ? "up" : "down" });
      },
      onError: (err) => {
        const message = err instanceof Error ? err.message : "Could not check the Proxmox connection.";
        setCheckResults((prev) => ({ ...prev, [conn.id]: { ok: false, message } }));
        toast(message, { tone: "down" });
      },
    });
  };
  const onDelete = async (conn: ProxmoxConnection) => {
    if (!(await app.confirm({
      title: `Delete Proxmox connection ${conn.name}?`,
      body: "Its discovered guests and mirrored Hosts rows are removed. The remote Proxmox cluster is not changed.",
      action: "Delete",
      danger: true,
    }))) return;
    deleteConnection.mutate(conn.id, {
      onSuccess: () => toast("Proxmox connection deleted.", { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : "Could not delete the Proxmox connection.", { tone: "down" }),
    });
  };
  const connTone = (c: ProxmoxConnection): "up" | "warn" | "off" => c.lastError ? "warn" : c.lastPollAt ? "up" : "off";

  return (
    <Card
      title="Proxmox VE"
      sub="Read-only LXC discovery and status polls. Token values resolve from server environment variables; only the variable name is stored here."
      action={
        <button type="button" className="btn sm" onClick={() => (adding ? closeForm() : setAdding(true))}>
          <IconPlus size={14} />
          {adding ? "Close" : "Add connection"}
        </button>
      }
    >
      {adding && (
        <form onSubmit={(e) => void onCreate(e)} style={{ display: "grid", gap: 12, marginBottom: 16 }}>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(180px, 1fr))", gap: 12 }}>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Display name
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Home cluster" maxLength={120} required />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              HTTPS origin
              <Input value={origin} onChange={(e) => setOrigin(e.target.value)} placeholder="https://pve.example.test:8006" required />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Monitoring token env
              <Input value={monitorTokenEnv} onChange={(e) => setMonitorTokenEnv(e.target.value)} placeholder="CROWSNEST_PVE_TOKEN" required />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Allowed VMIDs
              <Input value={allowedVmids} onChange={(e) => setAllowedVmids(e.target.value)} placeholder="101, 102" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Allowed pool
              <Input value={allowedPool} onChange={(e) => setAllowedPool(e.target.value)} placeholder="optional" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Action token env (optional)
              <Input value={actionTokenEnv} onChange={(e) => setActionTokenEnv(e.target.value)} placeholder="CROWSNEST_PVE_ACTION_TOKEN" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Action guest VMIDs
              <Input value={actionGuestVmids} onChange={(e) => setActionGuestVmids(e.target.value)} placeholder="101" />
            </label>
          </div>
          <div style={{ display: "flex", gap: 14, alignItems: "center", flexWrap: "wrap" }}>
            <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
              <Checkbox checked={actionsEnabled} onCheckedChange={(checked) => setActionsEnabled(checked === true)} />
              Enable opt-in power actions
            </label>
            {actionsEnabled && (
              <fieldset style={{ display: "flex", gap: 12, alignItems: "center", border: 0, padding: 0, margin: 0, flexWrap: "wrap" }}>
                <legend className="sub" style={{ padding: 0 }}>Allowed actions</legend>
                {(["start", "shutdown", "reboot"] as const).map((action) => (
                  <label key={action} style={{ display: "flex", gap: 6, alignItems: "center", fontSize: 13 }}>
                    <Checkbox checked={allowedActions.includes(action)} onCheckedChange={() => toggleAction(action)} />
                    {action === "shutdown" ? "Shutdown" : action === "reboot" ? "Reboot" : "Start"}
                  </label>
                ))}
              </fieldset>
            )}
          </div>
          <p className="sub" style={{ margin: 0 }}>Set the monitoring token env variable on the server to tokenid=secret (for example monitor@pam!crowsnest=...). The value never goes to the browser or database. Power actions use a separate action token env (VM.PowerMgmt) and only apply to the action guest allowlist.</p>
          {saveError && (
            <p role="alert" className="callout down" style={{ margin: 0 }}>
              {saveError instanceof Error ? saveError.message : "Could not save the Proxmox connection."}
            </p>
          )}
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
            <button type="button" className="btn ghost" onClick={closeForm}>Cancel</button>
            <button type="submit" className="btn pri" disabled={saving || !name.trim() || !origin.trim() || !monitorTokenEnv.trim()}>
              {saving ? "Saving..." : editingId ? "Save changes" : "Save connection"}
            </button>
          </div>
        </form>
      )}

      {connectionsQuery.isPending ? (
        <p className="sub" role="status">Loading connections...</p>
      ) : connectionsQuery.error ? (
        <div role="alert" className="callout down">
          {connectionsQuery.error instanceof Error ? connectionsQuery.error.message : "Could not load Proxmox connections."}
        </div>
      ) : connections.length === 0 ? (
        <p className="sub" style={{ margin: 0 }}>
          No Proxmox connections yet. Add a connection to discover LXC guests and start polling their status.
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
                <span className="tag">{conn.pollIntervalSeconds}s poll</span>
                {conn.allowedPool && <span className="tag">pool {sanitizeText(conn.allowedPool, 80)}</span>}
                {conn.allowedVmids.length > 0 && <span className="tag">VMIDs {conn.allowedVmids.join(", ")}</span>}
                <span className="tag">{conn.actionsEnabled ? "actions on" : "actions off"}</span>
                <span className="sub" style={{ marginLeft: "auto" }}>
                  {conn.lastPollAt ? `Last poll ${new Date(conn.lastPollAt).toLocaleString()}` : "Not polled yet"}
                </span>
                <button
                  type="button"
                  className="btn sm ghost"
                  disabled={checkConnection.isPending}
                  aria-label={`Check Proxmox connection ${conn.name}`}
                  onClick={() => onCheck(conn)}
                >
                  Check
                </button>
                <button
                  type="button"
                  className="btn sm ghost"
                  aria-label={`Edit Proxmox connection ${conn.name}`}
                  onClick={() => openEdit(conn)}
                >
                  <IconPencil size={13} />
                  Edit
                </button>
                <button
                  type="button"
                  className="btn sm ghost"
                  style={{ color: "var(--red)" }}
                  disabled={deleteConnection.isPending}
                  aria-label={`Delete Proxmox connection ${conn.name}`}
                  onClick={() => void onDelete(conn)}
                >
                  <IconTrash size={13} />
                  Delete
                </button>
              </div>
              <div className="sub" style={{ display: "flex", gap: 10, flexWrap: "wrap" }}>
                <span>token env <span className="mono">{sanitizeText(conn.monitorTokenEnv, 80)}</span></span>
                {conn.actionTokenEnv && <span>action env <span className="mono">{sanitizeText(conn.actionTokenEnv, 80)}</span></span>}
                {conn.actionsEnabled && <span>action allowlist {conn.actionGuestVmids?.length ? conn.actionGuestVmids.join(", ") : "empty"}</span>}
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
          <h3 style={{ margin: 0, fontSize: 14, fontWeight: 600 }}>LXC guests</h3>
          <span className="sub">{guests.length} discovered</span>
        </div>
        {guestsQuery.isPending ? (
          <p className="sub" role="status">Loading guests...</p>
        ) : guestsQuery.error ? (
          <div role="alert" className="callout down">
            {guestsQuery.error instanceof Error ? guestsQuery.error.message : "Could not load Proxmox guests."}
          </div>
        ) : guests.length === 0 ? (
          <p className="sub" style={{ margin: 0 }}>No LXC guests discovered yet. The worker polls on save and every interval.</p>
        ) : (
          <GuestTable guests={guests} connectionNames={connectionNames} now={now} />
        )}
      </div>
    </Card>
  );
}

function GuestTable({ guests, connectionNames, now }: { guests: ProxmoxGuest[]; connectionNames: Map<string, string>; now: number }) {
  return (
    <div className="tw">
      <table className="t">
        <thead>
          <tr>
            <th scope="col">Guest</th>
            <th scope="col" className="hide-sm">Connection</th>
            <th scope="col">Node</th>
            <th scope="col">Status</th>
            <th scope="col" className="r">CPU</th>
            <th scope="col" className="r hide-sm">Memory</th>
            <th scope="col" className="r hide-sm">Disk</th>
            <th scope="col" className="hide-sm">Network</th>
            <th scope="col" className="hide-sm">Freshness</th>
          </tr>
        </thead>
        <tbody>
          {guests.map((g) => (
            <tr key={g.id}>
              <th scope="row">
                <b>{sanitizeText(g.name, 120)}</b>
                <span className="sub mono">CT {g.vmid} · {g.cpus} cores</span>
              </th>
              <td className="hide-sm">{connectionNames.get(g.connectionId) ?? g.connectionId}</td>
              <td className="mono">{sanitizeText(g.node, 80)}</td>
              <td>
                <span className="inline-flex items-center gap-1.5">
                  <Pennant status={proxmoxGuestTone(g.status)} size={12} />
                  {proxmoxGuestLabel(g.status)}
                </span>
              </td>
              <td className="r tabular-nums">{cpuPercent(g)}</td>
              <td className="r tabular-nums hide-sm">{formatBytes(g.memoryBytes)} / {formatBytes(g.maxMemoryBytes)} ({ratioPercent(g.memoryBytes, g.maxMemoryBytes)})</td>
              <td className="r tabular-nums hide-sm">{formatBytes(g.diskBytes)} / {formatBytes(g.maxDiskBytes)} ({ratioPercent(g.diskBytes, g.maxDiskBytes)})</td>
              <td className="hide-sm mono" style={{ whiteSpace: "nowrap" }}>in {formatRate(g.netInRate)} · out {formatRate(g.netOutRate)}</td>
              <td className="hide-sm">
                <span className="sub">{freshnessLabel(g.lastSampleAt, now)}</span>
                {g.hostId && (
                  <>
                    {" "}
                    <Link to={`/hosts/${encodeURIComponent(g.hostId)}`} className="sub" style={{ textDecoration: "underline" }}>Host page</Link>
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

function HostTable({ rows, onOpen }: { rows: HostRow[]; onOpen: (id: string) => void }) {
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
                    Host page
                  </Link>
                </th>
                <td><StatusPill status={h.status} /></td>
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

function HostCard({ h, onOpen }: { h: HostRow; onOpen: () => void }) {
  return (
    <div className="card host-card" data-status={h.status} role="button" tabIndex={0} onClick={onOpen} onKeyDown={(e) => { if (e.key === "Enter" || e.key === " ") { e.preventDefault(); onOpen(); } }}>
      <span className="host-card-h">
        <Pennant status={h.status} size={16} />
        <b>{h.name}</b>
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
  const { sorted, sort, toggle } = useSort(containers, { key: "cpuPercent", dir: -1 }, (r, k) => (k === "name" ? r.name : k === "host" ? (hostNames.get(r.hostId) ?? r.hostId) : r.cpuPercent));
  const hostCount = new Set(containers.map((c) => c.hostId)).size;
  return (
    <Card title="Containers" action={<span className="sub">{containers.length} on {hostCount} {hostCount === 1 ? "host" : "hosts"}</span>} pad={false}>
      {loading ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>Loading containers...</p>
      ) : error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {error instanceof Error ? error.message : "Could not load containers."}
        </div>
      ) : containers.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>No containers reported yet. Containers appear after the agent reports its first container sample.</p>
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

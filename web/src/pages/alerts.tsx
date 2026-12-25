import { IconArrowRight, IconBell, IconCalendar, IconCheck, IconCopy, IconPhoneCall, IconPlus, IconShieldOff, IconTrash, IconUpload, IconX } from "@tabler/icons-react";
import { useState } from "react";

import {
  useChannels,
  useCreateEscalationPolicy,
  useCreateOnCallOverride,
  useCreateOnCallSchedule,
  useCreateSilence,
  useDeleteEscalationPolicy,
  useDeleteOnCallOverride,
  useDeleteOnCallSchedule,
  useEscalationPolicies,
  useExpireSilence,
  useImportOnCallSchedule,
  useNotificationRules,
  useOnCallCurrent,
  useOnCallSchedules,
  useSilences,
  type AlertSilence,
  type EscalationPolicy,
  type NotificationChannel,
  type NotificationRule,
  type OnCallCurrentSchedule,
} from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Av, Card, EmptyState, Pennant } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { QueryRulesSection } from "@/components/pennant/QueryRulesSection";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { ChannelsSettings, RoutingRulesSettings } from "@/pages/settings";

const EVENTS: { id: NotificationRule["event"]; label: string; sub: string }[] = [
  { id: "down", label: "Something goes down", sub: "Checks and incidents" },
  { id: "expiry", label: "Something expires", sub: "Domains and certificates" },
  { id: "change", label: "Something changes", sub: "DNS, registrar, certificate" },
];

const ROW = 52;
const NODE = 44;
const TINTS = ["var(--d1)", "var(--d3)", "var(--d4)", "var(--d2)"];
const SELECT_CLS = "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

type Lit = { kind: "event" | "rule" | "channel"; id: string } | null;

/** Events on the left, rules in the middle, channels on the right. Real data: every edge is a rule you can edit below. */
function RoutingMap({ rules, channels }: { rules: NotificationRule[]; channels: NotificationChannel[] }) {
  const [lit, setLit] = useState<Lit>(null);
  const rows = Math.max(EVENTS.length, rules.length, channels.length, 1);
  const h = rows * ROW - (ROW - NODE);
  const top = (n: number, i: number) => ((rows - n) * ROW) / 2 + i * ROW + NODE / 2;

  const litRules = new Set(
    rules
      .filter((r) => !lit || (lit.kind === "rule" && r.id === lit.id) || (lit.kind === "event" && r.event === lit.id) || (lit.kind === "channel" && r.channelId === lit.id))
      .map((r) => r.id),
  );
  const on = (kind: "event" | "channel", id: string) => !lit || rules.some((r) => litRules.has(r.id) && (kind === "event" ? r.event === id : r.channelId === id)) || (lit.kind === kind && lit.id === id);

  const curve = (y1: number, y2: number) => `M0 ${y1} C50 ${y1} 50 ${y2} 100 ${y2}`;
  const hover = (next: Lit) => ({ onMouseEnter: () => setLit(next), onMouseLeave: () => setLit(null), onFocus: () => setLit(next), onBlur: () => setLit(null) });

  return (
    <>
      <div className="rmap" style={{ height: h }}>
        <div className="rmap-col">
          {EVENTS.map((e, i) => (
            <button key={e.id} type="button" className="rmap-node" data-dim={!on("event", e.id) || undefined} style={{ top: top(EVENTS.length, i) - NODE / 2 }} {...hover({ kind: "event", id: e.id })}>
              <b>{e.label}</b>
              <span>{e.sub}</span>
            </button>
          ))}
        </div>
        <svg className="rmap-edges" viewBox={`0 0 100 ${h}`} preserveAspectRatio="none" aria-hidden>
          {rules.map((r, j) => {
            const i = EVENTS.findIndex((e) => e.id === r.event);
            return <path key={r.id} d={curve(top(EVENTS.length, i), top(rules.length, j))} data-lit={lit && litRules.has(r.id) ? "" : undefined} data-dim={(lit && !litRules.has(r.id)) || undefined} data-off={!r.enabled || undefined} />;
          })}
        </svg>
        <div className="rmap-col">
          {rules.map((r, j) => (
            <button key={r.id} type="button" className="rmap-node rule" data-off={!r.enabled || undefined} data-dim={(lit && !litRules.has(r.id)) || undefined} style={{ top: top(rules.length, j) - NODE / 2 }} {...hover({ kind: "rule", id: r.id })}>
              <b>{r.name}</b>
              <span>
                {r.matchType === "all" ? "Everything" : `${r.matchType} ${r.matchValue}`}
                {r.escalationMinutes > 0 ? `, again after ${r.escalationMinutes} min` : ""}
                {!r.enabled ? ", paused" : ""}
              </span>
            </button>
          ))}
          {rules.length === 0 && (
            <p className="rmap-empty" style={{ top: h / 2 - 20 }}>
              No rules yet. Nobody is told about anything.
            </p>
          )}
        </div>
        <svg className="rmap-edges" viewBox={`0 0 100 ${h}`} preserveAspectRatio="none" aria-hidden>
          {rules.map((r, j) => {
            const k = channels.findIndex((c) => c.id === r.channelId);
            if (k < 0) return null;
            return <path key={r.id} d={curve(top(rules.length, j), top(channels.length, k))} data-lit={lit && litRules.has(r.id) ? "" : undefined} data-dim={(lit && !litRules.has(r.id)) || undefined} data-off={!r.enabled || undefined} />;
          })}
        </svg>
        <div className="rmap-col">
          {channels.map((c, k) => (
            <button key={c.id} type="button" className="rmap-node" data-off={!c.enabled || undefined} data-dim={!on("channel", c.id) || undefined} style={{ top: top(channels.length, k) - NODE / 2 }} {...hover({ kind: "channel", id: c.id })}>
              <b>{c.name}</b>
              <span className="mono">{c.kind}</span>
            </button>
          ))}
          {channels.length === 0 && (
            <p className="rmap-empty" style={{ top: h / 2 - 20 }}>
              No channels yet. Add one below.
            </p>
          )}
        </div>
      </div>
      <ul className="rmap-list">
        {rules.map((r) => (
          <li key={r.id} data-off={!r.enabled || undefined}>
            <span>{EVENTS.find((e) => e.id === r.event)?.label}</span>
            <IconArrowRight size={13} />
            <b>{r.name}</b>
            <IconArrowRight size={13} />
            <span>{channels.find((c) => c.id === r.channelId)?.name ?? "Deleted channel"}</span>
          </li>
        ))}
        {rules.length === 0 && <li>No rules yet. Nobody is told about anything.</li>}
      </ul>
    </>
  );
}

function fmtShort(iso: string) {
  return new Date(iso).toLocaleString("en", { weekday: "short", hour: "2-digit", minute: "2-digit", hour12: false });
}

function parseMembers(raw: string) {
  return raw
    .split("\n")
    .map((line) => line.trim())
    .filter(Boolean)
    .map((line) => {
      const [namePart, emailPart] = line.split(",").map((s) => s.trim());
      return { name: namePart || emailPart || "Responder", email: emailPart || "" };
    });
}

function remainingLabel(endsAt: string, expiredAt?: string) {
  if (expiredAt) return "Expired";
  const diff = Date.parse(endsAt) - Date.now();
  if (diff <= 0) return "Expired";
  const mins = Math.ceil(diff / 60_000);
  if (mins < 60) return `${mins}m left`;
  const hrs = Math.floor(mins / 60);
  if (hrs < 48) return `${hrs}h ${mins % 60}m left`;
  return `${Math.ceil(hrs / 24)}d left`;
}

function OnCallSection() {
  const { toast, confirm } = useApp();
  const currentQ = useOnCallCurrent();
  const schedulesQ = useOnCallSchedules();
  const createSched = useCreateOnCallSchedule();
  const importSched = useImportOnCallSchedule();
  const deleteSched = useDeleteOnCallSchedule();
  const createOv = useCreateOnCallOverride();
  const deleteOv = useDeleteOnCallOverride();

  const [selectedId, setSelectedId] = useState<string>("");
  const [newOpen, setNewOpen] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [ovOpen, setOvOpen] = useState(false);
  const [importProvider, setImportProvider] = useState<"auto" | "pagerduty" | "opsgenie">("auto");
  const [importJSON, setImportJSON] = useState("");

  const [schedName, setSchedName] = useState("");
  const [schedTZ, setSchedTZ] = useState("UTC");
  const [rotationType, setRotationType] = useState<"daily" | "weekly">("weekly");
  const [primaryMembers, setPrimaryMembers] = useState("Tomas Novak, tomas@example.com\nEva Kral, eva@example.com");
  const [secondaryMembers, setSecondaryMembers] = useState("Marek Svoboda, marek@example.com");

  const [ovUser, setOvUser] = useState("");
  const [ovEmail, setOvEmail] = useState("");
  const [ovHours, setOvHours] = useState("4");
  const [ovReason, setOvReason] = useState("");

  const schedules = currentQ.data?.schedules ?? [];
  const rawSchedules = schedulesQ.data ?? [];
  const active: OnCallCurrentSchedule | undefined = schedules.find((s) => s.scheduleId === selectedId) ?? schedules[0];
  const activeRecord = rawSchedules.find((s) => s.id === active?.scheduleId);

  const fromMs = currentQ.data ? Date.parse(currentQ.data.from) : Date.now() - 86_400_000;
  const toMs = currentQ.data ? Date.parse(currentQ.data.to) : Date.now() + 6 * 86_400_000;
  const nowMs = currentQ.data ? Date.parse(currentQ.data.now) : Date.now();
  const spanMs = Math.max(1, toMs - fromMs);
  const pct = (ms: number) => Math.max(0, Math.min(100, ((ms - fromMs) / spanMs) * 100));
  const days = Array.from({ length: 7 }, (_, i) => fromMs + i * 86_400_000);

  const layerNames = active ? Array.from(new Set(active.timeline.map((s) => s.layerName))) : [];
  const memberTint = new Map<string, string>();
  if (active) {
    for (const sh of active.timeline) {
      if (!memberTint.has(sh.userName)) {
        memberTint.set(sh.userName, TINTS[memberTint.size % TINTS.length]!);
      }
    }
  }

  const copyICal = () => {
    if (!active) return;
    const url = `${window.location.origin}/api/v1/oncall/ical?scheduleId=${encodeURIComponent(active.scheduleId)}`;
    void navigator.clipboard.writeText(url).then(
      () => toast("Copied iCal feed URL", { tone: "up" }),
      () => toast("Could not copy URL", { tone: "warn" }),
    );
  };

  const submitSchedule = async (ev: React.FormEvent) => {
    ev.preventDefault();
    const pMembers = parseMembers(primaryMembers);
    const sMembers = parseMembers(secondaryMembers);
    if (!schedName.trim() || pMembers.length === 0) return;
    const layers = [
      { name: "Primary", position: 0, rotationType, members: pMembers },
      ...(sMembers.length > 0 ? [{ name: "Secondary", position: 1, rotationType, members: sMembers }] : []),
    ];
    try {
      const created = await createSched.mutateAsync({
        name: schedName.trim(),
        timezone: schedTZ.trim() || "UTC",
        description: "",
        layers,
      });
      setSelectedId(created.id);
      setSchedName("");
      setNewOpen(false);
      toast("On-call schedule created", { tone: "up" });
    } catch (e) {
      toast((e as Error).message, { tone: "down" });
    }
  };

  const submitOverride = async (ev: React.FormEvent) => {
    ev.preventDefault();
    if (!active || !ovUser.trim()) return;
    const start = new Date();
    const hrs = Math.max(1, Math.min(168, Number(ovHours) || 4));
    const end = new Date(start.getTime() + hrs * 3_600_000);
    try {
      await createOv.mutateAsync({
        scheduleId: active.scheduleId,
        body: {
          userName: ovUser.trim(),
          userEmail: ovEmail.trim(),
          startsAt: start.toISOString(),
          endsAt: end.toISOString(),
          reason: ovReason.trim() || undefined,
        },
      });
      setOvUser("");
      setOvEmail("");
      setOvReason("");
      setOvOpen(false);
      toast("Override active", { tone: "up" });
    } catch (e) {
      toast((e as Error).message, { tone: "down" });
    }
  };

  const submitImport = async (ev: React.FormEvent) => {
    ev.preventDefault();
    let parsed: Record<string, unknown>;
    try {
      const value: unknown = JSON.parse(importJSON);
      if (!value || typeof value !== "object" || Array.isArray(value)) {
        toast("Paste a JSON object from PagerDuty or Opsgenie.", { tone: "warn" });
        return;
      }
      parsed = value as Record<string, unknown>;
    } catch {
      toast("Invalid JSON payload.", { tone: "down" });
      return;
    }
    try {
      const created = await importSched.mutateAsync({ provider: importProvider, payload: parsed });
      setSelectedId(created.id);
      setImportJSON("");
      setImportOpen(false);
      toast(`Imported ${created.name}`, { tone: "up" });
    } catch (e) {
      toast((e as Error).message, { tone: "down" });
    }
  };

  return (
    <>
      <Card
        title={
          <span className="inline-flex flex-wrap items-center gap-2">
            <IconCalendar size={15} /> On call
            {active && schedules.length === 1 && <span className="pill off">{active.scheduleName}</span>}
          </span>
        }
        action={
          <div className="flex flex-wrap items-center gap-2">
            {schedules.length > 1 && (
              <select
                className="h-8 rounded-md border border-input bg-transparent px-2 text-xs"
                value={active?.scheduleId ?? ""}
                onChange={(e) => setSelectedId(e.target.value)}
                aria-label="Select schedule"
              >
                {schedules.map((s) => (
                  <option key={s.scheduleId} value={s.scheduleId}>{s.scheduleName}</option>
                ))}
              </select>
            )}
            {active && (
              <Button size="sm" variant="outline" onClick={copyICal}>
                <IconCopy size={13} /> Copy iCal
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={() => setImportOpen(true)}>
              <IconUpload size={13} /> Import
            </Button>
            <Button size="sm" variant="outline" onClick={() => setNewOpen(true)}>
              <IconPlus size={14} /> New schedule
            </Button>
          </div>
        }
      >
        {currentQ.isPending || currentQ.error ? (
          <QueryState loading={currentQ.isPending} error={currentQ.error}>{null}</QueryState>
        ) : !active ? (
          <EmptyState
            icon={IconCalendar}
            title="No on-call schedules yet"
            action={
              <Button size="sm" onClick={() => setNewOpen(true)}>
                <IconPlus size={14} /> Create schedule
              </Button>
            }
          >
            Add a daily or weekly rotation with DST-aware handoffs, overrides, and a subscribable iCal feed.
          </EmptyState>
        ) : (
          <>
            <div className="oc-now">
              <Av n={active.primary?.userName ?? "?"} lg tint={memberTint.get(active.primary?.userName ?? "") ?? "var(--d1)"} />
              <div>
                <b>
                  {active.primary?.userName ?? "Unassigned"}
                  {active.primary?.isOverride && <span className="pill warn" style={{ marginLeft: 8 }}>Override</span>}
                </b>
                <span>
                  {active.primary
                    ? `${active.primary.layerName} until ${fmtShort(active.primary.endsAt)} (${active.timezone})`
                    : `${active.scheduleName} (${active.timezone})`}
                  {active.secondary ? ` - Secondary: ${active.secondary.userName}` : ""}
                </span>
              </div>
              <span className="grow" />
              <div className="oc-now-actions">
                <Button size="sm" variant="outline" className="whitespace-nowrap" onClick={() => setOvOpen(true)}>
                  <IconPhoneCall size={14} /> Take over
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Delete ${active.scheduleName}`}
                  onClick={async () => {
                    const ok = await confirm({ title: `Delete ${active.scheduleName}?`, body: "This removes all layers and overrides in this schedule.", action: "Delete", danger: true }); // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
                    if (!ok) return;
                    deleteSched.mutate(active.scheduleId, { onSuccess: () => toast("Schedule deleted"), onError: (e) => toast(e.message, { tone: "down" }) });
                  }}
                >
                  <IconTrash size={14} />
                </Button>
              </div>
            </div>

            <div className="oc-rota" role="img" aria-label={`On-call rota for ${active.scheduleName}`}>
              <div className="oc-days">
                {days.map((d) => (
                  <span key={d} style={{ left: `${pct(d)}%` }}>
                    {new Date(d).toLocaleDateString("en", { weekday: "short" })}
                  </span>
                ))}
              </div>
              {layerNames.map((layer) => (
                <div key={layer} className="oc-layer">
                  <span className="oc-l">{layer}</span>
                  <div className="oc-track">
                    {active.timeline
                      .filter((sh) => sh.layerName === layer)
                      .map((sh) => {
                        const left = pct(Date.parse(sh.startsAt));
                        const right = pct(Date.parse(sh.endsAt));
                        const width = Math.max(0.5, right - left);
                        const dotOnly = width < 9;
                        const tint = memberTint.get(sh.userName) ?? "var(--d1)";
                        const shiftLabel = `${sh.userName}${sh.isOverride ? " (override)" : ""}, ${fmtShort(sh.startsAt)} - ${fmtShort(sh.endsAt)}`;
                        return (
                          <span
                            key={`${sh.layerId}-${sh.startsAt}-${sh.userName}`}
                            className={dotOnly ? "oc-shift dot-only" : "oc-shift"}
                            style={{
                              left: `${left}%`,
                              width: `calc(${width}% - 2px)`,
                              background: `color-mix(in oklab, ${tint} 22%, var(--raise-2))`,
                              color: "var(--text)",
                            }}
                            title={shiftLabel}
                            aria-label={shiftLabel}
                          >
                            <i style={{ background: tint }} />
                            {!dotOnly && sh.userName}
                          </span>
                        );
                      })}
                  </div>
                </div>
              ))}
              <span className="oc-mast" style={{ left: `calc(84px + (100% - 84px) * ${pct(nowMs) / 100})` }} />
            </div>

            {activeRecord && activeRecord.overrides.length > 0 && (
              <div className="oc-overrides">
                <span className="sub">Active and upcoming overrides:</span>
                {activeRecord.overrides.map((ov) => (
                  <span key={ov.id} className="pill off inline-flex items-center gap-1.5">
                    <span>{ov.userName} ({fmtShort(ov.startsAt)} - {fmtShort(ov.endsAt)})</span>
                    <button
                      type="button"
                      className="ov-x"
                      aria-label={`Remove override for ${ov.userName}`}
                      onClick={() => deleteOv.mutate({ scheduleId: active.scheduleId, overrideId: ov.id }, { onSuccess: () => toast("Override removed") })}
                    >
                      <IconX size={11} />
                    </button>
                  </span>
                ))}
              </div>
            )}
          </>
        )}
      </Card>

      <Modal open={newOpen} onClose={() => setNewOpen(false)} label="New on-call schedule">
        <form className="modal-form" onSubmit={submitSchedule}>
          <h2>New on-call schedule</h2>
          <label className="fld">
            <span>Schedule name</span>
            <Input value={schedName} onChange={(e) => setSchedName(e.target.value)} placeholder="Platform Primary" required maxLength={120} />
          </label>
          <div className="fld-row">
            <label className="fld">
              <span>Timezone (IANA)</span>
              <Input value={schedTZ} onChange={(e) => setSchedTZ(e.target.value)} placeholder="Europe/Prague" required />
            </label>
            <label className="fld">
              <span>Rotation</span>
              <select className={SELECT_CLS} value={rotationType} onChange={(e) => setRotationType(e.target.value as "daily" | "weekly")}>
                <option value="weekly">Weekly</option>
                <option value="daily">Daily</option>
              </select>
            </label>
          </div>
          <label className="fld">
            <span>Primary responders (one per line: Name, email)</span>
            <textarea className="sql-editor mono" rows={3} value={primaryMembers} onChange={(e) => setPrimaryMembers(e.target.value)} required />
          </label>
          <label className="fld">
            <span>Secondary responders (optional)</span>
            <textarea className="sql-editor mono" rows={2} value={secondaryMembers} onChange={(e) => setSecondaryMembers(e.target.value)} />
          </label>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setNewOpen(false)}>Cancel</Button>
            <Button type="submit" disabled={createSched.isPending || !schedName.trim()}>
              {createSched.isPending ? "Creating..." : "Create schedule"}
            </Button>
          </div>
        </form>
      </Modal>

      <Modal open={importOpen} onClose={() => setImportOpen(false)} label="Import on-call schedule">
        <form className="modal-form" onSubmit={submitImport}>
          <h2>Import on-call schedule</h2>
          <p className="sub" style={{ margin: 0 }}>Paste a PagerDuty or Opsgenie schedule JSON export to create layers and rotations.</p>
          <label className="fld">
            <span>Provider</span>
            <select className={SELECT_CLS} value={importProvider} onChange={(e) => setImportProvider(e.target.value as "auto" | "pagerduty" | "opsgenie")}>
              <option value="auto">Auto-detect</option>
              <option value="pagerduty">PagerDuty</option>
              <option value="opsgenie">Opsgenie</option>
            </select>
          </label>
          <label className="fld">
            <span>Schedule JSON</span>
            <textarea
              className="sql-editor mono"
              rows={8}
              value={importJSON}
              onChange={(e) => setImportJSON(e.target.value)}
              placeholder='{"schedule": {"name": "Platform", "time_zone": "UTC", "schedule_layers": [...]}}'
              required
            />
          </label>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setImportOpen(false)}>Cancel</Button>
            <Button type="submit" disabled={importSched.isPending || !importJSON.trim()}>
              {importSched.isPending ? "Importing..." : "Import schedule"}
            </Button>
          </div>
        </form>
      </Modal>

      <Modal open={ovOpen} onClose={() => setOvOpen(false)} label="Take over on-call shift">
        <form className="modal-form" onSubmit={submitOverride}>
          <h2>Take over {active?.scheduleName}</h2>
          <p className="sub" style={{ margin: 0 }}>Adds an immediate override shift that takes precedence over the scheduled rotation.</p>
          <div className="fld-row">
            <label className="fld">
              <span>Responder name</span>
              <Input value={ovUser} onChange={(e) => setOvUser(e.target.value)} placeholder="Your name" required />
            </label>
            <label className="fld">
              <span>Email (optional)</span>
              <Input value={ovEmail} onChange={(e) => setOvEmail(e.target.value)} placeholder="you@example.com" type="email" />
            </label>
          </div>
          <div className="fld-row">
            <label className="fld">
              <span>Duration (hours)</span>
              <Input value={ovHours} onChange={(e) => setOvHours(e.target.value)} type="number" min={1} max={168} required />
            </label>
            <label className="fld">
              <span>Reason (optional)</span>
              <Input value={ovReason} onChange={(e) => setOvReason(e.target.value)} placeholder="Shift swap" />
            </label>
          </div>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setOvOpen(false)}>Cancel</Button>
            <Button type="submit" disabled={createOv.isPending || !ovUser.trim()}>
              {createOv.isPending ? "Saving..." : "Start override"}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

function EscalationPoliciesSection() {
  const { toast, confirm } = useApp();
  const policiesQ = useEscalationPolicies();
  const schedulesQ = useOnCallSchedules();
  const channelsQ = useChannels();
  const create = useCreateEscalationPolicy();
  const del = useDeleteEscalationPolicy();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [repeatCount, setRepeatCount] = useState("1");
  const [steps, setSteps] = useState([{ delayMinutes: "0", targetType: "schedule" as "schedule" | "channel" | "email", targetId: "" }]);

  const policies: EscalationPolicy[] = policiesQ.data ?? [];
  const schedules = schedulesQ.data ?? [];
  const channels = channelsQ.data ?? [];

  const targetLabel = (type: string, targetId: string) => {
    if (type === "schedule") {
      const match = schedules.find((s) => s.id === targetId);
      return `Schedule: ${match ? match.name : targetId}`;
    }
    if (type === "channel") {
      const match = channels.find((c) => c.id === targetId);
      return `Channel: ${match ? match.name : targetId}`;
    }
    return `Email: ${targetId}`;
  };

  const submit = async (ev: React.FormEvent) => {
    ev.preventDefault();
    if (!name.trim() || steps.length === 0) return;
    try {
      await create.mutateAsync({
        name: name.trim(),
        repeatCount: Math.max(0, Math.min(20, Number(repeatCount) || 0)),
        steps: steps.map((st, idx) => ({
          stepOrder: idx + 1,
          delayMinutes: Math.max(0, Math.min(1440, Number(st.delayMinutes) || 0)),
          targetType: st.targetType,
          targetId: st.targetId.trim() || (st.targetType === "schedule" ? schedules[0]?.id ?? "primary" : st.targetType === "channel" ? channels[0]?.id ?? "default" : "oncall"),
        })),
      });
      setName("");
      setOpen(false);
      toast("Escalation policy created", { tone: "up" });
    } catch (e) {
      toast((e as Error).message, { tone: "down" });
    }
  };

  return (
    <>
      <Card
        title="Escalation policies"
        sub="Ordered notification steps when an incident remains unacknowledged."
        action={
          <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
            <IconPlus size={14} /> New policy
          </Button>
        }
      >
        {policiesQ.isPending || policiesQ.error ? (
          <QueryState loading={policiesQ.isPending} error={policiesQ.error}>{null}</QueryState>
        ) : policies.length === 0 ? (
          <p className="sub" style={{ margin: 0 }}>No escalation policies configured yet.</p>
        ) : (
          <div className="stack" style={{ gap: 16 }}>
            {policies.map((pol) => (
              <div key={pol.id} className="esc-policy">
                <div className="flex items-center gap-2">
                  <b>{pol.name}</b>
                  <span className="pill off">Repeats {pol.repeatCount}x</span>
                  <span className="grow" />
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={`Delete ${pol.name}`}
                    onClick={async () => {
                      const ok = await confirm({ title: `Delete ${pol.name}?`, body: "This removes all escalation steps for this policy.", action: "Delete", danger: true }); // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
                      if (!ok) return;
                      del.mutate(pol.id, { onSuccess: () => toast("Policy deleted") });
                    }}
                  >
                    <IconTrash size={14} />
                  </Button>
                </div>
                <ol className="oc-steps">
                  {pol.steps.map((st) => (
                    <li key={st.id ?? st.stepOrder}>
                      <span>{st.delayMinutes === 0 ? "Immediately" : `After ${st.delayMinutes} min`}</span>
                      <b>{targetLabel(st.targetType, st.targetId)}</b>
                    </li>
                  ))}
                </ol>
              </div>
            ))}
          </div>
        )}
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} label="New escalation policy">
        <form className="modal-form" onSubmit={submit}>
          <h2>New escalation policy</h2>
          <div className="fld-row">
            <label className="fld">
              <span>Policy name</span>
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Production paging" required maxLength={120} />
            </label>
            <label className="fld">
              <span>Repeat count (0-20)</span>
              <Input value={repeatCount} onChange={(e) => setRepeatCount(e.target.value)} type="number" min={0} max={20} />
            </label>
          </div>
          <div className="stack" style={{ gap: 8 }}>
            <span className="sub">Steps</span>
            {steps.map((st, idx) => (
              <div key={idx} className="esc-step-row">
                <Input
                  value={st.delayMinutes}
                  onChange={(e) => setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, delayMinutes: e.target.value } : x)))}
                  type="number"
                  min={0}
                  max={1440}
                  aria-label={`Step ${idx + 1} delay minutes`}
                  placeholder="Delay (m)"
                />
                <select
                  className={SELECT_CLS}
                  value={st.targetType}
                  onChange={(e) => {
                    const nextType = e.target.value as "schedule" | "channel" | "email";
                    const defaultTarget = nextType === "schedule" ? schedules[0]?.id ?? "" : nextType === "channel" ? channels[0]?.id ?? "" : "";
                    setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, targetType: nextType, targetId: defaultTarget } : x)));
                  }}
                  aria-label={`Step ${idx + 1} target type`}
                >
                  <option value="schedule">schedule</option>
                  <option value="channel">channel</option>
                  <option value="email">email</option>
                </select>
                {st.targetType === "schedule" && schedules.length > 0 ? (
                  <select
                    className={SELECT_CLS}
                    value={st.targetId || schedules[0]!.id}
                    onChange={(e) => setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, targetId: e.target.value } : x)))}
                    aria-label={`Step ${idx + 1} schedule`}
                  >
                    {schedules.map((s) => (
                      <option key={s.id} value={s.id}>{s.name}</option>
                    ))}
                  </select>
                ) : st.targetType === "channel" && channels.length > 0 ? (
                  <select
                    className={SELECT_CLS}
                    value={st.targetId || channels[0]!.id}
                    onChange={(e) => setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, targetId: e.target.value } : x)))}
                    aria-label={`Step ${idx + 1} channel`}
                  >
                    {channels.map((c) => (
                      <option key={c.id} value={c.id}>{c.name}</option>
                    ))}
                  </select>
                ) : (
                  <Input
                    value={st.targetId}
                    onChange={(e) => setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, targetId: e.target.value } : x)))}
                    aria-label={`Step ${idx + 1} target`}
                    placeholder="target id or email"
                    required
                  />
                )}
                {steps.length > 1 && (
                  <Button type="button" size="icon-sm" variant="ghost" aria-label="Remove step" onClick={() => setSteps((prev) => prev.filter((_, i) => i !== idx))}>
                    <IconTrash size={14} />
                  </Button>
                )}
              </div>
            ))}
            <div>
              <Button type="button" size="sm" variant="outline" onClick={() => setSteps((prev) => [...prev, { delayMinutes: String(prev.length * 10), targetType: "email", targetId: "" }])}>
                <IconPlus size={13} /> Add step
              </Button>
            </div>
          </div>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
            <Button type="submit" disabled={create.isPending || !name.trim()}>
              {create.isPending ? "Creating..." : "Create policy"}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

function SilencesSection() {
  const { toast } = useApp();
  const silencesQ = useSilences();
  const create = useCreateSilence();
  const expire = useExpireSilence();
  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [durationMinutes, setDurationMinutes] = useState("120");
  const [matcherKey, setMatcherKey] = useState("");
  const [matcherValue, setMatcherValue] = useState("");
  const [comment, setComment] = useState("");

  const silences: AlertSilence[] = silencesQ.data ?? [];

  const submit = async (ev: React.FormEvent) => {
    ev.preventDefault();
    if (!name.trim()) return;
    const matchers: Record<string, string> = {};
    if (matcherKey.trim() && matcherValue.trim()) {
      matchers[matcherKey.trim()] = matcherValue.trim();
    }
    try {
      await create.mutateAsync({
        name: name.trim(),
        durationMinutes: Number(durationMinutes) || 120,
        matchers,
        comment: comment.trim(),
      });
      setName("");
      setMatcherKey("");
      setMatcherValue("");
      setComment("");
      setOpen(false);
      toast("Alert silence active", { tone: "up" });
    } catch (e) {
      toast((e as Error).message, { tone: "down" });
    }
  };

  return (
    <>
      <Card
        title={
          <span className="inline-flex items-center gap-2">
            <IconShieldOff size={15} /> Active silences
          </span>
        }
        sub="Silences suppress outbound delivery independently of monitor state and resume automatically on expiry."
        action={
          <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
            <IconPlus size={14} /> New silence
          </Button>
        }
        pad={false}
      >
        {silencesQ.isPending || silencesQ.error ? (
          <div style={{ padding: 16 }}>
            <QueryState loading={silencesQ.isPending} error={silencesQ.error}>{null}</QueryState>
          </div>
        ) : silences.length === 0 ? (
          <p className="empty-line">No alert silences yet. Create one during deploys or maintenance.</p>
        ) : (
          <div className="tw">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">Silence</th>
                  <th scope="col">Matchers</th>
                  <th scope="col">Remaining</th>
                  <th scope="col" className="r">Actions</th>
                </tr>
              </thead>
              <tbody>
                {silences.map((sil) => {
                  const active = !sil.expiredAt && Date.parse(sil.endsAt) > Date.now();
                  const pairs = Object.entries(sil.matchers ?? {});
                  return (
                    <tr key={sil.id}>
                      <th scope="row">
                        <span className="cellx" style={{ gap: 8 }}>
                          <Pennant status={active ? "warn" : "off"} size={12} />
                          <span>
                            <b>{sil.name}</b>
                            {sil.comment && <span className="sub">{sil.comment}</span>}
                          </span>
                        </span>
                      </th>
                      <td className="mono">{pairs.length ? pairs.map(([k, v]) => `${k}=${v}`).join(", ") : "all alerts"}</td>
                      <td>
                        <span className={`pill ${active ? "warn" : "off"}`}>{remainingLabel(sil.endsAt, sil.expiredAt)}</span>
                      </td>
                      <td className="r">
                        {active && (
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={expire.isPending}
                            onClick={() => expire.mutate(sil.id, { onSuccess: () => toast("Silence expired"), onError: (e) => toast(e.message, { tone: "down" }) })}
                          >
                            <IconCheck size={13} /> Expire now
                          </Button>
                        )}
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} label="New alert silence">
        <form className="modal-form" onSubmit={submit}>
          <h2>New alert silence</h2>
          <label className="fld">
            <span>Silence name</span>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Deploy rollout window" required maxLength={120} />
          </label>
          <div className="fld-row">
            <label className="fld">
              <span>Duration</span>
              <select className={SELECT_CLS} value={durationMinutes} onChange={(e) => setDurationMinutes(e.target.value)}>
                <option value="60">1 hour</option>
                <option value="120">2 hours</option>
                <option value="480">8 hours</option>
                <option value="1440">24 hours</option>
              </select>
            </label>
            <label className="fld">
              <span>Comment (optional)</span>
              <Input value={comment} onChange={(e) => setComment(e.target.value)} placeholder="Reason for silencing" />
            </label>
          </div>
          <div className="fld-row">
            <label className="fld">
              <span>Matcher key (optional: event, monitor, tag)</span>
              <Input value={matcherKey} onChange={(e) => setMatcherKey(e.target.value)} placeholder="monitor" />
            </label>
            <label className="fld">
              <span>Matcher value</span>
              <Input value={matcherValue} onChange={(e) => setMatcherValue(e.target.value)} placeholder="mon_..." />
            </label>
          </div>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
            <Button type="submit" disabled={create.isPending || !name.trim()}>
              {create.isPending ? "Creating..." : "Create silence"}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

/** Alerts and on-call: the one place that decides who is told, where and when. Every module sends through here. */
export function AlertsPage() {
  const rules = useNotificationRules();
  const channels = useChannels();
  const loading = rules.isPending || channels.isPending;
  const error = rules.error ?? channels.error;
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Alerts and on-call</h1>
          <p>Rules decide which events reach a person; channels decide where the message lands. Checks, domains, incidents and telemetry rules send through here.</p>
        </div>
      </div>
      <Card
        title={
          <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
            <IconBell size={15} /> Who is told about what
          </span>
        }
        action={<span className="sub">Hover a box to follow its path</span>}
      >
        {loading || error ? <QueryState loading={loading} error={error}>{null}</QueryState> : <RoutingMap rules={rules.data ?? []} channels={channels.data ?? []} />}
      </Card>
      <OnCallSection />
      <EscalationPoliciesSection />
      <SilencesSection />
      <QueryRulesSection />
      <RoutingRulesSettings />
      <ChannelsSettings />
    </div>
  );
}

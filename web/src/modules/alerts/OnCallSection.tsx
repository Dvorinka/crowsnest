import { Select } from "@/components/ui/select";
import { IconCalendar, IconCopy, IconPhoneCall, IconPlus, IconTrash, IconUpload, IconX } from "@tabler/icons-react";
import { useState } from "react";

import {
  useCreateOnCallOverride,
  useCreateOnCallSchedule,
  useDeleteOnCallOverride,
  useDeleteOnCallSchedule,
  useImportOnCallSchedule,
  useOnCallCurrent,
  useOnCallSchedules,
  type OnCallCurrentSchedule,
} from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Av, Card, EmptyState } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import { SELECT_CLS } from "./constants";
import { TINTS, fmtShort, parseMembers } from "./format";

export function OnCallSection() {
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
              <Select
                className="h-8 rounded-md border border-input bg-transparent px-2 text-xs"
                value={active?.scheduleId ?? ""}
                onChange={(e) => setSelectedId(e.target.value)}
                aria-label="Select schedule"
              >
                {schedules.map((s) => (
                  <option key={s.scheduleId} value={s.scheduleId}>{s.scheduleName}</option>
                ))}
              </Select>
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
              <Select className={SELECT_CLS} value={rotationType} onChange={(e) => setRotationType(e.target.value as "daily" | "weekly")}>
                <option value="weekly">Weekly</option>
                <option value="daily">Daily</option>
              </Select>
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
            <Select className={SELECT_CLS} value={importProvider} onChange={(e) => setImportProvider(e.target.value as "auto" | "pagerduty" | "opsgenie")}>
              <option value="auto">Auto-detect</option>
              <option value="pagerduty">PagerDuty</option>
              <option value="opsgenie">Opsgenie</option>
            </Select>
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

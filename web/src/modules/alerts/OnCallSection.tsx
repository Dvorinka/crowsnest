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
import { useTranslate } from "@/lib/i18n";

import { SELECT_CLS } from "./constants";
import { TINTS, fmtShort, parseMembers } from "./format";

export function OnCallSection() {
  const { toast, confirm } = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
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
      () => toast(t("alerts.copiedICal"), { tone: "up" }),
      () => toast(t("alerts.copyFailedUrl"), { tone: "warn" }),
    );
  };

  const submitSchedule = async (ev: React.FormEvent) => {
    ev.preventDefault();
    const pMembers = parseMembers(primaryMembers);
    const sMembers = parseMembers(secondaryMembers);
    if (!schedName.trim() || pMembers.length === 0) return;
    const layers = [
      { name: t("alerts.primaryLayer"), position: 0, rotationType, members: pMembers },
      ...(sMembers.length > 0 ? [{ name: t("alerts.secondaryLayer"), position: 1, rotationType, members: sMembers }] : []),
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
      toast(t("alerts.scheduleCreated"), { tone: "up" });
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
      toast(t("alerts.overrideActive"), { tone: "up" });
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
        toast(t("alerts.pasteJsonObject"), { tone: "warn" });
        return;
      }
      parsed = value as Record<string, unknown>;
    } catch {
      toast(t("alerts.invalidJson"), { tone: "down" });
      return;
    }
    try {
      const created = await importSched.mutateAsync({ provider: importProvider, payload: parsed });
      setSelectedId(created.id);
      setImportJSON("");
      setImportOpen(false);
      toast(t("alerts.imported", { name: created.name }), { tone: "up" });
    } catch (e) {
      toast((e as Error).message, { tone: "down" });
    }
  };

  return (
    <>
      <Card
        title={
          <span className="inline-flex flex-wrap items-center gap-2">
            <IconCalendar size={15} /> {t("alerts.onCallLabel")}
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
                aria-label={t("alerts.selectSchedule")}
              >
                {schedules.map((s) => (
                  <option key={s.scheduleId} value={s.scheduleId}>{s.scheduleName}</option>
                ))}
              </Select>
            )}
            {active && (
              <Button size="sm" variant="outline" onClick={copyICal}>
                <IconCopy size={13} /> {t("alerts.copyICal")}
              </Button>
            )}
            <Button size="sm" variant="outline" onClick={() => setImportOpen(true)}>
              <IconUpload size={13} /> {t("alerts.importBtn")}
            </Button>
            <Button size="sm" variant="outline" onClick={() => setNewOpen(true)}>
              <IconPlus size={14} /> {t("alerts.newSchedule")}
            </Button>
          </div>
        }
      >
        {currentQ.isPending || currentQ.error ? (
          <QueryState loading={currentQ.isPending} error={currentQ.error}>{null}</QueryState>
        ) : !active ? (
          <EmptyState
            icon={IconCalendar}
            title={t("alerts.noSchedules")}
            action={
              <Button size="sm" onClick={() => setNewOpen(true)}>
                <IconPlus size={14} /> {t("alerts.createSchedule")}
              </Button>
            }
          >
            {t("alerts.noSchedulesBody")}
          </EmptyState>
        ) : (
          <>
            <div className="oc-now">
              <Av n={active.primary?.userName ?? "?"} lg tint={memberTint.get(active.primary?.userName ?? "") ?? "var(--d1)"} />
              <div>
                <b>
                  {active.primary?.userName ?? t("alerts.unassigned")}
                  {active.primary?.isOverride && <span className="pill warn" style={{ marginLeft: 8 }}>{t("alerts.overrideLabel")}</span>}
                </b>
                <span>
                  {active.primary
                    ? t("alerts.until", { layer: active.primary.layerName, time: fmtShort(active.primary.endsAt, locale), timezone: active.timezone })
                    : `${active.scheduleName} (${active.timezone})`}
                  {active.secondary ? ` - ${t("alerts.secondaryShort", { name: active.secondary.userName })}` : ""}
                </span>
              </div>
              <span className="grow" />
              <div className="oc-now-actions">
                <Button size="sm" variant="outline" className="whitespace-nowrap" onClick={() => setOvOpen(true)}>
                  <IconPhoneCall size={14} /> {t("alerts.takeOver")}
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t("alerts.deleteNamed", { name: active.scheduleName })}
                  onClick={async () => {
                    const ok = await confirm({ title: t("alerts.deleteNamed", { name: active.scheduleName }), body: t("alerts.deleteScheduleBody"), action: t("common.delete"), danger: true }); // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
                    if (!ok) return;
                    deleteSched.mutate(active.scheduleId, { onSuccess: () => toast(t("alerts.scheduleDeleted")), onError: (e) => toast(e.message, { tone: "down" }) });
                  }}
                >
                  <IconTrash size={14} />
                </Button>
              </div>
            </div>

            <div className="oc-rota" role="img" aria-label={t("alerts.rotaAria", { name: active.scheduleName })}>
              <div className="oc-days">
                {days.map((d) => (
                  <span key={d} style={{ left: `${pct(d)}%` }}>
                    {new Date(d).toLocaleDateString(locale, { weekday: "short" })}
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
                        const shiftLabel = `${sh.userName}${sh.isOverride ? t("alerts.overrideSuffix") : ""}, ${fmtShort(sh.startsAt, locale)} - ${fmtShort(sh.endsAt, locale)}`;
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
                <span className="sub">{t("alerts.overridesActive")}</span>
                {activeRecord.overrides.map((ov) => (
                  <span key={ov.id} className="pill off inline-flex items-center gap-1.5">
                    <span>{ov.userName} ({fmtShort(ov.startsAt, locale)} - {fmtShort(ov.endsAt, locale)})</span>
                    <button
                      type="button"
                      className="ov-x"
                      aria-label={t("alerts.removeOverride", { name: ov.userName })}
                      onClick={() => deleteOv.mutate({ scheduleId: active.scheduleId, overrideId: ov.id }, { onSuccess: () => toast(t("alerts.overrideRemoved")) })}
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

      <Modal open={newOpen} onClose={() => setNewOpen(false)} label={t("alerts.newScheduleTitle")}>
        <form className="modal-form" onSubmit={submitSchedule}>
          <h2>{t("alerts.newScheduleTitle")}</h2>
          <label className="fld">
            <span>{t("alerts.scheduleName")}</span>
            <Input value={schedName} onChange={(e) => setSchedName(e.target.value)} placeholder={t("alerts.scheduleNamePlaceholder")} required maxLength={120} />
          </label>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.timezoneIana")}</span>
              <Input value={schedTZ} onChange={(e) => setSchedTZ(e.target.value)} placeholder="Europe/Prague" required />
            </label>
            <label className="fld">
              <span>{t("alerts.rotation")}</span>
              <Select className={SELECT_CLS} value={rotationType} onChange={(e) => setRotationType(e.target.value as "daily" | "weekly")}>
                <option value="weekly">{t("alerts.weekly")}</option>
                <option value="daily">{t("alerts.daily")}</option>
              </Select>
            </label>
          </div>
          <label className="fld">
            <span>{t("alerts.primaryResponders")}</span>
            <textarea className="sql-editor mono" rows={3} value={primaryMembers} onChange={(e) => setPrimaryMembers(e.target.value)} required />
          </label>
          <label className="fld">
            <span>{t("alerts.secondaryResponders")}</span>
            <textarea className="sql-editor mono" rows={2} value={secondaryMembers} onChange={(e) => setSecondaryMembers(e.target.value)} />
          </label>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setNewOpen(false)}>{t("common.cancel")}</Button>
            <Button type="submit" disabled={createSched.isPending || !schedName.trim()}>
              {createSched.isPending ? t("common.creating") : t("alerts.createSchedule")}
            </Button>
          </div>
        </form>
      </Modal>

      <Modal open={importOpen} onClose={() => setImportOpen(false)} label={t("alerts.importTitle")}>
        <form className="modal-form" onSubmit={submitImport}>
          <h2>{t("alerts.importTitle")}</h2>
          <p className="sub" style={{ margin: 0 }}>{t("alerts.importBody")}</p>
          <label className="fld">
            <span>{t("settings.provider")}</span>
            <Select className={SELECT_CLS} value={importProvider} onChange={(e) => setImportProvider(e.target.value as "auto" | "pagerduty" | "opsgenie")}>
              <option value="auto">{t("alerts.autoDetect")}</option>
              <option value="pagerduty">PagerDuty</option>
              <option value="opsgenie">Opsgenie</option>
            </Select>
          </label>
          <label className="fld">
            <span>{t("alerts.scheduleJson")}</span>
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
            <Button type="button" variant="outline" onClick={() => setImportOpen(false)}>{t("common.cancel")}</Button>
            <Button type="submit" disabled={importSched.isPending || !importJSON.trim()}>
              {importSched.isPending ? t("settings.importing") : t("alerts.importSchedule")}
            </Button>
          </div>
        </form>
      </Modal>

      <Modal open={ovOpen} onClose={() => setOvOpen(false)} label={t("alerts.takeOverShift")}>
        <form className="modal-form" onSubmit={submitOverride}>
          <h2>{t("alerts.takeOverTitle", { name: active?.scheduleName ?? "" })}</h2>
          <p className="sub" style={{ margin: 0 }}>{t("alerts.takeOverBody")}</p>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.responderName")}</span>
              <Input value={ovUser} onChange={(e) => setOvUser(e.target.value)} placeholder={t("alerts.yourName")} required />
            </label>
            <label className="fld">
              <span>{t("alerts.emailOptional")}</span>
              <Input value={ovEmail} onChange={(e) => setOvEmail(e.target.value)} placeholder="you@example.com" type="email" />
            </label>
          </div>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.durationHours")}</span>
              <Input value={ovHours} onChange={(e) => setOvHours(e.target.value)} type="number" min={1} max={168} required />
            </label>
            <label className="fld">
              <span>{t("alerts.reasonOptional")}</span>
              <Input value={ovReason} onChange={(e) => setOvReason(e.target.value)} placeholder={t("alerts.shiftSwap")} />
            </label>
          </div>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setOvOpen(false)}>{t("common.cancel")}</Button>
            <Button type="submit" disabled={createOv.isPending || !ovUser.trim()}>
              {createOv.isPending ? t("common.saving") : t("alerts.startOverride")}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

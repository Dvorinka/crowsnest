import { Select } from "@/components/ui/select";
import { IconPlus, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import {
  useChannels,
  useCreateEscalationPolicy,
  useDeleteEscalationPolicy,
  useEscalationPolicies,
  useOnCallSchedules,
  type EscalationPolicy,
} from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";

import { SELECT_CLS } from "./constants";

export function EscalationPoliciesSection() {
  const { toast, confirm } = useApp();
  const { t } = useTranslate();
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
      return t("alerts.schedulePrefix", { name: match ? match.name : targetId });
    }
    if (type === "channel") {
      const match = channels.find((c) => c.id === targetId);
      return t("alerts.channelPrefix", { name: match ? match.name : targetId });
    }
    return t("alerts.emailPrefix", { name: targetId });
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
      toast(t("alerts.policyCreated"), { tone: "up" });
    } catch (e) {
      toast((e as Error).message, { tone: "down" });
    }
  };

  return (
    <>
      <Card
        title={t("alerts.escalationTitle")}
        sub={t("alerts.escalationSub")}
        action={
          <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
            <IconPlus size={14} /> {t("alerts.newPolicy")}
          </Button>
        }
      >
        {policiesQ.isPending || policiesQ.error ? (
          <QueryState loading={policiesQ.isPending} error={policiesQ.error}>{null}</QueryState>
        ) : policies.length === 0 ? (
          <p className="sub" style={{ margin: 0 }}>{t("alerts.noPolicies")}</p>
        ) : (
          <div className="stack" style={{ gap: 16 }}>
            {policies.map((pol) => (
              <div key={pol.id} className="esc-policy">
                <div className="flex items-center gap-2">
                  <b>{pol.name}</b>
                  <span className="pill off">{t("alerts.repeats", { count: pol.repeatCount })}</span>
                  <span className="grow" />
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t("alerts.deleteNamed", { name: pol.name })}
                    onClick={async () => {
                      const ok = await confirm({ title: t("alerts.deleteNamed", { name: pol.name }), body: t("alerts.deletePolicyBody"), action: t("common.delete"), danger: true }); // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
                      if (!ok) return;
                      del.mutate(pol.id, { onSuccess: () => toast(t("alerts.policyDeleted")) });
                    }}
                  >
                    <IconTrash size={14} />
                  </Button>
                </div>
                <ol className="oc-steps">
                  {pol.steps.map((st) => (
                    <li key={st.id ?? st.stepOrder}>
                      <span>{st.delayMinutes === 0 ? t("alerts.immediately") : t("alerts.afterMin", { count: st.delayMinutes })}</span>
                      <b>{targetLabel(st.targetType, st.targetId)}</b>
                    </li>
                  ))}
                </ol>
              </div>
            ))}
          </div>
        )}
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} label={t("alerts.newEscalationPolicy")}>
        <form className="modal-form" onSubmit={submit}>
          <h2>{t("alerts.newEscalationPolicy")}</h2>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.policyName")}</span>
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("alerts.policyNamePlaceholder")} required maxLength={120} />
            </label>
            <label className="fld">
              <span>{t("alerts.repeatCount")}</span>
              <Input value={repeatCount} onChange={(e) => setRepeatCount(e.target.value)} type="number" min={0} max={20} />
            </label>
          </div>
          <div className="stack" style={{ gap: 8 }}>
            <span className="sub">{t("alerts.steps")}</span>
            {steps.map((st, idx) => (
              <div key={idx} className="esc-step-row">
                <Input
                  value={st.delayMinutes}
                  onChange={(e) => setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, delayMinutes: e.target.value } : x)))}
                  type="number"
                  min={0}
                  max={1440}
                  aria-label={t("alerts.stepDelayAria", { n: idx + 1 })}
                  placeholder={t("alerts.delayPlaceholder")}
                />
                <Select
                  className={SELECT_CLS}
                  value={st.targetType}
                  onChange={(e) => {
                    const nextType = e.target.value as "schedule" | "channel" | "email";
                    const defaultTarget = nextType === "schedule" ? schedules[0]?.id ?? "" : nextType === "channel" ? channels[0]?.id ?? "" : "";
                    setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, targetType: nextType, targetId: defaultTarget } : x)));
                  }}
                  aria-label={t("alerts.stepTargetTypeAria", { n: idx + 1 })}
                >
                  <option value="schedule">{t("alerts.scheduleOpt")}</option>
                  <option value="channel">{t("alerts.channelOpt")}</option>
                  <option value="email">{t("alerts.emailOpt")}</option>
                </Select>
                {st.targetType === "schedule" && schedules.length > 0 ? (
                  <Select
                    className={SELECT_CLS}
                    value={st.targetId || schedules[0]!.id}
                    onChange={(e) => setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, targetId: e.target.value } : x)))}
                    aria-label={t("alerts.stepScheduleAria", { n: idx + 1 })}
                  >
                    {schedules.map((s) => (
                      <option key={s.id} value={s.id}>{s.name}</option>
                    ))}
                  </Select>
                ) : st.targetType === "channel" && channels.length > 0 ? (
                  <Select
                    className={SELECT_CLS}
                    value={st.targetId || channels[0]!.id}
                    onChange={(e) => setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, targetId: e.target.value } : x)))}
                    aria-label={t("alerts.stepChannelAria", { n: idx + 1 })}
                  >
                    {channels.map((c) => (
                      <option key={c.id} value={c.id}>{c.name}</option>
                    ))}
                  </Select>
                ) : (
                  <Input
                    value={st.targetId}
                    onChange={(e) => setSteps((prev) => prev.map((x, i) => (i === idx ? { ...x, targetId: e.target.value } : x)))}
                    aria-label={t("alerts.stepTargetAria", { n: idx + 1 })}
                    placeholder={t("alerts.targetPlaceholder")}
                    required
                  />
                )}
                {steps.length > 1 && (
                  <Button type="button" size="icon-sm" variant="ghost" aria-label={t("alerts.removeStep")} onClick={() => setSteps((prev) => prev.filter((_, i) => i !== idx))}>
                    <IconTrash size={14} />
                  </Button>
                )}
              </div>
            ))}
            <div>
              <Button type="button" size="sm" variant="outline" onClick={() => setSteps((prev) => [...prev, { delayMinutes: String(prev.length * 10), targetType: "email", targetId: "" }])}>
                <IconPlus size={13} /> {t("alerts.addStep")}
              </Button>
            </div>
          </div>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setOpen(false)}>{t("common.cancel")}</Button>
            <Button type="submit" disabled={create.isPending || !name.trim()}>
              {create.isPending ? t("common.creating") : t("alerts.createPolicy")}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

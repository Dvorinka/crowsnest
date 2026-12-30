import { Select } from "@/components/ui/select";
import { IconCheck, IconPlus, IconShieldOff } from "@tabler/icons-react";
import { useState } from "react";

import {
  useCreateSilence,
  useExpireSilence,
  useSilences,
  type AlertSilence,
} from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card, Pennant } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

import { SELECT_CLS } from "./constants";
import { useTranslate } from "@/lib/i18n";

function remainingText(endsAt: string, expiredAt: string | undefined, t: (key: string, values?: Record<string, string | number>) => string) {
  if (expiredAt) return t("alerts.expired");
  const diff = Date.parse(endsAt) - Date.now();
  if (diff <= 0) return t("alerts.expired");
  const mins = Math.ceil(diff / 60_000);
  if (mins < 60) return t("alerts.leftMinutes", { n: mins });
  const hrs = Math.floor(mins / 60);
  if (hrs < 48) return t("alerts.leftHours", { h: hrs, m: mins % 60 });
  return t("alerts.leftDays", { n: Math.ceil(hrs / 24) });
}

export function SilencesSection() {
  const { toast } = useApp();
  const { t } = useTranslate();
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
      toast(t("alerts.silenceActive"), { tone: "up" });
    } catch (e) {
      toast((e as Error).message, { tone: "down" });
    }
  };

  return (
    <>
      <Card
        title={
          <span className="inline-flex items-center gap-2">
            <IconShieldOff size={15} /> {t("alerts.activeSilences")}
          </span>
        }
        sub={t("alerts.silencesSub")}
        action={
          <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
            <IconPlus size={14} /> {t("alerts.newSilence")}
          </Button>
        }
        pad={false}
      >
        {silencesQ.isPending || silencesQ.error ? (
          <div style={{ padding: 16 }}>
            <QueryState loading={silencesQ.isPending} error={silencesQ.error}>{null}</QueryState>
          </div>
        ) : silences.length === 0 ? (
          <p className="empty-line">{t("alerts.noSilences")}</p>
        ) : (
          <div className="tw">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("alerts.colSilence")}</th>
                  <th scope="col">{t("alerts.colMatchers")}</th>
                  <th scope="col">{t("alerts.colRemaining")}</th>
                  <th scope="col" className="r">{t("alerts.colActions")}</th>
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
                      <td className="mono">{pairs.length ? pairs.map(([k, v]) => `${k}=${v}`).join(", ") : t("alerts.allAlerts")}</td>
                      <td>
                        <span className={`pill ${active ? "warn" : "off"}`}>{remainingText(sil.endsAt, sil.expiredAt, t)}</span>
                      </td>
                      <td className="r">
                        {active && (
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={expire.isPending}
                            onClick={() => expire.mutate(sil.id, { onSuccess: () => toast(t("alerts.silenceExpired")), onError: (e) => toast(e.message, { tone: "down" }) })}
                          >
                            <IconCheck size={13} /> {t("alerts.expireNow")}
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

      <Modal open={open} onClose={() => setOpen(false)} label={t("alerts.newAlertSilence")}>
        <form className="modal-form" onSubmit={submit}>
          <h2>{t("alerts.newAlertSilence")}</h2>
          <label className="fld">
            <span>{t("alerts.silenceName")}</span>
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("alerts.silenceNamePlaceholder")} required maxLength={120} />
          </label>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.duration")}</span>
              <Select className={SELECT_CLS} value={durationMinutes} onChange={(e) => setDurationMinutes(e.target.value)}>
                <option value="60">{t("alerts.duration1h")}</option>
                <option value="120">{t("alerts.duration2h")}</option>
                <option value="480">{t("alerts.duration8h")}</option>
                <option value="1440">{t("alerts.duration24h")}</option>
              </Select>
            </label>
            <label className="fld">
              <span>{t("alerts.commentOptional")}</span>
              <Input value={comment} onChange={(e) => setComment(e.target.value)} placeholder={t("alerts.commentPlaceholder")} />
            </label>
          </div>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.matcherKey")}</span>
              <Input value={matcherKey} onChange={(e) => setMatcherKey(e.target.value)} placeholder="monitor" />
            </label>
            <label className="fld">
              <span>{t("alerts.matcherValue")}</span>
              <Input value={matcherValue} onChange={(e) => setMatcherValue(e.target.value)} placeholder="mon_..." />
            </label>
          </div>
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setOpen(false)}>{t("common.cancel")}</Button>
            <Button type="submit" disabled={create.isPending || !name.trim()}>
              {create.isPending ? t("common.creating") : t("alerts.createSilence")}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

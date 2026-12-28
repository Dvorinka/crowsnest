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
import { remainingLabel } from "./format";

export function SilencesSection() {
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
              <Select className={SELECT_CLS} value={durationMinutes} onChange={(e) => setDurationMinutes(e.target.value)}>
                <option value="60">1 hour</option>
                <option value="120">2 hours</option>
                <option value="480">8 hours</option>
                <option value="1440">24 hours</option>
              </Select>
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

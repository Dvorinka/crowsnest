import { Select } from "@/components/ui/select";
import { IconPlayerPlay, IconPlus, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { useChannels, useCreateQueryRule, useDeleteQueryRule, useEvaluateQueryRule, useQueryRules, useTelemetryStatus, useUpdateQueryRule, type QueryRule } from "@/api/hooks";
import { Card, Pennant } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";

const selectClass = "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

export function QueryRulesSection() {
  const { toast, confirm } = useApp();
  const { t } = useTranslate();
  const statusQ = useTelemetryStatus();
  const storeConfigured = statusQ.data?.store?.configured;
  const rulesQ = useQueryRules();
  const channelsQ = useChannels();
  const create = useCreateQueryRule();
  const update = useUpdateQueryRule();
  const del = useDeleteQueryRule();
  const evalNow = useEvaluateQueryRule();

  const [open, setOpen] = useState(false);
  const [name, setName] = useState("");
  const [signal, setSignal] = useState<"logs" | "traces">("logs");
  const [queryText, setQueryText] = useState("level:error");
  const [condition, setCondition] = useState<"count_above" | "count_below" | "absence">("count_above");
  const [threshold, setThreshold] = useState("5");
  const [windowSeconds, setWindowSeconds] = useState("300");
  const [forSeconds, setForSeconds] = useState("0");
  const [severity, setSeverity] = useState<"info" | "warn" | "critical">("warn");
  const [channelId, setChannelId] = useState("");

  const submit = async () => {
    await create.mutateAsync({
      name: name.trim(),
      signal,
      queryText: queryText.trim(),
      condition,
      threshold: condition === "absence" ? 0 : Number(threshold) || 0,
      windowSeconds: Math.max(60, Math.min(86400, Number(windowSeconds) || 300)),
      forSeconds: Math.max(0, Math.min(86400, Number(forSeconds) || 0)),
      severity,
      enabled: true,
      ...(channelId ? { channelId } : {}),
    });
    setName("");
    setOpen(false);
    toast(t("components.queryRules.created"), { tone: "up" });
  };

  const rules: QueryRule[] = rulesQ.data ?? [];
  const signalLabel = (s: string) => (s === "traces" ? t("components.queryRules.signalTraces") : t("components.queryRules.signalLogs"));
  const conditionLabel = (c: string) => (c === "count_above" ? t("components.queryRules.conditionCountAbove") : c === "count_below" ? t("components.queryRules.conditionCountBelow") : t("components.queryRules.conditionAbsence"));

  return (
    <Card
      title={t("components.queryRules.title")}
      sub={t("components.queryRules.sub")}
      action={
        <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
          <IconPlus size={14} /> {t("components.queryRules.newRule")}
        </Button>
      }
      pad={false}
    >
      {storeConfigured === false && (
        <p className="empty-line">{t("components.queryRules.storeMissing")}</p>
      )}
      {rulesQ.error ? (
        <p className="empty-line text-danger-foreground">{rulesQ.error.message}</p>
      ) : rules.length === 0 ? (
        <p className="empty-line">{t("components.queryRules.empty")}</p>
      ) : (
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("components.queryRules.colRule")}</th>
                <th scope="col">{t("components.queryRules.colSignal")}</th>
                <th scope="col">{t("components.queryRules.colCondition")}</th>
                <th scope="col" className="hide-sm">{t("components.queryRules.colLastCount")}</th>
                <th scope="col" className="r">{t("components.queryRules.colActions")}</th>
              </tr>
            </thead>
            <tbody>
              {rules.map((r) => (
                <tr key={r.id}>
                  <th scope="row">
                    <span className="cellx" style={{ gap: 8 }}>
                      <Pennant status={!r.enabled ? "off" : r.state === "firing" ? "down" : r.state === "pending" ? "warn" : "up"} size={12} />
                      <span>
                        <b>{r.name}</b>
                        <span className="sub mono">{r.queryText || t("components.queryRules.allRows")}</span>
                      </span>
                    </span>
                  </th>
                  <td>{signalLabel(r.signal)}</td>
                  <td className="mono">{r.condition === "absence" ? t("components.queryRules.conditionAbsenceShort", { s: r.windowSeconds }) : t("components.queryRules.conditionCountShort", { condition: conditionLabel(r.condition), threshold: r.threshold, s: r.windowSeconds })}</td>
                  <td className="hide-sm mono">{r.lastError ? <span className="text-danger-foreground">{r.lastError}</span> : r.lastCount ?? "-"}</td>
                  <td className="r">
                    <div className="inline-flex items-center gap-1">
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={evalNow.isPending}
                        onClick={() => evalNow.mutate(r.id, { onSuccess: () => toast(t("components.queryRules.evaluated"), { tone: "up" }), onError: (e) => toast(e.message, { tone: "down" }) })}
                      >
                        <IconPlayerPlay size={13} /> {t("components.queryRules.evaluate")}
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => update.mutate({ id: r.id, body: { enabled: !r.enabled } })}
                      >
                        {r.enabled ? t("components.queryRules.disable") : t("components.queryRules.enable")}
                      </Button>
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        aria-label={t("components.queryRules.deleteAria", { name: r.name })}
                        className="text-danger-foreground"
                        onClick={async () => {
                          if (await confirm({ title: t("components.queryRules.deleteTitle", { name: r.name }), action: t("common.delete"), danger: true })) { // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
                            await del.mutateAsync(r.id);
                            toast(t("components.queryRules.deleted"), { tone: "up" });
                          }
                        }}
                      >
                        <IconTrash size={14} />
                      </Button>
                    </div>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}

      <Dialog open={open} onOpenChange={setOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("components.queryRules.dialogTitle")}</DialogTitle>
            <DialogDescription>{t("components.queryRules.dialogDesc")}</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.name")}<Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("components.queryRules.namePlaceholder")} /></label>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.signal")}
                <Select className={selectClass} value={signal} onChange={(e) => setSignal(e.target.value as "logs" | "traces")}>
                  <option value="logs">{t("components.queryRules.signalLogs")}</option>
                  <option value="traces">{t("components.queryRules.signalTraces")}</option>
                </Select>
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.condition")}
                <Select className={selectClass} value={condition} onChange={(e) => setCondition(e.target.value as "count_above" | "count_below" | "absence")}>
                  <option value="count_above">{t("components.queryRules.conditionCountAbove")}</option>
                  <option value="count_below">{t("components.queryRules.conditionCountBelow")}</option>
                  <option value="absence">{t("components.queryRules.conditionAbsence")}</option>
                </Select>
              </label>
            </div>
            <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.query")}<Input className="font-mono" value={queryText} onChange={(e) => setQueryText(e.target.value)} placeholder={t("components.queryRules.queryPlaceholder")} /></label>
            <div className="grid gap-3 sm:grid-cols-3">
              {condition !== "absence" && <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.threshold")}<Input type="number" value={threshold} onChange={(e) => setThreshold(e.target.value)} /></label>}
              <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.window")}<Input type="number" min={60} max={86400} value={windowSeconds} onChange={(e) => setWindowSeconds(e.target.value)} /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.for")}<Input type="number" min={0} max={86400} value={forSeconds} onChange={(e) => setForSeconds(e.target.value)} /></label>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.severity")}
                <Select className={selectClass} value={severity} onChange={(e) => setSeverity(e.target.value as "info" | "warn" | "critical")}>
                  <option value="info">{t("components.queryRules.info")}</option>
                  <option value="warn">{t("components.queryRules.warn")}</option>
                  <option value="critical">{t("components.queryRules.critical")}</option>
                </Select>
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">{t("components.queryRules.channel")}
                <Select className={selectClass} value={channelId} onChange={(e) => setChannelId(e.target.value)}>
                  <option value="">{t("components.queryRules.defaultRouting")}</option>
                  {(channelsQ.data ?? []).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
                </Select>
              </label>
            </div>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>{t("components.queryRules.cancel")}</Button>
            <Button disabled={!name.trim() || create.isPending} onClick={() => void submit()}>{t("components.queryRules.save")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  );
}

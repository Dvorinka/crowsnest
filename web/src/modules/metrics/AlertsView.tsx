import { Select } from "@/components/ui/select";
import { IconAlertTriangle, IconPlayerPlay, IconPlus, IconTrash, IconUpload } from "@tabler/icons-react";
import { useState } from "react";

import { useChannels, useCreateMetricAlertRule, useDeleteMetricAlertRule, useEvaluateMetricAlertRule, useMetricAlertRules, useUpdateMetricAlertRule, type MetricAlertRule } from "@/api/hooks";
import { Card, EmptyState, Pennant, type Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { formatNumber } from "./helpers";
import { ImportYamlDialog } from "./ImportYamlDialog";

export function AlertsView({ enabled, initialExpression }: { enabled: boolean; initialExpression: string }) {
  const app = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const rulesQ = useMetricAlertRules(enabled);
  const channelsQ = useChannels();
  const create = useCreateMetricAlertRule();
  const update = useUpdateMetricAlertRule();
  const del = useDeleteMetricAlertRule();
  const evalNow = useEvaluateMetricAlertRule();
  const [addOpen, setAddOpen] = useState(!!initialExpression);
  const [impOpen, setImpOpen] = useState(false);
  const [name, setName] = useState("");
  const [expr, setExpr] = useState(initialExpression);
  const [forSec, setForSec] = useState("60");
  const [severity, setSeverity] = useState<"info" | "warning" | "critical">("warning");
  const [channelId, setChannelId] = useState("");

  const rules: MetricAlertRule[] = rulesQ.data ?? [];
  const channels = channelsQ.data ?? [];
  const statusOf = (r: MetricAlertRule): Status => (r.state === "firing" ? "down" : r.state === "pending" ? "warn" : "up");
  const stateLabel = (state: string) => (state === "firing" ? t("alerts.firing") : state === "pending" ? t("alerts.pending") : t("alerts.inactive"));
  const severityLabel = (s: string) => (s === "info" ? t("alerts.severityInfo") : s === "warning" || s === "warn" ? t("alerts.severityWarn") : s === "critical" ? t("alerts.severityCritical") : s);

  const add = async () => {
    await create.mutateAsync({
      name: name.trim(),
      expr: expr.trim(),
      forSeconds: Math.max(0, Math.min(86400, parseInt(forSec, 10) || 0)),
      severity,
      channelId: channelId || null,
    });
    setName("");
    setExpr("");
    setAddOpen(false);
    app.toast(t("metrics.ruleSaved"), { tone: "up" });
  };

  return (
    <Card
      title={
        <span className="inline-flex items-center gap-2">
          <IconAlertTriangle size={15} /> {t("metrics.promqlRules")}
        </span>
      }
      sub={t("metrics.promqlRulesSub")}
      action={
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setImpOpen(true)}>
            <IconUpload size={14} /> {t("metrics.importYaml")}
          </Button>
          <Button size="sm" onClick={() => setAddOpen(true)}>
            <IconPlus size={14} /> {t("metrics.addRule")}
          </Button>
        </div>
      }
    >
      {rulesQ.error ? (
        <p className="text-[13px] text-danger-foreground">{rulesQ.error.message}</p>
      ) : rules.length === 0 ? (
        <EmptyState icon={IconAlertTriangle} title={t("metrics.noRules")}>
          {t("metrics.noRulesBody")}
        </EmptyState>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {rules.map((r) => (
            <div key={r.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <Pennant status={statusOf(r)} size={14} label={stateLabel(r.state)} />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 font-medium">
                  <span>{r.name}</span>
                  <span className={`pill ${r.state === "firing" ? "down" : r.state === "pending" ? "warn" : ""}`}>{stateLabel(r.state)}</span>
                  <span className="pill">{severityLabel(r.severity)}</span>
                  {!r.enabled && <span className="pill">{t("alerts.paused")}</span>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-3">
                  <code className="mono">{r.expr}</code>
                  <span>{t("metrics.forSeconds", { sec: r.forSeconds })}</span>
                  {r.lastValue !== null && r.lastValue !== undefined && <span>{t("metrics.val", { value: formatNumber(r.lastValue, locale) })}</span>}
                  {r.lastError && <span className="text-danger-foreground">{r.lastError}</span>}
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={evalNow.isPending}
                  onClick={async () => {
                    const res = await evalNow.mutateAsync(r.id);
                    app.toast(`${res.name}: ${stateLabel(res.state)}`, { tone: res.state === "firing" ? "down" : res.state === "pending" ? "warn" : "up" });
                  }}
                >
                  <IconPlayerPlay size={14} /> {t("alerts.evaluate")}
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => update.mutate({ id: r.id, body: { enabled: !r.enabled } })}
                >
                  {r.enabled ? t("monitors.pause") : t("monitors.resume")}
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t("alerts.deleteNamed", { name: r.name })}
                  onClick={async () => {
                    if (await app.confirm({ title: t("alerts.deleteNamed", { name: r.name }), action: t("common.delete"), danger: true })) {
                      await del.mutateAsync(r.id);
                    }
                  }}
                >
                  <IconTrash size={14} />
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}

      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("metrics.addRuleTitle")}</DialogTitle>
            <DialogDescription>{t("metrics.addRuleDesc")}</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("alerts.name")}
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("metrics.ruleNamePlaceholder")} />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("alerts.exprPromql")}
              <Input value={expr} onChange={(e) => setExpr(e.target.value)} placeholder="node_load1 > 4" className="font-mono" />
            </label>
            <div className="grid grid-cols-2 gap-3">
              <label className="grid gap-1.5 text-[13px] font-medium">
                {t("alerts.forSeconds")}
                <Input type="number" min={0} max={86400} value={forSec} onChange={(e) => setForSec(e.target.value)} />
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">
                {t("alerts.severity")}
                <Select className="mq-select" value={severity} onChange={(e) => setSeverity(e.target.value as "info" | "warning" | "critical")}>
                  <option value="info">{severityLabel("info")}</option>
                  <option value="warning">{severityLabel("warning")}</option>
                  <option value="critical">{severityLabel("critical")}</option>
                </Select>
              </label>
            </div>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("alerts.channelOptional")}
              <Select className="mq-select" value={channelId} onChange={(e) => setChannelId(e.target.value)}>
                <option value="">{t("metrics.allChannelsDown")}</option>
                {channels.map((ch) => (
                  <option key={ch.id} value={ch.id}>{ch.name} ({ch.kind})</option>
                ))}
              </Select>
            </label>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAddOpen(false)}>{t("common.cancel")}</Button>
            <Button disabled={!name.trim() || !expr.trim() || create.isPending} onClick={() => void add()}>{t("settings.saveRule")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ImportYamlDialog kindDefault="rules" open={impOpen} onOpenChange={setImpOpen} />
    </Card>
  );
}

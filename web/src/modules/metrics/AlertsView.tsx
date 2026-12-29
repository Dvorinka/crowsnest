import { Select } from "@/components/ui/select";
import { IconAlertTriangle, IconPlayerPlay, IconPlus, IconTrash, IconUpload } from "@tabler/icons-react";
import { useState } from "react";

import { useChannels, useCreateMetricAlertRule, useDeleteMetricAlertRule, useEvaluateMetricAlertRule, useMetricAlertRules, useUpdateMetricAlertRule, type MetricAlertRule } from "@/api/hooks";
import { Card, EmptyState, Pennant, type Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { fmtNum } from "./helpers";
import { ImportYamlDialog } from "./ImportYamlDialog";

export function AlertsView({ enabled }: { enabled: boolean }) {
  const app = useApp();
  const rulesQ = useMetricAlertRules(enabled);
  const channelsQ = useChannels();
  const create = useCreateMetricAlertRule();
  const update = useUpdateMetricAlertRule();
  const del = useDeleteMetricAlertRule();
  const evalNow = useEvaluateMetricAlertRule();
  const [addOpen, setAddOpen] = useState(false);
  const [impOpen, setImpOpen] = useState(false);
  const [name, setName] = useState("");
  const [expr, setExpr] = useState("");
  const [forSec, setForSec] = useState("60");
  const [severity, setSeverity] = useState<"info" | "warning" | "critical">("warning");
  const [channelId, setChannelId] = useState("");

  const rules: MetricAlertRule[] = rulesQ.data ?? [];
  const channels = channelsQ.data ?? [];
  const statusOf = (r: MetricAlertRule): Status => (r.state === "firing" ? "down" : r.state === "pending" ? "warn" : "up");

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
    app.toast("PromQL alert rule saved", { tone: "up" });
  };

  return (
    <Card
      title={
        <span className="inline-flex items-center gap-2">
          <IconAlertTriangle size={15} /> PromQL alert rules
        </span>
      }
      sub="Rules evaluate every 30 seconds and route firing transitions through notification channels."
      action={
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setImpOpen(true)}>
            <IconUpload size={14} /> Import YAML
          </Button>
          <Button size="sm" onClick={() => setAddOpen(true)}>
            <IconPlus size={14} /> Add rule
          </Button>
        </div>
      }
    >
      {rulesQ.error ? (
        <p className="text-[13px] text-danger-foreground">{rulesQ.error.message}</p>
      ) : rules.length === 0 ? (
        <EmptyState icon={IconAlertTriangle} title="No PromQL rules">
          Create an alert expression or import Prometheus rule YAML.
        </EmptyState>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {rules.map((r) => (
            <div key={r.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <Pennant status={statusOf(r)} size={14} label={r.state} />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 font-medium">
                  <span>{r.name}</span>
                  <span className={`pill ${r.state === "firing" ? "down" : r.state === "pending" ? "warn" : ""}`}>{r.state}</span>
                  <span className="pill">{r.severity}</span>
                  {!r.enabled && <span className="pill">Paused</span>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-3">
                  <code className="mono">{r.expr}</code>
                  <span>for {r.forSeconds}s</span>
                  {r.lastValue !== null && r.lastValue !== undefined && <span>val {fmtNum.format(r.lastValue)}</span>}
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
                    app.toast(`${res.name}: ${res.state}`, { tone: res.state === "firing" ? "down" : res.state === "pending" ? "warn" : "up" });
                  }}
                >
                  <IconPlayerPlay size={14} /> Evaluate
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => update.mutate({ id: r.id, body: { enabled: !r.enabled } })}
                >
                  {r.enabled ? "Pause" : "Resume"}
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Delete ${r.name}`}
                  onClick={async () => {
                    if (await app.confirm({ title: `Delete ${r.name}?`, action: "Delete", danger: true })) {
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
            <DialogTitle>Add PromQL alert rule</DialogTitle>
            <DialogDescription>Transitions to firing when the expression returns any series for the configured duration.</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">
              Name
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="High error rate" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              PromQL expression
              <Input value={expr} onChange={(e) => setExpr(e.target.value)} placeholder="node_load1 > 4" className="font-mono" />
            </label>
            <div className="grid grid-cols-2 gap-3">
              <label className="grid gap-1.5 text-[13px] font-medium">
                For (seconds)
                <Input type="number" min={0} max={86400} value={forSec} onChange={(e) => setForSec(e.target.value)} />
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">
                Severity
                <Select className="mq-select" value={severity} onChange={(e) => setSeverity(e.target.value as "info" | "warning" | "critical")}>
                  <option value="info">info</option>
                  <option value="warning">warning</option>
                  <option value="critical">critical</option>
                </Select>
              </label>
            </div>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Channel (optional)
              <Select className="mq-select" value={channelId} onChange={(e) => setChannelId(e.target.value)}>
                <option value="">All enabled channels listening to down</option>
                {channels.map((ch) => (
                  <option key={ch.id} value={ch.id}>{ch.name} ({ch.kind})</option>
                ))}
              </Select>
            </label>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAddOpen(false)}>Cancel</Button>
            <Button disabled={!name.trim() || !expr.trim() || create.isPending} onClick={() => void add()}>Save rule</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ImportYamlDialog kindDefault="rules" open={impOpen} onOpenChange={setImpOpen} />
    </Card>
  );
}

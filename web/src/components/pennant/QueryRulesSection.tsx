import { Select } from "@/components/ui/select";
import { IconPlayerPlay, IconPlus, IconTrash } from "@tabler/icons-react";
import { useState } from "react";

import { useChannels, useCreateQueryRule, useDeleteQueryRule, useEvaluateQueryRule, useQueryRules, useTelemetryStatus, useUpdateQueryRule, type QueryRule } from "@/api/hooks";
import { Card, Pennant } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";

const selectClass = "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

export function QueryRulesSection() {
  const { toast, confirm } = useApp();
  const statusQ = useTelemetryStatus();
  const chConfigured = statusQ.data?.clickhouse.configured;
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
    toast("Query rule created", { tone: "up" });
  };

  const rules: QueryRule[] = rulesQ.data ?? [];

  return (
    <Card
      title="Telemetry query rules"
      sub="Alert on log or trace count thresholds and signal absence through the existing notification routing."
      action={
        <Button size="sm" variant="outline" onClick={() => setOpen(true)}>
          <IconPlus size={14} /> New query rule
        </Button>
      }
      pad={false}
    >
      {chConfigured === false && (
        <p className="empty-line">ClickHouse is not configured. Rules save safely and start evaluating once CROWSNEST_CLICKHOUSE_URL is enabled.</p>
      )}
      {rulesQ.error ? (
        <p className="empty-line text-danger-foreground">{rulesQ.error.message}</p>
      ) : rules.length === 0 ? (
        <p className="empty-line">No query rules yet. Add a count or absence rule for logs or traces.</p>
      ) : (
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">Rule</th>
                <th scope="col">Signal</th>
                <th scope="col">Condition</th>
                <th scope="col" className="hide-sm">Last count</th>
                <th scope="col" className="r">Actions</th>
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
                        <span className="sub mono">{r.queryText || "(all rows)"}</span>
                      </span>
                    </span>
                  </th>
                  <td>{r.signal}</td>
                  <td className="mono">{r.condition === "absence" ? `absence in ${r.windowSeconds}s` : `${r.condition} ${r.threshold} / ${r.windowSeconds}s`}</td>
                  <td className="hide-sm mono">{r.lastError ? <span className="text-danger-foreground">{r.lastError}</span> : r.lastCount ?? "-"}</td>
                  <td className="r">
                    <div className="inline-flex items-center gap-1">
                      <Button
                        size="sm"
                        variant="ghost"
                        disabled={evalNow.isPending}
                        onClick={() => evalNow.mutate(r.id, { onSuccess: () => toast("Rule evaluated", { tone: "up" }), onError: (e) => toast(e.message, { tone: "down" }) })}
                      >
                        <IconPlayerPlay size={13} /> Evaluate
                      </Button>
                      <Button
                        size="sm"
                        variant="ghost"
                        onClick={() => update.mutate({ id: r.id, body: { enabled: !r.enabled } })}
                      >
                        {r.enabled ? "Disable" : "Enable"}
                      </Button>
                      <Button
                        size="icon-sm"
                        variant="ghost"
                        aria-label={`Delete ${r.name}`}
                        className="text-danger-foreground"
                        onClick={async () => {
                          if (await confirm({ title: `Delete ${r.name}?`, action: "Delete", danger: true })) { // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
                            await del.mutateAsync(r.id);
                            toast("Query rule deleted", { tone: "up" });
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
            <DialogTitle>New query rule</DialogTitle>
            <DialogDescription>Queries are validated against the crowsnest search grammar before saving.</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">Name<Input value={name} onChange={(e) => setName(e.target.value)} placeholder="API error burst" /></label>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">Signal
                <Select className={selectClass} value={signal} onChange={(e) => setSignal(e.target.value as "logs" | "traces")}>
                  <option value="logs">Logs</option>
                  <option value="traces">Traces</option>
                </Select>
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">Condition
                <Select className={selectClass} value={condition} onChange={(e) => setCondition(e.target.value as "count_above" | "count_below" | "absence")}>
                  <option value="count_above">Count above</option>
                  <option value="count_below">Count below</option>
                  <option value="absence">Absence (count == 0)</option>
                </Select>
              </label>
            </div>
            <label className="grid gap-1.5 text-[13px] font-medium">Query<Input className="font-mono" value={queryText} onChange={(e) => setQueryText(e.target.value)} placeholder='service:api level:error' /></label>
            <div className="grid gap-3 sm:grid-cols-3">
              {condition !== "absence" && <label className="grid gap-1.5 text-[13px] font-medium">Threshold<Input type="number" value={threshold} onChange={(e) => setThreshold(e.target.value)} /></label>}
              <label className="grid gap-1.5 text-[13px] font-medium">Window (s)<Input type="number" min={60} max={86400} value={windowSeconds} onChange={(e) => setWindowSeconds(e.target.value)} /></label>
              <label className="grid gap-1.5 text-[13px] font-medium">For (s)<Input type="number" min={0} max={86400} value={forSeconds} onChange={(e) => setForSeconds(e.target.value)} /></label>
            </div>
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1.5 text-[13px] font-medium">Severity
                <Select className={selectClass} value={severity} onChange={(e) => setSeverity(e.target.value as "info" | "warn" | "critical")}>
                  <option value="info">Info</option>
                  <option value="warn">Warn</option>
                  <option value="critical">Critical</option>
                </Select>
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">Channel (optional)
                <Select className={selectClass} value={channelId} onChange={(e) => setChannelId(e.target.value)}>
                  <option value="">Default routing rules</option>
                  {(channelsQ.data ?? []).map((c) => <option key={c.id} value={c.id}>{c.name}</option>)}
                </Select>
              </label>
            </div>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setOpen(false)}>Cancel</Button>
            <Button disabled={!name.trim() || create.isPending} onClick={() => void submit()}>Save rule</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </Card>
  );
}

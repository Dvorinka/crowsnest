import { Checkbox } from "@/components/ui/checkbox";
import { Select } from "@/components/ui/select";
import { IconAlertTriangle, IconBell, IconEye, IconPencil, IconPlayerPlay, IconPlus, IconTrash } from "@tabler/icons-react";
import { useState } from "react";
import { Link } from "react-router";

import {
  useAlertRules,
  useAlerts,
  useChannels,
  useCreateAlertRule,
  useDeleteAlertRule,
  useEvaluateAlertRule,
  usePreviewAlertRule,
  useUpdateAlertRule,
  type AlertRecord,
  type AlertRule,
  type AlertRuleInput,
  type AlertRulePreview,
} from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card, Pennant, Seg } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";

const SELECT_CLS =
  "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

type RuleKind = AlertRule["kind"];

const KIND_META: Record<RuleKind, { label: string; exprLabel: string; exprPlaceholder: string; conditionPlaceholder: string; help: string }> = {
  promql: {
    label: "PromQL metric",
    exprLabel: "PromQL expression",
    exprPlaceholder: "sum(rate(http_requests_total[5m]))",
    conditionPlaceholder: "greater_than, less_than, ...",
    help: "Evaluates the PromQL expression over the window and compares the result with the threshold.",
  },
  query: {
    label: "Telemetry query",
    exprLabel: "Query text",
    exprPlaceholder: "service:api level:error",
    conditionPlaceholder: "count_above, count_below, absence",
    help: "Searches logs or traces with the shared crowsnest query grammar.",
  },
  errors: {
    label: "Error issue",
    exprLabel: "Error filter (optional)",
    exprPlaceholder: "service:api level:error",
    conditionPlaceholder: "new_issue, regression, volume, crash_free",
    help: "Watches error issues and event volume for the matching filter.",
  },
  uptime: {
    label: "Uptime check",
    exprLabel: "Check filter (optional)",
    exprPlaceholder: "monitor id, tag, or leave blank for all",
    conditionPlaceholder: "down, degraded, failing_regions",
    help: "Reuses check retries, quorum and two-observation confirmation.",
  },
  domain: {
    label: "Domain and certificate",
    exprLabel: "Domain filter (optional)",
    exprPlaceholder: "example.com or dns, tls, registrar",
    conditionPlaceholder: "expiring, changed, failing",
    help: "Watches domain, DNS, TLS, registrar and expiry intel.",
  },
  product: {
    label: "Product signal",
    exprLabel: "Product metric or filter",
    exprPlaceholder: "conversion, traffic, web_vitals",
    conditionPlaceholder: "drop, regression, ...",
    help: "Watches traffic, conversion and web vitals signals.",
  },
};

const KIND_OPTIONS: RuleKind[] = ["promql", "query", "errors", "uptime", "domain", "product"];
const SEVERITY_OPTIONS: AlertRule["severity"][] = ["info", "warn", "critical"];

type Draft = {
  name: string;
  kind: RuleKind;
  expr: string;
  condition: string;
  threshold: string;
  forSeconds: string;
  windowSeconds: string;
  severity: AlertRule["severity"];
  enabled: boolean;
  channelId: string;
  summary: string;
};

function emptyDraft(): Draft {
  return {
    name: "",
    kind: "promql",
    expr: "",
    condition: "",
    threshold: "0",
    forSeconds: "0",
    windowSeconds: "300",
    severity: "warn",
    enabled: true,
    channelId: "",
    summary: "",
  };
}

function draftFromRule(rule: AlertRule): Draft {
  const summary = typeof rule.annotations?.summary === "string" ? rule.annotations.summary : "";
  return {
    name: rule.name,
    kind: rule.kind,
    expr: rule.expr,
    condition: rule.condition,
    threshold: String(rule.threshold),
    forSeconds: String(rule.forSeconds),
    windowSeconds: String(rule.windowSeconds),
    severity: rule.severity,
    enabled: rule.enabled,
    channelId: rule.channelId ?? "",
    summary,
  };
}

function clampInt(raw: string, min: number, max: number, fallback: number) {
  const value = Number(raw);
  if (!Number.isFinite(value)) return fallback;
  return Math.min(max, Math.max(min, Math.round(value)));
}

function buildInput(draft: Draft, existing: AlertRule | null): AlertRuleInput {
  const annotations: Record<string, unknown> = { ...(existing?.annotations ?? {}) };
  const summary = draft.summary.trim();
  if (summary) annotations.summary = summary;
  else delete annotations.summary;
  return {
    name: draft.name.trim(),
    kind: draft.kind,
    expr: draft.expr.trim(),
    condition: draft.condition.trim(),
    threshold: Number.isFinite(Number(draft.threshold)) ? Number(draft.threshold) : 0,
    forSeconds: clampInt(draft.forSeconds, 0, 86400, 0),
    windowSeconds: clampInt(draft.windowSeconds, 60, 604800, 300),
    severity: draft.severity,
    enabled: draft.enabled,
    channelId: draft.channelId || null,
    labels: existing?.labels ?? {},
    annotations,
  };
}

function fmtStamp(iso: string) {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString("en", { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

function fmtNumber(value: number) {
  if (!Number.isFinite(value)) return "-";
  const abs = Math.abs(value);
  if (abs >= 100) return value.toFixed(0);
  if (abs >= 1) return value.toFixed(2).replace(/\.?0+$/, "");
  if (value === 0) return "0";
  return value.toFixed(3).replace(/\.?0+$/, "");
}

function ruleStateTone(rule: AlertRule): "up" | "warn" | "down" | "off" {
  if (!rule.enabled) return "off";
  if (rule.state === "firing") return "down";
  if (rule.state === "pending") return "warn";
  return "up";
}

function ruleStateLabel(rule: AlertRule) {
  if (!rule.enabled) return "Paused";
  if (rule.state === "firing") return "Firing";
  if (rule.state === "pending") return "Pending";
  return "Inactive";
}

function severityTone(severity: string): "warn" | "down" | "off" {
  if (severity === "critical") return "down";
  if (severity === "warn") return "warn";
  return "off";
}

function PreviewResult({ result }: { result: AlertRulePreview }) {
  const points = result.points ?? [];
  const max = points.reduce((peak, point) => Math.max(peak, Math.abs(point.value)), 0) || 1;
  return (
    <div className="grid gap-3" aria-label="24-hour preview result">
      <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        <div>
          <dt className="sub">Would have fired</dt>
          <dd className="m-0 text-base font-semibold">{result.wouldFireCount}</dd>
        </div>
        <div>
          <dt className="sub">Windows checked</dt>
          <dd className="m-0 text-base font-semibold">{result.windowsChecked}</dd>
        </div>
        <div>
          <dt className="sub">First fire</dt>
          <dd className="m-0 text-[13px] font-medium">{result.firstAt ? fmtStamp(result.firstAt) : "-"}</dd>
        </div>
        <div>
          <dt className="sub">Last fire</dt>
          <dd className="m-0 text-[13px] font-medium">{result.lastAt ? fmtStamp(result.lastAt) : "-"}</dd>
        </div>
      </dl>

      {points.length === 0 ? (
        <p className="sub" style={{ margin: 0 }}>No preview points were returned for this rule over the last 24 hours.</p>
      ) : (
        <>
          <div
            className="flex h-24 items-end gap-px overflow-hidden rounded-lg border border-line bg-raise-2 p-1"
            role="img"
            aria-label={`Preview over 24 hours: ${result.wouldFireCount} would-have-fired windows out of ${result.windowsChecked} checked, ${points.length} points.`}
          >
            {points.map((point, index) => (
              <span
                key={`${point.at}-${index}`}
                className="min-w-[2px] flex-1 rounded-t-[2px]"
                style={{
                  height: `${Math.max(4, Math.round((Math.abs(point.value) / max) * 100))}%`,
                  background: point.wouldFire ? "var(--red)" : "color-mix(in oklab, var(--d1) 55%, var(--raise-3))",
                }}
                title={`${fmtStamp(point.at)}: value ${fmtNumber(point.value)}${point.wouldFire ? " (would fire)" : ""}`}
              />
            ))}
          </div>
          <p className="sub" style={{ margin: 0 }}>
            Each bar is one window; red bars would have fired. Hover a bar or open the preview table for exact values.
          </p>
          <details>
            <summary className="cursor-pointer text-[12px] text-text-3 hover:text-foreground">Preview table ({points.length} points)</summary>
            <div className="tw mt-2 max-h-48 overflow-y-auto rounded-lg border border-line">
              <table className="t">
                <thead>
                  <tr>
                    <th scope="col">Time</th>
                    <th scope="col">Value</th>
                    <th scope="col">Would fire</th>
                  </tr>
                </thead>
                <tbody>
                  {points.map((point, index) => (
                    <tr key={`${point.at}-${index}`}>
                      <td className="mono whitespace-nowrap">{fmtStamp(point.at)}</td>
                      <td className="mono">{fmtNumber(point.value)}</td>
                      <td className={point.wouldFire ? "down" : "dim"}>{point.wouldFire ? "Yes" : "No"}</td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </details>
        </>
      )}
    </div>
  );
}

/** Unified alert rule editor with 24-hour preview and recent alerts. Mounted on the Alerts page. */
export function AlertRulesPanel() {
  const { toast, confirm } = useApp();
  const rulesQ = useAlertRules();
  const channelsQ = useChannels();
  const [alertFilter, setAlertFilter] = useState<"all" | "firing" | "resolved">("all");
  const alertsQ = useAlerts(alertFilter === "all" ? { limit: 50 } : { state: alertFilter, limit: 50 });

  const create = useCreateAlertRule();
  const update = useUpdateAlertRule();
  const del = useDeleteAlertRule();
  const evaluate = useEvaluateAlertRule();
  const preview = usePreviewAlertRule();

  const [open, setOpen] = useState(false);
  const [editing, setEditing] = useState<AlertRule | null>(null);
  const [draft, setDraft] = useState<Draft>(emptyDraft);
  const [previewResult, setPreviewResult] = useState<AlertRulePreview | null>(null);
  const [previewError, setPreviewError] = useState<string | null>(null);

  const rules = rulesQ.data ?? [];
  const channels = channelsQ.data ?? [];
  const alerts = alertsQ.data ?? [];
  const meta = KIND_META[draft.kind];
  const saving = create.isPending || update.isPending;
  const formError = create.error ?? update.error;

  const setField = (patch: Partial<Draft>) => {
    setDraft((prev) => ({ ...prev, ...patch }));
    setPreviewResult(null);
    setPreviewError(null);
    preview.reset();
  };

  const openCreate = () => {
    setEditing(null);
    setDraft(emptyDraft());
    setPreviewResult(null);
    setPreviewError(null);
    create.reset();
    update.reset();
    preview.reset();
    setOpen(true);
  };

  const openEdit = (rule: AlertRule) => {
    setEditing(rule);
    setDraft(draftFromRule(rule));
    setPreviewResult(null);
    setPreviewError(null);
    create.reset();
    update.reset();
    preview.reset();
    setOpen(true);
  };

  const submit = async (event: React.FormEvent) => {
    event.preventDefault();
    if (!draft.name.trim()) return;
    try {
      const body = buildInput(draft, editing);
      if (editing) {
        await update.mutateAsync({ id: editing.id, body });
        toast("Alert rule updated", { tone: "up" });
      } else {
        await create.mutateAsync(body);
        toast("Alert rule created", { tone: "up" });
      }
      setOpen(false);
    } catch (error) {
      toast((error as Error).message, { tone: "down" });
    }
  };

  const runPreview = async () => {
    if (!draft.name.trim()) return;
    setPreviewError(null);
    setPreviewResult(null);
    preview.reset();
    try {
      const result = await preview.mutateAsync(buildInput(draft, editing));
      setPreviewResult(result);
    } catch (error) {
      setPreviewError((error as Error).message);
    }
  };

  const removeRule = async (rule: AlertRule) => {
    const ok = await confirm({ title: `Delete ${rule.name}?`, body: "This removes the rule and its alert history from this project.", action: "Delete", danger: true }); // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
    if (!ok) return;
    del.mutate(rule.id, {
      onSuccess: () => toast("Alert rule deleted"),
      onError: (error) => toast(error.message, { tone: "down" }),
    });
  };

  return (
    <>
      <Card
        title={
          <span className="inline-flex items-center gap-2">
            <IconAlertTriangle size={15} /> Alert rules
          </span>
        }
        sub="One editor for metrics, telemetry queries, errors, uptime, domains and product signals. Preview 24 hours before enabling."
        action={
          <Button size="sm" variant="outline" onClick={openCreate}>
            <IconPlus size={14} /> New rule
          </Button>
        }
        pad={false}
      >
        {rulesQ.isPending || rulesQ.error ? (
          <div style={{ padding: 16 }}>
            <QueryState loading={rulesQ.isPending} error={rulesQ.error}>{null}</QueryState>
          </div>
        ) : rules.length === 0 ? (
          <p className="empty-line">No alert rules yet. Create one, preview what it would have done over the last 24 hours, then enable it.</p>
        ) : (
          <div className="tw">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">Rule</th>
                  <th scope="col">Condition</th>
                  <th scope="col">Severity</th>
                  <th scope="col">State</th>
                  <th scope="col" className="hide-sm">Enabled</th>
                  <th scope="col" className="r">Actions</th>
                </tr>
              </thead>
              <tbody>
                {rules.map((rule) => {
                  const condition = [rule.condition, fmtNumber(rule.threshold)].filter(Boolean).join(" ");
                  return (
                    <tr key={rule.id}>
                      <th scope="row">
                        <span className="cellx" style={{ gap: 8 }}>
                          <Pennant status={ruleStateTone(rule)} size={12} />
                          <span>
                            <b>{rule.name}</b>
                            <span className="sub">
                              {KIND_META[rule.kind].label}
                              {typeof rule.annotations?.summary === "string" && rule.annotations.summary ? ` - ${rule.annotations.summary}` : ""}
                            </span>
                          </span>
                        </span>
                      </th>
                      <td className="mono">
                        <span className="block max-w-[320px] truncate" title={rule.expr}>
                          {rule.expr || "(no expression)"}
                        </span>
                        <span className="sub">
                          {condition || "no condition"}, {rule.windowSeconds}s window, {rule.forSeconds}s for
                        </span>
                      </td>
                      <td>
                        <span className={`pill ${severityTone(rule.severity)}`}>{rule.severity}</span>
                      </td>
                      <td>
                        <span className={`pill ${ruleStateTone(rule)}`}>{ruleStateLabel(rule)}</span>
                        {rule.lastError ? (
                          <span className="sub text-danger-foreground" title={rule.lastError}>
                            {rule.lastError}
                          </span>
                        ) : rule.lastEvalAt ? (
                          <span className="sub">Last eval {fmtStamp(rule.lastEvalAt)}</span>
                        ) : (
                          <span className="sub">Never evaluated</span>
                        )}
                      </td>
                      <td className="hide-sm">
                        <span className={`pill ${rule.enabled ? "up" : "off"}`}>{rule.enabled ? "Enabled" : "Paused"}</span>
                      </td>
                      <td className="r">
                        <div className="inline-flex items-center gap-1">
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={evaluate.isPending}
                            aria-label={`Evaluate ${rule.name} now`}
                            onClick={() =>
                              evaluate.mutate(rule.id, {
                                onSuccess: () => toast("Rule evaluated", { tone: "up" }),
                                onError: (error) => toast(error.message, { tone: "down" }),
                              })
                            }
                          >
                            <IconPlayerPlay size={13} /> Evaluate
                          </Button>
                          <Button size="sm" variant="ghost" aria-label={`Edit ${rule.name}`} onClick={() => openEdit(rule)}>
                            <IconPencil size={13} /> Edit
                          </Button>
                          <Button
                            size="icon-sm"
                            variant="ghost"
                            className="text-danger-foreground"
                            aria-label={`Delete ${rule.name}`}
                            disabled={del.isPending}
                            onClick={() => void removeRule(rule)}
                          >
                            <IconTrash size={14} />
                          </Button>
                        </div>
                      </td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Card
        title={
          <span className="inline-flex items-center gap-2">
            <IconBell size={15} /> Alerts
          </span>
        }
        sub="Recent firing and resolved alerts from the unified alert engine."
        action={
          <Seg
            size="sm"
            label="Alert state filter"
            value={alertFilter}
            onChange={setAlertFilter}
            items={[
              { value: "all", label: "All" },
              { value: "firing", label: "Firing" },
              { value: "resolved", label: "Resolved" },
            ]}
          />
        }
        pad={false}
      >
        {alertsQ.isPending || alertsQ.error ? (
          <div style={{ padding: 16 }}>
            <QueryState loading={alertsQ.isPending} error={alertsQ.error}>{null}</QueryState>
          </div>
        ) : alerts.length === 0 ? (
          <p className="empty-line">
            {alertFilter === "all" ? "No alerts yet." : `No ${alertFilter} alerts.`}
          </p>
        ) : (
          <div className="tw">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">Alert</th>
                  <th scope="col">Severity</th>
                  <th scope="col">State</th>
                  <th scope="col" className="hide-sm">Rule</th>
                  <th scope="col">Fired</th>
                  <th scope="col" className="r">Incident</th>
                </tr>
              </thead>
              <tbody>
                {alerts.map((alert: AlertRecord) => (
                  <tr key={alert.id}>
                    <th scope="row">
                      <span className="cellx" style={{ gap: 8 }}>
                        <Pennant status={alert.state === "firing" ? "down" : "up"} size={12} />
                        <span>
                          <b>{alert.title}</b>
                          {alert.summary && <span className="sub">{alert.summary}</span>}
                        </span>
                      </span>
                    </th>
                    <td>
                      <span className={`pill ${severityTone(alert.severity)}`}>{alert.severity}</span>
                    </td>
                    <td>
                      <span className={`pill ${alert.state === "firing" ? "down" : "up"}`}>{alert.state}</span>
                    </td>
                    <td className="hide-sm">
                      <span>{alert.ruleName ?? alert.ruleId}</span>
                      {typeof alert.value === "number" && <span className="sub mono">value {fmtNumber(alert.value)}</span>}
                    </td>
                    <td className="mono whitespace-nowrap">
                      {fmtStamp(alert.firedAt)}
                      {alert.resolvedAt && <span className="sub">Resolved {fmtStamp(alert.resolvedAt)}</span>}
                    </td>
                    <td className="r">
                      {alert.incidentId ? (
                        <Link to={`/incidents/${alert.incidentId}`}>Open incident</Link>
                      ) : (
                        <span className="sub">-</span>
                      )}
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        )}
      </Card>

      <Modal open={open} onClose={() => setOpen(false)} label={editing ? `Edit alert rule ${editing.name}` : "New alert rule"}>
        <form className="modal-form" style={{ width: "min(620px, calc(100vw - 32px))", maxHeight: "calc(100vh - 32px)", overflowY: "auto" }} onSubmit={submit}>
          <h2>{editing ? `Edit ${editing.name}` : "New alert rule"}</h2>
          <label className="fld">
            <span>Name</span>
            <Input value={draft.name} onChange={(event) => setField({ name: event.target.value })} placeholder="API error rate" required maxLength={120} />
          </label>
          <div className="fld-row">
            <label className="fld">
              <span>Kind</span>
              <Select className={SELECT_CLS} value={draft.kind} onChange={(event) => setField({ kind: event.target.value as RuleKind })}>
                {KIND_OPTIONS.map((kind) => (
                  <option key={kind} value={kind}>
                    {KIND_META[kind].label}
                  </option>
                ))}
              </Select>
            </label>
            <label className="fld">
              <span>Severity</span>
              <Select className={SELECT_CLS} value={draft.severity} onChange={(event) => setField({ severity: event.target.value as AlertRule["severity"] })}>
                {SEVERITY_OPTIONS.map((severity) => (
                  <option key={severity} value={severity}>
                    {severity}
                  </option>
                ))}
              </Select>
            </label>
          </div>
          <p className="sub" style={{ margin: 0 }}>{meta.help}</p>
          <label className="fld">
            <span>{meta.exprLabel}</span>
            <Input
              className="font-mono"
              value={draft.expr}
              onChange={(event) => setField({ expr: event.target.value })}
              placeholder={meta.exprPlaceholder}
            />
          </label>
          <div className="fld-row">
            <label className="fld">
              <span>Condition</span>
              <Input
                className="font-mono"
                value={draft.condition}
                onChange={(event) => setField({ condition: event.target.value })}
                placeholder={meta.conditionPlaceholder}
              />
            </label>
            <label className="fld">
              <span>Threshold</span>
              <Input type="number" step="any" value={draft.threshold} onChange={(event) => setField({ threshold: event.target.value })} />
            </label>
          </div>
          <div className="fld-row">
            <label className="fld">
              <span>For (seconds)</span>
              <Input type="number" min={0} max={86400} value={draft.forSeconds} onChange={(event) => setField({ forSeconds: event.target.value })} />
            </label>
            <label className="fld">
              <span>Window (seconds)</span>
              <Input type="number" min={60} max={604800} value={draft.windowSeconds} onChange={(event) => setField({ windowSeconds: event.target.value })} />
            </label>
          </div>
          <div className="fld-row">
            <label className="fld">
              <span>Channel (optional)</span>
              <Select className={SELECT_CLS} value={draft.channelId} onChange={(event) => setField({ channelId: event.target.value })}>
                <option value="">Default routing rules</option>
                {channels.map((channel) => (
                  <option key={channel.id} value={channel.id}>
                    {channel.name}
                  </option>
                ))}
              </Select>
            </label>
            <label className="flex items-center gap-2 self-end pb-2 text-[13px] font-medium">
              <Checkbox checked={draft.enabled} onCheckedChange={(checked) => setField({ enabled: checked === true })} />
              Enabled
            </label>
          </div>
          <label className="fld">
            <span>Annotation summary (optional)</span>
            <Input value={draft.summary} onChange={(event) => setField({ summary: event.target.value })} placeholder="What this alert means" />
          </label>

          <div className="grid gap-2 rounded-lg border border-line bg-raise-2 p-3">
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" size="sm" variant="outline" disabled={preview.isPending || !draft.name.trim()} onClick={() => void runPreview()}>
                <IconEye size={14} /> {preview.isPending ? "Previewing..." : "Preview 24h"}
              </Button>
              <span className="sub">Runs current form values over the last 24 hours without saving state or firing alerts.</span>
            </div>
            {(previewError || preview.error) && (
              <p role="alert" className="callout down">
                {previewError ?? preview.error?.message}
              </p>
            )}
            {preview.isPending && <p className="sub" style={{ margin: 0 }}>Checking 24 hours of windows...</p>}
            {previewResult && <PreviewResult result={previewResult} />}
          </div>

          {formError && (
            <p role="alert" className="callout down">
              {formError.message}
            </p>
          )}
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setOpen(false)}>
              Cancel
            </Button>
            <Button type="submit" disabled={saving || !draft.name.trim()}>
              {saving ? "Saving..." : editing ? "Save changes" : "Create rule"}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

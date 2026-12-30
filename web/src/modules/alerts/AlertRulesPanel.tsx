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
import { useTranslate } from "@/lib/i18n";

const SELECT_CLS =
  "h-9 w-full rounded-md border border-input bg-transparent px-3 text-sm outline-none focus-visible:border-ring focus-visible:ring-[3px] focus-visible:ring-ring/50 dark:bg-input/30";

type RuleKind = AlertRule["kind"];

const KIND_META: Record<RuleKind, { labelKey: string; exprLabelKey: string; exprPlaceholder: string; exprPlaceholderKey?: string; conditionPlaceholder: string; helpKey: string }> = {
  promql: {
    labelKey: "alerts.kindPromql",
    exprLabelKey: "alerts.exprPromql",
    exprPlaceholder: "sum(rate(http_requests_total[5m]))",
    conditionPlaceholder: "greater_than, less_than, ...",
    helpKey: "alerts.helpPromql",
  },
  query: {
    labelKey: "alerts.kindQuery",
    exprLabelKey: "alerts.exprQuery",
    exprPlaceholder: "service:api level:error",
    conditionPlaceholder: "count_above, count_below, absence",
    helpKey: "alerts.helpQuery",
  },
  errors: {
    labelKey: "alerts.kindErrors",
    exprLabelKey: "alerts.exprErrors",
    exprPlaceholder: "service:api level:error",
    conditionPlaceholder: "new_issue, regression, volume, crash_free",
    helpKey: "alerts.helpErrors",
  },
  uptime: {
    labelKey: "alerts.kindUptime",
    exprLabelKey: "alerts.exprUptime",
    exprPlaceholder: "",
    exprPlaceholderKey: "alerts.placeholderUptime",
    conditionPlaceholder: "down, degraded, failing_regions",
    helpKey: "alerts.helpUptime",
  },
  domain: {
    labelKey: "alerts.kindDomain",
    exprLabelKey: "alerts.exprDomain",
    exprPlaceholder: "",
    exprPlaceholderKey: "alerts.placeholderDomain",
    conditionPlaceholder: "expiring, changed, failing",
    helpKey: "alerts.helpDomain",
  },
  product: {
    labelKey: "alerts.kindProduct",
    exprLabelKey: "alerts.exprProduct",
    exprPlaceholder: "",
    exprPlaceholderKey: "alerts.placeholderProduct",
    conditionPlaceholder: "drop, regression, ...",
    helpKey: "alerts.helpProduct",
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

function fmtStamp(iso: string, locale = "en") {
  const date = new Date(iso);
  if (Number.isNaN(date.getTime())) return iso;
  return date.toLocaleString(locale, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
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

function ruleStateLabel(rule: AlertRule, t: (key: string) => string) {
  if (!rule.enabled) return t("alerts.paused");
  if (rule.state === "firing") return t("alerts.firing");
  if (rule.state === "pending") return t("alerts.pending");
  return t("alerts.inactive");
}

function severityTone(severity: string): "warn" | "down" | "off" {
  if (severity === "critical") return "down";
  if (severity === "warn") return "warn";
  return "off";
}

function severityLabel(severity: string, t: (key: string) => string) {
  if (severity === "info") return t("alerts.severityInfo");
  if (severity === "warn" || severity === "warning") return t("alerts.severityWarn");
  if (severity === "critical") return t("alerts.severityCritical");
  return severity;
}

function PreviewResult({ result }: { result: AlertRulePreview }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const points = result.points ?? [];
  const max = points.reduce((peak, point) => Math.max(peak, Math.abs(point.value)), 0) || 1;
  return (
    <div className="grid gap-3" aria-label={t("alerts.previewLabel")}>
      <dl className="grid grid-cols-2 gap-2 sm:grid-cols-4">
        <div>
          <dt className="sub">{t("alerts.wouldHaveFired")}</dt>
          <dd className="m-0 text-base font-semibold">{result.wouldFireCount}</dd>
        </div>
        <div>
          <dt className="sub">{t("alerts.windowsChecked")}</dt>
          <dd className="m-0 text-base font-semibold">{result.windowsChecked}</dd>
        </div>
        <div>
          <dt className="sub">{t("alerts.firstFire")}</dt>
          <dd className="m-0 text-[13px] font-medium">{result.firstAt ? fmtStamp(result.firstAt, locale) : "-"}</dd>
        </div>
        <div>
          <dt className="sub">{t("alerts.lastFire")}</dt>
          <dd className="m-0 text-[13px] font-medium">{result.lastAt ? fmtStamp(result.lastAt, locale) : "-"}</dd>
        </div>
      </dl>

      {points.length === 0 ? (
        <p className="sub" style={{ margin: 0 }}>{t("alerts.noPreviewPoints")}</p>
      ) : (
        <>
          <div
            className="flex h-24 items-end gap-px overflow-hidden rounded-lg border border-line bg-raise-2 p-1"
            role="img"
            aria-label={t("alerts.previewAria", { fire: result.wouldFireCount, checked: result.windowsChecked, points: points.length })}
          >
            {points.map((point, index) => (
              <span
                key={`${point.at}-${index}`}
                className="min-w-[2px] flex-1 rounded-t-[2px]"
                style={{
                  height: `${Math.max(4, Math.round((Math.abs(point.value) / max) * 100))}%`,
                  background: point.wouldFire ? "var(--red)" : "color-mix(in oklab, var(--d1) 55%, var(--raise-3))",
                }}
                title={point.wouldFire
                  ? t("alerts.pointTitleFire", { time: fmtStamp(point.at, locale), value: fmtNumber(point.value) })
                  : t("alerts.pointTitle", { time: fmtStamp(point.at, locale), value: fmtNumber(point.value) })}
              />
            ))}
          </div>
          <p className="sub" style={{ margin: 0 }}>
            {t("alerts.previewBarsNote")}
          </p>
          <details>
            <summary className="cursor-pointer text-[12px] text-text-3 hover:text-foreground">{t("alerts.previewTable", { count: points.length })}</summary>
            <div className="tw mt-2 max-h-48 overflow-y-auto rounded-lg border border-line">
              <table className="t">
                <thead>
                  <tr>
                    <th scope="col">{t("alerts.colTime")}</th>
                    <th scope="col">{t("alerts.colValue")}</th>
                    <th scope="col">{t("alerts.colWouldFire")}</th>
                  </tr>
                </thead>
                <tbody>
                  {points.map((point, index) => (
                    <tr key={`${point.at}-${index}`}>
                      <td className="mono whitespace-nowrap">{fmtStamp(point.at, locale)}</td>
                      <td className="mono">{fmtNumber(point.value)}</td>
                      <td className={point.wouldFire ? "down" : "dim"}>{point.wouldFire ? t("common.yes") : t("common.no")}</td>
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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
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
        toast(t("alerts.ruleUpdated"), { tone: "up" });
      } else {
        await create.mutateAsync(body);
        toast(t("alerts.ruleCreated"), { tone: "up" });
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
    const ok = await confirm({ title: t("alerts.deleteNamed", { name: rule.name }), body: t("alerts.deleteRuleBody"), action: t("common.delete"), danger: true }); // design-ok(browser-dialog): useApp().confirm opens the Pennant Dialog.
    if (!ok) return;
    del.mutate(rule.id, {
      onSuccess: () => toast(t("alerts.ruleDeleted")),
      onError: (error) => toast(error.message, { tone: "down" }),
    });
  };

  return (
    <>
      <Card
        title={
          <span className="inline-flex items-center gap-2">
            <IconAlertTriangle size={15} /> {t("alerts.rulesTitle")}
          </span>
        }
        sub={t("alerts.rulesSub")}
        action={
          <Button size="sm" variant="outline" onClick={openCreate}>
            <IconPlus size={14} /> {t("alerts.newRule")}
          </Button>
        }
        pad={false}
      >
        {rulesQ.isPending || rulesQ.error ? (
          <div style={{ padding: 16 }}>
            <QueryState loading={rulesQ.isPending} error={rulesQ.error}>{null}</QueryState>
          </div>
        ) : rules.length === 0 ? (
          <p className="empty-line">{t("alerts.rulesEmpty")}</p>
        ) : (
          <div className="tw">
            <table className="t rules-table">
              <thead>
                <tr>
                  <th scope="col">{t("alerts.colRule")}</th>
                  <th scope="col">{t("alerts.colCondition")}</th>
                  <th scope="col">{t("alerts.colSeverity")}</th>
                  <th scope="col">{t("alerts.colState")}</th>
                  <th scope="col" className="hide-sm">{t("alerts.colEnabled")}</th>
                  <th scope="col" className="r">{t("alerts.colActions")}</th>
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
                          <span className="rules-name">
                            <b>{rule.name}</b>
                            <span className="sub">
                              {t(KIND_META[rule.kind].labelKey)}
                              {typeof rule.annotations?.summary === "string" && rule.annotations.summary ? ` - ${rule.annotations.summary}` : ""}
                            </span>
                          </span>
                        </span>
                      </th>
                      <td className="mono">
                        <span className="block max-w-[320px] truncate" title={rule.expr}>
                          {rule.expr || t("alerts.noExpression")}
                        </span>
                        <span className="sub">
                          {condition || t("alerts.noCondition")}, {t("alerts.windowFor", { window: rule.windowSeconds, for: rule.forSeconds })}
                        </span>
                      </td>
                      <td>
                        <span className={`pill ${severityTone(rule.severity)}`}>{severityLabel(rule.severity, t)}</span>
                      </td>
                      <td>
                        <span className={`pill ${ruleStateTone(rule)}`}>{ruleStateLabel(rule, t)}</span>
                        {rule.lastError ? (
                          <span className="sub text-danger-foreground" title={rule.lastError}>
                            {rule.lastError}
                          </span>
                        ) : rule.lastEvalAt ? (
                          <span className="sub">{t("alerts.lastEval", { time: fmtStamp(rule.lastEvalAt, locale) })}</span>
                        ) : (
                          <span className="sub">{t("alerts.neverEvaluated")}</span>
                        )}
                      </td>
                      <td className="hide-sm">
                        <span className={`pill ${rule.enabled ? "up" : "off"}`}>{rule.enabled ? t("common.enabled") : t("alerts.paused")}</span>
                      </td>
                      <td className="r">
                        <div className="inline-flex items-center gap-1">
                          <Button
                            size="sm"
                            variant="ghost"
                            disabled={evaluate.isPending}
                            aria-label={t("alerts.evaluateNow", { name: rule.name })}
                            onClick={() =>
                              evaluate.mutate(rule.id, {
                                onSuccess: () => toast(t("alerts.ruleEvaluated"), { tone: "up" }),
                                onError: (error) => toast(error.message, { tone: "down" }),
                              })
                            }
                          >
                            <IconPlayerPlay size={13} /> {t("alerts.evaluate")}
                          </Button>
                          <Button size="sm" variant="ghost" aria-label={t("alerts.editNamed", { name: rule.name })} onClick={() => openEdit(rule)}>
                            <IconPencil size={13} /> {t("common.edit")}
                          </Button>
                          <Button
                            size="icon-sm"
                            variant="ghost"
                            className="text-danger-foreground"
                            aria-label={t("alerts.deleteNamed", { name: rule.name })}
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
            <IconBell size={15} /> {t("alerts.alertsTitle")}
          </span>
        }
        sub={t("alerts.alertsSub")}
        action={
          <Seg
            size="sm"
            label={t("alerts.alertStateFilter")}
            value={alertFilter}
            onChange={setAlertFilter}
            items={[
              { value: "all", label: t("alerts.all") },
              { value: "firing", label: t("alerts.firing") },
              { value: "resolved", label: t("alerts.resolvedLabel") },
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
            {alertFilter === "all" ? t("alerts.noAlerts") : t("alerts.noFilteredAlerts", { state: alertFilter })}
          </p>
        ) : (
          <div className="tw">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("alerts.colAlert")}</th>
                  <th scope="col">{t("alerts.colSeverity")}</th>
                  <th scope="col">{t("alerts.colState")}</th>
                  <th scope="col" className="hide-sm">{t("alerts.colRule")}</th>
                  <th scope="col">{t("alerts.colFired")}</th>
                  <th scope="col" className="r">{t("alerts.colIncident")}</th>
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
                      <span className={`pill ${severityTone(alert.severity)}`}>{severityLabel(alert.severity, t)}</span>
                    </td>
                    <td>
                      <span className={`pill ${alert.state === "firing" ? "down" : "up"}`}>{alert.state === "firing" ? t("alerts.firing") : t("alerts.resolvedLabel")}</span>
                    </td>
                    <td className="hide-sm">
                      <span>{alert.ruleName ?? alert.ruleId}</span>
                      {typeof alert.value === "number" && <span className="sub mono">{t("alerts.value", { value: fmtNumber(alert.value) })}</span>}
                    </td>
                    <td className="mono whitespace-nowrap">
                      {fmtStamp(alert.firedAt, locale)}
                      {alert.resolvedAt && <span className="sub">{t("alerts.resolvedAt", { time: fmtStamp(alert.resolvedAt, locale) })}</span>}
                    </td>
                    <td className="r">
                      {alert.incidentId ? (
                        <Link to={`/incidents/${alert.incidentId}`}>{t("alerts.openIncident")}</Link>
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

      <Modal open={open} onClose={() => setOpen(false)} label={editing ? t("alerts.editAlertRule", { name: editing.name }) : t("alerts.newAlertRule")}>
        <form className="modal-form" style={{ width: "min(620px, calc(100vw - 32px))", maxHeight: "calc(100vh - 32px)", overflowY: "auto" }} onSubmit={submit}>
          <h2>{editing ? t("alerts.editNamed", { name: editing.name }) : t("alerts.newAlertRule")}</h2>
          <label className="fld">
            <span>{t("alerts.name")}</span>
            <Input value={draft.name} onChange={(event) => setField({ name: event.target.value })} placeholder={t("alerts.namePlaceholder")} required maxLength={120} />
          </label>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.kind")}</span>
              <Select className={SELECT_CLS} value={draft.kind} onChange={(event) => setField({ kind: event.target.value as RuleKind })}>
                {KIND_OPTIONS.map((kind) => (
                  <option key={kind} value={kind}>
                    {t(KIND_META[kind].labelKey)}
                  </option>
                ))}
              </Select>
            </label>
            <label className="fld">
              <span>{t("alerts.severity")}</span>
              <Select className={SELECT_CLS} value={draft.severity} onChange={(event) => setField({ severity: event.target.value as AlertRule["severity"] })}>
                {SEVERITY_OPTIONS.map((severity) => (
                  <option key={severity} value={severity}>
                    {severityLabel(severity, t)}
                  </option>
                ))}
              </Select>
            </label>
          </div>
          <p className="sub" style={{ margin: 0 }}>{t(meta.helpKey)}</p>
          <label className="fld">
            <span>{t(meta.exprLabelKey)}</span>
            <Input
              className="font-mono"
              value={draft.expr}
              onChange={(event) => setField({ expr: event.target.value })}
              placeholder={meta.exprPlaceholderKey ? t(meta.exprPlaceholderKey) : meta.exprPlaceholder}
            />
          </label>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.condition")}</span>
              <Input
                className="font-mono"
                value={draft.condition}
                onChange={(event) => setField({ condition: event.target.value })}
                placeholder={meta.conditionPlaceholder}
              />
            </label>
            <label className="fld">
              <span>{t("alerts.threshold")}</span>
              <Input type="number" step="any" value={draft.threshold} onChange={(event) => setField({ threshold: event.target.value })} />
            </label>
          </div>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.forSeconds")}</span>
              <Input type="number" min={0} max={86400} value={draft.forSeconds} onChange={(event) => setField({ forSeconds: event.target.value })} />
            </label>
            <label className="fld">
              <span>{t("alerts.windowSeconds")}</span>
              <Input type="number" min={60} max={604800} value={draft.windowSeconds} onChange={(event) => setField({ windowSeconds: event.target.value })} />
            </label>
          </div>
          <div className="fld-row">
            <label className="fld">
              <span>{t("alerts.channelOptional")}</span>
              <Select className={SELECT_CLS} value={draft.channelId} onChange={(event) => setField({ channelId: event.target.value })}>
                <option value="">{t("alerts.defaultRouting")}</option>
                {channels.map((channel) => (
                  <option key={channel.id} value={channel.id}>
                    {channel.name}
                  </option>
                ))}
              </Select>
            </label>
            <label className="flex items-center gap-2 self-end pb-2 text-[13px] font-medium">
              <Checkbox checked={draft.enabled} onCheckedChange={(checked) => setField({ enabled: checked === true })} />
              {t("common.enabled")}
            </label>
          </div>
          <label className="fld">
            <span>{t("alerts.annotationSummary")}</span>
            <Input value={draft.summary} onChange={(event) => setField({ summary: event.target.value })} placeholder={t("alerts.annotationPlaceholder")} />
          </label>

          <div className="grid gap-2 rounded-lg border border-line bg-raise-2 p-3">
            <div className="flex flex-wrap items-center gap-2">
              <Button type="button" size="sm" variant="outline" disabled={preview.isPending || !draft.name.trim()} onClick={() => void runPreview()}>
                <IconEye size={14} /> {preview.isPending ? t("alerts.previewing") : t("alerts.preview24h")}
              </Button>
              <span className="sub">{t("alerts.previewNote")}</span>
            </div>
            {(previewError || preview.error) && (
              <p role="alert" className="callout down">
                {previewError ?? preview.error?.message}
              </p>
            )}
            {preview.isPending && <p className="sub" style={{ margin: 0 }}>{t("alerts.previewChecking")}</p>}
            {previewResult && <PreviewResult result={previewResult} />}
          </div>

          {formError && (
            <p role="alert" className="callout down">
              {formError.message}
            </p>
          )}
          <div className="modal-actions">
            <Button type="button" variant="outline" onClick={() => setOpen(false)}>
              {t("common.cancel")}
            </Button>
            <Button type="submit" disabled={saving || !draft.name.trim()}>
              {saving ? t("common.saving") : editing ? t("settings.saveChanges") : t("alerts.createRule")}
            </Button>
          </div>
        </form>
      </Modal>
    </>
  );
}

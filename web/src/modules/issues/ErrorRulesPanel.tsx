import { Checkbox } from "@/components/ui/checkbox";
import { Select } from "@/components/ui/select";
import { IconPencil, IconPlus, IconTrash } from "@tabler/icons-react";
import { useState, type FormEvent } from "react";

import {
  useChannels,
  useCreateErrorRule,
  useDeleteErrorRule,
  useErrorRules,
  useUpdateErrorRule,
  type ErrorRule,
} from "@/api/hooks";
import { Card, Pennant } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import {
  buildErrorRuleInput,
  errorRuleKindLabel,
  errorRuleSummary,
  errorRuleTone,
  formatWhen,
  sanitizeText,
} from "@/lib/issues-helpers";

const RULE_KINDS = [
  { value: "new_issue", labelKey: "issues.ruleNewIssue" },
  { value: "regression", labelKey: "issues.ruleRegression" },
  { value: "frequency", labelKey: "issues.ruleFrequency" },
  { value: "crash_free", labelKey: "issues.ruleCrashFree" },
];

const RULE_SEVERITIES = ["info", "warning", "critical"];

export function ErrorRulesPanel() {
  const app = useApp();
  const { toast } = app;
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const severityLabel = (s: string) => (s === "info" ? t("issues.levelInfo") : s === "warning" ? t("issues.levelWarning") : s === "critical" ? t("issues.levelCritical") : s);
  const rulesQuery = useErrorRules();
  const channelsQuery = useChannels();
  const createRule = useCreateErrorRule();
  const updateRule = useUpdateErrorRule();
  const deleteRule = useDeleteErrorRule();

  const [formOpen, setFormOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [kind, setKind] = useState("new_issue");
  const [severity, setSeverity] = useState("warning");
  const [threshold, setThreshold] = useState("");
  const [windowMinutes, setWindowMinutes] = useState("60");
  const [channelId, setChannelId] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [formError, setFormError] = useState("");

  const rules = rulesQuery.data ?? [];
  const channels = channelsQuery.data ?? [];
  const channelName = (id?: string | null) => {
    if (!id) return t("issues.routingRules");
    const ch = channels.find((c) => c.id === id);
    return ch ? `${ch.name} (${ch.kind})` : id;
  };

  const openCreate = () => {
    setEditingId(null);
    setName("");
    setKind("new_issue");
    setSeverity("warning");
    setThreshold("");
    setWindowMinutes("60");
    setChannelId("");
    setEnabled(true);
    setFormError("");
    setFormOpen(true);
  };

  const openEdit = (rule: ErrorRule) => {
    setEditingId(rule.id);
    setName(rule.name);
    setKind(rule.kind);
    setSeverity(rule.severity);
    setThreshold(rule.threshold ? String(rule.threshold) : "");
    setWindowMinutes(String(rule.windowMinutes));
    setChannelId(rule.channelId ?? "");
    setEnabled(rule.enabled);
    setFormError("");
    setFormOpen(true);
  };

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const built = buildErrorRuleInput({ name, kind, enabled, severity, threshold, windowMinutes, channelId }, t);
    if (!built.input) {
      setFormError(built.error ?? t("issues.checkFields"));
      return;
    }
    try {
      if (editingId) {
        const input = built.input;
        await updateRule.mutateAsync({
          id: editingId,
          body: {
            name: input.name,
            kind: input.kind,
            enabled: input.enabled,
            severity: input.severity,
            threshold: input.threshold,
            windowMinutes: input.windowMinutes,
            clearChannel: !input.channelId,
            ...(input.channelId ? { channelId: input.channelId } : {}),
          },
        });
        toast(t("issues.ruleSaved"), { tone: "up" });
      } else {
        await createRule.mutateAsync({
          name: built.input.name,
          kind: built.input.kind,
          enabled: built.input.enabled,
          severity: built.input.severity,
          threshold: built.input.threshold,
          windowMinutes: built.input.windowMinutes,
          channelId: built.input.channelId ?? null,
        });
        toast(t("issues.ruleCreated"), { tone: "up" });
      }
      setFormOpen(false);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : t("issues.saveRuleError"));
    }
  };

  const onDelete = async (rule: ErrorRule) => {
    if (!(await app.confirm({ title: t("issues.deleteNamed", { name: rule.name }), body: t("issues.deleteRuleBody"), action: t("common.delete"), danger: true }))) return;
    deleteRule.mutate(rule.id, {
      onSuccess: () => toast(t("issues.ruleDeleted"), { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : t("issues.deleteRuleError"), { tone: "down" }),
    });
  };

  return (
    <Card
      title={t("issues.errorRulesTitle")}
      sub={t("issues.errorRulesSub")}
      action={
        <button type="button" className="btn pri sm" onClick={openCreate}>
          <IconPlus size={14} />
          {t("issues.newRule")}
        </button>
      }
      pad={false}
    >
      {rulesQuery.isPending ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>{t("issues.loadingRules")}</p>
      ) : rulesQuery.error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {rulesQuery.error instanceof Error ? rulesQuery.error.message : t("issues.loadRulesError")}
        </div>
      ) : rules.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>
          {t("issues.noRules")}
        </p>
      ) : (
        <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
          {rules.map((rule) => (
            <li key={rule.id} style={{ padding: "12px 16px", borderTop: "1px solid var(--line)", display: "grid", gap: 6 }}>
              <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                <Pennant status={errorRuleTone(rule)} size={12} />
                <span style={{ fontWeight: 550 }}>{sanitizeText(rule.name, 120)}</span>
                <span className="pill">{errorRuleKindLabel(rule.kind, t)}</span>
                <span className={`pill ${rule.severity === "critical" ? "down" : rule.severity === "warning" ? "warn" : ""}`}>
                  {severityLabel(rule.severity)}
                </span>
                {rule.state === "firing" && <span className="pill down">{t("issues.firingLabel")}</span>}
                {!rule.enabled && <span className="pill">{t("issues.pausedLabel")}</span>}
                <span className="sub">{t("issues.viaChannel", { channel: sanitizeText(channelName(rule.channelId), 80) })}</span>
                {rule.lastFiredAt && <span className="sub">{t("issues.lastFired", { when: formatWhen(rule.lastFiredAt, Date.now(), t, locale) })}</span>}
                <span style={{ flex: 1 }} />
                <button type="button" className="btn sm ghost" onClick={() => openEdit(rule)} aria-label={t("issues.editNamed", { name: rule.name })}>
                  <IconPencil size={13} />
                  {t("common.edit")}
                </button>
                <button
                  type="button"
                  className="btn sm ghost"
                  disabled={updateRule.isPending}
                  onClick={() => updateRule.mutate({ id: rule.id, body: { enabled: !rule.enabled } }, {
                    onSuccess: () => toast(rule.enabled ? t("issues.rulePaused") : t("issues.ruleResumed"), { tone: "up" }),
                    onError: (err) => toast(err instanceof Error ? err.message : t("issues.ruleUpdateError"), { tone: "down" }),
                  })}
                >
                  {rule.enabled ? t("monitors.pause") : t("monitors.resume")}
                </button>
                <button type="button" className="btn sm ghost" style={{ color: "var(--red)" }} disabled={deleteRule.isPending} onClick={() => void onDelete(rule)} aria-label={t("issues.deleteNamed", { name: rule.name })}>
                  <IconTrash size={13} />
                  {t("common.delete")}
                </button>
              </div>
              <span className="sub">{errorRuleSummary(rule, t)}</span>
            </li>
          ))}
        </ul>
      )}

      <Modal
        open={formOpen}
        onClose={() => setFormOpen(false)}
        label={editingId ? t("issues.editRule") : t("issues.newErrorRule")}
        className="add-host"
      >
        <form onSubmit={(e) => void onSubmit(e)} style={{ padding: 22, display: "grid", gap: 12 }}>
          <div>
            <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>
              {editingId ? t("issues.editRule") : t("issues.newErrorRule")}
            </h2>
            <p className="dim" style={{ margin: 0 }}>
              {t("issues.ruleFormDesc")}
            </p>
          </div>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{t("alerts.name")}</span>
            <span className="input">
              <input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} placeholder={t("issues.ruleNamePlaceholder")} aria-label={t("issues.ruleNameAria")} />
            </span>
          </label>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(160px, 1fr))", gap: 12 }}>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>{t("common.kind")}</span>
              <Select className="mq-select" value={kind} onChange={(e) => setKind(e.target.value)} aria-label={t("issues.ruleKindAria")}>
                {RULE_KINDS.map((k) => (
                  <option key={k.value} value={k.value}>{t(k.labelKey)}</option>
                ))}
              </Select>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>{t("alerts.severity")}</span>
              <Select className="mq-select" value={severity} onChange={(e) => setSeverity(e.target.value)} aria-label={t("alerts.severity")}>
                {RULE_SEVERITIES.map((s) => (
                  <option key={s} value={s}>{severityLabel(s)}</option>
                ))}
              </Select>
            </label>
          </div>
          {(kind === "frequency" || kind === "crash_free") && (
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))", gap: 12 }}>
              <label className="grid gap-1.5 text-[13px] font-medium">
                <span>{kind === "frequency" ? t("issues.eventsThreshold") : t("issues.crashFreeBelow")}</span>
                <span className="input">
                  <input
                    type="number"
                    min={kind === "frequency" ? 1 : 0}
                    max={kind === "crash_free" ? 100 : undefined}
                    step={kind === "crash_free" ? "0.1" : "1"}
                    value={threshold}
                    onChange={(e) => setThreshold(e.target.value)}
                    placeholder={kind === "frequency" ? "10" : "95"}
                    aria-label={kind === "frequency" ? t("issues.eventsThreshold") : t("issues.crashFreeThresholdAria")}
                  />
                </span>
              </label>
              {kind === "frequency" && (
                <label className="grid gap-1.5 text-[13px] font-medium">
                  <span>{t("issues.windowMinutes")}</span>
                  <span className="input">
                    <input
                      type="number"
                      min={1}
                      max={1440}
                      value={windowMinutes}
                      onChange={(e) => setWindowMinutes(e.target.value)}
                      aria-label={t("issues.windowMinutesAria")}
                    />
                  </span>
                </label>
              )}
            </div>
          )}
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{t("issues.channelOptional")}</span>
            <Select className="mq-select" value={channelId} onChange={(e) => setChannelId(e.target.value)} aria-label={t("issues.notificationChannel")}>
              <option value="">{t("issues.routeThroughRules")}</option>
              {channels.map((ch) => (
                <option key={ch.id} value={ch.id}>{ch.name} ({ch.kind})</option>
              ))}
            </Select>
          </label>
          <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
            <Checkbox checked={enabled} onCheckedChange={(checked) => setEnabled(checked === true)} aria-label={t("issues.ruleEnabledAria")} />
            {t("common.enabled")}
          </label>
          {formError && <p role="alert" className="callout down" style={{ margin: 0 }}>{formError}</p>}
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
            <button type="button" className="btn ghost" onClick={() => setFormOpen(false)}>{t("common.cancel")}</button>
            <button type="submit" className="btn pri" disabled={createRule.isPending || updateRule.isPending}>
              {createRule.isPending || updateRule.isPending ? t("common.saving") : editingId ? t("settings.saveRule") : t("alerts.createRule")}
            </button>
          </div>
        </form>
      </Modal>
    </Card>
  );
}

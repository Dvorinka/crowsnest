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
import {
  buildErrorRuleInput,
  errorRuleKindLabel,
  errorRuleSummary,
  errorRuleTone,
  formatWhen,
  sanitizeText,
} from "@/lib/issues-helpers";

const RULE_KINDS = [
  { value: "new_issue", label: "New issue" },
  { value: "regression", label: "Regression" },
  { value: "frequency", label: "Frequency" },
  { value: "crash_free", label: "Crash-free rate" },
];

const RULE_SEVERITIES = ["info", "warning", "critical"];

export function ErrorRulesPanel() {
  const app = useApp();
  const { toast } = app;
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
    if (!id) return "routing rules";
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
    const built = buildErrorRuleInput({ name, kind, enabled, severity, threshold, windowMinutes, channelId });
    if (!built.input) {
      setFormError(built.error ?? "Check the rule fields.");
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
        toast("Error rule saved.", { tone: "up" });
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
        toast("Error rule created.", { tone: "up" });
      }
      setFormOpen(false);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Could not save the error rule.");
    }
  };

  const onDelete = async (rule: ErrorRule) => {
    if (!(await app.confirm({ title: `Delete ${rule.name}?`, body: "The rule stops evaluating and no further notifications are sent.", action: "Delete", danger: true }))) return;
    deleteRule.mutate(rule.id, {
      onSuccess: () => toast("Error rule deleted.", { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : "Could not delete the rule.", { tone: "down" }),
    });
  };

  return (
    <Card
      title="Error rules"
      sub="Notify on new issues, regressions, event frequency or crash-free rate. Rules route through notification channels."
      action={
        <button type="button" className="btn pri sm" onClick={openCreate}>
          <IconPlus size={14} />
          New rule
        </button>
      }
      pad={false}
    >
      {rulesQuery.isPending ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>Loading rules...</p>
      ) : rulesQuery.error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {rulesQuery.error instanceof Error ? rulesQuery.error.message : "Could not load error rules."}
        </div>
      ) : rules.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>
          No error rules yet. Add a rule to be notified when issues need attention.
        </p>
      ) : (
        <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
          {rules.map((rule) => (
            <li key={rule.id} style={{ padding: "12px 16px", borderTop: "1px solid var(--line)", display: "grid", gap: 6 }}>
              <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                <Pennant status={errorRuleTone(rule)} size={12} />
                <span style={{ fontWeight: 550 }}>{sanitizeText(rule.name, 120)}</span>
                <span className="pill">{errorRuleKindLabel(rule.kind)}</span>
                <span className={`pill ${rule.severity === "critical" ? "down" : rule.severity === "warning" ? "warn" : ""}`}>
                  {rule.severity}
                </span>
                {rule.state === "firing" && <span className="pill down">firing</span>}
                {!rule.enabled && <span className="pill">paused</span>}
                <span className="sub">via {sanitizeText(channelName(rule.channelId), 80)}</span>
                {rule.lastFiredAt && <span className="sub">last fired {formatWhen(rule.lastFiredAt, Date.now())}</span>}
                <span style={{ flex: 1 }} />
                <button type="button" className="btn sm ghost" onClick={() => openEdit(rule)} aria-label={`Edit ${rule.name}`}>
                  <IconPencil size={13} />
                  Edit
                </button>
                <button
                  type="button"
                  className="btn sm ghost"
                  disabled={updateRule.isPending}
                  onClick={() => updateRule.mutate({ id: rule.id, body: { enabled: !rule.enabled } }, {
                    onSuccess: () => toast(rule.enabled ? "Rule paused." : "Rule resumed.", { tone: "up" }),
                    onError: (err) => toast(err instanceof Error ? err.message : "Could not update the rule.", { tone: "down" }),
                  })}
                >
                  {rule.enabled ? "Pause" : "Resume"}
                </button>
                <button type="button" className="btn sm ghost" style={{ color: "var(--red)" }} disabled={deleteRule.isPending} onClick={() => void onDelete(rule)} aria-label={`Delete ${rule.name}`}>
                  <IconTrash size={13} />
                  Delete
                </button>
              </div>
              <span className="sub">{errorRuleSummary(rule)}</span>
            </li>
          ))}
        </ul>
      )}

      <Modal
        open={formOpen}
        onClose={() => setFormOpen(false)}
        label={editingId ? "Edit error rule" : "New error rule"}
        className="add-host"
      >
        <form onSubmit={(e) => void onSubmit(e)} style={{ padding: 22, display: "grid", gap: 12 }}>
          <div>
            <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>
              {editingId ? "Edit error rule" : "New error rule"}
            </h2>
            <p className="dim" style={{ margin: 0 }}>
              Rules evaluate as errors arrive and route through notification channels.
            </p>
          </div>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Name</span>
            <span className="input">
              <input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} placeholder="Checkout errors spike" aria-label="Rule name" />
            </span>
          </label>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(160px, 1fr))", gap: 12 }}>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Kind</span>
              <Select className="mq-select" value={kind} onChange={(e) => setKind(e.target.value)} aria-label="Rule kind">
                {RULE_KINDS.map((k) => (
                  <option key={k.value} value={k.value}>{k.label}</option>
                ))}
              </Select>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Severity</span>
              <Select className="mq-select" value={severity} onChange={(e) => setSeverity(e.target.value)} aria-label="Rule severity">
                {RULE_SEVERITIES.map((s) => (
                  <option key={s} value={s}>{s}</option>
                ))}
              </Select>
            </label>
          </div>
          {(kind === "frequency" || kind === "crash_free") && (
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))", gap: 12 }}>
              <label className="grid gap-1.5 text-[13px] font-medium">
                <span>{kind === "frequency" ? "Events threshold" : "Crash-free below (%)"}</span>
                <span className="input">
                  <input
                    type="number"
                    min={kind === "frequency" ? 1 : 0}
                    max={kind === "crash_free" ? 100 : undefined}
                    step={kind === "crash_free" ? "0.1" : "1"}
                    value={threshold}
                    onChange={(e) => setThreshold(e.target.value)}
                    placeholder={kind === "frequency" ? "10" : "95"}
                    aria-label={kind === "frequency" ? "Events threshold" : "Crash-free threshold percent"}
                  />
                </span>
              </label>
              {kind === "frequency" && (
                <label className="grid gap-1.5 text-[13px] font-medium">
                  <span>Window (minutes)</span>
                  <span className="input">
                    <input
                      type="number"
                      min={1}
                      max={1440}
                      value={windowMinutes}
                      onChange={(e) => setWindowMinutes(e.target.value)}
                      aria-label="Window minutes"
                    />
                  </span>
                </label>
              )}
            </div>
          )}
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Channel (optional)</span>
            <Select className="mq-select" value={channelId} onChange={(e) => setChannelId(e.target.value)} aria-label="Notification channel">
              <option value="">Route through notification rules</option>
              {channels.map((ch) => (
                <option key={ch.id} value={ch.id}>{ch.name} ({ch.kind})</option>
              ))}
            </Select>
          </label>
          <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
            <Checkbox checked={enabled} onCheckedChange={(checked) => setEnabled(checked === true)} aria-label="Rule enabled" />
            Enabled
          </label>
          {formError && <p role="alert" className="callout down" style={{ margin: 0 }}>{formError}</p>}
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
            <button type="button" className="btn ghost" onClick={() => setFormOpen(false)}>Cancel</button>
            <button type="submit" className="btn pri" disabled={createRule.isPending || updateRule.isPending}>
              {createRule.isPending || updateRule.isPending ? "Saving..." : editingId ? "Save rule" : "Create rule"}
            </button>
          </div>
        </form>
      </Modal>
    </Card>
  );
}

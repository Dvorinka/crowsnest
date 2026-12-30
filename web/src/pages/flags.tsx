import { useState } from "react";

import {
  useCreateExperiment,
  useCreateFlag,
  useDeleteExperiment,
  useDeleteFlag,
  useExperimentResults,
  useExperiments,
  useFlags,
  useImportFlags,
  useUpdateFlag,
} from "@/api/hooks";
import type { Schema } from "@/api/client";
import { useApp } from "@/components/pennant/state";
import { QueryState } from "@/components/query-state";
import { PageHeader, Section } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { useTranslate } from "@/lib/i18n";

function parsePostHogImport(text: string): Record<string, unknown>[] | null {
  try {
    const parsed: unknown = JSON.parse(text);
    if (Array.isArray(parsed)) return parsed.filter((item): item is Record<string, unknown> => item !== null && typeof item === "object");
    if (parsed && typeof parsed === "object") {
      const obj = parsed as Record<string, unknown>;
      for (const field of ["results", "flags"]) {
        if (Array.isArray(obj[field])) return (obj[field] as unknown[]).filter((item): item is Record<string, unknown> => item !== null && typeof item === "object");
      }
      if (typeof obj.key === "string") return [obj];
    }
  } catch {
    return null;
  }
  return null;
}

type Flag = Schema<"Flag">;
type FlagCondition = Schema<"FlagCondition">;
type FlagVariant = Schema<"FlagVariant">;

const OPERATORS = ["equals", "not_equals", "contains", "not_contains", "regex", "gt", "gte", "lt", "lte", "is_set", "is_not_set"] as const;

type FlagDraft = {
  key: string;
  name: string;
  description: string;
  type: "boolean" | "multivariate";
  enabled: boolean;
  rolloutPercent: number;
  defaultVariant: string;
  variants: FlagVariant[];
  conditions: FlagCondition[];
  environmentsText: string;
};

function draftFromFlag(flag?: Flag): FlagDraft {
  if (!flag) {
    return {
      key: "", name: "", description: "", type: "boolean", enabled: false, rolloutPercent: 0, defaultVariant: "false",
      variants: [], conditions: [], environmentsText: "{}",
    };
  }
  return {
    key: flag.key, name: flag.name, description: flag.description, type: flag.type as FlagDraft["type"],
    enabled: flag.enabled, rolloutPercent: flag.rolloutPercent, defaultVariant: flag.defaultVariant,
    variants: (flag.variants ?? []).map((v) => ({ ...v })),
    conditions: (flag.conditions ?? []).map((c) => ({ ...c })),
    environmentsText: JSON.stringify(flag.environments ?? {}, null, 2),
  };
}

function percentText(value: number) {
  return new Intl.NumberFormat(document.documentElement.lang || "en", { maximumFractionDigits: 2 }).format(value);
}

export function FlagsPage() {
  const { t } = useTranslate();
  const { toast } = useApp();
  const flagsQ = useFlags();
  const experimentsQ = useExperiments();
  const createFlag = useCreateFlag();
  const updateFlag = useUpdateFlag();
  const deleteFlag = useDeleteFlag();
  const createExperiment = useCreateExperiment();
  const deleteExperiment = useDeleteExperiment();
  const importFlags = useImportFlags();
  const [importOpen, setImportOpen] = useState(false);
  const [importText, setImportText] = useState("");
  const [importError, setImportError] = useState("");
  const [importResult, setImportResult] = useState<Schema<"FlagImportResponse"> | null>(null);
  const [editing, setEditing] = useState<Flag | "new" | null>(null);
  const [draft, setDraft] = useState<FlagDraft>(draftFromFlag());
  const [selectedExperiment, setSelectedExperiment] = useState<string | null>(null);
  const resultsQ = useExperimentResults(selectedExperiment);
  const [expName, setExpName] = useState("");
  const [expFlag, setExpFlag] = useState("");
  const [expGoal, setExpGoal] = useState("");
  const [expMin, setExpMin] = useState("30");

  if (flagsQ.isPending || experimentsQ.isPending || flagsQ.error || experimentsQ.error) {
    return (
      <div className="page">
        <PageHeader title={t("flags.title")} description={t("flags.subtitle")} />
        <QueryState loading={flagsQ.isPending || experimentsQ.isPending} error={flagsQ.error ?? experimentsQ.error}>{null}</QueryState>
      </div>
    );
  }
  const flags = flagsQ.data ?? [];
  const experiments = experimentsQ.data ?? [];

  const startNew = () => {
    setEditing("new");
    setDraft(draftFromFlag());
  };
  const startEdit = (flag: Flag) => {
    setEditing(flag);
    setDraft(draftFromFlag(flag));
  };

  const saveFlag = () => {
    let environments: Record<string, never>;
    try {
      environments = JSON.parse(draft.environmentsText || "{}") as Record<string, never>;
      if (environments === null || Array.isArray(environments) || typeof environments !== "object") throw new Error("object required");
    } catch {
      toast(t("flags.envInvalid"), { tone: "down" });
      return;
    }
    const body = {
      key: draft.key.trim(),
      name: draft.name.trim(),
      description: draft.description.trim(),
      type: draft.type,
      enabled: draft.enabled,
      rolloutPercent: Number(draft.rolloutPercent),
      defaultVariant: draft.defaultVariant,
      variants: draft.type === "multivariate" ? draft.variants.map((v) => ({ key: v.key, rolloutPercent: Number(v.rolloutPercent), ...(v.payload !== undefined ? { payload: v.payload } : {}) })) : [],
      conditions: draft.conditions
        .filter((c) => c.property.trim() !== "")
        .map((c) => ({ property: c.property.trim(), operator: c.operator, ...(c.value !== undefined && c.value !== "" ? { value: c.value } : {}), ...(c.groupType ? { groupType: c.groupType } : {}) })),
      environments,
    };
    if (editing === "new") {
      createFlag.mutate(body as Schema<"FlagInput">, {
        onSuccess: () => { toast(t("flags.saved"), { tone: "up" }); setEditing(null); },
        onError: (err) => toast(err.message, { tone: "down" }),
      });
    } else if (editing) {
      updateFlag.mutate({ key: editing.key, body: body as Schema<"FlagPatch"> }, {
        onSuccess: () => { toast(t("flags.saved"), { tone: "up" }); setEditing(null); },
        onError: (err) => toast(err.message, { tone: "down" }),
      });
    }
  };

  const toggleFlag = (flag: Flag) => {
    updateFlag.mutate({ key: flag.key, body: { enabled: !flag.enabled } }, {
      onError: (err) => toast(err.message, { tone: "down" }),
    });
  };

  const removeFlag = (flag: Flag) => {
    deleteFlag.mutate(flag.key, {
      onSuccess: () => toast(t("flags.deleted"), { tone: "up" }),
      onError: (err) => toast(err.message, { tone: "down" }),
    });
  };

  const addExperiment = () => {
    createExperiment.mutate(
      { name: expName.trim(), flagKey: expFlag || flags[0]?.key || "", goalEvent: expGoal.trim(), minSample: Number(expMin) || 30 },
      {
        onSuccess: () => { toast(t("flags.experimentSaved"), { tone: "up" }); setExpName(""); setExpGoal(""); },
        onError: (err) => toast(err.message, { tone: "down" }),
      },
    );
  };

  const updateVariant = (index: number, patch: Partial<FlagVariant>) => {
    setDraft((d) => ({ ...d, variants: d.variants.map((v, i) => (i === index ? { ...v, ...patch } : v)) }));
  };
  const updateCondition = (index: number, patch: Partial<FlagCondition>) => {
    setDraft((d) => ({ ...d, conditions: d.conditions.map((c, i) => (i === index ? { ...c, ...patch } : c)) }));
  };

  const actionLabel = (action: string) => {
    switch (action) {
      case "created": return t("flags.importCreated");
      case "updated": return t("flags.importUpdated");
      case "unchanged": return t("flags.importUnchanged");
      default: return t("flags.importSkipped");
    }
  };

  const runImport = (dryRun: boolean) => {
    const entries = parsePostHogImport(importText);
    if (!entries) {
      setImportError(t("flags.importInvalid"));
      return;
    }
    setImportError("");
    importFlags.mutate({ flags: entries, dryRun }, {
      onSuccess: (data) => {
        setImportResult(data);
        if (!dryRun) toast(t("flags.importDone"), { tone: "up" });
      },
      onError: (err) => {
        setImportError(err.message);
        toast(err.message, { tone: "down" });
      },
    });
  };

  const openImport = () => {
    setImportResult(null);
    setImportError("");
    setImportOpen(true);
  };

  return (
    <div className="page">
      <PageHeader title={t("flags.title")} description={t("flags.subtitle")} />
      <div className="grid gap-4">
        <Section
          title={t("flags.listTitle")}
          description={t("flags.listDesc")}
          actions={
            <div className="flex flex-wrap gap-2">
              <Button size="sm" variant="outline" onClick={openImport} data-testid="flags-import-open">{t("flags.importPosthog")}</Button>
              <Button size="sm" onClick={startNew}>{t("flags.newFlag")}</Button>
            </div>
          }
        >
          {flags.length === 0 ? (
            <p className="text-[13px] text-muted-foreground">{t("flags.empty")}</p>
          ) : (
            <div className="divide-y">
              {flags.map((flag) => (
                <div key={flag.key} className="flex flex-wrap items-center gap-3 py-3 first:pt-0 last:pb-0">
                  <div className="min-w-0 grow">
                    <div className="flex flex-wrap items-center gap-2">
                      <code className="font-mono text-[13px] font-medium">{flag.key}</code>
                      <span className={flag.enabled ? "pill up" : "pill"}>{flag.enabled ? t("flags.on") : t("flags.off")}</span>
                      <span className="pill">{flag.type === "multivariate" ? t("flags.multivariate") : t("flags.boolean")}</span>
                      <span className="pill">{percentText(flag.rolloutPercent)}%</span>
                    </div>
                    {flag.name && <div className="mt-1 text-[13px]">{flag.name}</div>}
                    {flag.description && <div className="text-xs text-muted-foreground">{flag.description}</div>}
                    {flag.type === "multivariate" && (
                      <div className="mt-1 text-xs text-muted-foreground">
                        {t("flags.variants")}: {flag.variants.map((v) => `${v.key} ${percentText(v.rolloutPercent)}%`).join(", ")}
                      </div>
                    )}
                    {flag.conditions.length > 0 && (
                      <div className="mt-1 text-xs text-muted-foreground">
                        {t("flags.conditions")}: {flag.conditions.map((c) => `${c.groupType ? `${c.groupType}.` : ""}${c.property} ${c.operator}${c.value !== undefined && c.value !== "" ? ` ${String(c.value)}` : ""}`).join("; ")}
                      </div>
                    )}
                  </div>
                  <div className="flex items-center gap-2">
                    <label className="flex items-center gap-1.5 text-xs">
                      <Checkbox checked={flag.enabled} onCheckedChange={() => toggleFlag(flag)} aria-label={t("flags.toggleAria", { key: flag.key })} />
                      {t("flags.enabled")}
                    </label>
                    <Button size="sm" variant="ghost" onClick={() => startEdit(flag)}>{t("flags.edit")}</Button>
                    <Button size="sm" variant="ghost" onClick={() => removeFlag(flag)}>{t("flags.delete")}</Button>
                  </div>
                </div>
              ))}
            </div>
          )}
        </Section>

        {editing && (
          <Section
            title={editing === "new" ? t("flags.newFlag") : t("flags.editFlag", { key: editing.key })}
            actions={<Button size="sm" variant="ghost" onClick={() => setEditing(null)}>{t("flags.cancel")}</Button>}
          >
            <div className="grid gap-3 sm:grid-cols-2">
              <label className="grid gap-1 text-xs text-muted-foreground">
                {t("flags.key")}
                <Input value={draft.key} disabled={editing !== "new"} onChange={(e) => setDraft((d) => ({ ...d, key: e.target.value }))} className="font-mono" />
              </label>
              <label className="grid gap-1 text-xs text-muted-foreground">
                {t("flags.name")}
                <Input value={draft.name} onChange={(e) => setDraft((d) => ({ ...d, name: e.target.value }))} />
              </label>
              <label className="grid gap-1 text-xs text-muted-foreground sm:col-span-2">
                {t("flags.description")}
                <Input value={draft.description} onChange={(e) => setDraft((d) => ({ ...d, description: e.target.value }))} />
              </label>
              <label className="grid gap-1 text-xs text-muted-foreground">
                {t("flags.type")}
                <Select value={draft.type} onChange={(e) => setDraft((d) => ({ ...d, type: e.target.value as FlagDraft["type"], variants: e.target.value === "multivariate" && d.variants.length === 0 ? [{ key: "control", rolloutPercent: 50 }, { key: "test", rolloutPercent: 50 }] : d.variants, defaultVariant: e.target.value === "multivariate" ? (d.defaultVariant === "false" ? "control" : d.defaultVariant) : "false" }))}>
                  <option value="boolean">{t("flags.boolean")}</option>
                  <option value="multivariate">{t("flags.multivariate")}</option>
                </Select>
              </label>
              <label className="grid gap-1 text-xs text-muted-foreground">
                {t("flags.rollout")}
                <Input type="number" min={0} max={100} value={draft.rolloutPercent} onChange={(e) => setDraft((d) => ({ ...d, rolloutPercent: Number(e.target.value) }))} />
              </label>
              <label className="flex items-center gap-2 text-[13px]">
                <Checkbox checked={draft.enabled} onCheckedChange={(checked) => setDraft((d) => ({ ...d, enabled: checked === true }))} />
                {t("flags.enabled")}
              </label>
              <label className="grid gap-1 text-xs text-muted-foreground">
                {t("flags.defaultVariant")}
                {draft.type === "multivariate" ? (
                  <Select value={draft.defaultVariant} onChange={(e) => setDraft((d) => ({ ...d, defaultVariant: e.target.value }))}>
                    {draft.variants.map((v) => <option key={v.key} value={v.key}>{v.key}</option>)}
                  </Select>
                ) : (
                  <Select value={draft.defaultVariant} onChange={(e) => setDraft((d) => ({ ...d, defaultVariant: e.target.value }))}>
                    <option value="false">{t("flags.false")}</option>
                    <option value="true">{t("flags.true")}</option>
                  </Select>
                )}
              </label>
            </div>

            {draft.type === "multivariate" && (
              <div className="mt-4">
                <div className="mb-2 flex items-center justify-between">
                  <h3 className="text-[13px] font-medium">{t("flags.variants")}</h3>
                  <Button size="sm" variant="ghost" onClick={() => setDraft((d) => ({ ...d, variants: [...d.variants, { key: "", rolloutPercent: 0 }] }))}>{t("flags.addVariant")}</Button>
                </div>
                <div className="grid gap-2">
                  {draft.variants.map((variant, index) => (
                    <div key={index} className="flex flex-wrap items-center gap-2">
                      <Input aria-label={t("flags.variantKey")} placeholder={t("flags.variantKey")} value={variant.key} onChange={(e) => updateVariant(index, { key: e.target.value })} className="w-40 font-mono" />
                      <Input aria-label={t("flags.variantWeight")} type="number" min={0} max={100} value={variant.rolloutPercent} onChange={(e) => updateVariant(index, { rolloutPercent: Number(e.target.value) })} className="w-24" />
                      <span className="text-xs text-muted-foreground">%</span>
                      <Button size="sm" variant="ghost" onClick={() => setDraft((d) => ({ ...d, variants: d.variants.filter((_, i) => i !== index) }))}>{t("flags.remove")}</Button>
                    </div>
                  ))}
                </div>
              </div>
            )}

            <div className="mt-4">
              <div className="mb-2 flex items-center justify-between">
                <h3 className="text-[13px] font-medium">{t("flags.conditions")}</h3>
                <Button size="sm" variant="ghost" onClick={() => setDraft((d) => ({ ...d, conditions: [...d.conditions, { property: "", operator: "equals" }] }))}>{t("flags.addCondition")}</Button>
              </div>
              <div className="grid gap-2">
                {draft.conditions.map((condition, index) => (
                  <div key={index} className="flex flex-wrap items-center gap-2">
                    <Input aria-label={t("flags.conditionGroup")} placeholder={t("flags.conditionGroup")} value={condition.groupType ?? ""} onChange={(e) => updateCondition(index, { groupType: e.target.value })} className="w-32 font-mono" />
                    <Input aria-label={t("flags.conditionProperty")} placeholder={t("flags.conditionProperty")} value={condition.property} onChange={(e) => updateCondition(index, { property: e.target.value })} className="w-44 font-mono" />
                    <Select aria-label={t("flags.conditionOperator")} value={condition.operator} onChange={(e) => updateCondition(index, { operator: e.target.value as FlagCondition["operator"] })} className="w-40">
                      {OPERATORS.map((op) => <option key={op} value={op}>{op}</option>)}
                    </Select>
                    <Input aria-label={t("flags.conditionValue")} placeholder={t("flags.conditionValue")} value={condition.value === undefined ? "" : String(condition.value)} onChange={(e) => updateCondition(index, { value: e.target.value })} className="w-40" />
                    <Button size="sm" variant="ghost" onClick={() => setDraft((d) => ({ ...d, conditions: d.conditions.filter((_, i) => i !== index) }))}>{t("flags.remove")}</Button>
                  </div>
                ))}
              </div>
            </div>

            <label className="mt-4 grid gap-1 text-xs text-muted-foreground">
              {t("flags.environments")}
              <textarea
                className="min-h-24 rounded-md border bg-background px-3 py-2 font-mono text-xs"
                value={draft.environmentsText}
                onChange={(e) => setDraft((d) => ({ ...d, environmentsText: e.target.value }))}
                aria-label={t("flags.environments")}
              />
            </label>
            <div className="mt-4 flex justify-end gap-2">
              <Button size="sm" variant="ghost" onClick={() => setEditing(null)}>{t("flags.cancel")}</Button>
              <Button size="sm" disabled={createFlag.isPending || updateFlag.isPending || !draft.key.trim()} onClick={saveFlag}>{t("flags.save")}</Button>
            </div>
          </Section>
        )}

        <Section title={t("flags.experimentsTitle")} description={t("flags.experimentsDesc")}>
          <div className="grid gap-3 sm:grid-cols-4">
            <label className="grid gap-1 text-xs text-muted-foreground">
              {t("flags.experimentName")}
              <Input value={expName} onChange={(e) => setExpName(e.target.value)} />
            </label>
            <label className="grid gap-1 text-xs text-muted-foreground">
              {t("flags.experimentFlag")}
              <Select value={expFlag || flags[0]?.key || ""} onChange={(e) => setExpFlag(e.target.value)}>
                {flags.map((f) => <option key={f.key} value={f.key}>{f.key}</option>)}
              </Select>
            </label>
            <label className="grid gap-1 text-xs text-muted-foreground">
              {t("flags.experimentGoal")}
              <Input value={expGoal} placeholder="purchase" onChange={(e) => setExpGoal(e.target.value)} className="font-mono" />
            </label>
            <label className="grid gap-1 text-xs text-muted-foreground">
              {t("flags.experimentMinSample")}
              <Input type="number" min={1} value={expMin} onChange={(e) => setExpMin(e.target.value)} />
            </label>
          </div>
          <div className="mt-3 flex justify-end">
            <Button size="sm" disabled={createExperiment.isPending || !expName.trim() || !expGoal.trim() || flags.length === 0} onClick={addExperiment}>{t("flags.addExperiment")}</Button>
          </div>
          <div className="mt-4 divide-y">
            {experiments.length === 0 && <p className="text-[13px] text-muted-foreground">{t("flags.noExperiments")}</p>}
            {experiments.map((exp) => (
              <div key={exp.id} className="flex flex-wrap items-center gap-3 py-3 first:pt-0 last:pb-0">
                <div className="min-w-0 grow">
                  <div className="text-[13px] font-medium">{exp.name}</div>
                  <div className="text-xs text-muted-foreground">
                    <code className="font-mono">{exp.flagKey}</code> | <code className="font-mono">{exp.goalEvent}</code> | {t("flags.experimentMinSample")}: {exp.minSample}
                  </div>
                </div>
                <Button size="sm" variant="ghost" onClick={() => setSelectedExperiment(exp.id)}>{t("flags.viewResults")}</Button>
                <Button size="sm" variant="ghost" onClick={() => deleteExperiment.mutate(exp.id, { onError: (err) => toast(err.message, { tone: "down" }) })}>{t("flags.delete")}</Button>
              </div>
            ))}
          </div>
          {selectedExperiment && (
            <div className="mt-4 rounded-lg bg-raise-2 p-3">
              {resultsQ.isPending ? (
                <p className="text-xs text-muted-foreground">{t("flags.loadingResults")}</p>
              ) : resultsQ.error ? (
                <p className="text-xs text-danger-foreground">{resultsQ.error.message}</p>
              ) : resultsQ.data ? (
                <div className="grid gap-3">
                  <div className="flex flex-wrap items-center gap-2 text-[13px]">
                    <span className={resultsQ.data.results.verdict === "winner" ? "pill up" : resultsQ.data.results.verdict === "no_winner" ? "pill" : "pill warn"}>
                      {resultsQ.data.results.verdict === "winner"
                        ? t("flags.verdictWinner", { variant: resultsQ.data.results.winner ?? "" })
                        : resultsQ.data.results.verdict === "no_winner"
                          ? t("flags.verdictNoWinner")
                          : t("flags.verdictInconclusive")}
                    </span>
                    <span>{t("flags.bayesFactor", { value: percentText(Number(resultsQ.data.results.bayesFactor.toFixed(2))) })}</span>
                    <span className="text-xs text-muted-foreground">{resultsQ.data.results.method} ({resultsQ.data.results.prior})</span>
                  </div>
                  <div className="overflow-x-auto">
                    <table className="tbl w-full text-[13px]">
                      <thead>
                        <tr>
                          <th>{t("flags.variant")}</th>
                          <th>{t("flags.exposures")}</th>
                          <th>{t("flags.conversions")}</th>
                          <th>{t("flags.conversionRate")}</th>
                          <th>{t("flags.interval")}</th>
                        </tr>
                      </thead>
                      <tbody>
                        {resultsQ.data.results.variants.map((v) => (
                          <tr key={v.key}>
                            <td><code className="font-mono">{v.key}</code></td>
                            <td>{v.exposures}</td>
                            <td>{v.conversions}</td>
                            <td>{percentText(v.conversionRate * 100)}%</td>
                            <td>{percentText(v.intervalLow * 100)}% - {percentText(v.intervalHigh * 100)}%</td>
                          </tr>
                        ))}
                      </tbody>
                    </table>
                  </div>
                  <p className="text-xs text-muted-foreground">{resultsQ.data.results.notes}</p>
                </div>
              ) : null}
            </div>
          )}
        </Section>
      </div>

      <Dialog open={importOpen} onOpenChange={(open) => { setImportOpen(open); if (!open) setImportError(""); }}>
        <DialogContent className="w-[min(44rem,calc(100vw-2rem))]" data-testid="flags-import-dialog">
          <DialogHeader>
            <DialogTitle>{t("flags.importTitle")}</DialogTitle>
            <DialogDescription>{t("flags.importDesc")}</DialogDescription>
          </DialogHeader>
          <label className="grid gap-1 text-xs text-muted-foreground">
            {t("flags.importInputLabel")}
            <textarea
              className="min-h-32 rounded-md border bg-background px-3 py-2 font-mono text-xs"
              value={importText}
              placeholder={t("flags.importPlaceholder")}
              onChange={(e) => setImportText(e.target.value)}
              aria-label={t("flags.importInputLabel")}
            />
          </label>
          {importError && <p role="alert" className="text-[13px] text-danger-foreground">{importError}</p>}
          {importResult ? (
            <div className="grid gap-2">
              <p className="text-[13px] font-medium">
                {importResult.dryRun
                  ? t("flags.importPreviewSummary", {
                      total: String(importResult.total), created: String(importResult.created), updated: String(importResult.updated),
                      unchanged: String(importResult.unchanged), skipped: String(importResult.skipped),
                    })
                  : t("flags.importSummary", {
                      total: String(importResult.total), created: String(importResult.created), updated: String(importResult.updated),
                      unchanged: String(importResult.unchanged), skipped: String(importResult.skipped),
                    })}
              </p>
              <div className="max-h-56 divide-y overflow-y-auto rounded-lg border border-line bg-raise-2">
                {importResult.results.map((r, index) => (
                  <div key={`${r.key}-${r.action}-${index}`} className="grid gap-1 px-3 py-2 text-[12.5px]">
                    <div className="flex flex-wrap items-center gap-2">
                      <code className="font-mono font-medium">{r.key || "-"}</code>
                      <span className={r.action === "skipped" ? "pill warn" : r.action === "created" || r.action === "updated" ? "pill up" : "pill"}>{actionLabel(r.action)}</span>
                      {r.type && <span className="pill">{r.type === "multivariate" ? t("flags.multivariate") : t("flags.boolean")}</span>}
                      {r.skipReason && <span className="font-mono text-xs text-muted-foreground">{r.skipReason}</span>}
                    </div>
                    {r.issues.map((issue, issueIndex) => (
                      <div key={`${issue.code}-${issueIndex}`} className="text-xs text-muted-foreground">{issue.code}: {issue.message}</div>
                    ))}
                  </div>
                ))}
              </div>
            </div>
          ) : (
            <p className="text-xs text-muted-foreground">{t("flags.importNoResults")}</p>
          )}
          <DialogFooter>
            <Button variant="outline" onClick={() => setImportOpen(false)}>{t("flags.importClose")}</Button>
            <Button variant="outline" data-testid="flags-import-preview" disabled={importFlags.isPending || !importText.trim()} onClick={() => runImport(true)}>{t("flags.importPreview")}</Button>
            <Button data-testid="flags-import-run" disabled={importFlags.isPending || !importText.trim()} onClick={() => runImport(false)}>{t("flags.importRun")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>
    </div>
  );
}

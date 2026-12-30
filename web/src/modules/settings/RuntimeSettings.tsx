import { useEffect, useMemo, useState } from "react";

import {
  useRuntimeSettings,
  useRuntimeSettingsSchema,
  useSyncRuntimeSettings,
  useUnsetRuntimeSetting,
  useUpdateRuntimeSettings,
} from "@/api/hooks";
import { useApp } from "@/components/pennant/state";
import { QueryState } from "@/components/query-state";
import { Section } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { Select } from "@/components/ui/select";
import { useTranslate } from "@/lib/i18n";

type RuntimeEntry = NonNullable<ReturnType<typeof useRuntimeSettings>["data"]>["settings"][number];
type EnvSync = NonNullable<ReturnType<typeof useRuntimeSettings>["data"]>["envSync"];

function sourceLabel(t: ReturnType<typeof useTranslate>["t"], source: string) {
  if (source === "override") return t("settings.runtimeSourceOverride");
  if (source === "env") return t("settings.runtimeSourceEnv");
  return t("settings.runtimeSourceDefault");
}

function sourceClass(source: string) {
  if (source === "override") return "pill up";
  if (source === "env") return "pill warn";
  return "pill";
}

function formatWhen(value: string | undefined | null) {
  if (!value) return "";
  try {
    return new Intl.DateTimeFormat(document.documentElement.lang || "en", { dateStyle: "medium", timeStyle: "short" }).format(new Date(value));
  } catch {
    return value;
  }
}

function draftValue(entry: RuntimeEntry): string {
  if (entry.secret) return "";
  return entry.value ?? "";
}

function label(entry: RuntimeEntry) {
  return entry.key;
}

export function RuntimeSettings({
  editable,
}: {
  editable: boolean;
}) {
  const { t } = useTranslate();
  const { toast } = useApp();
  const schemaQuery = useRuntimeSettingsSchema();
  const runtimeQuery = useRuntimeSettings();
  const update = useUpdateRuntimeSettings();
  const unset = useUnsetRuntimeSetting();
  const sync = useSyncRuntimeSettings();
  const [drafts, setDrafts] = useState<Record<string, string>>({});
  const [syncResult, setSyncResult] = useState<EnvSync | null>(null);

  useEffect(() => {
    setDrafts({});
  }, [runtimeQuery.data?.envSync.lastSyncedAt]);

  const grouped = useMemo(() => {
    const entries = runtimeQuery.data?.settings ?? [];
    const byGroup = new Map<string, RuntimeEntry[]>();
    for (const entry of entries) {
      const list = byGroup.get(entry.group) ?? [];
      list.push(entry);
      byGroup.set(entry.group, list);
    }
    const order = (schemaQuery.data?.groups ?? []).map((g) => g.id);
    return [...byGroup.entries()].sort((a, b) => {
      const ai = order.indexOf(a[0]);
      const bi = order.indexOf(b[0]);
      return (ai < 0 ? 999 : ai) - (bi < 0 ? 999 : bi);
    });
  }, [runtimeQuery.data, schemaQuery.data]);

  if (runtimeQuery.isPending || schemaQuery.isPending || runtimeQuery.error || schemaQuery.error) {
    return (
      <QueryState loading={runtimeQuery.isPending || schemaQuery.isPending} error={runtimeQuery.error ?? schemaQuery.error}>
        {null}
      </QueryState>
    );
  }
  const runtime = runtimeQuery.data;
  if (!runtime) return null;

  const dirty: Record<string, string> = {};
  for (const [key, value] of Object.entries(drafts)) {
    const entry = runtime.settings.find((s) => s.key === key);
    if (!entry) continue;
    if (entry.secret) {
      if (value.trim() !== "") dirty[key] = value.trim();
    } else if (value !== draftValue(entry)) {
      dirty[key] = value;
    }
  }
  const dirtyCount = Object.keys(dirty).length;

  const preview = () => {
    if (dirtyCount === 0) {
      toast(t("settings.runtimeNoChanges"));
      return;
    }
    update.mutate(
      { values: dirty, dryRun: true },
      {
        onSuccess: (res) => toast(t("settings.runtimePreviewDone", { count: res.applied.length }), { tone: "up" }),
        onError: (err) => toast(err.message, { tone: "down" }),
      },
    );
  };

  const save = () => {
    if (dirtyCount === 0) {
      toast(t("settings.runtimeNoChanges"));
      return;
    }
    update.mutate(
      { values: dirty, dryRun: false },
      {
        onSuccess: (res) => {
          if (res.envSync.status === "error") {
            toast(t("settings.runtimeEnvError") + ": " + (res.envSync.lastError ?? ""), { tone: "down" });
          } else {
            toast(t("settings.runtimeSaved"), { tone: "up" });
          }
          setDrafts({});
        },
        onError: (err) => toast(err.message, { tone: "down" }),
      },
    );
  };

  const checkDrift = () => {
    sync.mutate(true, {
      onSuccess: (res) => {
        setSyncResult(res.envSync);
        toast(t("settings.runtimeDiffDone", { count: res.changed.length }), { tone: res.changed.length ? "warn" : "up" });
      },
      onError: (err) => toast(err.message, { tone: "down" }),
    });
  };

  const runSync = () => {
    sync.mutate(false, {
      onSuccess: (res) => {
        setSyncResult(res.envSync);
        if (res.envSync.status === "error") {
          toast(t("settings.runtimeEnvError") + ": " + (res.envSync.lastError ?? ""), { tone: "down" });
        } else {
          toast(t("settings.runtimeSyncDone"), { tone: "up" });
        }
      },
      onError: (err) => toast(err.message, { tone: "down" }),
    });
  };

  const resetKey = (entry: RuntimeEntry) => {
    unset.mutate(entry.key, {
      onSuccess: (res) => {
        setDrafts((d) => {
          const next = { ...d };
          delete next[entry.key];
          return next;
        });
        if (res.envSync.status === "error") {
          toast(t("settings.runtimeEnvError") + ": " + (res.envSync.lastError ?? ""), { tone: "down" });
        } else {
          toast(t("settings.runtimeResetDone") + ": " + entry.key, { tone: "up" });
        }
      },
      onError: (err) => toast(err.message, { tone: "down" }),
    });
  };

  const envSync = syncResult ?? runtime.envSync;
  const statusTone = envSync.status === "synced" ? "up" : envSync.status === "pending" ? "warn" : "down";
  const statusLabel = envSync.status === "synced" ? t("settings.runtimeSynced") : envSync.status === "pending" ? t("settings.runtimePending") : t("settings.runtimeError");

  const previewRes = update.data && update.data.preview ? update.data : null;

  return (
    <div className="grid gap-4">
      <Section
        title={t("settings.runtimeTitle")}
        description={t("settings.runtimeDesc")}
        actions={
          editable ? (
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" variant="ghost" disabled={update.isPending || dirtyCount === 0} onClick={preview}>
                {t("settings.runtimePreview")}
              </Button>
              <Button size="sm" disabled={update.isPending || dirtyCount === 0} onClick={save}>
                {t("settings.runtimeSave")}
                {dirtyCount > 0 ? ` (${dirtyCount})` : ""}
              </Button>
            </div>
          ) : null
        }
      >
        <div className="flex flex-wrap items-center gap-3 text-[13px]">
          <span className={`pill ${statusTone}`}>{statusLabel}</span>
          <span className="text-muted-foreground">{t("settings.runtimeEnvSync")}:</span>
          <code className="font-mono text-xs">{envSync.path}</code>
          {envSync.lastSyncedAt && <span className="text-xs text-muted-foreground">{formatWhen(envSync.lastSyncedAt)}</span>}
          {editable && (
            <span className="ml-auto flex flex-wrap items-center gap-2">
              <Button size="sm" variant="ghost" disabled={sync.isPending} onClick={checkDrift}>
                {t("settings.runtimeSyncCheck")}
              </Button>
              <Button size="sm" variant="ghost" disabled={sync.isPending} onClick={runSync}>
                {t("settings.runtimeSync")}
              </Button>
            </span>
          )}
        </div>
        {envSync.driftedKeys.length > 0 && (
          <p className="mt-2 text-xs text-warning-foreground">
            {t("settings.runtimeDriftKeys")}: {envSync.driftedKeys.join(", ")}
          </p>
        )}
        {envSync.lastError && <p className="mt-2 text-xs text-danger-foreground">{envSync.lastError}</p>}
        {previewRes && (
          <div className="mt-4 rounded-lg bg-raise-2 p-3">
            <h3 className="text-[13px] font-medium">{t("settings.runtimePreviewTitle")}</h3>
            <ul className="mt-2 grid gap-1 text-xs">
              {previewRes.applied.map((change) => (
                <li key={change.key} className="flex flex-wrap items-center gap-2">
                  <code className="font-mono">{change.key}</code>
                  {change.previousValue != null && <span className="text-muted-foreground">{change.previousValue || "(empty)"}</span>}
                  {change.value != null && <span>-&gt; {change.value}</span>}
                  {change.secret && <span className="pill">{t("settings.runtimeSecretSet")}</span>}
                  {change.restartRequired && <span className="pill warn">{t("settings.runtimeRestart")}</span>}
                </li>
              ))}
            </ul>
          </div>
        )}
      </Section>

      {grouped.map(([group, entries]) => {
        const groupMeta = schemaQuery.data?.groups.find((g) => g.id === group);
        return (
          <Section key={group} title={groupMeta?.label ?? group}>
            <div className="divide-y">
              {entries.map((entry) => {
                const draft = drafts[entry.key] ?? draftValue(entry);
                const inputId = `runtime-${entry.key}`;
                const isOverridden = entry.overrideSet;
                return (
                  <div key={entry.key} className="grid gap-3 py-4 first:pt-0 last:pb-0 sm:grid-cols-[16rem_1fr] sm:gap-6">
                    <div className="min-w-0">
                      <label htmlFor={inputId} className="break-all font-mono text-[12px] font-medium">
                        {label(entry)}
                      </label>
                      <p className="mt-1 text-xs text-muted-foreground">{entry.description}</p>
                      <div className="mt-2 flex flex-wrap items-center gap-1.5">
                        <span className={sourceClass(entry.source)}>{sourceLabel(t, entry.source)}</span>
                        {!entry.hotReload && <span className="pill warn">{t("settings.runtimeRestart")}</span>}
                        {entry.drift && <span className="pill down">{t("settings.runtimeDrift")}</span>}
                        {entry.secret && <span className="pill">{t("settings.runtimeSecret")}</span>}
                      </div>
                    </div>
                    <div className="min-w-0">
                      <div className="flex flex-wrap items-center gap-2">
                        {entry.type === "bool" ? (
                          <label className="flex items-center gap-2 text-[13px]">
                            <Checkbox
                              checked={draft === "true"}
                              disabled={!editable}
                              onCheckedChange={(checked) => setDrafts((d) => ({ ...d, [entry.key]: checked === true ? "true" : "false" }))}
                            />
                            {t("settings.runtimeEnabled")}
                          </label>
                        ) : entry.type === "enum" && entry.enum?.length ? (
                          <Select
                            id={inputId}
                            value={draft}
                            disabled={!editable}
                            onChange={(e) => setDrafts((d) => ({ ...d, [entry.key]: e.target.value }))}
                            className="max-w-xs"
                          >
                            {entry.enum.map((opt) => (
                              <option key={opt} value={opt}>
                                {opt}
                              </option>
                            ))}
                          </Select>
                        ) : entry.secret ? (
                          <Input
                            id={inputId}
                            type="password"
                            autoComplete="off"
                            value={draft}
                            disabled={!editable}
                            placeholder={entry.isSet ? t("settings.runtimeSecretSetPlaceholder") : t("settings.runtimeSecretNotSet")}
                            onChange={(e) => setDrafts((d) => ({ ...d, [entry.key]: e.target.value }))}
                            className="max-w-xl font-mono"
                          />
                        ) : (
                          <Input
                            id={inputId}
                            value={draft}
                            disabled={!editable}
                            onChange={(e) => setDrafts((d) => ({ ...d, [entry.key]: e.target.value }))}
                            className="max-w-xl font-mono"
                          />
                        )}
                        {editable && isOverridden && (
                          <Button size="sm" variant="ghost" disabled={unset.isPending} onClick={() => resetKey(entry)}>
                            {t("settings.runtimeReset")}
                          </Button>
                        )}
                      </div>
                      <p className="mt-1 text-xs text-muted-foreground">
                        ENV: <code className="font-mono">{entry.env}</code>
                        {!entry.secret && entry.default ? ` | ${t("settings.runtimeDefault")}: ${entry.default}` : ""}
                        {entry.unit ? ` | ${entry.unit}` : ""}
                      </p>
                      {entry.validationError && <p className="mt-1 text-xs text-danger-foreground">{entry.validationError}</p>}
                    </div>
                  </div>
                );
              })}
            </div>
          </Section>
        );
      })}

      {schemaQuery.data?.bootstrapOnly?.length ? (
        <Section title={t("settings.runtimeBootstrap")} description={t("settings.runtimeBootstrapDesc")}>
          <ul className="grid gap-2 text-[13px]">
            {schemaQuery.data.bootstrapOnly.map((item) => (
              <li key={item.name} className="flex flex-wrap items-baseline gap-2">
                <code className="font-mono text-[12px]">{item.name}</code>
                <span className="text-muted-foreground">{item.reason}</span>
              </li>
            ))}
          </ul>
        </Section>
      ) : null}
    </div>
  );
}

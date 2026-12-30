import { useState } from "react";
import { Link } from "react-router";

import { useProjectModules, useUpdateProjectModule, type ProjectModule } from "@/api/hooks";
import { StoreStatusSection } from "@/components/pennant/SQLConsoleSection";
import { TelemetryStoreNotice } from "@/components/telemetry-store-notice";
import { Section } from "@/components/status";
import { useApp } from "@/components/pennant/state";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";
import { MODULES, useModules, useSetModule } from "@/lib/modules";

/** Which modules this project uses. Off hides the screens and the nav entry; data already collected stays. */
export function ModulesSettings() {
  const { t } = useTranslate();
  const { toast } = useApp();
  const on = useModules();
  const setModule = useSetModule();
  const modulesQ = useProjectModules();
  const update = useUpdateProjectModule();
  const rowsById = new Map((modulesQ.data ?? []).map((r) => [r.module, r]));
  const [retentionDraft, setRetentionDraft] = useState<Record<string, string>>({});

  const saveRetention = (id: ProjectModule["module"], raw: string) => {
    const days = Number(raw);
    if (!Number.isInteger(days) || days < 1 || days > 3650) {
      toast("Use retention between 1 and 3650 days.", { tone: "down" });
      return;
    }
    update.mutate(
      { module: id, retentionDays: days },
      {
        onSuccess: () => toast("Retention saved", { tone: "up" }),
        onError: (err) => toast(err.message, { tone: "down" }),
      },
    );
  };

  return (
    <>
      <TelemetryStoreNotice />
      <StoreStatusSection />
      <Section title="Modules" description={<span>Switch on what this project needs. Incidents, alerts and integrations are always on because every module uses them. <span className="pill ml-1">{t("settings.sourceOverride")}</span></span>}>
      <ul className="mods">
        {MODULES.map((m) => {
          const isEvents = m.id === "events";
          const checked = on.has(m.id);
          const row = isEvents ? undefined : rowsById.get(m.id as ProjectModule["module"]);
          const retentionVal = retentionDraft[m.id] ?? (row?.retentionDays != null ? String(row.retentionDays) : "");
          return (
            <li key={m.id}>
              <div className="mods-t">
                <b>{m.label}</b>
                <span>{m.what}</span>
              </div>
              <div className="flex flex-wrap items-center justify-end gap-3">
                {!isEvents && m.live && checked && (
                  <label className="flex items-center gap-1.5 text-xs text-text-3">
                    <span>{t("settings.retentionDays")}</span>
                    <Input
                      type="number"
                      min={1}
                      max={3650}
                      className="h-7 w-20 text-xs tabular-nums"
                      aria-label={`${m.label} retention days`}
                      value={retentionVal}
                      onChange={(e) => setRetentionDraft((d) => ({ ...d, [m.id]: e.target.value }))}
                      onBlur={() => {
                        if (retentionVal && retentionVal !== String(row?.retentionDays ?? "")) {
                          saveRetention(m.id as ProjectModule["module"], retentionVal);
                        }
                      }}
                    />
                  </label>
                )}
                <span className={m.live ? "pill up" : "pill"}>{isEvents ? "Always on" : m.live ? "Connected" : `Sample data until ${m.phase}`}</span>
              </div>
              <button
                type="button"
                role="switch"
                aria-checked={checked}
                aria-label={`${m.label} module`}
                className="switch"
                disabled={isEvents}
                title={isEvents ? "Events stays enabled across projects." : undefined}
                onClick={() => setModule(m.id, !checked)}
              >
                <i />
              </button>
            </li>
          );
        })}
      </ul>
      <p className="mt-3 text-[13px] text-muted-foreground">Enablement is saved per project and applies immediately: the rail and direct routes follow it. Alerts and rules moved to <Link className="text-foreground underline underline-offset-2" to="/alerts">Alerts and on-call</Link>.</p>
    </Section>
    </>
  );
}

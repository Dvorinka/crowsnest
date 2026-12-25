import { IconTrash } from "@tabler/icons-react";

import { useDeleteProbe, useProbes } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Section } from "@/components/status";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { useTranslate } from "@/lib/i18n";

export function ProbeSettings({ editable }: { editable: boolean }) {
  const { t } = useTranslate();
  const app = useApp();
  const probes = useProbes();
  const forget = useDeleteProbe();
  return (
    <Section title={t("settings.probes")}>
      <QueryState loading={probes.isPending} error={probes.error}>
        {probes.data?.enabled === false && <p className="mb-3 text-sm text-muted-foreground">{t("settings.probeDisabled")}</p>}
        {probes.data?.enabled && !probes.data.probes.length && <p className="text-sm text-muted-foreground">{t("settings.noProbes")}</p>}
        {forget.error && <p role="alert" className="mb-3 text-sm text-danger-foreground">{forget.error.message}</p>}
        <ul className="divide-y">
          {probes.data?.probes.map((probe) => (
            <li key={probe.id} className="flex flex-wrap items-center justify-between gap-2 py-3">
              <div className="min-w-0">
                <div className="break-all font-mono text-sm">{probe.id}</div>
                <div className="text-xs text-muted-foreground">{probe.region} · Last seen {new Date(probe.lastSeenAt).toLocaleString()}</div>
              </div>
              <div className="flex items-center gap-2">
                <span className={probe.connected ? "pill up" : "pill"}>{probe.connected ? t("common.connected") : t("common.offline")}</span>
                {editable && !probe.connected && <Button variant="ghost" size="icon-sm" disabled={forget.isPending} aria-label={`Remove probe ${probe.id}`} onClick={async () => {
                  if (await app.confirm({ title: t("settings.removeProbe", { name: probe.id }), action: t("common.delete"), danger: true })) forget.mutate(probe.id);
                }}><IconTrash /></Button>}
              </div>
            </li>
          ))}
        </ul>
      </QueryState>
    </Section>
  );
}

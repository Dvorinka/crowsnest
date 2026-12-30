import { useState } from "react";

import { useImportPrometheus } from "@/api/hooks";
import { Seg } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";

export function ImportYamlDialog({ kindDefault, open, onOpenChange }: { kindDefault: "scrape" | "rules" | "alertmanager"; open: boolean; onOpenChange: (v: boolean) => void }) {
  const imp = useImportPrometheus();
  const app = useApp();
  const { t } = useTranslate();
  const [kind, setKind] = useState<"scrape" | "rules" | "alertmanager">(kindDefault);
  const [yaml, setYaml] = useState("");
  const [result, setResult] = useState<string | null>(null);

  const submit = async (dryRun: boolean) => {
    const res = await imp.mutateAsync({ kind, yaml, dryRun });
    const warnText = res.warnings?.length ? (res.warnings.length === 1 ? t("metrics.warningOne") : t("metrics.warnings", { count: res.warnings.length })) : "";
    const kindWord = kind === "scrape" ? t("metrics.kindScrape") : kind === "rules" ? t("metrics.kindRules") : t("metrics.kindAlertmanager");
    const msg = `${dryRun ? t("dashboard.dryRun") : t("dashboard.imported")}: ${res.imported} ${kindWord} ${res.imported === 1 ? t("metrics.itemOne") : t("metrics.itemsMany")}${warnText}.`;
    setResult(msg);
    if (!dryRun) {
      app.toast(msg, { tone: "up" });
      setYaml("");
      onOpenChange(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("metrics.importTitle")}</DialogTitle>
          <DialogDescription>{t("metrics.importDesc")}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <Seg
            size="sm"
            label={t("metrics.importKind")}
            value={kind}
            onChange={setKind}
            items={[
              { value: "scrape", label: t("metrics.kindScrape") },
              { value: "rules", label: t("metrics.kindRules") },
              { value: "alertmanager", label: t("metrics.kindAlertmanager") },
            ]}
          />
          <textarea
            className="mq-textarea"
            rows={8}
            aria-label={t("metrics.yamlAria")}
            value={yaml}
            onChange={(e) => setYaml(e.target.value)}
            placeholder={kind === "rules" ? "groups:\n  - name: core\n    rules:\n      - alert: HighLoad\n        expr: node_load1 > 4\n        for: 2m" : "scrape_configs:\n  - job_name: node\n    static_configs:\n      - targets: ['10.0.0.12:9100']"}
          />
          {result && <p className="text-[13px] text-text-2">{result}</p>}
          {imp.error && <p role="alert" className="text-[13px] text-danger-foreground">{imp.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>
          <Button variant="outline" disabled={!yaml.trim() || imp.isPending} onClick={() => void submit(true)}>{t("metrics.preview")}</Button>
          <Button disabled={!yaml.trim() || imp.isPending} onClick={() => void submit(false)}>{t("metrics.importBtn")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

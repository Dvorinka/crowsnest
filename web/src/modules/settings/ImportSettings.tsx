import { IconUpload } from "@tabler/icons-react";
import { useState } from "react";

import { useImportKuma, type KumaBackup } from "@/api/hooks";
import { Section } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { useTranslate } from "@/lib/i18n";

export function ImportSettings() {
  const { t } = useTranslate();
  const imp = useImportKuma();
  const [fileName, setFileName] = useState("");
  const [parseError, setParseError] = useState<string | null>(null);
  const onFile = async (file: File | undefined) => {
    setParseError(null);
    if (!file) return;
    setFileName(file.name);
    try {
      const parsed = JSON.parse(await file.text()) as KumaBackup;
      await imp.mutateAsync(parsed);
    } catch (e) {
      setParseError(e instanceof Error ? e.message : t("errors.requestFailed"));
    }
  };
  const result = imp.data;
  return (
    <Section title={t("settings.importTitle")} description={t("settings.importDesc")}>
      <div className="space-y-3">
        <label className="flex max-w-md cursor-pointer items-center gap-2">
          <Button size="sm" variant="outline" render={<span />} nativeButton={false}><IconUpload /> {t("settings.chooseFile")}</Button>
          <Input type="file" accept="application/json,.json" className="sr-only" aria-label={t("settings.importFile")} onChange={(e) => void onFile(e.target.files?.[0])} />
          {fileName && <span className="truncate text-[13px] text-muted-foreground">{fileName}</span>}
        </label>
        {imp.isPending && <p className="text-[13px] text-muted-foreground">{t("settings.importing")}</p>}
        {(parseError || imp.error) && <p className="text-[13px] text-danger-foreground">{parseError ?? imp.error?.message}</p>}
        {result && (
          <div className="space-y-2 text-[13px]">
            <p><span className="font-medium text-success-foreground">{result.imported.length} imported</span>, {result.skipped.length} skipped.</p>
            {result.imported.filter((m) => m.importNotes?.length).map((m) => (
              <p key={m.id} className="text-muted-foreground">{m.name}: {m.importNotes?.join("; ")}</p>
            ))}
            {result.skipped.length > 0 && (
              <div className="divide-y rounded-lg border bg-background/60">
                {result.skipped.map((skip, i) => (
                  <div key={i} className="flex gap-3 px-3 py-2"><span className="font-medium">{skip.name || "(unnamed)"}</span><span className="text-muted-foreground">{skip.reason}</span></div>
                ))}
              </div>
            )}
          </div>
        )}
      </div>
    </Section>
  );
}

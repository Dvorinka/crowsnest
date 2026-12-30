import { IconPlus, IconRefresh, IconTrash, IconUpload } from "@tabler/icons-react";
import { useState } from "react";

import { useCreateScrapeTarget, useDeleteScrapeTarget, useRunScrapeTarget, useScrapeTargets, useUpdateScrapeTarget, type ScrapeTarget } from "@/api/hooks";
import { Card, EmptyState, Pennant, type Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { formatShort, parseDate } from "@/lib/format";
import { ImportYamlDialog } from "./ImportYamlDialog";

export function TargetsView({ enabled }: { enabled: boolean }) {
  const app = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const targetsQ = useScrapeTargets(enabled);
  const create = useCreateScrapeTarget();
  const update = useUpdateScrapeTarget();
  const del = useDeleteScrapeTarget();
  const scrapeNow = useRunScrapeTarget();
  const [addOpen, setAddOpen] = useState(false);
  const [impOpen, setImpOpen] = useState(false);
  const [name, setName] = useState("");
  const [job, setJob] = useState("node");
  const [url, setUrl] = useState("");
  const [interval, setIntervalVal] = useState("30");
  const [token, setToken] = useState("");

  const targets: ScrapeTarget[] = targetsQ.data ?? [];
  const statusOf = (t: ScrapeTarget): Status => (t.lastStatus === "up" ? "up" : t.lastStatus === "down" ? "down" : "off");

  const add = async () => {
    await create.mutateAsync({
      name: name.trim(),
      job: job.trim(),
      url: url.trim(),
      intervalSeconds: Math.max(5, Math.min(3600, parseInt(interval, 10) || 30)),
      bearerToken: token.trim() || undefined,
    });
    setName("");
    setUrl("");
    setToken("");
    setAddOpen(false);
    app.toast(t("metrics.targetAdded"), { tone: "up" });
  };

  return (
    <Card
      title={t("metrics.targetsTitle")}
      sub={t("metrics.targetsSub")}
      action={
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setImpOpen(true)}>
            <IconUpload size={14} /> {t("metrics.importYaml")}
          </Button>
          <Button size="sm" onClick={() => setAddOpen(true)}>
            <IconPlus size={14} /> {t("metrics.addTarget")}
          </Button>
        </div>
      }
    >
      {targetsQ.error ? (
        <p className="text-[13px] text-danger-foreground">{targetsQ.error.message}</p>
      ) : targets.length === 0 ? (
        <EmptyState icon={IconRefresh} title={t("metrics.noTargets")}>
          {t("metrics.noTargetsBody")}
        </EmptyState>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {targets.map((target) => (
            <div key={target.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <Pennant status={statusOf(target)} size={14} label={target.lastStatus} />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 font-medium">
                  <span>{target.name}</span>
                  <span className="pill">{target.job}</span>
                  {!target.enabled && <span className="pill">{t("alerts.paused")}</span>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-3">
                  <span className="mono truncate">{target.url}</span>
                  <span>{t("metrics.everySeconds", { sec: target.intervalSeconds })}</span>
                  {target.lastScrapeAt && <span>{formatShort(parseDate(target.lastScrapeAt), locale)}</span>}
                  {target.lastSamples > 0 && <span>{t("metrics.samples", { count: target.lastSamples, ms: target.lastDurationMs })}</span>}
                  {target.lastError && <span className="text-danger-foreground">{target.lastError}</span>}
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={scrapeNow.isPending}
                  onClick={async () => {
                    const res = await scrapeNow.mutateAsync(target.id);
                    app.toast(res.lastStatus === "up" ? t("metrics.scraped", { count: res.lastSamples }) : t("metrics.scrapeFailed", { error: res.lastError }), { tone: res.lastStatus === "up" ? "up" : "down" });
                  }}
                >
                  <IconRefresh size={14} /> {t("metrics.scrape")}
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => update.mutate({ id: target.id, body: { enabled: !target.enabled } })}
                >
                  {target.enabled ? t("monitors.pause") : t("monitors.resume")}
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={t("alerts.deleteNamed", { name: target.name })}
                  onClick={async () => {
                    if (await app.confirm({ title: t("alerts.deleteNamed", { name: target.name }), action: t("common.delete"), danger: true })) {
                      await del.mutateAsync(target.id);
                    }
                  }}
                >
                  <IconTrash size={14} />
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}

      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>{t("metrics.addTargetTitle")}</DialogTitle>
            <DialogDescription>{t("metrics.privateTargetsHint")}</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("metrics.targetName")}
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("metrics.targetNamePlaceholder")} />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("metrics.job")}
              <Input value={job} onChange={(e) => setJob(e.target.value)} placeholder="node" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("metrics.metricsUrl")}
              <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://example.com/metrics" />
            </label>
            <div className="grid grid-cols-2 gap-3">
              <label className="grid gap-1.5 text-[13px] font-medium">
                {t("metrics.intervalSeconds")}
                <Input type="number" min={5} max={3600} value={interval} onChange={(e) => setIntervalVal(e.target.value)} />
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">
                {t("metrics.bearerToken")}
                <Input type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder={t("metrics.writeOnly")} />
              </label>
            </div>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAddOpen(false)}>{t("common.cancel")}</Button>
            <Button disabled={!name.trim() || !job.trim() || !url.trim() || create.isPending} onClick={() => void add()}>{t("metrics.saveTarget")}</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ImportYamlDialog kindDefault="scrape" open={impOpen} onOpenChange={setImpOpen} />
    </Card>
  );
}

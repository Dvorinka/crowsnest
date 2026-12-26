import { IconPlus, IconRefresh, IconTrash, IconUpload } from "@tabler/icons-react";
import { useState } from "react";

import { useCreateScrapeTarget, useDeleteScrapeTarget, useRunScrapeTarget, useScrapeTargets, useUpdateScrapeTarget, type ScrapeTarget } from "@/api/hooks";
import { Card, EmptyState, Pennant, type Status } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { formatShort, parseDate } from "@/lib/format";
import { ImportYamlDialog } from "./ImportYamlDialog";

export function TargetsView({ enabled }: { enabled: boolean }) {
  const app = useApp();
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
    app.toast("Scrape target added", { tone: "up" });
  };

  return (
    <Card
      title="Scrape targets"
      sub="Static Prometheus and OpenMetrics endpoints scraped through safenet."
      action={
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setImpOpen(true)}>
            <IconUpload size={14} /> Import YAML
          </Button>
          <Button size="sm" onClick={() => setAddOpen(true)}>
            <IconPlus size={14} /> Add target
          </Button>
        </div>
      }
    >
      {targetsQ.error ? (
        <p className="text-[13px] text-danger-foreground">{targetsQ.error.message}</p>
      ) : targets.length === 0 ? (
        <EmptyState icon={IconRefresh} title="No scrape targets">
          Add an exporter URL or import a prometheus.yml scrape config.
        </EmptyState>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {targets.map((t) => (
            <div key={t.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <Pennant status={statusOf(t)} size={14} label={t.lastStatus} />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 font-medium">
                  <span>{t.name}</span>
                  <span className="pill">{t.job}</span>
                  {!t.enabled && <span className="pill">Paused</span>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-3">
                  <span className="mono truncate">{t.url}</span>
                  <span>Every {t.intervalSeconds}s</span>
                  {t.lastScrapeAt && <span>{formatShort(parseDate(t.lastScrapeAt))}</span>}
                  {t.lastSamples > 0 && <span>{t.lastSamples} samples ({t.lastDurationMs} ms)</span>}
                  {t.lastError && <span className="text-danger-foreground">{t.lastError}</span>}
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={scrapeNow.isPending}
                  onClick={async () => {
                    const res = await scrapeNow.mutateAsync(t.id);
                    app.toast(res.lastStatus === "up" ? `Scraped ${res.lastSamples} samples` : `Scrape failed: ${res.lastError}`, { tone: res.lastStatus === "up" ? "up" : "down" });
                  }}
                >
                  <IconRefresh size={14} /> Scrape
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => update.mutate({ id: t.id, body: { enabled: !t.enabled } })}
                >
                  {t.enabled ? "Pause" : "Resume"}
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Delete ${t.name}`}
                  onClick={async () => {
                    if (await app.confirm({ title: `Delete ${t.name}?`, action: "Delete", danger: true })) {
                      await del.mutateAsync(t.id);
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
            <DialogTitle>Add scrape target</DialogTitle>
            <DialogDescription>Private addresses require CROWSNEST_ALLOW_PRIVATE_TARGETS=true.</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">
              Name
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="API exporter" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Job
              <Input value={job} onChange={(e) => setJob(e.target.value)} placeholder="node" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Metrics URL
              <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://example.com/metrics" />
            </label>
            <div className="grid grid-cols-2 gap-3">
              <label className="grid gap-1.5 text-[13px] font-medium">
                Interval (seconds)
                <Input type="number" min={5} max={3600} value={interval} onChange={(e) => setIntervalVal(e.target.value)} />
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">
                Bearer token (optional)
                <Input type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder="Write-only" />
              </label>
            </div>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAddOpen(false)}>Cancel</Button>
            <Button disabled={!name.trim() || !job.trim() || !url.trim() || create.isPending} onClick={() => void add()}>Save target</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ImportYamlDialog kindDefault="scrape" open={impOpen} onOpenChange={setImpOpen} />
    </Card>
  );
}

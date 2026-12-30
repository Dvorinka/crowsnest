import { IconBell, IconBrandDocker, IconChevronRight, IconDeviceDesktop, IconDownload, IconServer2, IconTerminal2, IconWorld, IconExternalLink, IconKey, IconPlus, IconRefresh, IconTrash, IconWebhook } from "@tabler/icons-react";
import { useState } from "react";
import { useTranslate } from "@/lib/i18n";
import { Link, useSearchParams } from "react-router";

import {
  useCreateIngestKey,
  useCreateWebhookMapping,
  useDeleteWebhookMapping,
  useIngestKeys,
  useIngestSources,
  useMonitors,
  useRevokeIngestKey,
  useRotateIngestKey,
  useUpdateWebhookMapping,
  useWebhookMappings,
  type IngestKey,
  type IngestKeyInput,
} from "@/api/hooks";
import { Copy } from "@/components/pennant/copy";
import { Card, Pennant, Seg } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { formatShort, parseDate } from "@/lib/format";
import { moduleById, useModuleEnabled, type ModuleId } from "@/lib/modules";

type Lang = "shell" | "go" | "node" | "python" | "java" | "dotnet" | "ruby" | "php" | "rust" | "browser";

const LANGS: { value: Lang; label: string; labelKey?: string }[] = [
  { value: "shell", label: "Shell" },
  { value: "go", label: "Go" },
  { value: "node", label: "Node" },
  { value: "python", label: "Python" },
  { value: "java", label: "Java" },
  { value: "dotnet", label: ".NET" },
  { value: "ruby", label: "Ruby" },
  { value: "php", label: "PHP" },
  { value: "rust", label: "Rust" },
  { value: "browser", label: "Browser", labelKey: "integrations.langBrowser" },
];

const PROTOCOL_CHOICES: NonNullable<IngestKeyInput["protocols"]> = ["events", "webhook", "metrics", "logs", "traces", "errors"];

const SOURCE_LABELS: Record<string, string> = {
  posthog: "integrations.sourcePosthog",
  segment: "integrations.sourceSegment",
  http: "integrations.sourceHttp",
  webhook: "integrations.sourceWebhook",
  prometheus: "integrations.sourcePrometheus",
  otlp_metrics: "integrations.sourceOtlpMetrics",
  otlp_traces: "integrations.sourceOtlpTraces",
  otlp_logs: "integrations.sourceOtlpLogs",
  loki: "integrations.sourceLoki",
  syslog: "integrations.sourceSyslog",
  agent_logs: "integrations.sourceAgentLogs",
  sentry_traces: "integrations.sourceSentryTraces",
  sentry_logs: "integrations.sourceSentryLogs",
  scrape: "integrations.sourceScrape",
  push: "integrations.sourcePush",
};

const numberFormats = new Map<string, Intl.NumberFormat>();
function numFmt(locale: string) {
  let entry = numberFormats.get(locale);
  if (!entry) {
    entry = new Intl.NumberFormat(locale);
    numberFormats.set(locale, entry);
  }
  return entry;
}

const fmtBytes = (n: number) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MiB` : n >= 1 << 10 ? `${(n / (1 << 10)).toFixed(1)} KiB` : `${n} B`);

/** Which package carries each signal, per language. Crowsnest speaks the wire protocols, so these are the vendors' own SDKs. */
type Signal = { id: string; labelKey: string; module: ModuleId | null; pkg: Partial<Record<Lang, string>>; pkgKey?: Partial<Record<Lang, string>> };
const SIGNALS: Signal[] = [
  {
    id: "beat",
    labelKey: "integrations.signalBeat",
    module: null,
    pkg: { shell: "curl", go: "net/http", node: "fetch", python: "urllib", java: "java.net.http", dotnet: "HttpClient", ruby: "net/http", php: "file_get_contents", rust: "reqwest", browser: "fetch" },
  },
  {
    id: "errors",
    labelKey: "integrations.signalErrors",
    module: "issues",
    pkg: { go: "sentry-go", node: "@sentry/node", python: "sentry-sdk", java: "io.sentry:sentry", dotnet: "Sentry", ruby: "sentry-ruby", php: "sentry/sentry", rust: "sentry", browser: "@sentry/browser" },
  },
  {
    id: "otel",
    labelKey: "integrations.signalOtel",
    module: "traces",
    pkg: { shell: "otel-cli", go: "go.opentelemetry.io/otel", node: "@opentelemetry/sdk-node", python: "opentelemetry-distro", java: "opentelemetry-javaagent", dotnet: "OpenTelemetry.Exporter.OpenTelemetryProtocol", ruby: "opentelemetry-sdk", php: "open-telemetry/sdk", rust: "opentelemetry-otlp", browser: "@opentelemetry/sdk-trace-web" },
  },
  {
    id: "metrics",
    labelKey: "integrations.signalMetrics",
    module: "metrics",
    pkg: { go: "prometheus/client_golang", node: "prom-client", python: "prometheus-client", java: "micrometer-registry-prometheus", dotnet: "prometheus-net", ruby: "prometheus-client", php: "promphp/prometheus_client_php", rust: "prometheus" },
  },
  {
    id: "events",
    labelKey: "integrations.signalEvents",
    module: "events",
    pkg: { shell: "curl", go: "posthog-go", node: "posthog-node", python: "posthog", java: "posthog-java", dotnet: "PostHog", ruby: "posthog-ruby", php: "posthog/posthog-php", rust: "reqwest", browser: "posthog-js" },
  },
  { id: "replay", labelKey: "integrations.signalReplay", module: "sessions", pkg: { browser: "posthog-js" } },
  { id: "reports", labelKey: "integrations.signalReports", module: "inbox", pkg: {}, pkgKey: { browser: "integrations.pkgReportsBrowser" } },
];

const MODULE_NAV_KEYS: Record<ModuleId, string> = {
  uptime: "nav.uptime",
  domains: "nav.domains",
  status_pages: "nav.statusPages",
  inbox: "nav.inbox",
  flags: "nav.flags",
  issues: "nav.issues",
  hosts: "nav.hosts",
  events: "nav.events",
  metrics: "nav.metrics",
  logs: "nav.logs",
  traces: "nav.traces",
  sessions: "nav.sessions",
  analytics: "nav.analytics",
};

function beat(lang: Lang, url: string) {
  switch (lang) {
    case "shell":
      return `# at the end of the cron job\n./nightly-backup.sh && curl -fsS -m 10 --retry 3 ${url}`;
    case "go":
      return `resp, err := http.Post("${url}", "text/plain", nil)\nif err == nil { resp.Body.Close() }`;
    case "node":
    case "browser":
      return `await fetch("${url}", { method: "POST" });`;
    case "python":
      return `import urllib.request\nurllib.request.urlopen("${url}", data=b"", timeout=10)`;
    case "java":
      return `HttpClient.newHttpClient().send(\n  HttpRequest.newBuilder(URI.create("${url}")).POST(BodyPublishers.noBody()).build(),\n  BodyHandlers.discarding());`;
    case "dotnet":
      return `await new HttpClient().PostAsync("${url}", null);`;
    case "ruby":
      return `Net::HTTP.post(URI("${url}"), "")`;
    case "php":
      return `file_get_contents("${url}", false, stream_context_create(["http" => ["method" => "POST"]]));`;
    case "rust":
      return `reqwest::Client::new().post("${url}").send().await?;`;
  }
}

function Status({ module }: { module: ModuleId | null }) {
  const { t } = useTranslate();
  const m = module ? moduleById[module] : null;
  if (!m || m.live) return <span className="pill up">{t("integrations.worksNowPill")}</span>;
  return <span className="pill">{t("integrations.arrivesPhase", { phase: m.phase ?? "" })}</span>;
}

function LiveSources() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const sourcesQ = useIngestSources();
  const sources = sourcesQ.data?.sources ?? [];
  const spool = sourcesQ.data?.spool;
  const rows = ["posthog", "segment", "http", "webhook", "prometheus", "otlp_metrics", "otlp_traces", "otlp_logs", "loki", "syslog", "agent_logs", "sentry_traces", "sentry_logs", "scrape", "push"].map((src) => {
    const found = sources.find((s) => s.source === src);
    return found ?? { source: src, acceptedCount: 0, droppedCount: 0, lastSeenAt: null, lastDropReason: "", updatedAt: "" };
  });

  return (
    <Card
      title={t("integrations.liveTitle")}
      sub={t("integrations.liveSub")}
      action={
        spool ? (
          <span className={spool.dropped > 0 || spool.pendingBytes > 0 ? "pill warn font-mono text-[11px]" : "pill font-mono text-[11px]"}>
            <Pennant status={spool.dropped > 0 || spool.pendingBytes > 0 ? "warn" : "up"} size={11} />
            {t("integrations.spool", {
              pending: fmtBytes(spool.pendingBytes),
              drained: numFmt(locale).format(spool.drained),
              segments: spool.segments,
            })}
          </span>
        ) : undefined
      }
    >
      {sourcesQ.error ? (
        <p className="m-0 text-[13px] text-danger-foreground">{sourcesQ.error.message}</p>
      ) : (
        <div className="grid grid-cols-1 gap-3 sm:grid-cols-2 lg:grid-cols-4">
          {rows.map((s) => (
            <div key={s.source} className="rounded-lg border border-line bg-raise-2 p-3">
              <div className="flex items-center justify-between gap-2">
                <b className="text-[13px] font-medium">{SOURCE_LABELS[s.source] ? t(SOURCE_LABELS[s.source]!) : s.source}</b>
                <span className={s.acceptedCount > 0 ? "pill up" : "pill"}>{s.acceptedCount > 0 ? t("integrations.active") : t("integrations.idle")}</span>
              </div>
              <div className="mt-2 flex items-baseline gap-3 text-[12.5px] tabular-nums">
                <span>
                  <b className="text-foreground">{numFmt(locale).format(s.acceptedCount)}</b> <span className="text-text-3">{t("integrations.accepted")}</span>
                </span>
                <span>
                  <b className={s.droppedCount > 0 ? "text-danger-foreground" : "text-foreground"}>{numFmt(locale).format(s.droppedCount)}</b> <span className="text-text-3">{t("integrations.dropped")}</span>
                </span>
              </div>
              <div className="mt-1.5 truncate text-[11.5px] text-text-3">
                {s.lastSeenAt
                  ? t("integrations.lastSeen", { time: formatShort(parseDate(s.lastSeenAt), locale) })
                  : t("integrations.noBatches")}
                {s.lastDropReason ? ` - ${s.lastDropReason}` : ""}
              </div>
            </div>
          ))}
        </div>
      )}
    </Card>
  );
}

function IngestKeyDialog({ open, onOpenChange, onReveal }: { open: boolean; onOpenChange: (o: boolean) => void; onReveal: (name: string, secret: string) => void }) {
  const { t } = useTranslate();
  const create = useCreateIngestKey();
  const [name, setName] = useState("");
  const [protocols, setProtocols] = useState<NonNullable<IngestKeyInput["protocols"]>>(["events"]);
  const [rate, setRate] = useState("120000");

  const toggle = (p: NonNullable<IngestKeyInput["protocols"]>[number], checked: boolean) => {
    setProtocols((prev) => (checked ? [...new Set([...prev, p])] : prev.filter((x) => x !== p)));
  };

  const submit = async () => {
    const rateLimitPerMin = Math.max(1, Math.min(10_000_000, parseInt(rate, 10) || 120000));
    const res = await create.mutateAsync({ name: name.trim(), protocols, rateLimitPerMin });
    setName("");
    setProtocols(["events"]);
    setRate("120000");
    onOpenChange(false);
    onReveal(res.key.name, res.secret);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("integrations.createIngestKey")}</DialogTitle>
          <DialogDescription>{t("integrations.createIngestKeyDesc")}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("integrations.name")}
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("integrations.namePlaceholder")} maxLength={120} />
          </label>
          <div className="grid gap-1.5 text-[13px] font-medium">
            <span>{t("integrations.protocols")}</span>
            <div className="grid grid-cols-3 gap-2 rounded-lg border border-line bg-raise-2 p-2.5 text-[12.5px] font-normal">
              {PROTOCOL_CHOICES.map((p) => (
                <label key={p} className="flex items-center gap-2">
                  <Checkbox checked={protocols.includes(p)} onCheckedChange={(checked) => toggle(p, checked === true)} />
                  <span>{p}</span>
                </label>
              ))}
            </div>
          </div>
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("integrations.rateLimit")}
            <Input type="number" min={1} max={10000000} value={rate} onChange={(e) => setRate(e.target.value)} className="font-mono tabular-nums" />
          </label>
          {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>
          <Button disabled={!name.trim() || !protocols.length || create.isPending} onClick={() => void submit()}>
            {t("integrations.createKey")}
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function IngestKeysSection() {
  const app = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const keysQ = useIngestKeys();
  const rotate = useRotateIngestKey();
  const revoke = useRevokeIngestKey();
  const [addOpen, setAddOpen] = useState(false);
  const [revealed, setRevealed] = useState<{ name: string; secret: string } | null>(null);
  const keys: IngestKey[] = keysQ.data ?? [];

  return (
    <Card
      title={
        <span className="inline-flex items-center gap-2">
          <IconKey size={15} /> {t("integrations.ingestKeys")}
        </span>
      }
      sub={t("integrations.ingestKeysSub")}
      action={
        <Button size="sm" variant="outline" onClick={() => setAddOpen(true)}>
          <IconPlus /> {t("integrations.newIngestKey")}
        </Button>
      }
    >
      {revealed && (
        <div className="mb-3 rounded-lg border border-line-2 bg-raise-2 p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[12.5px] font-medium">{t("integrations.copySecretNow", { name: revealed.name })}</span>
            <Button size="sm" variant="ghost" onClick={() => setRevealed(null)}>{t("integrations.dismiss")}</Button>
          </div>
          <div className="mt-2 flex items-center gap-2">
            <code className="mono min-w-0 flex-1 truncate rounded bg-background px-2.5 py-1.5 text-xs">{revealed.secret}</code>
            <Copy text={revealed.secret} label={t("integrations.copyIngestKeyLabel")} />
          </div>
        </div>
      )}
      {keysQ.error ? (
        <p className="m-0 text-[13px] text-danger-foreground">{keysQ.error.message}</p>
      ) : keys.length === 0 ? (
        <p className="m-0 py-3 text-[13px] text-text-3">{t("integrations.noIngestKeys")}</p>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {keys.map((k) => (
            <div key={k.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 font-medium">
                  <span className="truncate">{k.name}</span>
                  <code className="mono text-[11.5px] text-text-3">{k.prefix}...</code>
                  {k.revokedAt ? <span className="pill down">{t("integrations.revoked")}</span> : <span className="pill up">{t("integrations.activeLabel")}</span>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-3">
                  <span>{t("integrations.protocolsInline", { protocols: k.protocols.join(", ") })}</span>
                  <span>{t("integrations.limitInline", { limit: numFmt(locale).format(k.rateLimitPerMin) })}</span>
                  {k.lastUsedAt && <span>{t("integrations.usedAt", { time: formatShort(parseDate(k.lastUsedAt), locale) })}</span>}
                </div>
              </div>
              {!k.revokedAt && (
                <div className="flex items-center gap-1.5">
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={rotate.isPending}
                    onClick={async () => {
                      if (await app.confirm({
                        title: t("integrations.rotateTitle", { name: k.name }),
                        body: t("integrations.rotateBody"),
                        action: t("integrations.rotateAction"),
                        danger: true,
                      })) {
                        const res = await rotate.mutateAsync(k.id);
                        setRevealed({ name: res.key.name, secret: res.secret });
                        app.toast(t("integrations.rotatedToast"), { tone: "up" });
                      }
                    }}
                  >
                    <IconRefresh size={14} /> {t("integrations.rotateBtn")}
                  </Button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t("integrations.revokeNamed", { name: k.name })}
                    className="text-danger-foreground"
                    disabled={revoke.isPending}
                    onClick={async () => {
                      if (await app.confirm({
                        title: t("integrations.revokeTitle", { name: k.name }),
                        body: t("integrations.revokeBody"),
                        action: t("integrations.revokeAction"),
                        danger: true,
                      })) {
                        await revoke.mutateAsync(k.id);
                        app.toast(t("integrations.revokedToast"), { tone: "up" });
                      }
                    }}
                  >
                    <IconTrash />
                  </Button>
                </div>
              )}
            </div>
          ))}
        </div>
      )}
      <IngestKeyDialog open={addOpen} onOpenChange={setAddOpen} onReveal={(n, s) => setRevealed({ name: n, secret: s })} />
    </Card>
  );
}

function WebhookMappingDialog({ open, onOpenChange }: { open: boolean; onOpenChange: (o: boolean) => void }) {
  const { t } = useTranslate();
  const create = useCreateWebhookMapping();
  const [name, setName] = useState("");
  const [slug, setSlug] = useState("");
  const [eventField, setEventField] = useState("event");
  const [eventDefault, setEventDefault] = useState("webhook event");
  const [distinctField, setDistinctField] = useState("distinct_id");
  const [timeField, setTimeField] = useState("timestamp");

  const submit = async () => {
    await create.mutateAsync({
      name: name.trim(),
      slug: slug.trim().toLowerCase(),
      eventField: eventField.trim() || "event",
      eventDefault: eventDefault.trim() || "webhook event",
      distinctField: distinctField.trim() || "distinct_id",
      timeField: timeField.trim() || "timestamp",
      enabled: true,
    });
    setName("");
    setSlug("");
    onOpenChange(false);
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("integrations.newWebhookMapping")}</DialogTitle>
          <DialogDescription>{t("integrations.webhookMappingDesc")}</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("integrations.name")}
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder={t("integrations.namePlaceholderStripe")} maxLength={120} />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            {t("integrations.slug")}
            <Input value={slug} onChange={(e) => setSlug(e.target.value.toLowerCase())} placeholder="stripe" className="font-mono" maxLength={63} />
          </label>
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("integrations.eventNamePath")}
              <Input value={eventField} onChange={(e) => setEventField(e.target.value)} className="font-mono" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("integrations.fallbackEventName")}
              <Input value={eventDefault} onChange={(e) => setEventDefault(e.target.value)} />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("integrations.distinctPath")}
              <Input value={distinctField} onChange={(e) => setDistinctField(e.target.value)} className="font-mono" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              {t("integrations.timestampPath")}
              <Input value={timeField} onChange={(e) => setTimeField(e.target.value)} className="font-mono" />
            </label>
          </div>
          {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>{t("common.cancel")}</Button>
          <Button disabled={!name.trim() || !slug.trim() || create.isPending} onClick={() => void submit()}>{t("integrations.createMapping")}</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function WebhookMappingsSection({ origin }: { origin: string }) {
  const app = useApp();
  const { t } = useTranslate();
  const mappingsQ = useWebhookMappings();
  const update = useUpdateWebhookMapping();
  const del = useDeleteWebhookMapping();
  const [addOpen, setAddOpen] = useState(false);
  const mappings = mappingsQ.data ?? [];

  return (
    <Card
      title={
        <span className="inline-flex items-center gap-2">
          <IconWebhook size={15} /> {t("integrations.genericWebhooks")}
        </span>
      }
      sub={t("integrations.genericWebhooksSub")}
      action={
        <Button size="sm" variant="outline" onClick={() => setAddOpen(true)}>
          <IconPlus /> {t("integrations.newMapping")}
        </Button>
      }
    >
      {mappingsQ.error ? (
        <p className="m-0 text-[13px] text-danger-foreground">{mappingsQ.error.message}</p>
      ) : mappings.length === 0 ? (
        <p className="m-0 py-3 text-[13px] text-text-3">{t("integrations.noMappings")}</p>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {mappings.map((m) => {
            const url = `${origin}/ingest/webhook/${m.slug}`;
            const curl = `curl -X POST ${url} -H "Authorization: Bearer cni_your_key" -H "Content-Type: application/json" -d '{"${m.eventField}":"order.paid","${m.distinctField}":"cus_1"}'`;
            return (
              <div key={m.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
                <div className="min-w-0 flex-1">
                  <div className="flex flex-wrap items-center gap-2 font-medium">
                    <span className="truncate">{m.name}</span>
                    <code className="mono text-[11.5px] text-text-3">/ingest/webhook/{m.slug}</code>
                  </div>
                  <div className="mt-0.5 text-xs text-text-3 font-mono">
                    event={m.eventField} distinct={m.distinctField} time={m.timeField}
                  </div>
                </div>
                <div className="flex items-center gap-2">
                  <Copy text={curl} label={t("integrations.curlFor", { slug: m.slug })} />
                  <button
                    type="button"
                    role="switch"
                    aria-checked={m.enabled}
                    aria-label={t("integrations.enableNamed", { name: m.name })}
                    className="switch"
                    onClick={() => update.mutate({ id: m.id, body: { enabled: !m.enabled } })}
                  >
                    <i />
                  </button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={t("integrations.deleteNamed", { name: m.name })}
                    className="text-danger-foreground"
                    disabled={del.isPending}
                    onClick={async () => {
                      if (await app.confirm({
                        title: t("integrations.deleteWebhookTitle", { name: m.name }),
                        action: t("common.delete"),
                        danger: true,
                      })) {
                        await del.mutateAsync(m.id);
                        app.toast(t("integrations.deletedToast"), { tone: "up" });
                      }
                    }}
                  >
                    <IconTrash />
                  </Button>
                </div>
              </div>
            );
          })}
        </div>
      )}
      <WebhookMappingDialog open={addOpen} onOpenChange={setAddOpen} />
    </Card>
  );
}

/** Integrations: how data gets in, live source counters, ingest keys, and webhook mappings. */
export function IntegrationsPage() {
  const [codeLang, setCodeLang] = useState<Lang>("shell");
  const { t } = useTranslate();
  const [params, setParams] = useSearchParams();
  const tabs = ["setup", "sources", "access", "protocols"].map((value) => ({ value, label: t(`daily.${value}`) }));
  const view = tabs.find((tab) => tab.value === params.get("view"))?.value ?? "setup";
  const hostsEnabled = useModuleEnabled("hosts");
  const domainsEnabled = useModuleEnabled("domains");
  const uptimeEnabled = useModuleEnabled("uptime");
  const monitors = useMonitors(uptimeEnabled);
  const origin = window.location.origin;
  const push = (uptimeEnabled ? (monitors.data ?? []) : []).find((m) => m.type === "push");
  const token = push ? String((push.config as Record<string, unknown> | undefined)?.pushToken ?? "") : "";
  const pushUrl = token ? `${origin}/api/v1/push/${token}` : `${origin}/api/v1/push/<token>`;
  const snippet = beat(codeLang, pushUrl);

  const today = [
    {
      name: t("integrations.todayHeartbeatName"),
      what: push ? t("integrations.todayHeartbeatWhatPush", { name: push.name }) : t("integrations.todayHeartbeatWhatCreate"),
      code: pushUrl,
      to: push ? "/monitors/" + push.id : "/monitors?add=1&type=push",
      cta: push ? t("integrations.ctaOpenUptime") : t("integrations.ctaCreatePush"),
    },
    { name: t("integrations.todayEventsName"), what: t("integrations.todayEventsWhat"), code: `${origin}/ingest/posthog`, to: "/events", cta: t("integrations.ctaOpenEvents") },
    { name: t("integrations.todayPromName"), what: t("integrations.todayPromWhat"), code: `${origin}/api/v1/write`, to: "/metrics", cta: t("integrations.ctaOpenMetrics") },
    { name: t("integrations.todayOtlpMetricsName"), what: t("integrations.todayOtlpMetricsWhat"), code: `${origin}/otlp/v1/metrics`, to: "/metrics", cta: t("integrations.ctaOpenMetrics") },
    { name: t("integrations.todayOtlpTracesName"), what: t("integrations.todayOtlpTracesWhat"), code: `${origin}/otlp/v1/traces`, to: "/traces", cta: t("integrations.ctaOpenTraces") },
    { name: t("integrations.todayLokiName"), what: t("integrations.todayLokiWhat"), code: `${origin}/loki/api/v1/push`, to: "/logs", cta: t("integrations.ctaOpenLogs") },
    { name: t("integrations.todaySentryName"), what: t("integrations.todaySentryWhat"), code: `${origin}/api/<projectId>/envelope/`, to: "/issues", cta: t("integrations.ctaOpenIssues") },
    { name: t("integrations.todayAgentName"), what: t("integrations.todayAgentWhat"), code: `CROWSNEST_AGENT_LOG_FILES=/var/log/*.log`, to: "/hosts", cta: t("integrations.ctaOpenHosts") },
    { name: t("integrations.todayInboxName"), what: t("integrations.todayInboxWhat"), to: "/inbox", cta: t("integrations.ctaOpenInbox") },
    { name: t("integrations.todayScrapeName"), what: t("integrations.todayScrapeWhat"), code: `${origin}/metrics`, to: "/settings?tab=api", cta: t("integrations.ctaMakeToken") },
    { name: t("integrations.todayMcpName"), what: t("integrations.todayMcpWhat"), code: `${origin}/api/v1/mcp`, to: "/settings?tab=connect", cta: t("integrations.ctaConnectClient") },
    { name: t("integrations.todayRestName"), what: t("integrations.todayRestWhat"), code: `${origin}/openapi.yaml`, href: `${origin}/openapi.yaml`, cta: t("integrations.ctaOpenSpec") },
    { name: t("integrations.todayCalendarName"), what: t("integrations.todayCalendarWhat"), code: `${origin}/api/v1/calendar.ics`, to: "/calendar", cta: t("integrations.ctaOpenCalendar") },
    { name: t("integrations.todayKumaName"), what: t("integrations.todayKumaWhat"), to: "/settings?tab=import", cta: t("integrations.ctaImportBackup") },
  ];

  const actions = [
    { icon: IconWorld, label: t("daily.checkSite"), detail: t("home.startCheck"), to: "/monitors?add=1", enabled: uptimeEnabled },
    { icon: IconDeviceDesktop, label: t("overview.addDomain"), detail: t("home.startDomain"), to: "/domains?add=1", enabled: domainsEnabled },
    { icon: IconServer2, label: t("daily.addHost"), detail: t("daily.hostHint"), to: "/hosts?add=1", enabled: hostsEnabled },
    { icon: IconBrandDocker, label: "Proxmox VE", detail: "LXC", to: "/hosts?source=proxmox&connect=1", enabled: hostsEnabled },
    { icon: IconBell, label: t("daily.messages"), detail: t("integrations.detailMessages"), to: "/alerts?view=channels", enabled: true },
    { icon: IconTerminal2, label: t("daily.agents"), detail: "crowsnest CLI, MCP", to: "/settings?tab=connect", enabled: true },
    { icon: IconDownload, label: t("daily.import"), detail: "Uptime Kuma", to: "/settings?tab=import", enabled: true },
  ];
  return (
    <div className="page">
      <header className="ph">
        <div><h1>{t("nav.integrations")}</h1><p>{t("daily.connectHint")}</p></div>
        <span className="grow" />
        <Link className="btn" to="/settings?tab=modules">{t("settings.modules")}</Link>
      </header>
      <Seg label={t("nav.integrations")} items={tabs} value={view} onChange={(v) => setParams({ view: v })} />
      {view === "setup" && <div className="connections">
        {actions.map(({ icon: Icon, label, detail, to, enabled }) => (
          <Link className="connect-row" key={to} to={enabled ? to : "/settings?tab=modules"}>
            <Icon size={21} /><span><b>{label}</b><small>{detail}</small></span>
            {!enabled && <span className="tag">{t("settings.modules")}</span>}
            <IconChevronRight size={16} />
          </Link>
        ))}
      </div>}
      {view === "sources" && <LiveSources />}
      {view === "access" && <><IngestKeysSection /><WebhookMappingsSection origin={origin} /></>}
      {view === "protocols" && <>
      <Card title={t("integrations.pickStack")} action={<span className="sub">{t("integrations.oneServer")}</span>} pad={false}>
        <div className="lang-pick">
          <Seg
            label={t("common.language")}
            items={LANGS.map((l) => ({ value: l.value, label: l.labelKey ? t(l.labelKey) : l.label }))}
            value={codeLang}
            onChange={setCodeLang}
            size="sm"
          />
        </div>
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("integrations.colSignal")}</th>
                <th scope="col">{t("integrations.colInstall")}</th>
                <th scope="col" className="hide-sm">
                  {t("integrations.colLandsIn")}
                </th>
                <th scope="col" style={{ textAlign: "right" }}>
                  {t("integrations.colStatus")}
                </th>
              </tr>
            </thead>
            <tbody>
              {SIGNALS.map((s) => {
                const pkgKey = s.pkgKey?.[codeLang];
                const pkg = pkgKey ? t(pkgKey) : s.pkg[codeLang];
                const home = s.module ? t(MODULE_NAV_KEYS[s.module]) : t("nav.uptime");
                return (
                  <tr key={s.id} data-none={!pkg || undefined}>
                    <th scope="row">{t(s.labelKey)}</th>
                    <td>{pkg ? <code className="pkg">{pkg}</code> : <span className="sub">{t("integrations.noneYet")}</span>}</td>
                    <td className="hide-sm">{home}</td>
                    <td style={{ textAlign: "right" }}>
                      <Status module={s.module} />
                    </td>
                  </tr>
                );
              })}
            </tbody>
          </table>
        </div>
        <div className="lang-snip">
          <p>
            <b>{t("integrations.worksNowBold")}</b> {t("integrations.jobRan")} {push ? t("integrations.pushUrlOwn", { name: push.name }) : t("integrations.createPushCheckUrl")}
          </p>
          <div className="code">
            <pre className="mono" role="region" aria-label={t("integrations.integrationCodeAria")} tabIndex={0}>{snippet}</pre>
            <Copy text={snippet} label={t("integrations.copySnippetLabel")} />
          </div>
        </div>
      </Card>

      <Card title={t("integrations.worksToday")} pad={false}>
        <ul className="intg">
          {today.map((i) => (
            <li key={i.name}>
              <div className="intg-t">
                <b>{i.name}</b>
                <span>{i.what}</span>
              </div>
              {i.code && (
                <div className="intg-code">
                  <code className="mono">{i.code}</code>
                  <Copy text={i.code} label={i.name} />
                </div>
              )}
              {i.href ? (
                <a className="btn ghost sm" href={i.href} target="_blank" rel="noreferrer">
                  {i.cta}
                  <IconExternalLink size={13} />
                </a>
              ) : (
                <Link className="btn ghost sm" to={i.to!}>
                  {i.cta}
                </Link>
              )}
            </li>
          ))}
        </ul>
      </Card>

      </>}
    </div>
  );
}

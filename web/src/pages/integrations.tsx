import { IconExternalLink, IconKey, IconPlus, IconRefresh, IconTrash, IconWebhook } from "@tabler/icons-react";
import { useState } from "react";
import { Link } from "react-router";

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

const LANGS: { value: Lang; label: string }[] = [
  { value: "shell", label: "Shell" },
  { value: "go", label: "Go" },
  { value: "node", label: "Node" },
  { value: "python", label: "Python" },
  { value: "java", label: "Java" },
  { value: "dotnet", label: ".NET" },
  { value: "ruby", label: "Ruby" },
  { value: "php", label: "PHP" },
  { value: "rust", label: "Rust" },
  { value: "browser", label: "Browser" },
];

const PROTOCOL_CHOICES: NonNullable<IngestKeyInput["protocols"]> = ["events", "webhook", "metrics", "logs", "traces", "errors"];

const SOURCE_LABELS: Record<string, string> = {
  posthog: "PostHog capture",
  segment: "Segment API",
  http: "Native HTTP",
  webhook: "Generic webhook",
  prometheus: "Prometheus remote write",
  otlp_metrics: "OTLP/HTTP metrics",
  otlp_traces: "OTLP/HTTP traces",
  otlp_logs: "OTLP/HTTP logs",
  loki: "Loki push",
  syslog: "Syslog (UDP/TCP/TLS)",
  agent_logs: "Agent log tail",
  sentry_traces: "Sentry transactions",
  sentry_logs: "Sentry logs",
  scrape: "Built-in scraper",
  push: "Push heartbeats",
};

const fmtBytes = (n: number) => (n >= 1 << 20 ? `${(n / (1 << 20)).toFixed(1)} MiB` : n >= 1 << 10 ? `${(n / (1 << 10)).toFixed(1)} KiB` : `${n} B`);
const fmtNum = new Intl.NumberFormat("en");

/** Which package carries each signal, per language. Crowsnest speaks the wire protocols, so these are the vendors' own SDKs. */
type Signal = { id: string; label: string; module: ModuleId | null; pkg: Partial<Record<Lang, string>> };
const SIGNALS: Signal[] = [
  {
    id: "beat",
    label: "Heartbeats from jobs",
    module: null,
    pkg: { shell: "curl", go: "net/http", node: "fetch", python: "urllib", java: "java.net.http", dotnet: "HttpClient", ruby: "net/http", php: "file_get_contents", rust: "reqwest", browser: "fetch" },
  },
  {
    id: "errors",
    label: "Errors",
    module: "issues",
    pkg: { go: "sentry-go", node: "@sentry/node", python: "sentry-sdk", java: "io.sentry:sentry", dotnet: "Sentry", ruby: "sentry-ruby", php: "sentry/sentry", rust: "sentry", browser: "@sentry/browser" },
  },
  {
    id: "otel",
    label: "Traces and logs",
    module: "traces",
    pkg: { shell: "otel-cli", go: "go.opentelemetry.io/otel", node: "@opentelemetry/sdk-node", python: "opentelemetry-distro", java: "opentelemetry-javaagent", dotnet: "OpenTelemetry.Exporter.OpenTelemetryProtocol", ruby: "opentelemetry-sdk", php: "open-telemetry/sdk", rust: "opentelemetry-otlp", browser: "@opentelemetry/sdk-trace-web" },
  },
  {
    id: "metrics",
    label: "Metrics",
    module: "metrics",
    pkg: { go: "prometheus/client_golang", node: "prom-client", python: "prometheus-client", java: "micrometer-registry-prometheus", dotnet: "prometheus-net", ruby: "prometheus-client", php: "promphp/prometheus_client_php", rust: "prometheus" },
  },
  {
    id: "events",
    label: "Custom events and usage",
    module: "events",
    pkg: { shell: "curl", go: "posthog-go", node: "posthog-node", python: "posthog", java: "posthog-java", dotnet: "PostHog", ruby: "posthog-ruby", php: "posthog/posthog-php", rust: "reqwest", browser: "posthog-js" },
  },
  { id: "replay", label: "Session replays", module: "sessions", pkg: { browser: "posthog-js" } },
  { id: "reports", label: "Customer reports", module: "inbox", pkg: { browser: "Sentry feedback widget or the crowsnest snippet" } },
];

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
  const m = module ? moduleById[module] : null;
  if (!m || m.live) return <span className="pill up">Works now</span>;
  return <span className="pill">Arrives {m.phase}</span>;
}

function LiveSources() {
  const sourcesQ = useIngestSources();
  const sources = sourcesQ.data?.sources ?? [];
  const spool = sourcesQ.data?.spool;
  const rows = ["posthog", "segment", "http", "webhook", "prometheus", "otlp_metrics", "otlp_traces", "otlp_logs", "loki", "syslog", "agent_logs", "sentry_traces", "sentry_logs", "scrape", "push"].map((src) => {
    const found = sources.find((s) => s.source === src);
    return found ?? { source: src, acceptedCount: 0, droppedCount: 0, lastSeenAt: null, lastDropReason: "", updatedAt: "" };
  });

  return (
    <Card
      title="Live sources"
      sub="Accepted and dropped counts per protocol for this project."
      action={
        spool ? (
          <span className={spool.dropped > 0 || spool.pendingBytes > 0 ? "pill warn font-mono text-[11px]" : "pill font-mono text-[11px]"}>
            <Pennant status={spool.dropped > 0 || spool.pendingBytes > 0 ? "warn" : "up"} size={11} />
            Spool: {fmtBytes(spool.pendingBytes)} pending, {fmtNum.format(spool.drained)} drained, {spool.segments} seg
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
                <b className="text-[13px] font-medium">{SOURCE_LABELS[s.source] ?? s.source}</b>
                <span className={s.acceptedCount > 0 ? "pill up" : "pill"}>{s.acceptedCount > 0 ? "Active" : "Idle"}</span>
              </div>
              <div className="mt-2 flex items-baseline gap-3 text-[12.5px] tabular-nums">
                <span>
                  <b className="text-foreground">{fmtNum.format(s.acceptedCount)}</b> <span className="text-text-3">accepted</span>
                </span>
                <span>
                  <b className={s.droppedCount > 0 ? "text-danger-foreground" : "text-foreground"}>{fmtNum.format(s.droppedCount)}</b> <span className="text-text-3">dropped</span>
                </span>
              </div>
              <div className="mt-1.5 truncate text-[11.5px] text-text-3">
                {s.lastSeenAt ? `Last seen ${formatShort(parseDate(s.lastSeenAt))}` : "No batches yet"}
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
          <DialogTitle>Create ingest key</DialogTitle>
          <DialogDescription>Scoped to this project only. The cni_ secret is shown once.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">
            Name
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Production web app" maxLength={120} />
          </label>
          <div className="grid gap-1.5 text-[13px] font-medium">
            <span>Protocols</span>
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
            Rate limit (events/min)
            <Input type="number" min={1} max={10000000} value={rate} onChange={(e) => setRate(e.target.value)} className="font-mono tabular-nums" />
          </label>
          {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button disabled={!name.trim() || !protocols.length || create.isPending} onClick={() => void submit()}>
            Create key
          </Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function IngestKeysSection() {
  const app = useApp();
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
          <IconKey size={15} /> Ingest keys
        </span>
      }
      sub="Dedicated cni_ keys for event and webhook intake with per-key rate limits and instant rotation."
      action={
        <Button size="sm" variant="outline" onClick={() => setAddOpen(true)}>
          <IconPlus /> New ingest key
        </Button>
      }
    >
      {revealed && (
        <div className="mb-3 rounded-lg border border-line-2 bg-raise-2 p-3">
          <div className="flex flex-wrap items-center justify-between gap-2">
            <span className="text-[12.5px] font-medium">Copy secret for {revealed.name} now (shown once)</span>
            <Button size="sm" variant="ghost" onClick={() => setRevealed(null)}>Dismiss</Button>
          </div>
          <div className="mt-2 flex items-center gap-2">
            <code className="mono min-w-0 flex-1 truncate rounded bg-background px-2.5 py-1.5 text-xs">{revealed.secret}</code>
            <Copy text={revealed.secret} label="ingest key" />
          </div>
        </div>
      )}
      {keysQ.error ? (
        <p className="m-0 text-[13px] text-danger-foreground">{keysQ.error.message}</p>
      ) : keys.length === 0 ? (
        <p className="m-0 py-3 text-[13px] text-text-3">No dedicated ingest keys yet. Existing cn_ API keys with events:write also continue to work.</p>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {keys.map((k) => (
            <div key={k.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 font-medium">
                  <span className="truncate">{k.name}</span>
                  <code className="mono text-[11.5px] text-text-3">{k.prefix}...</code>
                  {k.revokedAt ? <span className="pill down">Revoked</span> : <span className="pill up">Active</span>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-3">
                  <span>Protocols: {k.protocols.join(", ")}</span>
                  <span>Limit: {fmtNum.format(k.rateLimitPerMin)}/min</span>
                  {k.lastUsedAt && <span>Used {formatShort(parseDate(k.lastUsedAt))}</span>}
                </div>
              </div>
              {!k.revokedAt && (
                <div className="flex items-center gap-1.5">
                  <Button
                    size="sm"
                    variant="ghost"
                    disabled={rotate.isPending}
                    onClick={async () => {
                      if (await app.confirm({ title: `Rotate ${k.name}?`, body: "The previous secret stops working immediately.", action: "Rotate", danger: true })) {
                        const res = await rotate.mutateAsync(k.id);
                        setRevealed({ name: res.key.name, secret: res.secret });
                        app.toast("Ingest key rotated", { tone: "up" });
                      }
                    }}
                  >
                    <IconRefresh size={14} /> Rotate
                  </Button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={`Revoke ${k.name}`}
                    className="text-danger-foreground"
                    disabled={revoke.isPending}
                    onClick={async () => {
                      if (await app.confirm({ title: `Revoke ${k.name}?`, body: "Clients using this key will receive 401 immediately.", action: "Revoke", danger: true })) {
                        await revoke.mutateAsync(k.id);
                        app.toast("Ingest key revoked", { tone: "up" });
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
          <DialogTitle>New webhook mapping</DialogTitle>
          <DialogDescription>Accept arbitrary JSON payloads at /ingest/webhook/&lt;slug&gt; and map dotted paths into events.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <label className="grid gap-1.5 text-[13px] font-medium">
            Name
            <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="Stripe events" maxLength={120} />
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            Slug
            <Input value={slug} onChange={(e) => setSlug(e.target.value.toLowerCase())} placeholder="stripe" className="font-mono" maxLength={63} />
          </label>
          <div className="grid gap-3 sm:grid-cols-2">
            <label className="grid gap-1.5 text-[13px] font-medium">
              Event name path
              <Input value={eventField} onChange={(e) => setEventField(e.target.value)} className="font-mono" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Fallback event name
              <Input value={eventDefault} onChange={(e) => setEventDefault(e.target.value)} />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Sender / distinct path
              <Input value={distinctField} onChange={(e) => setDistinctField(e.target.value)} className="font-mono" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Timestamp path
              <Input value={timeField} onChange={(e) => setTimeField(e.target.value)} className="font-mono" />
            </label>
          </div>
          {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button disabled={!name.trim() || !slug.trim() || create.isPending} onClick={() => void submit()}>Create mapping</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function WebhookMappingsSection({ origin }: { origin: string }) {
  const app = useApp();
  const mappingsQ = useWebhookMappings();
  const update = useUpdateWebhookMapping();
  const del = useDeleteWebhookMapping();
  const [addOpen, setAddOpen] = useState(false);
  const mappings = mappingsQ.data ?? [];

  return (
    <Card
      title={
        <span className="inline-flex items-center gap-2">
          <IconWebhook size={15} /> Generic JSON webhooks
        </span>
      }
      sub="Map custom webhook payloads into project events using dotted paths. Authenticate with a Bearer cni_ or cn_ key."
      action={
        <Button size="sm" variant="outline" onClick={() => setAddOpen(true)}>
          <IconPlus /> New mapping
        </Button>
      }
    >
      {mappingsQ.error ? (
        <p className="m-0 text-[13px] text-danger-foreground">{mappingsQ.error.message}</p>
      ) : mappings.length === 0 ? (
        <p className="m-0 py-3 text-[13px] text-text-3">No webhook mappings yet.</p>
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
                  <Copy text={curl} label={`curl for ${m.slug}`} />
                  <button
                    type="button"
                    role="switch"
                    aria-checked={m.enabled}
                    aria-label={`Enable ${m.name}`}
                    className="switch"
                    onClick={() => update.mutate({ id: m.id, body: { enabled: !m.enabled } })}
                  >
                    <i />
                  </button>
                  <Button
                    size="icon-sm"
                    variant="ghost"
                    aria-label={`Delete ${m.name}`}
                    className="text-danger-foreground"
                    disabled={del.isPending}
                    onClick={async () => {
                      if (await app.confirm({ title: `Delete webhook ${m.name}?`, action: "Delete", danger: true })) {
                        await del.mutateAsync(m.id);
                        app.toast("Webhook mapping deleted", { tone: "up" });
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
  const [lang, setLang] = useState<Lang>("shell");
  const uptimeEnabled = useModuleEnabled("uptime");
  const monitors = useMonitors(uptimeEnabled);
  const origin = window.location.origin;
  const push = (uptimeEnabled ? (monitors.data ?? []) : []).find((m) => m.type === "push");
  const token = push ? String((push.config as Record<string, unknown> | undefined)?.pushToken ?? "") : "";
  const pushUrl = token ? `${origin}/api/v1/push/${token}` : `${origin}/api/v1/push/<token>`;
  const snippet = beat(lang, pushUrl);

  const today = [
    { name: "Heartbeat push", what: push ? `Your check "${push.name}" goes down when this URL stops being called.` : "Create a push check and call its URL from cron jobs, workers and backups.", code: pushUrl, to: "/monitors?add=1", cta: push ? "Open Uptime" : "Create a push check" },
    { name: "Custom events", what: "Any event with any properties. Point a PostHog SDK here, a Segment SDK at /ingest/segment/v1/batch, or POST to /api/v1/events, with a cni_ ingest key or cn_ token.", code: `${origin}/ingest/posthog`, to: "/events", cta: "Open Events" },
    { name: "Prometheus remote write", what: "Push Prometheus 1.0 or 2.0 snappy protobuf series with a cni_ metrics key or cn_ metrics:write token.", code: `${origin}/api/v1/write`, to: "/metrics", cta: "Open Metrics" },
    { name: "OTLP/HTTP metrics", what: "Send OpenTelemetry gauges, sums and histograms (protobuf or JSON, optional gzip) into the embedded TSDB.", code: `${origin}/otlp/v1/metrics`, to: "/metrics", cta: "Open Metrics" },
    { name: "OTLP/HTTP traces and logs", what: "Send OpenTelemetry spans and logs (protobuf or JSON, optional gzip) with OTEL_EXPORTER_OTLP_ENDPOINT and a cni_ traces/logs key when ClickHouse is configured.", code: `${origin}/otlp/v1/traces`, to: "/traces", cta: "Open Traces" },
    { name: "Loki push and syslog", what: "Point Alloy or Promtail at Loki push (JSON/gzip or snappy protobuf) with a cni_ logs key, or enable CROWSNEST_SYSLOG_UDP_ADDR / TCP_ADDR with an allowlist.", code: `${origin}/loki/api/v1/push`, to: "/logs", cta: "Open Logs" },
    { name: "Sentry envelopes", what: "Point an existing Sentry SDK DSN here for errors, releases, user feedback, and (with ClickHouse) transactions and logs.", code: `${origin}/api/<projectId>/envelope/`, to: "/issues", cta: "Open Issues" },
    { name: "crowsnest agent", what: "Single binary for host metrics, containers and optional log tailing (CROWSNEST_AGENT_LOG_FILES, DOCKER, JOURNALD). Dials out, no open port.", code: `CROWSNEST_AGENT_LOG_FILES=/var/log/*.log`, to: "/hosts", cta: "Open Hosts" },
    { name: "Support intake", what: "Email webhook, IMAP polling, feedback widget and snippet intake become Inbox conversations.", to: "/inbox", cta: "Open Inbox" },
    { name: "Prometheus scrape", what: "Check, domain, spool, TSDB and ingest state as Prometheus metrics. Send an API token with metrics:read as a Bearer header.", code: `${origin}/metrics`, to: "/settings?tab=api", cta: "Make a token" },
    { name: "MCP for agents", what: "Investigate incidents, checks, domains, traces, logs and service map from Claude, Cursor or any MCP client, with an mcp:read token.", code: `${origin}/api/v1/mcp`, to: "/settings?tab=api", cta: "Make a token" },
    { name: "REST API", what: "Everything the app does, described in OpenAPI 3.1. Tokens carry per-area scopes.", code: `${origin}/openapi.yaml`, href: `${origin}/openapi.yaml`, cta: "Open the spec" },
    { name: "Calendar feed", what: "Renewals, certificate expiry and maintenance in any calendar app.", code: `${origin}/api/v1/calendar.ics`, to: "/calendar", cta: "Open Calendar" },
    { name: "Uptime Kuma import", what: "Bring checks, tags and notification settings over from an Uptime Kuma backup file.", to: "/settings?tab=import", cta: "Import a backup" },
  ];

  const soon: { name: string; what: string; module: ModuleId }[] = [
    { name: "PostHog replays", what: "Session recordings from posthog-js, next to the events it already sends here.", module: "sessions" },
  ];

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Integrations</h1>
          <p>Crowsnest speaks the protocols your code already uses, so you install the vendors' own SDKs and point them here. Manage live sources, ingest keys and webhook mappings below. Where alerts go is set in <Link to="/alerts">Alerts and on-call</Link>.</p>
        </div>
      </div>

      <LiveSources />
      <IngestKeysSection />
      <WebhookMappingsSection origin={origin} />

      <Card title="Pick your stack" action={<span className="sub">One server for every signal</span>} pad={false}>
        <div className="lang-pick">
          <Seg label="Language" items={LANGS} value={lang} onChange={setLang} size="sm" />
        </div>
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">Signal</th>
                <th scope="col">Install</th>
                <th scope="col" className="hide-sm">
                  Lands in
                </th>
                <th scope="col" style={{ textAlign: "right" }}>
                  Status
                </th>
              </tr>
            </thead>
            <tbody>
              {SIGNALS.map((s) => {
                const pkg = s.pkg[lang];
                const home = s.module ? moduleById[s.module].label : "Uptime";
                return (
                  <tr key={s.id} data-none={!pkg || undefined}>
                    <th scope="row">{s.label}</th>
                    <td>{pkg ? <code className="pkg">{pkg}</code> : <span className="sub">None yet; use the HTTP API</span>}</td>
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
            <b>Works now:</b> tell crowsnest a job ran. {push ? `This is the URL of your push check "${push.name}".` : "Create a push check to get your own URL."}
          </p>
          <div className="code">
            <pre className="mono" role="region" aria-label="Integration code sample" tabIndex={0}>{snippet}</pre>
            <Copy text={snippet} label="snippet" />
          </div>
        </div>
      </Card>

      <Card title="Works today" pad={false}>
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

      <Card title="Arriving next" pad={false}>
        <ul className="soon-grid">
          {soon.map((i) => (
            <li key={i.name} className="soon-card">
              <div className="soon-card-h">
                <b>{i.name}</b>
                <Status module={i.module} />
              </div>
              <p>{i.what}</p>
            </li>
          ))}
        </ul>
      </Card>
    </div>
  );
}

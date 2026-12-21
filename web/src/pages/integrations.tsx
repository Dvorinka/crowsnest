import { IconExternalLink } from "@tabler/icons-react";
import { useState } from "react";
import { Link } from "react-router";

import { useMonitors } from "@/api/hooks";
import { Copy } from "@/components/pennant/copy";
import { Card, Seg } from "@/components/pennant/kit";
import { moduleById, type ModuleId } from "@/lib/modules";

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

/** Integrations: how data gets in, for any language. Alerts going out live in Alerts and on-call. */
export function IntegrationsPage() {
  const [lang, setLang] = useState<Lang>("shell");
  const monitors = useMonitors();
  const origin = window.location.origin;
  const push = (monitors.data ?? []).find((m) => m.type === "push");
  const token = push ? String((push.config as Record<string, unknown> | undefined)?.pushToken ?? "") : "";
  const pushUrl = token ? `${origin}/api/v1/push/${token}` : `${origin}/api/v1/push/<token>`;
  const snippet = beat(lang, pushUrl);

  const today = [
    { name: "Heartbeat push", what: push ? `Your check "${push.name}" goes down when this URL stops being called.` : "Create a push check and call its URL from cron jobs, workers and backups.", code: pushUrl, to: "/monitors?add=1", cta: push ? "Open Uptime" : "Create a push check" },
    { name: "Custom events", what: "Any event with any properties. Point a PostHog SDK here, or a Segment SDK at /ingest/segment, or POST to /api/v1/events, with a token that has events:write.", code: `${origin}/ingest/posthog`, to: "/events", cta: "Open Events" },
    { name: "Prometheus scrape", what: "Check and domain state as Prometheus metrics. Send an API token with the metrics:read scope as a Bearer header.", code: `${origin}/metrics`, to: "/settings?tab=api", cta: "Make a token" },
    { name: "MCP for agents", what: "Investigate incidents, checks and domains from Claude, Cursor or any MCP client, with an mcp:read token.", code: `${origin}/api/v1/mcp`, to: "/settings?tab=api", cta: "Make a token" },
    { name: "REST API", what: "Everything the app does, described in OpenAPI 3.1. Tokens carry per-area scopes.", code: `${origin}/openapi.yaml`, href: `${origin}/openapi.yaml`, cta: "Open the spec" },
    { name: "Calendar feed", what: "Renewals, certificate expiry and maintenance in any calendar app.", code: `${origin}/api/v1/calendar.ics`, to: "/calendar", cta: "Open Calendar" },
    { name: "Uptime Kuma import", what: "Bring checks, tags and notification settings over from an Uptime Kuma backup file.", to: "/settings?tab=import", cta: "Import a backup" },
  ];

  const soon: { name: string; what: string; module: ModuleId }[] = [
    { name: "OTLP over HTTP and gRPC", what: "Traces, logs and metrics from any OpenTelemetry SDK or Collector.", module: "traces" },
    { name: "Sentry envelopes", what: "Point an existing Sentry DSN here. Errors, releases and user feedback.", module: "issues" },
    { name: "Prometheus remote write", what: "Push from Prometheus, Grafana Alloy or VictoriaMetrics agents.", module: "metrics" },
    { name: "Loki push and syslog", what: "Keep your Promtail, Alloy or rsyslog setup and change one URL.", module: "logs" },
    { name: "crowsnest agent", what: "One binary for host metrics, containers and logs. Dials out, no open port.", module: "hosts" },
    { name: "PostHog replays", what: "Session recordings from posthog-js, next to the events it already sends here.", module: "sessions" },
    { name: "Support intake", what: "Email, chat widget and webhooks from your helpdesk become Inbox conversations.", module: "inbox" },
  ];

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Integrations</h1>
          <p>Crowsnest speaks the protocols your code already uses, so you install the vendors' own SDKs and point them here. Pick a language to see what each signal needs. Where alerts go is set in <Link to="/alerts">Alerts and on-call</Link>.</p>
        </div>
      </div>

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

      <Card title="Receivers on the way" action={<span className="sub">Ingest tokens with per-protocol scopes arrive in v1.1</span>}>
        <div className="soon">
          {soon.map((s) => (
            <div key={s.name} className="soon-i">
              <div>
                <b>{s.name}</b>
                <span className="pill">{moduleById[s.module].phase}</span>
              </div>
              <p>{s.what}</p>
            </div>
          ))}
        </div>
      </Card>
    </div>
  );
}

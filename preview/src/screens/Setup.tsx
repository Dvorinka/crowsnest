import { IconBook, IconCopy } from "@tabler/icons-react";
import { nav, labelOf } from "../Shell";
import { Pennant } from "../ui/kit";

type Info = { lead: string; body: string; code: string; cta: string };

const info: Record<string, Info> = {
  metrics: {
    lead: "Send metrics and query them with PromQL",
    body: "crowsnest stores Prometheus metrics and answers the Prometheus API, so Grafana and promtool work against it too. Point remote write here, or let crowsnest scrape your targets.",
    code: "remote_write:\n  - url: https://watch.kestrel.shop/api/v1/write\n    authorization:\n      credentials: cnin_metrics_4Kd...",
    cta: "Add a scrape target",
  },
  dashboards: {
    lead: "Bring your Grafana dashboards",
    body: "Drop a dashboard JSON export here. Prometheus panels, variables and rows come across; anything else arrives as a note with the original attached.",
    code: "curl -H 'Authorization: Bearer $GRAFANA_TOKEN' \\\n  https://grafana.internal/api/dashboards/uid/node-full \\\n  > node-full.json",
    cta: "Import dashboard JSON",
  },
  replays: {
    lead: "See what people saw",
    body: "Session replays come from posthog-js. Turn recording on and every input and text is masked by default.",
    code: "posthog.init('phc_kestrel_web', {\n  api_host: 'https://watch.kestrel.shop',\n  session_recording: { maskAllInputs: true },\n})",
    cta: "Turn on recording",
  },
  alerts: {
    lead: "One place for every alert",
    body: "Write rules over metrics, logs, errors, checks and product events. Alerts on related services join one incident, so one problem pages once.",
    code: "alert: CheckoutSlow\nexpr: histogram_quantile(0.95, rate(http_request_duration_seconds_bucket{route=\"/checkout\"}[5m])) > 1\nfor: 3m",
    cta: "New alert rule",
  },
  oncall: {
    lead: "Know who is on watch",
    body: "Build a rota with 8, 12 or 24 hour shifts, add overrides, and say who is paged next when nobody answers.",
    code: "crowsnest import pagerduty --schedule PXR41QZ",
    cta: "Create a rota",
  },
  sources: {
    lead: "Everything that sends data here",
    body: "Sentry SDKs, OpenTelemetry, Prometheus, posthog-js, Loki and the crowsnest agent all send here. Change an endpoint, keep your code.",
    code: "SENTRY_DSN=https://4f1c@watch.kestrel.shop/3\nOTEL_EXPORTER_OTLP_ENDPOINT=https://watch.kestrel.shop/otlp",
    cta: "Add a source",
  },
  settings: {
    lead: "Settings",
    body: "Users and roles, single sign-on, notification channels, retention and backups.",
    code: "crowsnest apply crowsnest.yaml --dry-run",
    cta: "Invite people",
  },
};

export function Setup({ id }: { id: string }) {
  const it = info[id] ?? info.settings!;
  const item = nav.flatMap((g) => g.items).find((i) => i.id === id);
  const Icon = item?.icon;
  return (
    <div className="page" style={{ alignItems: "center", paddingTop: 72 }}>
      <section style={{ maxWidth: 620, width: "100%", textAlign: "center" }}>
        <div style={{ position: "relative", width: 76, height: 76, margin: "0 auto", borderRadius: 20, display: "grid", placeItems: "center", background: "var(--raise)", border: "1px solid var(--line-2)" }}>
          {Icon && <Icon size={32} stroke={1.4} className="dim" />}
          <span style={{ position: "absolute", right: -8, top: -10 }}>
            <Pennant status="off" size={22} />
          </span>
        </div>
        <div className="muted" style={{ marginTop: 22 }}>{labelOf(id)}</div>
        <h1 style={{ margin: "6px 0 0", fontSize: 32, lineHeight: 1.1, fontWeight: 600, letterSpacing: "-0.035em" }}>{it.lead}</h1>
        <p style={{ margin: "12px auto 0", color: "var(--text-2)", fontSize: 15.5, maxWidth: 540 }}>{it.body}</p>
        <div style={{ position: "relative", textAlign: "left", marginTop: 26, borderRadius: 12, border: "1px solid var(--line-2)", background: "var(--raise)", padding: "14px 48px 14px 16px" }}>
          <pre className="mono" style={{ margin: 0, whiteSpace: "pre-wrap", overflowWrap: "anywhere", lineHeight: 1.7, color: "var(--text-2)" }}>{it.code}</pre>
          <button type="button" className="btn sm ghost" aria-label="Copy" style={{ position: "absolute", top: 10, right: 10, padding: "0 7px" }}>
            <IconCopy size={14} />
          </button>
        </div>
        <div style={{ display: "flex", gap: 8, justifyContent: "center", marginTop: 20 }}>
          <button type="button" className="btn pri">{it.cta}</button>
          <a className="btn ghost" href="#sources"><IconBook size={15} />Read the guide</a>
        </div>
      </section>
    </div>
  );
}

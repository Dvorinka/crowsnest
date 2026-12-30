import { randomBytes } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import type { Plugin } from "vite";

import type { components } from "../src/api/schema";

import { sampleHistory, sampleHosts } from "./hosts.ts";
import { eventSchema, ingestEvents, listEvents, queryEvents } from "./events.ts";
import { domains as fixtureDomains, incidents as fixtureIncidents, monitors as fixtureMonitors, NOW as fixtureNow } from "../src/fixtures.ts";

type Obj = Record<string, unknown>;
type Handler = (req: IncomingMessage, res: ServerResponse) => Promise<void>;

const DAY = 86_400_000;
const shift = (date: Date) => new Date(date.getTime() + Date.now() - fixtureNow.getTime());
const iso = (date: Date) => shift(date).toISOString();
const nowISO = () => new Date().toISOString();
const id = (prefix: string) => `${prefix}_mock_${randomBytes(5).toString("hex")}`;

const user = { id: "usr_mock_owner", email: "ops@kestrel.shop", name: "Alex Rivera", role: "owner", createdAt: iso(new Date(fixtureNow.getTime() - 180 * DAY)) };
const users = new Map<string, components["schemas"]["User"]>([[user.id, { ...user, role: "owner" }]]);
const settings = {
  orgName: "Kestrel Supply",
  publicUrl: "http://localhost:5173",
  domainRecheckSeconds: 21600,
  retentionDays: 90,
  quietHours: {},
  updatedAt: nowISO(),
};

type RuntimeDef = { key: string; type: string; group: string; default: string; description: string; secret?: boolean; hot?: boolean; enum?: string[]; unit?: string };
const runtimeGroups = [
  { id: "general", label: "General" },
  { id: "network", label: "Network and targets" },
  { id: "domains", label: "Domains" },
  { id: "storage", label: "Storage and spool" },
  { id: "metrics", label: "Metrics" },
  { id: "telemetry", label: "Telemetry and ClickHouse" },
  { id: "ingest", label: "Ingest and syslog" },
  { id: "notifications", label: "Email notifications" },
  { id: "auth", label: "Single sign-on" },
];
const runtimeDefinitions: RuntimeDef[] = [
  { key: "CROWSNEST_PUBLIC_URL", type: "url", group: "general", default: "", hot: true, description: "Public base URL used in notification links, ICS feeds and status pages." },
  { key: "CROWSNEST_LOG_LEVEL", type: "enum", group: "general", default: "info", enum: ["debug", "info", "warn", "error"], description: "Process log level." },
  { key: "CROWSNEST_SECURE_COOKIES", type: "bool", group: "general", default: "false", hot: true, description: "Force Secure cookies even behind a TLS-terminating proxy." },
  { key: "CROWSNEST_CHROMIUM_PATH", type: "string", group: "general", default: "", hot: true, description: "Optional local Chromium binary for domain screenshots." },
  { key: "CROWSNEST_DNS_RESOLVER", type: "hostport", group: "network", default: "1.1.1.1:53", hot: true, description: "DNS resolver address used for domain intelligence and verification." },
  { key: "CROWSNEST_ALLOW_PRIVATE_TARGETS", type: "bool", group: "network", default: "false", hot: true, description: "Allow probes, checks and outbound requests to reach private addresses." },
  { key: "CROWSNEST_MMDB_ASN", type: "string", group: "network", default: "", description: "Path to an offline MaxMind ASN database." },
  { key: "CROWSNEST_MMDB_CITY", type: "string", group: "network", default: "", description: "Path to an offline MaxMind City database." },
  { key: "CROWSNEST_CRTSH_ENABLED", type: "bool", group: "domains", default: "true", description: "Use the crt.sh certificate transparency source for subdomain discovery." },
  { key: "CROWSNEST_RDAP_ENABLED", type: "bool", group: "domains", default: "true", description: "Use RDAP for domain registration lookups." },
  { key: "CROWSNEST_BLOB_URL", type: "bloburl", group: "storage", default: "", description: "S3-compatible blob store URL. Empty keeps local disk." },
  { key: "CROWSNEST_SPOOL_DIR", type: "string", group: "storage", default: "", description: "Directory for the durable ingest spool. Defaults to <dataDir>/spool." },
  { key: "CROWSNEST_SPOOL_MAX_BYTES", type: "bytes", group: "storage", default: "2GiB", unit: "bytes", description: "Maximum spool size before back-pressure." },
  { key: "CROWSNEST_METRICS_DIR", type: "string", group: "storage", default: "", description: "Directory for the embedded metrics TSDB." },
  { key: "CROWSNEST_METRICS_RETENTION", type: "duration", group: "metrics", default: "30d", unit: "duration", description: "Embedded TSDB retention window." },
  { key: "CROWSNEST_METRICS_MAX_BYTES", type: "bytes", group: "metrics", default: "10GiB", unit: "bytes", description: "Embedded TSDB size cap." },
  { key: "CROWSNEST_METRICS_MAX_SERIES_PER_METRIC", type: "int", group: "metrics", default: "50000", description: "Maximum active series per metric name." },
  { key: "CROWSNEST_METRICS_REMOTE_WRITE_URL", type: "url", group: "metrics", default: "", description: "Remote metrics write URL; must be set with the query URL." },
  { key: "CROWSNEST_METRICS_REMOTE_QUERY_URL", type: "url", group: "metrics", default: "", description: "Remote metrics query URL; must be set with the write URL." },
  { key: "CROWSNEST_SCRAPE_FILE_SD_ROOTS", type: "pathlist", group: "metrics", default: "", description: "Colon-separated absolute directories for file service discovery." },
  { key: "CROWSNEST_SCRAPE_DOCKER_SD_SOCKETS", type: "pathlist", group: "metrics", default: "", description: "Colon-separated absolute Docker socket paths." },
  { key: "CROWSNEST_CLICKHOUSE_URL", type: "url", group: "telemetry", default: "", secret: true, description: "Optional ClickHouse write URL. PostgreSQL remains the default when empty." },
  { key: "CROWSNEST_CLICKHOUSE_READ_URL", type: "url", group: "telemetry", default: "", secret: true, description: "Optional read-only ClickHouse URL." },
  { key: "CROWSNEST_INBOX_IMAP_URL", type: "url", group: "telemetry", default: "", secret: true, description: "Optional IMAP mailbox URL for inbound Inbox email." },
  { key: "CROWSNEST_SYSLOG_UDP_ADDR", type: "hostport", group: "ingest", default: "", description: "Optional syslog UDP listen address." },
  { key: "CROWSNEST_SYSLOG_TCP_ADDR", type: "hostport", group: "ingest", default: "", description: "Optional syslog TCP listen address." },
  { key: "CROWSNEST_SYSLOG_ALLOWLIST", type: "cidrlist", group: "ingest", default: "", description: "Comma-separated source IPs or CIDRs allowed to send syslog." },
  { key: "CROWSNEST_SYSLOG_PROJECT", type: "string", group: "ingest", default: "proj_default", description: "Project id that receives ingested syslog events." },
  { key: "CROWSNEST_SYSLOG_TLS_CERT", type: "string", group: "ingest", default: "", description: "Optional TLS certificate file for syslog." },
  { key: "CROWSNEST_SYSLOG_TLS_KEY", type: "string", group: "ingest", default: "", description: "Optional TLS key file for syslog." },
  { key: "CROWSNEST_SYSLOG_TLS_CA", type: "string", group: "ingest", default: "", description: "Optional TLS CA file for syslog." },
  { key: "SMTP_URL", type: "url", group: "notifications", default: "", secret: true, hot: true, description: "Optional outbound email SMTP URL." },
  { key: "OIDC_ISSUER", type: "url", group: "auth", default: "", hot: true, description: "Optional OIDC issuer URL." },
  { key: "OIDC_CLIENT_ID", type: "string", group: "auth", default: "", hot: true, description: "OIDC client id." },
  { key: "OIDC_CLIENT_SECRET", type: "string", group: "auth", default: "", secret: true, hot: true, description: "OIDC client secret." },
];
const runtimeBootstrap = [
  { name: "DATABASE_URL", reason: "Needed before the database or settings table exists." },
  { name: "CROWSNEST_SECRET_KEY", reason: "Decrypts sealed overrides and signs sessions." },
  { name: "CROWSNEST_ADDR", reason: "HTTP listen address is needed before the API exists." },
  { name: "CROWSNEST_DATA_DIR", reason: "Root data directory feeds derived defaults and local stores." },
  { name: "CROWSNEST_ROLES", reason: "Selects which process roles this binary runs." },
  { name: "CROWSNEST_ENV_FILE", reason: "Selects the managed ENV file path itself." },
  { name: "CROWSNEST_AGENT_TOKEN", reason: "Per-agent process credential." },
  { name: "CROWSNEST_PROBE_TOKEN", reason: "Per-probe process credential." },
];
const runtimeEnvValues: Record<string, string> = { CROWSNEST_PUBLIC_URL: "http://localhost:5173" };
const runtimeOverrides = new Map<string, string>();
const runtimeSyncState = { path: "/etc/crowsnest/crowsnest.env", lastSyncedAt: nowISO(), lastError: "" };
function runtimeEnvSync() {
  return { path: runtimeSyncState.path, status: "synced", lastSyncedAt: runtimeSyncState.lastSyncedAt, driftedKeys: [] as string[], pendingKeys: [] as string[] };
}
function runtimeSource(key: string) {
  if (runtimeOverrides.has(key)) return "override";
  if (runtimeEnvValues[key]) return "env";
  return "default";
}
function runtimeEffective(key: string, def: RuntimeDef) {
  if (runtimeOverrides.has(key)) return runtimeOverrides.get(key)!;
  if (runtimeEnvValues[key]) return runtimeEnvValues[key]!;
  return def.default;
}
function runtimeEntry(def: RuntimeDef) {
  const source = runtimeSource(def.key);
  const value = runtimeEffective(def.key, def);
  return {
    key: def.key, env: def.key, type: def.type, group: def.group, description: def.description, default: def.default,
    value: def.secret ? null : value, isSet: value !== "", source, secret: Boolean(def.secret), overrideSet: runtimeOverrides.has(def.key),
    hotReload: Boolean(def.hot), restartRequired: !def.hot, bootstrapOnly: false, drift: false,
    ...(def.enum ? { enum: def.enum } : {}), ...(def.unit ? { unit: def.unit } : {}),
  };
}
function runtimeDefinition(key: string) {
  return runtimeDefinitions.find((def) => def.key === key);
}
function runtimeValidate(def: RuntimeDef, raw: string) {
  const value = raw.trim();
  if (value.length > 4096) return "value is too long";
  if (def.type === "bool" && value && value !== "true" && value !== "false") return "use true or false";
  if (def.type === "enum" && !def.enum?.includes(value)) return `use one of ${(def.enum ?? []).join(", ")}`;
  if (def.type === "int" && value && !/^\d+$/.test(value)) return "use an integer";
  if (def.type === "bytes" && value && !/^\d+(KiB|MiB|GiB|KB|MB|GB)?$/.test(value)) return "use a positive byte size such as 512MiB";
  if (def.type === "duration" && value && !/^(\d+d|\d+(h|m|s))$/.test(value)) return "use a positive duration such as 30d";
  if (def.type === "hostport" && value && !/^[^:\s]+:\d+$/.test(value)) return "use host:port";
  if (def.type === "url" && value && !/^[a-z][a-z0-9+.-]*:\/\/[^\s/]+/i.test(value)) return "use an absolute URL such as https://host";
  if (def.type === "bloburl" && value && !/^s3:\/\/[^\s/]+\/[^\s/]+/i.test(value)) return "use an s3://endpoint/bucket URL or leave empty";
  return "";
}

const healthOf = (expiry: Date, certExpiry: Date, verified: boolean) => {
  if (!verified) return "unverified";
  const days = Math.min(Math.ceil((shift(expiry).getTime() - Date.now()) / DAY), Math.ceil((shift(certExpiry).getTime() - Date.now()) / DAY));
  if (days < 0) return "expired";
  if (days <= 14) return "critical";
  if (days <= 45) return "soon";
  return "healthy";
};

function snapshot(section: string, data: Obj) {
  return { section, state: "confirmed", data, hash: randomBytes(8).toString("hex"), fetchedAt: nowISO() };
}

function apiDomain(source: (typeof fixtureDomains)[number]) {
  return {
    id: `dom_mock_${source.name.replaceAll(".", "_")}`,
    name: source.name,
    unicodeName: source.name,
    registrable: source.name,
    tags: source.tags,
    verificationToken: `mock-${source.name}`,
    verificationMethod: source.verified ? "dns-txt" : null,
    verified: source.verified,
    verifiedAt: source.verified ? iso(new Date(fixtureNow.getTime() - 90 * DAY)) : null,
    archived: false,
    domainThresholds: [30, 14, 7, 1],
    certThresholds: [14, 7, 3, 1],
    createdAt: iso(source.registeredAt),
    updatedAt: nowISO(),
  };
}

function domainData(source: (typeof fixtureDomains)[number]) {
  const domain = apiDomain(source);
  const expiry = iso(source.expiresAt);
  const certExpiry = iso(source.certExpiresAt);
  const providers = { registrar: source.registrar, dns: source.dns, hosting: source.hosting, email: source.email, ca: source.ca };
  const [city, country] = source.location.split(", ");
  const snapshots = {
    registration: snapshot("registration", {
      registrar: source.registrar,
      registeredAt: iso(source.registeredAt),
      expiresAt: expiry,
      updatedAt: iso(source.updatedAt),
      autoRenew: source.autoRenew,
      dnssec: source.dnssec,
      status: source.status,
      nameservers: source.nameservers,
      source: "rdap",
      raw: { mock: true, registrar: source.registrar, status: source.status },
    }),
    dns: snapshot("dns", { records: source.records, nameservers: source.nameservers, dnssec: source.dnssec, resolver: "mock resolver" }),
    tls: snapshot("tls", {
      chain: [{ subject: source.name, issuer: source.ca, commonName: source.name, sans: [source.name, `www.${source.name}`], notBefore: iso(source.certIssuedAt), notAfter: certExpiry, serial: "mock" }],
      issuer: source.ca,
      sans: [source.name, `www.${source.name}`],
      notBefore: iso(source.certIssuedAt),
      notAfter: certExpiry,
      verified: true,
    }),
    hosting: snapshot("hosting", {
      ips: [{ ip: source.ips[0], asn: source.asn.split(" ")[0], asOrg: source.asn.split(" ").slice(1).join(" "), city, country }],
      locations: source.location === "Prague, CZ" ? [{ ip: source.ips[0], city, country, lat: 50.08, lon: 14.42 }] : [],
      asn: source.asn.split(" ")[0],
      asOrg: source.asn.split(" ").slice(1).join(" "),
      location: source.location,
      provider: source.hosting,
    }),
    headers: snapshot("headers", {
      url: `https://${source.name}`,
      finalUrl: `https://${source.name}`,
      statusCode: 200,
      server: "nginx",
      headers: { "strict-transport-security": "max-age=31536000; includeSubDomains", "content-security-policy": "default-src 'self'", "x-frame-options": "DENY", "x-content-type-options": "nosniff", "referrer-policy": "strict-origin-when-cross-origin", "permissions-policy": "camera=(), microphone=()", server: "nginx" },
      securityHeaders: { "strict-transport-security": true, "content-security-policy": source.headersGrade !== "D", "x-frame-options": true, "x-content-type-options": true, "referrer-policy": true, "permissions-policy": source.headersGrade === "A+" },
      grade: source.headersGrade,
      redirects: [],
    }),
    seo: snapshot("seo", {
      url: `https://${source.name}`, finalUrl: `https://${source.name}`, statusCode: 200,
      title: `${source.name} - official site`, description: `Everything about ${source.name}, monitored by crowsnest.`,
      canonical: `https://${source.name}/`, robotsMeta: "index,follow", ogTitle: source.name, ogDescription: `Everything about ${source.name}.`,
      ogImage: `https://${source.name}/og.png`, twitterCard: "summary_large_image", lang: "en", h1Count: 1,
      robotsStatus: 200, robotsSnippet: "User-agent: *\nAllow: /", sitemapStatus: 200, sitemapUrls: 42, sitemapIsIndex: false, sitemapValid: true, sitemapUrl: `https://${source.name}/sitemap.xml`,
    }),
  };
  return { domain, expiry, certExpiry, health: healthOf(source.expiresAt, source.certExpiresAt, source.verified), providers, snapshots };
}

const domainReports = new Map(fixtureDomains.map((source) => [source.name, domainData(source)]));
const monitorType: Record<string, string> = { HTTPS: "http", Keyword: "keyword", TCP: "tcp", Ping: "ping", DNS: "dns", Push: "push", TLS: "tls" };
const monitors = fixtureMonitors.map((source) => ({
  id: `mon_mock_${source.id}`,
  name: source.name,
  type: monitorType[source.type] ?? "http",
  target: source.target,
  domainName: source.domain ?? null,
  status: source.status,
  intervalSeconds: source.interval,
  timeoutSeconds: 10,
  retries: 2,
  config: {},
  lastCheckAt: nowISO(),
  createdAt: iso(new Date(fixtureNow.getTime() - 120 * DAY)),
  updatedAt: nowISO(),
  uptime: source.uptime,
  recent: source.recent,
  history: source.history,
  latency: source.latency,
  avgMs: source.avgMs,
}));
const incidents = fixtureIncidents.map((source, index) => {
  const monitor = monitors.find((item) => item.id === `mon_mock_${source.monitorId}`);
  const started = new Date(Date.now() - (index + 1) * 3 * 3_600_000);
  const resolved = source.state === "resolved" ? new Date(started.getTime() + 7 * 60_000) : null;
  return {
    id: `inc_mock_${source.id}`,
    monitorId: monitor?.id ?? source.monitorId,
    monitorName: monitor?.name ?? source.monitorId,
    title: source.title,
    state: source.state,
    startedAt: started.toISOString(),
    resolvedAt: resolved?.toISOString() ?? null,
    durationSeconds: resolved ? Math.floor((resolved.getTime() - started.getTime()) / 1000) : undefined,
  };
});
const incidentEvents = new Map(incidents.map((incident) => [incident.id, [
  { id: 1, text: "Incident opened by the mock monitor state machine.", createdAt: incident.startedAt },
  ...(incident.resolvedAt ? [{ id: 2, text: "Recovered. Incident resolved.", createdAt: incident.resolvedAt }] : []),
]]));

const MOCK_MODULES = ["uptime", "domains", "status_pages", "hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox", "flags"] as const;
type MockModule = (typeof MOCK_MODULES)[number];

type MockProject = {
  id: string;
  workspaceId: string;
  name: string;
  slug: string;
  modules: Record<MockModule, boolean>;
};

const mockWorkspace = { id: "ws_mock", name: "Kestrel Supply", slug: "kestrel-supply", createdAt: nowISO() };

/** Two projects with different toggles, so the rail and settings can be told apart. */
const mockProjects: Record<string, MockProject> = {
  proj_mock_prod: {
    id: "proj_mock_prod",
    workspaceId: "ws_mock",
    name: "Production site",
    slug: "production-site",
    modules: { uptime: true, domains: true, status_pages: true, hosts: false, metrics: false, logs: false, traces: false, issues: false, sessions: false, analytics: false, inbox: false, flags: true },
  },
  proj_mock_staging: {
    id: "proj_mock_staging",
    workspaceId: "ws_mock",
    name: "Staging",
    slug: "staging",
    modules: { uptime: true, domains: false, status_pages: false, hosts: true, metrics: true, logs: false, traces: false, issues: false, sessions: false, analytics: false, inbox: false, flags: false },
  },
};

const mockFlags = new Map<string, Obj[]>([
  ["proj_mock_prod", [
    { id: "flg_mock_checkout", key: "new-checkout", name: "New checkout", description: "Rollout of the redesigned checkout flow.", type: "boolean", enabled: true, rolloutPercent: 25, variants: [], defaultVariant: "false", conditions: [{ property: "plan", operator: "equals", value: "pro" }], environments: {}, createdAt: nowISO(), updatedAt: nowISO() },
    { id: "flg_mock_pricing", key: "pricing-test", name: "Pricing test", description: "Control vs new pricing page.", type: "multivariate", enabled: true, rolloutPercent: 100, variants: [{ key: "control", rolloutPercent: 50 }, { key: "test", rolloutPercent: 50, payload: { price: 12 } }], defaultVariant: "control", conditions: [], environments: { staging: { enabled: false } }, createdAt: nowISO(), updatedAt: nowISO() },
  ]],
]);
const mockExperiments: Obj[] = [
  { id: "exp_mock_pricing", name: "Pricing page test", flagKey: "pricing-test", goalEvent: "purchase", minSample: 30, createdAt: nowISO(), updatedAt: nowISO() },
];
function mockFlagsFor(req: IncomingMessage) {
  return mockFlags.get(projectFor(req)) ?? [];
}
function mockFlagResults(exp: Obj, flag: Obj | undefined) {
  const variants = Array.isArray(flag?.variants) && (flag.variants as Obj[]).length > 0 ? (flag.variants as Obj[]) : [{ key: "control" }, { key: "test" }];
  const rows = variants.map((v, i) => {
    const exposures = 120 + i * 7;
    const conversions = i === 0 ? 18 : 31;
    const rate = conversions / exposures;
    return {
      key: String(v.key), exposures, conversions, conversionRate: rate,
      intervalLow: Math.max(0, rate - 0.07), intervalHigh: Math.min(1, rate + 0.07),
    };
  });
  const bf = 4.2;
  return {
    method: "beta-binomial-bayes-factor", prior: "beta(1,1)", bayesFactor: bf, threshold: 10,
    minSample: Number(exp.minSample ?? 30), verdict: "inconclusive", baseline: rows[0]?.key, challenger: rows[1]?.key,
    variants: rows, totalExposures: rows.reduce((sum, r) => sum + r.exposures, 0),
    notes: "Sequential Bayes factor (beta-binomial, Beta(1,1) priors); safe to read at any time without peeking adjustment. Verdict needs BF >= 10 and at least minSample exposures per arm.",
  };
}
const silences = new Map<string, components["schemas"]["AlertSilence"]>();
const defaultProjectId = "proj_mock_prod";
const selectedProjects = new Map<string, string>();
const mockStatusPages = new Map<string, Obj[]>([
  [defaultProjectId, [{
    id: "stp_mock",
    slug: "mock",
    title: "Kestrel Supply",
    groups: [
      { name: "Websites", monitorIds: [monitors[0]?.id, monitors[5]?.id, monitors[9]?.id].filter(Boolean) },
      { name: "Products", monitorIds: [monitors[2]?.id, monitors[3]?.id, monitors[1]?.id].filter(Boolean) },
    ],
    customCss: "",
    passwordProtected: false,
    private: false,
    createdAt: nowISO(),
    updatedAt: nowISO(),
  }]],
]);
const mockPagePasswords = new Map<string, string>();
const mockStatusSubscribers = new Map<string, Obj[]>([
  ["stp_mock", [
    { id: "sps_mock_1", email: "ada@kestrel.shop", confirmedAt: nowISO(), createdAt: nowISO(), updatedAt: nowISO() },
    { id: "sps_mock_2", email: "ops@kestrel.shop", confirmedAt: null, createdAt: nowISO(), updatedAt: nowISO() },
  ]],
]);
const mockSanitizeCss = (raw: string) => raw
  .replace(/<[^>]*>/g, "")
  .replace(/\/\*[\s\S]*?\*\//g, "")
  .split(/([{};])/)
  .filter((segment) => !/@import|javascript:|vbscript:|expression\(|behavior:|-moz-binding|url\(/i.test(segment))
  .join("")
  .trim();
const mockChangeEvents: Array<Obj & { projectId: string }> = [
  {
    id: "chg_mock_1",
    projectId: defaultProjectId,
    entityId: monitors[0] ? `ent_mon_${monitors[0].id}` : null,
    kind: "deploy",
    title: "Deploy v1.1.0-rc1",
    version: "v1.1.0-rc1",
    environment: "production",
    meta: {},
    occurredAt: new Date(Date.now() - 2 * 3_600_000).toISOString(),
    createdAt: new Date(Date.now() - 2 * 3_600_000).toISOString(),
  },
];
const mockIngestKeys: Array<Obj & { id: string; projectId: string }> = [
  {
    id: "ink_mock_1",
    projectId: defaultProjectId,
    name: "Coding assistant",
    prefix: "cni_mock_a1b",
    protocols: ["events", "webhook"],
    rateLimitPerMin: 120000,
    lastUsedAt: new Date(Date.now() - 4 * 60_000).toISOString(),
    rotatedAt: null,
    revokedAt: null,
    createdAt: new Date(Date.now() - 10 * DAY).toISOString(),
  },
];
const mockSourceStats = new Map<string, Obj[]>([
  [defaultProjectId, [
    { source: "posthog", acceptedCount: 14820, droppedCount: 3, lastSeenAt: new Date(Date.now() - 2 * 60_000).toISOString(), lastDropReason: "event too large", updatedAt: nowISO() },
    { source: "segment", acceptedCount: 4190, droppedCount: 0, lastSeenAt: new Date(Date.now() - 8 * 60_000).toISOString(), lastDropReason: "", updatedAt: nowISO() },
    { source: "prometheus", acceptedCount: 28400, droppedCount: 0, lastSeenAt: new Date(Date.now() - 30_000).toISOString(), lastDropReason: "", updatedAt: nowISO() },
    { source: "push", acceptedCount: 1440, droppedCount: 0, lastSeenAt: new Date(Date.now() - 15 * 60_000).toISOString(), lastDropReason: "", updatedAt: nowISO() },
  ]],
]);
const mockScrapeTargets: Array<Obj & { id: string; projectId: string }> = [
  {
    id: "scr_mock_1",
    projectId: "proj_mock_staging",
    name: "Staging node exporter",
    job: "node",
    url: "http://10.0.0.12:9100/metrics",
    intervalSeconds: 30,
    timeoutSeconds: 10,
    labels: { env: "staging" },
    hasBearerToken: false,
    enabled: true,
    lastScrapeAt: new Date(Date.now() - 22_000).toISOString(),
    lastStatus: "up",
    lastError: "",
    lastDurationMs: 14,
    lastSamples: 184,
    createdAt: new Date(Date.now() - 6 * DAY).toISOString(),
    updatedAt: nowISO(),
  },
  {
    id: "scr_mock_2",
    projectId: "proj_mock_staging",
    name: "API exporter",
    job: "api",
    url: "http://10.0.0.14:8080/metrics",
    intervalSeconds: 15,
    timeoutSeconds: 5,
    labels: { env: "staging", service: "api" },
    hasBearerToken: true,
    enabled: true,
    lastScrapeAt: new Date(Date.now() - 11_000).toISOString(),
    lastStatus: "up",
    lastError: "",
    lastDurationMs: 9,
    lastSamples: 92,
    createdAt: new Date(Date.now() - 4 * DAY).toISOString(),
    updatedAt: nowISO(),
  },
];
const mockAlertRules: Array<Obj & { id: string; projectId: string }> = [
  {
    id: "ar_mock_1", projectId: "proj_mock_prod", name: "Check is down for 2 minutes",
    kind: "uptime", expr: "", condition: "down", threshold: 2, forSeconds: 120, windowSeconds: 300,
    severity: "critical", enabled: true, channelId: "chan_mock_email", labels: {}, annotations: { summary: "A check has been down for two minutes." },
    state: "inactive", lastError: "", createdAt: new Date(Date.now() - 7 * DAY).toISOString(), updatedAt: nowISO(),
  },
  {
    id: "ar_mock_2", projectId: "proj_mock_prod", name: "Domain renewal is near",
    kind: "domain", expr: "", condition: "expiry_days", threshold: 14, forSeconds: 0, windowSeconds: 300,
    severity: "warn", enabled: true, channelId: "chan_mock_email", labels: {}, annotations: { summary: "A domain or certificate ends within 14 days." },
    state: "firing", lastEvalAt: nowISO(), lastValue: 9, lastError: "", createdAt: new Date(Date.now() - 7 * DAY).toISOString(), updatedAt: nowISO(),
  },
  {
    id: "ar_mock_3", projectId: "proj_mock_staging", name: "Staging API errors",
    kind: "errors", expr: "", condition: "count", threshold: 5, forSeconds: 60, windowSeconds: 300,
    severity: "warn", enabled: false, channelId: null, labels: {}, annotations: {},
    state: "inactive", lastError: "", createdAt: new Date(Date.now() - 3 * DAY).toISOString(), updatedAt: nowISO(),
  },
];
const mockQueryRules: Array<Obj & { id: string; projectId: string }> = [
  {
    id: "qr_mock_1", projectId: "proj_mock_prod", name: "Checkout errors spike",
    signal: "logs", queryText: "level:error service:checkout", condition: "count_above", threshold: 25,
    windowSeconds: 300, forSeconds: 120, severity: "critical", enabled: true, channelId: "chan_mock_email",
    state: "inactive", lastError: "", createdAt: new Date(Date.now() - 9 * DAY).toISOString(), updatedAt: nowISO(),
  },
];
const mockAlerts: Array<Obj & { id: string; projectId: string }> = [
  {
    id: "alt_mock_1", projectId: "proj_mock_prod", ruleId: "ar_mock_2", ruleName: "Domain renewal is near",
    fingerprint: "domain:meridian-pay.io", state: "firing", severity: "warn", title: "meridian-pay.io ends in 9 days",
    summary: "Certificate and registration both end soon.", value: 9, labels: {}, incidentId: null,
    firedAt: new Date(Date.now() - 40 * 60_000).toISOString(),
  },
  {
    id: "alt_mock_2", projectId: "proj_mock_prod", ruleId: "ar_mock_1", ruleName: "Check is down for 2 minutes",
    fingerprint: "check:mon_mock_m3", state: "resolved", severity: "critical", title: "invico API was down",
    summary: "HTTP 503 for 4 minutes.", value: 1, labels: {}, incidentId: null,
    firedAt: new Date(Date.now() - 5 * 60 * 60_000).toISOString(), resolvedAt: new Date(Date.now() - 4.8 * 60 * 60_000).toISOString(),
  },
];
const mockMetricAlerts: Array<Obj & { id: string; projectId: string }> = [
  {
    id: "mal_mock_1",
    projectId: "proj_mock_staging",
    name: "High API p95 latency",
    expr: "http_server_duration_ms > 1000",
    forSeconds: 120,
    severity: "critical",
    labels: { team: "platform" },
    annotations: { summary: "API latency exceeded 1s on staging" },
    channelId: null,
    enabled: true,
    state: "firing",
    pendingSince: new Date(Date.now() - 16 * 60_000).toISOString(),
    firingSince: new Date(Date.now() - 14 * 60_000).toISOString(),
    lastEvalAt: new Date(Date.now() - 15_000).toISOString(),
    lastValue: 1840,
    lastError: "",
    createdAt: new Date(Date.now() - 5 * DAY).toISOString(),
    updatedAt: nowISO(),
  },
  {
    id: "mal_mock_2",
    projectId: "proj_mock_staging",
    name: "Memory pressure",
    expr: "node_memory_used_percent > 85",
    forSeconds: 300,
    severity: "warning",
    labels: { team: "infra" },
    annotations: { summary: "Host memory above 85%" },
    channelId: null,
    enabled: true,
    state: "inactive",
    pendingSince: null,
    firingSince: null,
    lastEvalAt: new Date(Date.now() - 15_000).toISOString(),
    lastValue: 64.2,
    lastError: "",
    createdAt: new Date(Date.now() - 5 * DAY).toISOString(),
    updatedAt: nowISO(),
  },
];
const hostOverrides = new Map<string, Record<string, unknown>>();
const extraHosts: Array<Record<string, unknown> & { id: string; projectId: string }> = [];
const applyHostOverride = <T extends { id: string }>(host: T): T => {
  const patch = hostOverrides.get(host.id);
  return patch ? { ...host, ...patch } : host;
};

const mockDefaultHostRules = [
  { name: "Host CPU high", expr: "max by (host) (crowsnest_host_cpu_percent) > 90", forSeconds: 120, severity: "warning", labels: { kind: "host_cpu" }, annotations: { summary: "Host CPU is above 90%." } },
  { name: "Host memory high", expr: "max by (host) (crowsnest_host_memory_percent) > 90", forSeconds: 120, severity: "warning", labels: { kind: "host_memory" }, annotations: { summary: "Host memory is above 90%." } },
  { name: "Host disk filling", expr: "predict_linear(crowsnest_host_disk_percent[4h], 24 * 3600) > 100", forSeconds: 1800, severity: "warning", labels: { kind: "host_disk" }, annotations: { summary: "Host disk is predicted to fill within 24 hours." } },
  { name: "Host silent", expr: "max by (host) (crowsnest_host_up) == 0", forSeconds: 60, severity: "critical", labels: { kind: "host_silent" }, annotations: { summary: "Host agent has stopped reporting." } },
];
const mockPrefs = new Map<string, Obj>();
const defaultMockPrefs = () => ({ spacing: "comfortable", homeOrder: ["totals", "focus", "sites", "fleet", "changes"], homeHidden: [], pinnedNav: [], thresholds: {} });
const mockCheckHost = (m: Obj) => {
  if (m.domainName) return String(m.domainName).toLowerCase();
  if (!["http", "keyword", "json", "websocket"].includes(String(m.type))) return "";
  try { return new URL(String(m.target)).hostname.toLowerCase(); } catch { return ""; }
};
function mockHealth(pid: string) {
  const mods = mockProjects[pid]?.modules ?? ({} as MockProject["modules"]);
  const needs: Obj[] = [], soon: Obj[] = [], stale: Obj[] = [], unwatched: Obj[] = [], calm: Obj[] = [];
  const now = Date.now();
  if (mods.uptime) {
    const incs = incidents.filter((i) => projectOfMonitor(i.monitorId) === pid && i.state === "open");
    for (const inc of incs) needs.push({ id: "incident:" + inc.id, kind: "incident", name: inc.monitorName || inc.title, status: "down", reason: "incident_open", detail: inc.title, projectId: pid, at: inc.startedAt });
    const openMon = new Set(incs.map((i) => i.monitorId));
    for (const m of visibleMonitors(pid)) {
      const base = { id: "check:" + m.id, kind: "check", name: m.name, projectId: pid, at: m.lastCheckAt ?? undefined };
      if (m.status === "paused") unwatched.push({ ...base, status: "off", reason: "check_paused" });
      else if (!m.lastCheckAt) unwatched.push({ ...base, status: "off", reason: "check_waiting" });
      else if (m.status === "down") { if (!openMon.has(m.id)) needs.push({ ...base, status: "down", reason: "check_down", detail: m.target }); }
      else if (m.status === "degraded") soon.push({ ...base, status: "warn", reason: "check_degraded", detail: m.target });
      else calm.push({ ...base, status: "up", reason: "check_ok" });
    }
  }
  if (mods.domains) {
    for (const report of visibleDomains(pid)) {
      const d = report.domain;
      const daysLeft = Math.ceil((Date.parse(report.expiry) - now) / DAY);
      const certDays = Math.ceil((Date.parse(report.certExpiry) - now) / DAY);
      for (const [kind, left] of [["domain", daysLeft], ["cert", certDays]] as const) {
        const base = { id: kind + ":" + d.name, kind, name: d.name, projectId: pid, days: left };
        const item = !d.verified ? { ...base, status: "off", reason: kind === "domain" ? "domain_unverified" : "cert_unknown" }
          : left < 0 ? { ...base, status: "down", reason: kind + "_expired" }
          : left <= 14 ? { ...base, status: "down", reason: kind === "domain" ? "domain_critical" : "cert_critical" }
          : left <= 30 ? { ...base, status: "warn", reason: kind + "_soon" }
          : { ...base, status: "up", reason: kind + "_ok" };
        if (item.status === "down") needs.push(item);
        else if (item.status === "warn") soon.push(item);
        else if (item.status === "off") unwatched.push(item);
        else calm.push(item);
      }
    }
  }
  if (mods.hosts) {
    const list = [...sampleHosts(pid), ...(extraHosts.filter((h) => h.projectId === pid) as unknown as ReturnType<typeof sampleHosts>)].map(applyHostOverride);
    for (const h of list) {
      const base = { id: "host:" + h.id, kind: "host", name: h.name, projectId: pid };
      if (h.status === "pending" || h.status === "off" || !h.lastSeenAt) unwatched.push({ ...base, status: "off", reason: h.lastSeenAt ? "host_stale" : "host_never_seen" });
      else if (h.status === "down") needs.push({ ...base, status: "down", reason: "host_down" });
      else if (h.status === "warn") soon.push({ ...base, status: "warn", reason: "host_degraded" });
      else calm.push({ ...base, status: "up", reason: "host_ok" });
    }
  }
  const counts = {
    needs: needs.length, soon: soon.length, stale: stale.length, unwatched: unwatched.length, calm: calm.length,
    watched: needs.length + soon.length + stale.length + calm.length,
    total: needs.length + soon.length + stale.length + calm.length + unwatched.length,
  };
  const state = needs.length ? "needs" : soon.length ? "soon" : stale.length ? "stale" : unwatched.length ? "unwatched" : "calm";
  return { projectId: pid, state, counts, needs, soon, stale, unwatched, calm };
}
const mockBuiltins = [
  { id: "hosts", name: "Hosts", description: "CPU, memory, disk and network pressure for every host, using the common crowsnest_host_* series.", panelCount: 4 },
  { id: "sites", name: "Sites", description: "Response time and uptime of the sites and checks in this project.", panelCount: 2 },
  { id: "containers", name: "Containers", description: "Container CPU and memory by host.", panelCount: 2 },
];
const builtinPanelDefs = (id: string) => id === "hosts" ? [
  { title: "Host CPU", kind: "line", query: "max by (host) (crowsnest_host_cpu_percent)", unit: "percent", w: 6, h: 11 },
  { title: "Host memory", kind: "line", query: "max by (host) (crowsnest_host_memory_percent)", unit: "percent", w: 6, h: 11 },
  { title: "Host disk", kind: "line", query: "max by (host) (crowsnest_host_disk_percent)", unit: "percent", w: 6, h: 11 },
  { title: "Host network", kind: "line", query: "max by (host) (crowsnest_host_net_bytes)", unit: "bytes/s", w: 6, h: 11 },
] : id === "sites" ? [
  { title: "Response time by check", kind: "line", query: "max by (monitor) (crowsnest_check_duration_seconds)", unit: "seconds", w: 12, h: 11 },
  { title: "Checks up", kind: "stat", query: "sum(crowsnest_check_up)", unit: "", w: 4, h: 5 },
] : [
  { title: "Container CPU", kind: "line", query: "max by (container) (crowsnest_container_cpu_percent)", unit: "percent", w: 6, h: 11 },
  { title: "Container memory", kind: "line", query: "max by (container) (crowsnest_container_memory_percent)", unit: "percent", w: 6, h: 11 },
];
const makeMockPanel = (projectId: string, dashboardId: string, def: { title: string; kind: string; query: string; unit: string; w: number; h: number }, x: number, y: number) => ({
  id: id("pnl"), projectId, dashboardId, title: def.title, kind: def.kind, query: def.query, unit: def.unit,
  description: "", x, y, w: def.w, h: def.h, options: {}, createdAt: nowISO(), updatedAt: nowISO(),
});
const mockDashboards: Array<Obj & { id: string; projectId: string; name: string; panels: Obj[] }> = [
  (() => {
    const id0 = "dsh_mock_hosts";
    return {
      id: id0, projectId: "proj_mock_staging", name: "Hosts", description: "Ready board from the common host series.",
      tags: ["hosts"], variables: [], panels: broadside(), createdAt: nowISO(), updatedAt: nowISO(),
    };
    function broadside() {
      const defs = builtinPanelDefs("hosts");
      return defs.map((def, i) => makeMockPanel("proj_mock_staging", id0, def, (i % 2) * 6, Math.floor(i / 2) * 11));
    }
  })(),
];
const mockMetricCatalog: Record<string, { type: string; help: string; unit: string; series: { labels: Record<string, string>; base: number; swing: number }[] }> = {
  node_cpu_usage_percent: {
    type: "gauge",
    help: "CPU utilization across active staging hosts",
    unit: "percent",
    series: [
      { labels: { __name__: "node_cpu_usage_percent", instance: "app-1", job: "node", env: "staging" }, base: 28, swing: 6 },
      { labels: { __name__: "node_cpu_usage_percent", instance: "app-2", job: "node", env: "staging" }, base: 62, swing: 14 },
      { labels: { __name__: "node_cpu_usage_percent", instance: "db-1", job: "node", env: "staging" }, base: 41, swing: 9 },
      { labels: { __name__: "node_cpu_usage_percent", instance: "edge-1", job: "node", env: "staging" }, base: 14, swing: 3 },
    ],
  },
  node_memory_used_percent: {
    type: "gauge",
    help: "Percentage of RAM currently in use",
    unit: "percent",
    series: [
      { labels: { __name__: "node_memory_used_percent", instance: "app-1", job: "node", env: "staging" }, base: 54, swing: 4 },
      { labels: { __name__: "node_memory_used_percent", instance: "app-2", job: "node", env: "staging" }, base: 72, swing: 5 },
      { labels: { __name__: "node_memory_used_percent", instance: "db-1", job: "node", env: "staging" }, base: 68, swing: 3 },
    ],
  },
  http_server_duration_ms: {
    type: "gauge",
    help: "HTTP route p95 latency in milliseconds",
    unit: "ms",
    series: [
      { labels: { __name__: "http_server_duration_ms", route: "POST /v1/orders", job: "api", env: "staging" }, base: 280, swing: 160 },
      { labels: { __name__: "http_server_duration_ms", route: "POST /v1/quote", job: "api", env: "staging" }, base: 190, swing: 90 },
      { labels: { __name__: "http_server_duration_ms", route: "GET /v1/cart", job: "api", env: "staging" }, base: 58, swing: 12 },
    ],
  },
  crowsnest_uptime_up: {
    type: "gauge",
    help: "Latest uptime monitor state (1 up, 0 down)",
    unit: "",
    series: [
      { labels: { __name__: "crowsnest_uptime_up", monitor: "API gateway", type: "http" }, base: 1, swing: 0 },
      { labels: { __name__: "crowsnest_uptime_up", monitor: "Database", type: "tcp" }, base: 1, swing: 0 },
    ],
  },
};
const buildMockRange = (query: string, startSec: number, endSec: number, stepSec: number) => {
  const matched = Object.keys(mockMetricCatalog).find((k) => query.includes(k)) ?? "node_cpu_usage_percent";
  const def = mockMetricCatalog[matched]!;
  const safeStep = Math.max(15, stepSec || 60);
  const count = Math.min(240, Math.max(2, Math.floor((endSec - startSec) / safeStep) + 1));
  const actualStep = (endSec - startSec) / Math.max(1, count - 1);
  return def.series.map((s, si) => {
    const values: [number, string][] = [];
    for (let i = 0; i < count; i++) {
      const t = startSec + i * actualStep;
      const wave = Math.sin(t / 1400 + si * 1.4) * s.swing * 0.6 + Math.cos(t / 520 + si) * s.swing * 0.4;
      const spike = si === 1 && matched === "node_cpu_usage_percent" && i > count * 0.68 ? 18 : 0;
      const val = s.swing === 0 ? s.base : Math.max(0, Number((s.base + wave + spike).toFixed(2)));
      values.push([t, String(val)]);
    }
    return { metric: s.labels, values };
  });
};
const mockSavedMeasures: Array<Obj & { id: string; projectId: string }> = [
  {
    id: "msr_mock_1",
    projectId: defaultProjectId,
    name: "Tokens by provider",
    event: "turn completed",
    measure: "sum",
    field: "inputTokens",
    groupBy: "provider",
    where: [],
    createdAt: nowISO(),
    updatedAt: nowISO(),
  },
];
const mockFieldRoles = new Map<string, Map<string, string>>([
  [defaultProjectId, new Map([["amount", "money"], ["durationMs", "duration"]])],
]);
const mockWebhookMappings: Array<Obj & { id: string; projectId: string }> = [
  {
    id: "whm_mock_1",
    projectId: defaultProjectId,
    name: "Billing webhook",
    slug: "billing",
    eventField: "type",
    eventDefault: "webhook event",
    distinctField: "customer_id",
    timeField: "created_at",
    enabled: true,
    createdAt: nowISO(),
    updatedAt: nowISO(),
  },
];
const rolesFor = (pid: string) => mockFieldRoles.get(pid) ?? new Map<string, string>();
let failNextModule: string | null = null;

function mockEntities(projectId: string) {
  const doms = visibleDomains(projectId).map((d) => ({
    id: `ent_dom_${d.domain.id}`,
    kind: "domain",
    key: d.domain.name,
    name: d.domain.name,
    attrs: { domainId: d.domain.id },
    firstSeenAt: d.domain.createdAt,
    lastSeenAt: d.domain.updatedAt,
  }));
  const mons = visibleMonitors(projectId).map((m) => ({
    id: `ent_mon_${m.id}`,
    kind: "monitor",
    key: m.id,
    name: m.name,
    attrs: { monitorId: m.id, type: m.type, target: m.target },
    firstSeenAt: m.createdAt,
    lastSeenAt: m.updatedAt,
  }));
  return [...doms, ...mons];
}

const projectList = () => Object.values(mockProjects).map((project) => ({ ...project, createdAt: nowISO(), updatedAt: nowISO() }));

function projectFor(req: IncomingMessage, select = false): string {
  const url = new URL(req.url ?? "/", "http://mock.local");
  const header = req.headers["x-crowsnest-project"];
  const requested = Array.isArray(header) ? header[0] : header ?? url.searchParams.get("project");
  const session = cookies(req).crowsnest_session ?? "anon";
  // The real backend resolves the project from the header or query on every
  // request but only persists it on the explicit switch (GET /workspaces).
  // Reads that carry a project (the Home fan-out) must not move the selection;
  // only an explicit switch or a deliberate write does.
  if (select && requested && mockProjects[requested]) selectedProjects.set(session, requested);
  if (requested && mockProjects[requested]) return requested;
  return selectedProjects.get(session) ?? defaultProjectId;
}

function projectModules(projectId: string) {
  const project = mockProjects[projectId];
  if (!project) return null;
  return MOCK_MODULES.map((module) => ({ module, enabled: project.modules[module], settings: {}, retentionDays: 90 }));
}

const monitorProject = new Map<string, string>();
monitors.forEach((monitor, index) => monitorProject.set(monitor.id, index % 2 === 0 ? defaultProjectId : "proj_mock_staging"));
const domainProject = new Map<string, string>();
[...domainReports.keys()].forEach((name, index) => domainProject.set(name, index % 2 === 0 ? defaultProjectId : "proj_mock_staging"));
const projectOfMonitor = (id: string) => monitorProject.get(id) ?? defaultProjectId;
const projectOfDomain = (name: string) => domainProject.get(name) ?? defaultProjectId;
const visibleMonitors = (projectId: string) => monitors.filter((monitor) => projectOfMonitor(monitor.id) === projectId);
const visibleDomains = (projectId: string) => [...domainReports.values()].filter((report) => projectOfDomain(report.domain.name) === projectId);
const cfState: { connected: boolean; hint: string; apiBase: string; lastZoneSyncAt: string | null; lastError: string; updatedAt: string } = { connected: false, hint: "", apiBase: "", lastZoneSyncAt: null, lastError: "", updatedAt: "" };
const cfZoneCatalog = [
  { id: "zone_mock_kestrel", name: "kestrel.shop", status: "active", nameServers: ["ada.ns.cloudflare.com", "bob.ns.cloudflare.com"] },
  { id: "zone_mock_status", name: "kestrel-status.net", status: "active", nameServers: ["ada.ns.cloudflare.com", "bob.ns.cloudflare.com"] },
  { id: "zone_mock_labs", name: "kestrel-labs.dev", status: "pending", nameServers: ["ada.ns.cloudflare.com", "bob.ns.cloudflare.com"] },
];
const cfImportedIds = new Set<string>();
const cfConnResponse = () => ({ configured: cfState.connected, hint: cfState.hint || undefined, apiBase: cfState.apiBase || undefined, lastZoneSyncAt: cfState.lastZoneSyncAt, lastError: cfState.lastError || undefined, updatedAt: cfState.updatedAt || undefined });
const cfZonesFor = (projectId: string) => cfZoneCatalog.map((zone) => {
  const name = zone.name.toLowerCase();
  const report = domainReports.get(name);
  const tracked = !!report && projectOfDomain(name) === projectId;
  const imported = tracked || cfImportedIds.has(zone.id);
  const domainId = tracked ? String((report!.domain as unknown as { id?: string }).id ?? `dom_${name.replace(/\W/g, "_")}`) : cfImportedIds.has(zone.id) ? `dom_cf_${zone.id}` : undefined;
  return { ...zone, imported, ...(domainId ? { domainId } : {}) };
});
const channels: Obj[] = [
  { id: "chan_mock_email", name: "Ops email", kind: "email", target: "ops@crowsnest.local", events: ["down", "expiry", "change", "test"], enabled: true, config: {}, createdAt: nowISO() },
  { id: "chan_mock_hook", name: "Signed webhook", kind: "webhook", target: "https://hooks.crowsnest.local/crowsnest", events: ["down", "expiry"], enabled: true, config: {}, createdAt: nowISO() },
  { id: "chan_mock_matrix", name: "Matrix operations", kind: "matrix", target: "https://matrix.crowsnest.local", events: ["down", "test"], enabled: true, config: { roomId: "!ops:crowsnest.local", accessToken: "mock-matrix-token" }, createdAt: nowISO() },
  { id: "chan_mock_mattermost", name: "Mattermost ops", kind: "mattermost", target: "https://chat.crowsnest.local/hooks/ops", events: ["down", "test"], enabled: true, config: {}, createdAt: nowISO() },
  { id: "chan_mock_googlechat", name: "Google Chat ops", kind: "googlechat", target: "https://chat.googleapis.com/v1/spaces/AAAA/messages?key=mock&token=mock", events: ["down", "test"], enabled: true, config: {}, createdAt: nowISO() },
];
const notificationRules: Obj[] = [
  { id: "nrl_mock_product_down", name: "Product downtime", event: "down", matchType: "tag", matchValue: "product", channelId: "chan_mock_hook", enabled: true, createdAt: nowISO(), updatedAt: nowISO() },
];
const apiKeys: Obj[] = [];
const maintenanceWindows: Obj[] = [];
let needsSetup = true;

function findStatusPage(slug: string): Obj | null {
  for (const list of mockStatusPages.values()) {
    const found = list.find((p) => p.slug === slug);
    if (found) return found;
  }
  return null;
}

function domainSummary(report: ReturnType<typeof domainData>) {
  return { domain: report.domain, expiry: report.expiry, certExpiry: report.certExpiry, health: report.health, providers: report.providers, snapshots: report.snapshots };
}

const CHANGE_OFFSETS_MIN = [18, 85, 240, 1440 + 180, 2 * 1440 + 90, 3 * 1440 + 45];
function domainChanges(name: string) {
  const idx = Math.max(0, [...domainReports.keys()].indexOf(name));
  const id = idx + 1;
  const offsetMin = CHANGE_OFFSETS_MIN[idx % CHANGE_OFFSETS_MIN.length]!;
  const at = new Date(Date.now() - offsetMin * 60_000).toISOString();
  return [
    { id, section: "dns", path: "records.A", priorValue: ["192.0.2.10"], nextValue: ["192.0.2.20"], firstSeenAt: at, confirmedAt: at },
  ];
}

function domainReport(name: string) {
  const report = domainReports.get(name);
  if (!report) return null;
  return { ...domainSummary(report), changes: domainChanges(name), screenshotCaptureEnabled: false, monitors: monitors.filter((monitor) => monitor.domainName === name) };
}

function calendarEvents(projectId?: string) {
  const doms = projectId ? visibleDomains(projectId) : [...domainReports.values()];
  const mons = projectId ? new Set(visibleMonitors(projectId).map((m) => m.id)) : null;
  const events = doms.flatMap((report) => [
    { id: `cal_domain_${report.domain.name}`, title: `${report.domain.name} expires`, domainName: report.domain.name, kind: "domain", tone: report.health === "healthy" ? "green" : report.health === "soon" ? "amber" : "red", startsAt: report.expiry },
    { id: `cal_cert_${report.domain.name}`, title: `${report.domain.name} certificate`, domainName: report.domain.name, kind: "cert", tone: report.health === "healthy" ? "green" : report.health === "soon" ? "amber" : "red", startsAt: report.certExpiry },
  ]);
  maintenanceWindows
    .filter((w) => !projectId || (!w.monitorId && !w.domainId) || (w.monitorId && mons?.has(String(w.monitorId))) || (w.domainId && doms.some((d) => d.domain.id === w.domainId)))
    .forEach((w) => events.push({ id: `cal_mnt_${String(w.id)}`, title: String(w.title), domainName: w.domainName ?? undefined, monitorId: w.monitorId ?? undefined, windowId: String(w.id), kind: "maintenance", tone: "slate", startsAt: String(w.startsAt), endsAt: String(w.endsAt) } as never));
  incidents
    .filter((incident) => incident.state === "open" && (!mons || mons.has(incident.monitorId)))
    .forEach((incident) => events.push({ id: `cal_inc_${incident.id}`, title: incident.title, monitorId: incident.monitorId, kind: "incident", tone: "red", startsAt: incident.startedAt } as never));
  return events.sort((a, b) => Date.parse(a.startsAt) - Date.parse(b.startsAt));
}

function publicStatus(slug: string) {
  const page = findStatusPage(slug);
  if (!page) return null;
  const groups = (page.groups as { name: string; monitorIds: string[] }[]).map((group) => ({
    name: group.name,
    monitors: group.monitorIds.map((monitorID) => monitors.find((monitor) => monitor.id === monitorID)).filter((monitor) => monitor !== undefined).map((monitor) => ({
      id: monitor.id, name: monitor.name, type: monitor.type, status: monitor.status, uptime: monitor.uptime, history: monitor.history, avgMs: monitor.avgMs, lastCheckAt: monitor.lastCheckAt, maintenance: maintenanceWindows.some((w) => w.monitorId === monitor.id && String(w.startsAt) <= nowISO() && nowISO() < String(w.endsAt)),
    })),
  }));
  const visible = new Set(groups.flatMap((group) => group.monitors.map((monitor) => monitor.id)));
  return { slug, title: String(page.title), groups, incidents: incidents.filter((incident) => visible.has(incident.monitorId)), customCss: String(page.customCss ?? ""), updatedAt: nowISO() };
}

function publicChannel(channel: Obj) {
  const config = { ...((channel.config ?? {}) as Obj) };
  if (channel.kind === "matrix") delete config.accessToken;
  return { ...channel, config };
}

function send(res: ServerResponse, status: number, value: unknown, headers: Record<string, string | string[]> = {}) {
  const body = typeof value === "string" ? value : JSON.stringify(value);
  res.writeHead(status, { "content-type": typeof value === "string" ? "text/plain; charset=utf-8" : "application/json; charset=utf-8", ...headers });
  res.end(body);
}

function fail(res: ServerResponse, status: number, code: string, message: string) {
  send(res, status, { error: { code, message, request_id: `req_mock_${randomBytes(4).toString("hex")}` } });
}

async function body(req: IncomingMessage): Promise<Obj> {
  let raw = "";
  for await (const chunk of req) raw += chunk;
  if (!raw) return {};
  return JSON.parse(raw) as Obj;
}

const cookies = (req: IncomingMessage) => Object.fromEntries((req.headers.cookie ?? "").split(";").map((part) => part.trim().split("=")).filter((part) => part.length === 2));
const sessionCookies = [
  "crowsnest_session=mock-session; Path=/; HttpOnly; SameSite=Lax",
  "crowsnest_csrf=mock-csrf; Path=/; SameSite=Lax",
];

export function mockAPI(): Plugin {
  const handle: Handler = async (req, res) => {
    const url = new URL(req.url ?? "/", "http://mock.local");
    const path = url.pathname.replace(/^\/api\/v1/, "") || "/";
    const method = req.method ?? "GET";
    const input = method === "GET" ? {} : await body(req);
    const authed = cookies(req).crowsnest_session === "mock-session";

    if (path === "/auth/state" && method === "GET") return send(res, 200, { needsSetup, authenticated: authed });
    if (path === "/auth/setup" && method === "POST") {
      needsSetup = false;
      return send(res, 200, { user }, { "set-cookie": sessionCookies });
    }
    if (path === "/auth/login" && method === "POST") return send(res, 200, { user }, { "set-cookie": sessionCookies });
    if (path === "/auth/logout" && method === "POST") return send(res, 200, { ok: true }, { "set-cookie": "crowsnest_session=; Path=/; Max-Age=0" });
    const publicStatusMatch = path.match(/^\/public\/status\/([^/]+)$/);
    if (publicStatusMatch && method === "GET") {
      const slug = decodeURIComponent(publicStatusMatch[1] ?? "");
      const page = findStatusPage(slug);
      if (!page || page.private) return fail(res, 404, "not_found", "That status page does not exist.");
      if (page.passwordProtected && cookies(req)[`cn_sp_mock_${slug}`] !== "ok") {
        return fail(res, 401, "password_required", "This status page is password protected.");
      }
      const payload = publicStatus(slug);
      return payload ? send(res, 200, payload) : fail(res, 404, "not_found", "That status page does not exist.");
    }
    const publicUnlockMatch = path.match(/^\/public\/status\/([^/]+)\/unlock$/);
    if (publicUnlockMatch && method === "POST") {
      const slug = decodeURIComponent(publicUnlockMatch[1] ?? "");
      const page = findStatusPage(slug);
      if (!page || page.private) return fail(res, 404, "not_found", "That status page does not exist.");
      if (!page.passwordProtected) return fail(res, 400, "not_protected", "This status page is not password protected.");
      if (String(input.password ?? "") !== (mockPagePasswords.get(String(page.id)) ?? "")) {
        return fail(res, 401, "invalid_password", "That password is not correct.");
      }
      return send(res, 200, { ok: true, expiresAt: new Date(Date.now() + 900_000).toISOString() }, {
        "set-cookie": `cn_sp_mock_${slug}=ok; Path=/api/v1/public/status/${slug}; Max-Age=900; HttpOnly; SameSite=Lax`,
      });
    }
    const publicSubscribeMatch = path.match(/^\/public\/status\/([^/]+)\/subscribe$/);
    if (publicSubscribeMatch && method === "POST") {
      const slug = decodeURIComponent(publicSubscribeMatch[1] ?? "");
      const page = findStatusPage(slug);
      if (!page || page.private) return fail(res, 404, "not_found", "That status page does not exist.");
      if (page.passwordProtected && cookies(req)[`cn_sp_mock_${slug}`] !== "ok") {
        return fail(res, 401, "password_required", "This status page is password protected.");
      }
      const email = String(input.email ?? "").trim().toLowerCase();
      if (!email || !/^[^\s@]+@[^\s@]+\.[^\s@]+$/.test(email)) return fail(res, 400, "invalid_email", "Enter a valid email address.");
      const list = mockStatusSubscribers.get(String(page.id)) ?? [];
      const existing = list.find((s) => s.email === email);
      if (!existing) {
        list.push({ id: id("sps"), email, confirmedAt: nowISO(), createdAt: nowISO(), updatedAt: nowISO() });
        mockStatusSubscribers.set(String(page.id), list);
      }
      return send(res, 200, { subscribed: true, confirmationRequired: false, confirmed: true });
    }
    const publicConfirmMatch = path.match(/^\/public\/status\/([^/]+)\/confirm$/);
    if (publicConfirmMatch && method === "GET") {
      return send(res, 200, "<h1>Subscription confirmed</h1><p>Your email is confirmed.</p>", { "content-type": "text/html; charset=utf-8" });
    }
    const publicUnsubMatch = path.match(/^\/public\/status\/([^/]+)\/unsubscribe$/);
    if (publicUnsubMatch && method === "GET") {
      const slug = decodeURIComponent(publicUnsubMatch[1] ?? "");
      const page = findStatusPage(slug);
      if (!page) return fail(res, 404, "not_found", "That status page does not exist.");
      const token = url.searchParams.get("token") ?? "";
      const subscriberID = token.split(".")[0] ?? "";
      const list = mockStatusSubscribers.get(String(page.id)) ?? [];
      mockStatusSubscribers.set(String(page.id), list.filter((s) => s.id !== subscriberID));
      return send(res, 200, "<h1>Unsubscribed</h1><p>You will no longer receive status updates by email.</p>", { "content-type": "text/html; charset=utf-8" });
    }
    if (path.startsWith("/public/badge/") && method === "GET") {
      const label = path.includes("/monitor/") ? "uptime 90d" : path.includes("/domain/") ? "expiry" : "status";
      const value = label === "status" ? "operational" : label === "expiry" ? "243 d left" : "100%";
      const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="20"><rect width="160" height="20" rx="3" fill="#2f3337"/><rect x="70" width="90" height="20" rx="3" fill="#16a34a"/><text x="8" y="14" fill="#fff" font-family="Verdana" font-size="11">${label}</text><text x="76" y="14" fill="#fff" font-family="Verdana" font-size="11">${value}</text></svg>`;
      return send(res, 200, svg, { "content-type": "image/svg+xml; charset=utf-8", "cache-control": "public, max-age=300" });
    }
    if (!authed) return fail(res, 401, "unauthenticated", "Sign in first.");

    if (method === "GET" && path === "/telemetry/status") {
      return send(res, 200, {
        store: {
          backend: "postgres", configured: true, available: true, tables: [],
          totalRows: 1_820_000, totalBytes: 4_456_448_000, diskCeiling: 5 << 30,
        },
        clickhouse: { configured: false, available: false, readOnlyUserConfigured: false, tables: [] },
        postgres: { sizeBytes: 18874368, retentionDays: 90 },
        metrics: { configured: true, mode: "embedded", series: 142, droppedSeries: 0 },
        spool: { enabled: true, pendingBytes: 0, accepted: 1290, dropped: 0, drained: 1280 },
        dependencies: [],
      });
    }
    if (method === "POST" && path === "/telemetry/copy") {
      return fail(res, 400, "clickhouse_not_configured", "ClickHouse is not configured. Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up before copying telemetry.");
    }
    if (method === "GET" && path === "/oncall/current") {
      return send(res, 200, { now: nowISO(), from: nowISO(), to: nowISO(), schedules: [] });
    }
    if (path === "/silences" || path.startsWith("/silences/")) {
      const projectId = projectFor(req);
      if (method === "GET") return send(res, 200, { silences: [...silences.values()].filter((s) => s.projectId === projectId) });
      if (method === "POST") {
        const reqBody = input as components["schemas"]["AlertSilenceInput"];
        const silence = { id: id("sil"), projectId, name: reqBody.name, matchers: reqBody.matchers ?? {},
          startsAt: nowISO(), endsAt: reqBody.endsAt ?? new Date(Date.now() + (reqBody.durationMinutes ?? 60) * 60000).toISOString(),
          createdBy: user.id, createdAt: nowISO(), comment: String(input.comment ?? "") };
        silences.set(silence.id, silence);
        return send(res, 201, silence);
      }
      const silence = silences.get(path.slice("/silences/".length));
      if (method === "DELETE" && silence?.projectId === projectId) {
        silence.expiredAt = nowISO();
        return send(res, 204, null);
      }
    }
    if (path === "/hosts" && method === "POST") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.hosts) return fail(res, 403, "module_disabled", "Hosts are disabled.");
      const hid = id("host");
      const host = { id: hid, projectId: pid, name: String(input.name ?? "New host"), role: String(input.role ?? ""), region: String(input.region ?? ""), labels: (input.labels as Record<string, string>) ?? {}, source: "agent", status: "pending", lastSeenAt: null, createdAt: nowISO(), updatedAt: nowISO(), os: "", arch: "", kernel: "", cores: 0, uptimeSeconds: 0, memoryBytes: 0, agentVersion: "", containerCount: 0, latestMetrics: undefined };
      extraHosts.push(host);
      return send(res, 201, { host, token: "cn_host_mock_" + randomBytes(6).toString("hex"), installCommand: "curl -fsSL https://crowsnest.example/install.sh | sh -s -- --token cn_host_mock" });
    }
    const hostPatchMatch = path.match(/^\/hosts\/([^/]+)$/);
    if (path !== "/hosts/default-alerts" && hostPatchMatch && method === "PATCH") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.hosts) return fail(res, 403, "module_disabled", "Hosts are disabled.");
      const all = [...sampleHosts(pid), ...extraHosts.filter((h) => h.projectId === pid)];
      const base = all.find((h) => h.id === hostPatchMatch[1]);
      if (!base) return fail(res, 404, "not_found", "That host does not exist.");
      const patch: Record<string, unknown> = {};
      if (typeof input.name === "string" && input.name.trim()) patch.name = input.name.trim();
      if (typeof input.role === "string") patch.role = input.role;
      if (typeof input.region === "string") patch.region = input.region;
      if (input.labels && typeof input.labels === "object") patch.labels = input.labels;
      hostOverrides.set(base.id, { ...(hostOverrides.get(base.id) ?? {}), ...patch });
      const extra = extraHosts.find((h) => h.id === base.id);
      if (extra) Object.assign(extra, patch);
      return send(res, 200, { host: applyHostOverride(base) });
    }
    if (method === "GET" && (path === "/hosts" || path.startsWith("/hosts/") || path.startsWith("/proxmox/"))) {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.hosts) return fail(res, 403, "module_disabled", "Hosts are disabled.");
      if (path === "/proxmox/connections") return send(res, 200, { connections: [] });
      if (path === "/proxmox/guests") return send(res, 200, { guests: [] });
      if (path === "/hosts/containers") return send(res, 200, { containers: [] });
      const source = url.searchParams.get("source");
      const hosts = [...sampleHosts(pid), ...(extraHosts.filter((h) => h.projectId === pid) as unknown as ReturnType<typeof sampleHosts>)]
        .map(applyHostOverride)
        .filter((h) => !source || h.source === source);
      if (path === "/hosts") {
        const summary = { total: hosts.length, up: 0, warn: 0, down: 0, off: 0, pending: 0, containers: 0 };
        for (const host of hosts) summary[host.status]++;
        return send(res, 200, { hosts, summary });
      }
      const start = Math.floor(Date.now() / 300000) * 300 - 71 * 300;
      if (path === "/hosts/heatmap") {
        const m = url.searchParams.get("metric");
        const metric = m === "mem" || m === "io" ? m : "cpu";
        const rows = hosts.map((host) => {
          const { id, name, status, role } = host;
          const values = sampleHistory(host, metric);
          return { id, name, status, role, values, now: values.at(-1) };
        });
        return send(res, 200, { rows, metric, start, stepSeconds: 300, hours: 6 });
      }
      const host = hosts.find((h) => path === "/hosts/" + h.id);
      if (host) {
        const series = Object.fromEntries((["cpu", "mem", "disk", "io"] as const).map((metric) =>
          [metric, sampleHistory(host, metric).map((value, i) => ({ timestamp: start + i * 300, value }))]));
        return send(res, 200, { host, series, containers: [] });
      }
    }
    if (path === "/health" && method === "GET") {
      return send(res, 200, mockHealth(projectFor(req)));
    }
    if (path === "/me/preferences" && method === "GET") {
      const key = (cookies(req).crowsnest_session ?? "anon") + ":" + projectFor(req);
      const saved = mockPrefs.get(key);
      return send(res, 200, saved ? { ...saved } : defaultMockPrefs());
    }
    if (path === "/me/preferences" && method === "PUT") {
      const key = (cookies(req).crowsnest_session ?? "anon") + ":" + projectFor(req);
      if (input.reset === true) {
        mockPrefs.delete(key);
        return send(res, 200, defaultMockPrefs());
      }
      const base = { ...defaultMockPrefs(), ...(mockPrefs.get(key) ?? {}) };
      const next = {
        spacing: input.spacing === "compact" ? "compact" : input.spacing === "comfortable" ? "comfortable" : base.spacing,
        homeOrder: Array.isArray(input.homeOrder) ? input.homeOrder : base.homeOrder,
        homeHidden: Array.isArray(input.homeHidden) ? input.homeHidden : base.homeHidden,
        pinnedNav: Array.isArray(input.pinnedNav) ? input.pinnedNav : base.pinnedNav,
        thresholds: input.thresholds && typeof input.thresholds === "object" ? input.thresholds : base.thresholds,
        updatedAt: nowISO(),
      };
      mockPrefs.set(key, next);
      return send(res, 200, next);
    }
    if (path === "/setup/cover" && method === "POST") {
      const pid = projectFor(req);
      const mods = mockProjects[pid]?.modules ?? ({} as MockProject["modules"]);
      const opts = {
        watchSites: input.watchSites !== false, hostRules: input.hostRules !== false,
        notifications: input.notifications !== false, boards: input.boards !== false,
      };
      const created = { checks: 0, hostAlertRules: 0, notificationRules: 0, boards: 0 };
      const existing = { checks: 0, hostAlertRules: 0, notificationRules: 0, boards: 0 };
      const checkItems: Obj[] = [];
      const ruleItems: Obj[] = [];
      const notifyItems: Obj[] = [];
      const boardItems: Obj[] = [];
      if (opts.watchSites && mods.uptime && mods.domains) {
        const mons = visibleMonitors(pid);
        for (const report of visibleDomains(pid)) {
          if (report.domain.archived) continue;
          const name = report.domain.name.toLowerCase();
          const covered = mons.some((m) => m.status !== "paused" && mockCheckHost(m as unknown as Obj) === name);
          if (covered) { existing.checks++; continue; }
          const monitor = { id: id("mon"), name: name.slice(0, 120), type: "http", target: `https://${name}`, domainName: name, status: "up", intervalSeconds: 60, timeoutSeconds: 10, retries: 2, config: {}, lastCheckAt: null, createdAt: nowISO(), updatedAt: nowISO(), uptime: {}, recent: [], history: [], latency: [], avgMs: 0 };
          monitors.unshift(monitor as never);
          monitorProject.set(monitor.id, pid);
          created.checks++;
          checkItems.push({ id: monitor.id, name: monitor.name, kind: "check", domainName: name });
        }
      }
      const hostList = mods.hosts ? [...sampleHosts(pid), ...(extraHosts.filter((h) => h.projectId === pid) as unknown as ReturnType<typeof sampleHosts>)] : [];
      if (opts.hostRules && mods.hosts && hostList.length > 0) {
        for (const def of mockDefaultHostRules) {
          const found = mockMetricAlerts.find((r) => r.projectId === pid && r.name === def.name);
          if (found) { existing.hostAlertRules++; continue; }
          const rule = { id: id("mal"), projectId: pid, ...def, channelId: null, enabled: true, state: "inactive", pendingSince: null, firingSince: null, lastEvalAt: null, lastValue: null, lastError: "", createdAt: nowISO(), updatedAt: nowISO() };
          mockMetricAlerts.push(rule);
          created.hostAlertRules++;
          ruleItems.push({ id: rule.id, name: rule.name, kind: "host_alert" });
        }
      }
      const channel = channels.find((c) => c.enabled !== false);
      if (opts.notifications && channel) {
        const found = notificationRules.find((r) => r.projectId === pid && r.name === "All sites down");
        if (found) existing.notificationRules++;
        else {
          const rule = { id: id("nrl"), projectId: pid, name: "All sites down", event: "down", matchType: "all", matchValue: "", channelId: channel.id, enabled: true, createdAt: nowISO(), updatedAt: nowISO() };
          notificationRules.push(rule);
          created.notificationRules++;
          notifyItems.push({ id: rule.id, name: rule.name, kind: "notification_rule" });
        }
      }
      if (opts.boards && mods.metrics) {
        const boardDefs = [
          { builtin: "hosts", hasData: hostList.length > 0 },
          { builtin: "sites", hasData: visibleMonitors(pid).length > 0 },
        ];
        for (const { builtin, hasData } of boardDefs) {
          if (!hasData) continue;
          const meta = mockBuiltins.find((b) => b.id === builtin)!;
          const found = mockDashboards.find((d) => d.projectId === pid && d.name === meta.name);
          if (found) { existing.boards++; continue; }
          const dashboardId = id("dsh");
          const defs = builtinPanelDefs(builtin);
          const panels = defs.map((def, i) => makeMockPanel(pid, dashboardId, def, (i % 2) * 6, Math.floor(i / 2) * 11));
          mockDashboards.push({ id: dashboardId, projectId: pid, name: meta.name, description: meta.description, tags: [builtin], variables: [], panels, createdAt: nowISO(), updatedAt: nowISO() });
          created.boards++;
          boardItems.push({ id: dashboardId, name: meta.name, kind: "board" });
        }
      }
      const missing: string[] = [];
      if (!channel) missing.push("notification_channel", "smtp");
      return send(res, 200, { ok: true, created, existing, checks: checkItems, hostAlertRules: ruleItems, notificationRules: notifyItems, boards: boardItems, missing, smtpConfigured: false, notificationChannel: channel ? String(channel.name ?? "") : null });
    }
    if (path === "/change-events/stream" && method === "GET") {
      const pid = projectFor(req);
      if (!(req.headers.accept ?? "").includes("text/event-stream")) return fail(res, 406, "not_acceptable", "Use Accept: text/event-stream.");
      res.writeHead(200, { "content-type": "text/event-stream", "cache-control": "no-cache", connection: "keep-alive" });
      res.write(`event: connected\ndata: ${JSON.stringify({ projectId: pid, time: nowISO(), since: nowISO() })}\n\n`);
      let lastSent = "";
      const timer = setInterval(() => {
        const latest = mockChangeEvents.find((c) => c.projectId === pid);
        const latestId = typeof latest?.id === "string" ? latest.id : "";
        if (latest && latestId && latestId !== lastSent) {
          lastSent = latestId;
          const { projectId: _p, ...rest } = latest;
          res.write(`event: change\ndata: ${JSON.stringify(rest)}\n\n`);
        }
        res.write(": keepalive\n\n");
      }, 15_000);
      req.on("close", () => { clearInterval(timer); });
      return;
    }
    if (path === "/me" && method === "GET") {
      const pid = projectFor(req);
      const proj = mockProjects[pid];
      return send(res, 200, {
        user,
        workspaceId: mockWorkspace.id,
        workspaceName: mockWorkspace.name,
        projectId: proj?.id ?? defaultProjectId,
        projectName: proj?.name ?? "Production site",
        workspaceRole: "owner",
      });
    }
    if (path === "/workspaces" && method === "GET") {
      const pid = projectFor(req, true);
      return send(res, 200, {
        workspaces: [{ ...mockWorkspace, role: "owner" }],
        currentWorkspaceId: mockWorkspace.id,
        currentProjectId: pid,
      });
    }
    if (/^\/workspaces\/[^/]+$/.test(path) && method === "GET") {
      const workspaceId = decodeURIComponent(path.split("/")[2] ?? "");
      if (workspaceId !== mockWorkspace.id) return fail(res, 404, "not_found", "That workspace does not exist.");
      return send(res, 200, { ...mockWorkspace, role: "owner" });
    }
    if (/^\/workspaces\/[^/]+\/projects$/.test(path) && method === "GET") {
      const workspaceId = decodeURIComponent(path.split("/")[2] ?? "");
      if (workspaceId !== mockWorkspace.id) return fail(res, 404, "not_found", "That workspace does not exist.");
      return send(res, 200, { projects: projectList() });
    }
    if (/^\/workspaces\/[^/]+\/projects$/.test(path) && method === "POST") {
      const workspaceId = decodeURIComponent(path.split("/")[2] ?? "");
      if (workspaceId !== mockWorkspace.id) return fail(res, 404, "not_found", "That workspace does not exist.");
      const name = String(input.name ?? "").trim();
      if (!name) return fail(res, 400, "invalid_name", "Enter a project name.");
      const slug = String(input.slug ?? "").trim() || name.toLowerCase().replace(/[^a-z0-9]+/g, "-").replace(/^-|-$/g, "");
      const pid = id("proj");
      const created: MockProject = {
        id: pid,
        workspaceId,
        name,
        slug,
        modules: { uptime: true, domains: true, status_pages: true, hosts: false, metrics: false, logs: false, traces: false, issues: false, sessions: false, analytics: false, inbox: false, flags: true },
      };
      mockProjects[pid] = created;
      return send(res, 201, { ...created, createdAt: nowISO() });
    }
    const projectMatch = path.match(/^\/projects\/([^/]+)$/);
    if (projectMatch) {
      const pid = decodeURIComponent(projectMatch[1] ?? "");
      const proj = mockProjects[pid];
      if (!proj) return fail(res, 404, "not_found", "That project does not exist.");
      if (method === "GET") return send(res, 200, { ...proj, createdAt: nowISO() });
      if (method === "PATCH") {
        if (typeof input.name === "string" && input.name.trim()) proj.name = input.name.trim();
        if (typeof input.slug === "string" && input.slug.trim()) proj.slug = input.slug.trim();
        return send(res, 200, { ...proj, createdAt: nowISO() });
      }
      if (method === "DELETE") {
        delete mockProjects[pid];
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/project-modules" && method === "GET") {
      const modules = projectModules(projectFor(req));
      if (!modules) return fail(res, 404, "not_found", "That project does not exist.");
      return send(res, 200, { modules });
    }
    const modulePatch = path.match(/^\/project-modules\/([^/]+)$/);
    if (modulePatch && method === "PATCH") {
      const projectId = projectFor(req);
      const module = decodeURIComponent(modulePatch[1] ?? "");
      if (!MOCK_MODULES.includes(module as MockModule)) return fail(res, 404, "not_found", "That module does not exist.");
      if (failNextModule === module) return fail(res, 503, "unavailable", "The mock failed this module update.");
      const project = mockProjects[projectId];
      if (!project) return fail(res, 404, "not_found", "That project does not exist.");
      const retention = input.retentionDays;
      if (retention !== undefined && (typeof retention !== "number" || retention < 1 || retention > 3650)) return fail(res, 400, "invalid_retention", "Use retention between 1 and 3650 days.");
      if (input.enabled !== undefined) project.modules[module as MockModule] = Boolean(input.enabled);
      return send(res, 200, { module, enabled: project.modules[module as MockModule], settings: input.settings ?? {}, retentionDays: typeof retention === "number" ? retention : 90 });
    }
    if (path === "/entities" && method === "GET") {
      const pid = projectFor(req);
      const kind = url.searchParams.get("kind") ?? "";
      const list = mockEntities(pid).filter((e) => !kind || e.kind === kind);
      return send(res, 200, { entities: list });
    }
    const entityMatch = path.match(/^\/entities\/([^/]+)$/);
    if (entityMatch && method === "GET") {
      const pid = projectFor(req);
      const eid = decodeURIComponent(entityMatch[1] ?? "");
      const ent = mockEntities(pid).find((e) => e.id === eid);
      if (!ent) return fail(res, 404, "not_found", "That entity does not exist.");
      const changes = mockChangeEvents.filter((c) => c.projectId === pid && c.entityId === eid).map(({ projectId: _p, ...rest }) => rest);
      return send(res, 200, { entity: ent, links: [], changes });
    }
    if (path === "/change-events" && method === "GET") {
      const pid = projectFor(req);
      const env = url.searchParams.get("environment") ?? "";
      const list = mockChangeEvents
        .filter((c) => c.projectId === pid && (!env || c.environment === env))
        .map(({ projectId: _p, ...rest }) => rest);
      return send(res, 200, { changes: list });
    }
    if (path === "/change-events" && method === "POST") {
      const pid = projectFor(req);
      const ce = {
        id: id("chg"),
        projectId: pid,
        entityId: (input.entityId as string | null) ?? null,
        kind: String(input.kind ?? "deploy"),
        title: String(input.title ?? ""),
        version: String(input.version ?? ""),
        environment: String(input.environment ?? ""),
        meta: (input.meta as Obj) ?? {},
        occurredAt: String(input.occurredAt ?? nowISO()),
        createdAt: nowISO(),
      };
      mockChangeEvents.unshift(ce);
      const { projectId: _p, ...rest } = ce;
      return send(res, 201, rest);
    }
    if (path === "/__mock/fail-module" && method === "POST") {
      const target = String(input.module ?? "");
      if (!MOCK_MODULES.includes(target as MockModule)) return fail(res, 400, "invalid_module", "Unknown module.");
      failNextModule = target;
      return send(res, 200, { failNextModule: target });
    }
    if (path === "/users" && method === "GET") return send(res, 200, { users: [...users.values()] });
    if (path === "/users" && method === "POST") {
      const email = String(input.email ?? "").trim().toLowerCase();
      if ([...users.values()].some((person) => person.email === email)) return fail(res, 409, "email_in_use", "That email address already has an account.");
      if (input.role !== "viewer" && input.role !== "admin") return fail(res, 400, "invalid_role", "Choose admin or viewer.");
      const person = { id: id("usr"), email, name: String(input.name ?? ""), role: input.role, createdAt: nowISO() };
      users.set(person.id, { ...person, role: input.role });
      return send(res, 201, { user: person });
    }
    const userMatch = path.match(/^\/users\/([^/]+)$/);
    if (userMatch && (method === "PATCH" || method === "DELETE")) {
      const key = decodeURIComponent(userMatch[1] ?? "");
      const person = users.get(key);
      if (!person || person.role === "owner") return fail(res, 404, "not_found", "That admin or viewer account does not exist.");
      if (method === "DELETE") {
        users.delete(key);
        return send(res, 204, "");
      }
      if (input.role !== "viewer" && input.role !== "admin") return fail(res, 400, "invalid_role", "Choose admin or viewer.");
      person.role = input.role;
      return send(res, 200, { user: person });
    }

    if (path === "/bootstrap" && method === "GET") return send(res, 200, { user, settings, domains: [...domainReports.values()].map(domainSummary), monitors, incidents, events: calendarEvents() });
    if (path === "/cloudflare/connection" && method === "GET") {
      return send(res, 200, cfConnResponse());
    }
    if (path === "/cloudflare/connection" && method === "PUT") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.domains) return fail(res, 403, "module_disabled", "The domains module is not enabled for this project.");
      const token = String(input.token ?? "").trim();
      if (!token) return fail(res, 400, "invalid_token", "Enter a Cloudflare API token.");
      cfState.connected = true;
      cfState.hint = token.length <= 6 ? "****" : `${token.slice(0, 3)}…${token.slice(-4)}`;
      cfState.apiBase = String(input.apiBase ?? "").trim();
      cfState.lastError = "";
      cfState.updatedAt = nowISO();
      cfState.lastZoneSyncAt = null;
      return send(res, 200, cfConnResponse());
    }
    if (path === "/cloudflare/connection" && method === "DELETE") {
      cfState.connected = false;
      cfState.hint = "";
      cfState.apiBase = "";
      cfState.lastError = "";
      cfState.lastZoneSyncAt = null;
      cfState.updatedAt = nowISO();
      return send(res, 200, { ok: true });
    }
    if (path === "/cloudflare/zones" && method === "GET") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.domains) return fail(res, 403, "module_disabled", "The domains module is not enabled for this project.");
      if (!cfState.connected) return fail(res, 503, "cloudflare_not_configured", "Connect a Cloudflare API token first.");
      cfState.lastError = "";
      cfState.lastZoneSyncAt = nowISO();
      return send(res, 200, { zones: cfZonesFor(pid) });
    }
    if (path === "/cloudflare/import" && method === "POST") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.domains) return fail(res, 403, "module_disabled", "The domains module is not enabled for this project.");
      if (!cfState.connected) return fail(res, 503, "cloudflare_not_configured", "Connect a Cloudflare API token first.");
      const ids = Array.isArray(input.zoneIds) ? (input.zoneIds as unknown[]).map(String) : [];
      const imported: Obj[] = [];
      const skipped: Obj[] = [];
      const domains: Obj[] = [];
      for (const zoneId of ids) {
        const zone = cfZoneCatalog.find((z) => z.id === zoneId);
        if (!zone) { skipped.push({ zoneId, reason: "not_found" }); continue; }
        const name = zone.name.toLowerCase();
        const report = domainReports.get(name);
        if (report && projectOfDomain(name) === pid) {
          cfImportedIds.add(zone.id);
          skipped.push({ zoneId, reason: "already_tracked" });
          continue;
        }
        const template = fixtureDomains[0]!;
        const created = domainData({ ...template, name, verified: true, tags: ["cloudflare"] });
        domainReports.set(name, created);
        domainProject.set(name, pid);
        cfImportedIds.add(zone.id);
        const domainId = String((created.domain as unknown as { id?: string }).id ?? `dom_${name.replace(/\W/g, "_")}`);
        imported.push({ zoneId, zoneName: zone.name, domainId, created: true });
        domains.push(domainSummary(created));
      }
      return send(res, 200, { imported, skipped, domains });
    }
    if (path === "/domains" && method === "GET") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.domains) return fail(res, 403, "module_disabled", "The domains module is not enabled for this project.");
      return send(res, 200, { domains: visibleDomains(pid).map(domainSummary) });
    }
    if (path === "/domains" && method === "POST") {
      const names = String(input.input ?? "").split(/[\s,]+/).map((part) => part.trim().toLowerCase().replace(/^https?:\/\//, "").split("/")[0]).filter(Boolean);
      const created: Obj[] = [];
      const rejected: Obj[] = [];
      for (const name of names) {
        if (!name || !name.includes(".")) rejected.push({ input: name, reason: "not a valid domain" });
        else if (domainReports.has(name)) rejected.push({ input: name, reason: "already tracked" });
        else {
          const template = fixtureDomains[0]!;
          const report = domainData({ ...template, name, verified: false, tags: Array.isArray(input.tags) ? input.tags as string[] : [] });
          domainReports.set(name, report);
          domainProject.set(name, projectFor(req));
          created.push(report.domain);
        }
      }
      return send(res, 200, { domains: created, rejected });
    }

    const screenshotList = path.match(/^\/domains\/([^/]+)\/screenshots$/);
    if (screenshotList) {
      const name = decodeURIComponent(screenshotList[1] ?? "");
      if (!domainReports.has(name)) return fail(res, 404, "not_found", "That domain does not exist.");
      if (method === "GET") return send(res, 200, { screenshots: [] });
      if (method === "POST") return fail(res, 503, "unavailable", "Screenshot capture is disabled.");
    }

    const domainMatch = path.match(/^\/domains\/([^/]+)(?:\/(favicon|refresh|verify))?$/);
    if (domainMatch) {
      const name = decodeURIComponent(domainMatch[1] ?? "");
      const action = domainMatch[2];
      const report = domainReports.get(name);
      if (!report) return fail(res, 404, "not_found", "That domain does not exist.");
      if (projectOfDomain(name) !== projectFor(req)) return fail(res, 404, "not_found", "That domain does not exist.");
      if (action === "favicon" && method === "GET") return send(res, 204, "");
      if (action === "refresh" && method === "POST") return send(res, 200, { ok: true });
      if (action === "verify" && method === "POST") {
        report.domain.verified = true;
        report.domain.verifiedAt = nowISO();
        report.domain.verificationMethod = String(input.method ?? "dns-txt");
        report.health = healthOf(new Date(report.expiry), new Date(report.certExpiry), true);
        return send(res, 200, { verified: true, method: report.domain.verificationMethod, detail: "Mock verification succeeded." });
      }
      if (!action && method === "GET") return send(res, 200, domainReport(name));
      if (!action && method === "PATCH") {
        Object.assign(report.domain, { tags: input.tags ?? report.domain.tags, domainThresholds: input.domainThresholds ?? report.domain.domainThresholds, certThresholds: input.certThresholds ?? report.domain.certThresholds, updatedAt: nowISO() });
        return send(res, 200, report.domain);
      }
      if (!action && method === "DELETE") {
        report.domain.archived = true;
        domainReports.delete(name);
        return send(res, 200, { ok: true });
      }
    }

    if (path === "/changes" && method === "GET") {
      const visible = visibleDomains(projectFor(req));
      const changes = visible.flatMap((report) => domainChanges(report.domain.name).map((change) => ({ ...change, domainName: report.domain.name })))
        .sort((a, b) => Date.parse(b.confirmedAt) - Date.parse(a.confirmedAt));
      return send(res, 200, { changes });
    }
    if (path === "/events" && method === "GET") return send(res, 200, listEvents(url.searchParams, rolesFor(projectFor(req))));
    if (path === "/events" && method === "POST") return send(res, 202, ingestEvents(input));
    if (path === "/events/schema" && method === "GET") return send(res, 200, eventSchema(url.searchParams, rolesFor(projectFor(req))));
    if (path === "/events/query" && method === "POST") {
      const out = queryEvents(input);
      return send(res, out.status, out.body);
    }
    if (path === "/events/measures" && method === "GET") {
      const pid = projectFor(req);
      return send(res, 200, { measures: mockSavedMeasures.filter((m) => m.projectId === pid).map(({ projectId: _p, ...rest }) => rest) });
    }
    if (path === "/events/measures" && method === "POST") {
      const pid = projectFor(req);
      const item = {
        id: id("msr"),
        projectId: pid,
        name: String(input.name ?? "").trim(),
        event: String(input.event ?? ""),
        measure: String(input.measure ?? "count"),
        field: String(input.field ?? ""),
        groupBy: String(input.groupBy ?? ""),
        where: Array.isArray(input.where) ? input.where : [],
        createdAt: nowISO(),
        updatedAt: nowISO(),
      };
      mockSavedMeasures.unshift(item);
      const { projectId: _p, ...rest } = item;
      return send(res, 201, rest);
    }
    const msrMatch = path.match(/^\/events\/measures\/([^/]+)$/);
    if (msrMatch && method === "DELETE") {
      const pid = projectFor(req);
      const idx = mockSavedMeasures.findIndex((m) => m.id === msrMatch[1] && m.projectId === pid);
      if (idx < 0) return fail(res, 404, "not_found", "That saved measure does not exist.");
      mockSavedMeasures.splice(idx, 1);
      return send(res, 200, { ok: true });
    }
    if (path === "/events/field-roles" && method === "GET") {
      const map = rolesFor(projectFor(req));
      return send(res, 200, { roles: [...map.entries()].map(([key, role]) => ({ key, role, updatedAt: nowISO() })) });
    }
    const roleMatch = path.match(/^\/events\/field-roles\/([^/]+)$/);
    if (roleMatch && method === "PUT") {
      const pid = projectFor(req);
      const key = decodeURIComponent(roleMatch[1] ?? "");
      const role = String(input.role ?? "default");
      let map = mockFieldRoles.get(pid);
      if (!map) {
        map = new Map();
        mockFieldRoles.set(pid, map);
      }
      if (role === "default") map.delete(key);
      else map.set(key, role);
      return send(res, 200, { key, role, updatedAt: nowISO() });
    }
    if (path === "/ingest-keys" && method === "GET") {
      const pid = projectFor(req);
      return send(res, 200, { keys: mockIngestKeys.filter((k) => k.projectId === pid) });
    }
    if (path === "/ingest-keys" && method === "POST") {
      const pid = projectFor(req);
      const secret = `cni_mock_${randomBytes(16).toString("hex")}`;
      const key = {
        id: id("ink"),
        projectId: pid,
        name: String(input.name ?? "").trim(),
        prefix: secret.slice(0, 12),
        protocols: Array.isArray(input.protocols) && input.protocols.length ? input.protocols : ["events"],
        rateLimitPerMin: Number(input.rateLimitPerMin) || 120000,
        lastUsedAt: null,
        rotatedAt: null,
        revokedAt: null,
        createdAt: nowISO(),
      };
      mockIngestKeys.unshift(key);
      return send(res, 201, { key, secret });
    }
    const inkRotate = path.match(/^\/ingest-keys\/([^/]+)\/rotate$/);
    if (inkRotate && method === "POST") {
      const pid = projectFor(req);
      const key = mockIngestKeys.find((k) => k.id === inkRotate[1] && k.projectId === pid && !k.revokedAt);
      if (!key) return fail(res, 404, "not_found", "That ingest key does not exist.");
      const secret = `cni_mock_${randomBytes(16).toString("hex")}`;
      key.prefix = secret.slice(0, 12);
      key.rotatedAt = nowISO();
      return send(res, 200, { key, secret });
    }
    const inkMatch = path.match(/^\/ingest-keys\/([^/]+)$/);
    if (inkMatch && method === "DELETE") {
      const pid = projectFor(req);
      const key = mockIngestKeys.find((k) => k.id === inkMatch[1] && k.projectId === pid && !k.revokedAt);
      if (!key) return fail(res, 404, "not_found", "That ingest key does not exist.");
      key.revokedAt = nowISO();
      return send(res, 200, { ok: true });
    }
    if (path === "/ingest-sources" && method === "GET") {
      const pid = projectFor(req);
      return send(res, 200, {
        sources: mockSourceStats.get(pid) ?? [],
        spool: { accepted: 20450, dropped: 3, drained: 20450, pendingBytes: 0, segments: 1 },
      });
    }
    if (path === "/webhook-mappings" && method === "GET") {
      const pid = projectFor(req);
      return send(res, 200, { mappings: mockWebhookMappings.filter((w) => w.projectId === pid) });
    }
    if (path === "/webhook-mappings" && method === "POST") {
      const pid = projectFor(req);
      const slug = String(input.slug ?? "").trim().toLowerCase();
      if (mockWebhookMappings.some((w) => w.slug === slug)) return fail(res, 409, "slug_in_use", "That webhook slug is already taken.");
      const item = {
        id: id("whm"),
        projectId: pid,
        name: String(input.name ?? "").trim(),
        slug,
        eventField: String(input.eventField || "event"),
        eventDefault: String(input.eventDefault || "webhook event"),
        distinctField: String(input.distinctField || "distinct_id"),
        timeField: String(input.timeField || "timestamp"),
        enabled: input.enabled !== false,
        createdAt: nowISO(),
        updatedAt: nowISO(),
      };
      mockWebhookMappings.unshift(item);
      return send(res, 201, item);
    }
    const whmMatch = path.match(/^\/webhook-mappings\/([^/]+)$/);
    if (whmMatch) {
      const pid = projectFor(req);
      const idx = mockWebhookMappings.findIndex((w) => w.id === whmMatch[1] && w.projectId === pid);
      if (idx < 0) return fail(res, 404, "not_found", "That webhook mapping does not exist.");
      if (method === "PATCH") {
        mockWebhookMappings[idx] = { ...mockWebhookMappings[idx]!, ...input, updatedAt: nowISO() };
        return send(res, 200, mockWebhookMappings[idx]);
      }
      if (method === "DELETE") {
        mockWebhookMappings.splice(idx, 1);
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/probes" && method === "GET") return send(res, 200, { enabled: false, probes: [] });
    if (path === "/hosts/default-alerts" && method === "POST") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.hosts) return fail(res, 403, "module_disabled", "Hosts are disabled.");
      let created = 0;
      let existing = 0;
      const rules: Obj[] = [];
      for (const def of mockDefaultHostRules) {
        const found = mockMetricAlerts.find((r) => r.projectId === pid && r.name === def.name);
        if (found) { existing++; rules.push(found); continue; }
        const rule = { id: id("mal"), projectId: pid, ...def, channelId: null, enabled: true, state: "inactive", pendingSince: null, firingSince: null, lastEvalAt: null, lastValue: null, lastError: "", createdAt: nowISO(), updatedAt: nowISO() };
        mockMetricAlerts.push(rule);
        created++;
        rules.push(rule);
      }
      return send(res, 200, { created, existing, rules });
    }
    if (path === "/alert-rules/preview" && method === "POST") {
      const now = Date.now();
      const points = Array.from({ length: 24 }, (_, i) => ({ at: new Date(now - (23 - i) * 3600_000).toISOString(), value: 40 + Math.sin(i) * 25, wouldFire: i >= 19 }));
      return send(res, 200, { kind: String(input.kind ?? "uptime"), windowsChecked: 24, wouldFireCount: points.filter((p) => p.wouldFire).length, firstAt: points.find((p) => p.wouldFire)?.at, lastAt: points.at(-1)?.at, points });
    }
    if (path === "/alert-rules" && method === "GET") {
      const pid = projectFor(req);
      return send(res, 200, { rules: mockAlertRules.filter((r) => r.projectId === pid) });
    }
    if (path === "/alert-rules" && method === "POST") {
      const pid = projectFor(req);
      const rule = { id: id("ar"), projectId: pid, name: String(input.name ?? "Rule"), kind: input.kind ?? "uptime", expr: String(input.expr ?? ""), condition: String(input.condition ?? ""), threshold: Number(input.threshold ?? 0), forSeconds: Number(input.forSeconds ?? 0), windowSeconds: Number(input.windowSeconds ?? 300), severity: input.severity ?? "warn", enabled: Boolean(input.enabled ?? true), channelId: input.channelId ?? null, labels: (input.labels as Obj) ?? {}, annotations: (input.annotations as Obj) ?? {}, state: "inactive", lastError: "", createdAt: nowISO(), updatedAt: nowISO() };
      mockAlertRules.push(rule);
      return send(res, 201, rule);
    }
    const alertRuleMatch = path.match(/^\/alert-rules\/([^/]+)(\/evaluate)?$/);
    if (alertRuleMatch) {
      const idx = mockAlertRules.findIndex((r) => r.id === alertRuleMatch[1] && r.projectId === projectFor(req));
      if (idx < 0) return fail(res, 404, "not_found", "That alert rule does not exist.");
      if (alertRuleMatch[2] && method === "POST") {
        mockAlertRules[idx] = { ...mockAlertRules[idx]!, state: "firing", firingSince: nowISO(), lastEvalAt: nowISO(), lastValue: 74.5, updatedAt: nowISO() };
        return send(res, 200, mockAlertRules[idx]);
      }
      if (method === "PATCH") {
        mockAlertRules[idx] = { ...mockAlertRules[idx]!, ...input, updatedAt: nowISO() };
        return send(res, 200, mockAlertRules[idx]);
      }
      if (method === "DELETE") {
        mockAlertRules.splice(idx, 1);
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/dashboards" && method === "GET") {
      const pid = projectFor(req);
      return send(res, 200, { dashboards: mockDashboards.filter((d) => d.projectId === pid) });
    }
    if (path === "/dashboards" && method === "POST") {
      const pid = projectFor(req);
      const dashboardId = id("dsh");
      const panelInputs = Array.isArray(input.panels) ? (input.panels as Obj[]) : [];
      const panels = panelInputs.map((p, i) => makeMockPanel(pid, dashboardId, { title: String(p.title ?? "Panel"), kind: String(p.kind ?? "line"), query: String(p.query ?? ""), unit: String(p.unit ?? ""), w: Number(p.w ?? 12), h: Number(p.h ?? 6) }, Number(p.x ?? 0), Number(p.y ?? i * 6)));
      const dashboard = { id: dashboardId, projectId: pid, name: String(input.name ?? "Dashboard"), description: String(input.description ?? ""), tags: Array.isArray(input.tags) ? input.tags : [], variables: Array.isArray(input.variables) ? input.variables : [], panels, createdAt: nowISO(), updatedAt: nowISO() };
      mockDashboards.push(dashboard);
      return send(res, 201, { dashboard });
    }
    const dashMatch = path.match(/^\/dashboards\/([^/]+)(\/panels)?$/);
    if (dashMatch && !dashMatch[2]) {
      const idx = mockDashboards.findIndex((d) => d.id === dashMatch[1] && d.projectId === projectFor(req));
      if (idx < 0) return fail(res, 404, "not_found", "That dashboard does not exist.");
      const d = mockDashboards[idx]!;
      if (method === "PATCH") {
        Object.assign(d, { ...input, updatedAt: nowISO() });
        return send(res, 200, { dashboard: d });
      }
      if (method === "DELETE") {
        mockDashboards.splice(idx, 1);
        return send(res, 200, { ok: true });
      }
      if (method === "GET") return send(res, 200, { dashboard: d });
    }
    if (dashMatch && dashMatch[2] && method === "POST") {
      const d = mockDashboards.find((x) => x.id === dashMatch[1] && x.projectId === projectFor(req));
      if (!d) return fail(res, 404, "not_found", "That dashboard does not exist.");
      const p = makeMockPanel(d.projectId, d.id, { title: String(input.title ?? "Panel"), kind: String(input.kind ?? "line"), query: String(input.query ?? ""), unit: String(input.unit ?? ""), w: Number(input.w ?? 12), h: Number(input.h ?? 6) }, Number(input.x ?? 0), Number(input.y ?? 0));
      d.panels.push(p);
      d.updatedAt = nowISO();
      return send(res, 201, { panel: p });
    }
    const panelMatch = path.match(/^\/panels\/([^/]+)$/);
    if (panelMatch) {
      const d = mockDashboards.find((x) => x.projectId === projectFor(req) && x.panels.some((p) => p.id === panelMatch[1]));
      const pidx = d ? d.panels.findIndex((p) => p.id === panelMatch[1]) : -1;
      if (!d || pidx < 0) return fail(res, 404, "not_found", "That panel does not exist.");
      if (method === "PATCH") {
        d.panels[pidx] = { ...d.panels[pidx]!, ...input, updatedAt: nowISO() };
        return send(res, 200, { panel: d.panels[pidx] });
      }
      if (method === "DELETE") {
        d.panels.splice(pidx, 1);
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/dashboard-builtins" && method === "GET") return send(res, 200, { builtins: mockBuiltins });
    const builtinMatch = path.match(/^\/dashboard-builtins\/([^/]+)$/);
    if (builtinMatch && method === "POST") {
      const builtin = mockBuiltins.find((b) => b.id === builtinMatch[1]);
      if (!builtin) return fail(res, 404, "not_found", "That built-in dashboard does not exist.");
      const pid = projectFor(req);
      const existing = mockDashboards.find((d) => d.projectId === pid && d.name === builtin.name);
      if (existing) {
        existing.description = builtin.description;
        existing.updatedAt = nowISO();
        return send(res, 200, { created: 0, updated: 1, unchanged: 0 });
      }
      const dashboardId = id("dsh");
      const defs = builtinPanelDefs(builtin.id);
      const panels = defs.map((def, i) => makeMockPanel(pid, dashboardId, def, (i % 2) * 6, Math.floor(i / 2) * 11));
      mockDashboards.push({ id: dashboardId, projectId: pid, name: builtin.name, description: builtin.description, tags: [builtin.id], variables: [], panels, createdAt: nowISO(), updatedAt: nowISO() });
      return send(res, 200, { created: 1, updated: 0, unchanged: 0 });
    }
    if (path === "/query-rules" && method === "GET") {
      const pid = projectFor(req);
      return send(res, 200, { rules: mockQueryRules.filter((r) => r.projectId === pid) });
    }
    if (path === "/query-rules" && method === "POST") {
      const pid = projectFor(req);
      const rule = { id: id("qr"), projectId: pid, name: String(input.name ?? "Rule"), signal: input.signal === "traces" ? "traces" : "logs", queryText: String(input.queryText ?? ""), condition: input.condition ?? "count_above", threshold: Number(input.threshold ?? 0), windowSeconds: Number(input.windowSeconds ?? 300), forSeconds: Number(input.forSeconds ?? 0), severity: input.severity ?? "warn", enabled: Boolean(input.enabled ?? true), channelId: input.channelId, state: "inactive", lastError: "", createdAt: nowISO(), updatedAt: nowISO() };
      mockQueryRules.push(rule);
      return send(res, 201, { rule });
    }
    const queryRuleMatch = path.match(/^\/query-rules\/([^/]+)(\/evaluate)?$/);
    if (queryRuleMatch) {
      const idx = mockQueryRules.findIndex((r) => r.id === queryRuleMatch[1] && r.projectId === projectFor(req));
      if (idx < 0) return fail(res, 404, "not_found", "That query rule does not exist.");
      if (queryRuleMatch[2] && method === "POST") {
        mockQueryRules[idx] = { ...mockQueryRules[idx]!, state: "firing", firingSince: nowISO(), lastEvalAt: nowISO(), lastCount: 31, updatedAt: nowISO() };
        return send(res, 200, { rule: mockQueryRules[idx] });
      }
      if (method === "PATCH") {
        mockQueryRules[idx] = { ...mockQueryRules[idx]!, ...input, updatedAt: nowISO() };
        return send(res, 200, { rule: mockQueryRules[idx] });
      }
      if (method === "DELETE") {
        mockQueryRules.splice(idx, 1);
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/alerts" && method === "GET") {
      const pid = projectFor(req);
      const state = url.searchParams.get("state");
      const limit = Number(url.searchParams.get("limit") ?? 0);
      const list = mockAlerts.filter((a) => a.projectId === pid && (!state || a.state === state));
      return send(res, 200, { alerts: limit > 0 ? list.slice(0, limit) : list });
    }
    if (path === "/monitors" && method === "GET") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.uptime) return fail(res, 403, "module_disabled", "The uptime module is not enabled for this project.");
      return send(res, 200, { monitors: visibleMonitors(pid) });
    }
    if (path === "/import/uptime-kuma" && method === "POST") {
      const list = (Array.isArray(input) ? input : (input.monitorList ?? input.monitors ?? [])) as Obj[];
      const typeMap: Record<string, string> = { http: "http", https: "http", keyword: "keyword", "json-query": "json", ping: "ping", port: "tcp", dns: "dns", tls: "tls", push: "push" };
      const imported: Obj[] = [];
      const skipped: { name: string; reason: string }[] = [];
      for (const raw of list) {
        const name = String(raw.name ?? "");
        const type = typeMap[String(raw.type ?? "").toLowerCase()];
        if (!name) { skipped.push({ name, reason: "monitor has no name" }); continue; }
        if (!type) { skipped.push({ name, reason: `monitor type ${String(raw.type)} is not supported by crowsnest yet` }); continue; }
        const monitor = { id: id("mon"), name, type, target: String(raw.url ?? raw.hostname ?? ""), domainName: null, status: raw.active === false ? "paused" : "up", intervalSeconds: Number(raw.interval ?? 60), timeoutSeconds: 10, retries: Number(raw.maxretries ?? 0), config: {}, lastCheckAt: null, createdAt: nowISO(), updatedAt: nowISO(), uptime: {}, recent: [], history: [], latency: [], avgMs: 0, importNotes: type === "push" ? ["push monitor gets a new crowsnest token; point the client at the crowsnest push URL"] : [] };
        monitors.unshift(monitor as never);
        monitorProject.set(monitor.id, projectFor(req));
        imported.push(monitor);
      }
      return send(res, 201, { imported, skipped });
    }
    if (path === "/monitors" && method === "POST") {
      const monitor = { id: id("mon"), name: String(input.name), type: String(input.type), target: String(input.target), regions: input.regions ?? [], minRegions: input.minRegions ?? 1, requiredRegions: input.requiredRegions ?? 1, domainName: input.domainName ?? null, status: "up", intervalSeconds: Number(input.intervalSeconds), timeoutSeconds: Number(input.timeoutSeconds ?? 10), retries: Number(input.retries ?? 2), config: input.config ?? {}, lastCheckAt: null, createdAt: nowISO(), updatedAt: nowISO(), uptime: {}, recent: [], history: [], latency: [], avgMs: 0 };
monitors.unshift(monitor as never);
        monitorProject.set(monitor.id, projectFor(req));
        return send(res, 201, { monitor });
    }
    const monitorMatch = path.match(/^\/monitors\/([^/]+)(?:\/(check|pause|resume))?$/);
    if (monitorMatch) {
      const monitor = monitors.find((item) => item.id === monitorMatch[1]);
      if (!monitor) return fail(res, 404, "not_found", "That monitor does not exist.");
      if (projectOfMonitor(monitor.id) !== projectFor(req)) return fail(res, 404, "not_found", "That monitor does not exist.");
      const action = monitorMatch[2];
      if (action === "check" && method === "POST") {
        monitor.lastCheckAt = nowISO();
        return send(res, 200, { monitor });
      }
      if (action === "pause" && method === "POST") monitor.status = "paused";
      if (action === "resume" && method === "POST") monitor.status = "up";
      if (action && method === "POST") return send(res, 200, { monitor });
      if (!action && method === "GET") {
        const sampleDetails: Record<string, Obj> = {
          ntp: { server: String(monitor.target).split(":")[0], port: 123, stratum: 2, offsetMs: 1.4, roundTripMs: 12.8, serverTime: nowISO() },
          snmp: { server: String(monitor.target), oid: "1.3.6.1.2.1.1.3.0", responseOid: "1.3.6.1.2.1.1.3.0", value: "86400", valueType: "timeticks" },
          browser: { url: String(monitor.target), statusCode: 200, title: "Example Domain", finalUrl: String(monitor.target), keywordPresent: true },
        };
        const details = sampleDetails[String(monitor.type)];
        const results = details ? [{ id: 1, monitorId: monitor.id, status: monitor.status === "down" ? "down" : "up", latencyMs: 42, details, createdAt: monitor.lastCheckAt ?? nowISO() }] : [];
        return send(res, 200, { monitor, results, regionalResults: [], incidents: incidents.filter((incident) => incident.monitorId === monitor.id) });
      }
      if (!action && method === "PATCH") {
        Object.assign(monitor, { name: input.name ?? monitor.name, intervalSeconds: input.intervalSeconds ?? monitor.intervalSeconds, timeoutSeconds: input.timeoutSeconds ?? monitor.timeoutSeconds, retries: input.retries ?? monitor.retries, ...(input.regions !== undefined ? { regions: input.regions } : {}), ...(input.minRegions !== undefined ? { minRegions: input.minRegions } : {}), ...(input.requiredRegions !== undefined ? { requiredRegions: input.requiredRegions } : {}), config: input.config ?? monitor.config, updatedAt: nowISO() });
        return send(res, 200, { monitor });
      }
      if (!action && method === "DELETE") {
        monitors.splice(monitors.indexOf(monitor), 1);
        return send(res, 200, { ok: true });
      }
    }

    if (path === "/incidents" && method === "GET") {
      const projectId = projectFor(req);
      return send(res, 200, { incidents: incidents.filter((incident) => projectOfMonitor(incident.monitorId) === projectId) });
    }
    const incidentMatch = path.match(/^\/incidents\/([^/]+)(?:\/events)?$/);
    if (incidentMatch) {
      const incident = incidents.find((item) => item.id === incidentMatch[1]);
      if (!incident) return fail(res, 404, "not_found", "That incident does not exist.");
      const events = incidentEvents.get(incident.id) ?? [];
      if (path.endsWith("/events") && method === "POST") {
        events.push({ id: events.length + 1, text: String(input.text ?? ""), createdAt: nowISO() });
        return send(res, 200, { incident, events });
      }
      if (method === "GET") return send(res, 200, { incident, events });
    }

    if (path === "/calendar" && method === "GET") return send(res, 200, { events: calendarEvents(projectFor(req)) });
    if (path === "/export" && method === "GET") {
      const url = new URL(req.url ?? "", "http://mock");
      if (url.searchParams.get("format") === "csv") {
        const rows = [...domainReports.values()].map((r) => [r.domain.name, r.domain.registrable, r.domain.unicodeName, String(r.domain.verified), String(r.domain.archived), r.expiry, r.certExpiry, r.health, r.providers.registrar ?? "", r.providers.hosting ?? "", r.providers.dns ?? "", r.providers.email ?? "", r.providers.ca ?? "", r.domain.tags.join(";")].join(","));
        return send(res, 200, "name,registrable,unicodeName,verified,archived,expiry,certExpiry,health,registrar,hosting,dnsProvider,emailProvider,ca,tags\n" + rows.join("\n"), { "content-type": "text/csv; charset=utf-8" });
      }
      return send(res, 200, { exportedAt: nowISO(), version: "mock", domains: [...domainReports.values()].map(domainSummary), monitors });
    }
    if (path === "/calendar.ics" && method === "GET") return send(res, 200, "BEGIN:VCALENDAR\nVERSION:2.0\nPRODID:-//crowsnest//mock//EN\nEND:VCALENDAR\n", { "content-type": "text/calendar; charset=utf-8" });
    if (path === "/flags" && method === "GET") {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      return send(res, 200, { flags: mockFlagsFor(req) });
    }
    if (path === "/flags" && method === "POST") {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      const pid = projectFor(req);
      const list = mockFlags.get(pid) ?? [];
      const key = String(input.key ?? "").trim();
      if (!/^[a-z0-9][a-z0-9._-]{0,63}$/.test(key)) return fail(res, 400, "invalid_flag", "flag key must be 1-64 lowercase letters, digits, dots, underscores or hyphens and start with a letter or digit");
      if (list.some((f) => f.key === key)) return fail(res, 409, "flag_exists", "A flag with that key already exists in this project.");
      const flag = {
        id: id("flg"), key, name: String(input.name ?? ""), description: String(input.description ?? ""),
        type: input.type === "multivariate" ? "multivariate" : "boolean", enabled: input.enabled === true,
        rolloutPercent: Number(input.rolloutPercent ?? 0), variants: Array.isArray(input.variants) ? input.variants : [],
        defaultVariant: String(input.defaultVariant ?? (input.type === "multivariate" ? "control" : "false")),
        conditions: Array.isArray(input.conditions) ? input.conditions : [], environments: input.environments ?? {},
        createdAt: nowISO(), updatedAt: nowISO(),
      };
      list.push(flag);
      mockFlags.set(pid, list);
      return send(res, 201, { flag });
    }
    if (path === "/flag-definitions" && method === "GET") {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      const defs = mockFlagsFor(req).map(({ id: _id, createdAt: _c, updatedAt: _u, ...rest }) => rest);
      return send(res, 200, { flags: defs, count: defs.length });
    }
    if (path === "/flags/import" && method === "POST") {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      const pid = projectFor(req);
      const list = mockFlags.get(pid) ?? [];
      const entries = Array.isArray(input.flags) ? (input.flags as Obj[]) : null;
      if (!entries) return fail(res, 400, "invalid_json", "Send {\"flags\":[...]} with a PostHog flag export array.");
      const dryRun = input.dryRun === true;
      const opMap: Record<string, string> = {
        exact: "equals", is_not: "not_equals", icontains: "contains", not_icontains: "not_contains",
        regex: "regex", gt: "gt", gte: "gte", lt: "lt", lte: "lte", is_set: "is_set", is_not_set: "is_not_set",
      };
      const results: Obj[] = [];
      let created = 0, updated = 0, unchanged = 0, skipped = 0;
      const seenKeys = new Set<string>();
      for (const raw of entries) {
        const key = String(raw?.key ?? "").trim();
        const issues: Obj[] = [];
        const skipWith = (code: string, message: string) => {
          issues.push({ key, code, message });
          skipped += 1;
          results.push({ key, action: "skipped", skipReason: code, issues });
        };
        if (!key) { skipWith("missing_key", "flag has no key"); continue; }
        if (seenKeys.has(key)) { skipWith("duplicate_in_export", "duplicate key in export; the first definition was kept"); continue; }
        seenKeys.add(key);
        if (raw.deleted === true) { skipWith("deleted", "flag is deleted in PostHog"); continue; }
        if (!/^[a-z0-9][a-z0-9._-]{0,63}$/.test(key)) { skipWith("invalid_key", "flag key must be 1-64 lowercase letters, digits, dots, underscores or hyphens"); continue; }
        const filters = (raw.filters && typeof raw.filters === "object" ? raw.filters : {}) as Obj;
        const groups = Array.isArray(filters.groups) ? (filters.groups as Obj[]) : [];
        if (groups.length > 1) issues.push({ key, code: "extra_groups_ignored", message: `${groups.length - 1} additional group(s) cannot be represented in one crowsnest flag; only the first group was imported` });
        const group = groups[0] ?? {};
        const props = Array.isArray(group.properties) ? (group.properties as Obj[]) : [];
        const conditions: Obj[] = [];
        let unsupported = "";
        for (const prop of props) {
          const propKey = String(prop?.key ?? "").trim();
          const propType = String(prop?.type ?? "person");
          const operator = String(prop?.operator ?? "");
          const mapped = opMap[operator];
          if (!propKey || !mapped || (propType !== "person" && propType !== "group" && propType !== "")) {
            unsupported = `property ${propKey || "?"} uses unsupported operator ${operator || "?"} or type ${propType}`;
            break;
          }
          const cond: Obj = { property: propKey, operator: mapped };
          if (propType === "group") cond.groupType = String(prop.group_type_index ?? "0");
          if (mapped !== "is_set" && mapped !== "is_not_set" && prop.value !== undefined) cond.value = prop.value;
          conditions.push(cond);
          if (operator === "icontains" || operator === "not_icontains") issues.push({ key, code: "case_insensitive_approximated", message: `property ${propKey} operator ${operator} is case-insensitive in PostHog; imported as case-sensitive ${mapped}` });
        }
        if (unsupported) {
          issues.push({ key, code: "unsupported_condition", message: unsupported });
          skipped += 1;
          results.push({ key, action: "skipped", skipReason: "unsupported_condition", issues });
          continue;
        }
        const mv = filters.multivariate && typeof filters.multivariate === "object" ? (filters.multivariate as Obj) : null;
        const variantSpecs = mv && Array.isArray(mv.variants) ? (mv.variants as Obj[]) : [];
        let type = "boolean";
        let variants: Obj[] = [];
        let defaultVariant = "false";
        if (variantSpecs.length >= 2) {
          type = "multivariate";
          const total = variantSpecs.reduce((sum, v) => sum + Math.max(0, Number(v?.rollout_percentage ?? 0) || 0), 0);
          if (total <= 0) {
            issues.push({ key, code: "zero_variant_rollout", message: "variant rollout weights sum to more than 0 is required" });
            skipped += 1;
            results.push({ key, action: "skipped", skipReason: "zero_variant_rollout", issues });
            continue;
          }
          const payloads = filters.payloads && typeof filters.payloads === "object" ? (filters.payloads as Obj) : {};
          let acc = 0;
          variants = variantSpecs.map((v, i) => {
            const vk = String(v?.key ?? "").trim();
            const rawPct = Math.max(0, Number(v?.rollout_percentage ?? 0) || 0);
            const pct = i === variantSpecs.length - 1
              ? Math.max(0, Math.round((100 - acc) * 100) / 100)
              : Math.round((rawPct / total) * 100 * 100) / 100;
            if (i < variantSpecs.length - 1) acc += pct;
            const out: Obj = { key: vk, rolloutPercent: pct };
            if (payloads[vk] !== undefined && payloads[vk] !== null) {
              const payload = payloads[vk];
              if (JSON.stringify(payload).length <= 4096) out.payload = payload;
              else issues.push({ key, code: "payload_too_large_dropped", message: `payload for variant ${vk} exceeds 4096 bytes and was dropped` });
            }
            return out;
          });
          defaultVariant = variants.some((v) => v.key === "control") ? "control" : String(variants[0]?.key ?? "");
        } else if (variantSpecs.length === 1) {
          issues.push({ key, code: "single_variant_ignored", message: "PostHog flag has a single variant; imported as a boolean flag" });
        }
        const activeKnown = raw.active === true || raw.active === false;
        if (!activeKnown) issues.push({ key, code: "active_defaulted_false", message: "flag has no active field; imported as disabled" });
        const rolloutRaw = group.rollout_percentage !== undefined ? Number(group.rollout_percentage) : Number(raw.rollout_percentage ?? 100);
        const rolloutPercent = Math.max(0, Math.min(100, Number.isFinite(rolloutRaw) ? rolloutRaw : 100));
        const name = String(raw.name ?? "").trim().slice(0, 120) || key;
        const description = String(raw.description ?? "").trim().slice(0, 500);
        const index = list.findIndex((f) => f.key === key);
        const existing = index >= 0 ? list[index] : undefined;
        const definition: Obj = {
          name, description, type, enabled: raw.active === true, rolloutPercent, variants, defaultVariant, conditions,
          environments: existing ? existing.environments ?? {} : {},
        };
        if (existing && definition.description === "") definition.description = String(existing.description ?? "");
        const comparable = (f: Obj) => JSON.stringify([f.name, f.description, f.type, f.enabled, f.rolloutPercent, f.variants, f.defaultVariant, f.conditions, f.environments ?? {}]);
        if (existing) {
          if (comparable(definition) === comparable(existing)) {
            unchanged += 1;
            results.push({ key, action: "unchanged", type, issues });
            continue;
          }
          updated += 1;
          if (!dryRun) list[index] = { ...existing, ...definition, key, updatedAt: nowISO() };
          results.push({ key, action: "updated", type, issues });
        } else {
          created += 1;
          if (!dryRun) list.push({ id: id("flg"), key, ...definition, createdAt: nowISO(), updatedAt: nowISO() });
          results.push({ key, action: "created", type, issues });
        }
      }
      if (!dryRun) mockFlags.set(pid, list);
      return send(res, 200, { dryRun, total: entries.length, created, updated, unchanged, skipped, results });
    }
    const flagKeyMatch = path.match(/^\/flags\/([^/]+)$/);
    if (flagKeyMatch) {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      const pid = projectFor(req);
      const list = mockFlags.get(pid) ?? [];
      const key = decodeURIComponent(flagKeyMatch[1] ?? "");
      const index = list.findIndex((f) => f.key === key);
      if (index < 0) return fail(res, 404, "not_found", "That flag does not exist.");
      if (method === "GET") return send(res, 200, { flag: list[index] });
      if (method === "PATCH") {
        list[index] = { ...list[index], ...input, key, updatedAt: nowISO() };
        return send(res, 200, { flag: list[index] });
      }
      if (method === "DELETE") {
        list.splice(index, 1);
        return send(res, 200, { ok: true, key });
      }
    }
    if (path === "/experiments" && method === "GET") {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      return send(res, 200, { experiments: mockExperiments });
    }
    if (path === "/experiments" && method === "POST") {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      const name = String(input.name ?? "").trim();
      const flagKey = String(input.flagKey ?? "").trim();
      const goalEvent = String(input.goalEvent ?? "").trim();
      if (!name || !flagKey || !goalEvent) return fail(res, 400, "invalid_experiment", "name, flagKey and goalEvent are required");
      if (!mockFlagsFor(req).some((f) => f.key === flagKey)) return fail(res, 400, "invalid_experiment", "Choose an existing flag for this experiment.");
      const experiment = { id: id("exp"), name, flagKey, goalEvent, minSample: Number(input.minSample ?? 30) || 30, createdAt: nowISO(), updatedAt: nowISO() };
      mockExperiments.push(experiment);
      return send(res, 201, { experiment });
    }
    const expResultsMatch = path.match(/^\/experiments\/([^/]+)\/results$/);
    if (expResultsMatch && method === "GET") {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      const exp = mockExperiments.find((e) => e.id === expResultsMatch[1]);
      if (!exp) return fail(res, 404, "not_found", "That experiment does not exist.");
      const flag = mockFlagsFor(req).find((f) => f.key === exp.flagKey);
      return send(res, 200, { experiment: exp, flag, results: mockFlagResults(exp, flag) });
    }
    const expMatch = path.match(/^\/experiments\/([^/]+)$/);
    if (expMatch) {
      if (!mockProjects[projectFor(req)]?.modules.flags) return fail(res, 403, "module_disabled", "The flags module is not enabled for this project.");
      const index = mockExperiments.findIndex((e) => e.id === expMatch[1]);
      if (index < 0) return fail(res, 404, "not_found", "That experiment does not exist.");
      if (method === "GET") return send(res, 200, { experiment: mockExperiments[index] });
      if (method === "PATCH") {
        mockExperiments[index] = { ...mockExperiments[index], ...input, updatedAt: nowISO() };
        return send(res, 200, { experiment: mockExperiments[index] });
      }
      if (method === "DELETE") {
        mockExperiments.splice(index, 1);
        return send(res, 200, { ok: true, id: expMatch[1] });
      }
    }
    if (path === "/settings" && method === "GET") return send(res, 200, settings);
    if (path === "/settings" && method === "PUT") {
      Object.assign(settings, input, { updatedAt: nowISO() });
      return send(res, 200, settings);
    }
    if (path === "/settings/schema" && method === "GET") {
      return send(res, 200, {
        groups: runtimeGroups,
        settings: runtimeDefinitions.map((def) => ({ ...def, env: def.key, secret: Boolean(def.secret), hotReload: Boolean(def.hot), restartRequired: !def.hot, bootstrapOnly: false })),
        bootstrapOnly: runtimeBootstrap,
      });
    }
    if (path === "/settings/runtime" && method === "GET") {
      return send(res, 200, {
        settings: runtimeDefinitions.map(runtimeEntry),
        envSync: runtimeEnvSync(),
        restartRequired: runtimeDefinitions.filter((def) => !def.hot && runtimeOverrides.has(def.key)).map((def) => def.key),
        bootstrapOnly: runtimeBootstrap,
      });
    }
    if (path === "/settings/runtime" && method === "PATCH") {
      const values = (input.values ?? {}) as Record<string, unknown>;
      const dryRun = input.dryRun === true;
      const keys = Object.keys(values);
      if (keys.length === 0) return fail(res, 400, "invalid_settings", "values: no settings provided");
      const clean: Record<string, string> = {};
      for (const key of keys) {
        const def = runtimeDefinition(key);
        if (!def) return fail(res, 400, "invalid_settings", `${key}: unknown setting`);
        const raw = values[key];
        if (typeof raw !== "string" && typeof raw !== "number" && typeof raw !== "boolean") return fail(res, 400, "invalid_settings", `${key}: use a string, number or boolean value`);
        const value = String(raw).trim();
        const problem = runtimeValidate(def, value);
        if (problem) return fail(res, 400, "invalid_settings", `${key}: ${problem}`);
        clean[key] = value;
      }
      const applied = keys.map((key) => {
        const def = runtimeDefinition(key)!;
        const previousSource = runtimeSource(key);
        const previous = runtimeEffective(key, def);
        const next = clean[key]!;
        const changed = runtimeOverrides.get(key) !== next;
        if (!dryRun) runtimeOverrides.set(key, next);
        return {
          key, type: def.type, group: def.group, secret: Boolean(def.secret), changed, previousSource, source: "override",
          previousValue: def.secret ? null : previous, value: def.secret ? null : next,
          hotReload: Boolean(def.hot), restartRequired: !def.hot,
        };
      });
      if (!dryRun) runtimeSyncState.lastSyncedAt = nowISO();
      return send(res, 200, {
        dryRun, preview: dryRun, applied,
        restartRequired: applied.filter((c) => c.changed && c.restartRequired).map((c) => c.key),
        envSync: runtimeEnvSync(),
      });
    }
    if (path === "/settings/runtime/sync" && method === "POST") {
      const dryRun = input.dryRun === true;
      if (!dryRun) runtimeSyncState.lastSyncedAt = nowISO();
      return send(res, 200, { dryRun, items: [], repaired: [], changed: [], envSync: runtimeEnvSync() });
    }
    const runtimeKeyMatch = path.match(/^\/settings\/runtime\/([^/]+)$/);
    if (runtimeKeyMatch) {
      const key = decodeURIComponent(runtimeKeyMatch[1] ?? "");
      const def = runtimeDefinition(key);
      if (!def) return fail(res, 404, "not_found", "That runtime setting does not exist.");
      if (method === "GET") return send(res, 200, runtimeEntry(def));
      if (method === "DELETE") {
        const removed = runtimeOverrides.delete(key);
        runtimeSyncState.lastSyncedAt = nowISO();
        return send(res, 200, { key, removed, envSync: runtimeEnvSync() });
      }
    }
    if (path === "/settings/diff" && method === "GET") {
      return send(res, 200, { dryRun: true, items: [], repaired: [], changed: [], envSync: runtimeEnvSync() });
    }
    if (path === "/notification-channels" && method === "GET") return send(res, 200, { channels: channels.map(publicChannel) });
    if (path === "/notification-channels" && method === "POST") {
      const channel = { id: id("chan"), name: input.name, kind: input.kind, target: input.target, events: input.events ?? [], enabled: input.enabled ?? true, config: input.config ?? {}, createdAt: nowISO() };
      channels.push(channel);
      return send(res, 200, { channel: publicChannel(channel) });
    }
    const channelMatch = path.match(/^\/notification-channels\/([^/]+)(?:\/test)?$/);
    if (channelMatch) {
      const index = channels.findIndex((channel) => channel.id === channelMatch[1]);
      if (index < 0) return fail(res, 404, "not_found", "That channel does not exist.");
      if (path.endsWith("/test") && method === "POST") {
        const ch = channels[index]!;
        if (input.confirm === true || url.searchParams.get("confirm") === "true") {
          return send(res, 200, { ok: true, delivered: true, confirmed: true, channelId: ch.id, channel: String(ch.name ?? "") });
        }
        return send(res, 202, { ok: true, queued: true });
      }
      if (method === "PATCH") {
        const current = channels[index]!;
        const patch = { ...input };
        const currentConfig = (current.config ?? {}) as Obj;
        const patchConfig = (patch.config ?? {}) as Obj;
        if (current.kind === "matrix" && patch.config && !("accessToken" in patchConfig) && currentConfig.accessToken) {
          patch.config = { ...patchConfig, accessToken: currentConfig.accessToken };
        }
        if (current.kind === "herald" && patch.config && !("apiKey" in patchConfig) && currentConfig.apiKey) {
          patch.config = { ...patchConfig, apiKey: currentConfig.apiKey };
        }
        channels[index] = { ...current, ...patch };
        return send(res, 200, { channel: publicChannel(channels[index]!) });
      }
      if (method === "DELETE") {
        channels.splice(index, 1);
        for (let ruleIndex = notificationRules.length - 1; ruleIndex >= 0; ruleIndex--) {
          if (notificationRules[ruleIndex]!.channelId === channelMatch[1]) notificationRules.splice(ruleIndex, 1);
        }
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/webpush/vapid-key" && method === "GET") {
      return send(res, 200, { publicKey: "BEl62iUYgUivxIkv69yViEuiBIa-Ib9-SkvMeAtA3LFgDzkrxZJjSgSnfckjBJuBkr3qBUYIHBQFLXYp5Nksh8U", enabled: true });
    }
    if (path === "/webpush/subscriptions" && method === "GET") {
      return send(res, 200, { subscriptions: [] });
    }
    if (path === "/webpush/subscriptions" && method === "POST") {
      return send(res, 201, { subscription: { id: id("wps"), userId: "usr_mock", endpoint: String(input.endpoint ?? ""), userAgent: "mock", createdAt: nowISO() } });
    }
    if (path.match(/^\/webpush\/subscriptions\/[^/]+$/) && method === "DELETE") {
      return send(res, 200, { ok: true });
    }
    if (path === "/notification-rules" && method === "GET") return send(res, 200, { rules: notificationRules });
    if (path === "/notification-rules" && method === "POST") {
      const rule = { id: id("nrl"), name: input.name, event: input.event, matchType: input.matchType, matchValue: input.matchValue ?? "", channelId: input.channelId, enabled: input.enabled ?? true, createdAt: nowISO(), updatedAt: nowISO() };
      notificationRules.push(rule);
      return send(res, 200, { rule });
    }
    const ruleMatch = path.match(/^\/notification-rules\/([^/]+)$/);
    if (ruleMatch) {
      const index = notificationRules.findIndex((rule) => rule.id === ruleMatch[1]);
      if (index < 0) return fail(res, 404, "not_found", "That notification rule does not exist.");
      if (method === "PATCH") {
        notificationRules[index] = { ...notificationRules[index], ...input, updatedAt: nowISO() };
        return send(res, 200, { rule: notificationRules[index] });
      }
      if (method === "DELETE") {
        notificationRules.splice(index, 1);
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/api-keys" && method === "GET") return send(res, 200, { keys: apiKeys });
    if (path === "/api-keys" && method === "POST") {
      const pid = projectFor(req);
      const token = `cn_mock_${randomBytes(16).toString("hex")}`;
      const projectId = input.projectId === null ? null : (typeof input.projectId === "string" && input.projectId ? input.projectId : pid);
      const key = { id: id("key"), name: input.name, prefix: token.slice(0, 14), scopes: input.scopes ?? [], projectId, createdAt: nowISO(), lastUsedAt: null, revokedAt: null };
      apiKeys.push(key);
      return send(res, 201, { key, token });
    }
    const keyMatch = path.match(/^\/api-keys\/([^/]+)$/);
    if (keyMatch && method === "DELETE") {
      const key = apiKeys.find((item) => item.id === keyMatch[1]);
      if (!key) return fail(res, 404, "not_found", "That API key does not exist.");
      key.revokedAt = nowISO();
      return send(res, 200, { ok: true });
    }
    if (path === "/status-pages" && method === "GET") {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.status_pages) return fail(res, 403, "module_disabled", "The status_pages module is not enabled for this project.");
      return send(res, 200, { pages: mockStatusPages.get(pid) ?? [] });
    }
    const subscribersMatch = path.match(/^\/status-pages\/([^/]+)\/subscribers(?:\/([^/]+))?$/);
    if (subscribersMatch) {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.status_pages) return fail(res, 403, "module_disabled", "The status_pages module is not enabled for this project.");
      const list = mockStatusPages.get(pid) ?? [];
      const slug = subscribersMatch[1]!;
      const page = list.find((p) => p.slug === slug);
      if (!page) return fail(res, 404, "not_found", "That status page does not exist.");
      const subs = mockStatusSubscribers.get(String(page.id)) ?? [];
      if (method === "GET" && !subscribersMatch[2]) return send(res, 200, { subscribers: subs });
      if (method === "DELETE" && subscribersMatch[2]) {
        const next = subs.filter((s) => s.id !== subscribersMatch[2]);
        if (next.length === subs.length) return fail(res, 404, "not_found", "That subscriber does not exist.");
        mockStatusSubscribers.set(String(page.id), next);
        return send(res, 204, "");
      }
    }
    const statusMatch = path.match(/^\/status-pages\/([^/]+)$/);
    if (statusMatch) {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.status_pages) return fail(res, 403, "module_disabled", "The status_pages module is not enabled for this project.");
      const list = mockStatusPages.get(pid) ?? [];
      const slug = statusMatch[1]!;
      if (method === "GET") {
        const found = list.find((p) => p.slug === slug);
        return found ? send(res, 200, found) : fail(res, 404, "not_found", "That status page does not exist.");
      }
      if (method === "PUT") {
        const idx = list.findIndex((p) => p.slug === slug);
        const prev = idx >= 0 ? list[idx]! : {};
        const pageID = String(prev.id ?? id("stp"));
        const cssRaw = input.customCss !== undefined ? String(input.customCss ?? "") : String(prev.customCss ?? "");
        if (new TextEncoder().encode(cssRaw).length > 20 * 1024) {
          return fail(res, 400, "invalid_custom_css", "custom CSS is larger than 20 KiB");
        }
        let passwordProtected = Boolean(prev.passwordProtected);
        if (input.password !== undefined) {
          const pw = String(input.password ?? "");
          if (pw === "") {
            mockPagePasswords.delete(pageID);
            passwordProtected = false;
          } else {
            if (pw.length < 8 || pw.length > 72) return fail(res, 400, "invalid_password", "Use a password of at least 8 characters.");
            mockPagePasswords.set(pageID, pw);
            passwordProtected = true;
          }
        }
        const next: Obj = {
          id: pageID, slug, title: input.title ?? slug, groups: input.groups ?? [],
          customCss: mockSanitizeCss(cssRaw),
          passwordProtected,
          private: input.private !== undefined ? Boolean(input.private) : Boolean(prev.private),
          createdAt: prev.createdAt ?? nowISO(), updatedAt: nowISO(),
        };
        if (idx >= 0) list[idx] = next;
        else list.push(next);
        mockStatusPages.set(pid, list);
        return send(res, 200, next);
      }
    }
    if (path === "/maintenance-windows" && method === "GET") return send(res, 200, { windows: maintenanceWindows });
    if (path === "/maintenance-windows" && method === "POST") {
      const domainName = input.domainId ? [...domainReports.values()].find((r) => r.domain.id === input.domainId)?.domain?.name ?? null : null;
      const w = { id: id("mnt"), title: input.title, domainId: input.domainId ?? null, domainName, monitorId: input.monitorId ?? null, startsAt: input.startsAt, endsAt: input.endsAt, rrule: input.rrule ?? null, createdAt: nowISO() };
      maintenanceWindows.push(w);
      return send(res, 201, w);
    }
    const mntMatch = path.match(/^\/maintenance-windows\/([^/]+)$/);
    if (mntMatch && method === "DELETE") {
      const idx = maintenanceWindows.findIndex((w) => w.id === mntMatch[1]);
      if (idx === -1) return fail(res, 404, "not_found", "That maintenance window does not exist.");
      maintenanceWindows.splice(idx, 1);
      return send(res, 204, "");
    }
    if (path.startsWith("/push/") && method !== "OPTIONS") return send(res, 200, { ok: true });

    // Soundings (v1.2 metrics) mock routes, strictly project-module gated.
    const checkMetricsEnabled = () => {
      const pid = projectFor(req);
      if (!mockProjects[pid]?.modules.metrics) {
        fail(res, 403, "module_disabled", "The metrics module is not enabled for this project.");
        return "";
      }
      return pid;
    };
    if ((path === "/query" || path === "/query_range") && (method === "GET" || method === "POST")) {
      if (!checkMetricsEnabled()) return;
      const q = url.searchParams.get("query") || String(input.query ?? "node_cpu_usage_percent");
      const nowSec = Math.floor(Date.now() / 1000);
      if (path === "/query") {
        const result = buildMockRange(q, nowSec - 300, nowSec, 300).map((s) => ({ metric: s.metric, value: s.values[s.values.length - 1] }));
        return send(res, 200, { status: "success", data: { resultType: "vector", result } });
      }
      const startSec = Number(url.searchParams.get("start") ?? nowSec - 3600);
      const endSec = Number(url.searchParams.get("end") ?? nowSec);
      const rawStep = String(url.searchParams.get("step") ?? "60s");
      const stepSec = rawStep.endsWith("m") ? parseFloat(rawStep) * 60 : parseFloat(rawStep) || 60;
      return send(res, 200, { status: "success", data: { resultType: "matrix", result: buildMockRange(q, startSec, endSec, stepSec) } });
    }
    if (path === "/labels" && (method === "GET" || method === "POST")) {
      if (!checkMetricsEnabled()) return;
      return send(res, 200, { status: "success", data: ["__name__", "env", "instance", "job", "monitor", "route", "type"] });
    }
    const lblValMatch = path.match(/^\/label\/([^/]+)\/values$/);
    if (lblValMatch && method === "GET") {
      if (!checkMetricsEnabled()) return;
      const name = decodeURIComponent(lblValMatch[1]!);
      if (name === "__name__") return send(res, 200, { status: "success", data: Object.keys(mockMetricCatalog) });
      const vals = new Set<string>();
      for (const m of Object.values(mockMetricCatalog)) for (const s of m.series) if (s.labels[name]) vals.add(s.labels[name]!);
      return send(res, 200, { status: "success", data: [...vals].sort() });
    }
    if (path === "/series" && (method === "GET" || method === "POST")) {
      if (!checkMetricsEnabled()) return;
      return send(res, 200, { status: "success", data: Object.values(mockMetricCatalog).flatMap((m) => m.series.map((s) => s.labels)) });
    }
    if (path === "/metadata" && method === "GET") {
      if (!checkMetricsEnabled()) return;
      const data: Record<string, Obj[]> = {};
      for (const [k, v] of Object.entries(mockMetricCatalog)) data[k] = [{ type: v.type, help: v.help, unit: v.unit }];
      return send(res, 200, { status: "success", data });
    }
    if (path === "/metrics/cardinality" && method === "GET") {
      if (!checkMetricsEnabled()) return;
      const topMetrics = Object.entries(mockMetricCatalog).map(([name, m]) => ({ name, series: m.series.length })).sort((a, b) => b.series - a.series);
      return send(res, 200, {
        mode: "embedded",
        retentionSeconds: 30 * 86400,
        maxSeriesPerMetric: 50000,
        activeSeries: topMetrics.reduce((s, m) => s + m.series, 0),
        uniqueMetrics: topMetrics.length,
        droppedSeries: 0,
        topMetrics,
        topLabels: [
          { name: "__name__", values: topMetrics.length, series: 12 },
          { name: "job", values: 2, series: 10 },
          { name: "env", values: 1, series: 10 },
          { name: "instance", values: 4, series: 7 },
          { name: "route", values: 3, series: 3 },
        ],
      });
    }
    if (path === "/metrics/targets" && method === "GET") {
      const pid = checkMetricsEnabled();
      if (!pid) return;
      return send(res, 200, { targets: mockScrapeTargets.filter((t) => t.projectId === pid) });
    }
    if (path === "/metrics/targets" && method === "POST") {
      const pid = checkMetricsEnabled();
      if (!pid) return;
      const t = { id: id("scr"), projectId: pid, name: String(input.name), job: String(input.job), url: String(input.url), intervalSeconds: Number(input.intervalSeconds ?? 30), timeoutSeconds: Number(input.timeoutSeconds ?? 10), labels: (input.labels as Obj) ?? {}, hasBearerToken: Boolean(input.bearerToken), enabled: Boolean(input.enabled ?? true), lastScrapeAt: null, lastStatus: "pending", lastError: "", lastDurationMs: 0, lastSamples: 0, createdAt: nowISO(), updatedAt: nowISO() };
      mockScrapeTargets.push(t);
      return send(res, 201, t);
    }
    const scrMatch = path.match(/^\/metrics\/targets\/([^/]+)(\/scrape)?$/);
    if (scrMatch) {
      const pid = checkMetricsEnabled();
      if (!pid) return;
      const idx = mockScrapeTargets.findIndex((t) => t.id === scrMatch[1] && t.projectId === pid);
      if (idx < 0) return fail(res, 404, "not_found", "That scrape target does not exist.");
      if (scrMatch[2] && method === "POST") {
        mockScrapeTargets[idx] = { ...mockScrapeTargets[idx]!, lastStatus: "up", lastError: "", lastDurationMs: 12, lastSamples: 140, lastScrapeAt: nowISO(), updatedAt: nowISO() };
        return send(res, 200, mockScrapeTargets[idx]);
      }
      if (method === "PATCH") {
        mockScrapeTargets[idx] = { ...mockScrapeTargets[idx]!, ...input, updatedAt: nowISO() };
        return send(res, 200, mockScrapeTargets[idx]);
      }
      if (method === "DELETE") {
        mockScrapeTargets.splice(idx, 1);
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/metrics/alerts" && method === "GET") {
      const pid = checkMetricsEnabled();
      if (!pid) return;
      return send(res, 200, { rules: mockMetricAlerts.filter((r) => r.projectId === pid) });
    }
    if (path === "/metrics/alerts" && method === "POST") {
      const pid = checkMetricsEnabled();
      if (!pid) return;
      const r = { id: id("mal"), projectId: pid, name: String(input.name), expr: String(input.expr), forSeconds: Number(input.forSeconds ?? 60), severity: String(input.severity ?? "warning"), labels: (input.labels as Obj) ?? {}, annotations: (input.annotations as Obj) ?? {}, channelId: input.channelId ?? null, enabled: Boolean(input.enabled ?? true), state: "inactive", pendingSince: null, firingSince: null, lastEvalAt: null, lastValue: null, lastError: "", createdAt: nowISO(), updatedAt: nowISO() };
      mockMetricAlerts.push(r);
      return send(res, 201, r);
    }
    const malMatch = path.match(/^\/metrics\/alerts\/([^/]+)(\/evaluate)?$/);
    if (malMatch) {
      const pid = checkMetricsEnabled();
      if (!pid) return;
      const idx = mockMetricAlerts.findIndex((r) => r.id === malMatch[1] && r.projectId === pid);
      if (idx < 0) return fail(res, 404, "not_found", "That metric alert rule does not exist.");
      if (malMatch[2] && method === "POST") {
        mockMetricAlerts[idx] = { ...mockMetricAlerts[idx]!, state: "firing", firingSince: nowISO(), lastEvalAt: nowISO(), lastValue: 74.5, updatedAt: nowISO() };
        return send(res, 200, mockMetricAlerts[idx]);
      }
      if (method === "PATCH") {
        mockMetricAlerts[idx] = { ...mockMetricAlerts[idx]!, ...input, updatedAt: nowISO() };
        return send(res, 200, mockMetricAlerts[idx]);
      }
      if (method === "DELETE") {
        mockMetricAlerts.splice(idx, 1);
        return send(res, 200, { ok: true });
      }
    }
    if (path === "/import/prometheus" && method === "POST") {
      if (!checkMetricsEnabled()) return;
      return send(res, 200, { kind: String(input.kind ?? "rules"), imported: 1, warnings: [], dryRun: Boolean(input.dryRun) });
    }

    return fail(res, 404, "not_found", `The mock API does not implement ${method} ${path}.`);
  };

  return {
    name: "crowsnest-mock-api",
    configureServer(server) {
      server.middlewares.use("/api/v1", (req, res, next) => {
        void handle(req, res).catch((error: unknown) => {
          server.config.logger.error(`mock api: ${error instanceof Error ? error.message : String(error)}`);
          next(error);
        });
      });
    },
  };
}

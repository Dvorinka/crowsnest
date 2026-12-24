import { randomBytes } from "node:crypto";
import type { IncomingMessage, ServerResponse } from "node:http";

import type { Plugin } from "vite";

import type { components } from "../src/api/schema";

import { eventSchema, ingestEvents, listEvents, queryEvents } from "./events.ts";
import { domains as fixtureDomains, incidents as fixtureIncidents, monitors as fixtureMonitors, NOW as fixtureNow } from "../src/fixtures.ts";

type Obj = Record<string, unknown>;
type Handler = (req: IncomingMessage, res: ServerResponse) => Promise<void>;

const DAY = 86_400_000;
const shift = (date: Date) => new Date(date.getTime() + Date.now() - fixtureNow.getTime());
const iso = (date: Date) => shift(date).toISOString();
const nowISO = () => new Date().toISOString();
const id = (prefix: string) => `${prefix}_mock_${randomBytes(5).toString("hex")}`;

const user = { id: "usr_mock_owner", email: "owner@crowsnest.local", name: "Mock Owner", role: "owner", createdAt: iso(new Date(fixtureNow.getTime() - 180 * DAY)) };
const users = new Map<string, components["schemas"]["User"]>([[user.id, { ...user, role: "owner" }]]);
const settings = {
  orgName: "crowsnest mock",
  publicUrl: "http://localhost:5173",
  domainRecheckSeconds: 21600,
  retentionDays: 90,
  quietHours: {},
  updatedAt: nowISO(),
};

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

const MOCK_MODULES = ["uptime", "domains", "status_pages", "hosts", "metrics", "logs", "traces", "issues", "sessions", "analytics", "inbox"] as const;
type MockModule = (typeof MOCK_MODULES)[number];

type MockProject = {
  id: string;
  workspaceId: string;
  name: string;
  slug: string;
  modules: Record<MockModule, boolean>;
};

const mockWorkspace = { id: "ws_mock", name: "crowsnest mock", slug: "crowsnest-mock", createdAt: nowISO() };

/** Two projects with different toggles, so the rail and settings can be told apart. */
const mockProjects: Record<string, MockProject> = {
  proj_mock_prod: {
    id: "proj_mock_prod",
    workspaceId: "ws_mock",
    name: "Production site",
    slug: "production-site",
    modules: { uptime: true, domains: true, status_pages: true, hosts: false, metrics: false, logs: false, traces: false, issues: false, sessions: false, analytics: false, inbox: false },
  },
  proj_mock_staging: {
    id: "proj_mock_staging",
    workspaceId: "ws_mock",
    name: "Staging",
    slug: "staging",
    modules: { uptime: true, domains: false, status_pages: false, hosts: true, metrics: true, logs: false, traces: false, issues: false, sessions: false, analytics: false, inbox: false },
  },
};

const defaultProjectId = "proj_mock_prod";
const selectedProjects = new Map<string, string>();
const mockStatusPages = new Map<string, Obj[]>([
  [defaultProjectId, [{
    id: "stp_mock",
    slug: "mock",
    title: "crowsnest mock",
    groups: [
      { name: "Websites", monitorIds: [monitors[0]?.id, monitors[5]?.id, monitors[9]?.id].filter(Boolean) },
      { name: "Products", monitorIds: [monitors[2]?.id, monitors[3]?.id, monitors[1]?.id].filter(Boolean) },
    ],
    createdAt: nowISO(),
    updatedAt: nowISO(),
  }]],
]);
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
const channels: Obj[] = [
  { id: "chan_mock_email", name: "Ops email", kind: "email", target: "ops@crowsnest.local", events: ["down", "expiry", "change", "test"], enabled: true, config: {}, createdAt: nowISO() },
  { id: "chan_mock_hook", name: "Signed webhook", kind: "webhook", target: "https://hooks.crowsnest.local/crowsnest", events: ["down", "expiry"], enabled: true, config: {}, createdAt: nowISO() },
  { id: "chan_mock_matrix", name: "Matrix operations", kind: "matrix", target: "https://matrix.crowsnest.local", events: ["down", "test"], enabled: true, config: { roomId: "!ops:crowsnest.local", accessToken: "mock-matrix-token" }, createdAt: nowISO() },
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
  return { slug, title: String(page.title), groups, incidents: incidents.filter((incident) => visible.has(incident.monitorId)), updatedAt: nowISO() };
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
      const payload = publicStatus(slug);
      return payload ? send(res, 200, payload) : fail(res, 404, "not_found", "That status page does not exist.");
    }
    if (path.startsWith("/public/badge/") && method === "GET") {
      const label = path.includes("/monitor/") ? "uptime 90d" : path.includes("/domain/") ? "expiry" : "status";
      const value = label === "status" ? "operational" : label === "expiry" ? "243 d left" : "100%";
      const svg = `<svg xmlns="http://www.w3.org/2000/svg" width="160" height="20"><rect width="160" height="20" rx="3" fill="#2f3337"/><rect x="70" width="90" height="20" rx="3" fill="#16a34a"/><text x="8" y="14" fill="#fff" font-family="Verdana" font-size="11">${label}</text><text x="76" y="14" fill="#fff" font-family="Verdana" font-size="11">${value}</text></svg>`;
      return send(res, 200, svg, { "content-type": "image/svg+xml; charset=utf-8", "cache-control": "public, max-age=300" });
    }
    if (!authed) return fail(res, 401, "unauthenticated", "Sign in first.");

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
        modules: { uptime: true, domains: true, status_pages: true, hosts: false, metrics: false, logs: false, traces: false, issues: false, sessions: false, analytics: false, inbox: false },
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
      if (!action && method === "GET") return send(res, 200, { monitor, results: [], regionalResults: [], incidents: incidents.filter((incident) => incident.monitorId === monitor.id) });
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
    if (path === "/settings" && method === "GET") return send(res, 200, settings);
    if (path === "/settings" && method === "PUT") {
      Object.assign(settings, input, { updatedAt: nowISO() });
      return send(res, 200, settings);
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
      if (path.endsWith("/test") && method === "POST") return send(res, 200, { ok: true });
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
        const next: Obj = { id: id("stp"), slug, title: input.title ?? slug, groups: input.groups ?? [], createdAt: nowISO(), updatedAt: nowISO() };
        const idx = list.findIndex((p) => p.slug === slug);
        if (idx >= 0) list[idx] = { ...list[idx], ...next, id: list[idx]!.id, createdAt: list[idx]!.createdAt };
        else list.push(next);
        mockStatusPages.set(pid, list);
        return send(res, 200, idx >= 0 ? list[idx] : next);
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

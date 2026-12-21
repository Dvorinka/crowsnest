// Everything crowsnest watches for Kestrel Supply, as one list. Summaries, the fleet field,
// search and the inspector all read from here, so counts agree on every screen.
import { ms, services } from "./data";
import { rng, walk } from "./lib";
import type { Status } from "./ui/kit";

export type Kind = "service" | "check" | "host" | "container" | "domain" | "cert";
export type Fact = [label: string, value: string, tone?: Status];

export type Entity = {
  id: string;
  kind: Kind;
  name: string;
  sub: string;
  status: Status;
  /** Headline figure, shown in tooltips and lists. */
  value: string;
  /** What `series` measures. */
  metric: string;
  /** 72 points, 5 minutes apart, ending now (14:45). NaN means no data. */
  series: number[];
  unit: (v: number) => string;
  facts: Fact[];
  /** Why it is not fine, in one sentence. */
  note?: string;
  href: string;
  parent?: string;
  /** 90 daily cells for checks: u up, w degraded, d down, n no data. */
  days?: string;
};

export const SERIES_N = 72;
export const SERIES_T0 = 14 * 60 + 45 - (SERIES_N - 1) * 5;
const ON = 63; // first point after 14:01

const pct = (v: number) => (Number.isNaN(v) ? "no data" : `${Math.round(v)}%`);

/** A series that sits at `before`, then moves to `after` from the incident on. */
function series(seed: number, before: number, after: number, spread: number) {
  return walk(SERIES_N, seed, before, spread).map((v, i) => (i < ON ? v : v + (after - before) * Math.min(1, (i - ON + 1) / 3)));
}

function daysFor(seed: number, bad: number, today = "u") {
  const r = rng(seed);
  let s = "";
  for (let i = 0; i < 89; i++) {
    const x = r();
    s += x < bad / 3 ? "d" : x < bad ? "w" : "u";
  }
  return s + today;
}

export const kinds: { kind: Kind; label: string; one: string; href: string }[] = [
  { kind: "service", label: "Services", one: "Service", href: "#traces" },
  { kind: "check", label: "Checks", one: "Check", href: "#edge" },
  { kind: "host", label: "Hosts", one: "Host", href: "#hosts" },
  { kind: "container", label: "Containers", one: "Container", href: "#hosts" },
  { kind: "domain", label: "Domains", one: "Domain", href: "#edge" },
  { kind: "cert", label: "Certificates", one: "Certificate", href: "#edge" },
];

// ---------- services ----------
const svcSpec: Record<string, { before: number; after: number; rpm: string; note?: string }> = {
  api: { before: 182, after: 1920, rpm: "3,120", note: "p95 is 1.92 s, ten times the usual, since api 2.14.0 at 13:58." },
  storefront: { before: 300, after: 840, rpm: "4,480", note: "Waiting on api: page renders call the quote endpoint." },
  payments: { before: 240, after: 610, rpm: "610", note: "Quote calls wait on api; card payments themselves are fine." },
  search: { before: 48, after: 48, rpm: "1,940" },
  worker: { before: 1100, after: 1180, rpm: "220" },
  auth: { before: 64, after: 64, rpm: "880" },
};
const svcEntities: Entity[] = services.map((s, i) => {
  const sp = svcSpec[s.name]!;
  return {
    id: `service:${s.name}`,
    kind: "service",
    name: s.name,
    sub: s.kind,
    status: s.status,
    value: `${s.p95} p95`,
    metric: "p95 latency",
    series: series(200 + i, sp.before, sp.after, sp.before * 0.12),
    unit: ms,
    facts: [
      ["p95 latency", s.p95, s.status === "up" ? undefined : s.status],
      ["Errors", s.err, s.status === "down" ? "down" : undefined],
      ["Requests", `${sp.rpm}/min`],
      ["Last deploy", `${s.deploy}, ${s.ago}`],
    ],
    note: sp.note,
    href: "#traces",
  };
});

// ---------- checks ----------
type CheckDef = [name: string, target: string, type: string, rt: number, status?: Status, note?: string];
const checkDefs: CheckDef[] = [
  ["Checkout", "https://kestrel.shop/checkout", "HTTPS keyword", 1820, "warn", "Slow from Frankfurt, Virginia and Singapore. p95 1.82 s, threshold 1 s."],
  ["Storefront", "https://kestrel.shop", "HTTPS", 212],
  ["Public API", "https://api.kestrel.shop/health", "JSON query", 96],
  ["Postgres primary", "db-1.internal:5432", "Postgres, from agent", 4],
  ["Mail", "mx.kestrel.shop:25", "SMTP", 140],
  ["Nightly export", "push heartbeat", "Push", 0],
  ["Home", "https://kestrel.shop/", "HTTPS", 188],
  ["Cart", "https://kestrel.shop/cart", "HTTPS", 230],
  ["Search page", "https://kestrel.shop/search?q=boots", "HTTPS", 264],
  ["Account", "https://kestrel.shop/account", "HTTPS", 201],
  ["Sign in", "https://kestrel.shop/login", "HTTPS", 176],
  ["Product page", "https://kestrel.shop/p/trail-boot-41", "HTTPS keyword", 242],
  ["Category", "https://kestrel.shop/c/outdoor", "HTTPS", 251],
  ["Returns", "https://kestrel.shop/returns", "HTTPS", 168],
  ["Help centre", "https://kestrel.shop/help", "HTTPS", 154],
  ["Sitemap", "https://kestrel.shop/sitemap.xml", "HTTPS", 92],
  ["Orders API", "https://api.kestrel.shop/v1/orders", "JSON query", 310],
  ["Quote API", "https://api.kestrel.shop/v1/quote", "JSON query", 420],
  ["Products API", "https://api.kestrel.shop/v1/products", "JSON query", 88],
  ["Search API", "https://api.kestrel.shop/v1/search", "JSON query", 61],
  ["Token endpoint", "https://api.kestrel.shop/v1/auth/token", "HTTPS", 74],
  ["Payment methods", "https://api.kestrel.shop/v1/payments/methods", "JSON query", 132],
  ["Stock API", "https://api.kestrel.shop/v1/stock", "JSON query", 97],
  ["Shipping rates", "https://api.kestrel.shop/v1/shipping/rates", "JSON query", 143],
  ["Status page", "https://status.kestrel.shop", "HTTPS", 66],
  ["Docs", "https://docs.kestrel.dev", "HTTPS", 81],
  ["CDN", "https://cdn.kestrel.shop/health", "HTTPS", 23],
  ["Admin", "https://admin.kestrel.shop", "HTTPS", 205],
  ["Blog", "https://kestrel.shop/blog", "HTTPS", 189],
  ["kestrel.co redirect", "https://kestrel.co", "HTTPS redirect", 58],
  ["DNS kestrel.shop", "kestrel.shop A, AAAA, MX", "DNS", 12],
  ["DNS kestrel.co", "kestrel.co A, MX", "DNS", 14],
  ["Ping edge-1", "edge-1, eu-west", "Ping", 9],
  ["Ping edge-2", "edge-2, us-east", "Ping", 11],
  ["Ping edge-3", "edge-3, ap-southeast", "Ping", 13],
  ["db-2 port", "db-2.internal:5432", "TCP", 3],
  ["cache-1 port", "cache-1.internal:6379", "TCP", 2],
  ["queue-1 port", "queue-1.internal:4222", "TCP", 2],
  ["Backup heartbeat", "push heartbeat", "Push", 0],
  ["Invoice run", "push heartbeat", "Push", 0],
  ["Stripe webhook", "push from stripe.com", "Push", 0],
  ["Feed export", "push heartbeat", "Push", 0],
];
const checkEntities: Entity[] = checkDefs.map(([name, target, type, rt, status = "up", note], i) => {
  const push = type === "Push";
  const r = rng(300 + i);
  const uptime = status === "up" ? 99.9 + r() * 0.099 : 99.91;
  const regions = type === "Ping" || type === "TCP" || push || type.includes("agent") ? "1 of 1" : "3 of 3";
  return {
    id: `check:${i}`,
    kind: "check",
    name,
    sub: target,
    status,
    value: push ? `ping ${Math.round(r() * 50 + 2)} min ago` : ms(rt),
    metric: push ? "Minutes since last ping" : "Response time",
    series: push ? walk(SERIES_N, 300 + i, 20, 10).map((v) => Math.max(0, v)) : series(300 + i, status === "up" ? rt : 320, rt, Math.max(2, rt * 0.1)),
    unit: push ? (v) => `${Math.round(v)} min` : ms,
    facts: [
      ["Uptime, 90 days", `${uptime >= 99.995 ? "100" : uptime.toFixed(2)}%`],
      [push ? "Expects a ping" : "Response time", push ? "every 24 h" : ms(rt), status === "warn" ? "warn" : undefined],
      ["Regions", `${regions} ${status === "warn" ? "slow" : "up"}`, status === "warn" ? "warn" : undefined],
      ["Type", type],
    ],
    note,
    href: "#edge",
    days: daysFor(300 + i, status === "warn" ? 0.015 : r() * 0.012, status === "warn" ? "w" : "u"),
  };
});

// ---------- hosts ----------
type HostDef = [name: string, role: string, os: string, cores: number, cpu: number, mem: number, disk: number, io: number, status?: Status, note?: string, up?: string];
const hostDefs: HostDef[] = [
  ["db-1", "Postgres primary", "Debian 12", 16, 71, 82, 81, 38, "down", "IO wait is 38%, normal is 2 to 6%. Sequential scans on orders since 14:01.", "41 d"],
  ["app-1", "api, storefront", "Debian 12", 8, 64, 58, 34, 3, "warn", "112 requests are waiting on db-1.", "12 d"],
  ["app-2", "api, worker", "Debian 12", 8, 61, 55, 31, 3, "warn", "Worker retries are piling up behind db-1.", "12 d"],
  ["app-3", "api, payments", "Debian 12", 8, 38, 49, 30, 2],
  ["app-4", "storefront, payments", "Debian 12", 8, 33, 46, 28, 2],
  ["db-2", "Postgres replica", "Debian 12", 16, 22, 64, 79, 4, "up", undefined, "41 d"],
  ["cache-1", "Redis", "Debian 12", 4, 18, 71, 22, 1],
  ["queue-1", "NATS", "Debian 12", 4, 12, 34, 19, 1],
  ["search-1", "Meilisearch", "Debian 12", 8, 26, 62, 44, 2],
  ["edge-1", "Caddy, eu-west", "Alpine 3.21", 2, 14, 31, 18, 0, "up", undefined, "88 d"],
  ["edge-2", "Caddy, us-east", "Alpine 3.21", 2, 12, 29, 18, 0, "up", undefined, "88 d"],
  ["edge-3", "Caddy, ap-southeast", "Alpine 3.21", 2, 9, 27, 18, 0, "up", undefined, "88 d"],
  ["files-1", "MinIO", "Debian 12", 8, 11, 38, 67, 3],
  ["mail-1", "Postfix", "Debian 12", 2, 6, 24, 21, 0],
  ["backup-1", "restic", "Debian 12", 4, 4, 18, 58, 1],
  ["build-1", "CI runner", "Ubuntu 24.04", 32, 9, 22, 46, 2, "up", undefined, "6 d"],
  ["build-2", "CI runner", "Ubuntu 24.04", 32, NaN, NaN, 39, NaN, "off", "Powered off for the weekend. Checks resume when it reports again.", "-"],
  ["watch-1", "crowsnest", "Debian 12", 4, 21, 44, 37, 1, "up", undefined, "64 d"],
];

export type HostRow = {
  id: string;
  name: string;
  role: string;
  os: string;
  cores: number;
  status: Status;
  cpu: number;
  mem: number;
  disk: number;
  io: number;
  up: string;
  note?: string;
  m: { cpu: number[]; mem: number[]; io: number[] };
};

export const hostRows: HostRow[] = hostDefs.map(([name, role, os, cores, cpu, mem, disk, io, status = "up", note, up = "12 d"], i) => {
  const off = status === "off";
  const gone = (a: number[]) => a.map((v, k) => (k > 40 ? NaN : v));
  const cpuS = series(500 + i, name === "db-1" ? 31 : name.startsWith("app-1") || name === "app-2" ? 41 : cpu || 8, cpu || 8, 4);
  const memS = series(520 + i, mem || 30, mem || 30, 1.5);
  const ioS = series(540 + i, name === "db-1" ? 4 : io || 1, io || 1, name === "db-1" ? 1.2 : 0.6).map((v) => Math.max(0, v));
  return {
    id: `host:${name}`,
    name,
    role,
    os,
    cores,
    status,
    cpu,
    mem,
    disk,
    io,
    up,
    note,
    m: off ? { cpu: gone(walk(SERIES_N, 600 + i, 6, 3)), mem: gone(walk(SERIES_N, 610 + i, 20, 2)), io: gone(walk(SERIES_N, 620 + i, 1, 0.4)) } : { cpu: cpuS, mem: memS, io: ioS },
  };
});

// ---------- containers ----------
type CtrDef = [name: string, host: string, image: string, cpu: number, mem: string, status?: Status, note?: string];
const ctrDefs: CtrDef[] = [
  ["postgres", "db-1", "postgres:17.2", 312, "11.8 GB", "down", "Queries wait on disk; one plan reads all 4.1 million orders."],
  ["pgbouncer", "db-1", "bitnami/pgbouncer:1.23", 22, "64 MB"],
  ["postgres", "db-2", "postgres:17.2", 41, "9.6 GB"],
  ["pgbouncer", "db-2", "bitnami/pgbouncer:1.23", 4, "58 MB"],
  ["api-7d9f8-9qd2m", "app-1", "kestrel/api:2.14.0", 176, "1.4 GB", "warn", "Most requests wait on db-1."],
  ["api-7d9f8-x1c4v", "app-1", "kestrel/api:2.14.0", 98, "1.2 GB"],
  ["api-7d9f8-2xk4q", "app-2", "kestrel/api:2.14.0", 180, "1.4 GB", "warn", "Most requests wait on db-1."],
  ["api-7d9f8-m7p0z", "app-2", "kestrel/api:2.14.0", 91, "1.1 GB"],
  ["api-7d9f8-q3r8d", "app-3", "kestrel/api:2.14.0", 88, "1.1 GB"],
  ["api-7d9f8-w5t2k", "app-3", "kestrel/api:2.14.0", 84, "1.0 GB"],
  ["storefront-5c2-a", "app-1", "kestrel/storefront:5.3.1", 42, "620 MB"],
  ["storefront-5c2-b", "app-1", "kestrel/storefront:5.3.1", 39, "610 MB"],
  ["storefront-5c2-c", "app-4", "kestrel/storefront:5.3.1", 37, "598 MB"],
  ["storefront-5c2-d", "app-4", "kestrel/storefront:5.3.1", 35, "602 MB"],
  ["payments-1", "app-3", "kestrel/payments:1.8.2", 21, "240 MB"],
  ["payments-2", "app-3", "kestrel/payments:1.8.2", 19, "236 MB"],
  ["payments-3", "app-4", "kestrel/payments:1.8.2", 18, "231 MB"],
  ["worker-1", "app-2", "kestrel/api:2.14.0", 12, "310 MB"],
  ["worker-2", "app-2", "kestrel/api:2.14.0", 11, "305 MB"],
  ["auth-1", "app-3", "kestrel/auth:1.2.9", 6, "120 MB"],
  ["auth-2", "app-4", "kestrel/auth:1.2.9", 5, "118 MB"],
  ["meilisearch", "search-1", "getmeili/meilisearch:1.11", 51, "4.2 GB"],
  ["redis", "cache-1", "redis:7.4", 16, "2.8 GB"],
  ["redis-sentinel", "cache-1", "redis:7.4", 1, "12 MB"],
  ["nats", "queue-1", "nats:2.10", 9, "180 MB"],
  ["caddy", "edge-1", "caddy:2.9", 13, "84 MB"],
  ["caddy", "edge-2", "caddy:2.9", 11, "80 MB"],
  ["caddy", "edge-3", "caddy:2.9", 8, "78 MB"],
  ["minio", "files-1", "minio/minio:2024-12", 9, "1.1 GB"],
  ["imgproxy", "files-1", "darthsim/imgproxy:3.27", 14, "260 MB"],
  ["image-resizer-1", "files-1", "kestrel/resizer:0.9.4", 6, "140 MB"],
  ["image-resizer-2", "files-1", "kestrel/resizer:0.9.4", 5, "138 MB"],
  ["postfix", "mail-1", "boky/postfix:4.3", 2, "48 MB"],
  ["rspamd", "mail-1", "rspamd/rspamd:3.10", 3, "210 MB"],
  ["clamav", "mail-1", "clamav/clamav:1.4", 2, "1.3 GB"],
  ["restic", "backup-1", "restic/restic:0.17", 3, "90 MB"],
  ["runner-1", "build-1", "gitea/act_runner:0.2", 4, "320 MB"],
  ["runner-2", "build-1", "gitea/act_runner:0.2", 3, "300 MB"],
  ["registry", "build-1", "registry:2.8", 1, "60 MB"],
  ["buildkit", "build-1", "moby/buildkit:0.18", 2, "410 MB"],
  ["runner-3", "build-2", "gitea/act_runner:0.2", 0, "-", "off", "Host build-2 is powered off."],
  ["crowsnest", "watch-1", "ghcr.io/dvorinka/crowsnest:1.1", 18, "720 MB"],
  ["otel-collector", "app-1", "otel/opentelemetry-collector:0.116", 4, "150 MB"],
  ["otel-collector", "app-2", "otel/opentelemetry-collector:0.116", 4, "148 MB"],
  ["otel-collector", "app-3", "otel/opentelemetry-collector:0.116", 3, "146 MB"],
  ["otel-collector", "app-4", "otel/opentelemetry-collector:0.116", 3, "145 MB"],
  ["invoice-cron", "app-2", "kestrel/api:2.14.0", 1, "40 MB"],
  ["feed-export", "app-2", "kestrel/api:2.14.0", 1, "44 MB"],
];
const ctrEntities: Entity[] = ctrDefs.map(([name, host, image, cpu, mem, status = "up", note], i) => ({
  id: `container:${host}/${name}`,
  kind: "container",
  name,
  sub: `${image} on ${host}`,
  status,
  value: status === "off" ? "stopped" : `${cpu}% CPU`,
  metric: "CPU, % of one core",
  series: status === "off" ? walk(SERIES_N, 700 + i, 3, 1).map((v, k) => (k > 40 ? NaN : v)) : series(700 + i, status === "down" ? 90 : status === "warn" ? 70 : cpu, cpu, Math.max(1, cpu * 0.08)),
  unit: pct,
  facts: [
    ["CPU", status === "off" ? "-" : `${cpu}%`, status === "up" || status === "off" ? undefined : status],
    ["Memory", mem],
    ["Image", image],
    ["Host", host],
  ],
  note,
  href: "#hosts",
  parent: `host:${host}`,
}));

const hostEntities: Entity[] = hostRows.map((h) => ({
  id: h.id,
  kind: "host",
  name: h.name,
  sub: `${h.role}. ${h.os}, ${h.cores} cores`,
  status: h.status,
  value: h.status === "off" ? "not reporting" : h.name === "db-1" ? `${h.io}% IO wait` : `${h.cpu}% CPU`,
  metric: h.name === "db-1" ? "IO wait" : "CPU",
  series: h.name === "db-1" ? h.m.io : h.m.cpu,
  unit: pct,
  facts: [
    ["CPU", pct(h.cpu), h.cpu >= 60 ? "warn" : undefined],
    ["Memory", pct(h.mem), h.mem >= 80 ? "warn" : undefined],
    ["Disk", pct(h.disk), h.disk >= 80 ? "warn" : undefined],
    ["IO wait", pct(h.io), h.io >= 20 ? "down" : undefined],
    ["Up for", h.up],
    ["Containers", String(ctrDefs.filter((c) => c[1] === h.name).length)],
  ],
  note: h.note,
  href: "#hosts",
}));

// ---------- domains and certificates ----------
type DomainDef = [name: string, registrar: string, days: number, dns: string, status?: Status, note?: string];
export const domainDefs: DomainDef[] = [
  ["kestrel.shop", "Cloudflare Registrar", 214, "Cloudflare"],
  ["kestrel.co", "Namecheap", 23, "Namecheap", "warn", "Expires in 23 days and auto-renew was turned off 9 days ago."],
  ["kestrelsupply.com", "Cloudflare Registrar", 402, "Cloudflare"],
  ["kestrel.dev", "Porkbun", 177, "Cloudflare"],
  ["kestrel.de", "INWX", 301, "Cloudflare"],
  ["kestrel.fr", "Gandi", 88, "Gandi"],
  ["kestrel.nl", "TransIP", 140, "Cloudflare"],
  ["kestrelsupply.co.uk", "Cloudflare Registrar", 255, "Cloudflare"],
  ["kestrel.app", "Porkbun", 61, "Cloudflare"],
  ["kestrel.store", "Namecheap", 47, "Namecheap"],
  ["kestrelcdn.net", "Cloudflare Registrar", 330, "Cloudflare"],
  ["kestrel.email", "Porkbun", 119, "Porkbun"],
];
const domainEntities: Entity[] = domainDefs.map(([name, registrar, days, dns, status = "up", note], i) => ({
  id: `domain:${name}`,
  kind: "domain",
  name,
  sub: `${registrar}, DNS at ${dns}`,
  status,
  value: `expires in ${days} days`,
  metric: "DNS answer time",
  series: walk(SERIES_N, 800 + i, 14, 3),
  unit: ms,
  facts: [
    ["Expires in", `${days} days`, days < 30 ? "warn" : undefined],
    ["Registrar", registrar],
    ["DNS", dns],
    ["Auto-renew", status === "warn" ? "off" : "on", status === "warn" ? "warn" : undefined],
  ],
  note,
  href: "#edge",
}));

type CertDef = [name: string, issuer: string, days: number, status?: Status, note?: string];
export const certDefs: CertDef[] = [
  ["api.kestrel.shop", "Let's Encrypt", 6, "warn", "Renewal failed at 03:00: the DNS challenge timed out. It retries every 12 hours."],
  ["kestrel.shop", "Let's Encrypt", 52],
  ["www.kestrel.shop", "Let's Encrypt", 52],
  ["status.kestrel.shop", "Let's Encrypt", 61],
  ["admin.kestrel.shop", "Let's Encrypt", 38],
  ["cdn.kestrel.shop", "Let's Encrypt", 44],
  ["files.kestrel.shop", "Let's Encrypt", 35],
  ["watch.kestrel.shop", "Let's Encrypt", 59],
  ["mx.kestrel.shop", "Let's Encrypt", 82],
  ["kestrel.dev", "Let's Encrypt", 33],
  ["docs.kestrel.dev", "Let's Encrypt", 33],
  ["kestrelsupply.com", "Google Trust Services", 48],
  ["kestrel.co", "Let's Encrypt", 71],
  ["kestrel.de", "Let's Encrypt", 29],
  ["kestrel.fr", "Let's Encrypt", 57],
  ["kestrel.nl", "Let's Encrypt", 66],
  ["kestrelsupply.co.uk", "Let's Encrypt", 40],
  ["kestrel.app", "Let's Encrypt", 77],
  ["kestrel.store", "Let's Encrypt", 21],
];
const certEntities: Entity[] = certDefs.map(([name, issuer, days, status = "up", note], i) => ({
  id: `cert:${name}`,
  kind: "cert",
  name,
  sub: issuer,
  status,
  value: `${days} days left`,
  metric: "TLS handshake time",
  series: walk(SERIES_N, 900 + i, 38, 6),
  unit: ms,
  facts: [
    ["Expires in", `${days} days`, days < 14 ? "warn" : undefined],
    ["Issuer", issuer],
    ["Renews", "automatically, 30 days before expiry"],
    ["Last renewal", status === "warn" ? "failed today at 03:00" : "succeeded", status === "warn" ? "warn" : undefined],
  ],
  note,
  href: "#edge",
}));

export const entities: Entity[] = [...svcEntities, ...checkEntities, ...hostEntities, ...ctrEntities, ...domainEntities, ...certEntities];
export const byId = new Map(entities.map((e) => [e.id, e]));

const rank: Record<Status, number> = { down: 0, warn: 1, off: 2, up: 3 };
/** Worst first, then by name. */
export const byStatus = (a: { status: Status; name: string }, b: { status: Status; name: string }) => rank[a.status] - rank[b.status] || a.name.localeCompare(b.name);
export const isProblem = (e: { status: Status }) => e.status === "down" || e.status === "warn";
export const worst = (list: { status: Status }[]): Status => list.reduce<Status>((w, e) => (rank[e.status] < rank[w] ? e.status : w), "up");

export function count(kind?: Kind) {
  const list = kind ? entities.filter((e) => e.kind === kind) : entities;
  const by = (s: Status) => list.filter((e) => e.status === s).length;
  return { total: list.length, up: by("up"), warn: by("warn"), down: by("down"), off: by("off"), problems: by("warn") + by("down") };
}

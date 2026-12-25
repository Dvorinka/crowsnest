// Static data for the UI mockup. Replaced by the generated API client and the
// web/mock plugin in v0.1 Foundation; shapes follow docs/architecture.md loosely.

export const NOW = new Date("2026-12-19T09:00:00Z");
const DAY = 86_400_000;
const days = (n: number) => new Date(NOW.getTime() + n * DAY);

// Deterministic PRNG so every reload draws the same strips and charts.
function rng(seed: number) {
  return () => {
    seed |= 0;
    seed = (seed + 0x6d2b79f5) | 0;
    let t = Math.imul(seed ^ (seed >>> 15), 1 | seed);
    t = (t + Math.imul(t ^ (t >>> 7), 61 | t)) ^ t;
    return ((t ^ (t >>> 14)) >>> 0) / 4294967296;
  };
}

export type Health = "healthy" | "soon" | "critical" | "expired" | "unverified";
export type MonitorStatus = "up" | "degraded" | "down" | "paused";
export type Bar = "up" | "degraded" | "down" | "none";

export type DnsRecord = { type: string; name: string; value: string; ttl: number; priority?: number };

export type Domain = {
  name: string;
  verified: boolean;
  registrar: string;
  dns: string;
  hosting: string;
  email: string;
  ca: string;
  registeredAt: Date;
  expiresAt: Date;
  updatedAt: Date;
  certExpiresAt: Date;
  certIssuedAt: Date;
  autoRenew: boolean;
  tags: string[];
  dnssec: boolean;
  status: string[];
  nameservers: string[];
  ips: string[];
  asn: string;
  location: string;
  headersGrade: "A+" | "A" | "B" | "C" | "D" | "F";
  records: DnsRecord[];
};

const ns = (p: string) => [`${p}1.example-dns.net`, `${p}2.example-dns.net`];

function records(name: string, ip: string, mx: string, extra: DnsRecord[] = []): DnsRecord[] {
  return [
    { type: "A", name, value: ip, ttl: 300 },
    { type: "AAAA", name, value: `2a01:4f8:c17:${ip.split(".")[3]}::1`, ttl: 300 },
    { type: "CNAME", name: `www.${name}`, value: name, ttl: 3600 },
    { type: "MX", name, value: `mx1.${mx}`, ttl: 3600, priority: 10 },
    { type: "MX", name, value: `mx2.${mx}`, ttl: 3600, priority: 20 },
    { type: "TXT", name, value: `v=spf1 include:${mx} -all`, ttl: 3600 },
    { type: "TXT", name: `_dmarc.${name}`, value: "v=DMARC1; p=quarantine; rua=mailto:dmarc@" + name, ttl: 3600 },
    { type: "TXT", name, value: "crowsnest-verify=7f3a9c2e41", ttl: 300 },
    { type: "CAA", name, value: '0 issue "letsencrypt.org"', ttl: 86400 },
    ...extra,
  ];
}

function domain(d: Partial<Domain> & Pick<Domain, "name">, exp: number, cert: number, ip: string): Domain {
  return {
    verified: true,
    registrar: "Porkbun",
    dns: "Cloudflare",
    hosting: "Hetzner",
    email: "Fastmail",
    ca: "Let's Encrypt",
    registeredAt: days(exp - 365 * 4),
    expiresAt: days(exp),
    updatedAt: days(-40),
    certExpiresAt: days(cert),
    certIssuedAt: days(cert - 90),
    autoRenew: true,
    tags: [],
    dnssec: true,
    status: ["clientTransferProhibited"],
    nameservers: ns("ada"),
    ips: [ip],
    asn: "AS24940 Hetzner Online GmbH",
    location: "Falkenstein, DE",
    headersGrade: "A",
    records: records(d.name, ip, "messagingengine.com"),
    ...d,
  };
}

export const domains: Domain[] = [
  domain({ name: "kestrel.shop", tags: ["storefront"], headersGrade: "A+" }, 214, 61, "116.203.48.12"),
  domain(
    { name: "harbor-logistics.eu", registrar: "WEDOS", dns: "WEDOS", email: "Google Workspace", tags: ["work", "client"], autoRenew: false, nameservers: ["ns.wedos.net", "ns.wedos.cz"], headersGrade: "B" },
    5,
    44,
    "46.28.105.4",
  ),
  domain({ name: "meridian-pay.io", registrar: "WEDOS", dns: "Cloudflare", email: "Google Workspace", tags: ["work"] }, 23, 9, "116.203.48.40"),
  domain({ name: "invico.app", registrar: "Cloudflare", tags: ["product"], headersGrade: "A+" }, 341, 72, "116.203.49.7"),
  domain({ name: "kern.run", registrar: "Porkbun", tags: ["product"], hosting: "Proxmox (self)", location: "Prague, CZ", asn: "AS5610 O2 Czech Republic" }, 38, 55, "185.62.11.20"),
  domain({ name: "herald.email", registrar: "Porkbun", tags: ["product"], email: "herald (self)" }, 288, 80, "116.203.50.3"),
  domain({ name: "crowsnest.dev", registrar: "Cloudflare", tags: ["product"] }, 362, 88, "116.203.50.9"),
  domain(
    { name: "northwind-shop.eu", registrar: "Gandi", dns: "Gandi LiveDNS", hosting: "OVHcloud", email: "Zoho Mail", tags: ["client"], dnssec: false, autoRenew: false, location: "Gravelines, FR", asn: "AS16276 OVH SAS", headersGrade: "D", nameservers: ["ns-12-a.gandi.net", "ns-201-b.gandi.net"] },
    -3,
    -3,
    "51.91.22.140",
  ),
  domain({ name: "hexu.io", registrar: "Namecheap", dns: "Cloudflare", tags: ["product"] }, 97, 30, "116.203.51.2"),
  domain({ name: "tock.cz", registrar: "WEDOS", dns: "WEDOS", tags: ["personal"], verified: false, nameservers: ["ns.wedos.net", "ns.wedos.cz"] }, 160, 49, "46.28.105.77"),
  domain({ name: "runway.sh", registrar: "Porkbun", tags: ["product"], headersGrade: "A" }, 12, 66, "116.203.52.8"),
  domain({ name: "acme-legal.eu", registrar: "Gandi", dns: "Gandi LiveDNS", hosting: "Vercel", email: "Microsoft 365", ca: "Google Trust Services", tags: ["client"], location: "Frankfurt, DE", asn: "AS16509 Amazon.com", headersGrade: "C" }, 133, 18, "76.76.21.21"),
];

export const daysUntil = (d: Date) => Math.ceil((d.getTime() - NOW.getTime()) / DAY);

export function healthOf(d: Domain): Health {
  if (!d.verified) return "unverified";
  const n = Math.min(daysUntil(d.expiresAt), daysUntil(d.certExpiresAt));
  if (n < 0) return "expired";
  if (n <= 14) return "critical";
  if (n <= 45) return "soon";
  return "healthy";
}

export type Monitor = {
  id: string;
  name: string;
  type: "HTTPS" | "Keyword" | "TCP" | "Ping" | "DNS" | "Push" | "TLS";
  target: string;
  domain?: string;
  status: MonitorStatus;
  interval: number;
  uptime: { d1: number; d7: number; d30: number; d90: number };
  avgMs: number;
  history: Bar[]; // 90 daily bars, oldest first
  recent: Bar[]; // last 60 checks
  latency: number[]; // last 24 h, 96 points (15 min)
  lastCheck: string;
};

function monitor(m: Omit<Monitor, "history" | "recent" | "latency" | "uptime">, seed: number, flaky = 0.02): Monitor {
  const r = rng(seed);
  const bar = (i: number, len: number): Bar => {
    if (m.status === "paused" && i > len - 6) return "none";
    if (m.status === "down" && i === len - 1) return "down";
    if (m.status === "degraded" && i === len - 1) return "degraded";
    const x = r();
    return x < flaky / 3 ? "down" : x < flaky ? "degraded" : "up";
  };
  const history = Array.from({ length: 90 }, (_, i) => bar(i, 90));
  const recent = Array.from({ length: 60 }, (_, i) => bar(i, 60));
  if (m.status === "down") recent.splice(-4, 4, "down", "down", "down", "down");
  const latency = Array.from({ length: 96 }, (_, i) => {
    const wave = Math.sin((i / 96) * Math.PI * 2) * 0.15;
    const spike = r() < 0.04 ? 2 + r() * 2 : 1;
    return Math.round(m.avgMs * (1 + wave + (r() - 0.5) * 0.3) * spike);
  });
  const pct = (bars: Bar[]) => {
    const live = bars.filter((b) => b !== "none");
    const down = live.filter((b) => b === "down").length + live.filter((b) => b === "degraded").length * 0.25;
    return Math.max(0, 100 - (down / Math.max(live.length, 1)) * 100 * 0.08);
  };
  return {
    ...m,
    history,
    recent,
    latency,
    uptime: {
      d1: m.status === "down" ? 97.92 : pct(recent.slice(-24)),
      d7: pct(history.slice(-7)),
      d30: pct(history.slice(-30)),
      d90: pct(history),
    },
  };
}

export const monitors: Monitor[] = [
  monitor({ id: "m1", name: "kestrel.shop", type: "HTTPS", target: "https://kestrel.shop", domain: "kestrel.shop", status: "up", interval: 60, avgMs: 84, lastCheck: "12 s ago" }, 1, 0.01),
  monitor({ id: "m2", name: "Meridian portal", type: "Keyword", target: "https://meridian-pay.io/login", domain: "meridian-pay.io", status: "degraded", interval: 60, avgMs: 640, lastCheck: "31 s ago" }, 2, 0.08),
  monitor({ id: "m3", name: "invico API", type: "HTTPS", target: "https://api.invico.app/healthz", domain: "invico.app", status: "up", interval: 30, avgMs: 112, lastCheck: "4 s ago" }, 3, 0.02),
  monitor({ id: "m4", name: "KERN control plane", type: "HTTPS", target: "https://kern.run/api/health", domain: "kern.run", status: "up", interval: 60, avgMs: 38, lastCheck: "20 s ago" }, 4, 0.03),
  monitor({ id: "m5", name: "herald SMTP", type: "TCP", target: "mx.herald.email:587", domain: "herald.email", status: "up", interval: 120, avgMs: 22, lastCheck: "1 min ago" }, 5, 0.01),
  monitor({ id: "m6", name: "northwind shop", type: "HTTPS", target: "https://northwind-shop.eu", domain: "northwind-shop.eu", status: "down", interval: 60, avgMs: 910, lastCheck: "8 s ago" }, 6, 0.1),
  monitor({ id: "m7", name: "Proxmox host", type: "Ping", target: "192.0.2.10", status: "up", interval: 30, avgMs: 2, lastCheck: "9 s ago" }, 7, 0.005),
  monitor({ id: "m8", name: "harbor-logistics.eu MX", type: "DNS", target: "MX harbor-logistics.eu", domain: "harbor-logistics.eu", status: "up", interval: 300, avgMs: 18, lastCheck: "3 min ago" }, 8, 0.0),
  monitor({ id: "m9", name: "Nightly backup", type: "Push", target: "heartbeat every 24 h", status: "up", interval: 86400, avgMs: 0, lastCheck: "6 h ago" }, 9, 0.02),
  monitor({ id: "m10", name: "runway.sh", type: "HTTPS", target: "https://runway.sh", domain: "runway.sh", status: "up", interval: 60, avgMs: 140, lastCheck: "40 s ago" }, 10, 0.02),
  monitor({ id: "m11", name: "hexu staging", type: "HTTPS", target: "https://staging.hexu.io", domain: "hexu.io", status: "paused", interval: 300, avgMs: 260, lastCheck: "2 d ago" }, 11, 0.02),
];

export type Incident = {
  id: string;
  title: string;
  monitorId: string;
  state: "open" | "resolved";
  startedAt: string;
  duration: string;
  timeline: { at: string; text: string }[];
};

export const incidents: Incident[] = [
  {
    id: "i1",
    title: "northwind shop returns 503",
    monitorId: "m6",
    state: "open",
    startedAt: "Today 08:56",
    duration: "4 min",
    timeline: [
      { at: "08:56:12", text: "Check failed: HTTP 503 Service Unavailable (912 ms)" },
      { at: "08:57:12", text: "Retry 1 of 2 failed: HTTP 503" },
      { at: "08:58:12", text: "Retry 2 of 2 failed. Incident opened, email + webhook sent" },
      { at: "09:00:04", text: "Still down. Next check in 56 s" },
    ],
  },
  {
    id: "i2",
    title: "Meridian portal slow (p95 > 1.5 s)",
    monitorId: "m2",
    state: "open",
    startedAt: "Today 07:41",
    duration: "1 h 19 min",
    timeline: [
      { at: "07:41:00", text: "Response time above 1500 ms threshold for 5 checks" },
      { at: "07:41:00", text: "Marked degraded. No alert: degraded alerts are off for this monitor" },
    ],
  },
  {
    id: "i3",
    title: "KERN control plane unreachable",
    monitorId: "m4",
    state: "resolved",
    startedAt: "Dec 16 22:10",
    duration: "7 min",
    timeline: [
      { at: "22:10:30", text: "Connection refused" },
      { at: "22:17:41", text: "Recovered: HTTP 200 (41 ms). Incident resolved" },
    ],
  },
];

export type Change = { domain: string; section: string; text: string; at: string; kind: "dns" | "tls" | "registration" | "headers" };

export const changes: Change[] = [
  { domain: "meridian-pay.io", section: "DNS", text: "NS changed from ns.wedos.net to ada.ns.cloudflare.com", at: "2 h ago", kind: "dns" },
  { domain: "acme-legal.eu", section: "Certificates", text: "Certificate renewed by Google Trust Services, expires Mar 18", at: "Yesterday", kind: "tls" },
  { domain: "kern.run", section: "DNS", text: "A record 185.62.11.19 replaced by 185.62.11.20", at: "Dec 17", kind: "dns" },
  { domain: "northwind-shop.eu", section: "Registration", text: "Status changed to redemptionPeriod", at: "Dec 16", kind: "registration" },
  { domain: "kestrel.shop", section: "Headers", text: "Content-Security-Policy added, grade A to A+", at: "Dec 14", kind: "headers" },
];

export type CalEvent = { date: Date; title: string; domain: string; kind: "domain" | "cert" | "maintenance"; tone: "red" | "amber" | "green" | "slate" };

const tone = (d: Date): CalEvent["tone"] => {
  const n = daysUntil(d);
  return n < 0 || n <= 14 ? "red" : n <= 45 ? "amber" : "green";
};

const maintenance: CalEvent[] = [
  { date: days(3), title: "Hetzner network maintenance", domain: "kestrel.shop", kind: "maintenance", tone: "slate" },
  { date: days(10), title: "KERN upgrade window", domain: "kern.run", kind: "maintenance", tone: "slate" },
];

export const calendar: CalEvent[] = [
  ...domains.filter((d) => d.verified).flatMap((d): CalEvent[] => [
    { date: d.expiresAt, title: `${d.name} expires`, domain: d.name, kind: "domain", tone: tone(d.expiresAt) },
    { date: d.certExpiresAt, title: `${d.name} certificate`, domain: d.name, kind: "cert", tone: tone(d.certExpiresAt) },
  ]),
  ...maintenance,
].sort((a, b) => a.date.getTime() - b.date.getTime());

export const channels = [
  { name: "Ops email", kind: "Email (SMTP)", target: "ops@kestrel.shop", events: "All" },
  { name: "Signed webhook", kind: "Webhook", target: "https://hooks.kestrel.shop/crowsnest", events: "Down, expiry" },
  { name: "Phone", kind: "ntfy", target: "ntfy.sh/kestrel-alerts", events: "Down only", soon: true },
];

import type { DomainSummary, Monitor } from "@/api/hooks";
import type { Entity } from "@/components/pennant/entity";
import type { Status } from "@/components/pennant/kit";
import { minutesOf } from "@/components/pennant/lib";
import { daysUntil, parseDate, pct } from "@/lib/format";

export const monitorStatus: Record<Monitor["status"], Status> = { up: "up", degraded: "warn", down: "down", paused: "off" };
export const healthStatus: Record<DomainSummary["health"], Status> = { healthy: "up", soon: "warn", critical: "down", expired: "down", unverified: "off", unknown: "off" };
const cell: Record<string, string> = { up: "u", degraded: "w", down: "d", none: "n" };
const ms = (v: number) => (Number.isNaN(v) ? "no data" : v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);
const days = (n: number) => (Number.isFinite(n) ? `${n} days` : "-");

/** A check from the API in the shape the field, search and inspector read. Latency is 96 points, 15 minutes apart, ending now. */
export function monitorEntity(m: Monitor): Entity {
  const status = monitorStatus[m.status];
  const latency = m.latency ?? [];
  const recent = m.recent ?? [];
  const failing = recent.slice(-5).filter((b) => b === "down").length;
  return {
    id: `check:${m.id}`,
    kind: "check",
    name: m.name,
    sub: m.target,
    status,
    value: status === "off" ? "paused" : ms(m.avgMs ?? Number.NaN),
    metric: "Response time",
    series: latency,
    unit: ms,
    t0: latency.length ? minutesOf(Date.now()) - (latency.length - 1) * 15 : undefined,
    step: 15,
    facts: [
      ["Type", m.type.toUpperCase()],
      ["Every", `${m.intervalSeconds} s, ${m.retries} retries`],
      ["Regions", m.regions?.length ? m.regions.join(", ") : "default"],
      ["Uptime, 24 hours", pct(m.uptime?.d1), (m.uptime?.d1 ?? 100) < 99 ? "warn" : undefined],
      ["Uptime, 30 days", pct(m.uptime?.d30)],
    ],
    note: status === "down" ? `${failing} of the last 5 checks failed.` : status === "warn" ? "Slower than its threshold or failing in some regions." : undefined,
    href: `/monitors/${m.id}`,
    days: (m.history ?? []).map((b) => cell[b] ?? "n").join("") || undefined,
  };
}

/** A domain, and its certificate as a second entity, from the API. */
export function domainEntities(d: DomainSummary): Entity[] {
  const status = healthStatus[d.health];
  const expiry = daysUntil(parseDate(d.expiry));
  const cert = daysUntil(parseDate(d.certExpiry));
  const name = d.domain.name;
  const out: Entity[] = [
    {
      id: `domain:${name}`,
      kind: "domain",
      name,
      sub: d.providers.registrar ?? "Registrar unknown",
      status: Number.isFinite(expiry) && expiry <= 30 ? (expiry <= 14 ? "down" : "warn") : status === "off" ? "off" : "up",
      value: Number.isFinite(expiry) ? `expires in ${days(expiry)}` : d.domain.verified ? "no expiry data" : "unverified",
      metric: "Days to expiry",
      series: [],
      unit: (v) => days(v),
      facts: [
        ["Registrar", d.providers.registrar ?? "-"],
        ["DNS", d.providers.dns ?? "-"],
        ["Hosting", d.providers.hosting ?? "-"],
        ["Expires in", days(expiry), expiry <= 30 ? "warn" : undefined],
        ["Verified", d.domain.verified ? "yes" : "no", d.domain.verified ? undefined : "warn"],
      ],
      note: !d.domain.verified ? "Verify ownership to start full checks." : expiry <= 30 ? `Registration ends in ${days(expiry)}.` : undefined,
      href: `/domains/${encodeURIComponent(name)}`,
    },
  ];
  if (Number.isFinite(cert)) {
    out.push({
      id: `cert:${name}`,
      kind: "cert",
      name,
      sub: d.providers.ca ?? "Certificate",
      status: cert <= 14 ? "down" : cert <= 30 ? "warn" : "up",
      value: `expires in ${days(cert)}`,
      metric: "Days to expiry",
      series: [],
      unit: (v) => days(v),
      facts: [
        ["Issuer", d.providers.ca ?? "-"],
        ["Expires in", days(cert), cert <= 30 ? "warn" : undefined],
      ],
      note: cert <= 30 ? `The certificate ends in ${days(cert)}.` : undefined,
      href: `/domains/${encodeURIComponent(name)}`,
    });
  }
  return out;
}

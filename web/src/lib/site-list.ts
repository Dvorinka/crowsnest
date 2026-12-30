import type { DomainSummary, Monitor } from "@/api/hooks";

export type SiteRow = { check?: Monitor; domain?: DomainSummary };

export function checkHost(m: Monitor) {
  if (m.domainName) return m.domainName.toLowerCase();
  if (!["http", "keyword", "json", "websocket"].includes(m.type)) return "";
  try {
    return new URL(m.target).hostname.toLowerCase();
  } catch {
    return "";
  }
}

// Keep every check. Only exact hostnames or explicit links count as coverage.
export function siteRows(checks: Monitor[], domains: DomainSummary[]): SiteRow[] {
  const byName = new Map(domains.map((d) => [d.domain.name.toLowerCase(), d]));
  const covered = new Set<string>();
  const rows: SiteRow[] = checks.map((check) => {
    const name = checkHost(check);
    covered.add(name);
    return { check, domain: byName.get(name) };
  });
  for (const [name, domain] of byName) {
    if (!covered.has(name)) rows.push({ domain });
  }
  return rows;
}

export function missingSites(rows: SiteRow[]) {
  return rows.flatMap(({ domain, check }) => !check && domain && !domain.domain.archived ? [domain.domain.name] : []);
}

export function minuteCheck(name: string) {
  return {
    name: name.slice(0, 120), domainName: name, target: `https://${name}`, type: "http" as const,
    intervalSeconds: 60, retries: 2, timeoutSeconds: 10, config: {},
  };
}

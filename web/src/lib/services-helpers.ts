// Pure helpers for the Services page. Deliberately no runtime imports except the
// pure translator bridge so node --experimental-strip-types can exercise them
// directly in web/tests. The types below structurally mirror
// Schema<"EntityLink">, Schema<"ChangeEvent"> and friends in
// web/src/api/schema.d.ts; the page passes API objects straight in.

import { pluralCategory, tr, type Translate } from "./translate.ts";

export type EntityLinkLike = {
  fromId: string;
  toId: string;
  fromName?: string;
  fromKind?: string;
  toName?: string;
  toKind?: string;
  kind: string;
  source: string;
  lastSeenAt: string;
};

export type ChangeEventLike = {
  id: string;
  kind: string;
  title: string;
  version: string;
  environment: string;
  occurredAt: string;
};

export type PeerRef = {
  id: string;
  name: string;
  kind: string;
  linkKind: string;
  direction: "outgoing" | "incoming";
};

/** UI word for an entity kind. The API says "monitor", the product says "check". */
const KIND_KEYS: Record<string, { key: string; fallback: string }> = {
  monitor: { key: "services.kindCheck", fallback: "check" },
  domain: { key: "services.kindDomain", fallback: "domain" },
  host: { key: "services.kindHost", fallback: "host" },
  service: { key: "services.kindService", fallback: "service" },
  container: { key: "services.kindContainer", fallback: "container" },
};

export function kindWord(kind: string, t?: Translate): string {
  const entry = KIND_KEYS[kind];
  return entry ? tr(t, entry.key, entry.fallback) : kind;
}

/** The other end of a link, seen from `entityId`. Name falls back to the id. */
export function peerOf(link: EntityLinkLike, entityId: string): PeerRef {
  const outgoing = link.fromId === entityId;
  const id = outgoing ? link.toId : link.fromId;
  return {
    id,
    name: (outgoing ? link.toName : link.fromName) || id,
    kind: (outgoing ? link.toKind : link.fromKind) ?? "",
    linkKind: link.kind,
    direction: outgoing ? "outgoing" : "incoming",
  };
}

/** Second line under a peer name: link kind, direction, peer kind. */
export function peerSubLabel(peer: PeerRef, t?: Translate): string {
  const dir = peer.direction === "incoming" ? tr(t, "services.peerIncoming", " (incoming)") : "";
  const kind = peer.kind ? `, ${kindWord(peer.kind, t)}` : "";
  return `${peer.linkKind}${dir}${kind}`;
}

/** Count peers per entity kind, for the summary column. */
export function countByKind(peers: PeerRef[]): Record<string, number> {
  const out: Record<string, number> = {};
  for (const p of peers) {
    const word = kindWord(p.kind);
    out[word] = (out[word] ?? 0) + 1;
  }
  return out;
}

const COUNT_KEYS: Record<string, Record<"one" | "few" | "many", string>> = {
  check: { one: "services.countCheckOne", few: "services.countCheckFew", many: "services.countCheckMany" },
  domain: { one: "services.countDomainOne", few: "services.countDomainFew", many: "services.countDomainMany" },
  host: { one: "services.countHostOne", few: "services.countHostFew", many: "services.countHostMany" },
  service: { one: "services.countServiceOne", few: "services.countServiceFew", many: "services.countServiceMany" },
  container: { one: "services.countContainerOne", few: "services.countContainerFew", many: "services.countContainerMany" },
};

function unitCount(word: string, count: number, t?: Translate): string {
  const fallback = `${count} ${count === 1 ? word : plural(word)}`;
  const keys = COUNT_KEYS[word];
  if (!keys) return fallback;
  return tr(t, keys[pluralCategory(count)], fallback, { count });
}

/** "2 checks, 1 host" in plain words, singular when one. Empty string when nothing is linked. */
export function linkSummaryText(counts: Record<string, number>, t?: Translate): string {
  return Object.entries(counts)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([word, n]) => unitCount(word, n, t))
    .join(", ");
}

function plural(word: string): string {
  return word.endsWith("s") ? word : `${word}s`;
}

/**
 * Home-page link for a linked peer, when its key is known. Domain entity keys are
 * the domain name itself (internal/entity SyncDomain upserts key = name), so the
 * peer name identifies the domain page. Monitor entity keys are the monitor id,
 * which a link does not carry: pass the fetched peer key, otherwise no check page
 * link is invented. Hosts and containers have no per-entity page link here.
 */
export function peerHomeHref(peer: PeerRef, peerKey?: string, t?: Translate): { href: string; label: string } | null {
  if (peer.kind === "domain") {
    return { href: `/domains/${encodeURIComponent(peerKey || peer.name)}`, label: tr(t, "services.openDomain", "Open domain") };
  }
  if (peer.kind === "monitor" && peerKey) {
    return { href: `/monitors/${encodeURIComponent(peerKey)}`, label: tr(t, "services.openCheck", "Open check") };
  }
  return null;
}

/** Second line under a change event: kind, version, environment when present. */
export function changeSubLabel(c: ChangeEventLike): string {
  return [c.kind, c.version, c.environment].filter(Boolean).join(", ");
}

/** Newest first by occurredAt; unparseable dates sink to the end, never invented. */
export function latestChanges(changes: ChangeEventLike[], limit = 10): ChangeEventLike[] {
  return [...changes]
    .sort((a, b) => {
      const ta = Date.parse(a.occurredAt);
      const tb = Date.parse(b.occurredAt);
      if (Number.isNaN(ta) && Number.isNaN(tb)) return 0;
      if (Number.isNaN(ta)) return 1;
      if (Number.isNaN(tb)) return -1;
      return tb - ta;
    })
    .slice(0, Math.max(0, limit));
}

/** "14:02" when the timestamp falls today, otherwise "Mar 4, 14:02". "-" when invalid. */
export function formatWhen(iso: string, now: Date = new Date(), locale = "en"): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return "-";
  const start = new Date(now);
  start.setHours(0, 0, 0, 0);
  const end = new Date(start);
  end.setDate(end.getDate() + 1);
  if (d >= start && d < end) {
    return `${String(d.getHours()).padStart(2, "0")}:${String(d.getMinutes()).padStart(2, "0")}`;
  }
  return d.toLocaleString(locale, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", hour12: false });
}

/** Attribute entries sorted by key, each value as a display string. */
export function attrEntries(attrs: Record<string, unknown> | null | undefined): [string, string][] {
  return Object.entries(attrs ?? {})
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => [k, attrValue(v)]);
}

function attrValue(v: unknown): string {
  if (typeof v === "string") return v;
  if (v === null || v === undefined) return "-";
  try {
    return JSON.stringify(v) ?? "-";
  } catch {
    return "-";
  }
}

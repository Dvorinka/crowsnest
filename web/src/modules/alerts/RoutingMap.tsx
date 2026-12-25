import { IconArrowRight } from "@tabler/icons-react";
import { useState } from "react";

import type { NotificationChannel, NotificationRule } from "@/api/hooks";

const EVENTS: { id: NotificationRule["event"]; label: string; sub: string }[] = [
  { id: "down", label: "Something goes down", sub: "Checks and incidents" },
  { id: "expiry", label: "Something expires", sub: "Domains and certificates" },
  { id: "change", label: "Something changes", sub: "DNS, registrar, certificate" },
];

const ROW = 52;
const NODE = 44;

type Lit = { kind: "event" | "rule" | "channel"; id: string } | null;

/** Events on the left, rules in the middle, channels on the right. Real data: every edge is a rule you can edit below. */
export function RoutingMap({ rules, channels }: { rules: NotificationRule[]; channels: NotificationChannel[] }) {
  const [lit, setLit] = useState<Lit>(null);
  const rows = Math.max(EVENTS.length, rules.length, channels.length, 1);
  const h = rows * ROW - (ROW - NODE);
  const top = (n: number, i: number) => ((rows - n) * ROW) / 2 + i * ROW + NODE / 2;

  const litRules = new Set(
    rules
      .filter((r) => !lit || (lit.kind === "rule" && r.id === lit.id) || (lit.kind === "event" && r.event === lit.id) || (lit.kind === "channel" && r.channelId === lit.id))
      .map((r) => r.id),
  );
  const on = (kind: "event" | "channel", id: string) => !lit || rules.some((r) => litRules.has(r.id) && (kind === "event" ? r.event === id : r.channelId === id)) || (lit.kind === kind && lit.id === id);

  const curve = (y1: number, y2: number) => `M0 ${y1} C50 ${y1} 50 ${y2} 100 ${y2}`;
  const hover = (next: Lit) => ({ onMouseEnter: () => setLit(next), onMouseLeave: () => setLit(null), onFocus: () => setLit(next), onBlur: () => setLit(null) });

  return (
    <>
      <div className="rmap" style={{ height: h }}>
        <div className="rmap-col">
          {EVENTS.map((e, i) => (
            <button key={e.id} type="button" className="rmap-node" data-dim={!on("event", e.id) || undefined} style={{ top: top(EVENTS.length, i) - NODE / 2 }} {...hover({ kind: "event", id: e.id })}>
              <b>{e.label}</b>
              <span>{e.sub}</span>
            </button>
          ))}
        </div>
        <svg className="rmap-edges" viewBox={`0 0 100 ${h}`} preserveAspectRatio="none" aria-hidden>
          {rules.map((r, j) => {
            const i = EVENTS.findIndex((e) => e.id === r.event);
            return <path key={r.id} d={curve(top(EVENTS.length, i), top(rules.length, j))} data-lit={lit && litRules.has(r.id) ? "" : undefined} data-dim={(lit && !litRules.has(r.id)) || undefined} data-off={!r.enabled || undefined} />;
          })}
        </svg>
        <div className="rmap-col">
          {rules.map((r, j) => (
            <button key={r.id} type="button" className="rmap-node rule" data-off={!r.enabled || undefined} data-dim={(lit && !litRules.has(r.id)) || undefined} style={{ top: top(rules.length, j) - NODE / 2 }} {...hover({ kind: "rule", id: r.id })}>
              <b>{r.name}</b>
              <span>
                {r.matchType === "all" ? "Everything" : `${r.matchType} ${r.matchValue}`}
                {r.escalationMinutes > 0 ? `, again after ${r.escalationMinutes} min` : ""}
                {!r.enabled ? ", paused" : ""}
              </span>
            </button>
          ))}
          {rules.length === 0 && (
            <p className="rmap-empty" style={{ top: h / 2 - 20 }}>
              No rules yet. Nobody is told about anything.
            </p>
          )}
        </div>
        <svg className="rmap-edges" viewBox={`0 0 100 ${h}`} preserveAspectRatio="none" aria-hidden>
          {rules.map((r, j) => {
            const k = channels.findIndex((c) => c.id === r.channelId);
            if (k < 0) return null;
            return <path key={r.id} d={curve(top(rules.length, j), top(channels.length, k))} data-lit={lit && litRules.has(r.id) ? "" : undefined} data-dim={(lit && !litRules.has(r.id)) || undefined} data-off={!r.enabled || undefined} />;
          })}
        </svg>
        <div className="rmap-col">
          {channels.map((c, k) => (
            <button key={c.id} type="button" className="rmap-node" data-off={!c.enabled || undefined} data-dim={!on("channel", c.id) || undefined} style={{ top: top(channels.length, k) - NODE / 2 }} {...hover({ kind: "channel", id: c.id })}>
              <b>{c.name}</b>
              <span className="mono">{c.kind}</span>
            </button>
          ))}
          {channels.length === 0 && (
            <p className="rmap-empty" style={{ top: h / 2 - 20 }}>
              No channels yet. Add one below.
            </p>
          )}
        </div>
      </div>
      <ul className="rmap-list">
        {rules.map((r) => (
          <li key={r.id} data-off={!r.enabled || undefined}>
            <span>{EVENTS.find((e) => e.id === r.event)?.label}</span>
            <IconArrowRight size={13} />
            <b>{r.name}</b>
            <IconArrowRight size={13} />
            <span>{channels.find((c) => c.id === r.channelId)?.name ?? "Deleted channel"}</span>
          </li>
        ))}
        {rules.length === 0 && <li>No rules yet. Nobody is told about anything.</li>}
      </ul>
    </>
  );
}

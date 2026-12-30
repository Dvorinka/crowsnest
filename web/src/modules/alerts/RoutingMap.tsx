import { IconArrowRight } from "@tabler/icons-react";
import { useState } from "react";

import type { NotificationChannel, NotificationRule } from "@/api/hooks";
import { useTranslate } from "@/lib/i18n";

const EVENTS: { id: NotificationRule["event"]; labelKey: string; subKey: string }[] = [
  { id: "down", labelKey: "alerts.eventDownMap", subKey: "alerts.eventDownMapSub" },
  { id: "expiry", labelKey: "alerts.eventExpiryMap", subKey: "alerts.eventExpiryMapSub" },
  { id: "change", labelKey: "alerts.eventChangeMap", subKey: "alerts.eventChangeMapSub" },
];

const ROW = 52;
const NODE = 44;

type Lit = { kind: "event" | "rule" | "channel"; id: string } | null;

/** Events on the left, rules in the middle, channels on the right. Real data: every edge is a rule you can edit below. */
export function RoutingMap({ rules, channels }: { rules: NotificationRule[]; channels: NotificationChannel[] }) {
  const { t } = useTranslate();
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
              <b>{t(e.labelKey)}</b>
              <span>{t(e.subKey)}</span>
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
                {r.matchType === "all" ? t("alerts.everything") : `${r.matchType} ${r.matchValue}`}
                {r.escalationMinutes > 0 ? t("alerts.againAfter", { min: r.escalationMinutes }) : ""}
                {!r.enabled ? t("alerts.pausedSuffix") : ""}
              </span>
            </button>
          ))}
          {rules.length === 0 && (
            <p className="rmap-empty" style={{ top: h / 2 - 20 }}>
              {t("alerts.noRulesMap")}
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
              {t("alerts.noChannelsMap")}
            </p>
          )}
        </div>
      </div>
      <ul className="rmap-list">
        {rules.map((r) => (
          <li key={r.id} data-off={!r.enabled || undefined}>
            <span>{t(EVENTS.find((e) => e.id === r.event)?.labelKey ?? "alerts.eventDownMap")}</span>
            <IconArrowRight size={13} />
            <b>{r.name}</b>
            <IconArrowRight size={13} />
            <span>{channels.find((c) => c.id === r.channelId)?.name ?? t("alerts.deletedChannel")}</span>
          </li>
        ))}
        {rules.length === 0 && <li>{t("alerts.noRulesMap")}</li>}
      </ul>
    </>
  );
}

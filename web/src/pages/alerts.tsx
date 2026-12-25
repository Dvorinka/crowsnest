import { IconArrowRight, IconBell, IconPhoneCall } from "@tabler/icons-react";
import { useState } from "react";

import { useChannels, useNotificationRules, type NotificationChannel, type NotificationRule } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Av, Card } from "@/components/pennant/kit";
import { hm, minutesOf } from "@/components/pennant/lib";
import { SampleTag } from "@/components/pennant/sample";
import { QueryRulesSection } from "@/components/pennant/QueryRulesSection";
import { ChannelsSettings, RoutingRulesSettings } from "@/pages/settings";

const EVENTS: { id: NotificationRule["event"]; label: string; sub: string }[] = [
  { id: "down", label: "Something goes down", sub: "Checks and incidents" },
  { id: "expiry", label: "Something expires", sub: "Domains and certificates" },
  { id: "change", label: "Something changes", sub: "DNS, registrar, certificate" },
];

const ROW = 52;
const NODE = 44;

type Lit = { kind: "event" | "rule" | "channel"; id: string } | null;

/** Events on the left, rules in the middle, channels on the right. Real data: every edge is a rule you can edit below. */
function RoutingMap({ rules, channels }: { rules: NotificationRule[]; channels: NotificationChannel[] }) {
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

// Sample rota: who carries the pager this week. Real schedules arrive with internal/oncall (roadmap v2.1).
const DAY = 1440;
const rota = [
  { layer: "Primary", shifts: [{ who: "Ana Novak", from: -DAY, to: 2 * DAY + 540, tint: "var(--d1)" }, { who: "Petr Svoboda", from: 2 * DAY + 540, to: 6 * DAY, tint: "var(--d3)" }] },
  { layer: "Secondary", shifts: [{ who: "Petr Svoboda", from: -DAY, to: 2 * DAY + 540, tint: "var(--d3)" }, { who: "Jana Kral", from: 2 * DAY + 540, to: 6 * DAY, tint: "var(--d4)" }] },
];
const steps = [
  { after: "When an incident opens", who: "Page the primary on call" },
  { after: "After 10 minutes without an acknowledgement", who: "Page the secondary" },
  { after: "After 20 minutes", who: "Post to the team channel and call both" },
];

function OnCall() {
  const now = minutesOf(Date.now());
  const from = -DAY;
  const span = 7 * DAY;
  const x = (m: number) => `${((m - from) / span) * 100}%`;
  const days = Array.from({ length: 7 }, (_, i) => from + i * DAY);
  const current = rota[0]!.shifts.find((s) => now >= s.from && now < s.to) ?? rota[0]!.shifts[0]!;
  return (
    <Card
      title={
        <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
          On call <SampleTag />
        </span>
      }
      action={<span className="sub">Schedules arrive in v2.1</span>}
    >
      <div className="oc-now">
        <Av n={current.who} lg tint={current.tint} />
        <div>
          <b>{current.who}</b>
          <span>Primary until {new Date(Date.now() + (current.to - now) * 60000).toLocaleString("en", { weekday: "short", hour: "2-digit", minute: "2-digit", hour12: false })}</span>
        </div>
        <span className="grow" />
        <button type="button" className="btn ghost sm" disabled title="Overrides arrive with schedules in v2.1">
          <IconPhoneCall size={14} />
          Take over
        </button>
      </div>
      <div className="oc-rota" role="img" aria-label="On-call rota for this week">
        <div className="oc-days">
          {days.map((d) => (
            <span key={d} style={{ left: x(d) }}>
              {new Date(Date.now() + (d - now) * 60000).toLocaleDateString("en", { weekday: "short" })}
            </span>
          ))}
        </div>
        {rota.map((l) => (
          <div key={l.layer} className="oc-layer">
            <span className="oc-l">{l.layer}</span>
            <div className="oc-track">
              {l.shifts.map((s) => (
                <span key={s.who + s.from} className="oc-shift" style={{ left: x(s.from), width: `calc(${x(s.to)} - ${x(s.from)} - 2px)`, background: `color-mix(in oklab, ${s.tint} 22%, var(--raise-2))`, color: "var(--text)" }} title={`${s.who}, ${hm(((s.from % DAY) + DAY) % DAY)} handoff`}>
                  <i style={{ background: s.tint }} />
                  {s.who}
                </span>
              ))}
            </div>
          </div>
        ))}
        <span className="oc-mast" style={{ left: `calc(84px + (100% - 84px) * ${(now - from) / span})` }} />
      </div>
      <ol className="oc-steps">
        {steps.map((s) => (
          <li key={s.who}>
            <span>{s.after}</span>
            <b>{s.who}</b>
          </li>
        ))}
      </ol>
    </Card>
  );
}

/** Alerts and on-call: the one place that decides who is told, where and when. Every module sends through here. */
export function AlertsPage() {
  const rules = useNotificationRules();
  const channels = useChannels();
  const loading = rules.isPending || channels.isPending;
  const error = rules.error ?? channels.error;
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Alerts and on-call</h1>
          <p>Rules decide which events reach a person; channels decide where the message lands. Checks, domains and incidents send through here, and so will every module you switch on.</p>
        </div>
      </div>
      <Card
        title={
          <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
            <IconBell size={15} /> Who is told about what
          </span>
        }
        action={<span className="sub">Hover a box to follow its path</span>}
      >
        {loading || error ? <QueryState loading={loading} error={error}>{null}</QueryState> : <RoutingMap rules={rules.data ?? []} channels={channels.data ?? []} />}
      </Card>
      <OnCall />
      <QueryRulesSection />
      <RoutingRulesSettings />
      <ChannelsSettings />
    </div>
  );
}

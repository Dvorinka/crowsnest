import { useRef, useState } from "react";
import { Link } from "react-router";
import { byStatus, isProblem, kinds, type Entity } from "@/components/pennant/entity";
import { useApp } from "@/components/pennant/state";
import { Pennant, Spark, statusColor } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";

/** Everything crowsnest watches, one pennant each, one lane per kind.
 *  Problems are written out by name so the field reads without hovering. */
export function Fleet({ only, entities, onInspect }: { only: "all" | "problems"; entities: Entity[]; onInspect?: (e: Entity) => void }) {
  const { inspect, inspected } = useApp();
  const { t } = useTranslate();
  const kindLabel = (kind: Entity["kind"]) => kind === "service" ? t("daily.servicesPlural") : kind === "check" ? t("daily.checks") : kind === "host" ? t("nav.hosts") : kind === "container" ? t("daily.containers") : kind === "domain" ? t("daily.domainsPlural") : t("daily.certificates");
  const statusText = (s: Entity["status"]) => s === "up" ? t("common.up") : s === "warn" ? t("common.degraded") : s === "down" ? t("common.down") : t("monitors.paused");
  const box = useRef<HTMLDivElement>(null);
  const [tip, setTip] = useState<{ e: Entity; x: number; y: number; below: boolean } | null>(null);

  const show = (e: Entity, el: HTMLElement) => {
    const b = box.current!.getBoundingClientRect();
    const r = el.getBoundingClientRect();
    const below = r.top - b.top < 120;
    setTip({ e, x: r.left - b.left + r.width / 2, y: below ? r.bottom - b.top + 8 : r.top - b.top - 8, below });
  };

  const move = (ev: React.KeyboardEvent<HTMLButtonElement>) => {
    const group = ev.currentTarget.parentElement;
    if (!group) return;
    const all = [...group.querySelectorAll<HTMLButtonElement>("button")];
    const i = all.indexOf(ev.currentTarget);
    if (ev.key === "ArrowRight") {
      all[Math.min(all.length - 1, i + 1)]?.focus();
      ev.preventDefault();
    } else if (ev.key === "ArrowLeft") {
      all[Math.max(0, i - 1)]?.focus();
      ev.preventDefault();
    } else if (ev.key === "Home") {
      all[0]?.focus();
      ev.preventDefault();
    } else if (ev.key === "End") {
      all[all.length - 1]?.focus();
      ev.preventDefault();
    } else if (ev.key === "ArrowDown" || ev.key === "ArrowUp") {
      const lanes = [...(box.current?.querySelectorAll<HTMLElement>(".fl-cells") ?? [])];
      const li = lanes.indexOf(group);
      const nextLane = lanes[ev.key === "ArrowDown" ? Math.min(lanes.length - 1, li + 1) : Math.max(0, li - 1)];
      if (nextLane && nextLane !== group) {
        const targets = [...nextLane.querySelectorAll<HTMLButtonElement>("button")];
        targets[Math.min(targets.length - 1, i)]?.focus();
        ev.preventDefault();
      }
    }
  };

  const boxW = box.current?.clientWidth ?? 800;
  const tipHalf = Math.min(130, Math.max(80, (boxW - 16) / 2));

  return (
    <div className="fleet" ref={box} onPointerLeave={() => setTip(null)}>
      {kinds.map((k) => {
        const list = entities.filter((e) => e.kind === k.kind).sort(byStatus);
        if (list.length === 0) return null;
        const bad = list.filter(isProblem);
        const inactive = list.filter((e) => e.status === "off").length;
        const visible = only === "problems" ? bad : list;
        if (only === "problems" && bad.length === 0) return null;
        return (
          <div className="fl-row" key={k.kind}>
            <div className="fl-h">
              <Link to={k.href}>{kindLabel(k.kind)}</Link>
              <span className="sub">{bad.length ? t("daily.fleetAttention", { bad: bad.length, total: list.length }) : inactive ? t("daily.fleetInactive", { bad: inactive, total: list.length }) : t("daily.fleetFine", { total: list.length })}</span>
            </div>
            <div className="fl-cells" role="group" aria-label={kindLabel(k.kind)}>
              {visible.map((e, i) => {
                const p = isProblem(e);
                return (
                  <button
                    key={e.id}
                    type="button"
                    tabIndex={i === 0 ? 0 : -1}
                    data-inspected={inspected === e.id ? "true" : undefined}
                    className={p ? `fl-chip ${e.status}` : `fl-cell ${e.status}`}
                    aria-label={`${e.name}, ${statusText(e.status)}, ${e.value}`}
                    onPointerEnter={(ev) => show(e, ev.currentTarget)}
                    onFocus={(ev) => show(e, ev.currentTarget)}
                    onBlur={() => setTip(null)}
                    onKeyDown={move}
                    onClick={() => (onInspect ? onInspect(e) : inspect(e.id))}
                  >
                    <Pennant status={e.status} size={p ? 14 : 13} />
                    {p && <span>{e.name}</span>}
                  </button>
                );
              })}
            </div>
          </div>
        );
      })}
      {tip && (
        <div
          className="tip fl-tip"
          style={{
            left: Math.min(Math.max(tip.x, tipHalf), Math.max(tipHalf, boxW - tipHalf)),
            top: tip.y,
            transform: `translate(-50%, ${tip.below ? "0" : "-100%"})`,
            maxWidth: Math.max(180, boxW - 16),
          }}
        >
          <div style={{ display: "flex", alignItems: "center", gap: 8 }}>
            <Pennant status={tip.e.status} size={14} />
            <b style={{ fontWeight: 600 }}>{tip.e.name}</b>
            <span style={{ marginLeft: "auto", color: statusColor[tip.e.status], fontSize: 12 }}>{statusText(tip.e.status)}</span>
          </div>
          <div className="sub" style={{ margin: "2px 0 8px", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{tip.e.sub}</div>
          <div style={{ display: "flex", alignItems: "center", gap: 10 }}>
            <Spark values={tip.e.series} w={110} h={24} color={isProblem(tip.e) ? statusColor[tip.e.status] : "var(--text-3)"} />
            <b style={{ marginLeft: "auto", fontWeight: 550 }}>{tip.e.value}</b>
          </div>
          {tip.e.note && <p style={{ margin: "8px 0 0", fontSize: 12, color: "var(--text-2)", lineHeight: 1.4 }}>{tip.e.note}</p>}
        </div>
      )}
    </div>
  );
}

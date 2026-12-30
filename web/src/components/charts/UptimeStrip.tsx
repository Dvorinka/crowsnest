import { useState } from "react";
import { Seg } from "@/components/pennant/kit";
import { barCells, stripSummary } from "@/components/charts/helpers";
import { useTranslate } from "@/lib/i18n";

const barClass: Record<string, string> = {
  u: "",
  w: "w",
  d: "d",
  n: "n",
};

function cellLabel(c: string, t: (key: string) => string): string {
  return c === "d"
    ? t("components.status.down")
    : c === "w"
      ? t("components.status.warn")
      : c === "n"
        ? t("components.chart.noData")
        : t("components.status.up");
}

/** One bar per interval with keyboard path, shared tooltip, and table view.
 *  `bars` are "up" | "degraded" | "down" | "none"; `label` names each interval for the tooltip. */
export function UptimeStrip({
  bars,
  label,
  className,
  height = 28,
}: {
  bars: string[];
  label: (i: number) => string;
  className?: string;
  height?: number;
}) {
  const { t } = useTranslate();
  const [hi, setHi] = useState<number | null>(null);
  const [mode, setMode] = useState<"chart" | "table">("chart");
  const cells = barCells(bars);
  const summary = stripSummary(cells);
  const len = cells.length;

  const onKeyDown = (e: React.KeyboardEvent<HTMLDivElement>) => {
    if (!len) return;
    if (e.key === "ArrowLeft") {
      e.preventDefault();
      setHi((prev) => (prev === null ? len - 1 : Math.max(0, prev - 1)));
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      setHi((prev) => (prev === null ? 0 : Math.min(len - 1, prev + 1)));
    } else if (e.key === "Escape") {
      setHi(null);
    }
  };

  return (
    <div className={className}>
      <div className="chart-bar" style={{ justifyContent: "space-between" }}>
        <span className="sub">
          {hi !== null
            ? t("components.chart.tip", { label: label(hi), value: cellLabel(cells[hi]!, t) })
            : t("components.chart.uptimeSummary", { up: summary.up, total: summary.total })}
        </span>
        <Seg size="sm" label={t("components.chart.display")} value={mode} onChange={setMode} items={[{ value: "chart", label: t("components.chart.chart") }, { value: "table", label: t("components.chart.table") }]} />
      </div>
      {mode === "table" ? (
        <div className="tw max-h-60 overflow-auto">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("components.chart.interval")}</th>
                <th scope="col">{t("components.chart.state")}</th>
              </tr>
            </thead>
            <tbody>
              {bars.map((_, i) => (
                <tr key={i}>
                  <td className="mono whitespace-nowrap">{label(i)}</td>
                  <td>{cellLabel(cells[i]!, t)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <div
          className="strip"
          style={{ height }}
          role="img"
          aria-label={t("components.chart.ariaStrip", { up: summary.up, total: summary.total, warn: summary.warn, down: summary.down, none: summary.none })}
          tabIndex={0}
          onKeyDown={onKeyDown}
          onPointerLeave={() => setHi(null)}
        >
          {cells.split("").map((c, i) => (
            <i
              key={i}
              className={barClass[c]}
              data-on={hi === i || undefined}
              onPointerEnter={() => setHi(i)}
            />
          ))}
          {hi !== null && (
            <div
              className="strip-tip"
              style={{ left: `${((hi + 0.5) / len) * 100}%`, transform: `translateX(${-Math.min(88, Math.max(12, ((hi + 0.5) / len) * 100))}%)` }}
            >
              <b>{label(hi)}</b>
              <span className={cells[hi] === "d" ? "down" : cells[hi] === "w" ? "warn" : "dim"}>{cellLabel(cells[hi]!, t)}</span>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

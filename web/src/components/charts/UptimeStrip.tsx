import { useState } from "react";
import { Seg } from "@/components/pennant/kit";
import { barCells, cellWord, stripSummary } from "@/components/charts/helpers";

const barClass: Record<string, string> = {
  u: "",
  w: "w",
  d: "d",
  n: "n",
};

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
          {hi !== null ? `${label(hi)}: ${cellWord(cells[hi]!)}` : `${summary.up} of ${summary.total} up`}
        </span>
        <Seg size="sm" label="Display" value={mode} onChange={setMode} items={[{ value: "chart", label: "Chart" }, { value: "table", label: "Table" }]} />
      </div>
      {mode === "table" ? (
        <div className="tw max-h-60 overflow-auto">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">Interval</th>
                <th scope="col">Status</th>
              </tr>
            </thead>
            <tbody>
              {bars.map((_, i) => (
                <tr key={i}>
                  <td className="mono whitespace-nowrap">{label(i)}</td>
                  <td>{cellWord(cells[i]!)}</td>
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
          aria-label={`${summary.up} of ${summary.total} intervals up, ${summary.warn} degraded, ${summary.down} down, ${summary.none} no data. Use left and right arrow keys to inspect.`}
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
              <span className={cells[hi] === "d" ? "down" : cells[hi] === "w" ? "warn" : "dim"}>{cellWord(cells[hi]!)}</span>
            </div>
          )}
        </div>
      )}
    </div>
  );
}

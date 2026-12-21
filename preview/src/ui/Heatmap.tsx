import { useState } from "react";
import { clamp, hm, seq } from "../lib";
import { Pennant, type Status } from "./kit";
import { useWidth } from "./useWidth";

export type HeatRow = { id: string; name: string; sub: string; status: Status; values: number[]; now: string };

/** Many series as rows of colour: one row per host, one cell per interval. Hover reads a cell, click opens the row. */
export function Heatmap({ rows, t0, step, max, unit, onRow, metric }: { rows: HeatRow[]; t0: number; step: number; max: number; unit: (v: number) => string; onRow: (id: string) => void; metric: string }) {
  const [ref, w] = useWidth<HTMLDivElement>(700);
  const [hover, setHover] = useState<{ r: number; c: number } | null>(null);
  const cols = rows[0]?.values.length ?? 0;
  const rh = 26;
  const gap = 2;
  const cw = w / cols;
  const H = rows.length * rh;
  const tickEvery = cw * (60 / step) >= 60 ? 60 : 120;
  const ticks: number[] = [];
  // no tick close enough to collide with "now" at the right edge
  for (let m = Math.ceil(t0 / tickEvery) * tickEvery; m < t0 + cols * step; m += tickEvery) if (w - ((m - t0) / step) * cw > 44) ticks.push(m);

  const move = (e: React.PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    setHover({ r: clamp(Math.floor((e.clientY - r.top) / rh), 0, rows.length - 1), c: clamp(Math.floor((e.clientX - r.left) / cw), 0, cols - 1) });
  };
  const hv = hover ? rows[hover.r]!.values[hover.c]! : NaN;

  return (
    <div className="heat">
      <div className="heat-labels" aria-hidden="true">
        {rows.map((r, i) => (
          <button key={r.id} type="button" tabIndex={-1} className="heat-label" data-on={hover?.r === i || undefined} style={{ height: rh }} onClick={() => onRow(r.id)} onPointerEnter={() => setHover((h) => (h ? { ...h, r: i } : null))}>
            <Pennant status={r.status} size={13} />
            <b>{r.name}</b>
            <span className="sub">{r.sub}</span>
          </button>
        ))}
      </div>
      <div ref={ref} style={{ position: "relative", minWidth: 0 }}>
        <svg width={w} height={H + 22} onPointerMove={move} onPointerLeave={() => setHover(null)} onClick={() => hover && onRow(rows[hover.r]!.id)} style={{ cursor: "pointer", display: "block" }} role="img" aria-label={`${metric} for ${rows.length} hosts over time`}>
          <defs>
            <pattern id="nodata" width="6" height="6" patternUnits="userSpaceOnUse" patternTransform="rotate(45)">
              <rect width="6" height="6" fill="var(--raise-2)" />
              <line x1="0" y1="0" x2="0" y2="6" stroke="var(--line-3)" strokeWidth="2" />
            </pattern>
          </defs>
          {rows.map((r, ri) =>
            r.values.map((v, ci) => (
              <rect key={`${ri}-${ci}`} x={ci * cw + 0.5} y={ri * rh + gap / 2} width={Math.max(1, cw - 1)} height={rh - gap} rx={Math.min(3, cw / 3)} fill={Number.isNaN(v) ? "url(#nodata)" : seq(v / max)} />
            )),
          )}
          {hover && (
            <>
              <rect x={0} y={hover.r * rh} width={w} height={rh} fill="none" stroke="rgb(238 243 239 / 0.35)" rx="4" pointerEvents="none" />
              <rect x={hover.c * cw} y={0} width={cw} height={H} fill="rgb(238 243 239 / 0.08)" pointerEvents="none" />
            </>
          )}
          <g className="axis">
            {ticks.map((m) => (
              <text key={m} x={((m - t0) / step) * cw} y={H + 16} textAnchor="middle">
                {hm(m)}
              </text>
            ))}
            <text x={w} y={H + 16} textAnchor="end" style={{ fill: "var(--text)" }}>
              now
            </text>
          </g>
        </svg>
        {hover && (
          <div className="tip" style={{ left: clamp(hover.c * cw + 14, 0, Math.max(0, w - 200)), top: Math.min(hover.r * rh + rh + 6, H - 60), minWidth: 170 }}>
            <div className="tip-h">{hm(t0 + hover.c * step)}</div>
            <div className="tip-r">
              <Pennant status={rows[hover.r]!.status} size={12} />
              <span>{rows[hover.r]!.name}</span>
              <b>{Number.isNaN(hv) ? "no data" : unit(hv)}</b>
            </div>
            <div className="sub" style={{ marginTop: 4 }}>{metric}. Click for details.</div>
          </div>
        )}
      </div>
      <div className="heat-now" aria-hidden="true">
        {rows.map((r, i) => (
          <span key={r.id} style={{ height: rh }} data-on={hover?.r === i || undefined} className={r.status === "down" ? "down" : r.status === "warn" ? "warn" : undefined}>
            {r.now}
          </span>
        ))}
      </div>
    </div>
  );
}

/** Legend for the sequential scale. */
export function HeatLegend({ max, unit }: { max: number; unit: (v: number) => string }) {
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 8 }} className="sub">
      <span>{unit(0)}</span>
      <span style={{ width: 120, height: 8, borderRadius: 4, background: `linear-gradient(90deg, ${[0, 0.33, 0.66, 1].map(seq).join(",")})` }} />
      <span>{unit(max)}</span>
      <span style={{ width: 14, height: 8, borderRadius: 2, marginLeft: 8, background: "repeating-linear-gradient(45deg, var(--raise-2) 0 3px, var(--line-3) 3px 5px)" }} />
      <span>no data</span>
    </div>
  );
}

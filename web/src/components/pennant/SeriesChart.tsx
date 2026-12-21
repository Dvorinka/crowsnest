import { useState } from "react";
import { clamp, extent, linePath, placeLabels, stamp, timeTicks } from "@/components/pennant/lib";
import { useWidth } from "@/components/pennant/useWidth";

export type Series = { id: string; name: string; values: number[]; color?: string };
export type Mark = { min: number; label: string };

/** Dozens of series on one axis. Coloured series are the ones that matter; the rest are context in grey.
 *  Hover a line (or its legend row) to bring it forward. */
export function SeriesChart({
  series,
  t0,
  step,
  unit,
  h = 300,
  focus,
  onFocus,
  onPick,
  marks = [],
  shadeFrom,
}: {
  series: Series[];
  t0: number;
  step: number;
  unit: (v: number) => string;
  h?: number;
  focus: string | null;
  onFocus: (id: string | null) => void;
  /** Click on a line. */
  onPick?: (id: string) => void;
  marks?: Mark[];
  /** Shade from this minute to the end (an open incident). */
  shadeFrom?: number;
}) {
  const [ref, w] = useWidth<HTMLDivElement>(800);
  const [hover, setHover] = useState<number | null>(null);
  const n = series[0]?.values.length ?? 0;
  const [, hiV] = extent(series.flatMap((s) => s.values.filter((v) => !Number.isNaN(v))), 0.08);
  const lo = 0;
  const hi = Number.isFinite(hiV) && hiV > 0 ? hiV : 1;
  const padL = 52;
  const cw = Math.max(100, w - padL);
  const x = (i: number) => padL + (i / (n - 1)) * cw;
  const xm = (min: number) => x((min - t0) / step);
  const y = (v: number) => h - ((v - lo) / (hi - lo)) * h;
  const grid = [0.25, 0.5, 0.75, 1].map((f) => lo + (hi - lo) * f);
  const tEnd = t0 + (n - 1) * step;
  const tt = timeTicks(t0, tEnd, cw);
  const ticks = tt.ticks.filter((m) => w - xm(m) > 56 && xm(m) - padL > 20);
  const shownMarks = marks.filter((m) => m.min >= t0 && m.min <= tEnd);
  const labelled = cw >= 440 ? placeLabels(shownMarks.map((m) => ({ x: xm(m.min), label: m.label })), w, padL) : new Map<string, "start" | "end">();

  const nearest = (i: number, py: number) => {
    let best: Series | null = null;
    let d = Infinity;
    for (const s of series) {
      const v = s.values[i]!;
      if (Number.isNaN(v)) continue;
      const dd = Math.abs(y(v) - py);
      if (dd < d) {
        d = dd;
        best = s;
      }
    }
    return best && d < 18 ? best : null;
  };
  const at = (e: React.PointerEvent<SVGSVGElement> | React.MouseEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    return { i: clamp(Math.round(((e.clientX - r.left - padL) / cw) * (n - 1)), 0, n - 1), py: e.clientY - r.top };
  };
  const move = (e: React.PointerEvent<SVGSVGElement>) => {
    const { i, py } = at(e);
    setHover(i);
    onFocus(nearest(i, py)?.id ?? null);
  };

  const back = series.filter((s) => !s.color && s.id !== focus);
  const front = series.filter((s) => s.color && s.id !== focus);
  const f = series.find((s) => s.id === focus);
  const shownAt = hover !== null ? series.filter((s) => !Number.isNaN(s.values[hover]!)).sort((p, q) => q.values[hover]! - p.values[hover]!) : [];

  return (
    <div ref={ref} className="chart" style={{ position: "relative" }}>
      <svg
        width={w}
        height={h + 26}
        onPointerMove={move}
        onPointerLeave={() => {
          setHover(null);
          onFocus(null);
        }}
        onClick={(e) => {
          const { i, py } = at(e);
          const s = nearest(i, py);
          if (s && onPick) onPick(s.id);
        }}
        style={{ display: "block", touchAction: "pan-y", cursor: "crosshair" }}
        role="img"
        aria-label={`${series.length} series over time`}
      >
        {shadeFrom !== undefined && shadeFrom <= tEnd && <rect x={xm(Math.max(t0, shadeFrom))} y={0} width={w - xm(Math.max(t0, shadeFrom))} height={h} fill="color-mix(in srgb, var(--red) 6%, transparent)" />}
        {grid.map((g) => (
          <g key={g}>
            <line x1={padL} x2={w} y1={y(g)} y2={y(g)} stroke="var(--line)" />
            <text x={padL - 8} y={y(g) + 4} textAnchor="end" className="lbl">
              {unit(g)}
            </text>
          </g>
        ))}
        <line x1={padL} x2={w} y1={h} y2={h} stroke="var(--line-2)" />
        <text x={padL - 8} y={h + 4} textAnchor="end" className="lbl">
          {unit(0)}
        </text>
        {shownMarks.map((m) => (
          <g key={m.label}>
            <line x1={xm(m.min)} x2={xm(m.min)} y1={0} y2={h} stroke="var(--line-3)" strokeDasharray="3 3" />
            <circle cx={xm(m.min)} cy={0} r="3" fill="var(--text-2)" />
          </g>
        ))}
        {shownMarks.map((m) => {
          const side = labelled.get(m.label);
          return (
            side && (
              <text key={m.label} x={side === "end" ? xm(m.min) - 8 : xm(m.min) + 8} y={4} textAnchor={side} className="lbl ko" style={{ fill: "var(--text-2)" }}>
                {m.label}
              </text>
            )
          );
        })}
        {back.map((s) => (
          <path key={s.id} d={linePath(s.values, cw, h, lo, hi, padL)} fill="none" stroke="var(--line-3)" strokeWidth="1" opacity={focus ? 0.5 : 0.9} />
        ))}
        {front.map((s) => (
          <path key={s.id} d={linePath(s.values, cw, h, lo, hi, padL)} fill="none" stroke={s.color} strokeWidth="1.8" strokeLinejoin="round" opacity={focus ? 0.45 : 1} />
        ))}
        {f && <path d={linePath(f.values, cw, h, lo, hi, padL)} fill="none" stroke={f.color ?? "var(--text)"} strokeWidth="2.6" strokeLinejoin="round" />}
        <g className="axis">
          {ticks.map((m) => (
            <text key={m} x={xm(m)} y={h + 18} textAnchor="middle">
              {tt.label(m)}
            </text>
          ))}
          <text x={w} y={h + 18} textAnchor="end" style={{ fill: "var(--text)", fontWeight: 500 }}>
            now
          </text>
        </g>
        {hover !== null && (
          <g pointerEvents="none">
            <line x1={x(hover)} x2={x(hover)} y1={0} y2={h} stroke="var(--text-2)" />
            {f && !Number.isNaN(f.values[hover]!) && <circle cx={x(hover)} cy={y(f.values[hover]!)} r="4" fill={f.color ?? "var(--text)"} stroke="var(--raise)" strokeWidth="2" />}
          </g>
        )}
      </svg>
      {hover !== null && (
        <div className="tip" style={{ left: x(hover) + 250 > w ? Math.max(0, x(hover) - 250) : x(hover) + 14, top: 6, minWidth: 230 }}>
          <div className="tip-h">{stamp(t0 + hover * step)}</div>
          {shownMarks
            .filter((m) => Math.abs(m.min - (t0 + hover * step)) <= Math.max(step, 2))
            .map((m) => (
              <div className="tip-r" key={m.label}>
                <span className="key" style={{ background: "var(--text-2)", borderRadius: 99 }} />
                <span>{m.label}</span>
              </div>
            ))}
          {f && (
            <div className="tip-r" style={{ marginBottom: 4 }}>
              <span className="key" style={{ background: f.color ?? "var(--text)" }} />
              <b style={{ marginLeft: 0, paddingLeft: 0, fontWeight: 600 }} className="mono">
                {f.name}
              </b>
              <b>{Number.isNaN(f.values[hover]!) ? "no data" : unit(f.values[hover]!)}</b>
            </div>
          )}
          {shownAt
            .filter((s) => s.id !== focus)
            .slice(0, 5)
            .map((s) => (
              <div className="tip-r" key={s.id}>
                <span className="key" style={{ background: s.color ?? "var(--line-3)" }} />
                <span className="dim mono" style={{ overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap", maxWidth: 160 }}>
                  {s.name}
                </span>
                <b>{unit(s.values[hover]!)}</b>
              </div>
            ))}
          <div className="sub" style={{ marginTop: 4 }}>
            Highest {Math.min(5, shownAt.length)} of {series.length} at this time
          </div>
        </div>
      )}
    </div>
  );
}

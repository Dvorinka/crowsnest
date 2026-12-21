import { useId, useState } from "react";
import { clamp, extent, linePath, stamp } from "@/components/pennant/lib";
import { useWidth } from "@/components/pennant/useWidth";

export type AreaMarker = { i: number; label: string };

/** One series over time with a crosshair. Optional band shades from `band` to the end (an incident). */
export function AreaChart({
  values,
  t0,
  step,
  unit,
  color = "var(--green)",
  h = 120,
  band,
  markers = [],
  floor,
  label = "Value",
}: {
  values: number[];
  t0: number;
  step: number;
  unit: (v: number) => string;
  color?: string;
  h?: number;
  band?: number;
  markers?: AreaMarker[];
  floor?: number;
  label?: string;
}) {
  const [ref, w] = useWidth<HTMLDivElement>(360);
  const [hover, setHover] = useState<number | null>(null);
  const id = useId().replace(/:/g, "");
  const n = values.length;
  const [lo0, hi] = extent(values, 0.15);
  const lo = floor !== undefined ? Math.min(floor, lo0) : lo0;
  const x = (i: number) => (i / (n - 1)) * w;
  const y = (v: number) => h - ((v - lo) / (hi - lo)) * h;
  const line = linePath(values, w, h, lo, hi);
  const firstReal = values.findIndex((v) => !Number.isNaN(v));
  const lastReal = n - 1 - [...values].reverse().findIndex((v) => !Number.isNaN(v));
  const area = line ? `${line}L${x(lastReal)} ${h}L${x(firstReal)} ${h}Z` : "";
  const hv = hover !== null ? values[hover]! : NaN;

  const move = (e: React.PointerEvent<HTMLDivElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    setHover(clamp(Math.round(((e.clientX - r.left) / r.width) * (n - 1)), 0, n - 1));
  };

  return (
    <div ref={ref} className="chart" style={{ height: h + 22, touchAction: "pan-y" }} onPointerMove={move} onPointerDown={move} onPointerLeave={() => setHover(null)}>
      <svg width={w} height={h + 22} role="img" aria-label={`${label} over time`}>
        <defs>
          <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
            <stop offset="0" stopColor={color} stopOpacity="0.28" />
            <stop offset="1" stopColor={color} stopOpacity="0" />
          </linearGradient>
        </defs>
        {[0.25, 0.5, 0.75].map((f) => (
          <line key={f} x1={0} x2={w} y1={h * f} y2={h * f} stroke="var(--line)" />
        ))}
        {band !== undefined && <rect x={x(band)} y={0} width={w - x(band)} height={h} fill="color-mix(in srgb, var(--red) 6%, transparent)" />}
        {markers.map((m) => (
          <g key={m.label}>
            <line x1={x(m.i)} x2={x(m.i)} y1={0} y2={h} stroke="var(--line-3)" strokeDasharray="3 3" />
          </g>
        ))}
        {area && <path d={area} fill={`url(#${id})`} />}
        <path d={line} fill="none" stroke={color} strokeWidth="2" strokeLinejoin="round" />
        <line x1={0} x2={w} y1={h} y2={h} stroke="var(--line-2)" />
        <g className="axis">
          <text x={0} y={h + 16}>{stamp(t0)}</text>
          <text x={w} y={h + 16} textAnchor="end">now</text>
        </g>
        {hover !== null && (
          <g pointerEvents="none">
            <line x1={x(hover)} x2={x(hover)} y1={0} y2={h} stroke="var(--text-2)" />
            {!Number.isNaN(hv) && <circle cx={x(hover)} cy={y(hv)} r="4" fill={color} stroke="var(--raise)" strokeWidth="2" />}
          </g>
        )}
      </svg>
      {hover !== null && (
        <div className="tip" style={{ left: clamp(x(hover) + 12, 0, Math.max(0, w - 180)), top: 4, minWidth: 150 }}>
          <div className="tip-h">{stamp(t0 + hover * step)}</div>
          <div className="tip-r">
            <span className="key" style={{ background: color }} />
            <span className="dim">{label}</span>
            <b>{Number.isNaN(hv) ? "no data" : unit(hv)}</b>
          </div>
          {markers
            .filter((m) => Math.abs(m.i - hover) <= 1)
            .map((m) => (
              <div className="tip-r" key={m.label}>
                <span className="key" style={{ background: "var(--text-2)", borderRadius: 99 }} />
                <span>{m.label}</span>
              </div>
            ))}
        </div>
      )}
    </div>
  );
}

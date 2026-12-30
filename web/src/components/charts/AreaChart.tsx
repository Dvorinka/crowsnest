import { IconZoomReset } from "@tabler/icons-react";
import { useEffect, useId, useState } from "react";
import { angle, Seg, statusColor, type Status } from "@/components/pennant/kit";
import { clamp, extent, linePath, niceCeil, placeLabels, stamp } from "@/components/pennant/lib";
import { useClock } from "@/components/pennant/state";
import { useWidth } from "@/components/pennant/useWidth";
import { sampleRows } from "@/components/charts/helpers";
import { useTranslate } from "@/lib/i18n";

export type AreaMarker = { i: number; label: string };

/** One series over time with mast at "now", drag-to-zoom, crosshair, keyboard scrubbing, change markers, and Table view. */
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
  label,
  status,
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
  /** When provided, the signature mast at "now" flies this status pennant. */
  status?: Status;
}) {
  const { t } = useTranslate();
  const chartLabel = label ?? t("components.chart.value");
  const [ref, w] = useWidth<HTMLDivElement>(360);
  const clock = useClock();
  const full = values.length;
  const key = `${t0}:${step}:${full}`;
  const [zoom, setZoom] = useState<{ key: string; w: [number, number] } | null>(null);
  const win = zoom && zoom.key === key ? zoom.w : null;
  const setWin = (next: [number, number] | null) => setZoom(next ? { key, w: next } : null);
  useEffect(() => {
    if (zoom && zoom.key !== key) setZoom(null);
  }, [key, zoom]);

  const [drag, setDrag] = useState<[number, number] | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const [mode, setMode] = useState<"chart" | "table">("chart");
  const id = useId().replace(/:/g, "");

  const [a, b] = win ?? [0, Math.max(0, full - 1)];
  const n = Math.max(0, b - a + 1);
  const atNow = full > 0 && b === full - 1;
  const showMast = Boolean(status) && atNow;
  const compact = h <= 115;
  const padL = compact ? 0 : 48;
  const mastPad = showMast ? (compact ? 22 : 34) : 0;
  const topPad = showMast ? 14 : 4;
  const cw = Math.max(100, w - padL - mastPad);
  const slice = values.slice(a, b + 1);

  const [lo0, hi0] = extent(values, 0.15);
  const useZero = floor === 0 || (!compact && lo0 >= 0);
  const lo = useZero ? 0 : floor !== undefined ? Math.min(floor, lo0) : lo0;
  const hi = useZero ? niceCeil(Math.max(...values.filter((v) => !Number.isNaN(v)), 1)) : hi0;
  const x = (i: number) => padL + (i / Math.max(1, n - 1)) * cw;
  const y = (v: number) => topPad + h - ((v - lo) / Math.max(1e-9, hi - lo)) * h;
  const baseY = topPad + h;
  const line = linePath(slice, cw, h, lo, hi, padL);
  const firstReal = slice.findIndex((v) => !Number.isNaN(v));
  const lastReal = n - 1 - [...slice].reverse().findIndex((v) => !Number.isNaN(v));
  const area = line && firstReal >= 0 && lastReal >= firstReal ? `${line}L${x(lastReal)} ${h}L${x(firstReal)} ${h}Z` : "";

  const tStart = t0 + a * step;
  const tEnd = t0 + b * step;
  const ext = hover === null && clock?.t != null ? Math.round((clock.t - tStart) / step) : null;
  const raw = hover ?? ext;
  const cur = raw !== null && raw >= 0 && raw < n ? raw : null;
  const hv = cur !== null ? slice[cur]! : NaN;

  const shownMarkers = markers.map((m) => ({ ...m, i: m.i - a })).filter((m) => m.i >= 0 && m.i < n);
  const labelled = cw >= 320 ? placeLabels(shownMarkers.map((m) => ({ x: x(m.i), label: m.label })), padL + cw - (showMast ? 28 : 0), padL) : new Map<string, "start" | "end">();

  const bandStart = band !== undefined ? band - a : undefined;

  const toI = (e: React.PointerEvent<SVGRectElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    return clamp(Math.round(((e.clientX - r.left) / Math.max(1, r.width)) * Math.max(1, n - 1)), 0, Math.max(0, n - 1));
  };
  const onMove = (e: React.PointerEvent<SVGRectElement>) => {
    if (n === 0) return;
    const i = toI(e);
    setHover(i);
    clock?.set(tStart + i * step);
    if (drag) setDrag([drag[0], i]);
  };
  const onDown = (e: React.PointerEvent<SVGRectElement>) => {
    if (n < 4) return;
    if (e.pointerType === "mouse" && e.button !== 0) return;
    e.preventDefault();
    if (e.pointerType === "mouse") e.currentTarget.setPointerCapture(e.pointerId);
    const i = toI(e);
    setHover(i);
    setDrag([i, i]);
  };
  const onUp = () => {
    if (drag && Math.abs(drag[1] - drag[0]) >= 3) {
      setWin([a + Math.min(...drag), a + Math.max(...drag)]);
      setHover(null);
    }
    setDrag(null);
  };
  const onLeave = () => {
    setHover(null);
    setDrag(null);
    clock?.set(null);
  };
  const onKeyDown = (e: React.KeyboardEvent<SVGSVGElement>) => {
    if (n === 0) return;
    if (e.key === "ArrowLeft") {
      e.preventDefault();
      setHover((prev) => clamp((prev ?? n - 1) - 1, 0, n - 1));
    } else if (e.key === "ArrowRight") {
      e.preventDefault();
      setHover((prev) => clamp((prev ?? 0) + 1, 0, n - 1));
    } else if (e.key === "Escape") {
      setHover(null);
    }
  };
  const rowIndexes = sampleRows(n, 24);

  return (
    <div ref={ref} className="chart" style={{ position: "relative" }}>
      <div className="chart-bar">
        {mode === "chart" && win ? (
          <button type="button" className="btn sm" onClick={() => { setWin(null); setHover(null); }} title={t("components.chart.resetHint")}>
            <IconZoomReset size={13} />
            {stamp(tStart)} {t("components.chart.to")} {stamp(tEnd)}
          </button>
        ) : mode === "chart" && !compact && full >= 4 ? (
          <span className="sub lc-hint">{t("components.chart.dragZoom")}</span>
        ) : (
          <span />
        )}
        <Seg size="sm" label={t("components.chart.display")} value={mode} onChange={setMode} items={[{ value: "chart", label: t("components.chart.chart") }, { value: "table", label: t("components.chart.table") }]} />
      </div>
      {mode === "table" ? (
        <div className="tw max-h-60 overflow-auto">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("components.chart.time")}</th>
                <th scope="col" className="text-right">
                  {chartLabel}
                </th>
              </tr>
            </thead>
            <tbody>
              {rowIndexes.map((i) => (
                <tr key={i}>
                  <td className="mono whitespace-nowrap">{stamp(tStart + i * step)}</td>
                  <td className="mono text-right tabular-nums">{Number.isNaN(slice[i]!) ? "-" : unit(slice[i]!)}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <div style={{ height: baseY + 22, touchAction: "pan-y", position: "relative" }}>
          <svg
            width={w}
            height={baseY + 22}
            tabIndex={0}
            onKeyDown={onKeyDown}
            onDoubleClick={() => {
              setWin(null);
              setHover(null);
            }}
            role="img"
            aria-label={t("components.chart.ariaArea", { label: chartLabel })}
          >
            <defs>
              <linearGradient id={id} x1="0" x2="0" y1="0" y2="1">
                <stop offset="0" stopColor={color} stopOpacity="0.28" />
                <stop offset="1" stopColor={color} stopOpacity="0" />
              </linearGradient>
            </defs>
            {compact ? (
              [0.25, 0.5, 0.75].map((f) => (
                <line key={f} x1={padL} x2={padL + cw} y1={topPad + h * f} y2={topPad + h * f} stroke="var(--line)" />
              ))
            ) : (
              <>
                {[0.5, 1].map((f) => {
                  const gv = lo + (hi - lo) * f;
                  return (
                    <g key={f}>
                      <line x1={padL} x2={padL + cw} y1={y(gv)} y2={y(gv)} stroke="var(--line)" />
                      <text x={padL - 8} y={y(gv) + 4} textAnchor="end" className="lbl">
                        {unit(gv)}
                      </text>
                    </g>
                  );
                })}
                <text x={padL - 8} y={baseY + 4} textAnchor="end" className="lbl">
                  {unit(lo)}
                </text>
              </>
            )}
            {bandStart !== undefined && bandStart < n && (
              <rect x={x(Math.max(0, bandStart))} y={topPad} width={Math.max(0, padL + cw - x(Math.max(0, bandStart)))} height={h} fill="color-mix(in srgb, var(--red) 6%, transparent)" />
            )}
            {shownMarkers.map((m) => (
              <g key={m.label}>
                <line x1={x(m.i)} x2={x(m.i)} y1={topPad} y2={baseY} stroke="var(--line-3)" strokeDasharray="3 3" />
                <circle cx={x(m.i)} cy={topPad} r="3" fill="var(--text-2)" />
              </g>
            ))}
            {shownMarkers.map((m) => {
              const side = labelled.get(m.label);
              return (
                side && (
                  <text key={m.label} x={side === "end" ? x(m.i) - 6 : x(m.i) + 6} y={topPad + 9} textAnchor={side} className="lbl ko" style={{ fill: "var(--text-2)" }}>
                    {m.label}
                  </text>
                )
              );
            })}
            {area && <path d={area} transform={`translate(0 ${topPad})`} fill={`url(#${id})`} />}
            {line && <path d={line} transform={`translate(0 ${topPad})`} fill="none" stroke={color} strokeWidth="2" strokeLinejoin="round" />}
            {firstReal >= 0 && firstReal === lastReal && <circle cx={x(firstReal)} cy={y(slice[firstReal]!)} r="3.5" fill={color} />}
            <line x1={padL} x2={padL + cw} y1={baseY} y2={baseY} stroke="var(--line-2)" />
            <g className="axis">
              <text x={padL} y={baseY + 16}>{stamp(tStart)}</text>
              {!showMast && (
                <text x={padL + cw} y={baseY + 16} textAnchor="end">{atNow ? t("components.chart.now") : stamp(tEnd)}</text>
              )}
            </g>
            {showMast && status && (
              <g transform={`translate(${padL + cw} 0)`} pointerEvents="none">
                <line x1={0} x2={0} y1={6} y2={baseY} stroke="var(--text-3)" strokeWidth="1.2" />
                <g transform={`translate(-1.2 1) scale(${compact ? 1.15 : 1.35})`}>
                  <g className="pn-flag-rot" transform={`rotate(${angle[status]} 1.2 1.6)`}>
                    <path className={status !== "up" ? "pn-wave" : undefined} d="M1.2 1.2Q6.7 0.2 12.5 3.9Q6.7 7.4 1.2 7.9Z" fill={statusColor[status]} />
                  </g>
                </g>
                <text x={0} y={baseY + 16} textAnchor="middle" className="lbl" style={{ fill: "var(--text)", fontWeight: 500 }}>
                  {t("components.chart.now")}
                </text>
              </g>
            )}
            {drag && Math.abs(drag[1] - drag[0]) > 0 && (
              <rect
                x={x(Math.min(...drag))}
                y={topPad}
                width={Math.abs(x(drag[1]) - x(drag[0]))}
                height={h}
                fill="color-mix(in oklab, var(--text) 7%, transparent)"
                stroke="var(--text-3)"
                strokeDasharray="3 3"
                pointerEvents="none"
              />
            )}
            {cur !== null && (
              <g pointerEvents="none">
                <line x1={x(cur)} x2={x(cur)} y1={topPad} y2={baseY} stroke="var(--text-2)" />
                {!Number.isNaN(hv) && <circle cx={x(cur)} cy={y(hv)} r="4" fill={color} stroke="var(--raise)" strokeWidth="2" />}
              </g>
            )}
            <rect
              x={padL}
              y={topPad}
              width={cw}
              height={h}
              fill="transparent"
              style={{ cursor: "crosshair", touchAction: "pan-y" }}
              onPointerMove={onMove}
              onPointerDown={onDown}
              onPointerUp={onUp}
              onPointerCancel={() => setDrag(null)}
              onPointerLeave={onLeave}
            />
          </svg>
          {cur !== null && (
            <div className="tip" style={{ left: clamp(x(cur) + 12, 0, Math.max(0, w - 180)), top: topPad + 4, minWidth: 150 }}>
              <div className="tip-h">{stamp(tStart + cur * step)}</div>
              <div className="tip-r">
                <span className="key" style={{ background: color }} />
                <span className="dim">{chartLabel}</span>
                <b>{Number.isNaN(hv) ? t("components.chart.noData") : unit(hv)}</b>
              </div>
              {shownMarkers
                .filter((m) => Math.abs(m.i - cur) <= 1)
                .map((m) => (
                  <div className="tip-r" key={m.label}>
                    <span className="key" style={{ background: "var(--text-2)", borderRadius: 99 }} />
                    <span>{m.label}</span>
                  </div>
                ))}
            </div>
          )}
        </div>
      )}
    </div>
  );
}

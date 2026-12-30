import { IconZoomReset } from "@tabler/icons-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { angle, Seg, statusColor, type Status } from "@/components/pennant/kit";
import { clamp, extent, linePath, niceCeil, placeLabels, stamp, timeTicks } from "@/components/pennant/lib";
import { useClock } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import { useWidth } from "@/components/pennant/useWidth";
import { sampleRows } from "@/components/charts/helpers";

export type Series = { id: string; name: string; values: number[]; color?: string };
export type Mark = { min: number; label: string };

/** Dozens of series on one axis. Coloured series are the ones that matter; the rest are context in grey.
 *  Drag across to zoom, double-click to reset, hover or use arrow keys to scrub, or switch to Table view. */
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
  status,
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
  /** When provided, the signature mast at "now" flies this status pennant. */
  status?: Status;
}) {
  const [ref, w] = useWidth<HTMLDivElement>(800);
  const clock = useClock();
  const { t } = useTranslate();
  const full = series[0]?.values.length ?? 0;
  const key = `${t0}:${step}:${full}`;
  const [zoom, setZoom] = useState<{ key: string; w: [number, number] } | null>(null);
  const win = zoom && zoom.key === key ? zoom.w : null;
  const setWin = (next: [number, number] | null) => setZoom(next ? { key, w: next } : null);
  useEffect(() => {
    if (zoom && zoom.key !== key) setZoom(null);
  }, [key, zoom]);

  const [drag, setDrag] = useState<[number, number] | null>(null);
  const draggedRef = useRef(false);
  const [hover, setHover] = useState<number | null>(null);
  const [mode, setMode] = useState<"chart" | "table">("chart");

  const [a, b] = win ?? [0, Math.max(0, full - 1)];
  const n = Math.max(0, b - a + 1);
  const atNow = full > 0 && b === full - 1;
  const showMast = Boolean(status) && atNow;

  const sliced = useMemo(() => series.map((s) => ({ ...s, values: s.values.slice(a, b + 1) })), [series, a, b]);
  const hi = useMemo(() => {
    const values = series.flatMap((s) => s.values.filter(Number.isFinite));
    const [, top] = extent(values, 0.08);
    return niceCeil(values.some((v) => v > 0) ? top : 4);
  }, [series]);
  const lo = 0;
  const padL = Math.max(52, ...[0, 0.25, 0.5, 0.75, 1].map((f) => 12 + unit(hi * f).length * 7));
  const mastPad = showMast ? 34 : 0;
  const cw = Math.max(100, w - padL - mastPad);
  const topPad = showMast ? 16 : 6;
  const x = (i: number) => padL + (i / Math.max(1, n - 1)) * cw;
  const tStart = t0 + a * step;
  const tEnd = t0 + b * step;
  const xm = (min: number) => x((min - tStart) / step);
  const y = (v: number) => topPad + h - ((v - lo) / (hi - lo)) * h;
  const grid = [0.25, 0.5, 0.75, 1].map((f) => lo + (hi - lo) * f);
  const tt = timeTicks(tStart, tEnd, cw);
  const ticks = tt.ticks.filter((m) => padL + cw - xm(m) > 48 && xm(m) - padL > 20);
  const shownMarks = marks.filter((m) => m.min >= tStart && m.min <= tEnd);
  const labelled = cw >= 440 ? placeLabels(shownMarks.map((m) => ({ x: xm(m.min), label: m.label })), padL + cw - (showMast ? 28 : 0), padL) : new Map<string, "start" | "end">();

  const ext = hover === null && clock?.t != null ? Math.round((clock.t - tStart) / step) : null;
  const raw = hover ?? ext;
  const cur = raw !== null && raw >= 0 && raw < n ? raw : null;

  const nearest = (i: number, py: number) => {
    let best: Series | null = null;
    let d = Infinity;
    for (const s of sliced) {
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
    return { i: clamp(Math.round(((e.clientX - r.left - padL) / cw) * Math.max(1, n - 1)), 0, Math.max(0, n - 1)), py: e.clientY - r.top };
  };
  const move = (e: React.PointerEvent<SVGSVGElement>) => {
    if (n === 0) return;
    const { i, py } = at(e);
    setHover(i);
    clock?.set(tStart + i * step);
    if (drag) setDrag([drag[0], i]);
    else onFocus(nearest(i, py)?.id ?? null);
  };
  const down = (e: React.PointerEvent<SVGSVGElement>) => {
    if (n < 4) return;
    if (e.pointerType === "mouse" && e.button !== 0) return;
    e.preventDefault();
    if (e.pointerType === "mouse") e.currentTarget.setPointerCapture(e.pointerId);
    draggedRef.current = false;
    const { i } = at(e);
    setHover(i);
    setDrag([i, i]);
  };
  const up = () => {
    if (drag && Math.abs(drag[1] - drag[0]) >= 3) {
      draggedRef.current = true;
      setWin([a + Math.min(...drag), a + Math.max(...drag)]);
      setHover(null);
      onFocus(null);
    }
    setDrag(null);
  };
  const leave = () => {
    setHover(null);
    setDrag(null);
    onFocus(null);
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
      onFocus(null);
    }
  };

  const singlePoint = (vals: number[]) => {
    let idx = -1;
    for (let i = 0; i < vals.length; i++) {
      if (Number.isFinite(vals[i]!)) {
        if (idx !== -1) return -1;
        idx = i;
      }
    }
    return idx;
  };
  const paths = useMemo(() => new Map(sliced.map((s) => [s.id, {
    d: linePath(s.values, cw, h, lo, hi, padL), point: singlePoint(s.values),
  }])), [sliced, cw, h, hi, padL]);
  const back = sliced.filter((s) => !s.color && s.id !== focus);
  const front = sliced.filter((s) => s.color && s.id !== focus);
  const f = sliced.find((s) => s.id === focus);
  const shownAt = cur !== null ? sliced.filter((s) => !Number.isNaN(s.values[cur]!)).sort((p, q) => q.values[cur]! - p.values[cur]!) : [];
  const tableSeries = sliced.slice(0, 6);
  const rowIndexes = sampleRows(n, 24);
  const baseY = topPad + h;

  return (
    <div ref={ref} className="chart" style={{ position: "relative" }}>
      <div className="chart-bar">
        {mode === "chart" && win ? (
          <button type="button" className="btn sm" onClick={() => { setWin(null); setHover(null); }} title={t("components.chart.resetHint")}>
            <IconZoomReset size={13} />
            {stamp(tStart)} {t("components.chart.to")} {stamp(tEnd)}
          </button>
        ) : mode === "chart" && full >= 4 ? (
          <span className="sub lc-hint">{t("daily.dragZoom")}</span>
        ) : (
          <span />
        )}
        <Seg size="sm" label={t("daily.display")} value={mode} onChange={setMode} items={[{ value: "chart", label: t("daily.chartLabel") }, { value: "table", label: t("daily.table") }]} />
      </div>
      {mode === "table" ? (
        <div className="tw max-h-72 overflow-auto">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("components.chart.time")}</th>
                {tableSeries.map((s) => (
                  <th key={s.id} scope="col" className="text-right">
                    {s.name}
                  </th>
                ))}
              </tr>
            </thead>
            <tbody>
              {rowIndexes.map((i) => (
                <tr key={i}>
                  <td className="mono whitespace-nowrap">{stamp(tStart + i * step)}</td>
                  {tableSeries.map((s) => {
                    const v = s.values[i]!;
                    return (
                      <td key={s.id} className="mono text-right tabular-nums">
                        {Number.isNaN(v) ? "-" : unit(v)}
                      </td>
                    );
                  })}
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      ) : (
        <>
          <svg
            width={w}
            height={baseY + 26}
            tabIndex={0}
            onKeyDown={onKeyDown}
            onPointerMove={move}
            onPointerDown={down}
            onPointerUp={up}
            onPointerCancel={() => setDrag(null)}
            onPointerLeave={leave}
            onDoubleClick={() => {
              setWin(null);
              setHover(null);
            }}
            onClick={(e) => {
              if (draggedRef.current) {
                draggedRef.current = false;
                return;
              }
              const { i, py } = at(e);
              const s = nearest(i, py);
              if (s && onPick) onPick(s.id);
            }}
            style={{ display: "block", touchAction: "pan-y", cursor: "crosshair" }}
            role="img"
            aria-label={t("components.chart.ariaSeries", { count: series.length })}
          >
            {shadeFrom !== undefined && shadeFrom <= tEnd && (
              <rect x={Math.max(padL, xm(Math.max(tStart, shadeFrom)))} y={topPad} width={Math.max(0, padL + cw - Math.max(padL, xm(Math.max(tStart, shadeFrom))))} height={h} fill="color-mix(in srgb, var(--red) 6%, transparent)" />
            )}
            {grid.map((g) => (
              <g key={g}>
                <line x1={padL} x2={padL + cw} y1={y(g)} y2={y(g)} stroke="var(--line)" />
                <text x={padL - 8} y={y(g) + 4} textAnchor="end" className="lbl">
                  {unit(g)}
                </text>
              </g>
            ))}
            <line x1={padL} x2={padL + cw} y1={baseY} y2={baseY} stroke="var(--line-2)" />
            <text x={padL - 8} y={baseY + 4} textAnchor="end" className="lbl">
              {unit(0)}
            </text>
            {shownMarks.map((m) => (
              <g key={m.label}>
                <line x1={xm(m.min)} x2={xm(m.min)} y1={topPad} y2={baseY} stroke="var(--line-3)" strokeDasharray="3 3" />
                <circle cx={xm(m.min)} cy={topPad} r="3" fill="var(--text-2)" />
              </g>
            ))}
            {shownMarks.map((m) => {
              const side = labelled.get(m.label);
              return (
                side && (
                  <text key={m.label} x={side === "end" ? xm(m.min) - 8 : xm(m.min) + 8} y={topPad + 5} textAnchor={side} className="lbl ko" style={{ fill: "var(--text-2)" }}>
                    {m.label}
                  </text>
                )
              );
            })}
            {back.map((s) => {
              const { d, point: pi } = paths.get(s.id)!;
              return (
                <g key={s.id}>
                  <path d={d} transform={`translate(0 ${topPad})`} fill="none" stroke="var(--text-3)" strokeWidth="1.15" opacity={focus ? 0.2 : 0.42} />
                  {pi >= 0 && <circle cx={x(pi)} cy={y(s.values[pi]!)} r="3.2" fill="var(--text-3)" opacity={focus ? 0.2 : 0.55} />}
                </g>
              );
            })}
            {front.map((s) => {
              const { d, point: pi } = paths.get(s.id)!;
              return (
                <g key={s.id}>
                  <path d={d} transform={`translate(0 ${topPad})`} fill="none" stroke={s.color} strokeWidth="1.8" strokeLinejoin="round" opacity={focus ? 0.45 : 1} />
                  {pi >= 0 && <circle cx={x(pi)} cy={y(s.values[pi]!)} r="3.2" fill={s.color} opacity={focus ? 0.45 : 1} />}
                </g>
              );
            })}
            {f && (() => {
              const { d, point: pi } = paths.get(f.id)!;
              return (
                <g>
                  <path d={d} transform={`translate(0 ${topPad})`} fill="none" stroke={f.color ?? "var(--text)"} strokeWidth="2.6" strokeLinejoin="round" />
                  {pi >= 0 && <circle cx={x(pi)} cy={y(f.values[pi]!)} r="4" fill={f.color ?? "var(--text)"} />}
                </g>
              );
            })()}
            <g className="axis">
              {ticks.map((m) => (
                <text key={m} x={xm(m)} y={baseY + 18} textAnchor="middle">
                  {tt.label(m)}
                </text>
              ))}
              {!showMast && (
                <text x={padL + cw} y={baseY + 18} textAnchor="end" style={{ fill: "var(--text)", fontWeight: 500 }}>
                  {atNow ? t("components.chart.now") : stamp(tEnd)}
                </text>
              )}
            </g>
            {showMast && status && (
              <g transform={`translate(${padL + cw} 0)`} pointerEvents="none">
                <line x1={0} x2={0} y1={8} y2={baseY} stroke="var(--text-3)" strokeWidth="1.2" />
                <g transform="translate(-1.2 2) scale(1.4)">
                  <g className="pn-flag-rot" transform={`rotate(${angle[status]} 1.2 1.6)`}>
                    <path className={status !== "up" ? "pn-wave" : undefined} d="M1.2 1.2Q6.7 0.2 12.5 3.9Q6.7 7.4 1.2 7.9Z" fill={statusColor[status]} />
                  </g>
                </g>
                <text x={0} y={baseY + 18} textAnchor="middle" className="lbl" style={{ fill: "var(--text)", fontWeight: 500 }}>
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
                {f && !Number.isNaN(f.values[cur]!) && <circle cx={x(cur)} cy={y(f.values[cur]!)} r="4" fill={f.color ?? "var(--text)"} stroke="var(--raise)" strokeWidth="2" />}
              </g>
            )}
          </svg>
          {cur !== null && (
            <div className="tip" style={{ left: x(cur) + 250 > w ? Math.max(0, x(cur) - 250) : x(cur) + 14, top: topPad + 36, minWidth: 230 }}>
              <div className="tip-h">{stamp(tStart + cur * step)}</div>
              {shownMarks
                .filter((m) => Math.abs(m.min - (tStart + cur * step)) <= Math.max(step, 2))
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
                  <b>{Number.isNaN(f.values[cur]!) ? t("components.chart.noData") : unit(f.values[cur]!)}</b>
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
                    <b>{unit(s.values[cur]!)}</b>
                  </div>
                ))}
            </div>
          )}
        </>
      )}
    </div>
  );
}

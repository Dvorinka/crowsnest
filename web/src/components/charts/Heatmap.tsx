import { useLayoutEffect, useRef, useState } from "react";
import { clamp, hm, seq } from "@/components/pennant/lib";
import { Pennant, Seg, type Status } from "@/components/pennant/kit";
import { useClock } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import { useWidth } from "@/components/pennant/useWidth";
import { nearestIndex, sampleRows } from "@/components/charts/helpers";

export type HeatRow = { id: string; name: string; sub: string; status: Status; values: number[]; now: string };

/** Many series as rows of colour: one row per host, one cell per interval. Hover reads a cell, click opens the row.
 *  Arrow keys move the cursor, Enter opens the row, Table view lists every value. */
export function Heatmap({ rows, t0, step, max, unit, onRow, metric }: { rows: HeatRow[]; t0: number; step: number; max: number; unit: (v: number) => string; onRow: (id: string) => void; metric: string }) {
  const [ref, w] = useWidth<HTMLDivElement>(700);
  const clock = useClock();
  const { t } = useTranslate();
  const [cursor, setHover] = useState<{ r: number; c: number } | null>(null);
  const [keyboard, setKeyboard] = useState(false);
  const [mode, setMode] = useState<"chart" | "table">("chart");
  const cols = rows[0]?.values.length ?? 0;
  const hover = cursor && cursor.r < rows.length && cursor.c < cols ? cursor : null;
  const rh = 26;
  const gap = 2;
  const cw = w / cols;
  const H = rows.length * rh;
  const canvas = useRef<HTMLCanvasElement>(null);
  useLayoutEffect(() => {
    const el = canvas.current;
    const ctx = el?.getContext("2d");
    if (!el || !ctx || !cols || !w) return;
    const ratio = window.devicePixelRatio || 1;
    el.width = w * ratio;
    el.height = H * ratio;
    ctx.scale(ratio, ratio);
    rows.forEach((row, r) => row.values.forEach((value, c) => {
      if (!Number.isFinite(value)) return;
      ctx.fillStyle = seq(value / max);
      ctx.beginPath();
      ctx.roundRect(c * cw + 0.5, r * rh + gap / 2, Math.max(1, cw - 1), rh - gap, Math.min(3, cw / 3));
      ctx.fill();
    }));
  }, [rows, w, H, cols, cw, max, mode]);
  const tickEvery = cw * (60 / step) >= 60 ? 60 : 120;
  const ticks: number[] = [];
  // no tick close enough to collide with "now" at the right edge
  for (let m = Math.ceil(t0 / tickEvery) * tickEvery; m < t0 + cols * step; m += tickEvery) if (w - ((m - t0) / step) * cw > 44) ticks.push(m);

  // Shared clock: when another chart on the page sets the hover time, light this column too.
  const clockCol = hover === null && clock?.t != null ? nearestIndex(clock.t, t0, step, cols) : null;
  const activeCol = hover?.c ?? clockCol;

  const move = (e: React.PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    setKeyboard(false);
    const c = clamp(Math.floor((e.clientX - r.left) / cw), 0, cols - 1);
    setHover({ r: clamp(Math.floor((e.clientY - r.top) / rh), 0, rows.length - 1), c });
    clock?.set(t0 + c * step);
  };
  const hv = hover ? rows[hover.r]!.values[hover.c]! : NaN;
  const key = (e: React.KeyboardEvent<SVGSVGElement>) => {
    if (!rows.length || !cols || !["ArrowLeft", "ArrowRight", "ArrowUp", "ArrowDown", "Home", "End", "Enter", " "].includes(e.key)) return;
    e.preventDefault();
    setKeyboard(true);
    const current = hover ?? { r: 0, c: 0 };
    let { r, c } = current;
    if (e.key === "Enter" || e.key === " ") {
      onRow(rows[r]!.id);
      return;
    }
    if (e.key === "ArrowLeft") c -= 1;
    if (e.key === "ArrowRight") c += 1;
    if (e.key === "ArrowUp") r -= 1;
    if (e.key === "ArrowDown") r += 1;
    if (e.key === "Home") c = 0;
    if (e.key === "End") c = cols - 1;
    const next = { r: clamp(r, 0, rows.length - 1), c: clamp(c, 0, cols - 1) };
    setHover(next);
    clock?.set(t0 + next.c * step);
  };
  const focus = () => {
    setKeyboard(true);
    setHover((current) => current ?? { r: 0, c: 0 });
  };
  const blur = () => {
    setKeyboard(false);
    setHover(null);
    clock?.set(null);
  };

  const colIndexes = sampleRows(cols, 24);

  return (
    <>
      <div className="chart-bar" style={{ justifyContent: "flex-end" }}>
        <Seg size="sm" label={t("daily.display")} value={mode} onChange={setMode} items={[{ value: "chart", label: t("daily.chartLabel") }, { value: "table", label: t("daily.table") }]} />
      </div>
    <div className="heat" style={{ gridTemplateColumns: mode === "table" ? "minmax(0,1fr)" : undefined }}>
      {mode === "chart" && (
        <div className="heat-labels">
          {rows.map((r, i) => (
            <button key={r.id} type="button" tabIndex={0} aria-label={t("components.chart.ariaHeatRow", { name: r.name, sub: r.sub, status: t(`components.status.${r.status}`) })} className="heat-label" data-on={hover?.r === i || undefined} style={{ height: rh }} onClick={() => onRow(r.id)} onFocus={() => setHover({ r: i, c: 0 })} onBlur={() => setHover(null)} onPointerEnter={() => setHover((h) => (h ? { ...h, r: i } : null))}>
              <Pennant status={r.status} size={13} />
              <b>{r.name}</b>
              <span className="sub">{r.sub}</span>
            </button>
          ))}
        </div>
      )}
      <div ref={ref} style={{ position: "relative", minWidth: 0 }}>
        {mode === "table" ? (
          <div className="tw max-h-72 overflow-auto">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("components.chart.host")}</th>
                  {colIndexes.map((c) => (
                    <th key={c} scope="col" className="text-right">
                      {hm(t0 + c * step)}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((r) => (
                  <tr key={r.id}>
                    <th scope="row" style={{ fontWeight: 500 }}>
                      <button type="button" className="t-cell-btn" onClick={() => onRow(r.id)}>
                        <Pennant status={r.status} size={12} />
                        {r.name}
                      </button>
                    </th>
                    {colIndexes.map((c) => {
                      const v = r.values[c]!;
                      return (
                        <td key={c} className="mono text-right tabular-nums">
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
            <canvas ref={canvas} aria-hidden="true" style={{ position: "absolute", inset: 0, width: w, height: H, pointerEvents: "none", background: "repeating-linear-gradient(45deg, var(--raise-2) 0 3px, var(--line-3) 3px 5px)" }} />
            <svg width={w} height={H + 22} onPointerMove={move} onPointerLeave={() => { setHover(null); clock?.set(null); }} onClick={() => hover && onRow(rows[hover.r]!.id)} style={{ cursor: "pointer", display: "block", position: "relative" }} role="group" aria-label={t("components.chart.ariaHeat", { metric, count: rows.length })} tabIndex={0} onKeyDown={key} onFocus={focus} onBlur={blur}>
              {hover && (
                <rect x={0} y={hover.r * rh} width={w} height={rh} fill="none" stroke="color-mix(in srgb, var(--text) 35%, transparent)" rx="4" pointerEvents="none" />
              )}
              {activeCol !== null && (
                <rect x={activeCol * cw} y={0} width={cw} height={H} fill="color-mix(in srgb, var(--text) 8%, transparent)" pointerEvents="none" />
              )}
              <g className="axis">
                {ticks.map((m) => (
                  <text key={m} x={((m - t0) / step) * cw} y={H + 16} textAnchor="middle">
                    {hm(m)}
                  </text>
                ))}
                <text x={w} y={H + 16} textAnchor="end" style={{ fill: "var(--text)" }}>
                  {t("components.chart.now")}
                </text>
              </g>
            </svg>
            <span className="sr-only" role="status" aria-live="polite">
              {keyboard && hover ? t("components.chart.ariaHeatCell", { name: rows[hover.r]!.name, time: hm(t0 + hover.c * step), value: Number.isNaN(hv) ? t("components.chart.noData") : unit(hv) }) : ""}
            </span>
            {hover && (
              <div className="tip" style={{ left: clamp(hover.c * cw + 14, 0, Math.max(0, w - 200)), top: Math.min(hover.r * rh + rh + 6, H - 60), minWidth: 170 }}>
                <div className="tip-h">{hm(t0 + hover.c * step)}</div>
                <div className="tip-r">
                  <Pennant status={rows[hover.r]!.status} size={12} />
                  <span>{rows[hover.r]!.name}</span>
                  <b>{Number.isNaN(hv) ? t("components.chart.noData") : unit(hv)}</b>
                </div>
                <div className="sub" style={{ marginTop: 4 }}>{t("components.chart.clickDetails", { metric })}</div>
              </div>
            )}
          </>
        )}
      </div>
      {mode === "chart" && (
        <div className="heat-now" aria-hidden="true">
          {rows.map((r, i) => (
            <span key={r.id} style={{ height: rh }} data-on={hover?.r === i || undefined} className={r.status === "down" ? "down" : r.status === "warn" ? "warn" : undefined}>
              {r.now}
            </span>
          ))}
        </div>
      )}
    </div>
    </>
  );
}

/** Legend for the sequential scale. */
export function HeatLegend({ max, unit }: { max: number; unit: (v: number) => string }) {
  const { t } = useTranslate();
  return (
    <div style={{ display: "flex", alignItems: "center", gap: 8 }} className="sub">
      <span>{unit(0)}</span>
      <span style={{ width: 120, height: 8, borderRadius: 4, background: `linear-gradient(90deg, ${[0, 0.33, 0.66, 1].map(seq).join(",")})` }} />
      <span>{unit(max)}</span>
      <span style={{ width: 14, height: 8, borderRadius: 2, marginLeft: 8, background: "repeating-linear-gradient(45deg, var(--raise-2) 0 3px, var(--line-3) 3px 5px)" }} />
      <span>{t("components.chart.noData")}</span>
    </div>
  );
}

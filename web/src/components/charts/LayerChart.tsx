import { IconZoomReset } from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { clamp, placeLabels, stamp, timeTicks } from "@/components/pennant/lib";
import { useClock } from "@/components/pennant/state";
import { Pennant, Seg, angle, statusColor, type Status } from "@/components/pennant/kit";
import { useWidth } from "@/components/pennant/useWidth";
import { sampleRows, compactLabel, incidentLabelPlacement } from "@/components/charts/helpers";
import { useTranslate } from "@/lib/i18n";

export type Lane = {
  key: string;
  name: string;
  metric: string;
  values: number[];
  base: number;
  spread: number;
  onset: number;
  sev: Status;
  unit: (v: number) => string;
  figure: string;
  delta: string;
  lowerIsWorse?: boolean;
};

/** Display transform: distance from the baseline in spreads, log-compressed. Tooltips show raw values. */
const tf = (l: Lane, v: number) => Math.sign(v - l.base) * Math.log1p(Math.abs(v - l.base) / l.spread);

const sevColor = { up: "var(--green)", warn: "var(--amber)", down: "var(--red)", off: "var(--text-3)" } as const;
const ordinalKeys = ["first", "second", "third", "fourth", "fifth", "sixth"];

/** `min` is minutes since today's midnight, like `t0`. */
export type Marker = { min: number; label: string };

/** Every layer on one clock. Green inside its normal range, coloured once it leaves it.
 *  Drag across the plot to zoom, double-click to reset. Arrow keys scrub, Table view lists values.
 *  The mast at "now" flies the current status. */
export function LayerChart({
  lanes,
  t0,
  step,
  markers = [],
  incidentAt,
  incidentLabel,
  incidentTitle,
  laneH = 74,
  labelW = 232,
  ranks = false,
  status = "warn",
}: {
  lanes: Lane[];
  t0: number;
  step: number;
  markers?: Marker[];
  /** Minute the incident opened. */
  incidentAt?: number;
  incidentLabel?: string;
  /** Full incident text shown on hover when incidentLabel is shortened. */
  incidentTitle?: string;
  laneH?: number;
  labelW?: number;
  ranks?: boolean;
  /** What the pennant on the mast at "now" flies. */
  status?: Status;
}) {
  const { t } = useTranslate();
  const [box, w] = useWidth<HTMLDivElement>(900);
  const clock = useClock();
  const full = lanes[0]!.values.length;
  // the zoom window belongs to the data it was drawn on; a new range or series makes it stale at once
  const key = `${t0}:${step}:${full}`;
  const [zoom, setZoom] = useState<{ key: string; w: [number, number] } | null>(null);
  const win = zoom && zoom.key === key ? zoom.w : null;
  const setWin = (w: [number, number] | null) => setZoom(w ? { key, w } : null);
  useEffect(() => {
    if (zoom && zoom.key !== key) setZoom(null);
  }, [key, zoom]);
  const [drag, setDrag] = useState<[number, number] | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const [mode, setMode] = useState<"chart" | "table">("chart");

  const [a, b] = win ?? [0, full - 1];
  const n = b - a + 1;
  const atNow = b === full - 1;
  const top = incidentLabel ? 48 : 30;
  const axisH = 26;
  const mastPad = atNow ? 40 : 12;
  const cw = Math.max(160, w - mastPad);
  const H = top + lanes.length * laneH + axisH;
  const x = (i: number) => (i / (n - 1)) * cw;
  const T = (i: number) => t0 + (a + i) * step;
  const iOf = (min: number) => (min - t0) / step - a;
  const order = [...lanes].sort((p, q) => p.onset - q.onset).map((l) => l.key);

  // display values and per-lane scale, fixed over the whole series so zooming keeps the shape honest
  const scaled = lanes.map((l) => {
    const all = l.values.map((v) => tf(l, v));
    return { all, lo: Math.min(...all, -1.5) - 0.15, hi: Math.max(...all, 1.5) + 0.15 };
  });
  const pad = 9;
  const ih = laneH - pad * 2;
  const yOf = (li: number, v: number) => top + li * laneH + pad + ih - ((v - scaled[li]!.lo) / (scaled[li]!.hi - scaled[li]!.lo)) * ih;

  // ticks: the smallest round interval that leaves 72 px between labels; none crowding "now"
  const tt = timeTicks(T(0), T(n - 1), cw);
  const ticks = tt.ticks.filter((m) => !(atNow && cw - x(iOf(m)) < 34));
  const tickLabel = tt.label;

  // markers inside the window; labels only where they fit (the newest wins)
  const shownMarkers = markers.map((m) => ({ ...m, i: iOf(m.min) })).filter((m) => m.i >= 0 && m.i <= n - 1);
  const labelled = cw >= 440 ? placeLabels(shownMarkers.map((m) => ({ x: x(m.i), label: m.label })), atNow ? cw - 24 : cw) : new Map<string, "start" | "end">();
  const inc = incidentAt !== undefined ? iOf(incidentAt) : undefined;
  const incidentDisplay = incidentLabel ? compactLabel(incidentLabel, Math.max(12, Math.floor((cw - 24) / 6.2))) : "";
  const incidentPlace = incidentDisplay && inc !== undefined && inc >= 0 ? incidentLabelPlacement(x(inc), incidentDisplay, cw) : null;

  // hover from this chart, or from elsewhere on the page through the shared clock
  const ext = hover === null && clock?.t != null ? Math.round(iOf(clock.t)) : null;
  // hover indexes the window; after a zoom an old index can point past it, so check the range
  const raw = hover ?? ext;
  const cur = raw !== null && raw >= 0 && raw <= n - 1 ? raw : null;

  const toI = (e: React.PointerEvent<SVGRectElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    return clamp(Math.round(((e.clientX - r.left) / r.width) * (n - 1)), 0, n - 1);
  };
  const onMove = (e: React.PointerEvent<SVGRectElement>) => {
    const i = toI(e);
    setHover(i);
    clock?.set(T(i));
    if (drag) setDrag([drag[0], i]);
  };
  const onDown = (e: React.PointerEvent<SVGRectElement>) => {
    if (e.pointerType === "mouse" && e.button !== 0) return;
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
  const leave = () => {
    setHover(null);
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
      clock?.set(null);
    }
  };

  const rowIndexes = sampleRows(n, 24);

  return (
    <div className="chart lc" style={{ display: "grid", gridTemplateColumns: `var(--lw, ${labelW}px) minmax(0,1fr)` }}>
      <div style={{ paddingTop: top, position: "relative" }}>
        <div className="lc-zoom" style={{ top: Math.max(2, top - 32) }}>
          {mode === "chart" && win ? (
            <button type="button" className="btn sm" onClick={() => { setWin(null); setHover(null); }} title={t("components.chart.resetHint")}>
              <IconZoomReset size={14} />
              {stamp(T(0))} {t("components.chart.to")} {stamp(T(n - 1))}
            </button>
          ) : mode === "chart" ? (
            <span className="sub lc-hint">{t("components.chart.dragZoom")}</span>
          ) : (
            <span />
          )}
        </div>
        {lanes.map((l) => {
          const rank = order.indexOf(l.key);
          return (
            <div key={l.key} className="lc-lane" style={{ height: laneH }}>
              <div style={{ display: "flex", alignItems: "center", gap: 8, fontSize: 12.5, color: "var(--text-3)" }}>
                {l.name}
                {ranks && (
                  <span className="tag" style={rank === 0 ? { color: "var(--red)", borderColor: "var(--danger-border)", background: "var(--red-wash)" } : undefined}>
                    {t(`components.chart.ordinal.${ordinalKeys[rank] ?? "first"}`)}
                  </span>
                )}
              </div>
              <div className="lc-fig">
                <Pennant status={l.sev} size={14} />
                {l.figure}
              </div>
              <div style={{ fontSize: 12, color: "var(--text-3)", whiteSpace: "nowrap", overflow: "hidden", textOverflow: "ellipsis" }}>{l.delta}</div>
            </div>
          );
        })}
      </div>
      <div ref={box} style={{ position: "relative" }}>
        <div className="chart-bar" style={{ justifyContent: "flex-end" }}>
          <Seg size="sm" label={t("components.chart.display")} value={mode} onChange={setMode} items={[{ value: "chart", label: t("components.chart.chart") }, { value: "table", label: t("components.chart.table") }]} />
        </div>
        {mode === "table" ? (
          <div className="tw max-h-72 overflow-auto">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("components.chart.time")}</th>
                  {lanes.map((l) => (
                    <th key={l.key} scope="col" className="text-right">
                      {l.metric}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rowIndexes.map((i) => (
                  <tr key={i}>
                    <td className="mono whitespace-nowrap">{stamp(T(i))}</td>
                    {lanes.map((l) => (
                      <td key={l.key} className="mono text-right tabular-nums">
                        {l.unit(l.values[a + i]!)}
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        ) : (
          <>
            <svg
              width={w}
              height={H}
              tabIndex={0}
              onKeyDown={onKeyDown}
              role="img"
              aria-label={t("components.chart.ariaLayer")}
              onDoubleClick={() => { setWin(null); setHover(null); }}
            >
              <defs>
                {lanes.map((l) => (
                  <linearGradient key={l.key} id={`lc-${l.key}`} x1="0" x2="0" y1="0" y2="1">
                    <stop offset="0" stopColor={sevColor[l.sev]} stopOpacity="0.32" />
                    <stop offset="1" stopColor={sevColor[l.sev]} stopOpacity="0" />
                  </linearGradient>
                ))}
                <linearGradient id="lc-green" x1="0" x2="0" y1="0" y2="1">
                  <stop offset="0" stopColor="var(--green)" stopOpacity="0.14" />
                  <stop offset="1" stopColor="var(--green)" stopOpacity="0" />
                </linearGradient>
              </defs>

              {inc !== undefined && inc <= n - 1 && (
                <g>
                  <rect x={x(Math.max(0, inc))} y={top} width={cw - x(Math.max(0, inc))} height={lanes.length * laneH} fill="color-mix(in srgb, var(--red) 6%, transparent)" />
                  {inc >= 0 && <line x1={x(inc)} x2={x(inc)} y1={incidentLabel ? 8 : top - 6} y2={top + lanes.length * laneH} stroke="color-mix(in srgb, var(--red) 50%, transparent)" strokeDasharray="2 3" />}
                  {incidentDisplay && inc >= 0 && incidentPlace && (
                    <text x={incidentPlace.x} y={top - 28} textAnchor={incidentPlace.anchor} className="lbl ko" style={{ fill: "var(--red)", fontWeight: 500 }}>
                      <title>{incidentTitle ?? incidentDisplay}</title>
                      {incidentDisplay}
                    </text>
                  )}
                </g>
              )}

              {shownMarkers.map((m) => (
                <g key={m.label}>
                  <line x1={x(m.i)} x2={x(m.i)} y1={top - 6} y2={top + lanes.length * laneH} stroke="var(--line-3)" strokeDasharray="3 3" />
                  <circle cx={x(m.i)} cy={top - 10} r="3" fill="var(--text-2)" />
                </g>
              ))}
              {shownMarkers.map((m) => {
                const side = labelled.get(m.label);
                return (
                  side && (
                    <text key={m.label} x={side === "end" ? x(m.i) - 8 : x(m.i) + 8} y={top - 6} textAnchor={side} className="lbl ko" style={{ fill: "var(--text-2)" }}>
                      {m.label}
                    </text>
                  )
                );
              })}

              {lanes.map((l, li) => {
                const y0 = top + li * laneH;
                const t = scaled[li]!.all.slice(a, b + 1);
                const band = Math.log1p(1);
                const on = l.onset - a;
                const path = (i0: number, i1: number) =>
                  t
                    .slice(i0, i1 + 1)
                    .map((v, k) => `${k ? "L" : "M"}${x(i0 + k).toFixed(1)} ${yOf(li, v).toFixed(1)}`)
                    .join("");
                const area = (i0: number, i1: number) => `${path(i0, i1)}L${x(i1)} ${y0 + pad + ih}L${x(i0)} ${y0 + pad + ih}Z`;
                const g1 = clamp(on, 0, n - 1);
                const b0 = clamp(on, 0, n - 1);
                return (
                  <g key={l.key}>
                    <line x1={0} x2={w} y1={y0} y2={y0} stroke="var(--line)" />
                    <rect x={0} y={yOf(li, band)} width={cw} height={yOf(li, -band) - yOf(li, band)} fill="var(--green-band)" rx="3" />
                    {on > 0 && (
                      <>
                        <path d={area(0, g1)} fill="url(#lc-green)" />
                        <path d={path(0, g1)} fill="none" stroke="var(--green)" strokeWidth="1.6" strokeLinejoin="round" />
                      </>
                    )}
                    {on <= n - 1 && b0 < n - 1 && (
                      <>
                        <path d={area(b0, n - 1)} fill={`url(#lc-${l.key})`} />
                        <path d={path(b0, n - 1)} fill="none" stroke={sevColor[l.sev]} strokeWidth="2" strokeLinejoin="round" />
                      </>
                    )}
                    {on >= 0 && on <= n - 1 && <circle cx={x(on)} cy={yOf(li, t[on]!)} r="4" fill="var(--raise)" stroke={sevColor[l.sev]} strokeWidth="2" />}
                  </g>
                );
              })}
              <line x1={0} x2={w} y1={top + lanes.length * laneH} y2={top + lanes.length * laneH} stroke="var(--line)" />

              <g className="axis">
                {ticks.map((m) => (
                  <text key={m} x={x(iOf(m))} y={H - 8} textAnchor="middle">
                    {tickLabel(m)}
                  </text>
                ))}
              </g>

              {atNow && (
                <g transform={`translate(${cw} 0)`}>
                  <line x1={0} x2={0} y1={8} y2={top + lanes.length * laneH} stroke="var(--text-3)" strokeWidth="1.2" />
                  <g transform="translate(-1.2 4) scale(1.55)">
                    <g transform={`rotate(${angle[status]} 1.2 1.6)`}>
                      <path className="pn-wave" d="M1.2 1.2Q6.7 0.2 12.5 3.9Q6.7 7.4 1.2 7.9Z" fill={statusColor[status]} />
                    </g>
                  </g>
                  <text x={0} y={H - 8} textAnchor="middle" className="lbl" style={{ fill: "var(--text)", fontWeight: 500 }}>
                    {t("components.chart.now")}
                  </text>
                </g>
              )}

              {drag && Math.abs(drag[1] - drag[0]) > 0 && (
                <rect x={x(Math.min(...drag))} y={top} width={Math.abs(x(drag[1]) - x(drag[0]))} height={lanes.length * laneH} fill="color-mix(in srgb, var(--text) 6%, transparent)" stroke="var(--text-3)" strokeDasharray="3 3" />
              )}

              {cur !== null && (
                <g pointerEvents="none">
                  <line x1={x(cur)} x2={x(cur)} y1={top} y2={top + lanes.length * laneH} stroke="var(--text-2)" strokeWidth="1" />
                  {lanes.map((l, li) => (
                    <circle key={l.key} cx={x(cur)} cy={yOf(li, scaled[li]!.all[a + cur]!)} r="3.5" fill={a + cur >= l.onset ? sevColor[l.sev] : "var(--green)"} stroke="var(--raise)" strokeWidth="2" />
                  ))}
                </g>
              )}
              <rect
                x={0}
                y={top}
                width={cw}
                height={lanes.length * laneH}
                fill="transparent"
                style={{ cursor: "crosshair", touchAction: "pan-y" }}
                onPointerMove={onMove}
                onPointerDown={onDown}
                onPointerUp={onUp}
                onPointerCancel={() => setDrag(null)}
                onPointerLeave={leave}
              />
            </svg>
            {cur !== null && (
              <div className="tip" style={{ left: x(cur) + 250 > w ? Math.max(0, x(cur) - 250) : x(cur) + 14, top: top + 6 }}>
                <div className="tip-h">{stamp(T(cur))}</div>
                {shownMarkers
                  .filter((m) => Math.abs(m.i - cur) <= Math.max(1, 2 / step))
                  .map((m) => (
                    <div className="tip-r" key={m.label}>
                      <span className="key" style={{ background: "var(--text-2)", borderRadius: 99 }} />
                      <span>{m.label}</span>
                    </div>
                  ))}
                {lanes.map((l) => (
                  <div className="tip-r" key={l.key}>
                    <span className="key" style={{ background: a + cur >= l.onset ? sevColor[l.sev] : "var(--green)" }} />
                    <span className="dim">{l.metric}</span>
                    <b>{l.unit(l.values[a + cur]!)}</b>
                  </div>
                ))}
              </div>
            )}
          </>
        )}
      </div>
    </div>
  );
}

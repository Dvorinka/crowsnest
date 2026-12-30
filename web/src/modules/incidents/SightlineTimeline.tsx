import { useMemo, useState, type KeyboardEvent as ReactKeyboardEvent, type MouseEvent as ReactMouseEvent, type PointerEvent as ReactPointerEvent } from "react";

import type { SightlineReport } from "@/api/hooks";
import { useWidth } from "@/components/pennant/useWidth";
import { useTranslate } from "@/lib/i18n";
import {
  buildTimeline,
  formatTimelineTime,
  formatTimelineValue,
  layerLabel,
  nearestLayerPoint,
  timelineSpansDays,
  timelineTicks,
  timePercent,
  valueYPercent,
  zScoreTone,
  type LayerPoint,
  type TimelineLayerGroup,
} from "@/lib/sightline-timeline";
import "@/styles/sightline-timeline.css";

type Timeline = NonNullable<SightlineReport["timeline"]>;
type Baselines = NonNullable<SightlineReport["baselines"]>;

const LANE_H = 46;
const LANE_PAD = 8;
const TICK_COUNT = 5;

type Cursor = { layer: string; ms: number; seriesLabel: string; value: number };

/** Interactive Sightline timeline: every layer on one shared clock with the incident onset and baseline summary. */
export function SightlineTimeline({
  timeline,
  baselines = [],
}: {
  timeline: Timeline;
  baselines?: Baselines;
}) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : undefined;
  const built = useMemo(() => buildTimeline(timeline, t), [timeline, t]);
  const [plotRef, measuredWidth] = useWidth<HTMLDivElement>(880);
  const [selectedLayer, setSelectedLayer] = useState<string | null>(null);
  const [cursor, setCursor] = useState<Cursor | null>(null);

  const { domain, groups, pointCount } = built;
  const drawWidth = Math.max(220, measuredWidth);
  const plotHeight = Math.max(LANE_H, groups.length * LANE_H);
  const spansDays = timelineSpansDays(domain.startMs, domain.endMs);
  const ticks = timelineTicks(domain.startMs, domain.endMs, TICK_COUNT);
  const onsetX = (timePercent(domain.onsetMs, domain) / 100) * drawWidth;
  const activeIndex = cursor ? groups.findIndex((group) => group.layer === cursor.layer) : -1;

  const xOf = (ms: number) => (timePercent(ms, domain) / 100) * drawWidth;
  const yOf = (value: number, low: number, high: number) => LANE_PAD + (valueYPercent(value, low, high) / 100) * (LANE_H - LANE_PAD * 2);

  const selectPoint = (group: TimelineLayerGroup, point: LayerPoint) => {
    setCursor({ layer: group.layer, ms: point.ms, seriesLabel: point.seriesLabel, value: point.value });
  };

  const pointAt = (group: TimelineLayerGroup, clientX: number, box: DOMRect): LayerPoint | null => {
    const fraction = box.width > 0 ? Math.min(1, Math.max(0, (clientX - box.left) / box.width)) : 0;
    const ms = domain.startMs + fraction * domain.spanMs;
    return nearestLayerPoint(group.points, ms);
  };

  const onLanePointer = (event: ReactPointerEvent<SVGRectElement> | ReactMouseEvent<SVGRectElement>, group: TimelineLayerGroup) => {
    const box = event.currentTarget.ownerSVGElement?.getBoundingClientRect();
    if (!box) return;
    const point = pointAt(group, event.clientX, box);
    if (point) selectPoint(group, point);
  };

  const onLaneKey = (event: ReactKeyboardEvent<SVGRectElement>, group: TimelineLayerGroup) => {
    if (event.key === "Escape") {
      setCursor(null);
      return;
    }
    const points = group.points;
    if (points.length === 0) return;
    const current =
      cursor && cursor.layer === group.layer
        ? points.findIndex((point) => point.ms === cursor.ms && point.seriesLabel === cursor.seriesLabel && point.value === cursor.value)
        : -1;
    let next: number | null = null;
    if (event.key === "ArrowLeft") next = current < 0 ? points.length - 1 : Math.max(0, current - 1);
    else if (event.key === "ArrowRight") next = current < 0 ? 0 : Math.min(points.length - 1, current + 1);
    else if (event.key === "Home") next = 0;
    else if (event.key === "End") next = points.length - 1;
    if (next === null) return;
    event.preventDefault();
    selectPoint(group, points[next]!);
  };

  const cursorX = cursor ? xOf(cursor.ms) : 0;
  const cursorPct = cursor ? timePercent(cursor.ms, domain) : 0;
  const activeLabel = cursor ? layerLabel(cursor.layer, t) : "";
  const liveText = cursor
    ? t("incidents.pointAria", { layer: activeLabel, series: cursor.seriesLabel, time: formatTimelineTime(cursor.ms, true, locale), value: formatTimelineValue(cursor.value) })
    : "";

  if (groups.length === 0) {
    return (
      <section className="slt" aria-label={t("incidents.layeredTimelineAria")}>
        <p className="slt-empty">{t("incidents.noTimelineSeries")}</p>
      </section>
    );
  }

  return (
    <section className="slt" aria-label={t("incidents.layeredSightlineAria")}>
      <div className="slt-head">
        <div>
          <h3 className="slt-title">{t("incidents.layeredTimeline")}</h3>
          <p className="slt-sub">
            {groups.length === 1 ? t("incidents.layersOne") : t("incidents.layersCount", { count: groups.length })},{" "}
            {pointCount === 1 ? t("incidents.pointsOne") : t("incidents.pointsCount", { count: pointCount })}{" "}
            {t("incidents.onOneClock")} {t("incidents.incidentOnset")}{" "}
            {formatTimelineTime(domain.onsetMs, true, locale)}.
          </p>
        </div>
        {selectedLayer && (
          <button type="button" className="slt-clear" onClick={() => setSelectedLayer(null)}>
            {t("incidents.showAllLayers")}
          </button>
        )}
      </div>

      <div className="slt-chart">
        <div className="slt-labels">
          <div className="slt-label-spacer" aria-hidden="true" />
          {groups.map((group) => {
            const dim = !!selectedLayer && selectedLayer !== group.layer;
            return (
              <button
                key={group.layer}
                type="button"
                className="slt-layer"
                aria-pressed={selectedLayer === group.layer}
                data-dim={dim || undefined}
                title={t("incidents.highlightLayer", { layer: group.label })}
                onClick={() => setSelectedLayer((current) => (current === group.layer ? null : group.layer))}
              >
                <span>{group.label}</span>
                <small>{t("incidents.pts", { count: group.points.length })}</small>
              </button>
            );
          })}
        </div>

        <div className="slt-main" ref={plotRef}>
          <div className="slt-axis" aria-hidden="true">
            {ticks.map((tick, index) => {
              const pct = timePercent(tick, domain);
              const edge = index === 0 ? "start" : index === ticks.length - 1 ? "end" : undefined;
              return (
                <span key={tick} className="slt-tick" data-edge={edge} style={{ left: `${pct}%` }}>
                  {formatTimelineTime(tick, spansDays, locale)}
                </span>
              );
            })}
            <span className="slt-onset-tag" style={{ left: `${domain.onsetPct}%` }}>
              {t("incidents.onset")}
            </span>
          </div>

          <div className="slt-plot" style={{ height: plotHeight }}>
            <svg
              className="slt-svg"
              width={drawWidth}
              height={plotHeight}
              viewBox={`0 0 ${drawWidth} ${plotHeight}`}
              role="group"
              aria-label={t("incidents.svgAria", { start: formatTimelineTime(domain.startMs, true, locale), end: formatTimelineTime(domain.endMs, true, locale), onset: formatTimelineTime(domain.onsetMs, true, locale) })}
            >
              {groups.map((group, groupIndex) => {
                const dim = !!selectedLayer && selectedLayer !== group.layer;
                const laneTop = groupIndex * LANE_H;
                return (
                  <g
                    key={group.layer}
                    className="slt-lane"
                    data-dim={dim || undefined}
                    data-active={selectedLayer === group.layer || undefined}
                    transform={`translate(0 ${laneTop})`}
                  >
                    <line className="slt-grid" x1={0} x2={drawWidth} y1={LANE_H / 2} y2={LANE_H / 2} />
                    {group.series.map((series, seriesIndex) => {
                      const points = series.points.map((point) => `${xOf(point.ms).toFixed(1)},${yOf(point.value, series.low, series.high).toFixed(1)}`).join(" ");
                      return (
                        <g key={`${series.label}-${seriesIndex}`} className={`slt-series slt-series-${seriesIndex % 4}`}>
                          {series.points.length > 1 && <polyline className="slt-line" points={points} />}
                          {series.points.map((point, pointIndex) => {
                            const active =
                              cursor !== null &&
                              cursor.layer === group.layer &&
                              cursor.seriesLabel === series.label &&
                              cursor.ms === point.ms &&
                              cursor.value === point.value;
                            return (
                              <circle
                                key={`${point.ms}-${pointIndex}`}
                                className="slt-dot"
                                data-active={active || undefined}
                                cx={xOf(point.ms)}
                                cy={yOf(point.value, series.low, series.high)}
                                r={3}
                                tabIndex={0}
                                role="button"
                                aria-label={t("incidents.pointAria", { layer: group.label, series: series.label, time: formatTimelineTime(point.ms, true, locale), value: formatTimelineValue(point.value) })}
                                onFocus={() => setCursor({ layer: group.layer, ms: point.ms, seriesLabel: series.label, value: point.value })}
                                onKeyDown={(event) => {
                                  if (event.key === "Escape") {
                                    setCursor(null);
                                    return;
                                  }
                                  if (event.key === "Enter" || event.key === " ") {
                                    event.preventDefault();
                                    setCursor({ layer: group.layer, ms: point.ms, seriesLabel: series.label, value: point.value });
                                  }
                                }}
                              />
                            );
                          })}
                        </g>
                      );
                    })}
                    <line className="slt-onset" x1={onsetX} x2={onsetX} y1={0} y2={LANE_H} />
                    <rect
                      className="slt-hit"
                      x={0}
                      y={0}
                      width={drawWidth}
                      height={LANE_H}
                      tabIndex={0}
                      role="group"
                      aria-label={t("incidents.laneAria", { label: group.label, count: group.points.length })}
                      onPointerMove={(event) => onLanePointer(event, group)}
                      onPointerLeave={() => setCursor(null)}
                      onClick={(event) => onLanePointer(event, group)}
                      onKeyDown={(event) => onLaneKey(event, group)}
                    />
                  </g>
                );
              })}
              {cursor && activeIndex >= 0 && (
                <line className="slt-crosshair" x1={cursorX} x2={cursorX} y1={0} y2={plotHeight} />
              )}
            </svg>

            {cursor && activeIndex >= 0 && (
              <div
                className="slt-tip"
                role="tooltip"
                style={{
                  left: `${Math.min(84, Math.max(16, cursorPct))}%`,
                  top: `${activeIndex * LANE_H + 2}px`,
                }}
              >
                <b>
                  {activeLabel} / {cursor.seriesLabel}
                </b>
                <span>{formatTimelineTime(cursor.ms, true, locale)}</span>
                <span className="mono">{t("incidents.valueLabel", { value: formatTimelineValue(cursor.value) })}</span>
              </div>
            )}
          </div>
        </div>
      </div>

      <span className="slt-sr" role="status" aria-live="polite">
        {liveText}
      </span>

      {baselines.length > 0 && (
        <div className="slt-section">
          <h4>{t("incidents.baselineTitle")}</h4>
          <div className="slt-table-wrap">
            <table className="slt-table">
              <thead>
                <tr>
                  <th scope="col">{t("incidents.colLayer")}</th>
                  <th scope="col">{t("incidents.colMetric")}</th>
                  <th scope="col">{t("incidents.colObserved")}</th>
                  <th scope="col">{t("incidents.colBaselineMean")}</th>
                  <th scope="col">{t("incidents.colZScore")}</th>
                  <th scope="col">{t("incidents.colStatus")}</th>
                </tr>
              </thead>
              <tbody>
                {baselines.map((baseline, index) => (
                  <tr key={`${baseline.layer}-${baseline.metric}-${index}`}>
                    <td>{layerLabel(baseline.layer, t)}</td>
                    <td className="mono">{baseline.metric}</td>
                    <td className="mono">{formatTimelineValue(baseline.observed)}</td>
                    <td className="mono">{formatTimelineValue(baseline.baselineMean)}</td>
                    <td className={`mono slt-z slt-z-${zScoreTone(baseline.zScore)}`}>
                      {baseline.zScore >= 0 ? "+" : ""}
                      {baseline.zScore.toFixed(2)}
                    </td>
                    <td>{baseline.ok ? t("incidents.dayBaseline", { days: baseline.sampleDays }) : t("incidents.baselineInsufficient")}</td>
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
        </div>
      )}

      <details className="slt-details">
        <summary>{t("incidents.dataTable", { count: pointCount })}</summary>
        <div className="slt-table-wrap">
          <table className="slt-table">
            <thead>
              <tr>
                <th scope="col">{t("incidents.colLayer")}</th>
                <th scope="col">{t("incidents.colSeries")}</th>
                <th scope="col">{t("incidents.colTime")}</th>
                <th scope="col">{t("incidents.colValue")}</th>
              </tr>
            </thead>
            <tbody>
              {groups.flatMap((group) =>
                group.points.map((point, index) => (
                  <tr key={`${group.layer}-${point.seriesLabel}-${point.ms}-${index}`}>
                    <td>{group.label}</td>
                    <td>{point.seriesLabel}</td>
                    <td className="mono">{formatTimelineTime(point.ms, true, locale)}</td>
                    <td className="mono">{formatTimelineValue(point.value)}</td>
                  </tr>
                )),
              )}
            </tbody>
          </table>
        </div>
      </details>
    </section>
  );
}

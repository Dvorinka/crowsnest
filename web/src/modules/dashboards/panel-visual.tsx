import { useMemo } from "react";

import { useMetricsQueryRange, type Panel } from "@/api/hooks";
import { AreaChart, BarChart, Heatmap, SeriesChart, type Series } from "@/components/charts";
import { Meter, Spark } from "@/components/pennant/kit";
import {
  alignSeries,
  builtinVariables,
  formatUnit,
  latestValue,
  panelNoteContent,
  panelThresholds,
  parsePromRange,
  substitutePromQL,
  sumLatest,
  type DashboardRange,
} from "@/lib/dashboard-helpers";
import { sanitizeText } from "@/lib/issues-helpers";
import { useTranslate } from "@/lib/i18n";
import { DATA_COLORS } from "./constants";

function thresholdColor(color: string): string {
  switch (color.toLowerCase()) {
    case "green":
      return "var(--green)";
    case "amber":
    case "yellow":
    case "orange":
      return "var(--amber)";
    case "red":
      return "var(--red)";
    default:
      return color.startsWith("var(") ? color : "var(--text)";
  }
}

export type PanelDataState = {
  loading: boolean;
  error: string;
  series: ReturnType<typeof parsePromRange>;
  values: number[][];
  t0Min: number;
  stepMin: number;
  unitFn: (v: number) => string;
  empty: boolean;
};

export function usePanelQuery(panel: Panel, vars: Record<string, string>, range: DashboardRange, stepSeconds: number, startSec: number, endSec: number, enabled: boolean) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const needsQuery = panel.kind !== "text" && panel.kind !== "note" && panel.kind !== "section";
  let substituted = "";
  let substitutionError = "";
  if (needsQuery) {
    try {
      substituted = substitutePromQL(panel.query, { ...builtinVariables(stepSeconds, range), ...vars });
    } catch (err) {
      substitutionError = err instanceof Error ? err.message : t("dashboard.resolveVarsError");
    }
  }
  const query = useMetricsQueryRange(substituted, startSec, endSec, stepSeconds, enabled && needsQuery && !substitutionError && !!substituted);
  let error = substitutionError;
  if (!error && query.error) error = query.error instanceof Error ? query.error.message : t("dashboard.loadPanelDataError");
  const parsed = useMemo(() => parsePromRange(query.data), [query.data]);
  const aligned = useMemo(() => alignSeries(parsed, startSec, endSec, stepSeconds), [parsed, startSec, endSec, stepSeconds]);
  const unitFn = useMemo(() => formatUnit(panel.unit, locale), [panel.unit, locale]);
  const state: PanelDataState = {
    loading: query.isPending && enabled && !substitutionError,
    error,
    series: parsed,
    values: aligned.values,
    t0Min: aligned.t0Min,
    stepMin: aligned.stepMin,
    unitFn,
    empty: parsed.length === 0 || aligned.values.every((v) => !v.some((x) => Number.isFinite(x))),
  };
  return state;
}

function seriesTable(series: PanelDataState["series"], values: number[][], unitFn: (v: number) => string, t: (key: string) => string) {
  if (series.length === 0) return <p className="empty-line">{t("dashboard.noDataInRange")}</p>;
  return (
    <div className="tw">
      <table className="t">
        <thead>
          <tr>
            <th scope="col">{t("dashboard.series")}</th>
            <th scope="col" className="r">{t("dashboard.latest")}</th>
            <th scope="col" className="r">{t("dashboard.min")}</th>
            <th scope="col" className="r">{t("dashboard.max")}</th>
          </tr>
        </thead>
        <tbody>
          {series.map((s, i) => {
            const finite = (values[i] ?? []).filter((v) => Number.isFinite(v));
            const min = finite.length ? Math.min(...finite) : Number.NaN;
            const max = finite.length ? Math.max(...finite) : Number.NaN;
            return (
              <tr key={s.id}>
                <td className="mono" style={{ overflowWrap: "anywhere" }}>{sanitizeText(s.name, 120)}</td>
                <td className="r mono">{unitFn(latestValue([values[i] ?? []]))}</td>
                <td className="r mono">{unitFn(min)}</td>
                <td className="r mono">{unitFn(max)}</td>
              </tr>
            );
          })}
        </tbody>
      </table>
    </div>
  );
}

export function PanelVisual({ panel, state, markers, table }: {
  panel: Panel;
  state: PanelDataState;
  markers: { ts: number; label: string }[];
  table: boolean;
}) {
  const { t } = useTranslate();
  if (panel.kind === "section") {
    return <div className="section-panel"><h3>{sanitizeText(panel.title, 200)}</h3></div>;
  }
  if (panel.kind === "text" || panel.kind === "note") {
    const note = panelNoteContent(panel.options);
    return (
      <div style={{ display: "grid", gap: 6 }}>
        {panel.kind === "note" && <span className="sub">{t("dashboard.originalGrafana")}</span>}
        {note.text && <p className="panel-note">{sanitizeText(note.text, 4000)}</p>}
        {note.original && <pre className="panel-note-original" tabIndex={0} role="region" aria-label={t("dashboard.originalJsonAria", { title: panel.title })}>{note.original}</pre>}
        {!note.text && !note.original && <p className="panel-note">{sanitizeText(panel.description, 500) || t("dashboard.noText")}</p>}
      </div>
    );
  }
  if (state.loading) {
    return <p className="sub" role="status" style={{ margin: 0 }}>{t("dashboard.loadingPanel")}</p>;
  }
  if (state.error) {
    return <div role="alert" className="callout down" style={{ margin: 0 }}>{sanitizeText(state.error, 320)}</div>;
  }
  if (state.empty) {
    return <p className="empty-line">{t("dashboard.noDataInRange")}</p>;
  }
  if (table) return seriesTable(state.series, state.values, state.unitFn, t);

  const h = Math.max(120, Math.min(240, panel.h * 26));
  const chartSeries: Series[] = state.series.map((s, i) => ({
    id: s.id,
    name: s.name,
    values: state.values[i] ?? [],
    color: i < 4 ? DATA_COLORS[i] : undefined,
  }));
  const chartMarks = markers.map((m) => ({ min: m.ts / 60, label: m.label }));
  const t0 = state.t0Min;

  switch (panel.kind) {
    case "line":
      return <SeriesChart series={chartSeries} t0={t0} step={state.stepMin} unit={state.unitFn} h={h} focus={null} onFocus={() => {}} marks={chartMarks} />;
    case "area": {
      if (chartSeries.length === 1) {
        const markersForArea = markers
          .map((m) => ({ i: Math.round((m.ts / 60 - t0) / Math.max(0.01, state.stepMin)), label: m.label }))
          .filter((m) => m.i >= 0 && m.i < (state.values[0]?.length ?? 0));
        return <AreaChart values={chartSeries[0]!.values} t0={t0} step={state.stepMin} unit={state.unitFn} color={DATA_COLORS[0]} h={h} label={sanitizeText(panel.title, 80)} markers={markersForArea} />;
      }
      return <SeriesChart series={chartSeries} t0={t0} step={state.stepMin} unit={state.unitFn} h={h} focus={null} onFocus={() => {}} marks={chartMarks} />;
    }
    case "bars": {
      const data = state.series.map((s, i) => ({ label: s.name, value: latestValue([state.values[i] ?? []]), color: DATA_COLORS[i % DATA_COLORS.length] }));
      return <BarChart data={data.filter((d) => Number.isFinite(d.value))} unit={state.unitFn} label={sanitizeText(panel.title, 80)} h={Math.max(h, 160)} />;
    }
    case "stat": {
      const value = state.series.length > 1 ? sumLatest(state.values) : latestValue(state.values);
      const thresholds = panelThresholds(panel.options);
      let color = "var(--text)";
      for (const [at, c] of thresholds) if (Number.isFinite(value) && value >= at) color = thresholdColor(c);
      return (
        <div className="panel-stat">
          <span className="panel-stat-value" style={{ color }}>{state.unitFn(value)}</span>
          <Spark values={chartSeries[0]?.values.map((v) => (Number.isFinite(v) ? v : 0)) ?? []} w={220} h={34} fill color={DATA_COLORS[0]} />
        </div>
      );
    }
    case "gauge": {
      const value = latestValue(state.values);
      const thresholds = panelThresholds(panel.options);
      let color = thresholds[0]?.[1] ? thresholdColor(thresholds[0][1]) : "var(--green)";
      for (const [at, c] of thresholds) if (Number.isFinite(value) && value >= at) color = thresholdColor(c);
      const numeric = Number.isFinite(value) ? value : 0;
      const min = Math.min(0, numeric);
      const max = Math.max(100, Math.ceil(numeric));
      const pct = max > min ? ((numeric - min) / (max - min)) * 100 : 0;
      return (
        <div className="panel-gauge">
          <span className="panel-stat-value" style={{ color }}>{state.unitFn(value)}</span>
          <Meter value={pct} color={color} />
          {thresholds.length > 0 && (
            <span className="sub">{thresholds.map(([at, c]) => `${state.unitFn(at)} ${c}`).join(" · ")}</span>
          )}
        </div>
      );
    }
    case "table":
      return seriesTable(state.series, state.values, state.unitFn, t);
    case "heatmap": {
      const rows = state.series.map((s, i) => ({
        id: s.id,
        name: sanitizeText(s.name, 80),
        sub: sanitizeText(panel.title, 80),
        status: "up" as const,
        values: state.values[i] ?? [],
        now: state.unitFn(latestValue([state.values[i] ?? []])),
      }));
      const flat = state.values.flat().filter((v) => Number.isFinite(v));
      const max = flat.length ? Math.max(...flat) : 1;
      return (
        <Heatmap
          rows={rows}
          t0={t0}
          step={state.stepMin}
          max={max > 0 ? max : 1}
          unit={state.unitFn}
          metric={sanitizeText(panel.title, 80)}
          onRow={() => {}}
        />
      );
    }
    default:
      return <p className="empty-line">{t("dashboard.unsupportedPanelKind", { kind: sanitizeText(panel.kind, 40) })}</p>;
  }
}

export function emptyPanelState(panel: Panel, locale = "en-US"): PanelDataState {
  return {
    loading: false,
    error: "",
    series: [],
    values: [],
    t0Min: 0,
    stepMin: 0,
    unitFn: formatUnit(panel.unit, locale),
    empty: false,
  };
}

import {
  IconCopy,
  IconDeviceTv,
  IconGripVertical,
  IconLayoutGrid,
  IconLink,
  IconPencil,
  IconPlus,
  IconShare,
  IconTable,
  IconTrash,
  IconUpload,
} from "@tabler/icons-react";
import { useCallback, useEffect, useMemo, useRef, useState, type FormEvent, type KeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";
import { Link, useParams, useSearchParams } from "react-router";

import {
  useApplyBuiltinDashboard,
  useChangeEvents,
  useCreateDashboard,
  useCreateDashboardShare,
  useCreatePanel,
  useDashboardBuiltins,
  useDashboardShares,
  useDashboards,
  useDeleteDashboard,
  useDeletePanel,
  useEntities,
  useImportGrafana,
  useIncidents,
  useLabelValuesWithMatch,
  useMetricsQueryRange,
  useRevokeDashboardShare,
  useUpdateDashboard,
  useUpdatePanel,
  type BuiltinDashboard,
  type Dashboard,
  type DashboardShare,
  type DashboardVariable,
  type Panel,
  type PanelInput,
  type PanelPatch,
} from "@/api/hooks";
import { AreaChart, BarChart, Heatmap, SeriesChart, type Series } from "@/components/charts";
import { Card, EmptyState, Meter, Pennant, Seg, Spark } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { useModuleEnabled } from "@/lib/modules";
import { sanitizeText } from "@/lib/issues-helpers";
import {
  DASHBOARD_RANGES,
  RANGE_SECONDS,
  alignSeries,
  annotationMarkers,
  builtinVariables,
  clampPanelLayout,
  defaultVariableValues,
  formatUnit,
  latestValue,
  movePanel,
  nextPanelLayout,
  panelNoteContent,
  panelThresholds,
  parseLabelValues,
  parsePromRange,
  promDuration,
  resizePanel,
  substitutePromQL,
  sumLatest,
  tvSharePath,
  type DashboardRange,
  type PanelLayout,
} from "@/lib/dashboard-helpers";

const DATA_COLORS = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];
const PANEL_KINDS = [
  { value: "line", label: "Line" },
  { value: "area", label: "Area" },
  { value: "bars", label: "Bars" },
  { value: "stat", label: "Stat" },
  { value: "gauge", label: "Gauge" },
  { value: "table", label: "Table" },
  { value: "heatmap", label: "Heatmap" },
  { value: "text", label: "Text" },
  { value: "note", label: "Note" },
  { value: "section", label: "Section" },
];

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

type PanelDataState = {
  loading: boolean;
  error: string;
  series: ReturnType<typeof parsePromRange>;
  values: number[][];
  t0Min: number;
  stepMin: number;
  unitFn: (v: number) => string;
  empty: boolean;
};

function usePanelQuery(panel: Panel, vars: Record<string, string>, range: DashboardRange, stepSeconds: number, startSec: number, endSec: number, enabled: boolean) {
  const needsQuery = panel.kind !== "text" && panel.kind !== "note" && panel.kind !== "section";
  let substituted = "";
  let substitutionError = "";
  if (needsQuery) {
    try {
      substituted = substitutePromQL(panel.query, { ...builtinVariables(stepSeconds, range), ...vars });
    } catch (err) {
      substitutionError = err instanceof Error ? err.message : "Could not resolve panel variables.";
    }
  }
  const query = useMetricsQueryRange(substituted, startSec, endSec, stepSeconds, enabled && needsQuery && !substitutionError && !!substituted);
  let error = substitutionError;
  if (!error && query.error) error = query.error instanceof Error ? query.error.message : "Could not load panel data.";
  const parsed = useMemo(() => parsePromRange(query.data), [query.data]);
  const aligned = useMemo(() => alignSeries(parsed, startSec, endSec, stepSeconds), [parsed, startSec, endSec, stepSeconds]);
  const unitFn = useMemo(() => formatUnit(panel.unit), [panel.unit]);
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

function seriesTable(series: PanelDataState["series"], values: number[][], unitFn: (v: number) => string) {
  if (series.length === 0) return <p className="empty-line">No data in this range.</p>;
  return (
    <div className="tw">
      <table className="t">
        <thead>
          <tr>
            <th scope="col">Series</th>
            <th scope="col" className="r">Latest</th>
            <th scope="col" className="r">Min</th>
            <th scope="col" className="r">Max</th>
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

function PanelVisual({ panel, state, markers, table }: {
  panel: Panel;
  state: PanelDataState;
  markers: { ts: number; label: string }[];
  table: boolean;
}) {
  if (panel.kind === "section") {
    return <div className="section-panel"><h3>{sanitizeText(panel.title, 200)}</h3></div>;
  }
  if (panel.kind === "text" || panel.kind === "note") {
    const note = panelNoteContent(panel.options);
    return (
      <div style={{ display: "grid", gap: 6 }}>
        {panel.kind === "note" && <span className="sub">Original Grafana panel</span>}
        {note.text && <p className="panel-note">{sanitizeText(note.text, 4000)}</p>}
        {note.original && <pre className="panel-note-original" tabIndex={0} role="region" aria-label={`${panel.title} original JSON`}>{note.original}</pre>}
        {!note.text && !note.original && <p className="panel-note">{sanitizeText(panel.description, 500) || "No text."}</p>}
      </div>
    );
  }
  if (state.loading) {
    return <p className="sub" role="status" style={{ margin: 0 }}>Loading panel...</p>;
  }
  if (state.error) {
    return <div role="alert" className="callout down" style={{ margin: 0 }}>{sanitizeText(state.error, 320)}</div>;
  }
  if (state.empty) {
    return <p className="empty-line">No data in this range.</p>;
  }
  if (table) return seriesTable(state.series, state.values, state.unitFn);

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
      return seriesTable(state.series, state.values, state.unitFn);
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
      return <p className="empty-line">Unsupported panel kind {sanitizeText(panel.kind, 40)}.</p>;
  }
}

function PanelCard({
  panel,
  mode,
  vars,
  range,
  stepSeconds,
  startSec,
  endSec,
  markers,
  onEdit,
  onDelete,
  onLayout,
}: {
  panel: Panel;
  mode: "edit" | "view";
  vars: Record<string, string>;
  range: DashboardRange;
  stepSeconds: number;
  startSec: number;
  endSec: number;
  markers: { ts: number; label: string }[];
  onEdit: (panel: Panel) => void;
  onDelete: (panel: Panel) => void;
  onLayout: (panel: Panel, layout: PanelLayout) => void;
}) {
  const [table, setTable] = useState(false);
  const [draft, setDraft] = useState<PanelLayout | null>(null);
  const [dragging, setDragging] = useState<"move" | "resize" | null>(null);
  const gridRef = useRef<HTMLDivElement | null>(null);
  const state = usePanelQuery(panel, vars, range, stepSeconds, startSec, endSec, true);
  const layout = draft ?? { x: panel.x, y: panel.y, w: panel.w, h: panel.h };
  const dataPanel = panel.kind !== "text" && panel.kind !== "note" && panel.kind !== "section";

  const startDrag = (kind: "move" | "resize", e: ReactPointerEvent) => {
    if (mode !== "edit") return;
    if (e.button !== undefined && e.button !== 0) return;
    e.preventDefault();
    e.stopPropagation();
    const grid = (e.currentTarget as HTMLElement).closest(".board-grid") as HTMLElement | null;
    const rect = (grid ?? gridRef.current)?.getBoundingClientRect();
    if (!rect) return;
    const colW = rect.width / 12;
    const rowH = 44;
    const startX = e.clientX;
    const startY = e.clientY;
    const origin = { x: panel.x, y: panel.y, w: panel.w, h: panel.h };
    let next = origin;
    setDragging(kind);
    const current = e.currentTarget as HTMLElement;
    try {
      current.setPointerCapture(e.pointerId);
    } catch {
      // Pointer capture can fail for synthetic events; window listeners still work.
    }
    const move = (ev: PointerEvent) => {
      const dx = Math.round((ev.clientX - startX) / Math.max(1, colW));
      const dy = Math.round((ev.clientY - startY) / rowH);
      next = kind === "move" ? movePanel(origin, dx, dy) : resizePanel(origin, dx, dy);
      setDraft(next);
    };
    const up = () => {
      window.removeEventListener("pointermove", move);
      window.removeEventListener("pointerup", up);
      window.removeEventListener("pointercancel", up);
      setDragging(null);
      setDraft(null);
      if (next.x !== origin.x || next.y !== origin.y || next.w !== origin.w || next.h !== origin.h) {
        onLayout(panel, clampPanelLayout(next));
      }
    };
    window.addEventListener("pointermove", move);
    window.addEventListener("pointerup", up);
    window.addEventListener("pointercancel", up);
  };

  const onKeyDown = (e: KeyboardEvent<HTMLDivElement>) => {
    if (mode !== "edit" || e.target !== e.currentTarget) return;
    const map: Record<string, [number, number]> = {
      ArrowLeft: [-1, 0],
      ArrowRight: [1, 0],
      ArrowUp: [0, -1],
      ArrowDown: [0, 1],
    };
    const delta = map[e.key];
    if (!delta) return;
    e.preventDefault();
    const next = e.shiftKey ? resizePanel(panel, delta[0] * (delta[0] ? 1 : 0), delta[1] * (delta[1] ? 1 : 0)) : movePanel(panel, delta[0], delta[1]);
    if (e.shiftKey && delta[0] !== 0) next.w = Math.min(12 - panel.x, Math.max(1, panel.w + delta[0]));
    if (e.shiftKey && delta[1] !== 0) {
      next.w = panel.w;
      next.h = Math.min(48, Math.max(1, panel.h + delta[1]));
    }
    onLayout(panel, clampPanelLayout(next));
  };

  const style = panel.kind === "section"
    ? { gridColumn: `${layout.x + 1} / span ${layout.w}`, gridRow: `${layout.y + 1} / span ${Math.min(layout.h, 2)}` }
    : { gridColumn: `${layout.x + 1} / span ${layout.w}`, gridRow: `${layout.y + 1} / span ${layout.h}` };

  if (panel.kind === "section") {
    return (
      <div
        ref={gridRef}
        className={`board-panel section-panel ${dragging ? "dragging" : ""}`}
        style={style}
        tabIndex={mode === "edit" ? 0 : undefined}
        aria-label={mode === "edit" ? `Section ${panel.title}. Arrow keys move, Shift and arrows resize.` : undefined}
        onKeyDown={onKeyDown}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 8, width: "100%" }}>
          <div className="section-panel" style={{ flex: 1, border: 0, padding: 0, background: "transparent" }}>
            <PanelVisual panel={panel} state={emptyPanelState(panel)} markers={[]} table={false} />
          </div>
          {mode === "edit" && (
            <>
              <span className="panel-handle" aria-hidden onPointerDown={(e) => startDrag("move", e)}><IconGripVertical size={14} /></span>
              <button type="button" className="icon-btn" aria-label={`Edit ${panel.title}`} onClick={() => onEdit(panel)}><IconPencil size={13} /></button>
              <button type="button" className="icon-btn" aria-label={`Delete ${panel.title}`} onClick={() => onDelete(panel)}><IconTrash size={13} /></button>
            </>
          )}
        </div>
      </div>
    );
  }

  return (
    <div
      ref={gridRef}
      className={`board-panel ${dragging ? "dragging" : dragging === "resize" ? "resizing" : ""}`}
      style={style}
      tabIndex={mode === "edit" ? 0 : undefined}
      aria-label={mode === "edit" ? `Panel ${panel.title}. Arrow keys move, Shift and arrows resize.` : undefined}
      onKeyDown={onKeyDown}
    >
      <div className="panel-card">
        <div className="panel-card-head">
          {mode === "edit" && (
            <span className="panel-handle" aria-hidden onPointerDown={(e) => startDrag("move", e)}><IconGripVertical size={14} /></span>
          )}
          <h3 className="panel-card-title">{sanitizeText(panel.title, 200)}</h3>
          <span className="grow" />
          {dataPanel && (
            <button type="button" className="icon-btn" aria-label={`${table ? "Chart" : "Table"} view for ${panel.title}`} aria-pressed={table} onClick={() => setTable((v) => !v)}>
              <IconTable size={14} />
            </button>
          )}
          {mode === "edit" && (
            <>
              <button type="button" className="icon-btn" aria-label={`Edit ${panel.title}`} onClick={() => onEdit(panel)}><IconPencil size={14} /></button>
              <button type="button" className="icon-btn" aria-label={`Delete ${panel.title}`} onClick={() => onDelete(panel)}><IconTrash size={14} /></button>
            </>
          )}
        </div>
        <div className="panel-card-body">
          <PanelVisual panel={panel} state={state} markers={markers} table={table} />
        </div>
      </div>
      {mode === "edit" && (
        <span
          className="panel-resize"
          role="presentation"
          onPointerDown={(e) => startDrag("resize", e)}
          aria-hidden
        />
      )}
    </div>
  );
}

function emptyPanelState(panel: Panel): PanelDataState {
  return {
    loading: false,
    error: "",
    series: [],
    values: [],
    t0Min: 0,
    stepMin: 0,
    unitFn: formatUnit(panel.unit),
    empty: false,
  };
}

function VariableControl({ variable, value, onChange }: { variable: DashboardVariable; value: string; onChange: (v: string) => void }) {
  const lv = variable.type === "query" ? parseLabelValues(variable.query ?? "") : null;
  const valuesQ = useLabelValuesWithMatch(lv?.label ?? "", lv?.match || undefined, variable.type === "query" && !!lv);
  const entitiesQ = useEntities(variable.entity, variable.type === "entity");
  const options = useMemo(() => {
    if (variable.type === "query") return valuesQ.data ?? [];
    if (variable.type === "entity") {
      const list = entitiesQ.data ?? [];
      return list.map((e) => e.id);
    }
    return variable.options ?? [];
  }, [variable, valuesQ.data, entitiesQ.data]);
  const label = variable.label || variable.name;
  if (variable.type === "constant") {
    return (
      <label className="input" style={{ minWidth: 110 }}>
        <span className="sub">{sanitizeText(label, 40)}</span>
        <input value={value} onChange={(e) => onChange(e.target.value)} maxLength={200} aria-label={label} style={{ width: 110 }} />
      </label>
    );
  }
  const allOptions = value && !options.includes(value) ? [value, ...options] : options;
  return (
    <label className="input" style={{ minWidth: 130 }}>
      <span className="sub">{sanitizeText(label, 40)}</span>
      <select
        className="mq-select"
        style={{ height: 28, border: 0, background: "transparent", paddingLeft: 0 }}
        value={value}
        onChange={(e) => onChange(e.target.value)}
        aria-label={label}
      >
        {variable.type === "entity" && allOptions.length === 0 && <option value="">No entities</option>}
        {variable.type === "query" && valuesQ.isPending && <option value={value}>{value || "Loading..."}</option>}
        {allOptions.map((opt) => (
          <option key={opt} value={opt}>{variable.type === "entity" ? sanitizeText(opt, 80) : sanitizeText(opt, 80)}</option>
        ))}
      </select>
    </label>
  );
}

export function DashboardsPage() {
  const app = useApp();
  const { toast } = app;
  const moduleOn = useModuleEnabled("metrics");
  const dashboardsQ = useDashboards(moduleOn);
  const createBoard = useCreateDashboard();
  const updateBoard = useUpdateDashboard();
  const deleteBoard = useDeleteDashboard();
  const createPanel = useCreatePanel();
  const updatePanel = useUpdatePanel();
  const deletePanel = useDeletePanel();
  const builtinsQ = useDashboardBuiltins(moduleOn);
  const applyBuiltin = useApplyBuiltinDashboard();
  const importGrafana = useImportGrafana();
  const changesQ = useChangeEvents(app.env === "all" ? undefined : app.env, moduleOn);
  const incidentsQ = useIncidents(moduleOn);

  const [params, setParams] = useSearchParams();
  const dashboards = dashboardsQ.data ?? [];
  const boardParam = params.get("board") ?? "";
  const active = dashboards.find((d) => d.id === boardParam) ?? dashboards[0];
  const viewMode: "edit" | "view" = params.get("view") === "view" ? "view" : "edit";
  const presetRange = params.get("range");
  const dashRange: DashboardRange = DASHBOARD_RANGES.includes(presetRange as DashboardRange) ? (presetRange as DashboardRange) : "6h";

  const setParam = useCallback((key: string, value: string | null) => {
    setParams((prev) => {
      const next = new URLSearchParams(prev);
      if (value === null || value === "") next.delete(key);
      else next.set(key, value);
      return next;
    }, { replace: true });
  }, [setParams]);

  const variables = active?.variables ?? [];
  const varOverrides: Record<string, string | undefined> = {};
  for (const v of variables) {
    const raw = params.get(`v_${v.name}`);
    if (raw !== null) varOverrides[v.name] = raw;
  }
  const resolvedVars = useMemo(() => defaultVariableValues(variables, varOverrides), [variables, params]); // eslint-disable-line react-hooks/exhaustive-deps
  const setVariable = (name: string, value: string) => setParam(`v_${name}`, value);

  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000));
  useEffect(() => {
    if (!app.live) return;
    const t = setInterval(() => setNowSec(Math.floor(Date.now() / 1000)), 15_000);
    return () => clearInterval(t);
  }, [app.live]);
  const rangeSeconds = RANGE_SECONDS[dashRange];
  const startSec = nowSec - rangeSeconds;
  const endSec = nowSec;
  const stepSeconds = Math.max(1, Math.floor(rangeSeconds / 300));
  const markers = useMemo(() => {
    const changesRaw = (changesQ.data ?? []) as unknown as { kind?: string; title?: string; version?: string; occurredAt?: string }[];
    const incidentsRaw = (incidentsQ.data ?? []) as unknown as { title: string; state: string; startedAt: string }[];
    return annotationMarkers(
      changesRaw.map((c) => ({ kind: c.kind ?? "", title: c.title, version: c.version, occurredAt: c.occurredAt })),
      incidentsRaw,
      startSec,
      endSec,
    );
  }, [changesQ.data, incidentsQ.data, startSec, endSec]);

  const [boardForm, setBoardForm] = useState<{ open: boolean; editing: Dashboard | null; name: string; description: string; tags: string; variables: string }>({
    open: false, editing: null, name: "", description: "", tags: "", variables: "[]",
  });
  const [panelForm, setPanelForm] = useState<{ open: boolean; editing: Panel | null; title: string; kind: string; query: string; unit: string; description: string; optionsText: string }>({
    open: false, editing: null, title: "", kind: "line", query: "", unit: "", description: "", optionsText: "",
  });
  const [shareOpen, setShareOpen] = useState(false);
  const [builtinsOpen, setBuiltinsOpen] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [importJson, setImportJson] = useState("");
  const [importUrl, setImportUrl] = useState("");
  const [importToken, setImportToken] = useState("");
  const [importDryRun, setImportDryRun] = useState(true);
  const [importResult, setImportResult] = useState<{ created: number; updated: number; notes: string[]; dryRun: boolean } | null>(null);
  const [importError, setImportError] = useState("");
  const [panelError, setPanelError] = useState("");

  const openCreateBoard = () => setBoardForm({ open: true, editing: null, name: "", description: "", tags: "", variables: "[]" });
  const openEditBoard = (d: Dashboard) => setBoardForm({
    open: true, editing: d, name: d.name, description: d.description, tags: (d.tags ?? []).join(", "),
    variables: JSON.stringify(d.variables ?? [], null, 2),
  });

  const submitBoard = async (e: FormEvent) => {
    e.preventDefault();
    let variablesJson: unknown;
    try {
      variablesJson = JSON.parse(boardForm.variables || "[]");
    } catch {
      toast("Variables must be valid JSON array.", { tone: "down" });
      return;
    }
    if (!Array.isArray(variablesJson)) {
      toast("Variables must be a JSON array.", { tone: "down" });
      return;
    }
    const tags = boardForm.tags.split(",").map((t) => t.trim()).filter(Boolean);
    try {
      if (boardForm.editing) {
        const updated = await updateBoard.mutateAsync({
          id: boardForm.editing.id,
          body: {
            name: boardForm.name.trim(),
            description: boardForm.description.trim(),
            tags,
            variables: variablesJson as DashboardVariable[],
            expectedUpdatedAt: boardForm.editing.updatedAt,
          },
        });
        toast("Dashboard saved.", { tone: "up" });
        setParam("board", updated.id);
      } else {
        const created = await createBoard.mutateAsync({
          name: boardForm.name.trim(),
          description: boardForm.description.trim(),
          tags,
          variables: variablesJson as DashboardVariable[],
          panels: [],
        });
        toast("Dashboard created.", { tone: "up" });
        setParam("board", created.id);
      }
      setBoardForm({ open: false, editing: null, name: "", description: "", tags: "", variables: "[]" });
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not save the dashboard.", { tone: "down" });
    }
  };

  const removeBoard = async (d: Dashboard) => {
    if (!(await app.confirm({ title: `Delete dashboard ${d.name}?`, body: "Its panels and share links are removed. This cannot be undone.", action: "Delete", danger: true }))) return;
    deleteBoard.mutate(d.id, {
      onSuccess: () => {
        toast("Dashboard deleted.", { tone: "up" });
        if (active?.id === d.id) setParam("board", null);
      },
      onError: (err) => toast(err instanceof Error ? err.message : "Could not delete the dashboard.", { tone: "down" }),
    });
  };

  const openCreatePanel = () => {
    if (!active) return;
    const layout = nextPanelLayout(active.panels ?? []);
    setPanelForm({
      open: true, editing: null, title: "", kind: "line", query: "", unit: "", description: "",
      optionsText: "",
    });
    setPanelError("");
    void layout;
  };
  const openEditPanel = (panel: Panel) => {
    const note = panelNoteContent(panel.options);
    setPanelForm({
      open: true, editing: panel, title: panel.title, kind: panel.kind, query: panel.query,
      unit: panel.unit, description: panel.description,
      optionsText: panel.kind === "text" ? (note.text || "") : (note.original ?? JSON.stringify(panel.options ?? {}, null, 2)),
    });
    setPanelError("");
  };
  const submitPanel = async (e: FormEvent) => {
    e.preventDefault();
    if (!active) return;
    const editing = panelForm.editing;
    let options: Record<string, unknown> = {};
    if (editing) {
      const existing = (editing.options ?? {}) as Record<string, unknown>;
      options = { ...existing };
    }
    if (panelForm.kind === "text") {
      options = { ...options, text: panelForm.optionsText };
    } else if (panelForm.kind === "note" && panelForm.optionsText.trim()) {
      try {
        options = JSON.parse(panelForm.optionsText) as Record<string, unknown>;
      } catch {
        setPanelError("Options must be valid JSON.");
        return;
      }
    }
    try {
      if (editing) {
        const patch: PanelPatch = {
          title: panelForm.title.trim(),
          kind: panelForm.kind as Panel["kind"],
          query: panelForm.kind === "text" || panelForm.kind === "note" || panelForm.kind === "section" ? panelForm.kind === "section" ? "" : editing.query : panelForm.query,
          unit: panelForm.unit.trim(),
          description: panelForm.description.trim(),
          options: options as PanelPatch["options"],
          expectedUpdatedAt: editing.updatedAt,
        };
        if (panelForm.kind === "text" || panelForm.kind === "note" || panelForm.kind === "section") patch.query = "";
        await updatePanel.mutateAsync({ id: editing.id, body: patch });
        toast("Panel saved.", { tone: "up" });
      } else {
        const layout = nextPanelLayout(active.panels ?? []);
        const body: PanelInput = {
          title: panelForm.title.trim(),
          kind: panelForm.kind as PanelInput["kind"],
          query: panelForm.kind === "text" || panelForm.kind === "note" || panelForm.kind === "section" ? "" : panelForm.query,
          unit: panelForm.unit.trim(),
          description: panelForm.description.trim(),
          x: layout.x, y: layout.y, w: layout.w, h: layout.h,
          options,
        };
        await createPanel.mutateAsync({ dashboardId: active.id, body });
        toast("Panel added.", { tone: "up" });
      }
      setPanelForm((f) => ({ ...f, open: false }));
    } catch (err) {
      const message = err instanceof Error ? err.message : "Could not save the panel.";
      setPanelError(message);
    }
  };
  const removePanel = async (panel: Panel) => {
    if (!(await app.confirm({ title: `Delete panel ${panel.title}?`, body: "The panel is removed from this dashboard.", action: "Delete", danger: true }))) return;
    deletePanel.mutate(panel.id, {
      onSuccess: () => toast("Panel deleted.", { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : "Could not delete the panel.", { tone: "down" }),
    });
  };
  const commitLayout = (panel: Panel, layout: PanelLayout) => {
    const clamped = clampPanelLayout(layout);
    updatePanel.mutate(
      { id: panel.id, body: { ...clamped, expectedUpdatedAt: panel.updatedAt } },
      {
        onError: (err) => toast(err instanceof Error ? err.message : "Could not save the panel layout.", { tone: "down" }),
      },
    );
  };

  const runImport = async (e: FormEvent) => {
    e.preventDefault();
    setImportError("");
    try {
      const res = await importGrafana.mutateAsync({
        json: importUrl.trim() ? undefined : importJson,
        url: importUrl.trim() || undefined,
        token: importToken.trim() || undefined,
        dryRun: importDryRun,
      });
      setImportResult({ created: res.created, updated: res.updated, notes: res.notes, dryRun: res.dryRun });
      if (!importDryRun && res.dashboards.length > 0) {
        setParam("board", res.dashboards[0]!.id);
        toast(`Imported ${res.created + res.updated} dashboard(s).`, { tone: "up" });
      }
    } catch (err) {
      setImportError(err instanceof Error ? err.message : "Could not import the Grafana dashboard.");
    }
  };

  if (dashboardsQ.isPending && moduleOn) {
    return (
      <div className="page">
        <div className="ph"><div><h1>Dashboards</h1><p>Loading dashboards...</p></div></div>
      </div>
    );
  }
  if (dashboardsQ.error) {
    return (
      <div className="page">
        <div className="ph"><div><h1>Dashboards</h1><p>Could not load dashboards.</p></div></div>
        <div role="alert" className="callout down">{dashboardsQ.error instanceof Error ? dashboardsQ.error.message : "Could not load dashboards."}</div>
      </div>
    );
  }

  const panelsSorted = [...(active?.panels ?? [])].sort((a, b) => a.y - b.y || a.x - b.x);
  const summary = !moduleOn
    ? "The metrics module is off for this project."
    : dashboards.length === 0
      ? "No dashboards yet. Create one, add a built-in board, or import a Grafana JSON dashboard."
      : active
        ? `${active.panels.length} ${active.panels.length === 1 ? "panel" : "panels"}${variables.length ? `, ${variables.length} ${variables.length === 1 ? "variable" : "variables"}` : ""}. Built on the shared PromQL and chart kit.`
        : "Choose a dashboard.";

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Dashboards</h1>
          <p>{summary}</p>
        </div>
        <span className="grow" />
        <button type="button" className="btn" onClick={() => setBuiltinsOpen(true)}>
          <IconLayoutGrid size={15} />
          Built-ins
        </button>
        <button type="button" className="btn" onClick={() => { setImportOpen(true); setImportResult(null); setImportError(""); }}>
          <IconUpload size={15} />
          Import Grafana
        </button>
        <button type="button" className="btn pri" onClick={openCreateBoard}>
          <IconPlus size={15} />
          New dashboard
        </button>
      </div>

      {dashboards.length > 0 && (
        <div className="toolbar" style={{ flexWrap: "wrap", gap: 8 }}>
          <div className="tabs" role="tablist" aria-label="Dashboards" style={{ margin: 0, flexWrap: "wrap" }}>
            {dashboards.map((d) => (
              <button
                key={d.id}
                type="button"
                role="tab"
                aria-selected={active?.id === d.id}
                className="tab"
                onClick={() => setParam("board", d.id)}
              >
                <IconLayoutGrid size={14} />
                {sanitizeText(d.name, 80)}
              </button>
            ))}
          </div>
          <span className="grow" />
          <Seg
            size="sm"
            label="Dashboard mode"
            value={viewMode}
            onChange={(v) => setParam("view", v === "view" ? "view" : null)}
            items={[{ value: "edit", label: "Edit" }, { value: "view", label: "View" }]}
          />
          <Seg
            size="sm"
            label="Dashboard range"
            value={dashRange}
            onChange={(v) => setParam("range", v === "6h" ? null : v)}
            items={DASHBOARD_RANGES.map((r) => ({ value: r, label: r }))}
          />
        </div>
      )}

      {active && variables.length > 0 && (
        <div className="toolbar" style={{ flexWrap: "wrap", gap: 8 }}>
          {variables.map((v) => (
            <VariableControl
              key={v.name}
              variable={v}
              value={resolvedVars[v.name] ?? ""}
              onChange={(val) => setVariable(v.name, val)}
            />
          ))}
          {Object.keys(varOverrides).length > 0 && (
            <button
              type="button"
              className="btn sm ghost"
              onClick={() => {
                setParams((prev) => {
                  const next = new URLSearchParams(prev);
                  for (const v of variables) next.delete(`v_${v.name}`);
                  return next;
                }, { replace: true });
              }}
            >
              Reset variables
            </button>
          )}
        </div>
      )}

      {active && (
        <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
          {active.description && <p className="sub" style={{ margin: 0, flex: 1, minWidth: 200 }}>{sanitizeText(active.description, 500)}</p>}
          <span className="grow" />
          {viewMode === "edit" && (
            <>
              <button type="button" className="btn sm" onClick={openCreatePanel}>
                <IconPlus size={14} />
                Add panel
              </button>
              <button type="button" className="btn sm ghost" onClick={() => openEditBoard(active)}>
                <IconPencil size={14} />
                Board settings
              </button>
              <button type="button" className="btn sm ghost" style={{ color: "var(--red)" }} onClick={() => void removeBoard(active)}>
                <IconTrash size={14} />
                Delete board
              </button>
            </>
          )}
          <button type="button" className="btn sm ghost" onClick={() => setShareOpen(true)}>
            <IconShare size={14} />
            Share
          </button>
        </div>
      )}

      {!active ? (
        <Card>
          <EmptyState
            icon={IconLayoutGrid}
            title="No dashboards yet"
            action={
              <div style={{ display: "flex", gap: 8, flexWrap: "wrap", justifyContent: "center" }}>
                <button type="button" className="btn pri" onClick={openCreateBoard}><IconPlus size={14} /> New dashboard</button>
                <button type="button" className="btn" onClick={() => setBuiltinsOpen(true)}>Add built-in board</button>
              </div>
            }
          >
            Create a board with PromQL panels, add one of the built-in host or exporter boards, or import Grafana JSON.
          </EmptyState>
        </Card>
      ) : panelsSorted.length === 0 ? (
        <Card>
          <EmptyState
            icon={IconLayoutGrid}
            title="This board has no panels"
            action={
              viewMode === "edit" ? (
                <button type="button" className="btn pri" onClick={openCreatePanel}><IconPlus size={14} /> Add panel</button>
              ) : undefined
            }
          >
            Add a line, stat, table or text panel. Panels run PromQL and follow the range and variables above.
          </EmptyState>
        </Card>
      ) : (
        <div className="board-grid" role="region" aria-label={`${active.name} panels`}>
          {panelsSorted.map((panel) => (
            <PanelCard
              key={panel.id}
              panel={panel}
              mode={viewMode}
              vars={resolvedVars}
              range={dashRange}
              stepSeconds={stepSeconds}
              startSec={startSec}
              endSec={endSec}
              markers={markers}
              onEdit={openEditPanel}
              onDelete={removePanel}
              onLayout={commitLayout}
            />
          ))}
        </div>
      )}

      {/* Board modal */}
      <Modal open={boardForm.open} onClose={() => setBoardForm((f) => ({ ...f, open: false }))} label={boardForm.editing ? "Board settings" : "New dashboard"} className="add-host">
        <form onSubmit={(e) => void submitBoard(e)} style={{ padding: 22, display: "grid", gap: 12 }}>
          <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{boardForm.editing ? "Board settings" : "New dashboard"}</h2>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Name</span>
            <span className="input"><input value={boardForm.name} onChange={(e) => setBoardForm((f) => ({ ...f, name: e.target.value }))} maxLength={120} required aria-label="Dashboard name" /></span>
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Description</span>
            <span className="input"><input value={boardForm.description} onChange={(e) => setBoardForm((f) => ({ ...f, description: e.target.value }))} maxLength={500} aria-label="Dashboard description" /></span>
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Tags (comma separated)</span>
            <span className="input"><input value={boardForm.tags} onChange={(e) => setBoardForm((f) => ({ ...f, tags: e.target.value }))} aria-label="Dashboard tags" /></span>
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Variables JSON (name, type, label, query, options, default, entity)</span>
            <textarea
              className="input-area"
              rows={6}
              value={boardForm.variables}
              onChange={(e) => setBoardForm((f) => ({ ...f, variables: e.target.value }))}
              aria-label="Dashboard variables JSON"
            />
          </label>
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
            <button type="button" className="btn ghost" onClick={() => setBoardForm((f) => ({ ...f, open: false }))}>Cancel</button>
            <button type="submit" className="btn pri" disabled={!boardForm.name.trim() || createBoard.isPending || updateBoard.isPending}>
              {createBoard.isPending || updateBoard.isPending ? "Saving..." : "Save dashboard"}
            </button>
          </div>
        </form>
      </Modal>

      {/* Panel modal */}
      <Modal open={panelForm.open} onClose={() => setPanelForm((f) => ({ ...f, open: false }))} label={panelForm.editing ? "Edit panel" : "Add panel"} className="add-host">
        <form onSubmit={(e) => void submitPanel(e)} style={{ padding: 22, display: "grid", gap: 12 }}>
          <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{panelForm.editing ? "Edit panel" : "Add panel"}</h2>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(160px, 1fr))", gap: 12 }}>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Title</span>
              <span className="input"><input value={panelForm.title} onChange={(e) => setPanelForm((f) => ({ ...f, title: e.target.value }))} maxLength={200} required aria-label="Panel title" /></span>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Type</span>
              <select className="mq-select" value={panelForm.kind} onChange={(e) => setPanelForm((f) => ({ ...f, kind: e.target.value }))} aria-label="Panel type">
                {PANEL_KINDS.map((k) => <option key={k.value} value={k.value}>{k.label}</option>)}
              </select>
            </label>
          </div>
          {panelForm.kind !== "text" && panelForm.kind !== "note" && panelForm.kind !== "section" && (
            <>
              <label className="grid gap-1.5 text-[13px] font-medium">
                <span>PromQL query (use $variable or ${"${variable}"} inside queries)</span>
                <textarea className="input-area" rows={4} value={panelForm.query} onChange={(e) => setPanelForm((f) => ({ ...f, query: e.target.value }))} aria-label="PromQL query" />
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">
                <span>Unit</span>
                <span className="input"><input value={panelForm.unit} onChange={(e) => setPanelForm((f) => ({ ...f, unit: e.target.value }))} placeholder="%, bytes, s, ms" aria-label="Panel unit" /></span>
              </label>
            </>
          )}
          {(panelForm.kind === "text" || panelForm.kind === "note") && (
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>{panelForm.kind === "text" ? "Text" : "Options JSON (original Grafana panel is kept automatically)"}</span>
              <textarea className="input-area" rows={5} value={panelForm.optionsText} onChange={(e) => setPanelForm((f) => ({ ...f, optionsText: e.target.value }))} aria-label="Panel options" />
            </label>
          )}
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Description</span>
            <span className="input"><input value={panelForm.description} onChange={(e) => setPanelForm((f) => ({ ...f, description: e.target.value }))} maxLength={500} aria-label="Panel description" /></span>
          </label>
          {panelError && <p role="alert" className="callout down" style={{ margin: 0 }}>{panelError}</p>}
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
            <button type="button" className="btn ghost" onClick={() => setPanelForm((f) => ({ ...f, open: false }))}>Cancel</button>
            <button type="submit" className="btn pri" disabled={!panelForm.title.trim() || createPanel.isPending || updatePanel.isPending}>
              {createPanel.isPending || updatePanel.isPending ? "Saving..." : "Save panel"}
            </button>
          </div>
        </form>
      </Modal>

      {/* Built-ins modal */}
      <Modal open={builtinsOpen} onClose={() => setBuiltinsOpen(false)} label="Built-in dashboards" className="add-host">
        <div style={{ padding: 22, display: "grid", gap: 12 }}>
          <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>Built-in dashboards</h2>
          <p className="sub" style={{ margin: 0 }}>Embedded YAML boards applied through the same validation and config path. Applying again updates matching boards in place.</p>
          {builtinsQ.isPending ? (
            <p className="sub" role="status">Loading built-in boards...</p>
          ) : builtinsQ.error ? (
            <p role="alert" className="callout down">{builtinsQ.error instanceof Error ? builtinsQ.error.message : "Could not load built-in boards."}</p>
          ) : (builtinsQ.data ?? []).map((b: BuiltinDashboard) => (
            <div key={b.id} style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap", padding: "10px 12px", borderRadius: 8, background: "var(--raise-2)" }}>
              <span style={{ minWidth: 0, flex: 1 }}>
                <b>{sanitizeText(b.name, 120)}</b>
                <span className="sub" style={{ display: "block" }}>{sanitizeText(b.description, 240)} · {b.panelCount} panels</span>
              </span>
              <button
                type="button"
                className="btn sm"
                disabled={applyBuiltin.isPending}
                onClick={() => applyBuiltin.mutate(b.id, {
                  onSuccess: (res) => toast(`Built-in applied: ${res.created} created, ${res.updated} updated.`, { tone: "up" }),
                  onError: (err) => toast(err instanceof Error ? err.message : "Could not apply the built-in board.", { tone: "down" }),
                })}
              >
                Add board
              </button>
            </div>
          ))}
          <div style={{ display: "flex", justifyContent: "flex-end" }}>
            <button type="button" className="btn" onClick={() => setBuiltinsOpen(false)}>Close</button>
          </div>
        </div>
      </Modal>

      {/* Grafana import modal */}
      <Modal open={importOpen} onClose={() => setImportOpen(false)} label="Import Grafana dashboard" className="add-host">
        <form onSubmit={(e) => void runImport(e)} style={{ padding: 22, display: "grid", gap: 12 }}>
          <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>Import Grafana dashboard</h2>
          <p className="sub" style={{ margin: 0 }}>Paste a dashboard export, folder export or API response JSON, or fetch a dashboard URL with a read token. Unsupported panels become note panels that keep their original JSON.</p>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Dashboard JSON</span>
            <textarea className="input-area" rows={6} value={importJson} onChange={(e) => setImportJson(e.target.value)} aria-label="Grafana JSON" />
          </label>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(180px, 1fr))", gap: 12 }}>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Dashboard URL (optional)</span>
              <span className="input"><input value={importUrl} onChange={(e) => setImportUrl(e.target.value)} placeholder="https://grafana.example/api/dashboards/uid/..." aria-label="Grafana dashboard URL" /></span>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Read token (optional)</span>
              <span className="input"><input type="password" value={importToken} onChange={(e) => setImportToken(e.target.value)} aria-label="Grafana read token" /></span>
            </label>
          </div>
          <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
            <input type="checkbox" checked={importDryRun} onChange={(e) => setImportDryRun(e.target.checked)} />
            Dry run (report exact counts and warnings without writing)
          </label>
          {importError && <p role="alert" className="callout down" style={{ margin: 0 }}>{importError}</p>}
          {importResult && (
            <div className="callout" role="status" style={{ margin: 0 }}>
              {importResult.dryRun ? "Dry run" : "Imported"}: {importResult.created} would be created, {importResult.updated} would be updated{importResult.dryRun ? "" : " (created/updated)"}. {importResult.notes.length} warning(s).
              {importResult.notes.length > 0 && (
                <ul style={{ margin: "8px 0 0", paddingLeft: 18 }}>
                  {importResult.notes.map((n, i) => <li key={i}>{sanitizeText(n, 300)}</li>)}
                </ul>
              )}
            </div>
          )}
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
            <button type="button" className="btn ghost" onClick={() => setImportOpen(false)}>Close</button>
            <button type="submit" className="btn pri" disabled={importGrafana.isPending || (!importJson.trim() && !importUrl.trim())}>
              {importGrafana.isPending ? "Importing..." : importDryRun ? "Run dry run" : "Import"}
            </button>
          </div>
        </form>
      </Modal>

      {active && (
        <ShareModal
          open={shareOpen}
          onClose={() => setShareOpen(false)}
          dashboard={active}
          variables={resolvedVars}
        />
      )}
    </div>
  );
}

function ShareModal({ open, onClose, dashboard, variables }: { open: boolean; onClose: () => void; dashboard: Dashboard; variables: Record<string, string> }) {
  const { toast } = useApp();
  const sharesQ = useDashboardShares(dashboard.id, open);
  const createShare = useCreateDashboardShare();
  const revokeShare = useRevokeDashboardShare();
  const [label, setLabel] = useState("");
  const [fixed, setFixed] = useState<Record<string, string>>(variables);
  const [createdToken, setCreatedToken] = useState("");
  useEffect(() => {
    if (open) {
      setFixed(variables);
      setCreatedToken("");
    }
  }, [open]); // eslint-disable-line react-hooks/exhaustive-deps
  const shares = sharesQ.data ?? [];
  const tvUrl = createdToken && typeof window !== "undefined" ? `${window.location.origin}${tvSharePath(createdToken)}` : "";

  const copy = (text: string, message: string) => {
    navigator.clipboard?.writeText(text).then(() => toast(message)).catch(() => toast("Could not copy automatically. Select the link and copy it."));
  };

  const create = async (e: FormEvent) => {
    e.preventDefault();
    try {
      const res = await createShare.mutateAsync({ id: dashboard.id, body: { label: label.trim(), variables: fixed } });
      setCreatedToken(res.token);
      setLabel("");
      toast("Share link created.", { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : "Could not create the share link.", { tone: "down" });
    }
  };

  const revoke = (sh: DashboardShare) => {
    revokeShare.mutate({ id: sh.id, dashboardId: dashboard.id }, {
      onSuccess: () => toast("Share link revoked.", { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : "Could not revoke the share link.", { tone: "down" }),
    });
  };

  return (
    <Modal open={open} onClose={onClose} label="Share dashboard" className="add-host">
      <div style={{ padding: 22, display: "grid", gap: 14 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>Share dashboard</h2>
        <p className="sub" style={{ margin: 0 }}>Read-only and TV links fix the project, stored queries and variable values. Revoking a link stops an open TV on its next refresh.</p>
        <form onSubmit={(e) => void create(e)} style={{ display: "grid", gap: 10 }}>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Label</span>
            <span className="input"><input value={label} onChange={(e) => setLabel(e.target.value)} maxLength={120} placeholder="Wall TV in the office" aria-label="Share label" /></span>
          </label>
          {(dashboard.variables ?? []).length > 0 && (
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))", gap: 10 }}>
              {(dashboard.variables ?? []).map((v) => (
                <label key={v.name} className="grid gap-1.5 text-[13px] font-medium">
                  <span>{v.label || v.name}</span>
                  {v.type === "custom" || v.type === "interval" ? (
                    <select className="mq-select" value={fixed[v.name] ?? ""} onChange={(e) => setFixed((f) => ({ ...f, [v.name]: e.target.value }))} aria-label={`Fixed ${v.name}`}>
                      {(v.options ?? []).map((opt) => <option key={opt} value={opt}>{opt}</option>)}
                    </select>
                  ) : (
                    <span className="input"><input value={fixed[v.name] ?? ""} onChange={(e) => setFixed((f) => ({ ...f, [v.name]: e.target.value }))} maxLength={200} aria-label={`Fixed ${v.name}`} /></span>
                  )}
                </label>
              ))}
            </div>
          )}
          <div style={{ display: "flex", justifyContent: "flex-end" }}>
            <button type="submit" className="btn pri" disabled={createShare.isPending}>
              <IconLink size={14} />
              {createShare.isPending ? "Creating..." : "Create share link"}
            </button>
          </div>
        </form>
        {createdToken && (
          <div className="card" style={{ padding: 12, display: "grid", gap: 8 }}>
            <span className="sub">New read-only TV link (shown once)</span>
            <div className="code">
              <pre className="mono" role="region" aria-label="TV share link" tabIndex={0} style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{tvUrl}</pre>
              <button type="button" className="icon-btn" aria-label="Copy TV share link" onClick={() => copy(tvUrl, "TV link copied.")}><IconCopy size={15} /></button>
            </div>
            <div style={{ display: "flex", gap: 8 }}>
              <Link className="btn sm" to={tvSharePath(createdToken)} target="_blank" rel="noreferrer">
                <IconDeviceTv size={14} />
                Open TV view
              </Link>
            </div>
          </div>
        )}
        <div>
          <h3 className="sub" style={{ margin: "0 0 6px" }}>Existing links</h3>
          {sharesQ.isPending ? (
            <p className="sub" role="status">Loading links...</p>
          ) : sharesQ.error ? (
            <p role="alert" className="callout down">{sharesQ.error instanceof Error ? sharesQ.error.message : "Could not load share links."}</p>
          ) : shares.length === 0 ? (
            <p className="sub" style={{ margin: 0 }}>No share links for this board yet.</p>
          ) : (
            <ul style={{ listStyle: "none", padding: 0, margin: 0, display: "grid", gap: 6 }}>
              {shares.map((sh) => (
                <li key={sh.id} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 10px", borderRadius: 8, background: "var(--raise-2)" }}>
                  <Pennant status={sh.revokedAt ? "off" : "up"} size={12} />
                  <span className="mono sub">{sanitizeText(sh.tokenPrefix, 16)}…</span>
                  <span>{sanitizeText(sh.label || "Untitled link", 120)}</span>
                  <span className="sub">{sh.revokedAt ? `revoked ${new Date(sh.revokedAt).toLocaleString()}` : `created ${new Date(sh.createdAt).toLocaleString()}`}</span>
                  <span className="grow" />
                  {!sh.revokedAt && (
                    <button type="button" className="btn sm ghost" style={{ color: "var(--red)" }} disabled={revokeShare.isPending} onClick={() => revoke(sh)}>
                      Revoke
                    </button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
        <div style={{ display: "flex", justifyContent: "flex-end" }}>
          <button type="button" className="btn" onClick={onClose}>Close</button>
        </div>
      </div>
    </Modal>
  );
}

/*─────────────────────────────────────────────────────────────────────────────
  Public read-only TV view
─────────────────────────────────────────────────────────────────────────────*/

type PublicPanelData = { panelId: string; payload?: unknown; error?: string };
type PublicDataResponse = {
  dashboard: Dashboard;
  variables: Record<string, string>;
  range: string;
  stepSeconds: number;
  start: number;
  end: number;
  panels: PublicPanelData[];
};

export function PublicDashboardPage() {
  const { token = "" } = useParams();
  const [params, setParams] = useSearchParams();
  const rangeParam = params.get("range");
  const range: DashboardRange = DASHBOARD_RANGES.includes(rangeParam as DashboardRange) ? (rangeParam as DashboardRange) : "6h";
  const [data, setData] = useState<PublicDataResponse | null>(null);
  const [error, setError] = useState("");
  const [updatedAt, setUpdatedAt] = useState<number | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setInterval> | null = null;
    const load = async () => {
      try {
        const res = await fetch(`/api/v1/share/dashboards/${encodeURIComponent(token)}/data?range=${range}`, { credentials: "omit", cache: "no-store" });
        if (res.status === 404) {
          if (!cancelled) {
            setError("This share link is invalid or has been revoked.");
            setLoading(false);
          }
          if (timer) clearInterval(timer);
          return;
        }
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const body = (await res.json()) as PublicDataResponse;
        if (!cancelled) {
          setData(body);
          setError("");
          setUpdatedAt(Date.now());
          setLoading(false);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : "Could not load the shared dashboard.");
          setLoading(false);
        }
      }
    };
    void load();
    timer = setInterval(load, 15_000);
    return () => {
      cancelled = true;
      if (timer) clearInterval(timer);
    };
  }, [token, range]);

  if (loading && !data) {
    return (
      <main className="tv-page">
        <div className="tv-head"><h1>Shared dashboard</h1></div>
        <p className="sub" role="status">Loading dashboard...</p>
      </main>
    );
  }
  if (error && !data) {
    return (
      <main className="tv-page">
        <div className="tv-head"><h1>Shared dashboard</h1></div>
        <div role="alert" className="callout down">{error}</div>
      </main>
    );
  }
  if (!data) return null;

  const panelMap = new Map(data.panels.map((p) => [p.panelId, p]));
  const panelsSorted = [...data.dashboard.panels].sort((a, b) => a.y - b.y || a.x - b.x);
  const stateFor = (panel: Panel): PanelDataState => {
    if (panel.kind === "text" || panel.kind === "note" || panel.kind === "section") return emptyPanelState(panel);
    const item = panelMap.get(panel.id);
    if (!item) return { ...emptyPanelState(panel), error: "No data returned for this panel." };
    if (item.error) return { ...emptyPanelState(panel), error: item.error };
    const parsed = parsePromRange(item.payload);
    const aligned = alignSeries(parsed, data.start, data.end, data.stepSeconds);
    return {
      loading: false,
      error: "",
      series: parsed,
      values: aligned.values,
      t0Min: aligned.t0Min,
      stepMin: aligned.stepMin,
      unitFn: formatUnit(panel.unit),
      empty: parsed.length === 0 || aligned.values.every((v) => !v.some((x) => Number.isFinite(x))),
    };
  };

  return (
    <main className="tv-page">
      <div className="tv-head">
        <IconDeviceTv size={20} />
        <h1>{sanitizeText(data.dashboard.name, 120)}</h1>
        <span className="sub">{data.variables ? Object.entries(data.variables).map(([k, v]) => `${k}=${v}`).join(", ") : ""}</span>
        <span className="grow" />
        <Seg
          size="sm"
          label="TV range"
          value={range}
          onChange={(v) => setParams((prev) => {
            const next = new URLSearchParams(prev);
            next.set("range", v);
            return next;
          }, { replace: true })}
          items={DASHBOARD_RANGES.map((r) => ({ value: r, label: r }))}
        />
        {updatedAt && <span className="sub">Updated {new Date(updatedAt).toLocaleTimeString()}</span>}
      </div>
      {error && <div role="alert" className="callout down">{error}</div>}
      {panelsSorted.length === 0 ? (
        <div className="card"><p className="empty-line">This board has no panels.</p></div>
      ) : (
        <div className="board-grid">
          {panelsSorted.map((panel) => {
            const style = panel.kind === "section"
              ? { gridColumn: `${panel.x + 1} / span ${panel.w}`, gridRow: `${panel.y + 1} / span ${Math.min(panel.h, 2)}` }
              : { gridColumn: `${panel.x + 1} / span ${panel.w}`, gridRow: `${panel.y + 1} / span ${panel.h}` };
            if (panel.kind === "section") {
              return (
                <div key={panel.id} className="board-panel section-panel" style={style}>
                  <h3>{sanitizeText(panel.title, 200)}</h3>
                </div>
              );
            }
            return (
              <div key={panel.id} className="board-panel" style={style}>
                <div className="panel-card">
                  <div className="panel-card-head">
                    <h3 className="panel-card-title">{sanitizeText(panel.title, 200)}</h3>
                  </div>
                  <div className="panel-card-body">
                    <PanelVisual panel={panel} state={stateFor(panel)} markers={[]} table={false} />
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}
      <p className="sub" style={{ margin: 0 }}>
        Read-only TV view. Refreshes every 15 seconds. {promDuration(data.stepSeconds)} resolution.
      </p>
    </main>
  );
}

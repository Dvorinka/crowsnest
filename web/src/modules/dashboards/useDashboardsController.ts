import { useCallback, useEffect, useMemo, useState, type FormEvent } from "react";
import { useSearchParams } from "react-router";

import {
  useApplyBuiltinDashboard,
  useChangeEvents,
  useCreateDashboard,
  useCreatePanel,
  useDashboardBuiltins,
  useDashboards,
  useDeleteDashboard,
  useDeletePanel,
  useImportGrafana,
  useIncidents,
  useUpdateDashboard,
  useUpdatePanel,
  type Dashboard,
  type DashboardVariable,
  type Panel,
  type PanelInput,
  type PanelPatch,
} from "@/api/hooks";
import { useApp } from "@/components/pennant/state";
import { DASHBOARD_RANGES, RANGE_SECONDS, annotationMarkers, clampPanelLayout, defaultVariableValues, nextPanelLayout, panelNoteContent, type DashboardRange, type PanelLayout } from "@/lib/dashboard-helpers";
import { useModuleEnabled } from "@/lib/modules";
import type { BoardForm, ImportResult, PanelForm } from "./DashboardModals";

/** Data, URL state and modal actions for the dashboards page. */
export function useDashboardsController() {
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

  const [boardForm, setBoardForm] = useState<BoardForm>({
    open: false, editing: null, name: "", description: "", tags: "", variables: "[]",
  });
  const [panelForm, setPanelForm] = useState<PanelForm>({
    open: false, editing: null, title: "", kind: "line", query: "", unit: "", description: "", optionsText: "",
  });
  const [shareOpen, setShareOpen] = useState(false);
  const [builtinsOpen, setBuiltinsOpen] = useState(false);
  const [importOpen, setImportOpen] = useState(false);
  const [importJson, setImportJson] = useState("");
  const [importUrl, setImportUrl] = useState("");
  const [importToken, setImportToken] = useState("");
  const [importDryRun, setImportDryRun] = useState(true);
  const [importResult, setImportResult] = useState<ImportResult | null>(null);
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

  const loading = dashboardsQ.isPending && moduleOn;
  const loadError = dashboardsQ.error;
  const panelsSorted = [...(active?.panels ?? [])].sort((a, b) => a.y - b.y || a.x - b.x);
  const summary = !moduleOn
    ? "The metrics module is off for this project."
    : dashboards.length === 0
      ? "No dashboards yet. Create one, add a built-in board, or import a Grafana JSON dashboard."
      : active
        ? `${active.panels.length} ${active.panels.length === 1 ? "panel" : "panels"}${variables.length ? `, ${variables.length} ${variables.length === 1 ? "variable" : "variables"}` : ""}. Built on the shared PromQL and chart kit.`
        : "Choose a dashboard.";

  return {
    loading,
    loadError,
    dashboards,
    active,
    viewMode,
    dashRange,
    setParam,
    setParams,
    variables,
    varOverrides,
    resolvedVars,
    setVariable,
    summary,
    panelsSorted,
    markers,
    stepSeconds,
    startSec,
    endSec,
    openCreateBoard,
    openEditBoard,
    removeBoard,
    openCreatePanel,
    openEditPanel,
    removePanel,
    commitLayout,
    boardForm,
    setBoardForm,
    submitBoard,
    boardPending: createBoard.isPending || updateBoard.isPending,
    panelForm,
    setPanelForm,
    submitPanel,
    panelError,
    panelPending: createPanel.isPending || updatePanel.isPending,
    shareOpen,
    setShareOpen,
    builtinsOpen,
    setBuiltinsOpen,
    builtinsQ,
    applyBuiltin,
    importOpen,
    setImportOpen,
    importJson,
    setImportJson,
    importUrl,
    setImportUrl,
    importToken,
    setImportToken,
    importDryRun,
    setImportDryRun,
    importResult,
    setImportResult,
    importError,
    setImportError,
    importPending: importGrafana.isPending,
    runImport,
  };
}

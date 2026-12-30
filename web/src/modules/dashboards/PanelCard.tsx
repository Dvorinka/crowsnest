import { IconGripVertical, IconPencil, IconTable, IconTrash } from "@tabler/icons-react";
import { useRef, useState, type KeyboardEvent, type PointerEvent as ReactPointerEvent } from "react";

import type { Panel } from "@/api/hooks";
import { clampPanelLayout, movePanel, resizePanel, type DashboardRange, type PanelLayout } from "@/lib/dashboard-helpers";
import { useTranslate } from "@/lib/i18n";
import { sanitizeText } from "@/lib/issues-helpers";
import { PanelVisual, emptyPanelState, usePanelQuery } from "./panel-visual";

export function PanelCard({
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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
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
        aria-label={mode === "edit" ? t("dashboard.sectionAria", { title: panel.title }) : undefined}
        onKeyDown={onKeyDown}
      >
        <div style={{ display: "flex", alignItems: "center", gap: 8, width: "100%" }}>
          <div className="section-panel" style={{ flex: 1, border: 0, padding: 0, background: "transparent" }}>
            <PanelVisual panel={panel} state={emptyPanelState(panel, locale)} markers={[]} table={false} />
          </div>
          {mode === "edit" && (
            <>
              <span className="panel-handle" aria-hidden onPointerDown={(e) => startDrag("move", e)}><IconGripVertical size={14} /></span>
              <button type="button" className="icon-btn" aria-label={t("dashboard.editNamed", { title: panel.title })} onClick={() => onEdit(panel)}><IconPencil size={13} /></button>
              <button type="button" className="icon-btn" aria-label={t("dashboard.deleteNamed", { title: panel.title })} onClick={() => onDelete(panel)}><IconTrash size={13} /></button>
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
      aria-label={mode === "edit" ? t("dashboard.panelAria", { title: panel.title }) : undefined}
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
            <button type="button" className="icon-btn" aria-label={t("dashboard.viewFor", { mode: table ? t("daily.table") : t("daily.chartLabel"), title: panel.title })} aria-pressed={table} onClick={() => setTable((v) => !v)}>
              <IconTable size={14} />
            </button>
          )}
          {mode === "edit" && (
            <>
              <button type="button" className="icon-btn" aria-label={t("dashboard.editNamed", { title: panel.title })} onClick={() => onEdit(panel)}><IconPencil size={14} /></button>
              <button type="button" className="icon-btn" aria-label={t("dashboard.deleteNamed", { title: panel.title })} onClick={() => onDelete(panel)}><IconTrash size={14} /></button>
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

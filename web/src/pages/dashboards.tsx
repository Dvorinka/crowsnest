import { IconLayoutGrid, IconPencil, IconPlus, IconShare, IconTrash, IconUpload } from "@tabler/icons-react";

import { Card, EmptyState, Seg } from "@/components/pennant/kit";
import { DASHBOARD_RANGES } from "@/lib/dashboard-helpers";
import { sanitizeText } from "@/lib/issues-helpers";
import { BoardModal, BuiltinsModal, ImportGrafanaModal, PanelModal } from "@/modules/dashboards/DashboardModals";
import { PanelCard } from "@/modules/dashboards/PanelCard";
import { ShareModal } from "@/modules/dashboards/ShareModal";
import { VariableControl } from "@/modules/dashboards/VariableControl";
import { useDashboardsController } from "@/modules/dashboards/useDashboardsController";

export { PublicDashboardPage } from "@/modules/dashboards/PublicDashboardPage";

export function DashboardsPage() {
  const c = useDashboardsController();
  if (c.loading) {
    return (
      <div className="page">
        <div className="ph"><div><h1>Dashboards</h1><p>Loading dashboards...</p></div></div>
      </div>
    );
  }
  if (c.loadError) {
    return (
      <div className="page">
        <div className="ph"><div><h1>Dashboards</h1><p>Could not load dashboards.</p></div></div>
        <div role="alert" className="callout down">{c.loadError instanceof Error ? c.loadError.message : "Could not load dashboards."}</div>
      </div>
    );
  }
  const {
    dashboards, active, viewMode, dashRange, setParam, setParams, variables, varOverrides, resolvedVars, setVariable, summary,
    panelsSorted, markers, stepSeconds, startSec, endSec, openCreateBoard, openEditBoard, removeBoard,
    openCreatePanel, openEditPanel, removePanel, commitLayout,
    boardForm, setBoardForm, submitBoard, boardPending,
    panelForm, setPanelForm, submitPanel, panelError, panelPending,
    shareOpen, setShareOpen, builtinsOpen, setBuiltinsOpen, builtinsQ, applyBuiltin,
    importOpen, setImportOpen, importJson, setImportJson, importUrl, setImportUrl, importToken, setImportToken,
    importDryRun, setImportDryRun, importResult, importError, importPending, runImport, setImportResult, setImportError,
  } = c;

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

      <BoardModal
        form={boardForm}
        setForm={setBoardForm}
        pending={boardPending}
        onClose={() => setBoardForm((f) => ({ ...f, open: false }))}
        onSubmit={(e) => void submitBoard(e)}
      />
      <PanelModal
        form={panelForm}
        setForm={setPanelForm}
        pending={panelPending}
        error={panelError}
        onClose={() => setPanelForm((f) => ({ ...f, open: false }))}
        onSubmit={(e) => void submitPanel(e)}
      />
      <BuiltinsModal
        open={builtinsOpen}
        onClose={() => setBuiltinsOpen(false)}
        builtinsQ={builtinsQ}
        applyBuiltin={applyBuiltin}
      />
      <ImportGrafanaModal
        open={importOpen}
        onClose={() => setImportOpen(false)}
        importJson={importJson}
        setImportJson={setImportJson}
        importUrl={importUrl}
        setImportUrl={setImportUrl}
        importToken={importToken}
        setImportToken={setImportToken}
        importDryRun={importDryRun}
        setImportDryRun={setImportDryRun}
        importError={importError}
        importResult={importResult}
        importPending={importPending}
        onSubmit={(e) => void runImport(e)}
      />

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

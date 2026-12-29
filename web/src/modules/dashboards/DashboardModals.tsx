import { Checkbox } from "@/components/ui/checkbox";
import { Select } from "@/components/ui/select";
import type { Dispatch, FormEvent, SetStateAction } from "react";

import type { useApplyBuiltinDashboard, useDashboardBuiltins, BuiltinDashboard, Dashboard, Panel } from "@/api/hooks";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { sanitizeText } from "@/lib/issues-helpers";
import { PANEL_KINDS } from "./constants";

export type BoardForm = {
  open: boolean;
  editing: Dashboard | null;
  name: string;
  description: string;
  tags: string;
  variables: string;
};

export type PanelForm = {
  open: boolean;
  editing: Panel | null;
  title: string;
  kind: string;
  query: string;
  unit: string;
  description: string;
  optionsText: string;
};

export type ImportResult = { created: number; updated: number; notes: string[]; dryRun: boolean };

export function BoardModal({
  form,
  setForm,
  onClose,
  onSubmit,
  pending,
}: {
  form: BoardForm;
  setForm: Dispatch<SetStateAction<BoardForm>>;
  onClose: () => void;
  onSubmit: (e: FormEvent) => void;
  pending: boolean;
}) {
  return (
    <Modal open={form.open} onClose={onClose} label={form.editing ? "Board settings" : "New dashboard"} className="add-host">
      <form onSubmit={onSubmit} style={{ padding: 22, display: "grid", gap: 12 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{form.editing ? "Board settings" : "New dashboard"}</h2>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>Name</span>
          <span className="input"><input value={form.name} onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))} maxLength={120} required aria-label="Dashboard name" /></span>
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>Description</span>
          <span className="input"><input value={form.description} onChange={(e) => setForm((f) => ({ ...f, description: e.target.value }))} maxLength={500} aria-label="Dashboard description" /></span>
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>Tags (comma separated)</span>
          <span className="input"><input value={form.tags} onChange={(e) => setForm((f) => ({ ...f, tags: e.target.value }))} aria-label="Dashboard tags" /></span>
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>Variables JSON (name, type, label, query, options, default, entity)</span>
          <textarea
            className="input-area"
            rows={6}
            value={form.variables}
            onChange={(e) => setForm((f) => ({ ...f, variables: e.target.value }))}
            aria-label="Dashboard variables JSON"
          />
        </label>
        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
          <button type="button" className="btn ghost" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn pri" disabled={!form.name.trim() || pending}>
            {pending ? "Saving..." : "Save dashboard"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

export function PanelModal({
  form,
  setForm,
  onClose,
  onSubmit,
  pending,
  error,
}: {
  form: PanelForm;
  setForm: Dispatch<SetStateAction<PanelForm>>;
  onClose: () => void;
  onSubmit: (e: FormEvent) => void;
  pending: boolean;
  error: string;
}) {
  return (
    <Modal open={form.open} onClose={onClose} label={form.editing ? "Edit panel" : "Add panel"} className="add-host">
      <form onSubmit={onSubmit} style={{ padding: 22, display: "grid", gap: 12 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{form.editing ? "Edit panel" : "Add panel"}</h2>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(160px, 1fr))", gap: 12 }}>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Title</span>
            <span className="input"><input value={form.title} onChange={(e) => setForm((f) => ({ ...f, title: e.target.value }))} maxLength={200} required aria-label="Panel title" /></span>
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Type</span>
            <Select className="mq-select" value={form.kind} onChange={(e) => setForm((f) => ({ ...f, kind: e.target.value }))} aria-label="Panel type">
              {PANEL_KINDS.map((k) => <option key={k.value} value={k.value}>{k.label}</option>)}
            </Select>
          </label>
        </div>
        {form.kind !== "text" && form.kind !== "note" && form.kind !== "section" && (
          <>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>PromQL query (use $variable or ${"${variable}"} inside queries)</span>
              <textarea className="input-area" rows={4} value={form.query} onChange={(e) => setForm((f) => ({ ...f, query: e.target.value }))} aria-label="PromQL query" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Unit</span>
              <span className="input"><input value={form.unit} onChange={(e) => setForm((f) => ({ ...f, unit: e.target.value }))} placeholder="%, bytes, s, ms" aria-label="Panel unit" /></span>
            </label>
          </>
        )}
        {(form.kind === "text" || form.kind === "note") && (
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{form.kind === "text" ? "Text" : "Options JSON (original Grafana panel is kept automatically)"}</span>
            <textarea className="input-area" rows={5} value={form.optionsText} onChange={(e) => setForm((f) => ({ ...f, optionsText: e.target.value }))} aria-label="Panel options" />
          </label>
        )}
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>Description</span>
          <span className="input"><input value={form.description} onChange={(e) => setForm((f) => ({ ...f, description: e.target.value }))} maxLength={500} aria-label="Panel description" /></span>
        </label>
        {error && <p role="alert" className="callout down" style={{ margin: 0 }}>{error}</p>}
        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
          <button type="button" className="btn ghost" onClick={onClose}>Cancel</button>
          <button type="submit" className="btn pri" disabled={!form.title.trim() || pending}>
            {pending ? "Saving..." : "Save panel"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

export function BuiltinsModal({
  open,
  onClose,
  builtinsQ,
  applyBuiltin,
}: {
  open: boolean;
  onClose: () => void;
  builtinsQ: ReturnType<typeof useDashboardBuiltins>;
  applyBuiltin: ReturnType<typeof useApplyBuiltinDashboard>;
}) {
  const { toast } = useApp();
  return (
    <Modal open={open} onClose={onClose} label="Built-in dashboards" className="add-host">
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
          <button type="button" className="btn" onClick={onClose}>Close</button>
        </div>
      </div>
    </Modal>
  );
}

export function ImportGrafanaModal({
  open,
  onClose,
  importJson,
  setImportJson,
  importUrl,
  setImportUrl,
  importToken,
  setImportToken,
  importDryRun,
  setImportDryRun,
  importError,
  importResult,
  importPending,
  onSubmit,
}: {
  open: boolean;
  onClose: () => void;
  importJson: string;
  setImportJson: (value: string) => void;
  importUrl: string;
  setImportUrl: (value: string) => void;
  importToken: string;
  setImportToken: (value: string) => void;
  importDryRun: boolean;
  setImportDryRun: (value: boolean) => void;
  importError: string;
  importResult: ImportResult | null;
  importPending: boolean;
  onSubmit: (e: FormEvent) => void;
}) {
  return (
    <Modal open={open} onClose={onClose} label="Import Grafana dashboard" className="add-host">
      <form onSubmit={onSubmit} style={{ padding: 22, display: "grid", gap: 12 }}>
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
          <Checkbox checked={importDryRun} onCheckedChange={(checked) => setImportDryRun(checked === true)} />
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
          <button type="button" className="btn ghost" onClick={onClose}>Close</button>
          <button type="submit" className="btn pri" disabled={importPending || (!importJson.trim() && !importUrl.trim())}>
            {importPending ? "Importing..." : importDryRun ? "Run dry run" : "Import"}
          </button>
        </div>
      </form>
    </Modal>
  );
}

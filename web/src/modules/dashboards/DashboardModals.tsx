import { Checkbox } from "@/components/ui/checkbox";
import { Select } from "@/components/ui/select";
import type { Dispatch, FormEvent, SetStateAction } from "react";

import type { useApplyBuiltinDashboard, useDashboardBuiltins, BuiltinDashboard, Dashboard, Panel } from "@/api/hooks";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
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
  const { t } = useTranslate();
  return (
    <Modal open={form.open} onClose={onClose} label={form.editing ? t("dashboard.boardSettings") : t("dashboard.newDashboard")} className="add-host">
      <form onSubmit={onSubmit} style={{ padding: 22, display: "grid", gap: 12 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{form.editing ? t("dashboard.boardSettings") : t("dashboard.newDashboard")}</h2>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>{t("dashboard.name")}</span>
          <span className="input"><input value={form.name} onChange={(e) => setForm((f) => ({ ...f, name: e.target.value }))} maxLength={120} required aria-label={t("dashboard.dashboardNameAria")} /></span>
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>{t("dashboard.description")}</span>
          <span className="input"><input value={form.description} onChange={(e) => setForm((f) => ({ ...f, description: e.target.value }))} maxLength={500} aria-label={t("dashboard.dashboardDescriptionAria")} /></span>
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>{t("dashboard.tagsComma")}</span>
          <span className="input"><input value={form.tags} onChange={(e) => setForm((f) => ({ ...f, tags: e.target.value }))} aria-label={t("dashboard.dashboardTagsAria")} /></span>
        </label>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>{t("dashboard.variablesJson")}</span>
          <textarea
            className="input-area"
            rows={6}
            value={form.variables}
            onChange={(e) => setForm((f) => ({ ...f, variables: e.target.value }))}
            aria-label={t("dashboard.dashboardVariablesAria")}
          />
        </label>
        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
          <button type="button" className="btn ghost" onClick={onClose}>{t("common.cancel")}</button>
          <button type="submit" className="btn pri" disabled={!form.name.trim() || pending}>
            {pending ? t("common.saving") : t("dashboard.saveDashboard")}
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
  const { t } = useTranslate();
  return (
    <Modal open={form.open} onClose={onClose} label={form.editing ? t("dashboard.editPanel") : t("dashboard.addPanel")} className="add-host">
      <form onSubmit={onSubmit} style={{ padding: 22, display: "grid", gap: 12 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{form.editing ? t("dashboard.editPanel") : t("dashboard.addPanel")}</h2>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(160px, 1fr))", gap: 12 }}>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{t("dashboard.title")}</span>
            <span className="input"><input value={form.title} onChange={(e) => setForm((f) => ({ ...f, title: e.target.value }))} maxLength={200} required aria-label={t("dashboard.panelTitleAria")} /></span>
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{t("dashboard.type")}</span>
            <Select className="mq-select" value={form.kind} onChange={(e) => setForm((f) => ({ ...f, kind: e.target.value }))} aria-label={t("dashboard.panelTypeAria")}>
              {PANEL_KINDS.map((k) => <option key={k.value} value={k.value}>{t(k.labelKey)}</option>)}
            </Select>
          </label>
        </div>
        {form.kind !== "text" && form.kind !== "note" && form.kind !== "section" && (
          <>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>{t("dashboard.promqlQuery")}</span>
              <textarea className="input-area" rows={4} value={form.query} onChange={(e) => setForm((f) => ({ ...f, query: e.target.value }))} aria-label={t("dashboard.promqlQueryAria")} />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>{t("dashboard.unit")}</span>
              <span className="input"><input value={form.unit} onChange={(e) => setForm((f) => ({ ...f, unit: e.target.value }))} placeholder="%, bytes, s, ms" aria-label={t("dashboard.panelUnitAria")} /></span>
            </label>
          </>
        )}
        {(form.kind === "text" || form.kind === "note") && (
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{form.kind === "text" ? t("dashboard.text") : t("dashboard.optionsJson")}</span>
            <textarea className="input-area" rows={5} value={form.optionsText} onChange={(e) => setForm((f) => ({ ...f, optionsText: e.target.value }))} aria-label={t("dashboard.panelOptionsAria")} />
          </label>
        )}
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>{t("dashboard.description")}</span>
          <span className="input"><input value={form.description} onChange={(e) => setForm((f) => ({ ...f, description: e.target.value }))} maxLength={500} aria-label={t("dashboard.panelDescriptionAria")} /></span>
        </label>
        {error && <p role="alert" className="callout down" style={{ margin: 0 }}>{error}</p>}
        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
          <button type="button" className="btn ghost" onClick={onClose}>{t("common.cancel")}</button>
          <button type="submit" className="btn pri" disabled={!form.title.trim() || pending}>
            {pending ? t("common.saving") : t("dashboard.savePanel")}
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
  const { t } = useTranslate();
  return (
    <Modal open={open} onClose={onClose} label={t("dashboard.builtinsTitle")} className="add-host">
      <div style={{ padding: 22, display: "grid", gap: 12 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{t("dashboard.builtinsTitle")}</h2>
        <p className="sub" style={{ margin: 0 }}>{t("dashboard.builtinsDesc")}</p>
        {builtinsQ.isPending ? (
          <p className="sub" role="status">{t("dashboard.loadingBuiltins")}</p>
        ) : builtinsQ.error ? (
          <p role="alert" className="callout down">{builtinsQ.error instanceof Error ? builtinsQ.error.message : t("dashboard.loadBuiltinsError")}</p>
        ) : (builtinsQ.data ?? []).map((b: BuiltinDashboard) => (
          <div key={b.id} style={{ display: "flex", gap: 10, alignItems: "center", flexWrap: "wrap", padding: "10px 12px", borderRadius: 8, background: "var(--raise-2)" }}>
            <span style={{ minWidth: 0, flex: 1 }}>
              <b>{sanitizeText(b.name, 120)}</b>
              <span className="sub" style={{ display: "block" }}>{sanitizeText(b.description, 240)} · {t("dashboard.panelsCount", { count: b.panelCount })}</span>
            </span>
            <button
              type="button"
              className="btn sm"
              disabled={applyBuiltin.isPending}
              onClick={() => applyBuiltin.mutate(b.id, {
                onSuccess: (res) => toast(t("dashboard.builtinApplied", { created: res.created, updated: res.updated }), { tone: "up" }),
                onError: (err) => toast(err instanceof Error ? err.message : t("dashboard.applyBuiltinError"), { tone: "down" }),
              })}
            >
              {t("dashboard.addBoard")}
            </button>
          </div>
        ))}
        <div style={{ display: "flex", justifyContent: "flex-end" }}>
          <button type="button" className="btn" onClick={onClose}>{t("common.close")}</button>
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
  const { t } = useTranslate();
  return (
    <Modal open={open} onClose={onClose} label={t("dashboard.importTitle")} className="add-host">
      <form onSubmit={onSubmit} style={{ padding: 22, display: "grid", gap: 12 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{t("dashboard.importTitle")}</h2>
        <p className="sub" style={{ margin: 0 }}>{t("dashboard.importDesc")}</p>
        <label className="grid gap-1.5 text-[13px] font-medium">
          <span>{t("dashboard.dashboardJson")}</span>
          <textarea className="input-area" rows={6} value={importJson} onChange={(e) => setImportJson(e.target.value)} aria-label={t("dashboard.grafanaJsonAria")} />
        </label>
        <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(180px, 1fr))", gap: 12 }}>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{t("dashboard.dashboardUrl")}</span>
            <span className="input"><input value={importUrl} onChange={(e) => setImportUrl(e.target.value)} placeholder="https://grafana.example/api/dashboards/uid/..." aria-label={t("dashboard.grafanaUrlAria")} /></span>
          </label>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{t("dashboard.readToken")}</span>
            <span className="input"><input type="password" value={importToken} onChange={(e) => setImportToken(e.target.value)} aria-label={t("dashboard.grafanaTokenAria")} /></span>
          </label>
        </div>
        <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
          <Checkbox checked={importDryRun} onCheckedChange={(checked) => setImportDryRun(checked === true)} />
          {t("dashboard.dryRunNote")}
        </label>
        {importError && <p role="alert" className="callout down" style={{ margin: 0 }}>{importError}</p>}
        {importResult && (
          <div className="callout" role="status" style={{ margin: 0 }}>
            {importResult.dryRun ? t("dashboard.dryRun") : t("dashboard.imported")}: {t("dashboard.resultCreatedUpdated", { created: importResult.created, updated: importResult.updated, suffix: importResult.dryRun ? "" : t("dashboard.resultSuffix") })}. {t("dashboard.warningsCount", { count: importResult.notes.length })}
            {importResult.notes.length > 0 && (
              <ul style={{ margin: "8px 0 0", paddingLeft: 18 }}>
                {importResult.notes.map((n, i) => <li key={i}>{sanitizeText(n, 300)}</li>)}
              </ul>
            )}
          </div>
        )}
        <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
          <button type="button" className="btn ghost" onClick={onClose}>{t("common.close")}</button>
          <button type="submit" className="btn pri" disabled={importPending || (!importJson.trim() && !importUrl.trim())}>
            {importPending ? t("settings.importing") : importDryRun ? t("dashboard.runDryRun") : t("dashboard.importAction")}
          </button>
        </div>
      </form>
    </Modal>
  );
}

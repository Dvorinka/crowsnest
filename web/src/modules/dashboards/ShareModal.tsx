import { Select } from "@/components/ui/select";
import { IconCopy, IconDeviceTv, IconLink } from "@tabler/icons-react";
import { useEffect, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { useCreateDashboardShare, useDashboardShares, useRevokeDashboardShare, type Dashboard, type DashboardShare } from "@/api/hooks";
import { Pennant } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { tvSharePath } from "@/lib/dashboard-helpers";
import { useTranslate } from "@/lib/i18n";
import { sanitizeText } from "@/lib/issues-helpers";

export function ShareModal({ open, onClose, dashboard, variables }: { open: boolean; onClose: () => void; dashboard: Dashboard; variables: Record<string, string> }) {
  const { toast } = useApp();
  const { t } = useTranslate();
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
    navigator.clipboard?.writeText(text).then(() => toast(message)).catch(() => toast(t("dashboard.copyFailed")));
  };

  const create = async (e: FormEvent) => {
    e.preventDefault();
    try {
      const res = await createShare.mutateAsync({ id: dashboard.id, body: { label: label.trim(), variables: fixed } });
      setCreatedToken(res.token);
      setLabel("");
      toast(t("dashboard.shareCreated"), { tone: "up" });
    } catch (err) {
      toast(err instanceof Error ? err.message : t("dashboard.shareCreateError"), { tone: "down" });
    }
  };

  const revoke = (sh: DashboardShare) => {
    revokeShare.mutate({ id: sh.id, dashboardId: dashboard.id }, {
      onSuccess: () => toast(t("dashboard.shareRevoked"), { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : t("dashboard.shareRevokeError"), { tone: "down" }),
    });
  };

  return (
    <Modal open={open} onClose={onClose} label={t("dashboard.shareTitle")} className="add-host">
      <div style={{ padding: 22, display: "grid", gap: 14 }}>
        <h2 style={{ margin: 0, fontSize: 18, fontWeight: 600 }}>{t("dashboard.shareTitle")}</h2>
        <p className="sub" style={{ margin: 0 }}>{t("dashboard.shareDesc")}</p>
        <form onSubmit={(e) => void create(e)} style={{ display: "grid", gap: 10 }}>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>{t("dashboard.label")}</span>
            <span className="input"><input value={label} onChange={(e) => setLabel(e.target.value)} maxLength={120} placeholder={t("dashboard.shareLabelPlaceholder")} aria-label={t("dashboard.shareLabelAria")} /></span>
          </label>
          {(dashboard.variables ?? []).length > 0 && (
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))", gap: 10 }}>
              {(dashboard.variables ?? []).map((v) => (
                <label key={v.name} className="grid gap-1.5 text-[13px] font-medium">
                  <span>{v.label || v.name}</span>
                  {v.type === "custom" || v.type === "interval" ? (
                    <Select className="mq-select" value={fixed[v.name] ?? ""} onChange={(e) => setFixed((f) => ({ ...f, [v.name]: e.target.value }))} aria-label={t("dashboard.fixedVar", { name: v.name })}>
                      {(v.options ?? []).map((opt) => <option key={opt} value={opt}>{opt}</option>)}
                    </Select>
                  ) : (
                    <span className="input"><input value={fixed[v.name] ?? ""} onChange={(e) => setFixed((f) => ({ ...f, [v.name]: e.target.value }))} maxLength={200} aria-label={t("dashboard.fixedVar", { name: v.name })} /></span>
                  )}
                </label>
              ))}
            </div>
          )}
          <div style={{ display: "flex", justifyContent: "flex-end" }}>
            <button type="submit" className="btn pri" disabled={createShare.isPending}>
              <IconLink size={14} />
              {createShare.isPending ? t("common.creating") : t("dashboard.createShareLink")}
            </button>
          </div>
        </form>
        {createdToken && (
          <div className="card" style={{ padding: 12, display: "grid", gap: 8 }}>
            <span className="sub">{t("dashboard.newTvLink")}</span>
            <div className="code">
              <pre className="mono" role="region" aria-label={t("dashboard.tvLinkAria")} tabIndex={0} style={{ whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>{tvUrl}</pre>
              <button type="button" className="icon-btn" aria-label={t("dashboard.copyTvLinkAria")} onClick={() => copy(tvUrl, t("dashboard.tvLinkCopied"))}><IconCopy size={15} /></button>
            </div>
            <div style={{ display: "flex", gap: 8 }}>
              <Link className="btn sm" to={tvSharePath(createdToken)} target="_blank" rel="noreferrer">
                <IconDeviceTv size={14} />
                {t("dashboard.openTvView")}
              </Link>
            </div>
          </div>
        )}
        <div>
          <h3 className="sub" style={{ margin: "0 0 6px" }}>{t("dashboard.existingLinks")}</h3>
          {sharesQ.isPending ? (
            <p className="sub" role="status">{t("dashboard.loadingLinks")}</p>
          ) : sharesQ.error ? (
            <p role="alert" className="callout down">{sharesQ.error instanceof Error ? sharesQ.error.message : t("dashboard.loadLinksError")}</p>
          ) : shares.length === 0 ? (
            <p className="sub" style={{ margin: 0 }}>{t("dashboard.noLinks")}</p>
          ) : (
            <ul style={{ listStyle: "none", padding: 0, margin: 0, display: "grid", gap: 6 }}>
              {shares.map((sh) => (
                <li key={sh.id} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 10px", borderRadius: 8, background: "var(--raise-2)" }}>
                  <Pennant status={sh.revokedAt ? "off" : "up"} size={12} />
                  <span className="mono sub">{sanitizeText(sh.tokenPrefix, 16)}…</span>
                  <span>{sanitizeText(sh.label || t("dashboard.untitledLink"), 120)}</span>
                  <span className="sub">{sh.revokedAt ? t("dashboard.revokedAt", { time: new Date(sh.revokedAt).toLocaleString() }) : t("dashboard.createdAt", { time: new Date(sh.createdAt).toLocaleString() })}</span>
                  <span className="grow" />
                  {!sh.revokedAt && (
                    <button type="button" className="btn sm ghost" style={{ color: "var(--red)" }} disabled={revokeShare.isPending} onClick={() => revoke(sh)}>
                      {t("dashboard.revoke")}
                    </button>
                  )}
                </li>
              ))}
            </ul>
          )}
        </div>
        <div style={{ display: "flex", justifyContent: "flex-end" }}>
          <button type="button" className="btn" onClick={onClose}>{t("common.close")}</button>
        </div>
      </div>
    </Modal>
  );
}

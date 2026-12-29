import { Select } from "@/components/ui/select";
import { IconCopy, IconDeviceTv, IconLink } from "@tabler/icons-react";
import { useEffect, useState, type FormEvent } from "react";
import { Link } from "react-router";

import { useCreateDashboardShare, useDashboardShares, useRevokeDashboardShare, type Dashboard, type DashboardShare } from "@/api/hooks";
import { Pennant } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { tvSharePath } from "@/lib/dashboard-helpers";
import { sanitizeText } from "@/lib/issues-helpers";

export function ShareModal({ open, onClose, dashboard, variables }: { open: boolean; onClose: () => void; dashboard: Dashboard; variables: Record<string, string> }) {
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
                    <Select className="mq-select" value={fixed[v.name] ?? ""} onChange={(e) => setFixed((f) => ({ ...f, [v.name]: e.target.value }))} aria-label={`Fixed ${v.name}`}>
                      {(v.options ?? []).map((opt) => <option key={opt} value={opt}>{opt}</option>)}
                    </Select>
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

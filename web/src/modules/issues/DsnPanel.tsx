import { IconCopy, IconPlus, IconRefresh, IconTrash } from "@tabler/icons-react";
import { useState, type FormEvent } from "react";

import {
  useCreateErrorKey,
  useDeleteErrorKey,
  useErrorKeys,
  useRotateErrorKey,
  useUpdateErrorKey,
  type ErrorKey,
} from "@/api/hooks";
import { Card, Pennant, Seg } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { buildDsn, formatCount, formatWhen, sdkSnippets, shortKey } from "@/lib/issues-helpers";

export function DsnPanel() {
  const app = useApp();
  const { toast } = app;
  const keysQuery = useErrorKeys();
  const createKey = useCreateErrorKey();
  const rotateKey = useRotateErrorKey();
  const updateKey = useUpdateErrorKey();
  const deleteKey = useDeleteErrorKey();
  const [creating, setCreating] = useState(false);
  const [newPublicKey, setNewPublicKey] = useState("");
  const [newRateLimit, setNewRateLimit] = useState("");
  const [created, setCreated] = useState<ErrorKey | null>(null);

  const keys = keysQuery.data ?? [];
  const origin = typeof window !== "undefined" ? window.location.origin : "";

  const copyText = (text: string, message: string) => {
    navigator.clipboard?.writeText(text).then(() => toast(message)).catch(() => toast("Could not copy automatically. Select the text and copy it."));
  };

  const onCreate = async (e: FormEvent) => {
    e.preventDefault();
    try {
      const key = await createKey.mutateAsync({
        publicKey: newPublicKey.trim() || undefined,
        rateLimitPerMin: newRateLimit ? Number(newRateLimit) : undefined,
      });
      setCreated(key);
      setNewPublicKey("");
      setNewRateLimit("");
    } catch {
      // The mutation error is rendered below.
    }
  };

  const onDelete = async (k: ErrorKey) => {
    if (!(await app.confirm({ title: `Delete DSN key ${shortKey(k.publicKey)}?`, body: "SDKs using this key will stop delivering events immediately.", action: "Delete", danger: true }))) return;
    deleteKey.mutate(k.id, {
      onSuccess: () => toast("DSN key deleted.", { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : "Could not delete the key.", { tone: "down" }),
    });
  };

  const onRotate = async (k: ErrorKey) => {
    if (!(await app.confirm({ title: `Rotate ${shortKey(k.publicKey)}?`, body: "The previous public key stops working immediately. Update your SDKs with the new DSN.", action: "Rotate", danger: true }))) return;
    rotateKey.mutate(k.id, {
      onSuccess: () => toast("Key rotated. Update your SDK configuration.", { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : "Could not rotate the key.", { tone: "down" }),
    });
  };

  return (
    <Card
      title="DSN keys"
      sub="Public keys your SDKs use to send error events. The DSN contains no secret."
      action={
        <button type="button" className="btn pri sm" onClick={() => { setCreating(true); setCreated(null); createKey.reset(); }}>
          <IconPlus size={14} />
          New key
        </button>
      }
      pad={false}
    >
      {keysQuery.isPending ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>Loading keys...</p>
      ) : keysQuery.error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {keysQuery.error instanceof Error ? keysQuery.error.message : "Could not load DSN keys."}
        </div>
      ) : keys.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>
          No DSN keys yet. Create one and add the DSN to your SDK to start receiving error events.
        </p>
      ) : (
        <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
          {keys.map((k) => {
            const dsn = buildDsn(origin, k.dsnProjectId, k.publicKey);
            return (
              <li key={k.id} style={{ padding: "12px 16px", borderTop: "1px solid var(--line)", display: "grid", gap: 8 }}>
                <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                  <Pennant status={k.enabled ? "up" : "off"} size={12} />
                  <span className="mono" style={{ fontWeight: 550 }}>{shortKey(k.publicKey)}</span>
                  <span className={`pill ${k.enabled ? "up" : ""}`}>{k.enabled ? "Enabled" : "Disabled"}</span>
                  <span className="sub">project {k.dsnProjectId}</span>
                  <span className="sub">{formatCount(k.rateLimitPerMin)}/min</span>
                  {k.lastUsedAt && <span className="sub">last used {formatWhen(k.lastUsedAt, Date.now())}</span>}
                  <span style={{ flex: 1 }} />
                  <button
                    type="button"
                    className="btn sm ghost"
                    disabled={updateKey.isPending}
                    onClick={() => updateKey.mutate({ id: k.id, body: { enabled: !k.enabled } }, {
                      onSuccess: () => toast(k.enabled ? "Key disabled." : "Key enabled.", { tone: "up" }),
                      onError: (err) => toast(err instanceof Error ? err.message : "Could not update the key.", { tone: "down" }),
                    })}
                  >
                    {k.enabled ? "Disable" : "Enable"}
                  </button>
                  <button type="button" className="btn sm ghost" disabled={rotateKey.isPending} onClick={() => void onRotate(k)}>
                    <IconRefresh size={13} />
                    Rotate
                  </button>
                  <button type="button" className="btn sm ghost" style={{ color: "var(--red)" }} disabled={deleteKey.isPending} onClick={() => void onDelete(k)}>
                    <IconTrash size={13} />
                    Delete
                  </button>
                </div>
              <div style={{ display: "grid", gap: 6 }}>
                <div className="code">
                  <pre className="mono" role="region" aria-label={`DSN for key ${shortKey(k.publicKey)}`} tabIndex={0}>{dsn}</pre>
                  <button type="button" className="icon-btn" aria-label="Copy DSN" onClick={() => copyText(dsn, "DSN copied.")}>
                    <IconCopy size={15} />
                  </button>
                </div>
                <SdkSetup dsn={dsn} onCopy={copyText} />
              </div>
              </li>
            );
          })}
        </ul>
      )}

      <Modal open={creating} onClose={() => { setCreating(false); setCreated(null); }} label="New DSN key" className="add-host">
        <div style={{ padding: 22 }}>
          {created ? (
            <>
              <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>DSN key created</h2>
              <p className="dim" style={{ margin: "0 0 14px" }}>
                Add this DSN to your SDK. It contains only the public key, no secret.
              </p>
              <div className="code">
                <pre className="mono" role="region" aria-label="New DSN" tabIndex={0}>
                  {buildDsn(origin, created.dsnProjectId, created.publicKey)}
                </pre>
                <button
                  type="button"
                  className="icon-btn"
                  aria-label="Copy DSN"
                  onClick={() => copyText(buildDsn(origin, created.dsnProjectId, created.publicKey), "DSN copied.")}
                >
                  <IconCopy size={15} />
                </button>
              </div>
              <SdkSetup dsn={buildDsn(origin, created.dsnProjectId, created.publicKey)} onCopy={copyText} />
              <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 18 }}>
                <button type="button" className="btn pri" onClick={() => { setCreating(false); setCreated(null); }}>Close</button>
              </div>
            </>
          ) : (
            <form onSubmit={(e) => void onCreate(e)}>
              <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>New DSN key</h2>
              <p className="dim" style={{ margin: "0 0 14px" }}>
                Leave the public key empty to generate one. The key is safe to ship in client SDKs.
              </p>
              <div style={{ display: "grid", gap: 12 }}>
                <div className="grid gap-1.5 text-[13px] font-medium">
                  <span>Public key (optional)</span>
                  <label className="input">
                    <input
                      value={newPublicKey}
                      onChange={(e) => setNewPublicKey(e.target.value)}
                      placeholder="Generated if empty"
                      maxLength={128}
                      aria-label="Public key"
                    />
                  </label>
                </div>
                <div className="grid gap-1.5 text-[13px] font-medium">
                  <span>Rate limit per minute (optional)</span>
                  <label className="input">
                    <input
                      type="number"
                      value={newRateLimit}
                      onChange={(e) => setNewRateLimit(e.target.value)}
                      placeholder="600"
                      min={1}
                      max={1000000}
                      aria-label="Rate limit per minute"
                    />
                  </label>
                </div>
              </div>
              {createKey.error ? (
                <p role="alert" className="callout down" style={{ marginTop: 12 }}>
                  {createKey.error instanceof Error ? createKey.error.message : "Could not create the key."}
                </p>
              ) : null}
              <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 18 }}>
                <button type="button" className="btn ghost" onClick={() => setCreating(false)}>Cancel</button>
                <button type="submit" className="btn pri" disabled={createKey.isPending}>
                  {createKey.isPending ? "Creating..." : "Create key"}
                </button>
              </div>
            </form>
          )}
        </div>
      </Modal>
    </Card>
  );
}

function SdkSetup({ dsn, onCopy }: { dsn: string; onCopy: (text: string, message: string) => void }) {
  const snippets = sdkSnippets(dsn);
  const [active, setActive] = useState(snippets[0]?.id ?? "browser");
  const current = snippets.find((s) => s.id === active) ?? snippets[0] ?? { id: "browser", label: "Browser", code: "" };
  return (
    <div style={{ display: "grid", gap: 8 }}>
      <Seg
        size="sm"
        label="SDK platform"
        items={snippets.map((s) => ({ value: s.id, label: s.label }))}
        value={active}
        onChange={setActive}
      />
      <div className="code">
        <pre className="mono" role="region" aria-label={`${current.label} SDK snippet`} tabIndex={0}>{current.code}</pre>
        <button type="button" className="icon-btn" aria-label={`Copy ${current.label} SDK snippet`} onClick={() => onCopy(current.code, "Snippet copied.")}>
          <IconCopy size={15} />
        </button>
      </div>
    </div>
  );
}

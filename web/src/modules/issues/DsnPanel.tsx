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
import { useTranslate } from "@/lib/i18n";
import { buildDsn, formatCount, formatWhen, sdkSnippets, shortKey } from "@/lib/issues-helpers";

export function DsnPanel() {
  const app = useApp();
  const { toast } = app;
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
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
    navigator.clipboard?.writeText(text).then(() => toast(message)).catch(() => toast(t("connect.copyFailed")));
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
    if (!(await app.confirm({ title: t("issues.deleteKeyTitle", { key: shortKey(k.publicKey) }), body: t("issues.deleteKeyBody"), action: t("common.delete"), danger: true }))) return;
    deleteKey.mutate(k.id, {
      onSuccess: () => toast(t("issues.keyDeleted"), { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : t("issues.keyDeleteError"), { tone: "down" }),
    });
  };

  const onRotate = async (k: ErrorKey) => {
    if (!(await app.confirm({ title: t("issues.rotateTitle", { key: shortKey(k.publicKey) }), body: t("issues.rotateBody"), action: t("issues.rotate"), danger: true }))) return;
    rotateKey.mutate(k.id, {
      onSuccess: () => toast(t("issues.keyRotated"), { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : t("issues.keyRotateError"), { tone: "down" }),
    });
  };

  return (
    <Card
      title={t("issues.dsnKeys")}
      sub={t("issues.dsnSub")}
      action={
        <button type="button" className="btn pri sm" onClick={() => { setCreating(true); setCreated(null); createKey.reset(); }}>
          <IconPlus size={14} />
          {t("issues.newKey")}
        </button>
      }
      pad={false}
    >
      {keysQuery.isPending ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>{t("issues.loadingKeys")}</p>
      ) : keysQuery.error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {keysQuery.error instanceof Error ? keysQuery.error.message : t("issues.loadKeysError")}
        </div>
      ) : keys.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>
          {t("issues.noDsnKeys")}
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
                  <span className={`pill ${k.enabled ? "up" : ""}`}>{k.enabled ? t("common.enabled") : t("common.disabled")}</span>
                  <span className="sub">{t("issues.projectBadge", { id: k.dsnProjectId })}</span>
                  <span className="sub">{formatCount(k.rateLimitPerMin, locale)}/min</span>
                  {k.lastUsedAt && <span className="sub">{t("issues.lastUsed", { when: formatWhen(k.lastUsedAt, Date.now(), t, locale) })}</span>}
                  <span style={{ flex: 1 }} />
                  <button
                    type="button"
                    className="btn sm ghost"
                    disabled={updateKey.isPending}
                    onClick={() => updateKey.mutate({ id: k.id, body: { enabled: !k.enabled } }, {
                      onSuccess: () => toast(k.enabled ? t("issues.keyDisabled") : t("issues.keyEnabled"), { tone: "up" }),
                      onError: (err) => toast(err instanceof Error ? err.message : t("issues.keyUpdateError"), { tone: "down" }),
                    })}
                  >
                    {k.enabled ? t("issues.disableBtn") : t("issues.enableBtn")}
                  </button>
                  <button type="button" className="btn sm ghost" disabled={rotateKey.isPending} onClick={() => void onRotate(k)}>
                    <IconRefresh size={13} />
                    {t("issues.rotate")}
                  </button>
                  <button type="button" className="btn sm ghost" style={{ color: "var(--red)" }} disabled={deleteKey.isPending} onClick={() => void onDelete(k)}>
                    <IconTrash size={13} />
                    {t("common.delete")}
                  </button>
                </div>
              <div style={{ display: "grid", gap: 6 }}>
                <div className="code">
                  <pre className="mono" role="region" aria-label={t("issues.dsnAria", { key: shortKey(k.publicKey) })} tabIndex={0}>{dsn}</pre>
                  <button type="button" className="icon-btn" aria-label={t("issues.copyDsn")} onClick={() => copyText(dsn, t("issues.dsnCopied"))}>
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

      <Modal open={creating} onClose={() => { setCreating(false); setCreated(null); }} label={t("issues.newDsnKey")} className="add-host">
        <div style={{ padding: 22 }}>
          {created ? (
            <>
              <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>{t("issues.dsnCreated")}</h2>
              <p className="dim" style={{ margin: "0 0 14px" }}>
                {t("issues.dsnCreatedBody")}
              </p>
              <div className="code">
                <pre className="mono" role="region" aria-label={t("issues.newDsnAria")} tabIndex={0}>
                  {buildDsn(origin, created.dsnProjectId, created.publicKey)}
                </pre>
                <button
                  type="button"
                  className="icon-btn"
                  aria-label={t("issues.copyDsn")}
                  onClick={() => copyText(buildDsn(origin, created.dsnProjectId, created.publicKey), t("issues.dsnCopied"))}
                >
                  <IconCopy size={15} />
                </button>
              </div>
              <SdkSetup dsn={buildDsn(origin, created.dsnProjectId, created.publicKey)} onCopy={copyText} />
              <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 18 }}>
                <button type="button" className="btn pri" onClick={() => { setCreating(false); setCreated(null); }}>{t("common.close")}</button>
              </div>
            </>
          ) : (
            <form onSubmit={(e) => void onCreate(e)}>
              <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>{t("issues.newDsnKey")}</h2>
              <p className="dim" style={{ margin: "0 0 14px" }}>
                {t("issues.newDsnBody")}
              </p>
              <div style={{ display: "grid", gap: 12 }}>
                <div className="grid gap-1.5 text-[13px] font-medium">
                  <span>{t("issues.publicKeyOptional")}</span>
                  <label className="input">
                    <input
                      value={newPublicKey}
                      onChange={(e) => setNewPublicKey(e.target.value)}
                      placeholder={t("issues.generatedIfEmpty")}
                      maxLength={128}
                      aria-label={t("issues.publicKey")}
                    />
                  </label>
                </div>
                <div className="grid gap-1.5 text-[13px] font-medium">
                  <span>{t("issues.rateLimitOptional")}</span>
                  <label className="input">
                    <input
                      type="number"
                      value={newRateLimit}
                      onChange={(e) => setNewRateLimit(e.target.value)}
                      placeholder="600"
                      min={1}
                      max={1000000}
                      aria-label={t("issues.rateLimit")}
                    />
                  </label>
                </div>
              </div>
              {createKey.error ? (
                <p role="alert" className="callout down" style={{ marginTop: 12 }}>
                  {createKey.error instanceof Error ? createKey.error.message : t("issues.keyCreateError")}
                </p>
              ) : null}
              <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 18 }}>
                <button type="button" className="btn ghost" onClick={() => setCreating(false)}>{t("common.cancel")}</button>
                <button type="submit" className="btn pri" disabled={createKey.isPending}>
                  {createKey.isPending ? t("common.creating") : t("issues.createKey")}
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
  const { t } = useTranslate();
  const snippets = sdkSnippets(dsn, t);
  const [active, setActive] = useState(snippets[0]?.id ?? "browser");
  const current = snippets.find((s) => s.id === active) ?? snippets[0] ?? { id: "browser", label: t("issues.sdkBrowser"), code: "" };
  return (
    <div style={{ display: "grid", gap: 8 }}>
      <Seg
        size="sm"
        label={t("issues.sdkPlatform")}
        items={snippets.map((s) => ({ value: s.id, label: s.label }))}
        value={active}
        onChange={setActive}
      />
      <div className="code">
        <pre className="mono" role="region" aria-label={t("issues.snippetAria", { label: current.label })} tabIndex={0}>{current.code}</pre>
        <button type="button" className="icon-btn" aria-label={t("issues.copySnippetAria", { label: current.label })} onClick={() => onCopy(current.code, t("issues.snippetCopied"))}>
          <IconCopy size={15} />
        </button>
      </div>
    </div>
  );
}

import { IconCloud, IconCloudCheck } from "@tabler/icons-react";
import { useEffect, useState } from "react";

import {
  useCloudflareConnection,
  useCloudflareZones,
  useDeleteCloudflareConnection,
  useImportCloudflareZones,
  useSaveCloudflareConnection,
} from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Checkbox } from "@/components/ui/checkbox";
import { Input } from "@/components/ui/input";
import { formatDate, parseDate } from "@/lib/format";
import { useTranslate } from "@/lib/i18n";

/** Cloudflare: one read-only token lists zones and imports them as tracked domains. */
export function CloudflarePanel() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-GB";
  const app = useApp();
  const connQ = useCloudflareConnection();
  const connected = connQ.data?.configured === true;
  const zonesQ = useCloudflareZones(connected);
  const save = useSaveCloudflareConnection();
  const disconnect = useDeleteCloudflareConnection();
  const importZones = useImportCloudflareZones();
  const [token, setToken] = useState("");
  const [apiBase, setApiBase] = useState("");
  const [editing, setEditing] = useState(false);
  const [picked, setPicked] = useState<Set<string>>(new Set());

  useEffect(() => {
    if (!connected) setPicked(new Set());
  }, [connected]);

  const zones = zonesQ.data ?? [];
  const available = zones.filter((z) => !z.imported);
  const toggle = (id: string, on: boolean) => {
    setPicked((prev) => {
      const next = new Set(prev);
      if (on) next.add(id);
      else next.delete(id);
      return next;
    });
  };

  const onSave = async () => {
    const trimmed = token.trim();
    if (!trimmed) return;
    try {
      await save.mutateAsync({ token: trimmed, apiBase: apiBase.trim() || undefined });
      setToken("");
      setApiBase("");
      setEditing(false);
      app.toast(t("domains.cfConnectedToast"), { tone: "up" });
    } catch {
      /* error shown below */
    }
  };

  const onDisconnect = async () => {
    if (!(await app.confirm({ title: t("domains.cfDisconnectTitle"), body: t("domains.cfDisconnectBody"), action: t("domains.cfDisconnect"), danger: true }))) return;
    await disconnect.mutateAsync();
    app.toast(t("domains.cfDisconnected"), { tone: "up" });
  };

  const onImport = async () => {
    const zoneIds = [...picked].filter((id) => available.some((z) => z.id === id));
    if (!zoneIds.length) return;
    try {
      const res = await importZones.mutateAsync(zoneIds);
      app.toast(t("domains.cfImportDone", { created: res.imported.length, skipped: res.skipped.length }), { tone: res.imported.length ? "up" : "down" });
      setPicked(new Set());
    } catch (err) {
      app.toast(err instanceof Error ? err.message : t("domains.cfImportFailed"), { tone: "down" });
    }
  };

  const form = (
    <div style={{ display: "grid", gap: 10 }}>
      <label className="grid gap-1.5 text-[13px] font-medium">
        {t("domains.cfTokenLabel")}
        <Input
          type="password"
          value={token}
          onChange={(e) => setToken(e.target.value)}
          placeholder={t("domains.cfTokenPlaceholder")}
          autoComplete="off"
          maxLength={400}
        />
      </label>
      <label className="grid gap-1.5 text-[13px] font-medium">
        {t("domains.cfApiBaseLabel")}
        <Input
          value={apiBase}
          onChange={(e) => setApiBase(e.target.value)}
          placeholder="https://api.cloudflare.com/client/v4"
          maxLength={300}
        />
        <span className="sub" style={{ fontWeight: 400 }}>{t("domains.cfApiBaseHint")}</span>
      </label>
      {save.error && <p role="alert" className="callout down" style={{ margin: 0 }}>{save.error.message}</p>}
      <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
        <Button onClick={() => void onSave()} disabled={!token.trim() || save.isPending}>
          {save.isPending ? t("domains.cfSaving") : t("domains.cfConnect")}
        </Button>
        {connected && (
          <Button variant="outline" onClick={() => { setEditing(false); setToken(""); setApiBase(""); }}>
            {t("common.cancel")}
          </Button>
        )}
      </div>
    </div>
  );

  return (
    <Card
      title={
        <span className="inline-flex items-center gap-2">
          {connected ? <IconCloudCheck size={17} /> : <IconCloud size={17} />} {t("domains.cfTitle")}
        </span>
      }
      sub={t("domains.cfSub")}
      action={
        connected ? (
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            {!editing && (
              <Button variant="outline" size="sm" onClick={() => { setEditing(true); setApiBase(connQ.data?.apiBase ?? ""); }}>
                {t("domains.cfUpdateToken")}
              </Button>
            )}
            <Button variant="outline" size="sm" onClick={() => void onDisconnect()} disabled={disconnect.isPending}>
              {t("domains.cfDisconnect")}
            </Button>
          </div>
        ) : undefined
      }
    >
      {connQ.isPending ? (
        <p className="sub" role="status">{t("domains.cfLoading")}</p>
      ) : connQ.error ? (
        <p role="alert" className="callout down">{t("domains.cfConnError")}</p>
      ) : !connected ? (
        form
      ) : editing ? (
        form
      ) : (
        <div style={{ display: "grid", gap: 12 }}>
          <div style={{ display: "flex", gap: 10, flexWrap: "wrap", alignItems: "center" }} className="sub">
            <span>{t("domains.cfConnected")}</span>
            {connQ.data?.hint && <span className="tag mono">{t("domains.cfHint", { hint: connQ.data.hint })}</span>}
            <span>
              {connQ.data?.lastZoneSyncAt
                ? t("domains.cfLastSync", { time: formatDate(parseDate(connQ.data.lastZoneSyncAt), locale) })
                : t("domains.cfNeverSynced")}
            </span>
          </div>
          {connQ.data?.lastError && <p role="alert" className="callout warn" style={{ margin: 0 }}>{connQ.data.lastError}</p>}

          {zonesQ.isPending ? (
            <p className="sub" role="status">{t("domains.cfLoadingZones")}</p>
          ) : zonesQ.error ? (
            <p role="alert" className="callout down" style={{ margin: 0 }}>
              {zonesQ.error instanceof Error ? zonesQ.error.message : t("domains.cfZonesError")}
            </p>
          ) : zones.length === 0 ? (
            <p className="sub" style={{ margin: 0 }}>{t("domains.cfZonesEmpty")}</p>
          ) : (
            <>
              <div className="tw" style={{ border: "1px solid var(--line)", borderRadius: 10 }}>
                <table className="t">
                  <thead>
                    <tr>
                      <th scope="col" style={{ width: 36 }}><span className="sr-only">{t("domains.cfZones")}</span></th>
                      <th scope="col">{t("domains.cfColZone")}</th>
                      <th scope="col">{t("domains.cfColStatus")}</th>
                      <th scope="col" className="hide-sm">{t("domains.cfColNameservers")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {zones.map((zone) => (
                      <tr key={zone.id}>
                        <td>
                          <Checkbox
                            checked={zone.imported || picked.has(zone.id)}
                            disabled={zone.imported}
                            onCheckedChange={(checked) => toggle(zone.id, checked === true)}
                            aria-label={t("domains.cfSelectZone", { name: zone.name })}
                          />
                        </td>
                        <th scope="row">
                          <b>{zone.name}</b>
                          {zone.imported && <span className="pill up" style={{ marginLeft: 8 }}>{t("domains.cfTracked")}</span>}
                        </th>
                        <td>{zone.status}</td>
                        <td className="hide-sm mono sub">{(zone.nameServers ?? []).join(", ") || "-"}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
              <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                <Button onClick={() => void onImport()} disabled={picked.size === 0 || importZones.isPending}>
                  {importZones.isPending ? t("domains.cfImporting") : t("domains.cfImport", { count: picked.size })}
                </Button>
                <Button variant="outline" onClick={() => setPicked(new Set(available.map((z) => z.id)))} disabled={zonePickAll(available.length, picked.size)}>
                  {t("domains.cfPickAll")}
                </Button>
              </div>
            </>
          )}
        </div>
      )}
    </Card>
  );
}

function zonePickAll(available: number, picked: number) {
  return available === 0 || picked >= available;
}

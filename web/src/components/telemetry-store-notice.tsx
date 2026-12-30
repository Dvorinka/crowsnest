import { IconAlertTriangle } from "@tabler/icons-react";
import { Link } from "react-router";

import { useTelemetryStatus } from "@/api/hooks";
import { useTranslate } from "@/lib/i18n";

function fmtBytes(n: number): string {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GiB`;
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MiB`;
  if (n >= 1 << 10) return `${(n / (1 << 10)).toFixed(1)} KiB`;
  return `${n} B`;
}

/** Compact notice when the telemetry store passes 80% of its disk ceiling. */
export function TelemetryStoreNotice() {
  const { t, lang } = useTranslate();
  const statusQ = useTelemetryStatus();
  const store = statusQ.data?.store;
  if (!store || !store.available || !store.diskCeiling || store.diskCeiling <= 0) return null;
  const used = store.totalBytes ?? 0;
  if (used <= store.diskCeiling * 0.8) return null;
  const percent = Math.min(100, Math.round((used / store.diskCeiling) * 100));
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  return (
    <div className="callout warn" role="note">
      <div className="flex flex-wrap items-center gap-3">
        <IconAlertTriangle size={16} />
        <span style={{ minWidth: 0, flex: "1 1 260px" }}>
          <b>{t("components.telemetryStore.title")}</b>{" "}
          {t("components.telemetryStore.body", {
            used: fmtBytes(used),
            ceiling: fmtBytes(store.diskCeiling),
            percent: percent.toLocaleString(locale),
          })}
        </span>
        <Link className="btn sm" to="/settings?tab=modules">{t("components.telemetryStore.link")}</Link>
      </div>
    </div>
  );
}

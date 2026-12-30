import { Select } from "@/components/ui/select";
import { IconLock, IconRefresh } from "@tabler/icons-react";
import { useState } from "react";

import { ApiError } from "@/api/client";
import { useAdminAudit, type AuditEntry } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { EmptyState, Pennant } from "@/components/pennant/kit";
import { Section } from "@/components/status";
import { useTranslate } from "@/lib/i18n";
import { auditKindLabel, auditStatusTone, formatAuditMetadata } from "./audit-helpers";
import { selectClass } from "./shared";
import "./audit.css";

const KINDS: { value: string; labelKey: string }[] = [
  { value: "all", labelKey: "settings.auditKindAll" },
  { value: "config", labelKey: "settings.auditKindConfig" },
  { value: "mcp_write", labelKey: "settings.auditKindMcp" },
  { value: "sql_console", labelKey: "settings.auditKindSql" },
  { value: "proxmox", labelKey: "settings.auditKindProxmox" },
  { value: "deletion", labelKey: "settings.auditKindDeletion" },
];

const LIMIT = 100;

function timeLabel(iso: string, locale?: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(locale, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function AuditRow({ entry }: { entry: AuditEntry }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : undefined;
  const metadata = formatAuditMetadata(entry.metadata);
  const tone = auditStatusTone(entry.status || "");
  const rawStatus = (entry.status || "").toLowerCase();
  const status = !rawStatus
    ? t("common.unknown")
    : /ok|success|succeed|allowed|applied|completed|done/.test(rawStatus)
      ? t("components.enums.statusOk")
      : /deny|denied|forbid/.test(rawStatus)
        ? t("components.enums.statusDenied")
        : /fail|error|reject/.test(rawStatus)
          ? t("components.enums.statusError")
          : entry.status;
  return (
    <tr>
      <td className="audit-time" data-label={t("settings.colTime")}>
        <time dateTime={entry.at} title={entry.at}>
          {timeLabel(entry.at, locale)}
        </time>
      </td>
      <td data-label={t("settings.colKind")}>
        <span className="pill">{auditKindLabel(entry.kind, t)}</span>
      </td>
      <th scope="row" data-label={t("settings.colAction")}>
        <span className="audit-target" title={entry.action}>
          {entry.action || "-"}
        </span>
      </th>
      <td data-label={t("settings.colActor")}>
        <span className="audit-actor" title={entry.actorEmail ? `${entry.actorEmail} (${entry.actor})` : entry.actor}>
          {entry.actorEmail || entry.actor || "-"}
        </span>
        {entry.actorEmail && entry.actor && entry.actor !== entry.actorEmail && <span className="sub audit-actor mono">{entry.actor}</span>}
      </td>
      <td data-label={t("settings.colProjectTarget")}>
        <span className="audit-target" title={entry.target || entry.projectId}>
          {entry.target || "-"}
        </span>
        <span className="sub audit-target mono" title={entry.projectId}>
          {entry.projectId}
        </span>
      </td>
      <td data-label={t("settings.colStatus")}>
        <span className={tone === "off" ? "pill" : `pill ${tone}`}>
          <Pennant status={tone} size={11} />
          {status}
        </span>
      </td>
      <td data-label={t("settings.colDetail")}>
        {entry.detail ? (
          <span className="audit-detail" title={entry.detail}>
            {entry.detail}
          </span>
        ) : null}
        {metadata ? (
          <code className="audit-meta mono" title={metadata.full}>
            {metadata.summary}
          </code>
        ) : !entry.detail ? (
          <span className="sub">-</span>
        ) : null}
      </td>
    </tr>
  );
}

export function AuditSettings() {
  const { t } = useTranslate();
  const [kind, setKind] = useState("all");
  const query = useAdminAudit({ kind: kind === "all" ? undefined : kind, limit: LIMIT }, true);
  const entries = query.data ?? [];
  const forbidden = query.error instanceof ApiError && query.error.status === 403;

  return (
    <Section
      title={t("settings.auditTitle")}
      description={t("settings.auditDesc")}
      actions={
        <label className="audit-filter">
          <span>{t("common.kind")}</span>
          <Select
            className={selectClass}
            value={kind}
            onChange={(event) => setKind(event.target.value)}
            aria-label={t("settings.auditFilterAria")}
          >
            {KINDS.map((item) => (
              <option key={item.value} value={item.value}>
                {t(item.labelKey)}
              </option>
            ))}
          </Select>
        </label>
      }
    >
      {query.isPending ? (
        <p className="empty-line" role="status">
          {t("settings.auditLoading")}
        </p>
      ) : forbidden ? (
        <EmptyState icon={IconLock} title={t("settings.adminRequired")}>
          {t("settings.auditAdminBody")}
        </EmptyState>
      ) : query.error ? (
        <div className="callout down" role="alert">
          <p style={{ margin: "0 0 8px" }}>
            {query.error instanceof Error ? query.error.message : t("settings.auditLoadError")}
          </p>
          <Button type="button" size="sm" variant="outline" onClick={() => void query.refetch()}>
            <IconRefresh size={14} /> {t("common.tryAgain")}
          </Button>
        </div>
      ) : entries.length === 0 ? (
        <p className="empty-line">
          {kind === "all" ? t("settings.auditNoEntries") : t("settings.auditNoEntriesKind")}
        </p>
      ) : (
        <>
          <p className="sub audit-count">
            {entries.length === 1 ? t("settings.auditShowingOne") : t("settings.auditShowingMany", { count: entries.length })}
          </p>
          <div className="audit-table-wrap">
            <table className="t audit-table">
              <caption className="sr-only">{t("settings.auditCaption")}</caption>
              <thead>
                <tr>
                  <th scope="col">{t("settings.colTime")}</th>
                  <th scope="col">{t("settings.colKind")}</th>
                  <th scope="col">{t("settings.colAction")}</th>
                  <th scope="col">{t("settings.colActor")}</th>
                  <th scope="col">{t("settings.colProjectTarget")}</th>
                  <th scope="col">{t("settings.colStatus")}</th>
                  <th scope="col">{t("settings.colDetail")}</th>
                </tr>
              </thead>
              <tbody>
                {entries.map((entry) => (
                  <AuditRow key={entry.id} entry={entry} />
                ))}
              </tbody>
            </table>
          </div>
        </>
      )}
    </Section>
  );
}

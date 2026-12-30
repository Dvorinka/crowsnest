import { IconCopy, IconDatabase, IconPlayerPlay } from "@tabler/icons-react";
import { useState } from "react";

import { useActiveProjectId, useExecuteTelemetrySQL, useTelemetrySQLAudit, useTelemetryStatus } from "@/api/hooks";
import { Card, EmptyState, Pennant } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Section } from "@/components/status";
import { useTranslate } from "@/lib/i18n";

function fmtBytes(n: number): string {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GiB`;
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MiB`;
  if (n >= 1 << 10) return `${(n / (1 << 10)).toFixed(1)} KiB`;
  return `${n} B`;
}

export function StoreStatusSection() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const statusQ = useTelemetryStatus();
  const data = statusQ.data;
  if (!data) return null;
  const ch = data.clickhouse;
  const statusLabel = (status: string) => {
    if (status === "connected") return t("components.sqlConsole.statusConnected");
    if (status === "ready") return t("components.sqlConsole.statusReady");
    if (status === "loaded") return t("components.sqlConsole.statusLoaded");
    if (status === "configured") return t("components.sqlConsole.statusConfigured");
    if (status === "off") return t("components.sqlConsole.statusOff");
    if (status === "disabled") return t("components.sqlConsole.statusDisabled");
    if (status === "unavailable") return t("components.sqlConsole.statusUnavailable");
    return status;
  };
  return (
    <Section title={t("components.sqlConsole.storageTitle")} description={t("components.sqlConsole.storageDesc")}>
      <div className="kv kv-4" style={{ marginBottom: 12 }}>
        <div className="kv-i">
          <span className="sub">{t("components.sqlConsole.postgresControl")}</span>
          <b className="mono">{fmtBytes(data.postgres.sizeBytes)}</b>
          <span className="sub">{t("components.sqlConsole.retentionDays", { days: data.postgres.retentionDays })}</span>
        </div>
        <div className="kv-i">
          <span className="sub">{t("components.sqlConsole.metricsTsdb", { mode: data.metrics.mode })}</span>
          <b className="mono">{t("components.sqlConsole.seriesCount", { count: data.metrics.series.toLocaleString(locale) })}</b>
          <span className="sub">{t("components.sqlConsole.droppedCount", { count: data.metrics.droppedSeries.toLocaleString(locale) })}</span>
        </div>
        <div className="kv-i">
          <span className="sub">{t("components.sqlConsole.ingestSpool")}</span>
          <b className="mono">{t("components.sqlConsole.pendingBytes", { bytes: fmtBytes(data.spool.pendingBytes) })}</b>
          <span className="sub">{t("components.sqlConsole.drainedCount", { count: data.spool.drained.toLocaleString(locale) })}</span>
        </div>
        <div className="kv-i">
          <span className="sub">{t("components.sqlConsole.clickhouseTelemetry")}</span>
          <b className="flex items-center gap-1.5">
            <Pennant status={!ch.configured ? "off" : ch.available ? "up" : "down"} size={12} />
            {!ch.configured ? t("components.sqlConsole.notConfigured") : ch.available ? t("components.sqlConsole.connected") : t("components.sqlConsole.unavailable")}
          </b>
          <span className="sub">{ch.readOnlyUserConfigured ? t("components.sqlConsole.dedicatedReadOnly") : ch.configured ? t("components.sqlConsole.sessionReadonly") : t("components.sqlConsole.coreMode")}</span>
        </div>
      </div>

      {!ch.configured && (
        <p className="sub" style={{ margin: "0 0 8px" }}>
          {t("components.sqlConsole.chDisabledNote")}
        </p>
      )}
      {ch.configured && ch.tables.length > 0 && (
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("components.sqlConsole.chTable")}</th>
                <th scope="col" className="r">{t("components.sqlConsole.rows")}</th>
                <th scope="col" className="r">{t("components.sqlConsole.diskSize")}</th>
                <th scope="col" className="r">{t("components.sqlConsole.retention")}</th>
              </tr>
            </thead>
            <tbody>
              {ch.tables.map((tb) => (
                <tr key={tb.table}>
                  <th scope="row" className="mono">{tb.table}</th>
                  <td className="r mono tabular-nums">{tb.rows.toLocaleString(locale)}</td>
                  <td className="r mono tabular-nums">{fmtBytes(tb.bytesOnDisk)}</td>
                  <td className="r mono tabular-nums">{t("components.sqlConsole.days", { days: tb.retentionDays })}</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {(data.dependencies ?? []).length > 0 && (
        <div style={{ marginTop: 18 }}>
          <h4 className="dep-heading">{t("components.sqlConsole.depsTitle")}</h4>
          <p className="sub" style={{ margin: "0 0 10px" }}>
            {t("components.sqlConsole.depsDesc")}
          </p>
          <div className="tw">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("components.sqlConsole.dependency")}</th>
                  <th scope="col">{t("components.sqlConsole.category")}</th>
                  <th scope="col">{t("components.sqlConsole.status")}</th>
                  <th scope="col" className="hide-sm">{t("components.sqlConsole.notes")}</th>
                </tr>
              </thead>
              <tbody>
                {(data.dependencies ?? []).map((dep) => {
                  const categoryLabel =
                    dep.category === "self_contained"
                      ? t("components.sqlConsole.catSelfContained")
                      : dep.category === "external_required"
                        ? t("components.sqlConsole.catRequired")
                        : t("components.sqlConsole.catOptional");
                  const tone =
                    dep.status === "connected" || dep.status === "ready" || dep.status === "loaded" || dep.status === "configured"
                      ? "up"
                      : dep.status === "off" || dep.status === "disabled"
                        ? "off"
                        : "down";
                  return (
                    <tr key={dep.name}>
                      <th scope="row" className="mono">{dep.name}</th>
                      <td><span className={dep.category === "self_contained" ? "pill up" : dep.category === "external_required" ? "pill warn" : "pill off"}>{categoryLabel}</span></td>
                      <td><span className={`pill ${tone}`}>{statusLabel(dep.status)}</span></td>
                      <td className="hide-sm sub">{dep.detail}</td>
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </div>
      )}
    </Section>
  );
}

export function SQLConsoleSection() {
  const { toast } = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const projectId = useActiveProjectId();
  const statusQ = useTelemetryStatus();
  const run = useExecuteTelemetrySQL();
  const auditQ = useTelemetrySQLAudit(true);
  const [sql, setSql] = useState(`SELECT ServiceName, count() AS spans\nFROM otel_traces\nWHERE ProjectId = '${projectId || "proj_default"}'\nGROUP BY ServiceName\nORDER BY spans DESC\nLIMIT 25`);

  const ch = statusQ.data?.clickhouse;
  const presets = [
    { label: t("components.sqlConsole.presetSpans"), q: `SELECT ServiceName, count() AS spans FROM otel_traces WHERE ProjectId = '${projectId || "proj_default"}' GROUP BY ServiceName ORDER BY spans DESC LIMIT 25` },
    { label: t("components.sqlConsole.presetErrorLogs"), q: `SELECT Timestamp, ServiceName, SeverityText, Body FROM otel_logs WHERE ProjectId = '${projectId || "proj_default"}' AND upper(SeverityText) = 'ERROR' ORDER BY Timestamp DESC LIMIT 25` },
    { label: t("components.sqlConsole.presetDependencyErrors"), q: `SELECT DependencyType, DependencyTarget, sum(CallCount) AS calls, sum(ErrorCount) AS errors FROM dependency_metrics_1m WHERE ProjectId = '${projectId || "proj_default"}' GROUP BY DependencyType, DependencyTarget ORDER BY calls DESC LIMIT 25` },
  ];

  const toCSV = () => {
    if (!run.data) return "";
    const esc = (v: unknown) => `"${String(v ?? "").replaceAll('"', '""')}"`;
    return [
      run.data.columns.map((c) => esc(c.name)).join(","),
      ...run.data.rows.map((r) => r.map(esc).join(",")),
    ].join("\n");
  };

  return (
    <div className="stack" style={{ gap: 16 }}>
      <Section
        title={t("components.sqlConsole.sqlTitle")}
        description={t("components.sqlConsole.sqlDesc")}
      >
        {!ch?.configured ? (
          <EmptyState icon={IconDatabase} title={t("components.sqlConsole.chNotConfiguredTitle")}>
            {t("components.sqlConsole.chNotConfiguredBody")}
          </EmptyState>
        ) : (
          <div className="stack" style={{ gap: 12 }}>
            <div className="flex flex-wrap items-center gap-2">
              {presets.map((p) => (
                <Button key={p.label} size="sm" variant="outline" onClick={() => setSql(p.q)}>{p.label}</Button>
              ))}
              <span className="grow" />
              <span className={ch.readOnlyUserConfigured ? "pill up" : "pill warn"}>
                {ch.readOnlyUserConfigured ? t("components.sqlConsole.dbReadOnlyUser") : t("components.sqlConsole.connectionReadonly")}
              </span>
            </div>
            <textarea
              className="sql-editor mono"
              rows={6}
              value={sql}
              onChange={(e) => setSql(e.target.value)}
              aria-label={t("components.sqlConsole.sqlAria")}
              spellCheck={false}
            />
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" disabled={!sql.trim() || run.isPending || !ch.available} onClick={() => run.mutate({ sql, maxRows: 200 })}>
                <IconPlayerPlay size={14} /> {t("components.sqlConsole.runQuery")}
              </Button>
              {run.data && (
                <>
                  <span className="sub mono">
                    {t("components.sqlConsole.rowsTruncated", {
                      rows: run.data.rowCount.toLocaleString(locale),
                      truncated: run.data.truncated ? t("components.sqlConsole.truncatedSuffix") : "",
                      ms: run.data.elapsedMs.toLocaleString(locale),
                    })}
                  </span>
                  <span className="grow" />
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => void navigator.clipboard.writeText(JSON.stringify(run.data.rows, null, 2)).then(() => toast(t("components.sqlConsole.copiedJson")), () => toast(t("components.sqlConsole.copyFailed"), { tone: "warn" }))}
                  >
                    <IconCopy size={13} /> {t("components.sqlConsole.copyJson")}
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => void navigator.clipboard.writeText(toCSV()).then(() => toast(t("components.sqlConsole.copiedCsv")), () => toast(t("components.sqlConsole.copyFailed"), { tone: "warn" }))}
                  >
                    <IconCopy size={13} /> {t("components.sqlConsole.copyCsv")}
                  </Button>
                </>
              )}
            </div>
            {run.error && <p role="alert" className="text-[13px] text-danger-foreground">{run.error.message}</p>}
            {run.data && (
              <div className="tw" style={{ maxHeight: 380, overflow: "auto" }}>
                <table className="t">
                  <thead>
                    <tr>{run.data.columns.map((c) => <th scope="col" key={c.name} className="mono">{c.name}</th>)}</tr>
                  </thead>
                  <tbody>
                    {run.data.rows.map((r, ri) => (
                      <tr key={ri}>
                        {r.map((cell, ci) => <td key={ci} className="mono" style={{ maxWidth: 360, overflowWrap: "anywhere" }}>{cell === null ? "null" : typeof cell === "object" ? JSON.stringify(cell) : String(cell)}</td>)}
                      </tr>
                    ))}
                    {run.data.rows.length === 0 && <tr><td colSpan={Math.max(1, run.data.columns.length)} className="sub">{t("components.sqlConsole.noRows")}</td></tr>}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}
      </Section>

      <Card title={t("components.sqlConsole.auditTitle")} pad={false}>
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">{t("components.sqlConsole.auditTime")}</th>
                <th scope="col">{t("components.sqlConsole.auditActor")}</th>
                <th scope="col">{t("components.sqlConsole.auditStatus")}</th>
                <th scope="col">{t("components.sqlConsole.auditQuery")}</th>
              </tr>
            </thead>
            <tbody>
              {(auditQ.data ?? []).map((e) => {
                const d = (e.data ?? {}) as Record<string, unknown>;
                return (
                  <tr key={e.id}>
                    <td className="mono whitespace-nowrap">{new Date(e.createdAt).toLocaleString(locale)}</td>
                    <td className="mono">{String(d.actorEmail ?? d.actorUserId ?? "-")}</td>
                    <td><span className={d.status === "ok" ? "pill up" : "pill down"}>{String(d.status ?? "-")}</span></td>
                    <td className="mono" style={{ maxWidth: 440, overflowWrap: "anywhere" }}>{String(d.sql ?? "")}</td>
                  </tr>
                );
              })}
              {(auditQ.data ?? []).length === 0 && <tr><td colSpan={4} className="sub">{t("components.sqlConsole.auditEmpty")}</td></tr>}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}

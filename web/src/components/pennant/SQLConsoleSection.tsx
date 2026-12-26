import { IconCopy, IconDatabase, IconPlayerPlay } from "@tabler/icons-react";
import { useState } from "react";

import { useActiveProjectId, useExecuteTelemetrySQL, useTelemetrySQLAudit, useTelemetryStatus } from "@/api/hooks";
import { Card, EmptyState, Pennant } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Section } from "@/components/status";

function fmtBytes(n: number): string {
  if (n >= 1 << 30) return `${(n / (1 << 30)).toFixed(2)} GiB`;
  if (n >= 1 << 20) return `${(n / (1 << 20)).toFixed(1)} MiB`;
  if (n >= 1 << 10) return `${(n / (1 << 10)).toFixed(1)} KiB`;
  return `${n} B`;
}

export function StoreStatusSection() {
  const statusQ = useTelemetryStatus();
  const data = statusQ.data;
  if (!data) return null;
  const ch = data.clickhouse;
  return (
    <Section title="Storage and retention" description="Live footprint and retention across Postgres, the metrics TSDB, the disk spool, and optional ClickHouse.">
      <div className="kv kv-4" style={{ marginBottom: 12 }}>
        <div className="kv-i">
          <span className="sub">Postgres control plane</span>
          <b className="mono">{fmtBytes(data.postgres.sizeBytes)}</b>
          <span className="sub">{data.postgres.retentionDays}d retention</span>
        </div>
        <div className="kv-i">
          <span className="sub">Metrics TSDB ({data.metrics.mode})</span>
          <b className="mono">{data.metrics.series.toLocaleString("en-US")} series</b>
          <span className="sub">{data.metrics.droppedSeries.toLocaleString("en-US")} dropped</span>
        </div>
        <div className="kv-i">
          <span className="sub">Ingest spool</span>
          <b className="mono">{fmtBytes(data.spool.pendingBytes)} pending</b>
          <span className="sub">{data.spool.drained.toLocaleString("en-US")} drained</span>
        </div>
        <div className="kv-i">
          <span className="sub">ClickHouse telemetry</span>
          <b className="flex items-center gap-1.5">
            <Pennant status={!ch.configured ? "off" : ch.available ? "up" : "down"} size={12} />
            {!ch.configured ? "Not configured" : ch.available ? "Connected" : "Unavailable"}
          </b>
          <span className="sub">{ch.readOnlyUserConfigured ? "Dedicated read-only user" : ch.configured ? "Session readonly=1" : "Core mode active"}</span>
        </div>
      </div>

      {!ch.configured && (
        <p className="sub" style={{ margin: "0 0 8px" }}>
          Traces, Logs, Sessions and Analytics are hidden in the sidebar while CROWSNEST_CLICKHOUSE_URL is unset. Set it and run crowsnest migrate up (or docker compose --profile full up -d) to enable the telemetry plane.
        </p>
      )}
      {ch.configured && ch.tables.length > 0 && (
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">ClickHouse table</th>
                <th scope="col" className="r">Rows</th>
                <th scope="col" className="r">Disk size</th>
                <th scope="col" className="r">Retention</th>
              </tr>
            </thead>
            <tbody>
              {ch.tables.map((tb) => (
                <tr key={tb.table}>
                  <th scope="row" className="mono">{tb.table}</th>
                  <td className="r mono tabular-nums">{tb.rows.toLocaleString("en-US")}</td>
                  <td className="r mono tabular-nums">{fmtBytes(tb.bytesOnDisk)}</td>
                  <td className="r mono tabular-nums">{tb.retentionDays}d</td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      )}
      {(data.dependencies ?? []).length > 0 && (
        <div style={{ marginTop: 18 }}>
          <h4 className="dep-heading">Self-hosting and external dependencies</h4>
          <p className="sub" style={{ margin: "0 0 10px" }}>
            Only PostgreSQL is required outside the binary. Every other service is either self-contained or optional.
          </p>
          <div className="tw">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">Dependency</th>
                  <th scope="col">Category</th>
                  <th scope="col">Status</th>
                  <th scope="col" className="hide-sm">Notes</th>
                </tr>
              </thead>
              <tbody>
                {(data.dependencies ?? []).map((dep) => {
                  const categoryLabel =
                    dep.category === "self_contained"
                      ? "Self-contained"
                      : dep.category === "external_required"
                        ? "Required external"
                        : "Optional external";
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
                      <td><span className={`pill ${tone}`}>{dep.status}</span></td>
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
  const projectId = useActiveProjectId();
  const statusQ = useTelemetryStatus();
  const run = useExecuteTelemetrySQL();
  const auditQ = useTelemetrySQLAudit(true);
  const [sql, setSql] = useState(`SELECT ServiceName, count() AS spans\nFROM otel_traces\nWHERE ProjectId = '${projectId || "proj_default"}'\nGROUP BY ServiceName\nORDER BY spans DESC\nLIMIT 25`);

  const ch = statusQ.data?.clickhouse;
  const presets = [
    { label: "Spans by service", q: `SELECT ServiceName, count() AS spans FROM otel_traces WHERE ProjectId = '${projectId || "proj_default"}' GROUP BY ServiceName ORDER BY spans DESC LIMIT 25` },
    { label: "Recent error logs", q: `SELECT Timestamp, ServiceName, SeverityText, Body FROM otel_logs WHERE ProjectId = '${projectId || "proj_default"}' AND upper(SeverityText) = 'ERROR' ORDER BY Timestamp DESC LIMIT 25` },
    { label: "Dependency errors", q: `SELECT DependencyType, DependencyTarget, sum(CallCount) AS calls, sum(ErrorCount) AS errors FROM dependency_metrics_1m WHERE ProjectId = '${projectId || "proj_default"}' GROUP BY DependencyType, DependencyTarget ORDER BY calls DESC LIMIT 25` },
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
        title="Read-only SQL console"
        description="Owner and admin only. Queries run against ClickHouse with server-enforced read-only restrictions, 10s timeout, and a 200-row cap. Every query is audited."
      >
        {!ch?.configured ? (
          <EmptyState icon={IconDatabase} title="ClickHouse is not configured">
            Set CROWSNEST_CLICKHOUSE_URL and CROWSNEST_CLICKHOUSE_READ_URL to enable the read-only SQL console.
          </EmptyState>
        ) : (
          <div className="stack" style={{ gap: 12 }}>
            <div className="flex flex-wrap items-center gap-2">
              {presets.map((p) => (
                <Button key={p.label} size="sm" variant="outline" onClick={() => setSql(p.q)}>{p.label}</Button>
              ))}
              <span className="grow" />
              <span className={ch.readOnlyUserConfigured ? "pill up" : "pill warn"}>
                {ch.readOnlyUserConfigured ? "DB read-only user" : "Connection readonly=1"}
              </span>
            </div>
            <textarea
              className="sql-editor mono"
              rows={6}
              value={sql}
              onChange={(e) => setSql(e.target.value)}
              aria-label="Read-only SQL query"
              spellCheck={false}
            />
            <div className="flex flex-wrap items-center gap-2">
              <Button size="sm" disabled={!sql.trim() || run.isPending || !ch.available} onClick={() => run.mutate({ sql, maxRows: 200 })}>
                <IconPlayerPlay size={14} /> Run query
              </Button>
              {run.data && (
                <>
                  <span className="sub mono">{run.data.rowCount} rows{run.data.truncated ? " (truncated)" : ""} in {run.data.elapsedMs} ms</span>
                  <span className="grow" />
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => void navigator.clipboard.writeText(JSON.stringify(run.data.rows, null, 2)).then(() => toast("Copied JSON"), () => toast("Copy failed", { tone: "warn" }))}
                  >
                    <IconCopy size={13} /> Copy JSON
                  </Button>
                  <Button
                    size="sm"
                    variant="outline"
                    onClick={() => void navigator.clipboard.writeText(toCSV()).then(() => toast("Copied CSV"), () => toast("Copy failed", { tone: "warn" }))}
                  >
                    <IconCopy size={13} /> Copy CSV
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
                    {run.data.rows.length === 0 && <tr><td colSpan={Math.max(1, run.data.columns.length)} className="sub">No rows returned.</td></tr>}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}
      </Section>

      <Card title="Recent SQL audit log" pad={false}>
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <th scope="col">Time</th>
                <th scope="col">Actor</th>
                <th scope="col">Status</th>
                <th scope="col">Query</th>
              </tr>
            </thead>
            <tbody>
              {(auditQ.data ?? []).map((e) => {
                const d = (e.data ?? {}) as Record<string, unknown>;
                return (
                  <tr key={e.id}>
                    <td className="mono whitespace-nowrap">{new Date(e.createdAt).toLocaleString()}</td>
                    <td className="mono">{String(d.actorEmail ?? d.actorUserId ?? "-")}</td>
                    <td><span className={d.status === "ok" ? "pill up" : "pill down"}>{String(d.status ?? "-")}</span></td>
                    <td className="mono" style={{ maxWidth: 440, overflowWrap: "anywhere" }}>{String(d.sql ?? "")}</td>
                  </tr>
                );
              })}
              {(auditQ.data ?? []).length === 0 && <tr><td colSpan={4} className="sub">No SQL console executions recorded yet.</td></tr>}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}

import { Select } from "@/components/ui/select";
import { IconLock, IconRefresh } from "@tabler/icons-react";
import { useState } from "react";

import { ApiError } from "@/api/client";
import { useAdminAudit, type AuditEntry } from "@/api/hooks";
import { Button } from "@/components/ui/button";
import { EmptyState, Pennant } from "@/components/pennant/kit";
import { Section } from "@/components/status";
import { auditKindLabel, auditStatusTone, formatAuditMetadata } from "./audit-helpers";
import { selectClass } from "./shared";
import "./audit.css";

const KINDS: { value: string; label: string }[] = [
  { value: "all", label: "All kinds" },
  { value: "config", label: "Config" },
  { value: "mcp_write", label: "MCP writes" },
  { value: "sql_console", label: "SQL console" },
  { value: "proxmox", label: "Proxmox" },
  { value: "deletion", label: "Deletions" },
];

const LIMIT = 100;

function timeLabel(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toLocaleString(undefined, { month: "short", day: "numeric", hour: "2-digit", minute: "2-digit", second: "2-digit" });
}

function AuditRow({ entry }: { entry: AuditEntry }) {
  const metadata = formatAuditMetadata(entry.metadata);
  const tone = auditStatusTone(entry.status || "");
  const status = entry.status || "unknown";
  return (
    <tr>
      <td className="audit-time" data-label="Time">
        <time dateTime={entry.at} title={entry.at}>
          {timeLabel(entry.at)}
        </time>
      </td>
      <td data-label="Kind">
        <span className="pill">{auditKindLabel(entry.kind)}</span>
      </td>
      <th scope="row" data-label="Action">
        <span className="audit-target" title={entry.action}>
          {entry.action || "-"}
        </span>
      </th>
      <td data-label="Actor">
        <span className="audit-actor" title={entry.actorEmail ? `${entry.actorEmail} (${entry.actor})` : entry.actor}>
          {entry.actorEmail || entry.actor || "-"}
        </span>
        {entry.actorEmail && entry.actor && entry.actor !== entry.actorEmail && <span className="sub audit-actor mono">{entry.actor}</span>}
      </td>
      <td data-label="Project and target">
        <span className="audit-target" title={entry.target || entry.projectId}>
          {entry.target || "-"}
        </span>
        <span className="sub audit-target mono" title={entry.projectId}>
          {entry.projectId}
        </span>
      </td>
      <td data-label="Status">
        <span className={tone === "off" ? "pill" : `pill ${tone}`}>
          <Pennant status={tone} size={11} />
          {status}
        </span>
      </td>
      <td data-label="Detail and metadata">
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
  const [kind, setKind] = useState("all");
  const query = useAdminAudit({ kind: kind === "all" ? undefined : kind, limit: LIMIT }, true);
  const entries = query.data ?? [];
  const forbidden = query.error instanceof ApiError && query.error.status === 403;

  return (
    <Section
      title="Audit log"
      description="Privileged actions across config, MCP writes, SQL console, Proxmox and deletions. Secret-like metadata fields are hidden. Refreshes every 30 seconds."
      actions={
        <label className="audit-filter">
          <span>Kind</span>
          <Select
            className={selectClass}
            value={kind}
            onChange={(event) => setKind(event.target.value)}
            aria-label="Filter audit entries by kind"
          >
            {KINDS.map((item) => (
              <option key={item.value} value={item.value}>
                {item.label}
              </option>
            ))}
          </Select>
        </label>
      }
    >
      {query.isPending ? (
        <p className="empty-line" role="status">
          Loading audit entries...
        </p>
      ) : forbidden ? (
        <EmptyState icon={IconLock} title="Admin access required">
          Only owners and admins can view the audit log for this project.
        </EmptyState>
      ) : query.error ? (
        <div className="callout down" role="alert">
          <p style={{ margin: "0 0 8px" }}>
            {query.error instanceof Error ? query.error.message : "Could not load the audit log."}
          </p>
          <Button type="button" size="sm" variant="outline" onClick={() => void query.refetch()}>
            <IconRefresh size={14} /> Try again
          </Button>
        </div>
      ) : entries.length === 0 ? (
        <p className="empty-line">
          {kind === "all" ? "No audit entries yet. Privileged actions will appear here." : "No audit entries match this kind yet."}
        </p>
      ) : (
        <>
          <p className="sub audit-count">
            Showing {entries.length} {entries.length === 1 ? "entry" : "entries"}, newest first.
          </p>
          <div className="audit-table-wrap">
            <table className="t audit-table">
              <caption className="sr-only">Admin audit log</caption>
              <thead>
                <tr>
                  <th scope="col">Time</th>
                  <th scope="col">Kind</th>
                  <th scope="col">Action</th>
                  <th scope="col">Actor</th>
                  <th scope="col">Project and target</th>
                  <th scope="col">Status</th>
                  <th scope="col">Detail and metadata</th>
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

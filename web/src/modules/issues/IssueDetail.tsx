import { DateField } from "@/components/ui/date-time-field";
import { IconCheck, IconEyeOff, IconUserCheck, IconX } from "@tabler/icons-react";
import { useState, type FormEvent } from "react";

import { useIssue, useIssueAttachments, useUpdateIssue } from "@/api/hooks";
import { Pennant } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { useTranslate } from "@/lib/i18n";
import {
  formatCount,
  formatFileSize,
  formatFrameContext,
  formatWhen,
  ignoreUntilPresets,
  issueStatusTone,
  levelTone,
  parseTags,
  sanitizeText,
  summarizePayload,
  summarizeStacktrace,
} from "@/lib/issues-helpers";

export function IssueDetail({ id, onClose }: { id: string; onClose: () => void }) {
  const { toast } = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const detailQuery = useIssue(id);
  const attachmentsQuery = useIssueAttachments(id);
  const updateIssue = useUpdateIssue();
  const [assignId, setAssignId] = useState("");
  const [assignOpen, setAssignOpen] = useState(false);
  const [ignoreDate, setIgnoreDate] = useState("");
  const [ignoreOpen, setIgnoreOpen] = useState(false);

  const data = detailQuery.data;
  const issue = data?.issue;
  const events = data?.events ?? [];
  const now = Date.now();
  const statusLabel = (status: string) =>
    status === "unresolved" ? t("issues.statusUnresolved") : status === "resolved" ? t("issues.statusResolved") : status === "ignored" ? t("issues.statusIgnored") : status === "regressed" ? t("issues.statusRegressed") : status;
  const levelLabel = (level: string) =>
    level === "error" ? t("issues.levelError") : level === "fatal" ? t("issues.levelFatal") : level === "warning" ? t("issues.levelWarning") : level === "info" ? t("issues.levelInfo") : level;

  const act = (body: Parameters<typeof updateIssue.mutate>[0]["body"], msg: string) => {
    updateIssue.mutate(
      { id, body },
      {
        onSuccess: () => toast(msg, { tone: "up" }),
        onError: (err) => toast(err instanceof Error ? err.message : t("issues.updateError"), { tone: "down" }),
      },
    );
  };

  if (detailQuery.isPending) {
    return (
      <div className="insp">
        <p className="sub" role="status">{t("issues.loadingIssue")}</p>
      </div>
    );
  }
  if (detailQuery.error || !issue) {
    return (
      <div className="insp">
        <div role="alert" className="callout down">
          {detailQuery.error instanceof Error ? detailQuery.error.message : t("issues.loadIssueError")}
        </div>
        <button type="button" className="btn ghost" onClick={onClose}>{t("common.close")}</button>
      </div>
    );
  }

  const latestEvent = events[0];
  const frames = latestEvent ? summarizeStacktrace(latestEvent.stacktrace, t) : [];
  const tags = parseTags(issue.tags);
  const isOpen = issue.status === "unresolved" || issue.status === "regressed";
  const presets = ignoreUntilPresets(now, t);

  return (
    <div className="insp">
      <div className="insp-top">
        <span className="sub" style={{ flex: 1 }}>{t("issues.issue")}</span>
        <button type="button" className="icon-btn" aria-label={t("common.close")} onClick={onClose}>
          <IconX size={16} />
        </button>
      </div>

      <div>
        <div style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 10, flexWrap: "wrap" }}>
          <span className={`pill ${issueStatusTone(issue.status)}`}>
            <Pennant status={issueStatusTone(issue.status)} size={12} />
            {statusLabel(issue.status)}
          </span>
          <span className={`pill ${levelTone(issue.level)}`}>{levelLabel(issue.level)}</span>
          <span className="pill mono">{issue.id}</span>
          {issue.assignedUserId && (
            <span className="pill">
              <IconUserCheck size={13} />
              {sanitizeText(issue.assignedUserId, 40)}
            </span>
          )}
        </div>
        <h2 className="insp-name">{sanitizeText(issue.title, 300)}</h2>
        <p className="dim" style={{ margin: "6px 0 0" }}>
          <span className="mono">{sanitizeText(issue.culprit, 200)}</span>
          {issue.platform && <>, {sanitizeText(issue.platform, 40)}</>}
        </p>
      </div>

      <div className="stats" style={{ gridTemplateColumns: "repeat(2, minmax(0,1fr))" }}>
        {[
          [t("issues.events"), formatCount(issue.eventCount, locale)],
          [t("issues.users"), issue.userCount > 0 ? formatCount(issue.userCount, locale) : "-"],
          [t("issues.firstSeen"), formatWhen(issue.firstSeenAt, now, t, locale)],
          [t("issues.lastSeenLabel"), formatWhen(issue.lastSeenAt, now, t, locale)],
        ].map(([k, v]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd>{v}</dd>
          </div>
        ))}
      </div>

      <div className="insp-actions">
        {isOpen ? (
          <>
            <button
              type="button"
              className="btn pri"
              disabled={updateIssue.isPending}
              onClick={() => act({ status: "resolved" }, t("issues.resolvedToast"))}
            >
              <IconCheck size={15} />
              {t("issues.resolveBtn")}
            </button>
            <button
              type="button"
              className="btn"
              disabled={updateIssue.isPending}
              onClick={() => act({ status: "resolved", resolveInNextRelease: true }, t("issues.resolveNextToast"))}
            >
              {t("issues.resolveNext")}
            </button>
            <button type="button" className="btn" onClick={() => setIgnoreOpen((v) => !v)} aria-expanded={ignoreOpen}>
              <IconEyeOff size={15} />
              {t("issues.ignore")}
            </button>
            <button type="button" className="btn ghost" onClick={() => setAssignOpen((v) => !v)} aria-expanded={assignOpen}>
              <IconUserCheck size={15} />
              {issue.assignedUserId ? t("issues.reassign") : t("issues.assignBtn")}
            </button>
          </>
        ) : (
          <button
            type="button"
            className="btn"
            disabled={updateIssue.isPending}
            onClick={() => act({ status: "unresolved" }, t("issues.reopenedToast"))}
          >
            {t("issues.reopen")}
          </button>
        )}
      </div>

      {ignoreOpen && isOpen && (
        <div className="card" style={{ padding: 14, display: "grid", gap: 10 }}>
          <span className="sub">{t("issues.ignoreUntil")}</span>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            {presets.map((p) => (
              <button
                key={p.label}
                type="button"
                className="btn sm"
                disabled={updateIssue.isPending}
                onClick={() => { act({ ignoreUntil: p.until }, t("issues.ignoredToast", { label: p.label })); setIgnoreOpen(false); }}
              >
                {p.label}
              </button>
            ))}
          </div>
          <form
            style={{ display: "flex", gap: 8, alignItems: "center" }}
            onSubmit={(e: FormEvent) => {
              e.preventDefault();
              if (!ignoreDate) return;
              const until = new Date(`${ignoreDate}T23:59:59Z`).toISOString();
              act({ ignoreUntil: until }, t("issues.ignoredUntil", { date: ignoreDate }));
              setIgnoreOpen(false);
              setIgnoreDate("");
            }}
          >
            <div style={{ flex: 1 }}>
              <DateField
                value={ignoreDate}
                onChange={(e) => setIgnoreDate(e.target.value)}
                aria-label={t("issues.ignoreUntilAria")}
                min={new Date(now).toISOString().slice(0, 10)}
                className="w-full"
              />
            </div>
            <button type="submit" className="btn sm" disabled={!ignoreDate || updateIssue.isPending}>
              {t("issues.setDate")}
            </button>
          </form>
          {issue.ignoreUntil && (
            <button
              type="button"
              className="btn sm ghost"
              disabled={updateIssue.isPending}
              onClick={() => { act({ clearIgnoreUntil: true, status: "unresolved" }, t("issues.ignoreCleared")); setIgnoreOpen(false); }}
            >
              {t("issues.clearIgnore", { time: formatWhen(issue.ignoreUntil, now, t, locale) })}
            </button>
          )}
        </div>
      )}

      {assignOpen && (
        <div className="card" style={{ padding: 14, display: "grid", gap: 10 }}>
          <span className="sub">{t("issues.assigneeId")}</span>
          <form
            style={{ display: "flex", gap: 8 }}
            onSubmit={(e: FormEvent) => {
              e.preventDefault();
              const v = assignId.trim();
              if (!v) return;
              act({ assignedUserId: v }, t("issues.assignedToast", { id: v }));
              setAssignOpen(false);
              setAssignId("");
            }}
          >
            <label className="input" style={{ flex: 1 }}>
              <input
                value={assignId}
                onChange={(e) => setAssignId(e.target.value)}
                placeholder="user-id"
                aria-label={t("issues.assigneeId")}
                maxLength={100}
              />
            </label>
            <button type="submit" className="btn sm" disabled={!assignId.trim() || updateIssue.isPending}>
              {t("issues.assignBtn")}
            </button>
          </form>
          {issue.assignedUserId && (
            <button
              type="button"
              className="btn sm ghost"
              disabled={updateIssue.isPending}
              onClick={() => { act({ clearAssignee: true }, t("issues.assigneeCleared")); setAssignOpen(false); }}
            >
              {t("issues.clearAssignee")}
            </button>
          )}
        </div>
      )}

      {updateIssue.error && (
        <div role="alert" className="callout down">
          {updateIssue.error instanceof Error ? updateIssue.error.message : t("issues.updateError")}
        </div>
      )}

      {frames.length > 0 && (
        <div className="insp-sec">
          <h3 className="sub" style={{ margin: "0 0 8px" }}>{t("issues.stackTrace")}</h3>
          <ul className="frames">
            {frames.map((f, i) => (
              <li key={`${f.fn}-${f.line}-${i}`} data-lib={!f.inApp || undefined}>
                <span style={{ minWidth: 0 }}>
                  <span className="mono" style={{ color: "var(--text)" }}>{f.fn}</span>
                  <span className="mono muted" style={{ display: "block", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>
                    {f.file}{f.line > 0 ? `:${f.line}` : ""}
                  </span>
                  {f.context && (
                    <pre className="mono sub" style={{ margin: "4px 0 0", whiteSpace: "pre-wrap", overflowWrap: "anywhere" }}>
                      {formatFrameContext(f)}
                    </pre>
                  )}
                </span>
                {!f.inApp && <span className="sub" style={{ marginLeft: "auto" }}>{t("issues.library")}</span>}
              </li>
            ))}
          </ul>
        </div>
      )}

      {latestEvent && (
        <div className="insp-sec">
          <h3 className="sub" style={{ margin: "0 0 8px" }}>{t("issues.latestEvent")}</h3>
          <div style={{ display: "grid", gap: 6 }}>
            {latestEvent.message && <p style={{ margin: 0, fontSize: 13, overflowWrap: "anywhere" }}>{sanitizeText(latestEvent.message, 500)}</p>}
            {latestEvent.exceptionType && (
              <p className="mono" style={{ margin: 0, fontSize: 12.5, color: "var(--red)", overflowWrap: "anywhere" }}>
                {sanitizeText(latestEvent.exceptionType, 120)}: {sanitizeText(latestEvent.exceptionValue, 300)}
              </p>
            )}
            <p className="sub" style={{ margin: 0 }}>{summarizePayload(latestEvent.payload, t)}</p>
            <p className="sub mono" style={{ margin: 0 }}>
              {formatWhen(latestEvent.occurredAt, now, t, locale)}
              {latestEvent.release && t("issues.releaseSuffix", { release: sanitizeText(latestEvent.release, 40) })}
              {latestEvent.environment && `, ${sanitizeText(latestEvent.environment, 40)}`}
            </p>
          </div>
        </div>
      )}

      {tags.length > 0 && (
        <div className="insp-sec">
          <h3 className="sub" style={{ margin: "0 0 8px" }}>{t("common.tags")}</h3>
          <div style={{ display: "grid", gap: 10 }}>
            {tags.map(([k, vs]) => (
              <div key={k}>
                <div className="sub" style={{ marginBottom: 4 }}>{k}</div>
                <div style={{ display: "flex", gap: 6, flexWrap: "wrap" }}>
                  {vs.map(([v, pct]) => (
                    <span key={v} className="tag">
                      {v} {pct < 100 ? `${pct}%` : ""}
                    </span>
                  ))}
                </div>
              </div>
            ))}
          </div>
        </div>
      )}

      {(attachmentsQuery.data?.length ?? 0) > 0 && (
        <div className="insp-sec">
          <h3 className="sub" style={{ margin: "0 0 8px" }}>{t("issues.attachments", { count: attachmentsQuery.data?.length ?? 0 })}</h3>
          <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 6 }}>
            {attachmentsQuery.data?.map((att) => (
              <li key={att.id} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 12px", borderRadius: 8, background: "var(--raise-2)" }}>
                <span style={{ minWidth: 0, flex: 1 }}>
                  <span style={{ display: "block", fontSize: 13, overflowWrap: "anywhere" }}>{sanitizeText(att.filename, 200)}</span>
                  <span className="sub">{formatFileSize(att.sizeBytes)}{att.attachmentType ? `, ${sanitizeText(att.attachmentType, 40)}` : ""}</span>
                </span>
                <a className="btn sm" href={`/api/v1/attachments/${encodeURIComponent(att.id)}`} download={att.filename}>{t("issues.download")}</a>
              </li>
            ))}
          </ul>
        </div>
      )}

      <div className="insp-sec">
        <h3 className="sub" style={{ margin: "0 0 8px" }}>{t("issues.eventsWithCount", { count: events.length })}</h3>
        {events.length === 0 ? (
          <p className="sub" style={{ margin: 0 }}>{t("issues.noEvents")}</p>
        ) : (
          <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 6 }}>
            {events.map((ev) => (
              <li key={ev.id} style={{ padding: "8px 12px", borderRadius: 8, background: "var(--raise-2)" }}>
                <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                  <Pennant status={levelTone(ev.level)} size={12} />
                  <span className="mono" style={{ fontSize: 12 }}>{sanitizeText(ev.eventId, 40)}</span>
                  <span className="sub" style={{ marginLeft: "auto" }}>{formatWhen(ev.occurredAt, now, t, locale)}</span>
                </div>
                {ev.message && (
                  <p style={{ margin: "4px 0 0", fontSize: 12.5, color: "var(--text-2)", overflowWrap: "anywhere" }}>
                    {sanitizeText(ev.message, 200)}
                  </p>
                )}
              </li>
            ))}
          </ul>
        )}
      </div>
    </div>
  );
}

import { IconAlertTriangle, IconCheck, IconCopy, IconEyeOff, IconKey, IconPencil, IconPlus, IconRefresh, IconSearch, IconTrash, IconUserCheck, IconX } from "@tabler/icons-react";
import { useEffect, useMemo, useState, type FormEvent } from "react";
import { useApp } from "@/components/pennant/state";
import { Card, EmptyState, Pennant, Seg } from "@/components/pennant/kit";
import { Drawer, Modal } from "@/components/pennant/overlay";
import { QueryState } from "@/components/query-state";
import { useModuleEnabled } from "@/lib/modules";
import {
  useChannels,
  useCreateErrorKey,
  useCreateErrorRule,
  useDeleteErrorKey,
  useDeleteErrorRule,
  useErrorKeys,
  useErrorRules,
  useIssue,
  useIssueAttachments,
  useIssues,
  useReleases,
  useRotateErrorKey,
  useUpdateErrorKey,
  useUpdateErrorRule,
  useUpdateIssue,
  type ErrorKey,
  type ErrorRule,
  type Issue,
  type ReleaseHealth,
} from "@/api/hooks";
import {
  buildDsn,
  buildErrorRuleInput,
  buildIssueQuery,
  errorRuleKindLabel,
  errorRuleSummary,
  errorRuleTone,
  formatCount,
  formatFileSize,
  formatFrameContext,
  formatPercent,
  formatWhen,
  ignoreUntilPresets,
  issueStatusLabel,
  issueStatusTone,
  levelTone,
  parseTags,
  releaseHealthTone,
  sanitizeText,
  sdkSnippets,
  shortKey,
  summarizePayload,
  summarizeStacktrace,
  type IssueFilters,
} from "@/lib/issues-helpers";

type StatusFilter = "" | "unresolved" | "resolved" | "ignored" | "regressed";

const STATUS_OPTIONS: { value: StatusFilter; label: string }[] = [
  { value: "", label: "All" },
  { value: "unresolved", label: "Unresolved" },
  { value: "resolved", label: "Resolved" },
  { value: "ignored", label: "Ignored" },
  { value: "regressed", label: "Regressed" },
];

const LEVEL_OPTIONS = [
  { value: "", label: "All levels" },
  { value: "error", label: "Error" },
  { value: "fatal", label: "Fatal" },
  { value: "warning", label: "Warning" },
  { value: "info", label: "Info" },
];

export function IssuesPage() {
  const moduleOn = useModuleEnabled("issues");
  const [status, setStatus] = useState<StatusFilter>("unresolved");
  const [search, setSearch] = useState("");
  const [debouncedSearch, setDebouncedSearch] = useState("");
  const [level, setLevel] = useState("");
  const [environment, setEnvironment] = useState("");
  const [release, setRelease] = useState("");
  const [cursor, setCursor] = useState("");
  const [accum, setAccum] = useState<Issue[]>([]);
  const [selId, setSelId] = useState<string | null>(null);
  const [dsnOpen, setDsnOpen] = useState(false);
  const [rulesOpen, setRulesOpen] = useState(false);
  const [releasesOpen, setReleasesOpen] = useState(false);

  // Debounce the search input so we do not fire a query per keystroke.
  useEffect(() => {
    const t = setTimeout(() => setDebouncedSearch(search), 300);
    return () => clearTimeout(t);
  }, [search]);

  // Reset accumulated pages when any filter changes.
  useEffect(() => {
    setCursor("");
    setAccum([]);
  }, [status, debouncedSearch, level, environment, release]);

  const filters: IssueFilters = useMemo(
    () => ({ status, search: debouncedSearch, level, environment, release, cursor, limit: 50 }),
    [status, debouncedSearch, level, environment, release, cursor],
  );

  const listQuery = useIssues(buildIssueQuery(filters) as Parameters<typeof useIssues>[0], moduleOn);
  const issues = useMemo(() => {
    const page = listQuery.data?.issues ?? [];
    if (!cursor) return page;
    const seen = new Set(accum.map((i) => i.id));
    return [...accum, ...page.filter((i) => !seen.has(i.id))];
  }, [listQuery.data, cursor, accum]);

  const nextCursor = listQuery.data?.nextCursor ?? "";
  const hasMore = !!nextCursor;

  const loadMore = () => {
    if (!nextCursor) return;
    setAccum(issues);
    setCursor(nextCursor);
  };

  // j and k walk the list, like most issue trackers.
  useEffect(() => {
    const on = (e: KeyboardEvent) => {
      if ((e.target as HTMLElement).closest("input, textarea, select") || document.querySelector("dialog[open]") || e.ctrlKey || e.metaKey || e.altKey) return;
      if (e.key !== "j" && e.key !== "k") return;
      if (issues.length === 0) return;
      const at = selId ? issues.findIndex((i) => i.id === selId) : -1;
      const next = issues[Math.min(Math.max(at + (e.key === "j" ? 1 : -1), 0), issues.length - 1)];
      if (next) {
        setSelId(next.id);
        document.getElementById(`issue-${next.id}`)?.scrollIntoView({ block: "nearest" });
      }
    };
    addEventListener("keydown", on);
    return () => removeEventListener("keydown", on);
  }, [issues, selId]);

  const now = Date.now();
  const openCount = issues.filter((i) => i.status === "unresolved" || i.status === "regressed").length;

  const summary = listQuery.isPending
    ? "Loading issues..."
    : listQuery.error
      ? "Could not load issues."
      : issues.length === 0
        ? status === "unresolved"
          ? "No unresolved issues. New errors will appear here."
          : `No ${status || ""} issues match these filters.`
        : `${formatCount(issues.length)} ${issues.length === 1 ? "issue" : "issues"}${hasMore ? " loaded" : ""}${openCount > 0 && status === "" ? `, ${openCount} unresolved` : ""}.`;

  if (listQuery.isPending && issues.length === 0) {
    return (
      <div className="page">
        <div className="ph">
          <div>
            <h1>Issues</h1>
            <p>Loading issues...</p>
          </div>
        </div>
        <QueryState loading error={null}>{null}</QueryState>
      </div>
    );
  }

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Issues</h1>
          <p>{summary}</p>
        </div>
        <span className="grow" />
        <Seg
          label="Issue status"
          items={STATUS_OPTIONS.map((o) => ({ value: o.value, label: o.label }))}
          value={status}
          onChange={(v) => setStatus(v as StatusFilter)}
        />
        <button type="button" className="btn ghost" onClick={() => setReleasesOpen((v) => !v)} aria-expanded={releasesOpen}>
          Releases
        </button>
        <button type="button" className="btn ghost" onClick={() => setRulesOpen((v) => !v)} aria-expanded={rulesOpen}>
          <IconAlertTriangle size={15} />
          Rules
        </button>
        <button type="button" className="btn ghost" onClick={() => setDsnOpen((v) => !v)} aria-expanded={dsnOpen}>
          <IconKey size={15} />
          DSN keys
        </button>
      </div>

      {releasesOpen && (
        <ReleasesPanel
          onFilterRelease={(version) => {
            setRelease(version);
            setStatus("");
            setReleasesOpen(false);
          }}
        />
      )}
      {rulesOpen && <ErrorRulesPanel />}
      {dsnOpen && <DsnPanel />}

      <section className="card" style={{ overflow: "hidden" }}>
        <div className="toolbar">
          <label className="input" style={{ flex: 1, minWidth: 160 }}>
            <IconSearch size={15} />
            <input
              value={search}
              onChange={(e) => setSearch(e.target.value)}
              placeholder="Search title or culprit"
              aria-label="Search issues"
            />
            {search && (
              <button type="button" className="icon-btn" style={{ width: 22, height: 22 }} aria-label="Clear search" onClick={() => setSearch("")}>
                <IconX size={13} />
              </button>
            )}
          </label>
          <Seg
            size="sm"
            label="Level"
            items={LEVEL_OPTIONS.map((o) => ({ value: o.value, label: o.label }))}
            value={level}
            onChange={setLevel}
          />
          <label className="input" style={{ minWidth: 120 }}>
            <input
              value={environment}
              onChange={(e) => setEnvironment(e.target.value)}
              placeholder="Environment"
              aria-label="Filter by environment"
              style={{ width: 100 }}
            />
          </label>
          <label className="input" style={{ minWidth: 100 }}>
            <input
              value={release}
              onChange={(e) => setRelease(e.target.value)}
              placeholder="Release"
              aria-label="Filter by release"
              style={{ width: 80 }}
            />
          </label>
        </div>

        {listQuery.error ? (
          <div role="alert" className="callout down" style={{ margin: 16 }}>
            {listQuery.error instanceof Error ? listQuery.error.message : "Could not load issues."}
          </div>
        ) : issues.length === 0 ? (
          <EmptyState
            icon={IconSearch}
            title={status === "unresolved" ? "No unresolved issues" : "No issues match"}
            action={
              <button type="button" className="btn ghost" onClick={() => { setStatus(""); setSearch(""); setLevel(""); setEnvironment(""); setRelease(""); }}>
                Clear filters
              </button>
            }
          >
            {status === "unresolved"
              ? "Errors from your SDKs will be grouped here as they arrive. Set up a DSN key to start sending events."
              : "Try a different status or clear the search and filters."}
          </EmptyState>
        ) : (
          <>
            <ul className="issues" aria-label="Issues">
              {issues.map((it) => (
                <li key={it.id}>
                  <button
                    type="button"
                    id={`issue-${it.id}`}
                    className="issue"
                    aria-current={selId === it.id || undefined}
                    data-status={issueStatusTone(it.status)}
                    onClick={() => setSelId(it.id)}
                  >
                    <Pennant status={issueStatusTone(it.status)} size={14} />
                    <span style={{ minWidth: 0 }}>
                      <span className="issue-t">{sanitizeText(it.title, 160)}</span>
                      <span className="sub issue-w">{sanitizeText(it.culprit, 120)}</span>
                      <span className="issue-m">
                        <span className={`pill ${levelTone(it.level)}`} style={{ height: 20 }}>
                          {sanitizeText(it.level, 20)}
                        </span>
                        <span><b>{formatCount(it.eventCount)}</b> events</span>
                        {it.userCount > 0 && <span><b>{formatCount(it.userCount)}</b> users</span>}
                        <span>last seen {formatWhen(it.lastSeenAt, now)}</span>
                        {it.release && <span className="tag">{sanitizeText(it.release, 30)}</span>}
                        {it.environment && <span className="tag">{sanitizeText(it.environment, 30)}</span>}
                      </span>
                    </span>
                  </button>
                </li>
              ))}
            </ul>
            {hasMore && (
              <div style={{ padding: "12px 16px", borderTop: "1px solid var(--line)", textAlign: "center" }}>
                <button type="button" className="btn ghost" onClick={loadMore} disabled={listQuery.isFetching}>
                  {listQuery.isFetching ? "Loading..." : "Load more"}
                </button>
              </div>
            )}
            <p className="sub" style={{ margin: 0, padding: "10px 16px", borderTop: "1px solid var(--line)" }}>
              <kbd>j</kbd> <kbd>k</kbd> to open the next or previous issue
            </p>
          </>
        )}
      </section>

      <Drawer open={!!selId} onClose={() => setSelId(null)} label="Issue detail">
        {selId && <IssueDetail id={selId} onClose={() => setSelId(null)} />}
      </Drawer>
    </div>
  );
}

/*─────────────────────────────────────────────────────────────────────────────
  Issue detail drawer
─────────────────────────────────────────────────────────────────────────────*/

function IssueDetail({ id, onClose }: { id: string; onClose: () => void }) {
  const { toast } = useApp();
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

  const act = (body: Parameters<typeof updateIssue.mutate>[0]["body"], msg: string) => {
    updateIssue.mutate(
      { id, body },
      {
        onSuccess: () => toast(msg, { tone: "up" }),
        onError: (err) => toast(err instanceof Error ? err.message : "Could not update the issue.", { tone: "down" }),
      },
    );
  };

  if (detailQuery.isPending) {
    return (
      <div className="insp">
        <p className="sub" role="status">Loading issue...</p>
      </div>
    );
  }
  if (detailQuery.error || !issue) {
    return (
      <div className="insp">
        <div role="alert" className="callout down">
          {detailQuery.error instanceof Error ? detailQuery.error.message : "Could not load the issue."}
        </div>
        <button type="button" className="btn ghost" onClick={onClose}>Close</button>
      </div>
    );
  }

  const latestEvent = events[0];
  const frames = latestEvent ? summarizeStacktrace(latestEvent.stacktrace) : [];
  const tags = parseTags(issue.tags);
  const isOpen = issue.status === "unresolved" || issue.status === "regressed";
  const presets = ignoreUntilPresets(now);

  return (
    <div className="insp">
      <div className="insp-top">
        <span className="sub" style={{ flex: 1 }}>Issue</span>
        <button type="button" className="icon-btn" aria-label="Close" onClick={onClose}>
          <IconX size={16} />
        </button>
      </div>

      <div>
        <div style={{ display: "flex", gap: 8, alignItems: "center", marginBottom: 10, flexWrap: "wrap" }}>
          <span className={`pill ${issueStatusTone(issue.status)}`}>
            <Pennant status={issueStatusTone(issue.status)} size={12} />
            {issueStatusLabel(issue.status)}
          </span>
          <span className={`pill ${levelTone(issue.level)}`}>{sanitizeText(issue.level, 20)}</span>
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
          ["Events", formatCount(issue.eventCount)],
          ["Users", issue.userCount > 0 ? formatCount(issue.userCount) : "-"],
          ["First seen", formatWhen(issue.firstSeenAt, now)],
          ["Last seen", formatWhen(issue.lastSeenAt, now)],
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
              onClick={() => act({ status: "resolved" }, "Issue resolved. It reopens if it happens again.")}
            >
              <IconCheck size={15} />
              Resolve
            </button>
            <button
              type="button"
              className="btn"
              disabled={updateIssue.isPending}
              onClick={() => act({ status: "resolved", resolveInNextRelease: true }, "Issue will resolve in the next release.")}
            >
              Resolve in next release
            </button>
            <button type="button" className="btn" onClick={() => setIgnoreOpen((v) => !v)} aria-expanded={ignoreOpen}>
              <IconEyeOff size={15} />
              Ignore
            </button>
            <button type="button" className="btn ghost" onClick={() => setAssignOpen((v) => !v)} aria-expanded={assignOpen}>
              <IconUserCheck size={15} />
              {issue.assignedUserId ? "Reassign" : "Assign"}
            </button>
          </>
        ) : (
          <button
            type="button"
            className="btn"
            disabled={updateIssue.isPending}
            onClick={() => act({ status: "unresolved" }, "Issue reopened.")}
          >
            Reopen
          </button>
        )}
      </div>

      {ignoreOpen && isOpen && (
        <div className="card" style={{ padding: 14, display: "grid", gap: 10 }}>
          <span className="sub">Ignore until</span>
          <div style={{ display: "flex", gap: 8, flexWrap: "wrap" }}>
            {presets.map((p) => (
              <button
                key={p.label}
                type="button"
                className="btn sm"
                disabled={updateIssue.isPending}
                onClick={() => { act({ ignoreUntil: p.until }, `Issue ignored. ${p.label}.`); setIgnoreOpen(false); }}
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
              act({ ignoreUntil: until }, `Issue ignored until ${ignoreDate}.`);
              setIgnoreOpen(false);
              setIgnoreDate("");
            }}
          >
            <label className="input" style={{ flex: 1 }}>
              <input
                type="date"
                value={ignoreDate}
                onChange={(e) => setIgnoreDate(e.target.value)}
                aria-label="Ignore until date"
                min={new Date(now).toISOString().slice(0, 10)}
              />
            </label>
            <button type="submit" className="btn sm" disabled={!ignoreDate || updateIssue.isPending}>
              Set date
            </button>
          </form>
          {issue.ignoreUntil && (
            <button
              type="button"
              className="btn sm ghost"
              disabled={updateIssue.isPending}
              onClick={() => { act({ clearIgnoreUntil: true, status: "unresolved" }, "Ignore cleared. Issue is unresolved."); setIgnoreOpen(false); }}
            >
              Clear ignore ({formatWhen(issue.ignoreUntil, now)})
            </button>
          )}
        </div>
      )}

      {assignOpen && (
        <div className="card" style={{ padding: 14, display: "grid", gap: 10 }}>
          <span className="sub">Assignee user ID</span>
          <form
            style={{ display: "flex", gap: 8 }}
            onSubmit={(e: FormEvent) => {
              e.preventDefault();
              const v = assignId.trim();
              if (!v) return;
              act({ assignedUserId: v }, `Issue assigned to ${v}.`);
              setAssignOpen(false);
              setAssignId("");
            }}
          >
            <label className="input" style={{ flex: 1 }}>
              <input
                value={assignId}
                onChange={(e) => setAssignId(e.target.value)}
                placeholder="user-id"
                aria-label="Assignee user ID"
                maxLength={100}
              />
            </label>
            <button type="submit" className="btn sm" disabled={!assignId.trim() || updateIssue.isPending}>
              Assign
            </button>
          </form>
          {issue.assignedUserId && (
            <button
              type="button"
              className="btn sm ghost"
              disabled={updateIssue.isPending}
              onClick={() => { act({ clearAssignee: true }, "Assignee cleared."); setAssignOpen(false); }}
            >
              Clear assignee
            </button>
          )}
        </div>
      )}

      {updateIssue.error && (
        <div role="alert" className="callout down">
          {updateIssue.error instanceof Error ? updateIssue.error.message : "Could not update the issue."}
        </div>
      )}

      {frames.length > 0 && (
        <div className="insp-sec">
          <h3 className="sub" style={{ margin: "0 0 8px" }}>Stack trace (latest event)</h3>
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
                {!f.inApp && <span className="sub" style={{ marginLeft: "auto" }}>library</span>}
              </li>
            ))}
          </ul>
        </div>
      )}

      {latestEvent && (
        <div className="insp-sec">
          <h3 className="sub" style={{ margin: "0 0 8px" }}>Latest event</h3>
          <div style={{ display: "grid", gap: 6 }}>
            {latestEvent.message && <p style={{ margin: 0, fontSize: 13, overflowWrap: "anywhere" }}>{sanitizeText(latestEvent.message, 500)}</p>}
            {latestEvent.exceptionType && (
              <p className="mono" style={{ margin: 0, fontSize: 12.5, color: "var(--red)", overflowWrap: "anywhere" }}>
                {sanitizeText(latestEvent.exceptionType, 120)}: {sanitizeText(latestEvent.exceptionValue, 300)}
              </p>
            )}
            <p className="sub" style={{ margin: 0 }}>{summarizePayload(latestEvent.payload)}</p>
            <p className="sub mono" style={{ margin: 0 }}>
              {formatWhen(latestEvent.occurredAt, now)}
              {latestEvent.release && `, release ${sanitizeText(latestEvent.release, 40)}`}
              {latestEvent.environment && `, ${sanitizeText(latestEvent.environment, 40)}`}
            </p>
          </div>
        </div>
      )}

      {tags.length > 0 && (
        <div className="insp-sec">
          <h3 className="sub" style={{ margin: "0 0 8px" }}>Tags</h3>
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
          <h3 className="sub" style={{ margin: "0 0 8px" }}>Attachments ({attachmentsQuery.data?.length})</h3>
          <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 6 }}>
            {attachmentsQuery.data?.map((att) => (
              <li key={att.id} style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap", padding: "8px 12px", borderRadius: 8, background: "var(--raise-2)" }}>
                <span style={{ minWidth: 0, flex: 1 }}>
                  <span style={{ display: "block", fontSize: 13, overflowWrap: "anywhere" }}>{sanitizeText(att.filename, 200)}</span>
                  <span className="sub">{formatFileSize(att.sizeBytes)}{att.attachmentType ? `, ${sanitizeText(att.attachmentType, 40)}` : ""}</span>
                </span>
                <a className="btn sm" href={`/api/v1/attachments/${encodeURIComponent(att.id)}`} download={att.filename}>Download</a>
              </li>
            ))}
          </ul>
        </div>
      )}

      <div className="insp-sec">
        <h3 className="sub" style={{ margin: "0 0 8px" }}>Events ({events.length})</h3>
        {events.length === 0 ? (
          <p className="sub" style={{ margin: 0 }}>No events stored for this issue yet.</p>
        ) : (
          <ul style={{ listStyle: "none", margin: 0, padding: 0, display: "grid", gap: 6 }}>
            {events.map((ev) => (
              <li key={ev.id} style={{ padding: "8px 12px", borderRadius: 8, background: "var(--raise-2)" }}>
                <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                  <Pennant status={levelTone(ev.level)} size={12} />
                  <span className="mono" style={{ fontSize: 12 }}>{sanitizeText(ev.eventId, 40)}</span>
                  <span className="sub" style={{ marginLeft: "auto" }}>{formatWhen(ev.occurredAt, now)}</span>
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

/*─────────────────────────────────────────────────────────────────────────────
  Releases and release health
─────────────────────────────────────────────────────────────────────────────*/

function ReleasesPanel({ onFilterRelease }: { onFilterRelease: (version: string) => void }) {
  const releasesQuery = useReleases();
  const rows = releasesQuery.data?.releases ?? [];
  const now = Date.now();

  const healthText = (health: ReleaseHealth, key: "sessions" | "users") => {
    if (key === "sessions") {
      return {
        tone: releaseHealthTone(health.sessions, health.crashFreeSessions, health.totalUsers, health.crashFreeUsers),
        crashFree: health.sessions > 0 ? formatPercent(health.crashFreeSessions) : "-",
        detail: health.sessions > 0
          ? `${formatCount(health.sessions)} sessions, ${formatCount(health.crashedSessions)} crashed`
          : "No sessions yet",
      };
    }
    return {
      crashFree: health.totalUsers > 0 ? formatPercent(health.crashFreeUsers) : "-",
      detail: health.totalUsers > 0
        ? `${formatCount(health.totalUsers)} users, ${formatCount(health.crashedUsers)} crashed`
        : "No users yet",
    };
  };

  return (
    <Card
      title="Releases"
      sub="Crash-free sessions and users from Sentry session items. Pick a release to filter issues."
      pad={false}
    >
      {releasesQuery.isPending ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>Loading releases...</p>
      ) : releasesQuery.error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {releasesQuery.error instanceof Error ? releasesQuery.error.message : "Could not load releases."}
        </div>
      ) : rows.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>
          No releases yet. Send an event or session with a release name to see release health here.
        </p>
      ) : (
        <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
          {rows.map(({ release, health }) => {
            const sessions = healthText(health, "sessions");
            const users = healthText(health, "users");
            return (
              <li
                key={release.id}
                style={{ padding: "12px 16px", borderTop: "1px solid var(--line)", display: "grid", gap: 8 }}
              >
                <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                  <Pennant status={sessions.tone} size={12} />
                  <span className="mono" style={{ fontWeight: 550 }}>{sanitizeText(release.version, 80)}</span>
                  <span className="sub">created {formatWhen(release.createdAt, now)}</span>
                  {health.lastSessionAt && (
                    <span className="sub">last session {formatWhen(health.lastSessionAt, now)}</span>
                  )}
                  <span style={{ flex: 1 }} />
                  <button
                    type="button"
                    className="btn sm ghost"
                    onClick={() => onFilterRelease(release.version)}
                  >
                    View issues
                  </button>
                </div>
                <div className="stats" style={{ gridTemplateColumns: "repeat(auto-fit, minmax(150px, 1fr))" }}>
                  <div>
                    <dt>Crash-free sessions</dt>
                    <dd>{sessions.crashFree}</dd>
                    <span className="sub">{sessions.detail}</span>
                  </div>
                  <div>
                    <dt>Crash-free users</dt>
                    <dd>{users.crashFree}</dd>
                    <span className="sub">{users.detail}</span>
                  </div>
                </div>
              </li>
            );
          })}
        </ul>
      )}
    </Card>
  );
}

/*─────────────────────────────────────────────────────────────────────────────
  DSN keys panel
─────────────────────────────────────────────────────────────────────────────*/

function DsnPanel() {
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

/*─────────────────────────────────────────────────────────────────────────────
  Error alert rules
─────────────────────────────────────────────────────────────────────────────*/

const RULE_KINDS = [
  { value: "new_issue", label: "New issue" },
  { value: "regression", label: "Regression" },
  { value: "frequency", label: "Frequency" },
  { value: "crash_free", label: "Crash-free rate" },
];

const RULE_SEVERITIES = ["info", "warning", "critical"];

function ErrorRulesPanel() {
  const app = useApp();
  const { toast } = app;
  const rulesQuery = useErrorRules();
  const channelsQuery = useChannels();
  const createRule = useCreateErrorRule();
  const updateRule = useUpdateErrorRule();
  const deleteRule = useDeleteErrorRule();

  const [formOpen, setFormOpen] = useState(false);
  const [editingId, setEditingId] = useState<string | null>(null);
  const [name, setName] = useState("");
  const [kind, setKind] = useState("new_issue");
  const [severity, setSeverity] = useState("warning");
  const [threshold, setThreshold] = useState("");
  const [windowMinutes, setWindowMinutes] = useState("60");
  const [channelId, setChannelId] = useState("");
  const [enabled, setEnabled] = useState(true);
  const [formError, setFormError] = useState("");

  const rules = rulesQuery.data ?? [];
  const channels = channelsQuery.data ?? [];
  const channelName = (id?: string | null) => {
    if (!id) return "routing rules";
    const ch = channels.find((c) => c.id === id);
    return ch ? `${ch.name} (${ch.kind})` : id;
  };

  const openCreate = () => {
    setEditingId(null);
    setName("");
    setKind("new_issue");
    setSeverity("warning");
    setThreshold("");
    setWindowMinutes("60");
    setChannelId("");
    setEnabled(true);
    setFormError("");
    setFormOpen(true);
  };

  const openEdit = (rule: ErrorRule) => {
    setEditingId(rule.id);
    setName(rule.name);
    setKind(rule.kind);
    setSeverity(rule.severity);
    setThreshold(rule.threshold ? String(rule.threshold) : "");
    setWindowMinutes(String(rule.windowMinutes));
    setChannelId(rule.channelId ?? "");
    setEnabled(rule.enabled);
    setFormError("");
    setFormOpen(true);
  };

  const onSubmit = async (e: FormEvent) => {
    e.preventDefault();
    const built = buildErrorRuleInput({ name, kind, enabled, severity, threshold, windowMinutes, channelId });
    if (!built.input) {
      setFormError(built.error ?? "Check the rule fields.");
      return;
    }
    try {
      if (editingId) {
        const input = built.input;
        await updateRule.mutateAsync({
          id: editingId,
          body: {
            name: input.name,
            kind: input.kind,
            enabled: input.enabled,
            severity: input.severity,
            threshold: input.threshold,
            windowMinutes: input.windowMinutes,
            clearChannel: !input.channelId,
            ...(input.channelId ? { channelId: input.channelId } : {}),
          },
        });
        toast("Error rule saved.", { tone: "up" });
      } else {
        await createRule.mutateAsync({
          name: built.input.name,
          kind: built.input.kind,
          enabled: built.input.enabled,
          severity: built.input.severity,
          threshold: built.input.threshold,
          windowMinutes: built.input.windowMinutes,
          channelId: built.input.channelId ?? null,
        });
        toast("Error rule created.", { tone: "up" });
      }
      setFormOpen(false);
    } catch (err) {
      setFormError(err instanceof Error ? err.message : "Could not save the error rule.");
    }
  };

  const onDelete = async (rule: ErrorRule) => {
    if (!(await app.confirm({ title: `Delete ${rule.name}?`, body: "The rule stops evaluating and no further notifications are sent.", action: "Delete", danger: true }))) return;
    deleteRule.mutate(rule.id, {
      onSuccess: () => toast("Error rule deleted.", { tone: "up" }),
      onError: (err) => toast(err instanceof Error ? err.message : "Could not delete the rule.", { tone: "down" }),
    });
  };

  return (
    <Card
      title="Error rules"
      sub="Notify on new issues, regressions, event frequency or crash-free rate. Rules route through notification channels."
      action={
        <button type="button" className="btn pri sm" onClick={openCreate}>
          <IconPlus size={14} />
          New rule
        </button>
      }
      pad={false}
    >
      {rulesQuery.isPending ? (
        <p className="sub" role="status" style={{ padding: "14px 16px" }}>Loading rules...</p>
      ) : rulesQuery.error ? (
        <div role="alert" className="callout down" style={{ margin: 16 }}>
          {rulesQuery.error instanceof Error ? rulesQuery.error.message : "Could not load error rules."}
        </div>
      ) : rules.length === 0 ? (
        <p className="sub" style={{ padding: "14px 16px" }}>
          No error rules yet. Add a rule to be notified when issues need attention.
        </p>
      ) : (
        <ul style={{ listStyle: "none", margin: 0, padding: 0 }}>
          {rules.map((rule) => (
            <li key={rule.id} style={{ padding: "12px 16px", borderTop: "1px solid var(--line)", display: "grid", gap: 6 }}>
              <div style={{ display: "flex", gap: 8, alignItems: "center", flexWrap: "wrap" }}>
                <Pennant status={errorRuleTone(rule)} size={12} />
                <span style={{ fontWeight: 550 }}>{sanitizeText(rule.name, 120)}</span>
                <span className="pill">{errorRuleKindLabel(rule.kind)}</span>
                <span className={`pill ${rule.severity === "critical" ? "down" : rule.severity === "warning" ? "warn" : ""}`}>
                  {rule.severity}
                </span>
                {rule.state === "firing" && <span className="pill down">firing</span>}
                {!rule.enabled && <span className="pill">paused</span>}
                <span className="sub">via {sanitizeText(channelName(rule.channelId), 80)}</span>
                {rule.lastFiredAt && <span className="sub">last fired {formatWhen(rule.lastFiredAt, Date.now())}</span>}
                <span style={{ flex: 1 }} />
                <button type="button" className="btn sm ghost" onClick={() => openEdit(rule)} aria-label={`Edit ${rule.name}`}>
                  <IconPencil size={13} />
                  Edit
                </button>
                <button
                  type="button"
                  className="btn sm ghost"
                  disabled={updateRule.isPending}
                  onClick={() => updateRule.mutate({ id: rule.id, body: { enabled: !rule.enabled } }, {
                    onSuccess: () => toast(rule.enabled ? "Rule paused." : "Rule resumed.", { tone: "up" }),
                    onError: (err) => toast(err instanceof Error ? err.message : "Could not update the rule.", { tone: "down" }),
                  })}
                >
                  {rule.enabled ? "Pause" : "Resume"}
                </button>
                <button type="button" className="btn sm ghost" style={{ color: "var(--red)" }} disabled={deleteRule.isPending} onClick={() => void onDelete(rule)} aria-label={`Delete ${rule.name}`}>
                  <IconTrash size={13} />
                  Delete
                </button>
              </div>
              <span className="sub">{errorRuleSummary(rule)}</span>
            </li>
          ))}
        </ul>
      )}

      <Modal
        open={formOpen}
        onClose={() => setFormOpen(false)}
        label={editingId ? "Edit error rule" : "New error rule"}
        className="add-host"
      >
        <form onSubmit={(e) => void onSubmit(e)} style={{ padding: 22, display: "grid", gap: 12 }}>
          <div>
            <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>
              {editingId ? "Edit error rule" : "New error rule"}
            </h2>
            <p className="dim" style={{ margin: 0 }}>
              Rules evaluate as errors arrive and route through notification channels.
            </p>
          </div>
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Name</span>
            <span className="input">
              <input value={name} onChange={(e) => setName(e.target.value)} maxLength={120} placeholder="Checkout errors spike" aria-label="Rule name" />
            </span>
          </label>
          <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(160px, 1fr))", gap: 12 }}>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Kind</span>
              <select className="mq-select" value={kind} onChange={(e) => setKind(e.target.value)} aria-label="Rule kind">
                {RULE_KINDS.map((k) => (
                  <option key={k.value} value={k.value}>{k.label}</option>
                ))}
              </select>
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              <span>Severity</span>
              <select className="mq-select" value={severity} onChange={(e) => setSeverity(e.target.value)} aria-label="Rule severity">
                {RULE_SEVERITIES.map((s) => (
                  <option key={s} value={s}>{s}</option>
                ))}
              </select>
            </label>
          </div>
          {(kind === "frequency" || kind === "crash_free") && (
            <div style={{ display: "grid", gridTemplateColumns: "repeat(auto-fit, minmax(140px, 1fr))", gap: 12 }}>
              <label className="grid gap-1.5 text-[13px] font-medium">
                <span>{kind === "frequency" ? "Events threshold" : "Crash-free below (%)"}</span>
                <span className="input">
                  <input
                    type="number"
                    min={kind === "frequency" ? 1 : 0}
                    max={kind === "crash_free" ? 100 : undefined}
                    step={kind === "crash_free" ? "0.1" : "1"}
                    value={threshold}
                    onChange={(e) => setThreshold(e.target.value)}
                    placeholder={kind === "frequency" ? "10" : "95"}
                    aria-label={kind === "frequency" ? "Events threshold" : "Crash-free threshold percent"}
                  />
                </span>
              </label>
              {kind === "frequency" && (
                <label className="grid gap-1.5 text-[13px] font-medium">
                  <span>Window (minutes)</span>
                  <span className="input">
                    <input
                      type="number"
                      min={1}
                      max={1440}
                      value={windowMinutes}
                      onChange={(e) => setWindowMinutes(e.target.value)}
                      aria-label="Window minutes"
                    />
                  </span>
                </label>
              )}
            </div>
          )}
          <label className="grid gap-1.5 text-[13px] font-medium">
            <span>Channel (optional)</span>
            <select className="mq-select" value={channelId} onChange={(e) => setChannelId(e.target.value)} aria-label="Notification channel">
              <option value="">Route through notification rules</option>
              {channels.map((ch) => (
                <option key={ch.id} value={ch.id}>{ch.name} ({ch.kind})</option>
              ))}
            </select>
          </label>
          <label style={{ display: "flex", gap: 8, alignItems: "center", fontSize: 13 }}>
            <input type="checkbox" checked={enabled} onChange={(e) => setEnabled(e.target.checked)} aria-label="Rule enabled" />
            Enabled
          </label>
          {formError && <p role="alert" className="callout down" style={{ margin: 0 }}>{formError}</p>}
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8 }}>
            <button type="button" className="btn ghost" onClick={() => setFormOpen(false)}>Cancel</button>
            <button type="submit" className="btn pri" disabled={createRule.isPending || updateRule.isPending}>
              {createRule.isPending || updateRule.isPending ? "Saving..." : editingId ? "Save rule" : "Create rule"}
            </button>
          </div>
        </form>
      </Modal>
    </Card>
  );
}

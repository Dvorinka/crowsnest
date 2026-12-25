import { IconAlertTriangle, IconKey, IconSearch, IconX } from "@tabler/icons-react";
import { useEffect, useMemo, useState } from "react";
import { EmptyState, Pennant, Seg } from "@/components/pennant/kit";
import { Drawer } from "@/components/pennant/overlay";
import { QueryState } from "@/components/query-state";
import { useModuleEnabled } from "@/lib/modules";
import { useIssues, type Issue } from "@/api/hooks";
import { buildIssueQuery, formatCount, formatWhen, issueStatusTone, levelTone, sanitizeText, type IssueFilters } from "@/lib/issues-helpers";
import { DsnPanel } from "@/modules/issues/DsnPanel";
import { ErrorRulesPanel } from "@/modules/issues/ErrorRulesPanel";
import { IssueDetail } from "@/modules/issues/IssueDetail";
import { ReleasesPanel } from "@/modules/issues/ReleasesPanel";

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
              <button type="button" className="icon-btn" style={{ width: 24, height: 24 }} aria-label="Clear search" onClick={() => setSearch("")}>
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

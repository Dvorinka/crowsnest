import { IconAlertTriangle, IconKey, IconSearch, IconX } from "@tabler/icons-react";
import { useEffect, useMemo, useState } from "react";
import { EmptyState, Pennant, Seg } from "@/components/pennant/kit";
import { Drawer } from "@/components/pennant/overlay";
import { QueryState } from "@/components/query-state";
import { useModuleEnabled } from "@/lib/modules";
import { useTranslate } from "@/lib/i18n";
import { useIssues, type Issue } from "@/api/hooks";
import { buildIssueQuery, formatCount, formatWhen, issueStatusTone, levelTone, sanitizeText, type IssueFilters } from "@/lib/issues-helpers";
import { DsnPanel } from "@/modules/issues/DsnPanel";
import { ErrorRulesPanel } from "@/modules/issues/ErrorRulesPanel";
import { IssueDetail } from "@/modules/issues/IssueDetail";
import { ReleasesPanel } from "@/modules/issues/ReleasesPanel";

type StatusFilter = "" | "unresolved" | "resolved" | "ignored" | "regressed";

const STATUS_OPTIONS: { value: StatusFilter; labelKey: string }[] = [
  { value: "", labelKey: "issues.statusAll" },
  { value: "unresolved", labelKey: "issues.statusUnresolved" },
  { value: "resolved", labelKey: "issues.statusResolved" },
  { value: "ignored", labelKey: "issues.statusIgnored" },
  { value: "regressed", labelKey: "issues.statusRegressed" },
];

const LEVEL_OPTIONS = [
  { value: "", labelKey: "issues.allLevels" },
  { value: "error", labelKey: "issues.levelError" },
  { value: "fatal", labelKey: "issues.levelFatal" },
  { value: "warning", labelKey: "issues.levelWarning" },
  { value: "info", labelKey: "issues.levelInfo" },
];

export function IssuesPage() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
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
  const levelLabel = (level: string) =>
    level === "error" ? t("issues.levelError") : level === "fatal" ? t("issues.levelFatal") : level === "warning" ? t("issues.levelWarning") : level === "info" ? t("issues.levelInfo") : level;

  const summary = listQuery.isPending
    ? t("issues.loading")
    : listQuery.error
      ? t("issues.loadError")
      : issues.length === 0
        ? status === "unresolved"
          ? t("issues.summaryNoUnresolved")
          : t("issues.summaryNoMatch", { status })
        : `${formatCount(issues.length, locale)} ${issues.length === 1 ? t("issues.issueOne") : t("issues.issueMany")}${hasMore ? t("issues.loadedSuffix") : ""}${openCount > 0 && status === "" ? t("issues.unresolvedSuffix", { count: openCount }) : ""}.`;

  if (listQuery.isPending && issues.length === 0) {
    return (
      <div className="page">
        <div className="ph">
          <div>
            <h1>{t("nav.issues")}</h1>
            <p>{t("issues.loading")}</p>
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
          <h1>{t("nav.issues")}</h1>
          <p>{summary}</p>
        </div>
        <span className="grow" />
        <Seg
          label={t("issues.statusFilter")}
          items={STATUS_OPTIONS.map((o) => ({ value: o.value, label: t(o.labelKey) }))}
          value={status}
          onChange={(v) => setStatus(v as StatusFilter)}
        />
        <button type="button" className="btn ghost" onClick={() => setReleasesOpen((v) => !v)} aria-expanded={releasesOpen}>
          {t("issues.releases")}
        </button>
        <button type="button" className="btn ghost" onClick={() => setRulesOpen((v) => !v)} aria-expanded={rulesOpen}>
          <IconAlertTriangle size={15} />
          {t("alerts.rules")}
        </button>
        <button type="button" className="btn ghost" onClick={() => setDsnOpen((v) => !v)} aria-expanded={dsnOpen}>
          <IconKey size={15} />
          {t("issues.dsnKeys")}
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
              placeholder={t("issues.searchPlaceholder")}
              aria-label={t("issues.searchAria")}
            />
            {search && (
              <button type="button" className="icon-btn" style={{ width: 24, height: 24 }} aria-label={t("common.clearSearch")} onClick={() => setSearch("")}>
                <IconX size={13} />
              </button>
            )}
          </label>
          <Seg
            size="sm"
            label={t("issues.level")}
            items={LEVEL_OPTIONS.map((o) => ({ value: o.value, label: t(o.labelKey) }))}
            value={level}
            onChange={setLevel}
          />
          <label className="input" style={{ minWidth: 120 }}>
            <input
              value={environment}
              onChange={(e) => setEnvironment(e.target.value)}
              placeholder={t("issues.environment")}
              aria-label={t("issues.filterEnvironment")}
              style={{ width: 100 }}
            />
          </label>
          <label className="input" style={{ minWidth: 100 }}>
            <input
              value={release}
              onChange={(e) => setRelease(e.target.value)}
              placeholder={t("issues.release")}
              aria-label={t("issues.filterRelease")}
              style={{ width: 80 }}
            />
          </label>
        </div>

        {listQuery.error ? (
          <div role="alert" className="callout down" style={{ margin: 16 }}>
            {listQuery.error instanceof Error ? listQuery.error.message : t("issues.loadError")}
          </div>
        ) : issues.length === 0 ? (
          <EmptyState
            icon={IconSearch}
            title={status === "unresolved" ? t("issues.noUnresolved") : t("issues.noMatch")}
            action={
              <button type="button" className="btn ghost" onClick={() => { setStatus(""); setSearch(""); setLevel(""); setEnvironment(""); setRelease(""); }}>
                {t("issues.clearFilters")}
              </button>
            }
          >
            {status === "unresolved"
              ? t("issues.noUnresolvedBody")
              : t("issues.noMatchBody")}
          </EmptyState>
        ) : (
          <>
            <ul className="issues" aria-label={t("nav.issues")}>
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
                          {levelLabel(it.level)}
                        </span>
                        <span><b>{formatCount(it.eventCount, locale)}</b> {t("issues.eventsUnit")}</span>
                        {it.userCount > 0 && <span><b>{formatCount(it.userCount, locale)}</b> {t("issues.usersUnit")}</span>}
                        <span>{t("issues.lastSeen", { when: formatWhen(it.lastSeenAt, now, t, locale) })}</span>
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
                  {listQuery.isFetching ? t("common.loading") : t("issues.loadMore")}
                </button>
              </div>
            )}
            <p className="sub" style={{ margin: 0, padding: "10px 16px", borderTop: "1px solid var(--line)" }}>
              <kbd>j</kbd> <kbd>k</kbd> {t("issues.keyboardHint")}
            </p>
          </>
        )}
      </section>

      <Drawer open={!!selId} onClose={() => setSelId(null)} label={t("issues.detailLabel")}>
        {selId && <IssueDetail id={selId} onClose={() => setSelId(null)} />}
      </Drawer>
    </div>
  );
}

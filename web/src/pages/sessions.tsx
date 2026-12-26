import { IconPlayerPlay, IconRefresh, IconSearch, IconX } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useQueryClient } from "@tanstack/react-query";

import { keys, useProjectModules, useSessions, useTelemetryStatus } from "@/api/hooks";
import { Card, EmptyState, Pennant, Seg } from "@/components/pennant/kit";
import { useModuleEnabled } from "@/lib/modules";
import { ReplayPlayer } from "@/modules/sessions/ReplayPlayer";
import {
  SESSION_RANGES,
  errorMessage,
  errorStatus,
  filterSessions,
  formatReplayTime,
  formatStartedAt,
  isTelemetryGateError,
  parseSessionRange,
  sessionTone,
  shortDistinctId,
  type SessionRange,
} from "@/modules/sessions/helpers";
import "@/styles/analytics.css";

export function SessionsPage() {
  const enabled = useModuleEnabled("sessions");
  const modulesQ = useProjectModules();
  const statusQ = useTelemetryStatus();
  const [params, setParams] = useSearchParams();
  const [search, setSearch] = useState("");
  const qc = useQueryClient();

  const range = parseSessionRange(params.get("range"));
  const errorsOnly = params.get("errors") === "1";
  const selected = params.get("session") ?? "";
  const chConfigured = statusQ.data?.clickhouse.configured;
  const chAvailable = statusQ.data?.clickhouse.available;
  const canQuery = enabled && chConfigured === true && chAvailable === true;
  const moduleDisabled = modulesQ.isSuccess && !enabled;
  const moduleError = modulesQ.isError;

  const sessionsQ = useSessions({ range, errorsOnly, limit: 50 }, canQuery);
  const sessions = sessionsQ.data ?? [];
  const filtered = useMemo(() => filterSessions(sessions, search), [sessions, search]);
  const activeId = selected || filtered[0]?.sessionId || sessions[0]?.sessionId || "";

  const patchParam = (key: string, value: string | null) => {
    const updated = new URLSearchParams(params);
    if (value) updated.set(key, value);
    else updated.delete(key);
    setParams(updated, { replace: true });
  };

  const setRange = (next: SessionRange) => patchParam("range", next);

  const refresh = () => {
    void qc.invalidateQueries({ queryKey: keys.sessions });
  };

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Sessions</h1>
          <p>Recorded browser sessions from the replay endpoint, with errors, rage clicks and a sandboxed player.</p>
        </div>
        <span className="grow" />
        <Seg
          label="Sessions range"
          value={range}
          onChange={setRange}
          items={SESSION_RANGES.map((value) => ({ value, label: value }))}
        />
      </div>

      {statusQ.isPending && (
        <Card>
          <p className="sub an-status" role="status">
            Checking ClickHouse...
          </p>
        </Card>
      )}

      {moduleDisabled && (
        <Card>
          <EmptyState
            icon={IconPlayerPlay}
            title="Sessions is off for this project"
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            Turn the Sessions module on in project settings to list replays and web vitals.
          </EmptyState>
        </Card>
      )}

      {moduleError && (
        <Card>
          <EmptyState
            icon={IconPlayerPlay}
            title="Could not load module settings"
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            Refresh the page or check module settings before loading session replays.
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === false && (
        <Card>
          <EmptyState
            icon={IconPlayerPlay}
            title="ClickHouse is not configured"
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up to enable session replays and web vitals. Core monitoring continues without it.
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === true && chAvailable === false && (
        <Card>
          <EmptyState
            icon={IconPlayerPlay}
            title="ClickHouse is unavailable"
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            {statusQ.data?.clickhouse.error || "Check CROWSNEST_CLICKHOUSE_URL and ClickHouse health."}
          </EmptyState>
        </Card>
      )}

      {canQuery && (
        <>
          <div className="ses-toolbar">
            <div className="input an-search-input">
              <IconSearch size={15} />
              <input
                value={search}
                onChange={(e) => setSearch(e.target.value)}
                placeholder="Filter by person, session, browser, device or country"
                aria-label="Filter sessions"
                autoComplete="off"
              />
              {search && (
                <button type="button" className="icon-btn" aria-label="Clear session filter" onClick={() => setSearch("")}>
                  <IconX size={14} />
                </button>
              )}
            </div>
            <Seg
              size="sm"
              label="Session filter"
              value={errorsOnly ? "errors" : "all"}
              onChange={(value) => patchParam("errors", value === "errors" ? "1" : null)}
              items={[
                { value: "all", label: "All" },
                { value: "errors", label: "With errors" },
              ]}
            />
            <button type="button" className="btn" onClick={refresh} disabled={sessionsQ.isFetching}>
              <IconRefresh size={15} />
              {sessionsQ.isFetching ? "Refreshing..." : "Refresh"}
            </button>
          </div>

          <div className="ses">
            <Card pad={false}>
              <div className="toolbar ses-list-head">
                <span className="sub">
                  {filtered.length} of {sessions.length} sessions
                </span>
                <span className="grow" />
                <span className="sub">
                  {range}
                  {errorsOnly ? ", errors only" : ""}
                </span>
              </div>

              {sessionsQ.isPending ? (
                <p className="sub an-status" role="status">
                  Loading sessions...
                </p>
              ) : sessionsQ.error ? (
                isTelemetryGateError(sessionsQ.error) ? (
                  <EmptyState
                    icon={IconPlayerPlay}
                    title={errorStatus(sessionsQ.error) === 403 ? "Sessions module is disabled" : "ClickHouse is unavailable"}
                    action={
                      <Link className="btn pri" to="/settings?tab=modules">
                        Open module settings
                      </Link>
                    }
                  >
                    {errorMessage(
                      sessionsQ.error,
                      errorStatus(sessionsQ.error) === 403
                        ? "Enable the Sessions module in project settings to view replays."
                        : "The ClickHouse telemetry plane is not available. Check its configuration and try again.",
                    )}
                  </EmptyState>
                ) : (
                  <div role="alert" className="callout down an-inline-callout">
                    {errorMessage(sessionsQ.error, "Could not load sessions.")}
                  </div>
                )
              ) : sessions.length === 0 ? (
                <EmptyState
                  icon={IconPlayerPlay}
                  title="No recorded sessions"
                  action={
                    <Link className="btn" to="/settings?tab=modules">
                      Open module settings
                    </Link>
                  }
                >
                  Record a browser session with posthog-js pointed at this server, or widen the range.
                </EmptyState>
              ) : filtered.length === 0 ? (
                <p className="empty-line">No sessions match &quot;{search}&quot;.</p>
              ) : (
                <ul className="ses-list">
                  {filtered.map((session) => (
                    <li key={session.sessionId}>
                      <button
                        type="button"
                        className="ses-row"
                        aria-current={session.sessionId === activeId || undefined}
                        onClick={() => patchParam("session", session.sessionId)}
                      >
                        <Pennant status={sessionTone(session)} size={14} />
                        <span style={{ minWidth: 0 }}>
                          <b>{shortDistinctId(session.distinctId)}</b>
                          <span className="sub">
                            {formatStartedAt(session.startedAt)} - {formatReplayTime(session.durationMs)}
                          </span>
                          <span className="sub">
                            {session.pageCount} pages - {session.clickCount} clicks - {session.errorCount} errors - {session.rageClickCount} rage clicks
                          </span>
                          <span className="sub">
                            {session.browser || "Unknown browser"} - {session.device || "Unknown device"} - {session.country || "Unknown country"}
                          </span>
                          {(session.errorCount > 0 || session.rageClickCount > 0) && (
                            <span className="ses-flags">
                              {session.errorCount > 0 && (
                                <span className="sla" data-s="down">
                                  {session.errorCount} {session.errorCount === 1 ? "error" : "errors"}
                                </span>
                              )}
                              {session.rageClickCount > 0 && (
                                <span className="sla" data-s="warn">
                                  {session.rageClickCount} rage {session.rageClickCount === 1 ? "click" : "clicks"}
                                </span>
                              )}
                            </span>
                          )}
                        </span>
                      </button>
                    </li>
                  ))}
                </ul>
              )}
            </Card>

            <ReplayPlayer sessionId={activeId} enabled={canQuery} />
          </div>
        </>
      )}
    </div>
  );
}

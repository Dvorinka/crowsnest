import { IconPlayerPlay, IconRefresh, IconSearch, IconX } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";
import { useQueryClient } from "@tanstack/react-query";

import { keys, useProjectModules, useSessions, useTelemetryStatus } from "@/api/hooks";
import { Card, EmptyState, Pennant, Seg } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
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
  const { t } = useTranslate();
  const enabled = useModuleEnabled("sessions");
  const modulesQ = useProjectModules();
  const statusQ = useTelemetryStatus();
  const [params, setParams] = useSearchParams();
  const [search, setSearch] = useState("");
  const qc = useQueryClient();

  const range = parseSessionRange(params.get("range"));
  const errorsOnly = params.get("errors") === "1";
  const selected = params.get("session") ?? "";
  const chConfigured = statusQ.data?.store?.configured;
  const chAvailable = statusQ.data?.store?.available;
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
          <h1>{t("nav.sessions")}</h1>
          <p>{t("sessions.desc")}</p>
        </div>
        <span className="grow" />
        <Seg
          label={t("sessions.range")}
          value={range}
          onChange={setRange}
          items={SESSION_RANGES.map((value) => ({ value, label: value }))}
        />
      </div>

      {statusQ.isPending && (
        <Card>
          <p className="sub an-status" role="status">
            {t("common.checkingClickHouse")}
          </p>
        </Card>
      )}

      {moduleDisabled && (
        <Card>
          <EmptyState
            icon={IconPlayerPlay}
            title={t("sessions.moduleOffTitle")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {t("sessions.moduleOffBody")}
          </EmptyState>
        </Card>
      )}

      {moduleError && (
        <Card>
          <EmptyState
            icon={IconPlayerPlay}
            title={t("common.couldNotLoadModuleSettings")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {t("sessions.moduleErrorBody")}
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === false && (
        <Card>
          <EmptyState
            icon={IconPlayerPlay}
            title={t("common.telemetryNotConfigured")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {t("sessions.setup")}
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === true && chAvailable === false && (
        <Card>
          <EmptyState
            icon={IconPlayerPlay}
            title={t("common.telemetryUnavailable")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {statusQ.data?.store?.error || t("common.telemetryHealth")}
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
                placeholder={t("sessions.filterPlaceholder")}
                aria-label={t("sessions.filterAria")}
                autoComplete="off"
              />
              {search && (
                <button type="button" className="icon-btn" aria-label={t("sessions.clearFilter")} onClick={() => setSearch("")}>
                  <IconX size={14} />
                </button>
              )}
            </div>
            <Seg
              size="sm"
              label={t("sessions.filterLabel")}
              value={errorsOnly ? "errors" : "all"}
              onChange={(value) => patchParam("errors", value === "errors" ? "1" : null)}
              items={[
                { value: "all", label: t("alerts.all") },
                { value: "errors", label: t("sessions.withErrors") },
              ]}
            />
            <button type="button" className="btn" onClick={refresh} disabled={sessionsQ.isFetching}>
              <IconRefresh size={15} />
              {sessionsQ.isFetching ? t("sessions.refreshing") : t("domains.refresh")}
            </button>
          </div>

          <div className="ses">
            <Card pad={false}>
              <div className="toolbar ses-list-head">
                <span className="sub">
                  {t("sessions.listCount", { filtered: filtered.length, total: sessions.length })}
                </span>
                <span className="grow" />
                <span className="sub">
                  {range}
                  {errorsOnly ? t("sessions.errorsOnlySuffix") : ""}
                </span>
              </div>

              {sessionsQ.isPending ? (
                <p className="sub an-status" role="status">
                  {t("sessions.loading")}
                </p>
              ) : sessionsQ.error ? (
                isTelemetryGateError(sessionsQ.error) ? (
                  <EmptyState
                    icon={IconPlayerPlay}
                    title={errorStatus(sessionsQ.error) === 403 ? t("sessions.moduleDisabledTitle") : t("common.telemetryUnavailable")}
                    action={
                      <Link className="btn pri" to="/settings?tab=modules">
                        {t("common.openModuleSettings")}
                      </Link>
                    }
                  >
                    {errorMessage(
                      sessionsQ.error,
                      errorStatus(sessionsQ.error) === 403
                        ? t("sessions.enableModule")
                        : t("analytics.telemetryUnavailable"),
                    )}
                  </EmptyState>
                ) : (
                  <div role="alert" className="callout down an-inline-callout">
                    {errorMessage(sessionsQ.error, t("sessions.loadError"))}
                  </div>
                )
              ) : sessions.length === 0 ? (
                <EmptyState
                  icon={IconPlayerPlay}
                  title={t("sessions.noSessions")}
                  action={
                    <Link className="btn" to="/settings?tab=modules">
                      {t("common.openModuleSettings")}
                    </Link>
                  }
                >
                  {t("sessions.noSessionsBody")}
                </EmptyState>
              ) : filtered.length === 0 ? (
                <p className="empty-line">{t("sessions.noMatch", { search })}</p>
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
                            {t("sessions.rowStats", { pages: session.pageCount, clicks: session.clickCount, errors: session.errorCount, rage: session.rageClickCount })}
                          </span>
                          <span className="sub">
                            {session.browser || t("sessions.unknownBrowser")} - {session.device || t("sessions.unknownDevice")} - {session.country || t("sessions.unknownCountry")}
                          </span>
                          {(session.errorCount > 0 || session.rageClickCount > 0) && (
                            <span className="ses-flags">
                              {session.errorCount > 0 && (
                                <span className="sla" data-s="down">
                                  {session.errorCount === 1 ? t("sessions.errorOne") : t("sessions.errorsLabel", { count: session.errorCount })}
                                </span>
                              )}
                              {session.rageClickCount > 0 && (
                                <span className="sla" data-s="warn">
                                  {session.rageClickCount === 1 ? t("sessions.rageOne") : t("sessions.rageLabel", { count: session.rageClickCount })}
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

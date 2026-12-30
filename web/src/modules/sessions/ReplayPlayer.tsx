import { IconAlertTriangle, IconBug, IconPlayerPause, IconPlayerPlay } from "@tabler/icons-react";
import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router";

import { useSessionReplay } from "@/api/hooks";
import { EmptyState, Seg } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import {
  buildMarkers,
  buildReplayDocument,
  displayReplayUrl,
  errorMessage,
  errorStatus,
  formatReplayTime,
  formatStartedAt,
  isTelemetryGateError,
  pageUrlAt,
  replayTimeline,
  shortDistinctId,
  snapshotAt,
} from "@/modules/sessions/helpers";

export function ReplayPlayer({ sessionId, enabled }: { sessionId: string; enabled: boolean }) {
  const { t } = useTranslate();
  const detailQ = useSessionReplay(sessionId || undefined, enabled && !!sessionId);
  const detail = detailQ.data;
  const session = detail?.session;

  const timeline = useMemo(
    () => replayTimeline({ session: detail?.session, events: detail?.events ?? [] }),
    [detail],
  );
  const markerData = useMemo(
    () => buildMarkers(detail?.errorMarkers ?? [], detail?.rageClickMarkers ?? [], timeline.events, timeline.startMs, timeline.durationMs),
    [detail?.errorMarkers, detail?.rageClickMarkers, timeline.events, timeline.startMs, timeline.durationMs],
  );

  const [timeMs, setTimeMs] = useState(0);
  const [playing, setPlaying] = useState(false);
  const [speed, setSpeed] = useState<"1x" | "2x" | "4x">("1x");
  const speedX = speed === "1x" ? 1 : speed === "2x" ? 2 : 4;

  useEffect(() => {
    setTimeMs(0);
    setPlaying(false);
    setSpeed("1x");
  }, [sessionId]);

  useEffect(() => {
    if (!playing || timeline.durationMs <= 0) return;
    const timer = window.setInterval(() => {
      setTimeMs((current) => Math.min(timeline.durationMs, current + 100 * speedX));
    }, 100);
    return () => window.clearInterval(timer);
  }, [playing, speedX, timeline.durationMs]);

  useEffect(() => {
    if (playing && timeline.durationMs > 0 && timeMs >= timeline.durationMs) setPlaying(false);
  }, [playing, timeMs, timeline.durationMs]);

  useEffect(() => {
    if (timeline.durationMs > 0) setTimeMs((current) => Math.min(current, timeline.durationMs));
  }, [timeline.durationMs]);

  const snapshotNode = useMemo(
    () => snapshotAt(timeline.events, timeMs, timeline.startMs),
    [timeline.events, timeline.startMs, timeMs],
  );
  const replayDoc = useMemo(() => buildReplayDocument(snapshotNode), [snapshotNode]);
  const currentUrl = useMemo(
    () => pageUrlAt(timeline.events, timeMs, timeline.startMs),
    [timeline.events, timeline.startMs, timeMs],
  );

  if (!sessionId) {
    return (
      <section className="card player">
        <EmptyState icon={IconPlayerPlay} title={t("sessions.selectSession")}>
          {t("sessions.selectSessionBody")}
        </EmptyState>
      </section>
    );
  }

  if (detailQ.isPending) {
    return (
      <section className="card player">
        <p className="sub an-status" role="status">
          {t("sessions.loadingReplay")}
        </p>
      </section>
    );
  }

  if (detailQ.error || !detail || !session) {
    const status = errorStatus(detailQ.error);
    const gate = isTelemetryGateError(detailQ.error);
    const title = status === 404 ? t("sessions.recordingNotFound") : status === 403 ? t("analytics.moduleDisabledTitle") : status === 503 ? t("common.clickhouseUnavailable") : t("sessions.loadReplayError");
    const body =
      status === 404
        ? t("sessions.recordingGone")
        : errorMessage(detailQ.error, t("sessions.replayLoadFailed"));
    return (
      <section className="card player">
        <EmptyState
          icon={IconPlayerPlay}
          title={title}
          action={
            gate ? (
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            ) : undefined
          }
        >
          {body}
        </EmptyState>
      </section>
    );
  }

  const durationMs = timeline.durationMs;
  const maxTime = Math.max(1, Math.round(durationMs));
  const errorCount = session.errorCount ?? markerData.errors.length;
  const rageCount = session.rageClickCount ?? markerData.rage.length;

  const jump = (atMs: number) => {
    setPlaying(false);
    setTimeMs(Math.min(durationMs, Math.max(0, atMs)));
  };

  const togglePlay = () => {
    if (durationMs <= 0) return;
    if (timeMs >= durationMs) setTimeMs(0);
    setPlaying((current) => !current);
  };

  return (
    <section className="card player an-replay">
      <div className="an-replay-head">
        <div style={{ minWidth: 0, flex: "1 1 220px" }}>
          <h2>{shortDistinctId(session.distinctId)}</h2>
          <p className="an-replay-meta">
            {formatStartedAt(session.startedAt)} - {formatReplayTime(durationMs)} - {session.browser || t("sessions.unknownBrowser")} - {session.device || t("sessions.unknownDevice")} - {session.country || t("sessions.unknownCountry")}
          </p>
        </div>
        <div className="an-props">
          {errorCount > 0 && (
            <span className="sla" data-s="down">
              {errorCount === 1 ? t("sessions.errorOne") : t("sessions.errorsLabel", { count: errorCount })}
            </span>
          )}
          {rageCount > 0 && (
            <span className="sla" data-s="warn">
              {rageCount === 1 ? t("sessions.rageOne") : t("sessions.rageLabel", { count: rageCount })}
            </span>
          )}
          <span className="sla">{t("sessions.pagesCount", { count: session.pageCount })}</span>
          <span className="sla">{t("sessions.clicksCount", { count: session.clickCount })}</span>
        </div>
      </div>

      {timeline.events.length === 0 ? (
        <EmptyState icon={IconPlayerPlay} title={t("sessions.noReplayEvents")}>
          {t("sessions.noReplayEventsBody")}
        </EmptyState>
      ) : (
        <>
          <div className="an-replay-view">
            <div className="vp-bar">
              <i />
              <i />
              <i />
              <span className="mono" title={currentUrl || "about:blank"}>
                {displayReplayUrl(currentUrl)}
              </span>
            </div>
            {replayDoc ? (
              <iframe
                className="an-replay-frame"
                title={t("sessions.replayFrameTitle")}
                sandbox=""
                srcDoc={replayDoc}
                referrerPolicy="no-referrer"
              />
            ) : (
              <div className="an-replay-empty">{t("sessions.noSnapshot")}</div>
            )}
          </div>

          <div className="an-replay-controls">
            <button
              type="button"
              className="btn icon"
              aria-label={playing ? t("sessions.pauseReplay") : t("sessions.playReplay")}
              onClick={togglePlay}
              disabled={durationMs <= 0}
            >
              {playing ? <IconPlayerPause size={16} /> : <IconPlayerPlay size={16} />}
            </button>
            <input
              className="an-range"
              type="range"
              min={0}
              max={maxTime}
              step={Math.max(1, Math.round(durationMs / 600))}
              value={Math.min(maxTime, Math.round(timeMs))}
              onChange={(e) => setTimeMs(Number(e.target.value))}
              aria-label={t("sessions.replayTimeline")}
              disabled={durationMs <= 0}
            />
            <span className="an-time">
              {formatReplayTime(timeMs)} / {formatReplayTime(durationMs)}
            </span>
            <Seg
              size="sm"
              label={t("sessions.playbackSpeed")}
              value={speed}
              onChange={setSpeed}
              items={[
                { value: "1x", label: "1x" },
                { value: "2x", label: "2x" },
                { value: "4x", label: "4x" },
              ]}
            />
          </div>

          <div className="an-marker-rail" aria-hidden={markerData.markers.length === 0 ? true : undefined}>
            {markerData.markers.map((marker) => {
              const pct = durationMs > 0 ? (marker.atMs / durationMs) * 100 : 0;
              return (
                <button
                  key={`${marker.kind}-${marker.index}-${marker.atMs}`}
                  type="button"
                  className="an-marker-tick"
                  data-kind={marker.kind}
                  style={{ left: `${Math.min(98, Math.max(2, pct))}%` }}
                  aria-label={t("sessions.jumpTo", { label: marker.label })}
                  title={marker.label}
                  onClick={() => jump(marker.atMs)}
                />
              );
            })}
          </div>

          <div className="an-markers">
            <h3>
              {t("sessions.markers")}
              {markerData.markers.length > 0 && (
                <span className="sub an-marker-count">
                  {markerData.errors.length === 1 ? t("sessions.errorOne") : t("sessions.errorsLabel", { count: markerData.errors.length })},{" "}
                  {markerData.rage.length === 1 ? t("sessions.rageOne") : t("sessions.rageLabel", { count: markerData.rage.length })}
                </span>
              )}
            </h3>
            {markerData.markers.length === 0 ? (
              <p className="sub">{t("sessions.noMarkers")}</p>
            ) : (
              <ul className="an-marker-list">
                {markerData.markers.map((marker) => (
                  <li key={`${marker.kind}-${marker.index}-${marker.atMs}`}>
                    <button
                      type="button"
                      className="an-marker-btn"
                      data-kind={marker.kind}
                      onClick={() => jump(marker.atMs)}
                    >
                      {marker.kind === "error" ? <IconBug size={14} /> : <IconAlertTriangle size={14} />}
                      {marker.label}
                    </button>
                  </li>
                ))}
              </ul>
            )}
          </div>
        </>
      )}

      <div className="an-replay-foot">
        <span className="mono">{shortDistinctId(session.distinctId)}</span>
        <span>{t("sessions.chunks", { count: session.chunkCount })}</span>
        <span>{session.browser || t("sessions.unknownBrowser")}</span>
        <span>{session.device || t("sessions.unknownDevice")}</span>
        <span>{session.country || t("sessions.unknownCountry")}</span>
      </div>
    </section>
  );
}

import { IconAlertTriangle, IconBug, IconPlayerPause, IconPlayerPlay } from "@tabler/icons-react";
import { useEffect, useMemo, useState } from "react";
import { Link } from "react-router";

import { useSessionReplay } from "@/api/hooks";
import { EmptyState, Seg } from "@/components/pennant/kit";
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
        <EmptyState icon={IconPlayerPlay} title="Select a session">
          Pick a recorded session to load its replay timeline and markers.
        </EmptyState>
      </section>
    );
  }

  if (detailQ.isPending) {
    return (
      <section className="card player">
        <p className="sub an-status" role="status">
          Loading replay...
        </p>
      </section>
    );
  }

  if (detailQ.error || !detail || !session) {
    const status = errorStatus(detailQ.error);
    const gate = isTelemetryGateError(detailQ.error);
    const title = status === 404 ? "Recording not found" : status === 403 ? "Analytics module is disabled" : status === 503 ? "ClickHouse is unavailable" : "Could not load the replay";
    const body =
      status === 404
        ? "This recording may have been deleted or expired."
        : errorMessage(detailQ.error, "The replay could not be loaded.");
    return (
      <section className="card player">
        <EmptyState
          icon={IconPlayerPlay}
          title={title}
          action={
            gate ? (
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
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
            {formatStartedAt(session.startedAt)} - {formatReplayTime(durationMs)} - {session.browser || "Unknown browser"} - {session.device || "Unknown device"} - {session.country || "Unknown country"}
          </p>
        </div>
        <div className="an-props">
          {errorCount > 0 && (
            <span className="sla" data-s="down">
              {errorCount} {errorCount === 1 ? "error" : "errors"}
            </span>
          )}
          {rageCount > 0 && (
            <span className="sla" data-s="warn">
              {rageCount} rage {rageCount === 1 ? "click" : "clicks"}
            </span>
          )}
          <span className="sla">{session.pageCount} pages</span>
          <span className="sla">{session.clickCount} clicks</span>
        </div>
      </div>

      {timeline.events.length === 0 ? (
        <EmptyState icon={IconPlayerPlay} title="No replay events">
          This session has no stored rrweb events yet, so there is nothing to play.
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
                title="Session replay"
                sandbox=""
                srcDoc={replayDoc}
                referrerPolicy="no-referrer"
              />
            ) : (
              <div className="an-replay-empty">No page snapshot at this point in the recording.</div>
            )}
          </div>

          <div className="an-replay-controls">
            <button
              type="button"
              className="btn icon"
              aria-label={playing ? "Pause replay" : "Play replay"}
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
              aria-label="Replay timeline"
              disabled={durationMs <= 0}
            />
            <span className="an-time">
              {formatReplayTime(timeMs)} / {formatReplayTime(durationMs)}
            </span>
            <Seg
              size="sm"
              label="Playback speed"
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
                  aria-label={`Jump to ${marker.label}`}
                  title={marker.label}
                  onClick={() => jump(marker.atMs)}
                />
              );
            })}
          </div>

          <div className="an-markers">
            <h3>
              Markers
              {markerData.markers.length > 0 && (
                <span className="sub an-marker-count">
                  {markerData.errors.length} {markerData.errors.length === 1 ? "error" : "errors"}, {markerData.rage.length} rage{" "}
                  {markerData.rage.length === 1 ? "click" : "clicks"}
                </span>
              )}
            </h3>
            {markerData.markers.length === 0 ? (
              <p className="sub">No error or rage-click markers in this recording.</p>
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
        <span>{session.chunkCount} chunks</span>
        <span>{session.browser || "Unknown browser"}</span>
        <span>{session.device || "Unknown device"}</span>
        <span>{session.country || "Unknown country"}</span>
      </div>
    </section>
  );
}

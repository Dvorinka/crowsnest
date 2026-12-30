import { IconAdjustmentsHorizontal, IconPlayerPause, IconPlayerPlay, IconRoute, IconSearch, IconTerminal2, IconX } from "@tabler/icons-react";
import { useEffect, useLayoutEffect, useMemo, useRef, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { useLogs, useTelemetryStatus, type LogRecordItem } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Copy } from "@/components/pennant/copy";
import { Card, EmptyState } from "@/components/pennant/kit";
import { clamp, fmt } from "@/components/pennant/lib";
import { Drawer } from "@/components/pennant/overlay";
import { useApp } from "@/components/pennant/state";
import { useWidth } from "@/components/pennant/useWidth";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";

const ROW = 30;
const FACETS = ["level", "service", "host", "container", "environment"] as const;
type FacetKey = (typeof FACETS)[number];
const FACET_LABELS: Record<FacetKey, string> = { level: "logs.facetLevel", service: "logs.facetService", host: "logs.facetHost", container: "logs.facetContainer", environment: "logs.facetEnvironment" };

function levelColor(sev: string | undefined): string {
  const s = (sev ?? "").toLowerCase();
  if (s.includes("err") || s.includes("fatal") || s.includes("crit")) return "var(--red)";
  if (s.includes("warn")) return "var(--amber)";
  return "var(--text-3)";
}

function severityLabel(sev: string | undefined, t: (key: string) => string): string {
  const s = (sev || "info").toLowerCase();
  if (s.includes("err")) return t("components.enums.severityError");
  if (s.includes("fatal") || s.includes("crit")) return t("components.enums.severityFatal");
  if (s.includes("warn")) return t("components.enums.severityWarn");
  if (s.includes("debug")) return t("components.enums.severityDebug");
  if (s.includes("trace")) return t("components.enums.severityTrace");
  if (s.includes("info")) return t("components.enums.severityInfo");
  return sev || t("components.enums.severityInfo");
}

function formatTS(iso: string): string {
  const d = new Date(iso);
  if (Number.isNaN(d.getTime())) return iso;
  return d.toISOString().slice(11, 19);
}

export function LogsPage() {
  const app = useApp();
  const { t } = useTranslate();
  const enabled = useModuleEnabled("logs");
  const statusQ = useTelemetryStatus();
  const chConfigured = statusQ.data?.store?.configured;
  const chAvailable = statusQ.data?.store?.available;
  const [params, setParams] = useSearchParams();

  const q = params.get("q") ?? "";
  const from = params.get("from") ?? undefined;
  const to = params.get("to") ?? undefined;
  const range = (["15m", "1h", "6h", "24h", "7d", "30d"].includes(app.range) ? app.range : "1h") as "15m" | "1h" | "6h" | "24h" | "7d" | "30d";

  const [draftQ, setDraftQ] = useState(q);
  const [tailLines, setTailLines] = useState<LogRecordItem[]>([]);
  const [droppedCount, setDroppedCount] = useState(0);
  const [open, setOpen] = useState<LogRecordItem | null>(null);
  const [facetsOpen, setFacetsOpen] = useState(false);
  const [histTable, setHistTable] = useState(false);

  const patch = (next: Record<string, string | null>) => {
    const u = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (!v) u.delete(k);
      else u.set(k, v);
    }
    setParams(u, { replace: true });
  };

  useEffect(() => setDraftQ(q), [q]);

  const canQuery = enabled && chConfigured === true && chAvailable === true;
  const logsQ = useLogs({ q: q || undefined, range, from, to, limit: 200 }, canQuery);

  // Live SSE tail when Live is on and no fixed custom window is brushed.
  useEffect(() => {
    if (!canQuery || !app.live || (from && to)) return;
    const url = new URL("/api/v1/logs/tail", location.origin);
    if (q && !q.includes(":")) url.searchParams.set("q", q);
    const es = new EventSource(url.toString(), { withCredentials: true });
    es.addEventListener("log", (ev) => {
      try {
        const rec = JSON.parse((ev as MessageEvent<string>).data) as LogRecordItem;
        setTailLines((prev) => [rec, ...prev].slice(0, 200));
      } catch {
        // Ignore malformed frame.
      }
    });
    es.addEventListener("dropped", (ev) => {
      try {
        const data = JSON.parse((ev as MessageEvent<string>).data) as { count: number };
        if (typeof data.count === "number") setDroppedCount(data.count);
      } catch {
        // Ignore.
      }
    });
    return () => es.close();
  }, [canQuery, app.live, from, to, q]);

  const rows = useMemo(() => {
    const base = logsQ.data?.logs ?? [];
    if (!tailLines.length || (from && to)) return base;
    return [...tailLines, ...base].slice(0, 400);
  }, [logsQ.data?.logs, tailLines, from, to]);

  const appendToken = (field: string, value: string) => {
    const token = value.includes(" ") ? `${field}:"${value}"` : `${field}:${value}`;
    const next = q.includes(token) ? q.replace(token, "").replace(/\s+/g, " ").trim() : `${q} ${token}`.trim();
    patch({ q: next || null });
  };

  const otlpEndpoint = `${location.origin}/otlp/v1/logs`;

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.logs")}</h1>
          <p>{t("logs.desc")}</p>
        </div>
        <span className="grow" />
        {canQuery && (
          <button type="button" className="btn" onClick={() => app.setLive(!app.live)} aria-pressed={app.live}>
            {app.live ? <IconPlayerPause size={15} /> : <IconPlayerPlay size={15} />}
            {app.live ? t("logs.pauseTail") : t("logs.resumeTail")}
          </button>
        )}
      </div>

      {statusQ.isSuccess && chConfigured === false && (
        <Card>
          <EmptyState icon={IconTerminal2} title={t("common.telemetryNotConfigured")} action={<Link className="btn pri" to="/settings?tab=modules">{t("common.openModuleSettings")}</Link>}>
            {t("logs.setup")}
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === true && chAvailable === false && (
        <Card>
          <EmptyState icon={IconTerminal2} title={t("common.telemetryUnavailable")}>
            {statusQ.data?.store?.error || t("common.telemetryHealth")}
          </EmptyState>
        </Card>
      )}

      {canQuery && (
        <>
          {!q && (range === "24h" || range === "7d" || range === "30d") && (
            <div className="callout warn" role="note">
              <div className="flex flex-wrap items-center gap-3">
                <span style={{ minWidth: 0, flex: "1 1 260px" }}>{t("logs.wideRangeHint")}</span>
                <button type="button" className="btn sm" onClick={() => app.setRange("1h")}>{t("logs.use1h")}</button>
              </div>
            </div>
          )}
          <form
            className="logq"
            onSubmit={(e) => {
              e.preventDefault();
              setTailLines([]);
              patch({ q: draftQ.trim() || null });
            }}
          >
            <IconSearch size={16} />
            <input value={draftQ} onChange={(e) => setDraftQ(e.target.value)} placeholder={t("logs.searchPlaceholder")} aria-label={t("logs.searchAria")} />
            {draftQ && (
              <button type="button" className="icon-btn" aria-label={t("common.clearSearch")} onClick={() => { setDraftQ(""); setTailLines([]); patch({ q: null }); }}>
                <IconX size={14} />
              </button>
            )}
            <span className="sub nowrap logq-n">{t("logs.showingOf", { shown: fmt(rows.length), total: fmt(logsQ.data?.total ?? 0) })}</span>
            <button type="submit" className="btn sm">{t("common.search")}</button>
          </form>

          {(q || (from && to) || droppedCount > 0) && (
            <div className="flex flex-wrap items-center gap-2">
              {q && (
                <span className="chip">
                  <span className="muted">{t("logs.queryLabel")}</span> {q}
                  <button type="button" aria-label={t("logs.clearQuery")} onClick={() => patch({ q: null })}><IconX size={12} /></button>
                </span>
              )}
              {from && to && (
                <span className="chip">
                  <span className="muted">{t("logs.windowLabel")}</span> {t("logs.windowRange", { from: formatTS(from), to: formatTS(to) })}
                  <button type="button" aria-label={t("logs.clearWindow")} onClick={() => patch({ from: null, to: null })}><IconX size={12} /></button>
                </span>
              )}
              {droppedCount > 0 && <span className="pill warn">{t("logs.dropped", { count: droppedCount })}</span>}
              <button type="button" className="btn sm ghost" onClick={() => { setTailLines([]); setDroppedCount(0); patch({ q: null, from: null, to: null }); }}>
                {t("logs.clearAll")}
              </button>
            </div>
          )}

          <div className="logs-grid">
            <aside className="card logs-aside" data-open={facetsOpen}>
              <button type="button" className="btn sm logs-ftoggle" onClick={() => setFacetsOpen((v) => !v)} aria-expanded={facetsOpen}>
                <IconAdjustmentsHorizontal size={14} /> {t("logs.filters")}
              </button>
              <div className="facets">
                {FACETS.map((k) => {
                  const list = logsQ.data?.facets?.[k] ?? [];
                  const max = Math.max(1, ...list.map((f) => f.count));
                  return (
                    <fieldset key={k} className="facet">
                      <legend className="sub">{t(FACET_LABELS[k])}</legend>
                      {list.length === 0 ? (
                        <span className="sub" style={{ fontSize: 12 }}>{t("common.none")}</span>
                      ) : (
                        list.slice(0, 8).map((f) => (
                          <button
                            key={f.value}
                            type="button"
                            className="facet-row"
                            style={{ width: "100%", border: 0, background: "none", textAlign: "left" }}
                            onClick={() => appendToken(k, f.value)}
                          >
                            <span className="facet-bar">
                              <i style={{ width: `${(f.count / max) * 100}%`, background: k === "level" ? `color-mix(in srgb, ${levelColor(f.value)} 28%, transparent)` : undefined }} />
                              <span>{f.value}</span>
                            </span>
                            <span className="sub">{fmt(f.count)}</span>
                          </button>
                        ))
                      )}
                    </fieldset>
                  );
                })}
              </div>
            </aside>

            <section className="card" style={{ overflow: "hidden" }}>
              <div className="toolbar" style={{ padding: "8px 12px" }}>
                <span className="sub">{t("logs.volumeByLevel")}</span>
                <span className="grow" />
                <button type="button" className="btn sm ghost" onClick={() => setHistTable((v) => !v)}>
                  {histTable ? t("daily.chartLabel") : t("daily.table")}
                </button>
              </div>
              {histTable ? (
                <div className="tw" style={{ maxHeight: 200, overflowY: "auto" }}>
                  <table className="t">
                    <thead><tr><th scope="col">{t("logs.colTime")}</th><th scope="col" className="r">{t("logs.colError")}</th><th scope="col" className="r">{t("logs.colWarn")}</th><th scope="col" className="r">{t("logs.colInfo")}</th><th scope="col" className="r">{t("logs.colDebug")}</th></tr></thead>
                    <tbody>
                      {(logsQ.data?.histogram ?? []).map((b, i) => (
                        <tr key={i}><th scope="row" className="mono">{formatTS(b.time)}</th><td className="r">{b.error}</td><td className="r">{b.warn}</td><td className="r">{b.info}</td><td className="r">{b.debug}</td></tr>
                      ))}
                    </tbody>
                  </table>
                </div>
              ) : (
                <LogHistogram
                  bins={logsQ.data?.histogram ?? []}
                  onBrush={(startIso, endIso) => patch({ from: startIso, to: endIso })}
                  onClear={() => patch({ from: null, to: null })}
                />
              )}
              <QueryState loading={logsQ.isPending} error={logsQ.error}>
                {rows.length === 0 ? (
                  <EmptyState icon={IconTerminal2} title={t("logs.noLogs")}>
                    <p style={{ margin: "0 0 8px" }}>{t("logs.noLogsBody")}</p>
                    <div className="flex flex-wrap items-center justify-center gap-2">
                      <code className="mono text-xs">{otlpEndpoint}</code>
                      <Copy text={otlpEndpoint} label={t("logs.otlpUrl")} />
                    </div>
                  </EmptyState>
                ) : (
                  <LogList rows={rows} onOpen={setOpen} openTs={open?.timestamp ?? ""} />
                )}
              </QueryState>
            </section>
          </div>
        </>
      )}

      <Drawer open={!!open} onClose={() => setOpen(null)} label={t("logs.logLine")}>
        {open && (
          <div className="insp">
            <div className="insp-top">
              <span className="sub" style={{ flex: 1 }}>{t("logs.logLine")}</span>
              <Copy text={JSON.stringify(open, null, 2)} label={t("logs.logJson")} />
              <button type="button" className="icon-btn" aria-label={t("common.close")} onClick={() => setOpen(null)}>
                <IconX size={16} />
              </button>
            </div>
            <div>
              <div className="flex items-center gap-2" style={{ marginBottom: 8 }}>
                <span className="lvl" style={{ color: levelColor(open.severityText) }}>
                  <i style={{ background: levelColor(open.severityText) }} />
                  {severityLabel(open.severityText, t)}
                </span>
                <span className="mono muted">{open.timestamp}</span>
              </div>
              <p className="mono" style={{ margin: 0, fontSize: 13.5, lineHeight: 1.55, overflowWrap: "anywhere" }}>{open.body}</p>
            </div>
            <dl className="facts">
              <div><dt className="mono">service.name</dt><dd className="mono">{open.serviceName}</dd></div>
              {open.traceId && <div><dt className="mono">trace_id</dt><dd className="mono">{open.traceId}</dd></div>}
              {open.spanId && <div><dt className="mono">span_id</dt><dd className="mono">{open.spanId}</dd></div>}
              {Object.entries(open.resourceAttributes ?? {}).map(([k, v]) => (
                <div key={`r:${k}`}><dt className="mono">{k}</dt><dd className="mono">{v}</dd></div>
              ))}
              {Object.entries(open.logAttributes ?? {}).map(([k, v]) => (
                <div key={`l:${k}`}><dt className="mono">{k}</dt><dd className="mono">{v}</dd></div>
              ))}
            </dl>
            <div className="insp-actions">
              {open.traceId && (
                <Link className="btn pri" to={`/traces?trace=${encodeURIComponent(open.traceId)}`}>
                  <IconRoute size={15} /> {t("logs.openTrace")}
                </Link>
              )}
              <button
                type="button"
                className="btn"
                onClick={() => {
                  const t = Date.parse(open.timestamp);
                  if (!Number.isNaN(t)) {
                    const host = open.resourceAttributes?.["host.name"];
                    patch({
                      from: new Date(t - 30_000).toISOString(),
                      to: new Date(t + 30_000).toISOString(),
                      q: host ? `host:${host}` : `service:${open.serviceName}`,
                    });
                  }
                  setOpen(null);
                }}
              >
                {t("logs.linesAroundIt")}
              </button>
            </div>
          </div>
        )}
      </Drawer>
    </div>
  );
}

function LogHistogram({ bins, onBrush, onClear }: { bins: { time: string; error: number; warn: number; info: number; debug: number }[]; onBrush: (from: string, to: string) => void; onClear: () => void }) {
  const { t } = useTranslate();
  const [ref, w] = useWidth<HTMLDivElement>(700);
  const [drag, setDrag] = useState<[number, number] | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const h = 72;
  const n = Math.max(1, bins.length);
  const bw = w / n;
  const max = Math.max(1, ...bins.map((b) => b.error + b.warn + b.info + b.debug));
  const at = (e: React.PointerEvent<SVGSVGElement>) => clamp(Math.floor(((e.clientX - e.currentTarget.getBoundingClientRect().left) / e.currentTarget.getBoundingClientRect().width) * n), 0, n - 1);
  const sel = drag ? [Math.min(...drag), Math.max(...drag)] : null;
  const hb = hover !== null ? bins[hover] : null;
  return (
    <div className="histo">
      <div ref={ref} style={{ position: "relative" }}>
        <svg
          width={w}
          height={h + 20}
          role="img"
          aria-label={t("logs.histAria")}
          style={{ display: "block", cursor: "crosshair", touchAction: "pan-y" }}
          onPointerDown={(e) => {
            if (e.pointerType === "mouse") e.currentTarget.setPointerCapture(e.pointerId);
            const i = at(e);
            setDrag([i, i]);
          }}
          onPointerMove={(e) => {
            const i = at(e);
            setHover(i);
            if (drag) setDrag([drag[0], i]);
          }}
          onPointerUp={() => {
            if (drag && bins.length > 0) {
              const [a, b] = [Math.min(...drag), Math.max(...drag)];
              const t0 = bins[a]?.time;
              const t1 = Date.parse(bins[b]?.time ?? "") + 60_000;
              if (t0 && !Number.isNaN(t1)) onBrush(t0, new Date(t1).toISOString());
            }
            setDrag(null);
          }}
          onPointerLeave={() => setHover(null)}
          onDoubleClick={onClear}
        >
          {bins.map((b, i) => {
            let y = h;
            return (
              <g key={i}>
                {([["debug", "var(--line-2)"], ["info", "var(--line-3)"], ["warn", "var(--amber)"], ["error", "var(--red)"]] as const).map(([k, fill]) => {
                  const hh = (b[k] / max) * h;
                  y -= hh;
                  return hh > 0 ? <rect key={k} x={i * bw + 1} y={y} width={Math.max(1, bw - 2)} height={hh} fill={fill} /> : null;
                })}
              </g>
            );
          })}
          {sel && <rect x={sel[0]! * bw} y={0} width={(sel[1]! - sel[0]! + 1) * bw} height={h} fill="none" stroke="var(--text-3)" strokeDasharray="3 3" rx="3" />}
          <line x1={0} x2={w} y1={h + 0.5} y2={h + 0.5} stroke="var(--line-2)" />
          <g className="axis">
            {bins.length > 0 && <text x={0} y={h + 15} textAnchor="start">{formatTS(bins[0]!.time)}</text>}
            {bins.length > 1 && <text x={w} y={h + 15} textAnchor="end">{formatTS(bins[bins.length - 1]!.time)}</text>}
          </g>
        </svg>
        {hb && hover !== null && !drag && (
          <div className="tip" style={{ left: clamp(hover * bw + 12, 0, Math.max(0, w - 180)), top: 4, minWidth: 150 }}>
            <div className="tip-h">{formatTS(hb.time)}</div>
            <div className="tip-r"><span className="dim">{t("logs.tipError")}</span><b>{hb.error}</b></div>
            <div className="tip-r"><span className="dim">{t("logs.tipWarn")}</span><b>{hb.warn}</b></div>
            <div className="tip-r"><span className="dim">{t("logs.tipInfo")}</span><b>{hb.info}</b></div>
          </div>
        )}
      </div>
    </div>
  );
}

function LogList({ rows, onOpen, openTs }: { rows: LogRecordItem[]; onOpen: (r: LogRecordItem) => void; openTs: string }) {
  const { t } = useTranslate();
  const box = useRef<HTMLDivElement>(null);
  const [top, setTop] = useState(0);
  const [vh, setVh] = useState(520);
  const firstRef = useRef<string | null>(null);
  useEffect(() => {
    const el = box.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setVh(el.clientHeight || 520));
    ro.observe(el);
    return () => ro.disconnect();
  }, []);
  useLayoutEffect(() => {
    const el = box.current;
    const prev = firstRef.current;
    const cur = rows[0] ? `${rows[0].timestamp}:${rows[0].body}` : null;
    if (el && prev && cur && cur !== prev && el.scrollTop > 0) {
      const idx = rows.findIndex((r) => `${r.timestamp}:${r.body}` === prev);
      if (idx > 0) el.scrollTop += idx * ROW;
    }
    firstRef.current = cur;
  }, [rows]);
  const first = Math.max(0, Math.floor(top / ROW) - 10);
  const last = Math.min(rows.length, Math.ceil((top + vh) / ROW) + 10);
  return (
    <div className="vlist" ref={box} onScroll={(e) => setTop(e.currentTarget.scrollTop)} role="region" aria-label={t("logs.logLinesAria", { count: rows.length })}>
      <div style={{ height: Math.max(rows.length * ROW, ROW), position: "relative" }}>
        {rows.slice(first, last).map((r, k) => (
          <button
            key={`${r.timestamp}:${first + k}`}
            type="button"
            className="lrow"
            aria-expanded={openTs === r.timestamp}
            style={{ top: (first + k) * ROW, height: ROW }}
            onClick={() => onOpen(r)}
          >
            <span className="muted">{formatTS(r.timestamp)}</span>
            <span className="lvl" style={{ color: levelColor(r.severityText) }}>
              <i style={{ background: levelColor(r.severityText) }} />
              {severityLabel(r.severityText, t)}
            </span>
            <span className="dim l-svc">{r.serviceName}</span>
            <span className="muted l-host">{r.resourceAttributes?.["host.name"] ?? "-"}</span>
            <span className="lmsg">{r.body}</span>
          </button>
        ))}
      </div>
    </div>
  );
}

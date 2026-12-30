import { IconRoute, IconSearch, IconX } from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { useTelemetryStatus, useTraceDetail, useTraces } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Copy } from "@/components/pennant/copy";
import { Card, EmptyState, Pennant, Seg } from "@/components/pennant/kit";
import { clamp } from "@/components/pennant/lib";
import { TraceWaterfall } from "@/components/pennant/TraceWaterfall";
import { useApp } from "@/components/pennant/state";
import { useWidth } from "@/components/pennant/useWidth";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";

const NB = 24;
const edgeMs = (i: number) => 10 * 10 ** (i / 8);
const fmtMs = (ms: number) => (ms >= 1000 ? `${(ms / 1000).toFixed(ms >= 10000 ? 1 : 2)} s` : `${Math.round(ms)} ms`);
const fmtNs = (ns: number) => fmtMs(ns / 1e6);

export function TracesPage() {
  const app = useApp();
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const enabled = useModuleEnabled("traces");
  const statusQ = useTelemetryStatus();
  const chConfigured = statusQ.data?.store?.configured;
  const chAvailable = statusQ.data?.store?.available;
  const [params, setParams] = useSearchParams();
  const q = params.get("q") ?? "";
  const sort = (params.get("sort") === "new" ? "new" : "slow") as "slow" | "new";
  const minMs = params.get("minMs") ? Number(params.get("minMs")) : undefined;
  const maxMs = params.get("maxMs") ? Number(params.get("maxMs")) : undefined;
  const selectedTrace = params.get("trace") ?? "";
  const range = (["15m", "1h", "6h", "24h", "7d", "30d"].includes(app.range) ? app.range : "1h") as "15m" | "1h" | "6h" | "24h" | "7d" | "30d";

  const [draftQ, setDraftQ] = useState(q);
  const [histTable, setHistTable] = useState(false);

  const patch = (next: Record<string, string | null>) => {
    const u = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (!v) u.delete(k);
      else u.set(k, v);
    }
    setParams(u, { replace: true });
  };

  const canQuery = enabled && chConfigured === true && chAvailable === true;
  const listQ = useTraces({ q: q || undefined, range, minDurationMs: minMs, maxDurationMs: maxMs, sort, limit: 50 }, canQuery);
  const traces = listQ.data?.traces ?? [];
  const activeTraceId = selectedTrace || traces[0]?.traceId || "";
  const detailQ = useTraceDetail(activeTraceId || undefined, canQuery && !!activeTraceId);
  const hist = listQ.data?.histogram ?? Array<number>(NB).fill(0);

  const activeRange: [number, number] = useMemo(() => {
    const lo = minMs !== undefined ? clamp(Math.floor(Math.log10(Math.max(10, minMs) / 10) * 8), 0, NB - 1) : 0;
    const hi = maxMs !== undefined ? clamp(Math.floor(Math.log10(Math.max(10, maxMs) / 10) * 8), 0, NB - 1) : NB - 1;
    return [lo, Math.max(lo, hi)];
  }, [minMs, maxMs]);

  const maxDurNs = Math.max(1, ...traces.map((t) => t.durationNs));
  const otlpEndpoint = `${location.origin}/otlp/v1/traces`;

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.traces")}</h1>
          <p>{t("traces.desc")}</p>
        </div>
      </div>

      {statusQ.isSuccess && chConfigured === false && (
        <Card>
          <EmptyState
            icon={IconRoute}
            title={t("common.telemetryNotConfigured")}
            action={<Link className="btn pri" to="/settings?tab=modules">{t("common.openModuleSettings")}</Link>}
          >
            {t("traces.setup")}
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === true && chAvailable === false && (
        <Card>
          <EmptyState icon={IconRoute} title={t("common.telemetryUnavailable")}>
            {statusQ.data?.store?.error || t("common.telemetryHealth")}
          </EmptyState>
        </Card>
      )}

      {canQuery && (
        <>
          {!q && (range === "24h" || range === "7d" || range === "30d") && (
            <div className="callout warn" role="note">
              <div className="flex flex-wrap items-center gap-3">
                <span style={{ minWidth: 0, flex: "1 1 260px" }}>{t("traces.wideRangeHint")}</span>
                <button type="button" className="btn sm" onClick={() => app.setRange("1h")}>{t("traces.use1h")}</button>
              </div>
            </div>
          )}
          <form
            className="logq"
            onSubmit={(e) => {
              e.preventDefault();
              patch({ q: draftQ.trim() || null, trace: null });
            }}
          >
            <IconSearch size={16} />
            <input
              value={draftQ}
              onChange={(e) => setDraftQ(e.target.value)}
              placeholder={t("traces.searchPlaceholder")}
              aria-label={t("traces.searchAria")}
            />
            {draftQ && (
              <button
                type="button"
                className="icon-btn"
                aria-label={t("common.clearSearch")}
                onClick={() => {
                  setDraftQ("");
                  patch({ q: null, trace: null });
                }}
              >
                <IconX size={14} />
              </button>
            )}
            <button type="submit" className="btn sm">{t("common.search")}</button>
          </form>

          <section className="card" style={{ padding: "16px 16px 12px" }}>
            <div className="card-h" style={{ padding: "0 0 8px", flexWrap: "wrap", gap: 8 }}>
              <h2>{t("traces.requestDuration")}</h2>
              <span className="sub">
                {t("traces.countHint", { count: (listQ.data?.total ?? 0).toLocaleString(locale) })}
              </span>
              <span className="grow" />
              <Seg
                size="sm"
                label={t("traces.durationPreset")}
                items={[
                  { value: "slow", label: t("traces.over1s") },
                  { value: "fast", label: t("traces.under1s") },
                  { value: "all", label: t("alerts.all") },
                ]}
                value={minMs === 1000 && maxMs === undefined ? "slow" : maxMs === 1000 && minMs === undefined ? "fast" : minMs === undefined && maxMs === undefined ? "all" : "all"}
                onChange={(v) => {
                  if (v === "slow") patch({ minMs: "1000", maxMs: null });
                  else if (v === "fast") patch({ minMs: null, maxMs: "1000" });
                  else patch({ minMs: null, maxMs: null });
                }}
              />
              <button type="button" className="btn sm ghost" onClick={() => setHistTable((v) => !v)}>
                {histTable ? t("daily.chartLabel") : t("daily.table")}
              </button>
            </div>
            {histTable ? (
              <div className="tw">
                <table className="t">
                  <thead><tr><th scope="col">{t("traces.colRange")}</th><th scope="col" className="r">{t("traces.colTraces")}</th></tr></thead>
                  <tbody>
                    {hist.map((c, i) => (
                      <tr key={i}><th scope="row" className="mono">{t("traces.rangeTo", { from: fmtMs(edgeMs(i)), to: fmtMs(edgeMs(i + 1)) })}</th><td className="r tabular-nums">{c}</td></tr>
                    ))}
                  </tbody>
                </table>
              </div>
            ) : (
              <DurHist
                counts={hist}
                range={activeRange}
                onRange={([a, b]) => {
                  if (a === 0 && b === NB - 1) patch({ minMs: null, maxMs: null });
                  else patch({ minMs: String(Math.round(edgeMs(a))), maxMs: String(Math.round(edgeMs(b + 1))) });
                }}
              />
            )}
          </section>

          <QueryState loading={listQ.isPending} error={listQ.error}>
            {traces.length === 0 ? (
              <Card>
                <EmptyState icon={IconRoute} title={t("traces.noTraces")}>
                  <p style={{ margin: "0 0 10px" }}>{t("traces.noTracesBody")}</p>
                  <div className="flex flex-wrap items-center justify-center gap-2">
                    <code className="mono text-xs">{otlpEndpoint}</code>
                    <Copy text={otlpEndpoint} label={t("traces.otlpUrl")} />
                  </div>
                </EmptyState>
              </Card>
            ) : (
              <div className="tr-grid">
                <section className="card" style={{ overflow: "hidden" }}>
                  <div className="toolbar">
                    <span className="sub">{t("traces.shown", { count: traces.length })}</span>
                    <span className="grow" />
                    <Seg size="sm" label={t("traces.order")} items={[{ value: "slow", label: t("traces.slowest") }, { value: "new", label: t("traces.newest") }]} value={sort} onChange={(v) => patch({ sort: v })} />
                  </div>
                  <ul className="tr-list">
                    {traces.map((trace) => (
                      <li key={trace.traceId}>
                        <button
                          type="button"
                          className="tr"
                          aria-current={activeTraceId === trace.traceId || undefined}
                          onClick={() => patch({ trace: trace.traceId })}
                        >
                          <span className="tr-top">
                            <Pennant status={trace.errorCount > 0 ? "down" : trace.durationNs >= 1e9 ? "warn" : "up"} size={13} />
                            <span className="tr-name">{trace.rootSpanName || trace.traceId}</span>
                            <b>{fmtNs(trace.durationNs)}</b>
                          </span>
                          <span className="tr-bot">
                            <span className="tr-bar" style={{ width: `${Math.max(6, (trace.durationNs / maxDurNs) * 100)}%` }} />
                            <span className="sub nowrap">{t("traces.spansCount", { count: trace.spanCount, service: trace.rootService })}</span>
                          </span>
                        </button>
                      </li>
                    ))}
                  </ul>
                </section>

                <QueryState loading={detailQ.isPending} error={detailQ.error}>
                  {detailQ.data ? <TraceWaterfall key={detailQ.data.traceId} detail={detailQ.data} /> : <div />}
                </QueryState>
              </div>
            )}
          </QueryState>
        </>
      )}
    </div>
  );
}

function DurHist({ counts, range, onRange }: { counts: number[]; range: [number, number]; onRange: (r: [number, number]) => void }) {
  const { t } = useTranslate();
  const [ref, w] = useWidth<HTMLDivElement>(900);
  const [drag, setDrag] = useState<[number, number] | null>(null);
  const [hover, setHover] = useState<number | null>(null);
  const h = 112;
  const bw = w / NB;
  const max = Math.max(1, ...counts);
  const at = (e: React.PointerEvent<SVGSVGElement>) => {
    const r = e.currentTarget.getBoundingClientRect();
    return clamp(Math.floor(((e.clientX - r.left) / r.width) * NB), 0, NB - 1);
  };
  const sel = drag ? ([Math.min(...drag), Math.max(...drag)] as const) : range;
  return (
    <div ref={ref} style={{ position: "relative" }}>
      <svg
        width={w}
        height={h + 22}
        role="img"
        aria-label={t("traces.histAria")}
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
          if (drag) onRange([Math.min(...drag), Math.max(...drag)]);
          setDrag(null);
        }}
        onPointerLeave={() => setHover(null)}
        onDoubleClick={() => onRange([0, NB - 1])}
      >
        <rect x={sel[0] * bw} y={0} width={(sel[1] - sel[0] + 1) * bw} height={h} rx="8" fill="color-mix(in srgb, var(--text) 4%, transparent)" stroke="var(--line-3)" strokeDasharray="3 3" />
        {counts.map((c, i) => {
          const bh = (c / max) * (h - 8);
          const inSel = i >= sel[0] && i <= sel[1];
          return (
            <rect
              key={i}
              x={i * bw + 2}
              y={h - bh}
              width={Math.max(1, bw - 4)}
              height={Math.max(c ? 2 : 0, bh)}
              rx="3"
              fill={hover === i ? "var(--text)" : i >= 16 ? "var(--amber)" : "var(--text-3)"}
              opacity={inSel ? 1 : 0.35}
            />
          );
        })}
        <line x1={0} x2={w} y1={h + 0.5} y2={h + 0.5} stroke="var(--line-2)" />
        <g className="axis">
          {(["10 ms", "100 ms", "1 s", "10 s"] as const).map((l, k) => (
            <text key={l} x={k * 8 * bw} y={h + 16} textAnchor={k === 0 ? "start" : k === 3 ? "end" : "middle"}>
              {l}
            </text>
          ))}
        </g>
      </svg>
      {hover !== null && !drag && (
        <div className="tip" style={{ left: clamp(hover * bw + bw + 6, 0, Math.max(0, w - 190)), top: 4, minWidth: 0 }}>
          <div className="tip-h">{t("traces.rangeTo", { from: fmtMs(edgeMs(hover)), to: fmtMs(edgeMs(hover + 1)) })}</div>
          <b>{counts[hover]}</b> {t("traces.tracesUnit")}
        </div>
      )}
    </div>
  );
}

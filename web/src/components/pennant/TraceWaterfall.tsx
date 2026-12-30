import { IconChevronDown, IconChevronRight, IconDatabase, IconFlame, IconRoute, IconTerminal2 } from "@tabler/icons-react";
import { useEffect, useMemo, useRef, useState } from "react";
import { Link } from "react-router";

import type { TraceDetailResponse, TraceDetailSpan } from "@/api/hooks";
import { Card, Pennant, Seg } from "@/components/pennant/kit";
import { SpanIdentityMark } from "@/components/pennant/SpanIdentity";
import { resolveSpanIdentity, type ResolvedIdentity } from "@/lib/span-identity";
import { useTranslate } from "@/lib/i18n";

const ROW_H = 34;
const SVC_TONES = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];

function fmtDurNs(ns: number): string {
  const ms = ns / 1e6;
  if (ms >= 1000) return `${(ms / 1000).toFixed(ms >= 10000 ? 1 : 2)} s`;
  if (ms >= 1) return `${Math.round(ms * 10) / 10} ms`;
  return `${Math.round(ns / 1000)} us`;
}

type ProcessedSpan = {
  span: TraceDetailSpan;
  startNs: number;
  endNs: number;
  durNs: number;
  selfNs: number;
  depth: number;
  onCriticalPath: boolean;
  clockSkewed: boolean;
  identity: ResolvedIdentity;
};

type DisplayRow =
  | { kind: "span"; key: string; item: ProcessedSpan; childCount: number }
  | { kind: "group"; key: string; groupKey: string; depth: number; items: ProcessedSpan[]; count: number; totalDurNs: number; errors: number; minStartNs: number; maxEndNs: number; first: ProcessedSpan };

function mergedDuration(intervals: [number, number][]): number {
  if (intervals.length === 0) return 0;
  const sorted = [...intervals].sort((a, b) => a[0] - b[0]);
  let total = 0;
  let [curS, curE] = sorted[0]!;
  for (let i = 1; i < sorted.length; i++) {
    const [s, e] = sorted[i]!;
    if (s <= curE) {
      if (e > curE) curE = e;
    } else {
      total += Math.max(0, curE - curS);
      curS = s;
      curE = e;
    }
  }
  total += Math.max(0, curE - curS);
  return total;
}

function buildTraceModel(spans: TraceDetailSpan[]) {
  if (spans.length === 0) {
    return { rows: [] as DisplayRow[], processed: [] as ProcessedSpan[], totalNs: 1, services: [] as string[], skewCount: 0, byId: new Map<string, ProcessedSpan>() };
  }
  // Deduplicate by spanId so replayed batches cannot multiply tree walks.
  const seenIds = new Set<string>();
  const uniqueSpans = spans.filter((sp) => {
    if (!sp.spanId || seenIds.has(sp.spanId)) return false;
    seenIds.add(sp.spanId);
    return true;
  });
  const parsed = uniqueSpans.map((sp) => ({
    span: sp,
    tsNs: Date.parse(sp.timestamp) * 1e6 || 0,
    durNs: Math.max(0, sp.duration || 0),
  }));
  const originNs = Math.min(...parsed.map((p) => p.tsNs));
  const bySpanId = new Map<string, (typeof parsed)[number]>();
  const children = new Map<string, (typeof parsed)[number][]>();
  for (const p of parsed) {
    bySpanId.set(p.span.spanId, p);
  }
  const roots: (typeof parsed)[number][] = [];
  for (const p of parsed) {
    const pid = p.span.parentSpanId;
    if (pid && pid !== p.span.spanId && bySpanId.has(pid)) {
      const list = children.get(pid);
      if (list) list.push(p);
      else children.set(pid, [p]);
    } else {
      roots.push(p);
    }
  }
  roots.sort((a, b) => a.tsNs - b.tsNs);

  let maxEndNs = 1;
  let skewCount = 0;
  const processedMap = new Map<string, ProcessedSpan>();
  const criticalSet = new Set<string>();

  const computeSubtreeEnd = (p: (typeof parsed)[number], stack: Set<string>): number => {
    if (stack.has(p.span.spanId)) return Math.max(0, p.tsNs - originNs) + p.durNs;
    stack.add(p.span.spanId);
    let best = Math.max(0, p.tsNs - originNs) + p.durNs;
    const kids = children.get(p.span.spanId) ?? [];
    for (const k of kids) {
      const ke = computeSubtreeEnd(k, stack);
      if (ke > best) best = ke;
    }
    stack.delete(p.span.spanId);
    return best;
  };

  // Mark critical path by following the child that finishes latest at each step.
  const markCritical = (p: (typeof parsed)[number], seen: Set<string>) => {
    if (seen.has(p.span.spanId)) return;
    seen.add(p.span.spanId);
    criticalSet.add(p.span.spanId);
    const kids = children.get(p.span.spanId) ?? [];
    if (kids.length === 0) return;
    let bestChild: (typeof parsed)[number] | null = null;
    let bestEnd = -1;
    for (const k of kids) {
      const ke = computeSubtreeEnd(k, new Set([p.span.spanId]));
      if (ke > bestEnd) {
        bestEnd = ke;
        bestChild = k;
      }
    }
    if (bestChild) markCritical(bestChild, seen);
  };
  let dominantRoot = roots[0];
  let dominantEnd = -1;
  for (const r of roots) {
    const re = computeSubtreeEnd(r, new Set());
    if (re > dominantEnd) {
      dominantEnd = re;
      dominantRoot = r;
    }
  }
  if (dominantRoot) markCritical(dominantRoot, new Set());

  const flat: ProcessedSpan[] = [];
  const walked = new Set<string>();
  const walk = (p: (typeof parsed)[number], depth: number, parentStartNs: number) => {
    if (walked.has(p.span.spanId)) return;
    walked.add(p.span.spanId);
    let startNs = Math.max(0, p.tsNs - originNs);
    let clockSkewed = false;
    if (depth > 0 && startNs < parentStartNs) {
      startNs = parentStartNs;
      clockSkewed = true;
      skewCount++;
    }
    const endNs = startNs + p.durNs;
    if (endNs > maxEndNs) maxEndNs = endNs;
    const kids = (children.get(p.span.spanId) ?? []).sort((a, b) => a.tsNs - b.tsNs);
    const kidIntervals: [number, number][] = kids.map((k) => {
      const ks = Math.max(startNs, Math.max(0, k.tsNs - originNs));
      return [ks, ks + k.durNs];
    });
    const selfNs = Math.max(0, p.durNs - mergedDuration(kidIntervals));
    const item: ProcessedSpan = {
      span: p.span,
      startNs,
      endNs,
      durNs: p.durNs,
      selfNs,
      depth,
      onCriticalPath: criticalSet.has(p.span.spanId),
      clockSkewed,
      identity: resolveSpanIdentity({
        spanName: p.span.spanName,
        serviceName: p.span.serviceName,
        spanAttributes: p.span.spanAttributes,
        resourceAttributes: p.span.resourceAttributes,
        dependencyType: p.span.dependencyType,
        dependencySystem: p.span.dependencySystem,
        dependencyTarget: p.span.dependencyTarget,
      }),
    };
    processedMap.set(p.span.spanId, item);
    flat.push(item);
    for (const k of kids) walk(k, depth + 1, startNs);
  };
  for (const r of roots) walk(r, 0, 0);

  const services = [...new Set(uniqueSpans.map((s) => s.serviceName).filter(Boolean))];
  return { processed: flat, totalNs: maxEndNs, services, skewCount, byId: processedMap, children };
}

function buildRows(model: ReturnType<typeof buildTraceModel>, expandedGroups: Set<string>, collapseEnabled: boolean): DisplayRow[] {
  if (!collapseEnabled) {
    return model.processed.map((item) => ({
      kind: "span",
      key: item.span.spanId,
      item,
      childCount: model.children?.get(item.span.spanId)?.length ?? 0,
    }));
  }
  const rows: DisplayRow[] = [];
  const childrenMap = model.children ?? new Map();
  let i = 0;
  while (i < model.processed.length) {
    const cur = model.processed[i]!;
    const hasKids = (childrenMap.get(cur.span.spanId)?.length ?? 0) > 0;
    if (!hasKids) {
      const sig = `${cur.depth}|${cur.span.parentSpanId ?? ""}|${cur.span.serviceName}|${cur.span.spanName}|${cur.span.statusCode}|${cur.span.dependencyTarget ?? ""}`;
      let j = i + 1;
      while (j < model.processed.length) {
        const next = model.processed[j]!;
        const nextKids = (childrenMap.get(next.span.spanId)?.length ?? 0) > 0;
        const nextSig = `${next.depth}|${next.span.parentSpanId ?? ""}|${next.span.serviceName}|${next.span.spanName}|${next.span.statusCode}|${next.span.dependencyTarget ?? ""}`;
        if (!nextKids && nextSig === sig) j++;
        else break;
      }
      const runLen = j - i;
      if (runLen >= 3) {
        const slice = model.processed.slice(i, j);
        const groupKey = `${sig}:${cur.span.spanId}`;
        const expanded = expandedGroups.has(groupKey);
        const minStartNs = Math.min(...slice.map((x) => x.startNs));
        const maxEndNs = Math.max(...slice.map((x) => x.endNs));
        rows.push({
          kind: "group",
          key: `grp:${groupKey}`,
          groupKey,
          depth: cur.depth,
          items: slice,
          count: runLen,
          totalDurNs: slice.reduce((acc, x) => acc + x.durNs, 0),
          errors: slice.filter((x) => x.span.statusCode === "error").length,
          minStartNs,
          maxEndNs,
          first: cur,
        });
        if (expanded) {
          for (const it of slice) rows.push({ kind: "span", key: it.span.spanId, item: it, childCount: 0 });
        }
        i = j;
        continue;
      }
    }
    rows.push({ kind: "span", key: cur.span.spanId, item: cur, childCount: childrenMap.get(cur.span.spanId)?.length ?? 0 });
    i++;
  }
  return rows;
}

export function TraceWaterfall({ detail }: { detail: TraceDetailResponse }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const statusLabel = (code: string) => (code === "error" ? t("components.traceWaterfall.statusError") : code === "ok" ? t("components.traceWaterfall.statusOk") : code === "unset" ? t("components.traceWaterfall.statusUnset") : code);
  const [view, setView] = useState<"waterfall" | "diagram" | "table">("waterfall");
  const [onlyCritical, setOnlyCritical] = useState(false);
  const [collapseRepeats, setCollapseRepeats] = useState(true);
  const [expandedGroups, setExpandedGroups] = useState<Set<string>>(() => new Set());
  const [selectedSpanId, setSelectedSpanId] = useState<string | null>(null);

  const model = useMemo(() => buildTraceModel(detail.spans), [detail.spans]);
  const svcColor = useMemo(() => {
    const map = new Map<string, string>();
    model.services.forEach((s, i) => map.set(s, SVC_TONES[i % SVC_TONES.length]!));
    return map;
  }, [model.services]);

  const rows = useMemo(() => {
    const built = buildRows(model, expandedGroups, collapseRepeats);
    if (!onlyCritical) return built;
    return built.filter((r) => (r.kind === "span" ? r.item.onCriticalPath : r.items.some((x) => x.onCriticalPath)));
  }, [model, expandedGroups, collapseRepeats, onlyCritical]);

  const selected = (selectedSpanId ? model.byId.get(selectedSpanId) : null) ?? model.processed[0] ?? null;

  // Virtualization window for smooth 5,000-span traces.
  const scrollRef = useRef<HTMLDivElement>(null);
  const [scrollTop, setScrollTop] = useState(0);
  const [vh, setVh] = useState(480);
  useEffect(() => {
    const el = scrollRef.current;
    if (!el) return;
    const ro = new ResizeObserver(() => setVh(el.clientHeight || 480));
    ro.observe(el);
    return () => ro.disconnect();
  }, [view]);
  const firstIdx = Math.max(0, Math.floor(scrollTop / ROW_H) - 10);
  const lastIdx = Math.min(rows.length, Math.ceil((scrollTop + vh) / ROW_H) + 10);

  const toggleGroup = (gk: string) => {
    setExpandedGroups((prev) => {
      const next = new Set(prev);
      if (next.has(gk)) next.delete(gk);
      else next.add(gk);
      return next;
    });
  };

  // Per-trace call diagram edges merging repeated sibling calls.
  const diagramEdges = useMemo(() => {
    const map = new Map<string, { from: string; to: string; count: number; errors: number; minNs: number; maxNs: number; targetType: string }>();
    for (const p of model.processed) {
      const parent = p.span.parentSpanId ? model.byId.get(p.span.parentSpanId) : null;
      if (parent && parent.span.serviceName !== p.span.serviceName) {
        const key = `${parent.span.serviceName}->${p.span.serviceName}`;
        const cur = map.get(key) ?? { from: parent.span.serviceName, to: p.span.serviceName, count: 0, errors: 0, minNs: p.durNs, maxNs: p.durNs, targetType: "service" };
        cur.count++;
        if (p.span.statusCode === "error") cur.errors++;
        cur.minNs = Math.min(cur.minNs, p.durNs);
        cur.maxNs = Math.max(cur.maxNs, p.durNs);
        map.set(key, cur);
      }
      if (p.span.dependencyTarget && (!parent || p.span.effectiveKind === "client" || p.span.effectiveKind === "producer")) {
        const to = `${p.span.dependencyType || "dep"}:${p.span.dependencyTarget}`;
        const key = `${p.span.serviceName}->${to}`;
        const cur = map.get(key) ?? { from: p.span.serviceName, to, count: 0, errors: 0, minNs: p.durNs, maxNs: p.durNs, targetType: p.span.dependencyType || "http" };
        cur.count++;
        if (p.span.statusCode === "error") cur.errors++;
        cur.minNs = Math.min(cur.minNs, p.durNs);
        cur.maxNs = Math.max(cur.maxNs, p.durNs);
        map.set(key, cur);
      }
    }
    return [...map.values()].sort((a, b) => b.count - a.count);
  }, [model]);

  const errorCount = model.processed.filter((p) => p.span.statusCode === "error").length;

  return (
    <div className="stack" style={{ gap: 16 }}>
      <section className="card" style={{ overflow: "hidden" }}>
        <header className="card-h" style={{ paddingBottom: 12, borderBottom: "1px solid var(--line)", flexWrap: "wrap", gap: 8 }}>
          <h2>{model.processed[0]?.span.spanName ?? detail.traceId}</h2>
          <span className={errorCount > 0 ? "pill down" : "pill up"}>
            <Pennant status={errorCount > 0 ? "down" : "up"} size={12} />
            {errorCount > 0 ? (errorCount === 1 ? t("components.traceWaterfall.errorsOne") : t("components.traceWaterfall.errorsMany", { count: errorCount })) : t("components.traceWaterfall.ok")}
          </span>
          <span className="sub">
            {t("components.traceWaterfall.summary", {
              duration: fmtDurNs(model.totalNs),
              spans: detail.spans.length.toLocaleString(locale),
              capped: detail.truncated ? t("components.traceWaterfall.capped") : "",
              services: model.services.length.toLocaleString(locale),
            })}
          </span>
          {model.skewCount > 0 && <span className="pill warn">{t("components.traceWaterfall.clockSkew", { count: model.skewCount })}</span>}
          <span className="grow" />
          <Seg
            size="sm"
            label={t("components.traceWaterfall.viewLabel")}
            items={[
              { value: "waterfall", label: t("components.traceWaterfall.waterfall") },
              { value: "diagram", label: t("components.traceWaterfall.diagram") },
              { value: "table", label: t("components.traceWaterfall.table") },
            ]}
            value={view}
            onChange={setView}
          />
        </header>

        <div className="wf-legend">
          {model.services.slice(0, 8).map((s) => (
            <span key={s}>
              <span className="key" style={{ background: svcColor.get(s) }} />
              {s}
            </span>
          ))}
          <span className="grow" />
          <button type="button" className={onlyCritical ? "btn sm pri" : "btn sm"} onClick={() => setOnlyCritical((v) => !v)} aria-pressed={onlyCritical}>
            <IconFlame size={13} /> {t("components.traceWaterfall.criticalPath")}
          </button>
          <button type="button" className={collapseRepeats ? "btn sm" : "btn sm ghost"} onClick={() => setCollapseRepeats((v) => !v)} aria-pressed={collapseRepeats}>
            {t("components.traceWaterfall.collapseRepeats")}
          </button>
        </div>

        {view === "waterfall" && (
          <div
            ref={scrollRef}
            className="wf-scroll"
            style={{ maxHeight: 520, overflowY: "auto" }}
            onScroll={(e) => setScrollTop(e.currentTarget.scrollTop)}
            aria-label={t("components.traceWaterfall.waterfallAria", { count: rows.length })}
          >
            <div style={{ height: Math.max(rows.length * ROW_H, ROW_H), position: "relative" }}>
              {rows.slice(firstIdx, lastIdx).map((r, offset) => {
                const top = (firstIdx + offset) * ROW_H;
                if (r.kind === "group") {
                  const left = (r.minStartNs / model.totalNs) * 100;
                  const width = Math.max(0.8, ((r.maxEndNs - r.minStartNs) / model.totalNs) * 100);
                  const open = expandedGroups.has(r.groupKey);
                  return (
                    <button
                      key={r.key}
                      type="button"
                      className="wf-row wf-group"
                      style={{ position: "absolute", top, left: 0, right: 0, height: ROW_H }}
                      aria-expanded={open}
                      onClick={() => toggleGroup(r.groupKey)}
                    >
                      <span className="wf-name" style={{ paddingLeft: 12 + Math.min(r.depth, 8) * 14 }}>
                        {open ? <IconChevronDown size={13} /> : <IconChevronRight size={13} />}
                        <SpanIdentityMark identity={r.first.identity} size={16} />
                        <span className="truncate">{r.first.identity.operation} {r.first.identity.target !== r.first.identity.operation ? r.first.identity.target : ""} x{r.count}</span>
                      </span>
                      <span className="wf-track">
                        <span className="wf-bar" style={{ left: `${left}%`, width: `${width}%`, background: svcColor.get(r.first.span.serviceName) ?? "var(--d1)", opacity: 0.45 }} />
                        <span className="wf-dur" style={{ left: `calc(${Math.min(left + width, 86)}% + 6px)` }}>
                          {t("components.traceWaterfall.groupTotal", {
                            duration: fmtDurNs(r.totalDurNs),
                            errors: r.errors > 0 ? t("components.traceWaterfall.groupErrors", { count: r.errors }) : "",
                          })}
                        </span>
                      </span>
                    </button>
                  );
                }
                const it = r.item;
                const left = (it.startNs / model.totalNs) * 100;
                const width = Math.max(0.6, (it.durNs / model.totalNs) * 100);
                const selfPct = it.durNs > 0 ? Math.min(100, (it.selfNs / it.durNs) * 100) : 100;
                const color = svcColor.get(it.span.serviceName) ?? "var(--d1)";
                const pos = width > 24 ? { left: `calc(${left}% + 8px)` } : left + width > 82 ? { right: `calc(${100 - left}% + 6px)` } : { left: `calc(${left + width}% + 6px)` };
                return (
                  <button
                    key={r.key}
                    type="button"
                    className="wf-row"
                    aria-current={selected?.span.spanId === it.span.spanId || undefined}
                    style={{ position: "absolute", top, left: 0, right: 0, height: ROW_H }}
                    onClick={() => setSelectedSpanId(it.span.spanId)}
                  >
                    <span className="wf-name" style={{ paddingLeft: 12 + Math.min(it.depth, 8) * 14 }}>
                      <SpanIdentityMark identity={it.identity} size={16} />
                      <span style={{ color: it.span.statusCode === "error" ? "var(--red)" : undefined }}>
                        {it.identity.operation}
                        {it.identity.target && it.identity.target !== it.identity.operation ? ` ${it.identity.target}` : ""}
                      </span>
                    </span>
                    <span className="wf-track">
                      <span
                        className="wf-bar"
                        style={{
                          left: `${left}%`,
                          width: `${width}%`,
                          background: `color-mix(in srgb, ${color} 45%, var(--raise-2))`,
                          boxShadow: it.span.statusCode === "error" ? "inset 0 0 0 1px var(--red)" : it.onCriticalPath ? "inset 0 0 0 1px var(--text)" : undefined,
                        }}
                      >
                        <i className="wf-self" style={{ width: `${selfPct}%`, background: color }} />
                      </span>
                      <span className="wf-dur" style={{ ...pos, color: width > 24 ? "var(--text)" : undefined }}>
                        {fmtDurNs(it.durNs)}
                      </span>
                    </span>
                  </button>
                );
              })}
            </div>
          </div>
        )}

        {view === "diagram" && (
          <div style={{ padding: 16 }}>
            {diagramEdges.length === 0 ? (
              <p className="sub m-0">{t("components.traceWaterfall.diagramEmpty")}</p>
            ) : (
              <div className="tw">
                <table className="t">
                  <thead>
                    <tr>
                      <th scope="col">{t("components.traceWaterfall.colCaller")}</th>
                      <th scope="col">{t("components.traceWaterfall.colTarget")}</th>
                      <th scope="col" className="r">{t("components.traceWaterfall.colCalls")}</th>
                      <th scope="col" className="r">{t("components.traceWaterfall.colErrors")}</th>
                      <th scope="col" className="r">{t("components.traceWaterfall.colDurationRange")}</th>
                    </tr>
                  </thead>
                  <tbody>
                    {diagramEdges.map((e) => (
                      <tr key={`${e.from}->${e.to}`}>
                        <th scope="row" className="mono">{e.from}</th>
                        <td className="mono">{e.to}</td>
                        <td className="r tabular-nums">{e.count}</td>
                        <td className="r tabular-nums" style={{ color: e.errors > 0 ? "var(--red)" : undefined }}>{e.errors}</td>
                        <td className="r mono tabular-nums">{fmtDurNs(e.minNs)} - {fmtDurNs(e.maxNs)}</td>
                      </tr>
                    ))}
                  </tbody>
                </table>
              </div>
            )}
          </div>
        )}

        {view === "table" && (
          <div className="tw" style={{ maxHeight: 520, overflowY: "auto" }}>
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("components.traceWaterfall.colSpan")}</th>
                  <th scope="col">{t("components.traceWaterfall.colService")}</th>
                  <th scope="col" className="hide-sm">{t("components.traceWaterfall.colKind")}</th>
                  <th scope="col" className="r">{t("components.traceWaterfall.colTotal")}</th>
                  <th scope="col" className="r hide-sm">{t("components.traceWaterfall.colSelf")}</th>
                  <th scope="col" className="r">{t("components.traceWaterfall.colStatus")}</th>
                </tr>
              </thead>
              <tbody>
                {model.processed.slice(0, 500).map((it) => (
                  <tr key={it.span.spanId} className="click" onClick={() => setSelectedSpanId(it.span.spanId)}>
                    <th scope="row">
                      <span className="cellx" style={{ gap: 8 }}>
                        <SpanIdentityMark identity={it.identity} size={16} />
                        <span className="truncate">{it.span.spanName}</span>
                      </span>
                    </th>
                    <td className="mono">{it.span.serviceName}</td>
                    <td className="hide-sm">{it.span.effectiveKind}</td>
                    <td className="r mono tabular-nums">{fmtDurNs(it.durNs)}</td>
                    <td className="r mono tabular-nums hide-sm">{fmtDurNs(it.selfNs)}</td>
                    <td className="r">
                      <span className={it.span.statusCode === "error" ? "pill down" : "pill up"}>{statusLabel(it.span.statusCode)}</span>
                    </td>
                  </tr>
                ))}
              </tbody>
            </table>
            {model.processed.length > 500 && <p className="empty-line">{t("components.traceWaterfall.showingFirst", { total: model.processed.length.toLocaleString(locale) })}</p>}
          </div>
        )}
      </section>

      {selected && (
        <Card
          title={
            <span className="flex flex-wrap items-center gap-2">
              <SpanIdentityMark identity={selected.identity} size={18} />
              <span>{selected.identity.operation}</span>
              <span className="sub mono">{selected.span.serviceName}</span>
            </span>
          }
          action={
            <div className="flex flex-wrap gap-2">
              <Link className="btn sm" to={`/logs?q=${encodeURIComponent(`trace:${detail.traceId}`)}`}>
                <IconTerminal2 size={14} /> {t("components.traceWaterfall.logsCount", { count: detail.logCount })}
              </Link>
              <Link className="btn sm" to={`/services?focus=${encodeURIComponent(`service:${selected.span.serviceName}`)}`}>
                <IconRoute size={14} /> {t("components.traceWaterfall.serviceMap")}
              </Link>
              {selected.span.dependencyTarget && (
                <Link className="btn sm" to={`/services?focus=${encodeURIComponent(selected.span.dependencyTarget)}`}>
                  <IconDatabase size={14} /> {selected.span.dependencyTarget}
                </Link>
              )}
            </div>
          }
        >
          <div className="kv kv-4" style={{ marginBottom: 14 }}>
            <div className="kv-i"><span className="sub">{t("components.traceWaterfall.totalDuration")}</span><b className="mono">{fmtDurNs(selected.durNs)}</b></div>
            <div className="kv-i"><span className="sub">{t("components.traceWaterfall.selfTime")}</span><b className="mono">{fmtDurNs(selected.selfNs)}</b></div>
            <div className="kv-i"><span className="sub">{t("components.traceWaterfall.offset")}</span><b className="mono">{fmtDurNs(selected.startNs)}</b></div>
            <div className="kv-i"><span className="sub">{t("components.traceWaterfall.kindWrittenEffective")}</span><b className="mono">{selected.span.spanKind} / {selected.span.effectiveKind}</b></div>
          </div>

          {selected.identity.detail && (
            <p className="mono sub" style={{ margin: "0 0 12px", overflowWrap: "anywhere" }}>{selected.identity.detail}</p>
          )}

          {detail.linkedIssues.length > 0 && (
            <div style={{ marginBottom: 14 }}>
              <div className="sub" style={{ marginBottom: 6 }}>{t("components.traceWaterfall.linkedIssues")}</div>
              <div className="flex flex-wrap gap-2">
                {detail.linkedIssues.map((iss) => (
                  <Link key={iss.id} className="pill down" to={`/issues?id=${encodeURIComponent(iss.id)}`}>
                    {iss.title} ({iss.eventCount})
                  </Link>
                ))}
              </div>
            </div>
          )}

          <div className="tw">
            <table className="t">
              <tbody>
                <tr><th scope="row" className="mono muted" style={{ width: "26%" }}>trace_id</th><td className="mono" style={{ overflowWrap: "anywhere" }}>{selected.span.traceId}</td></tr>
                <tr><th scope="row" className="mono muted">span_id</th><td className="mono">{selected.span.spanId}</td></tr>
                {selected.span.parentSpanId && <tr><th scope="row" className="mono muted">parent_span_id</th><td className="mono">{selected.span.parentSpanId}</td></tr>}
                {Object.entries(selected.span.spanAttributes ?? {}).map(([k, v]) => (
                  <tr key={`sa:${k}`}><th scope="row" className="mono muted">{k}</th><td className="mono" style={{ overflowWrap: "anywhere" }}>{v}</td></tr>
                ))}
                {Object.entries(selected.span.resourceAttributes ?? {}).map(([k, v]) => (
                  <tr key={`ra:${k}`}><th scope="row" className="mono muted">resource.{k}</th><td className="mono" style={{ overflowWrap: "anywhere" }}>{v}</td></tr>
                ))}
              </tbody>
            </table>
          </div>

          {(selected.span.events?.length ?? 0) > 0 && (
            <div style={{ marginTop: 14 }}>
              <div className="sub" style={{ marginBottom: 6 }}>{t("components.traceWaterfall.spanEvents", { count: selected.span.events?.length ?? 0 })}</div>
              <ul className="rows">
                {selected.span.events?.map((ev, i) => (
                  <li key={i} className="row" style={{ cursor: "default" }}>
                    <b className="mono">{ev.name}</b>
                    <span className="sub mono" style={{ overflowWrap: "anywhere" }}>
                      {Object.entries(ev.attributes ?? {}).map(([k, v]) => `${k}=${v}`).join(" ")}
                    </span>
                  </li>
                ))}
              </ul>
            </div>
          )}
        </Card>
      )}
    </div>
  );
}

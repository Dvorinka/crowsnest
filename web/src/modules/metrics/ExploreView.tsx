import {
  IconChartLine,
  IconCopy,
  IconPinned,
  IconPinnedFilled,
  IconPlayerPlay,
  IconSearch,
  IconX,
} from "@tabler/icons-react";
import { useEffect, useMemo, useState } from "react";

import { useChangeEvents, useMetricsLabelValues, useMetricsLabels, useMetricsMetadata, useMetricsQueryRange, type PromRangeSeries } from "@/api/hooks";
import { SeriesChart, type Series } from "@/components/charts";
import { Card, EmptyState, Seg, Spark } from "@/components/pennant/kit";
import { minutesOf } from "@/components/pennant/lib";
import { SortTh, useSort } from "@/components/pennant/sort";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { useTranslate } from "@/lib/i18n";
import { pluralCategory } from "@/lib/translate";
import { parseDate } from "@/lib/format";
import { COLORS, PROMQL_FUNCS, RANGE_SECONDS, RANGE_STEP, avgFinite, formatMetricVal, metricChoices, metricUnit, seriesId, seriesLabel, type ProcessedRow, type Rank } from "./helpers";

export function ExploreView({ enabled, onAlert }: { enabled: boolean; onAlert: (expr: string) => void }) {
  const { range, live, toast } = useApp();
  const { t, lang } = useTranslate();
  const metricLocale = lang === "cs" ? "cs-CZ" : "en";
  const metricNamesQ = useMetricsLabelValues("__name__", enabled);
  const labelNamesQ = useMetricsLabels(enabled);
  const metadataQ = useMetricsMetadata(enabled);
  const changeEventsQ = useChangeEvents(undefined, enabled);

  const metricNames = metricNamesQ.data ?? [];
  const labelNames = labelNamesQ.data ?? [];
  const metadata = metadataQ.data ?? {};

  const choices = metricChoices(metricNames);
  const [browse, setBrowse] = useState(false);
  const [search, setSearch] = useState("");
  const [draft, setDraft] = useState<string | null>(null);
  const [query, setQuery] = useState<string | null>(null);
  const [rank, setRank] = useState<Rank>("moved");
  const [compare, setCompare] = useState(false);
  const [filter, setFilter] = useState("");
  const [focus, setFocus] = useState<string | null>(null);
  const [pinned, setPinned] = useState<Set<string>>(new Set());
  const [showAll, setShowAll] = useState(false);
  const [suggestOpen, setSuggestOpen] = useState(false);
  const effectiveQuery = query ?? choices[0]?.query ?? "";
  const activeDraft = draft ?? effectiveQuery;
  const [nowSec, setNowSec] = useState(() => Math.floor(Date.now() / 1000));
  useEffect(() => {
    if (!live) return;
    const update = () => {
      if (!document.hidden) setNowSec(Math.floor(Date.now() / 1000));
    };
    update();
    const timer = window.setInterval(update, 30_000);
    document.addEventListener("visibilitychange", update);
    return () => {
      window.clearInterval(timer);
      document.removeEventListener("visibilitychange", update);
    };
  }, [live]);
  const span = RANGE_SECONDS[range];
  const step = RANGE_STEP[range];
  const startSec = nowSec - span;
  const endSec = nowSec;

  const rangeQ = useMetricsQueryRange(effectiveQuery, startSec, endSec, step, enabled);
  const prevQ = useMetricsQueryRange(effectiveQuery, startSec - 7 * 86400, endSec - 7 * 86400, step, enabled && compare);

  const activeUnit = metricUnit(effectiveQuery, metadata[effectiveQuery]?.[0]?.unit);
  const unitFn = (v: number) => formatMetricVal(v, activeUnit, metricLocale);

  const rawSeries: PromRangeSeries[] = useMemo(() => {
    if (rangeQ.data?.resultType !== "matrix" || !Array.isArray(rangeQ.data.result)) return [];
    return rangeQ.data.result as PromRangeSeries[];
  }, [rangeQ.data]);

  const prevSeries: PromRangeSeries[] = useMemo(() => {
    if (!compare || prevQ.data?.resultType !== "matrix" || !Array.isArray(prevQ.data.result)) return [];
    return prevQ.data.result as PromRangeSeries[];
  }, [compare, prevQ.data]);

  const { rows, chartSeries, t0Min, stepMin } = useMemo(() => {
    const gridLen = Math.max(2, Math.floor((endSec - startSec) / step) + 1);
    const alignValues = (pts: [number, string][], offsetSec = 0) => {
      const out = Array<number>(gridLen).fill(NaN);
      for (const [ts, raw] of pts) {
        const idx = Math.round((ts + offsetSec - startSec) / step);
        const val = Number(raw);
        if (idx >= 0 && idx < gridLen && Number.isFinite(val)) out[idx] = val;
      }
      return out;
    };
    const prevMap = new Map<string, number[]>();
    for (const s of prevSeries) {
      prevMap.set(seriesId(s.metric), alignValues(s.values, 7 * 86400));
    }
    const built: ProcessedRow[] = rawSeries.map((s) => {
      const id = seriesId(s.metric);
      const values = alignValues(s.values);
      const finite = values.filter((v) => Number.isFinite(v));
      const now = finite.length ? finite[finite.length - 1]! : NaN;
      const half = Math.max(1, Math.floor(values.length / 2));
      const was = avgFinite(values.slice(0, half));
      const peak = finite.length ? Math.max(...finite) : NaN;
      const change = Number.isFinite(now) && Number.isFinite(was) && was !== 0 ? (now - was) / was : 0;
      const prevVals = prevMap.get(id);
      return {
        id,
        name: s.metric.host || s.metric.monitor || s.metric.route || s.metric.instance || seriesLabel(s.metric, t("metrics.seriesWord")),
        sub: s.metric.node || s.metric.job || s.metric.type || s.metric.env || t("metrics.seriesWord"),
        values,
        now,
        was,
        peak,
        change,
        big: false,
        prevAvg: prevVals ? avgFinite(prevVals) : undefined,
      };
    });
    const top = Math.max(0, ...built.map((r) => (Number.isFinite(r.peak) ? r.peak : 0)));
    const delta = (r: ProcessedRow) => (Number.isFinite(r.now) && Number.isFinite(r.was) ? Math.abs(r.now - r.was) : 0);
    for (const r of built) r.big = Math.abs(r.change) >= 0.2 && delta(r) >= top * 0.05;
    const score = (r: ProcessedRow) => (rank === "moved" ? delta(r) : Number.isFinite(r.now) ? r.now : -1);
    [...built]
      .sort((a, b) => score(b) - score(a))
      .slice(0, COLORS.length)
      .forEach((r, i) => {
        r.color = COLORS[i];
      });

    const mainSeries: Series[] = built.map((r) => ({
      id: r.id,
      name: r.name,
      values: r.values,
      color: r.color ?? (pinned.has(r.id) ? "var(--text)" : undefined),
    }));
    if (compare) {
      for (const r of built.filter((r) => r.color)) {
        const pv = prevMap.get(r.id);
        if (pv && pv.some((v) => Number.isFinite(v))) {
          mainSeries.push({ id: `${r.id}:prev`, name: t("metrics.seriesPrevName", { name: r.name }), values: pv });
        }
      }
    }
    return {
      rows: built,
      chartSeries: mainSeries,
      t0Min: minutesOf(startSec * 1000),
      stepMin: step / 60,
    };
  }, [rawSeries, prevSeries, startSec, endSec, step, rank, pinned, compare, t]);

  const filtered = useMemo(() => {
    const s = filter.trim().toLowerCase();
    return s ? rows.filter((r) => r.name.toLowerCase().includes(s) || r.sub.toLowerCase().includes(s)) : rows;
  }, [rows, filter]);

  const { sorted, sort, toggle } = useSort(filtered, { key: "lead", dir: -1 }, (r, k) => {
    if (k === "name") return r.name;
    if (k === "now") return Number.isFinite(r.now) ? r.now : -Infinity;
    if (k === "was") return Number.isFinite(r.was) ? r.was : -Infinity;
    if (k === "peak") return Number.isFinite(r.peak) ? r.peak : -Infinity;
    if (k === "change") return r.change;
    return (r.color ? 10 - COLORS.indexOf(r.color) : 0) + Math.abs(r.change);
  });
  const visible = showAll ? sorted : sorted.slice(0, 12);

  const suggestions = useMemo(() => {
    const parts = activeDraft.split(/[^a-zA-Z0-9_:]/);
    const token = (parts[parts.length - 1] ?? "").toLowerCase();
    const pool = [
      ...metricNames.map((n) => ({ label: n, kind: "metric", insert: n })),
      ...labelNames.filter((n) => n !== "__name__").map((n) => ({ label: n, kind: "label", insert: `${n}=""` })),
      ...PROMQL_FUNCS.map((n) => ({ label: n, kind: "fn", insert: n })),
    ];
    return pool.filter((item) => !token || item.label.toLowerCase().includes(token)).slice(0, 8);
  }, [activeDraft, metricNames, labelNames]);

  const applySuggestion = (value: string) => {
    const next = activeDraft.replace(/[a-zA-Z0-9_:]*$/, value);
    setDraft(next);
    if (!value.endsWith("(") && !value.endsWith('""')) {
      setQuery(next);
    }
    setSuggestOpen(false);
  };

  const runQuery = (override?: string) => {
    const next = (override ?? activeDraft).trim();
    if (!next) return;
    setDraft(next);
    setQuery(next);
    if (next === effectiveQuery) void rangeQ.refetch();
    setBrowse(false);
    setSuggestOpen(false);
  };

  const marks = useMemo(() => {
    const items = changeEventsQ.data ?? [];
    return items
      .filter((c) => c.kind === "deploy" || c.kind === "config")
      .flatMap((c) => {
        const d = parseDate(c.occurredAt);
        return d ? [{ min: minutesOf(d.getTime()), label: c.version || c.title }] : [];
      })
      .filter((m) => Number.isFinite(m.min));
  }, [changeEventsQ.data]);

  const togglePin = (id: string) =>
    setPinned((s) => {
      const next = new Set(s);
      if (next.has(id)) next.delete(id);
      else next.add(id);
      return next;
    });

  const lead = useMemo(() => {
    if (!rows.length) return null;
    return [...rows].sort((a, b) => Math.abs((b.now || 0) - (b.was || 0)) - Math.abs((a.now || 0) - (a.was || 0)))[0]!;
  }, [rows]);

  const hasEarlier = lead ? lead.values.filter((v) => Number.isFinite(v)).length > 1 && Number.isFinite(lead.was) : false;
  let answer: string;
  if (lead) {
    const vars = {
      name: lead.name,
      now: unitFn(lead.now),
      earlier: hasEarlier ? t("metrics.exploreEarlier", { was: unitFn(lead.was) }) : "",
      count: rows.length,
    };
    const category = pluralCategory(rows.length);
    answer = category === "one"
      ? t("metrics.exploreAnswerOne", vars)
      : category === "few"
        ? t("metrics.exploreAnswerFew", vars)
        : t("metrics.exploreAnswerMany", vars);
  } else {
    answer = rangeQ.isFetching ? t("metrics.runningQuery") : t("metrics.noMatchingRange");
  }

  return (
    <div className="space-y-4 metric-explore">
      <div className="bar">
        {choices.map(({ label, query }) => <button key={query} className="filter-chip" aria-pressed={effectiveQuery === query}
          data-on={effectiveQuery === query || undefined} onClick={() => runQuery(query)}>{t(label)}</button>)}
        <button className="btn sm" aria-expanded={browse} onClick={() => setBrowse(!browse)}><IconSearch size={15} />{t("daily.available")} ({metricNames.length})</button>
      </div>
      {metricNamesQ.error && <p role="alert" className="callout down">{metricNamesQ.error.message}</p>}
      {browse && <div className="metric-browser">
        <input type="search" className="input" aria-label={t("daily.available")} placeholder={t("nav.search")} value={search} onChange={(e) => setSearch(e.target.value)} />
        <div className="grid max-h-60 overflow-y-auto">
          {metricNames.filter((name) => name.toLowerCase().includes(search.toLowerCase())).map((name) =>
            <button type="button" className="mono text-left break-all p-2 hover:bg-raise-2" key={name} onClick={() => runQuery(name)}>{name}</button>)}
        </div>
      </div>}
      <Card pad={false}>
        <div className="mq-wrap">
          <div className="mq">
            <span className="mq-lang">PromQL</span>
            <input
              type="text"
              className="mq-input"
              aria-label={t("metrics.promqlQueryAria")}
              value={activeDraft}
              onFocus={() => setSuggestOpen(true)}
              onBlur={() => setTimeout(() => setSuggestOpen(false), 120)}
              onChange={(e) => {
                setDraft(e.target.value);
                setSuggestOpen(true);
              }}
              onKeyDown={(e) => {
                if (e.key === "Enter") {
                  e.preventDefault();
                  runQuery();
                } else if (e.key === "Escape") {
                  setSuggestOpen(false);
                }
              }}
              placeholder="rate(http_requests_total[5m])"
            />
            <Button size="sm" onClick={() => runQuery()} disabled={!activeDraft.trim() || rangeQ.isFetching}>
              <IconPlayerPlay size={14} /> {t("metrics.run")}
            </Button>
            <button
              type="button"
              className="icon-btn"
              aria-label={t("metrics.copyQuery")}
              disabled={!activeDraft}
              onClick={async () => {
                try {
                  await navigator.clipboard.writeText(activeDraft);
                  toast(t("metrics.queryCopied"));
                } catch {
                  toast(t("metrics.queryCopyError"), { tone: "down" });
                }
              }}
            >
              <IconCopy size={15} />
            </button>
          </div>
          {suggestOpen && suggestions.length > 0 && (
            <div className="mq-suggest" role="listbox" aria-label={t("metrics.suggestionsAria")}>
              {suggestions.map((item) => (
                <button
                  key={`${item.kind}:${item.label}`}
                  type="button"
                  onMouseDown={(e) => e.preventDefault()}
                  onClick={() => applySuggestion(item.insert)}
                >
                  <span className="mono">{item.label}</span>
                  <span className="sub">
                    {item.kind === "metric" ? t("metrics.suggestMetric") : item.kind === "label" ? t("metrics.suggestLabel") : t("metrics.suggestFn")}
                  </span>
                </button>
              ))}
            </div>
          )}
        </div>

        <div className="card-h" style={{ paddingTop: 16 }}>
          <div style={{ minWidth: 0 }}>
            <h2 className="mono" style={{ fontSize: 14, fontWeight: 550 }}>{effectiveQuery}</h2>
            <p className="dim" style={{ margin: "4px 0 0", fontSize: 13.5, maxWidth: "80ch" }}>{answer}</p>
          </div>
          <span className="grow" />
          <div className="flex flex-wrap items-center gap-2">
            {effectiveQuery && <Button size="sm" variant="outline" onClick={() => onAlert(effectiveQuery)}>{t("metrics.createAlert")}</Button>}
            <Button size="sm" variant={compare ? "default" : "outline"} onClick={() => setCompare((v) => !v)}>
              {t("metrics.compareLastWeek")}
            </Button>
            <Seg
              size="sm"
              label={t("metrics.highlightFive")}
              items={[
                { value: "moved", label: t("metrics.movedMost") },
                { value: "highest", label: t("metrics.areHighest") },
              ]}
              value={rank}
              onChange={setRank}
            />
          </div>
        </div>

        <div style={{ padding: "4px 16px 12px" }}>
          {rangeQ.error ? (
            <div className="py-10 text-center text-[13px] text-danger-foreground">{rangeQ.error.message}</div>
          ) : rows.length === 0 && !rangeQ.isFetching ? (
            <EmptyState icon={IconChartLine} title={effectiveQuery ? t("metrics.noMatchingSeries") : t("metrics.chooseMetric")}>
              {t("metrics.emptyExploreBody")}
            </EmptyState>
          ) : (
            <SeriesChart
              series={chartSeries}
              t0={t0Min}
              step={stepMin}
              unit={unitFn}
              h={280}
              focus={focus}
              onFocus={setFocus}
              onPick={togglePin}
              marks={marks}
            />
          )}
        </div>

        {rows.length > 0 && (
          <>
            <div className="mq-tools">
              <label className="input" style={{ width: 280, maxWidth: "100%" }}>
                <IconSearch size={15} />
                <input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder={t("metrics.filterSeriesPlaceholder", { count: rows.length })} aria-label={t("metrics.filterSeriesAria")} />
                {filter && (
                  <button type="button" className="icon-btn" style={{ width: 24, height: 24 }} aria-label={t("metrics.clearFilter")} onClick={() => setFilter("")}>
                    <IconX size={13} />
                  </button>
                )}
              </label>
              {pinned.size > 0 && (
                <span className="chip">
                  {t("metrics.pinnedCount", { count: pinned.size })}
                  <button type="button" aria-label={t("metrics.unpinAll")} onClick={() => setPinned(new Set())}>
                    <IconX size={12} />
                  </button>
                </span>
              )}
            </div>
            <div className="tw">
              <table className="t mt">
                <thead>
                  <tr>
                    <SortTh k="name" sort={sort} toggle={toggle} first={1}>{t("metrics.colSeries")}</SortTh>
                    <th scope="col" className="hide-sm">{t("metrics.colShape")}</th>
                    <SortTh k="was" sort={sort} toggle={toggle} className="r hide-sm">{t("metrics.colEarlier")}</SortTh>
                    <SortTh k="now" sort={sort} toggle={toggle} className="r">{t("metrics.colLatest")}</SortTh>
                    <SortTh k="change" sort={sort} toggle={toggle} className="r">{t("metrics.colChange")}</SortTh>
                    {compare && <th scope="col" className="r hide-sm">{t("metrics.colPrev7d")}</th>}
                    <SortTh k="peak" sort={sort} toggle={toggle} className="r hide-sm">{t("metrics.colPeak")}</SortTh>
                    <th scope="col" className="r hide-sm" style={{ width: 52 }}><span className="sr">{t("metrics.colPin")}</span></th>
                  </tr>
                </thead>
                <tbody>
                  {visible.map((r) => {
                    const pin = pinned.has(r.id);
                    const c = r.color ?? (pin ? "var(--text)" : undefined);
                    const pct = Math.round(r.change * 100);
                    return (
                      <tr key={r.id} className="click" data-focus={focus === r.id || undefined} onPointerEnter={() => setFocus(r.id)} onPointerLeave={() => setFocus(null)} onClick={() => togglePin(r.id)}>
                        <th scope="row">
                          <span className="cellx">
                            <span className="key" style={{ background: c ?? "var(--line-3)", width: 10, height: 10 }} />
                            <span style={{ minWidth: 0 }}>
                              <b className="mono" style={{ fontWeight: 550, display: "block", overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{r.name}</b>
                              <span className="sub">{r.sub}</span>
                            </span>
                          </span>
                        </th>
                        <td className="hide-sm">
                          <Spark values={r.values.filter((v) => Number.isFinite(v))} w={110} h={22} color={c ?? "var(--text-3)"} />
                        </td>
                        <td className="r hide-sm dim tabular-nums">{unitFn(r.was)}</td>
                        <td className="r tabular-nums" style={{ fontWeight: 550 }}>{unitFn(r.now)}</td>
                        <td className="r tabular-nums">
                          {Math.abs(pct) < 5 ? <span className="muted">{t("metrics.flat")}</span> : <span className="delta" data-big={r.big || undefined}>{pct > 0 ? `+${pct}%` : `${pct}%`}</span>}
                        </td>
                        {compare && <td className="r hide-sm dim tabular-nums">{r.prevAvg !== undefined && Number.isFinite(r.prevAvg) ? unitFn(r.prevAvg) : "-"}</td>}
                        <td className="r hide-sm dim tabular-nums">{unitFn(r.peak)}</td>
                        <td className="r hide-sm">
                          <button
                            type="button"
                            className="icon-btn"
                            aria-pressed={pin}
                            aria-label={pin ? t("metrics.unpinNamed", { name: r.name }) : t("metrics.pinNamed", { name: r.name })}
                            onClick={(e) => {
                              e.stopPropagation();
                              togglePin(r.id);
                            }}
                          >
                            {pin ? <IconPinnedFilled size={15} /> : <IconPinned size={15} />}
                          </button>
                        </td>
                      </tr>
                    );
                  })}
                </tbody>
              </table>
            </div>
            {sorted.length > 12 && (
              <button type="button" className="more" onClick={() => setShowAll((v) => !v)}>
                {showAll ? t("metrics.showFirst12") : t("metrics.showAllSeries", { count: sorted.length })}
              </button>
            )}
          </>
        )}
      </Card>
    </div>
  );
}

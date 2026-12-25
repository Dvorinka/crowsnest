import {
  IconChartLine,
  IconCopy,
  IconPinned,
  IconPinnedFilled,
  IconPlayerPlay,
  IconSearch,
  IconX,
} from "@tabler/icons-react";
import { useMemo, useState } from "react";

import { useChangeEvents, useMetricsLabelValues, useMetricsLabels, useMetricsMetadata, useMetricsQueryRange, type PromRangeSeries } from "@/api/hooks";
import { SeriesChart, type Series } from "@/components/charts";
import { Card, EmptyState, Seg, Spark } from "@/components/pennant/kit";
import { minutesOf } from "@/components/pennant/lib";
import { SortTh, useSort } from "@/components/pennant/sort";
import { useApp } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { parseDate } from "@/lib/format";
import { COLORS, PROMQL_FUNCS, RANGE_SECONDS, RANGE_STEP, avgFinite, formatMetricVal, seriesId, seriesLabel, type ProcessedRow, type Rank } from "./helpers";

export function ExploreView({ enabled }: { enabled: boolean }) {
  const { range, toast } = useApp();
  const metricNamesQ = useMetricsLabelValues("__name__", enabled);
  const labelNamesQ = useMetricsLabels(enabled);
  const metadataQ = useMetricsMetadata(enabled);
  const changeEventsQ = useChangeEvents(undefined, enabled);

  const metricNames = metricNamesQ.data ?? [];
  const labelNames = labelNamesQ.data ?? [];
  const metadata = metadataQ.data ?? {};

  const [draft, setDraft] = useState("node_cpu_usage_percent");
  const [query, setQuery] = useState("node_cpu_usage_percent");
  const [rank, setRank] = useState<Rank>("moved");
  const [compare, setCompare] = useState(false);
  const [filter, setFilter] = useState("");
  const [focus, setFocus] = useState<string | null>(null);
  const [pinned, setPinned] = useState<Set<string>>(new Set());
  const [showAll, setShowAll] = useState(false);
  const [suggestOpen, setSuggestOpen] = useState(false);
  const [autoSeeded, setAutoSeeded] = useState(false);

  const effectiveQuery = useMemo(() => {
    if (!autoSeeded && metricNames.length > 0 && !metricNames.includes(query) && query === "node_cpu_usage_percent") {
      return metricNames[0]!;
    }
    return query;
  }, [autoSeeded, metricNames, query]);

  const activeDraft = !autoSeeded && metricNames.length > 0 && draft === "node_cpu_usage_percent" && !metricNames.includes(draft) ? metricNames[0]! : draft;

  // Round up to the next minute so freshly ingested samples in the current minute are included.
  const [nowSec] = useState(() => Math.ceil(Date.now() / 1000 / 60) * 60);
  const span = RANGE_SECONDS[range];
  const step = RANGE_STEP[range];
  const startSec = nowSec - span;
  const endSec = nowSec;

  const rangeQ = useMetricsQueryRange(effectiveQuery, startSec, endSec, step, enabled);
  const prevQ = useMetricsQueryRange(effectiveQuery, startSec - 7 * 86400, endSec - 7 * 86400, step, enabled && compare);

  const activeUnit = useMemo(() => {
    const hit = metricNames.find((m) => effectiveQuery.includes(m));
    const u = hit ? metadata[hit]?.[0]?.unit : undefined;
    if (u) return u;
    if (effectiveQuery.includes("percent")) return "percent";
    if (effectiveQuery.includes("_ms")) return "ms";
    if (effectiveQuery.includes("_seconds")) return "seconds";
    return undefined;
  }, [effectiveQuery, metricNames, metadata]);

  const unitFn = (v: number) => formatMetricVal(v, activeUnit);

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
        name: seriesLabel(s.metric),
        sub: s.metric.job ?? s.metric.instance ?? s.metric.env ?? "series",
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
      .slice(0, 4)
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
      for (const r of built.slice(0, 4)) {
        const pv = prevMap.get(r.id);
        if (pv && pv.some((v) => Number.isFinite(v))) {
          mainSeries.push({ id: `${r.id}:prev`, name: `${r.name} (7d ago)`, values: pv });
        }
      }
    }
    return {
      rows: built,
      chartSeries: mainSeries,
      t0Min: minutesOf(startSec * 1000),
      stepMin: step / 60,
    };
  }, [rawSeries, prevSeries, startSec, endSec, step, rank, pinned, compare]);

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
    setAutoSeeded(true);
    setDraft(next);
    if (!value.endsWith("(") && !value.endsWith('""')) {
      setQuery(next);
    }
    setSuggestOpen(false);
  };

  const runQuery = (override?: string) => {
    const next = (override ?? activeDraft).trim();
    if (!next) return;
    setAutoSeeded(true);
    setDraft(next);
    setQuery(next);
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
  const answer = lead
    ? `${lead.name} is at ${unitFn(lead.now)}${hasEarlier ? ` (was ${unitFn(lead.was)} earlier in the window)` : ""}. ${rows.length} ${rows.length === 1 ? "series" : "series"} returned.`
    : rangeQ.isFetching
      ? "Running PromQL query..."
      : "No matching series in the selected range.";

  return (
    <div className="space-y-4">
      {metricNames.length > 0 && (
        <div className="metric-chips" aria-label="Metric browser">
          {metricNames.slice(0, 12).map((name) => (
            <button
              key={name}
              type="button"
              className="filter-chip"
              data-on={effectiveQuery === name || undefined}
              onClick={() => runQuery(name)}
            >
              <span className="mono">{name}</span>
            </button>
          ))}
        </div>
      )}

      <Card pad={false}>
        <div className="mq-wrap">
          <div className="mq">
            <span className="mq-lang">PromQL</span>
            <input
              type="text"
              className="mq-input"
              aria-label="PromQL query"
              value={activeDraft}
              onFocus={() => setSuggestOpen(true)}
              onBlur={() => setTimeout(() => setSuggestOpen(false), 120)}
              onChange={(e) => {
                setAutoSeeded(true);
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
            <Button size="sm" onClick={() => runQuery()} disabled={rangeQ.isFetching}>
              <IconPlayerPlay size={14} /> Run
            </Button>
            <button
              type="button"
              className="icon-btn"
              aria-label="Copy query"
              onClick={() => {
                navigator.clipboard?.writeText(activeDraft).catch(() => {});
                toast("Query copied");
              }}
            >
              <IconCopy size={15} />
            </button>
          </div>
          {suggestOpen && suggestions.length > 0 && (
            <div className="mq-suggest" role="listbox" aria-label="PromQL suggestions">
              {suggestions.map((item) => (
                <button
                  key={`${item.kind}:${item.label}`}
                  type="button"
                  onMouseDown={(e) => {
                    e.preventDefault();
                    applySuggestion(item.insert);
                  }}
                >
                  <span className="mono">{item.label}</span>
                  <span className="sub">{item.kind}</span>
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
            <Button size="sm" variant={compare ? "default" : "outline"} onClick={() => setCompare((v) => !v)}>
              Compare last week
            </Button>
            <Seg
              size="sm"
              label="Colour the four that"
              items={[
                { value: "moved", label: "Moved most" },
                { value: "highest", label: "Are highest" },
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
            <EmptyState icon={IconChartLine} title="No metric series yet">
              Send Prometheus Remote Write batches to /api/v1/write, OTLP metrics to /otlp/v1/metrics, or add a scrape target under Targets.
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
                <input value={filter} onChange={(e) => setFilter(e.target.value)} placeholder={`Filter ${rows.length} series`} aria-label="Filter series" />
                {filter && (
                  <button type="button" className="icon-btn" style={{ width: 22, height: 22 }} aria-label="Clear filter" onClick={() => setFilter("")}>
                    <IconX size={13} />
                  </button>
                )}
              </label>
              {pinned.size > 0 && (
                <span className="chip">
                  {pinned.size} pinned
                  <button type="button" aria-label="Unpin all" onClick={() => setPinned(new Set())}>
                    <IconX size={12} />
                  </button>
                </span>
              )}
            </div>
            <div className="tw">
              <table className="t mt">
                <thead>
                  <tr>
                    <SortTh k="name" sort={sort} toggle={toggle} first={1}>Series</SortTh>
                    <th scope="col" className="hide-sm">Shape</th>
                    <SortTh k="was" sort={sort} toggle={toggle} className="r hide-sm">Earlier</SortTh>
                    <SortTh k="now" sort={sort} toggle={toggle} className="r">Latest</SortTh>
                    <SortTh k="change" sort={sort} toggle={toggle} className="r">Change</SortTh>
                    {compare && <th scope="col" className="r hide-sm">7d ago</th>}
                    <SortTh k="peak" sort={sort} toggle={toggle} className="r hide-sm">Peak</SortTh>
                    <th scope="col" className="r hide-sm" style={{ width: 52 }}><span className="sr">Pin</span></th>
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
                          {Math.abs(pct) < 5 ? <span className="muted">flat</span> : <span className="delta" data-big={r.big || undefined}>{pct > 0 ? `+${pct}%` : `${pct}%`}</span>}
                        </td>
                        {compare && <td className="r hide-sm dim tabular-nums">{r.prevAvg !== undefined && Number.isFinite(r.prevAvg) ? unitFn(r.prevAvg) : "-"}</td>}
                        <td className="r hide-sm dim tabular-nums">{unitFn(r.peak)}</td>
                        <td className="r hide-sm">
                          <button
                            type="button"
                            className="icon-btn"
                            aria-pressed={pin}
                            aria-label={pin ? `Unpin ${r.name}` : `Pin ${r.name}`}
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
                {showAll ? "Show the first 12" : `Show all ${sorted.length}`}
              </button>
            )}
          </>
        )}
      </Card>
    </div>
  );
}

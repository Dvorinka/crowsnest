import {
  IconAlertTriangle,
  IconChartLine,
  IconCopy,
  IconPinned,
  IconPinnedFilled,
  IconPlayerPlay,
  IconPlus,
  IconRefresh,
  IconSearch,
  IconTrash,
  IconUpload,
  IconX,
} from "@tabler/icons-react";
import { useMemo, useState } from "react";

import {
  useChannels,
  useChangeEvents,
  useCreateMetricAlertRule,
  useCreateScrapeTarget,
  useDeleteMetricAlertRule,
  useDeleteScrapeTarget,
  useEvaluateMetricAlertRule,
  useImportPrometheus,
  useMetricAlertRules,
  useMetricsCardinality,
  useMetricsLabels,
  useMetricsLabelValues,
  useMetricsMetadata,
  useMetricsQueryRange,
  useRunScrapeTarget,
  useScrapeTargets,
  useUpdateMetricAlertRule,
  useUpdateScrapeTarget,
  type MetricAlertRule,
  type PromRangeSeries,
  type ScrapeTarget,
} from "@/api/hooks";
import { Card, EmptyState, Pennant, Seg, Spark, type Status } from "@/components/pennant/kit";
import { minutesOf } from "@/components/pennant/lib";
import { SeriesChart, type Series } from "@/components/pennant/SeriesChart";
import { SortTh, useSort } from "@/components/pennant/sort";
import { useApp, type Range } from "@/components/pennant/state";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import { Input } from "@/components/ui/input";
import { formatShort, parseDate } from "@/lib/format";
import { useModuleEnabled } from "@/lib/modules";

type Tab = "explore" | "cardinality" | "targets" | "alerts";
type Rank = "moved" | "highest";

const RANGE_SECONDS: Record<Range, number> = {
  "1h": 3600,
  "6h": 6 * 3600,
  "24h": 24 * 3600,
  "7d": 7 * 86400,
  "30d": 30 * 86400,
};

const RANGE_STEP: Record<Range, number> = {
  "1h": 30,
  "6h": 120,
  "24h": 300,
  "7d": 1800,
  "30d": 7200,
};

const COLORS = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];
const PROMQL_FUNCS = ["rate(", "irate(", "sum by (", "avg by (", "max(", "min(", "histogram_quantile(0.95, ", "increase("];
const fmtNum = new Intl.NumberFormat("en", { maximumFractionDigits: 2 });

function formatMetricVal(v: number, unit?: string): string {
  if (!Number.isFinite(v)) return "-";
  if (unit === "percent") return `${Math.round(v)}%`;
  if (unit === "ms") return v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`;
  if (unit === "seconds") return v < 1 ? `${Math.round(v * 1000)} ms` : `${v.toFixed(2)} s`;
  if (Math.abs(v) >= 1e9) return `${(v / 1e9).toFixed(2)}B`;
  if (Math.abs(v) >= 1e6) return `${(v / 1e6).toFixed(2)}M`;
  if (Math.abs(v) >= 1e3) return `${(v / 1e3).toFixed(1)}k`;
  return fmtNum.format(v);
}

function seriesLabel(m: Record<string, string>): string {
  const name = m.__name__ ?? "";
  const rest = Object.entries(m)
    .filter(([k]) => k !== "__name__")
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k}=${v}`);
  if (!rest.length) return name || "series";
  return name ? `${name} {${rest.join(", ")}}` : rest.join(", ");
}

function seriesId(m: Record<string, string>): string {
  return Object.entries(m)
    .sort(([a], [b]) => a.localeCompare(b))
    .map(([k, v]) => `${k}=${v}`)
    .join(",");
}

function avgFinite(vals: number[]): number {
  const good = vals.filter((v) => Number.isFinite(v));
  return good.length ? good.reduce((s, v) => s + v, 0) / good.length : NaN;
}

type ProcessedRow = {
  id: string;
  name: string;
  sub: string;
  values: number[];
  now: number;
  was: number;
  peak: number;
  change: number;
  big: boolean;
  color?: string;
  prevAvg?: number;
};

function ExploreView({ enabled }: { enabled: boolean }) {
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

function CardinalityView({ enabled }: { enabled: boolean }) {
  const cardQ = useMetricsCardinality(enabled);
  const c = cardQ.data;
  if (cardQ.error) return <Card><p className="text-[13px] text-danger-foreground">{cardQ.error.message}</p></Card>;
  if (!c) return <Card><p className="sub">Loading cardinality...</p></Card>;
  const maxMetric = Math.max(1, ...c.topMetrics.map((m) => m.series));
  const maxLabel = Math.max(1, ...c.topLabels.map((l) => l.series));
  const retentionDays = Math.round(c.retentionSeconds / 86400);

  return (
    <div className="space-y-4">
      <dl className="kv kv-4">
        <div className="kv-i"><dt>Active series</dt><dd className="tabular-nums">{fmtNum.format(c.activeSeries)}</dd></div>
        <div className="kv-i"><dt>Unique metrics</dt><dd className="tabular-nums">{fmtNum.format(c.uniqueMetrics)}</dd></div>
        <div className="kv-i"><dt>Dropped series</dt><dd className="tabular-nums">{fmtNum.format(c.droppedSeries)}</dd></div>
        <div className="kv-i"><dt>Retention / mode</dt><dd className="tabular-nums">{retentionDays}d {c.mode}</dd></div>
      </dl>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title="Top metrics by series" sub={`Limit ${fmtNum.format(c.maxSeriesPerMetric)} series per metric`}>
          {c.topMetrics.length === 0 ? (
            <p className="sub">No active series recorded yet.</p>
          ) : (
            <div className="space-y-2.5">
              {c.topMetrics.map((m) => (
                <div key={m.name} className="space-y-1">
                  <div className="flex items-center justify-between gap-2 text-[13px]">
                    <span className="mono truncate">{m.name}</span>
                    <span className="mono text-text-3 tabular-nums">{m.series}</span>
                  </div>
                  <div className="card-bar">
                    <span style={{ width: `${Math.max(4, (m.series / maxMetric) * 100)}%` }} />
                  </div>
                </div>
              ))}
            </div>
          )}
        </Card>
        <Card title="Top labels by series" sub="Distinct values and attached series count">
          {c.topLabels.length === 0 ? (
            <p className="sub">No label cardinality data yet.</p>
          ) : (
            <div className="space-y-2.5">
              {c.topLabels.map((l) => (
                <div key={l.name} className="space-y-1">
                  <div className="flex items-center justify-between gap-2 text-[13px]">
                    <span className="mono truncate">{l.name}</span>
                    <span className="mono text-text-3 tabular-nums">{l.values} vals / {l.series} series</span>
                  </div>
                  <div className="card-bar">
                    <span style={{ width: `${Math.max(4, (l.series / maxLabel) * 100)}%` }} />
                  </div>
                </div>
              ))}
            </div>
          )}
        </Card>
      </div>
    </div>
  );
}

function ImportYamlDialog({ kindDefault, open, onOpenChange }: { kindDefault: "scrape" | "rules" | "alertmanager"; open: boolean; onOpenChange: (v: boolean) => void }) {
  const imp = useImportPrometheus();
  const app = useApp();
  const [kind, setKind] = useState<"scrape" | "rules" | "alertmanager">(kindDefault);
  const [yaml, setYaml] = useState("");
  const [result, setResult] = useState<string | null>(null);

  const submit = async (dryRun: boolean) => {
    const res = await imp.mutateAsync({ kind, yaml, dryRun });
    const warnText = res.warnings?.length ? ` (${res.warnings.length} warning${res.warnings.length === 1 ? "" : "s"})` : "";
    const msg = `${dryRun ? "Dry run" : "Imported"}: ${res.imported} ${kind} item${res.imported === 1 ? "" : "s"}${warnText}.`;
    setResult(msg);
    if (!dryRun) {
      app.toast(msg, { tone: "up" });
      setYaml("");
      onOpenChange(false);
    }
  };

  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>Import Prometheus YAML</DialogTitle>
          <DialogDescription>Import static scrape configs, alerting rules, or Alertmanager receivers.</DialogDescription>
        </DialogHeader>
        <div className="space-y-3">
          <Seg
            size="sm"
            label="Import kind"
            value={kind}
            onChange={setKind}
            items={[
              { value: "scrape", label: "Scrape" },
              { value: "rules", label: "Rules" },
              { value: "alertmanager", label: "Alertmanager" },
            ]}
          />
          <textarea
            className="mq-textarea"
            rows={8}
            value={yaml}
            onChange={(e) => setYaml(e.target.value)}
            placeholder={kind === "rules" ? "groups:\n  - name: core\n    rules:\n      - alert: HighLoad\n        expr: node_load1 > 4\n        for: 2m" : "scrape_configs:\n  - job_name: node\n    static_configs:\n      - targets: ['10.0.0.12:9100']"}
          />
          {result && <p className="text-[13px] text-text-2">{result}</p>}
          {imp.error && <p role="alert" className="text-[13px] text-danger-foreground">{imp.error.message}</p>}
        </div>
        <DialogFooter>
          <Button variant="outline" onClick={() => onOpenChange(false)}>Cancel</Button>
          <Button variant="outline" disabled={!yaml.trim() || imp.isPending} onClick={() => void submit(true)}>Preview</Button>
          <Button disabled={!yaml.trim() || imp.isPending} onClick={() => void submit(false)}>Import</Button>
        </DialogFooter>
      </DialogContent>
    </Dialog>
  );
}

function TargetsView({ enabled }: { enabled: boolean }) {
  const app = useApp();
  const targetsQ = useScrapeTargets(enabled);
  const create = useCreateScrapeTarget();
  const update = useUpdateScrapeTarget();
  const del = useDeleteScrapeTarget();
  const scrapeNow = useRunScrapeTarget();
  const [addOpen, setAddOpen] = useState(false);
  const [impOpen, setImpOpen] = useState(false);
  const [name, setName] = useState("");
  const [job, setJob] = useState("node");
  const [url, setUrl] = useState("");
  const [interval, setIntervalVal] = useState("30");
  const [token, setToken] = useState("");

  const targets: ScrapeTarget[] = targetsQ.data ?? [];
  const statusOf = (t: ScrapeTarget): Status => (t.lastStatus === "up" ? "up" : t.lastStatus === "down" ? "down" : "off");

  const add = async () => {
    await create.mutateAsync({
      name: name.trim(),
      job: job.trim(),
      url: url.trim(),
      intervalSeconds: Math.max(5, Math.min(3600, parseInt(interval, 10) || 30)),
      bearerToken: token.trim() || undefined,
    });
    setName("");
    setUrl("");
    setToken("");
    setAddOpen(false);
    app.toast("Scrape target added", { tone: "up" });
  };

  return (
    <Card
      title="Scrape targets"
      sub="Static Prometheus and OpenMetrics endpoints scraped through safenet."
      action={
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setImpOpen(true)}>
            <IconUpload size={14} /> Import YAML
          </Button>
          <Button size="sm" onClick={() => setAddOpen(true)}>
            <IconPlus size={14} /> Add target
          </Button>
        </div>
      }
    >
      {targetsQ.error ? (
        <p className="text-[13px] text-danger-foreground">{targetsQ.error.message}</p>
      ) : targets.length === 0 ? (
        <EmptyState icon={IconRefresh} title="No scrape targets">
          Add an exporter URL or import a prometheus.yml scrape config.
        </EmptyState>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {targets.map((t) => (
            <div key={t.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <Pennant status={statusOf(t)} size={14} label={t.lastStatus} />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 font-medium">
                  <span>{t.name}</span>
                  <span className="pill">{t.job}</span>
                  {!t.enabled && <span className="pill">Paused</span>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-3">
                  <span className="mono truncate">{t.url}</span>
                  <span>Every {t.intervalSeconds}s</span>
                  {t.lastScrapeAt && <span>{formatShort(parseDate(t.lastScrapeAt))}</span>}
                  {t.lastSamples > 0 && <span>{t.lastSamples} samples ({t.lastDurationMs} ms)</span>}
                  {t.lastError && <span className="text-danger-foreground">{t.lastError}</span>}
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={scrapeNow.isPending}
                  onClick={async () => {
                    const res = await scrapeNow.mutateAsync(t.id);
                    app.toast(res.lastStatus === "up" ? `Scraped ${res.lastSamples} samples` : `Scrape failed: ${res.lastError}`, { tone: res.lastStatus === "up" ? "up" : "down" });
                  }}
                >
                  <IconRefresh size={14} /> Scrape
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => update.mutate({ id: t.id, body: { enabled: !t.enabled } })}
                >
                  {t.enabled ? "Pause" : "Resume"}
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Delete ${t.name}`}
                  onClick={async () => {
                    if (await app.confirm({ title: `Delete ${t.name}?`, action: "Delete", danger: true })) {
                      await del.mutateAsync(t.id);
                    }
                  }}
                >
                  <IconTrash size={14} />
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}

      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Add scrape target</DialogTitle>
            <DialogDescription>Private addresses require CROWSNEST_ALLOW_PRIVATE_TARGETS=true.</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">
              Name
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="API exporter" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Job
              <Input value={job} onChange={(e) => setJob(e.target.value)} placeholder="node" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Metrics URL
              <Input value={url} onChange={(e) => setUrl(e.target.value)} placeholder="https://example.com/metrics" />
            </label>
            <div className="grid grid-cols-2 gap-3">
              <label className="grid gap-1.5 text-[13px] font-medium">
                Interval (seconds)
                <Input type="number" min={5} max={3600} value={interval} onChange={(e) => setIntervalVal(e.target.value)} />
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">
                Bearer token (optional)
                <Input type="password" value={token} onChange={(e) => setToken(e.target.value)} placeholder="Write-only" />
              </label>
            </div>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAddOpen(false)}>Cancel</Button>
            <Button disabled={!name.trim() || !job.trim() || !url.trim() || create.isPending} onClick={() => void add()}>Save target</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ImportYamlDialog kindDefault="scrape" open={impOpen} onOpenChange={setImpOpen} />
    </Card>
  );
}

function AlertsView({ enabled }: { enabled: boolean }) {
  const app = useApp();
  const rulesQ = useMetricAlertRules(enabled);
  const channelsQ = useChannels();
  const create = useCreateMetricAlertRule();
  const update = useUpdateMetricAlertRule();
  const del = useDeleteMetricAlertRule();
  const evalNow = useEvaluateMetricAlertRule();
  const [addOpen, setAddOpen] = useState(false);
  const [impOpen, setImpOpen] = useState(false);
  const [name, setName] = useState("");
  const [expr, setExpr] = useState("");
  const [forSec, setForSec] = useState("60");
  const [severity, setSeverity] = useState<"info" | "warning" | "critical">("warning");
  const [channelId, setChannelId] = useState("");

  const rules: MetricAlertRule[] = rulesQ.data ?? [];
  const channels = channelsQ.data ?? [];
  const statusOf = (r: MetricAlertRule): Status => (r.state === "firing" ? "down" : r.state === "pending" ? "warn" : "up");

  const add = async () => {
    await create.mutateAsync({
      name: name.trim(),
      expr: expr.trim(),
      forSeconds: Math.max(0, Math.min(86400, parseInt(forSec, 10) || 0)),
      severity,
      channelId: channelId || null,
    });
    setName("");
    setExpr("");
    setAddOpen(false);
    app.toast("PromQL alert rule saved", { tone: "up" });
  };

  return (
    <Card
      title={
        <span className="inline-flex items-center gap-2">
          <IconAlertTriangle size={15} /> PromQL alert rules
        </span>
      }
      sub="Rules evaluate every 30 seconds and route firing transitions through notification channels."
      action={
        <div className="flex items-center gap-2">
          <Button size="sm" variant="outline" onClick={() => setImpOpen(true)}>
            <IconUpload size={14} /> Import YAML
          </Button>
          <Button size="sm" onClick={() => setAddOpen(true)}>
            <IconPlus size={14} /> Add rule
          </Button>
        </div>
      }
    >
      {rulesQ.error ? (
        <p className="text-[13px] text-danger-foreground">{rulesQ.error.message}</p>
      ) : rules.length === 0 ? (
        <EmptyState icon={IconAlertTriangle} title="No PromQL rules">
          Create an alert expression or import Prometheus rule YAML.
        </EmptyState>
      ) : (
        <div className="divide-y rounded-lg border border-line bg-raise-2">
          {rules.map((r) => (
            <div key={r.id} className="flex flex-wrap items-center gap-3 px-4 py-3 text-[13px]">
              <Pennant status={statusOf(r)} size={14} label={r.state} />
              <div className="min-w-0 flex-1">
                <div className="flex flex-wrap items-center gap-2 font-medium">
                  <span>{r.name}</span>
                  <span className={`pill ${r.state === "firing" ? "down" : r.state === "pending" ? "warn" : ""}`}>{r.state}</span>
                  <span className="pill">{r.severity}</span>
                  {!r.enabled && <span className="pill">Paused</span>}
                </div>
                <div className="mt-0.5 flex flex-wrap items-center gap-2 text-xs text-text-3">
                  <code className="mono">{r.expr}</code>
                  <span>for {r.forSeconds}s</span>
                  {r.lastValue !== null && r.lastValue !== undefined && <span>val {fmtNum.format(r.lastValue)}</span>}
                  {r.lastError && <span className="text-danger-foreground">{r.lastError}</span>}
                </div>
              </div>
              <div className="flex items-center gap-1.5">
                <Button
                  size="sm"
                  variant="ghost"
                  disabled={evalNow.isPending}
                  onClick={async () => {
                    const res = await evalNow.mutateAsync(r.id);
                    app.toast(`${res.name}: ${res.state}`, { tone: res.state === "firing" ? "down" : res.state === "pending" ? "warn" : "up" });
                  }}
                >
                  <IconPlayerPlay size={14} /> Evaluate
                </Button>
                <Button
                  size="sm"
                  variant="ghost"
                  onClick={() => update.mutate({ id: r.id, body: { enabled: !r.enabled } })}
                >
                  {r.enabled ? "Pause" : "Resume"}
                </Button>
                <Button
                  size="icon-sm"
                  variant="ghost"
                  aria-label={`Delete ${r.name}`}
                  onClick={async () => {
                    if (await app.confirm({ title: `Delete ${r.name}?`, action: "Delete", danger: true })) {
                      await del.mutateAsync(r.id);
                    }
                  }}
                >
                  <IconTrash size={14} />
                </Button>
              </div>
            </div>
          ))}
        </div>
      )}

      <Dialog open={addOpen} onOpenChange={setAddOpen}>
        <DialogContent>
          <DialogHeader>
            <DialogTitle>Add PromQL alert rule</DialogTitle>
            <DialogDescription>Transitions to firing when the expression returns any series for the configured duration.</DialogDescription>
          </DialogHeader>
          <div className="space-y-3">
            <label className="grid gap-1.5 text-[13px] font-medium">
              Name
              <Input value={name} onChange={(e) => setName(e.target.value)} placeholder="High error rate" />
            </label>
            <label className="grid gap-1.5 text-[13px] font-medium">
              PromQL expression
              <Input value={expr} onChange={(e) => setExpr(e.target.value)} placeholder="node_load1 > 4" className="font-mono" />
            </label>
            <div className="grid grid-cols-2 gap-3">
              <label className="grid gap-1.5 text-[13px] font-medium">
                For (seconds)
                <Input type="number" min={0} max={86400} value={forSec} onChange={(e) => setForSec(e.target.value)} />
              </label>
              <label className="grid gap-1.5 text-[13px] font-medium">
                Severity
                <select className="mq-select" value={severity} onChange={(e) => setSeverity(e.target.value as "info" | "warning" | "critical")}>
                  <option value="info">info</option>
                  <option value="warning">warning</option>
                  <option value="critical">critical</option>
                </select>
              </label>
            </div>
            <label className="grid gap-1.5 text-[13px] font-medium">
              Channel (optional)
              <select className="mq-select" value={channelId} onChange={(e) => setChannelId(e.target.value)}>
                <option value="">All enabled channels listening to down</option>
                {channels.map((ch) => (
                  <option key={ch.id} value={ch.id}>{ch.name} ({ch.kind})</option>
                ))}
              </select>
            </label>
            {create.error && <p role="alert" className="text-[13px] text-danger-foreground">{create.error.message}</p>}
          </div>
          <DialogFooter>
            <Button variant="outline" onClick={() => setAddOpen(false)}>Cancel</Button>
            <Button disabled={!name.trim() || !expr.trim() || create.isPending} onClick={() => void add()}>Save rule</Button>
          </DialogFooter>
        </DialogContent>
      </Dialog>

      <ImportYamlDialog kindDefault="rules" open={impOpen} onOpenChange={setImpOpen} />
    </Card>
  );
}

export function MetricsPage() {
  const metricsEnabled = useModuleEnabled("metrics");
  const [tab, setTab] = useState<Tab>("explore");

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Metrics</h1>
          <p>PromQL explorer, remote write, OTLP metrics, scraping and alert rules.</p>
        </div>
        <span className="grow" />
        <Seg
          label="Metrics view"
          value={tab}
          onChange={setTab}
          items={[
            { value: "explore", label: "Explore" },
            { value: "cardinality", label: "Cardinality" },
            { value: "targets", label: "Targets" },
            { value: "alerts", label: "Alerts" },
          ]}
        />
      </div>

      {tab === "explore" && <ExploreView enabled={metricsEnabled} />}
      {tab === "cardinality" && <CardinalityView enabled={metricsEnabled} />}
      {tab === "targets" && <TargetsView enabled={metricsEnabled} />}
      {tab === "alerts" && <AlertsView enabled={metricsEnabled} />}
    </div>
  );
}

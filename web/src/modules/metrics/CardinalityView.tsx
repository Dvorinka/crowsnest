import { useMetricsCardinality } from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
import { fmtNum } from "./helpers";

export function CardinalityView({ enabled }: { enabled: boolean }) {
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

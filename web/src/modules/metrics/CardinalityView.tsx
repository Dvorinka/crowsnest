import { useMetricsCardinality } from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import { formatNumber } from "./helpers";

export function CardinalityView({ enabled }: { enabled: boolean }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const cardQ = useMetricsCardinality(enabled);
  const c = cardQ.data;
  if (cardQ.error) return <Card><p className="text-[13px] text-danger-foreground">{cardQ.error.message}</p></Card>;
  if (!c) return <Card><p className="sub">{t("metrics.loadingCardinality")}</p></Card>;
  const maxMetric = Math.max(1, ...c.topMetrics.map((m) => m.series));
  const maxLabel = Math.max(1, ...c.topLabels.map((l) => l.series));
  const retentionDays = Math.round(c.retentionSeconds / 86400);

  return (
    <div className="space-y-4">
      <dl className="kv kv-4">
        <div className="kv-i"><dt>{t("metrics.activeSeries")}</dt><dd className="tabular-nums">{formatNumber(c.activeSeries, locale)}</dd></div>
        <div className="kv-i"><dt>{t("metrics.uniqueMetrics")}</dt><dd className="tabular-nums">{formatNumber(c.uniqueMetrics, locale)}</dd></div>
        <div className="kv-i"><dt>{t("metrics.droppedSeries")}</dt><dd className="tabular-nums">{formatNumber(c.droppedSeries, locale)}</dd></div>
        <div className="kv-i"><dt>{t("metrics.retentionMode")}</dt><dd className="tabular-nums">{t("metrics.retentionValue", { days: retentionDays, mode: c.mode })}</dd></div>
      </dl>

      <div className="grid grid-cols-1 gap-4 lg:grid-cols-2">
        <Card title={t("metrics.topMetrics")} sub={t("metrics.limitPerMetric", { count: formatNumber(c.maxSeriesPerMetric, locale) })}>
          {c.topMetrics.length === 0 ? (
            <p className="sub">{t("metrics.noSeries")}</p>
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
        <Card title={t("metrics.topLabels")} sub={t("metrics.topLabelsSub")}>
          {c.topLabels.length === 0 ? (
            <p className="sub">{t("metrics.noLabels")}</p>
          ) : (
            <div className="space-y-2.5">
              {c.topLabels.map((l) => (
                <div key={l.name} className="space-y-1">
                  <div className="flex items-center justify-between gap-2 text-[13px]">
                    <span className="mono truncate">{l.name}</span>
                    <span className="mono text-text-3 tabular-nums">{t("metrics.valsSeries", { values: formatNumber(l.values, locale), series: formatNumber(l.series, locale) })}</span>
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

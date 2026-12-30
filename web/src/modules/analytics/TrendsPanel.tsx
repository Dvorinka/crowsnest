import { Select } from "@/components/ui/select";
import { useMemo, useState, type FormEvent } from "react";

import { useAnalyticsTrends } from "@/api/hooks";
import { SeriesChart } from "@/components/charts";
import { Card } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import { buildTrendChart, errorMessage } from "@/modules/analytics/helpers";

const BREAKDOWNS = [
  { value: "", labelKey: "common.none" },
  { value: "path", labelKey: "analytics.path" },
  { value: "referrer", labelKey: "analytics.referrer" },
  { value: "country", labelKey: "analytics.country" },
  { value: "device", labelKey: "analytics.device" },
  { value: "browser", labelKey: "analytics.browser" },
  { value: "utm_source", labelKey: "analytics.utmSource" },
];

export function TrendsPanel({ range, enabled }: { range: string; enabled: boolean }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const [eventDraft, setEventDraft] = useState("$pageview");
  const [event, setEvent] = useState("$pageview");
  const [breakdown, setBreakdown] = useState("");
  const [focus, setFocus] = useState<string | null>(null);
  const q = useAnalyticsTrends(event, range, breakdown, enabled);
  const chart = useMemo(() => buildTrendChart(q.data?.series ?? [], Date.now()), [q.data]);

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const next = eventDraft.trim() || "$pageview";
    setEvent(next);
    setEventDraft(next);
    setFocus(null);
  };

  const hasPoints = chart.series.some((series) => series.values.some((value) => Number.isFinite(value)));

  return (
    <Card title={t("analytics.eventsTrends")} sub={t("analytics.trendsSub")}>
      <form className="an-form" onSubmit={submit}>
        <div className="an-field">
          <label htmlFor="an-trend-event">{t("analytics.eventLabel")}</label>
          <input
            id="an-trend-event"
            className="an-input"
            value={eventDraft}
            onChange={(e) => setEventDraft(e.target.value)}
            placeholder="$pageview"
            autoComplete="off"
            maxLength={200}
          />
        </div>
        <div className="an-field an-field-narrow">
          <label htmlFor="an-trend-breakdown">{t("analytics.breakdown")}</label>
          <Select
            id="an-trend-breakdown"
            className="an-select"
            value={breakdown}
            onChange={(e) => {
              setBreakdown(e.target.value);
              setFocus(null);
            }}
          >
            {BREAKDOWNS.map((option) => (
              <option key={option.value} value={option.value}>
                {t(option.labelKey)}
              </option>
            ))}
          </Select>
        </div>
        <button type="submit" className="btn">
          {t("analytics.showTrend")}
        </button>
      </form>

      {q.isPending ? (
        <p className="sub an-status" role="status">
          {t("analytics.loadingTrends")}
        </p>
      ) : q.error ? (
        <div role="alert" className="callout down">
          {errorMessage(q.error, t("analytics.loadTrendError"))}
        </div>
      ) : !hasPoints ? (
        <p className="empty-line">
          {t("analytics.noTrendPoints", { event, range })}
        </p>
      ) : (
        <>
          {breakdown && (
            <div className="an-legend" aria-label={t("analytics.series")}>
              {chart.series.map((series) => (
                <span key={series.id} className="an-legend-item">
                  <i className="an-legend-key" style={{ background: series.color }} aria-hidden="true" />
                  {series.name}
                </span>
              ))}
            </div>
          )}
          <SeriesChart
            series={chart.series}
            t0={chart.t0}
            step={chart.step}
            unit={(value) => value.toLocaleString(locale, { maximumFractionDigits: 0 })}
            h={250}
            focus={focus}
            onFocus={setFocus}
          />
        </>
      )}
    </Card>
  );
}

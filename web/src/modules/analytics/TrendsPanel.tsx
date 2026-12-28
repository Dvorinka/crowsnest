import { Select } from "@/components/ui/select";
import { useMemo, useState, type FormEvent } from "react";

import { useAnalyticsTrends } from "@/api/hooks";
import { SeriesChart } from "@/components/charts";
import { Card } from "@/components/pennant/kit";
import { buildTrendChart, errorMessage } from "@/modules/analytics/helpers";

const BREAKDOWNS = [
  { value: "", label: "None" },
  { value: "path", label: "Path" },
  { value: "referrer", label: "Referrer" },
  { value: "country", label: "Country" },
  { value: "device", label: "Device" },
  { value: "browser", label: "Browser" },
  { value: "utm_source", label: "UTM source" },
];

export function TrendsPanel({ range, enabled }: { range: string; enabled: boolean }) {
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
    <Card title="Event trends" sub="Volume over time for any event, split by a property.">
      <form className="an-form" onSubmit={submit}>
        <div className="an-field">
          <label htmlFor="an-trend-event">Event</label>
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
          <label htmlFor="an-trend-breakdown">Breakdown</label>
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
                {option.label}
              </option>
            ))}
          </Select>
        </div>
        <button type="submit" className="btn">
          Show trend
        </button>
      </form>

      {q.isPending ? (
        <p className="sub an-status" role="status">
          Loading trends...
        </p>
      ) : q.error ? (
        <div role="alert" className="callout down">
          {errorMessage(q.error, "Could not load the trend.")}
        </div>
      ) : !hasPoints ? (
        <p className="empty-line">
          No trend points for {event} in the last {range}.
        </p>
      ) : (
        <>
          {breakdown && (
            <div className="an-legend" aria-label="Series">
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
            unit={(value) => value.toLocaleString("en-US", { maximumFractionDigits: 0 })}
            h={250}
            focus={focus}
            onFocus={setFocus}
          />
        </>
      )}
    </Card>
  );
}

import { useMemo, useState, type FormEvent } from "react";

import { useAnalyticsRetention } from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
import { errorMessage, formatCount, formatRatePercent, retentionPeriods, retentionRows } from "@/modules/analytics/helpers";

export function RetentionPanel({ range, enabled }: { range: string; enabled: boolean }) {
  const [startDraft, setStartDraft] = useState("$pageview");
  const [returnDraft, setReturnDraft] = useState("$pageview");
  const [startEvent, setStartEvent] = useState("$pageview");
  const [returnEvent, setReturnEvent] = useState("$pageview");
  const [formError, setFormError] = useState("");
  const q = useAnalyticsRetention(startEvent, returnEvent, range, enabled);
  const rows = useMemo(() => (q.data ? retentionRows(q.data) : []), [q.data]);
  const periods = q.data ? retentionPeriods(q.data) : 0;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const start = startDraft.trim();
    const back = returnDraft.trim();
    if (!start || !back) {
      setFormError("Enter a start event and a return event.");
      return;
    }
    setFormError("");
    setStartEvent(start);
    setReturnEvent(back);
  };

  return (
    <Card title="Retention" sub="Cohorts by first event and how many return later.">
      <form className="an-form" onSubmit={submit}>
        <div className="an-field">
          <label htmlFor="an-ret-start">Start event</label>
          <input
            id="an-ret-start"
            className="an-input"
            value={startDraft}
            onChange={(e) => setStartDraft(e.target.value)}
            placeholder="$pageview"
            autoComplete="off"
            maxLength={200}
          />
        </div>
        <div className="an-field">
          <label htmlFor="an-ret-return">Return event</label>
          <input
            id="an-ret-return"
            className="an-input"
            value={returnDraft}
            onChange={(e) => setReturnDraft(e.target.value)}
            placeholder="$pageview"
            autoComplete="off"
            maxLength={200}
          />
        </div>
        <button type="submit" className="btn">
          Run retention
        </button>
      </form>
      {formError && (
        <p className="an-inline-error" role="alert">
          {formError}
        </p>
      )}

      {q.isPending ? (
        <p className="sub an-status" role="status">
          Loading retention...
        </p>
      ) : q.error ? (
        <div role="alert" className="callout down">
          {errorMessage(q.error, "Could not load retention.")}
        </div>
      ) : rows.length === 0 || periods === 0 ? (
        <p className="empty-line">
          No retention cohorts for {startEvent} in the last {range}.
        </p>
      ) : (
        <>
          <div className="tw an-retention-wrap">
            <table className="t an-retention-table">
              <thead>
                <tr>
                  <th scope="col">Cohort</th>
                  <th scope="col" className="r">
                    People
                  </th>
                  {Array.from({ length: periods }, (_, index) => (
                    <th key={index} scope="col" className="r">
                      Period {index}
                    </th>
                  ))}
                </tr>
              </thead>
              <tbody>
                {rows.map((row) => (
                  <tr key={`${row.date}-${row.size}`}>
                    <th scope="row" className="mono an-cohort-date">
                      {row.dateLabel}
                    </th>
                    <td className="r tabular-nums">{formatCount(row.size)}</td>
                    {row.rates.map((rate, index) => (
                      <td key={index} className="r tabular-nums">
                        <span
                          className="an-heat-cell"
                          style={{
                            background:
                              rate <= 0
                                ? undefined
                                : `color-mix(in srgb, var(--d1) ${Math.max(8, Math.round(rate * 0.65))}%, var(--raise-2))`,
                          }}
                          title={`${row.dateLabel}, period ${index}: ${formatRatePercent(rate)} retained`}
                        >
                          {rate <= 0 ? <span className="muted">-</span> : `${Math.round(rate)}%`}
                        </span>
                      </td>
                    ))}
                  </tr>
                ))}
              </tbody>
            </table>
          </div>
          <p className="sub an-retention-note">
            {startEvent} to {returnEvent} over {periods} periods in the last {range}.
          </p>
        </>
      )}
    </Card>
  );
}

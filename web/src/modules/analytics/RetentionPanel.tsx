import { useMemo, useState, type FormEvent } from "react";

import { useAnalyticsRetention } from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import { errorMessage, formatCount, formatRatePercent, retentionPeriods, retentionRows } from "@/modules/analytics/helpers";

export function RetentionPanel({ range, enabled }: { range: string; enabled: boolean }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const [startDraft, setStartDraft] = useState("$pageview");
  const [returnDraft, setReturnDraft] = useState("$pageview");
  const [startEvent, setStartEvent] = useState("$pageview");
  const [returnEvent, setReturnEvent] = useState("$pageview");
  const [formError, setFormError] = useState("");
  const q = useAnalyticsRetention(startEvent, returnEvent, range, enabled);
  const rows = useMemo(() => (q.data ? retentionRows(q.data, locale) : []), [q.data, locale]);
  const periods = q.data ? retentionPeriods(q.data) : 0;

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const start = startDraft.trim();
    const back = returnDraft.trim();
    if (!start || !back) {
      setFormError(t("analytics.enterEventsError"));
      return;
    }
    setFormError("");
    setStartEvent(start);
    setReturnEvent(back);
  };

  return (
    <Card title={t("analytics.retentionTitle")} sub={t("analytics.retentionSub")}>
      <form className="an-form" onSubmit={submit}>
        <div className="an-field">
          <label htmlFor="an-ret-start">{t("analytics.startEvent")}</label>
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
          <label htmlFor="an-ret-return">{t("analytics.returnEvent")}</label>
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
          {t("analytics.runRetention")}
        </button>
      </form>
      {formError && (
        <p className="an-inline-error" role="alert">
          {formError}
        </p>
      )}

      {q.isPending ? (
        <p className="sub an-status" role="status">
          {t("analytics.loadingRetention")}
        </p>
      ) : q.error ? (
        <div role="alert" className="callout down">
          {errorMessage(q.error, t("analytics.loadRetentionError"))}
        </div>
      ) : rows.length === 0 || periods === 0 ? (
        <p className="empty-line">
          {t("analytics.noCohorts", { start: startEvent, range })}
        </p>
      ) : (
        <>
          <div className="tw an-retention-wrap">
            <table className="t an-retention-table">
              <thead>
                <tr>
                  <th scope="col">{t("analytics.cohort")}</th>
                  <th scope="col" className="r">
                    {t("analytics.people")}
                  </th>
                  {Array.from({ length: periods }, (_, index) => (
                    <th key={index} scope="col" className="r">
                      {t("analytics.period", { n: index })}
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
                    <td className="r tabular-nums">{formatCount(row.size, locale)}</td>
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
                          title={t("analytics.retainedTitle", { date: row.dateLabel, n: index, rate: formatRatePercent(rate) })}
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
            {t("analytics.retentionNote", { start: startEvent, returning: returnEvent, periods, range })}
          </p>
        </>
      )}
    </Card>
  );
}

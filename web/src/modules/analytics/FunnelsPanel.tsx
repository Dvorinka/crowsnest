import { IconPlus, IconX } from "@tabler/icons-react";
import { useState, type FormEvent } from "react";
import { Link } from "react-router";

import { useAnalyticsFunnels } from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import {
  DEFAULT_FUNNEL_STEPS,
  errorMessage,
  formatCount,
  formatRatePercent,
  funnelMetrics,
  normalizeFunnelSteps,
  parseFunnelSteps,
} from "@/modules/analytics/helpers";

export function FunnelsPanel({ range, enabled }: { range: string; enabled: boolean }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const [steps, setSteps] = useState(() => parseFunnelSteps(DEFAULT_FUNNEL_STEPS));
  const [applied, setApplied] = useState(() => parseFunnelSteps(DEFAULT_FUNNEL_STEPS));
  const [stepError, setStepError] = useState("");
  const querySteps = applied.join(",");
  const q = useAnalyticsFunnels(querySteps, range, enabled && applied.length >= 2);

  const updateStep = (index: number, value: string) => {
    setSteps((prev) => prev.map((step, i) => (i === index ? value : step)));
  };

  const removeStep = (index: number) => {
    setSteps((prev) => (prev.length <= 2 ? prev : prev.filter((_, i) => i !== index)));
  };

  const addStep = () => {
    setSteps((prev) => (prev.length >= 8 ? prev : [...prev, ""]));
  };

  const submit = (e: FormEvent) => {
    e.preventDefault();
    const clean = normalizeFunnelSteps(steps).slice(0, 8);
    if (clean.length < 2) {
      setStepError(t("analytics.stepAddError"));
      return;
    }
    setStepError("");
    setSteps(clean);
    setApplied(clean);
  };

  const metrics = funnelMetrics(q.data?.steps ?? []);
  const overall = metrics.length > 1 ? metrics[metrics.length - 1]!.share : 0;

  return (
    <Card title={t("analytics.funnels")} sub={t("analytics.funnelsSub")}>
      <form onSubmit={submit}>
        <div className="an-steps">
          {steps.map((step, index) => (
            <div key={index} className="an-step-row">
              <span className="an-step-n" aria-hidden="true">
                {index + 1}
              </span>
              <input
                className="an-input"
                value={step}
                onChange={(e) => updateStep(index, e.target.value)}
                aria-label={t("analytics.stepEventAria", { n: index + 1 })}
                placeholder={t("analytics.eventNamePlaceholder")}
                autoComplete="off"
                maxLength={200}
              />
              <button
                type="button"
                className="icon-btn"
                aria-label={t("analytics.removeStepAria", { n: index + 1 })}
                onClick={() => removeStep(index)}
                disabled={steps.length <= 2}
              >
                <IconX size={14} />
              </button>
            </div>
          ))}
        </div>
        <div className="an-step-actions">
          <button type="button" className="btn sm ghost" onClick={addStep} disabled={steps.length >= 8}>
            <IconPlus size={14} />
            {t("analytics.addStep")}
          </button>
          <button type="submit" className="btn sm">
            {t("analytics.runFunnel")}
          </button>
        </div>
        {stepError && (
          <p className="an-inline-error" role="alert">
            {stepError}
          </p>
        )}
      </form>

      {applied.length < 2 ? (
        <p className="empty-line">{t("analytics.addTwoSteps")}</p>
      ) : q.isPending ? (
        <p className="sub an-status" role="status">
          {t("analytics.loadingFunnel")}
        </p>
      ) : q.error ? (
        <div role="alert" className="callout down">
          {errorMessage(q.error, t("analytics.loadFunnelError"))}
        </div>
      ) : metrics.length === 0 ? (
        <p className="empty-line">{t("analytics.noFunnelSteps")}</p>
      ) : (
        <>
          <ol className="an-funnel">
            {metrics.map((metric, index) => (
              <li key={`${metric.event}-${index}`} className="an-funnel-row">
                <div className="an-funnel-top">
                  <span className="an-funnel-event">
                    {index + 1}. {metric.event}
                  </span>
                  <span className="an-funnel-meta">
                    {metric.count === 1
                      ? `${formatCount(metric.count, locale)} ${t("analytics.personOne")}`
                      : t("analytics.peopleCount", { count: formatCount(metric.count, locale) })}
                    {index > 0 ? t("analytics.fromPrevious", { rate: formatRatePercent(metric.stepRate) }) : ""}
                  </span>
                </div>
                <div className="an-funnel-bar" aria-hidden="true">
                  <i style={{ width: `${Math.min(100, Math.max(metric.count > 0 ? 2 : 0, metric.share))}%` }} />
                </div>
                {index > 0 && (
                  <span className="an-funnel-meta">
                    {t("analytics.droppedOff", { count: formatCount(metric.dropoff, locale), rate: formatRatePercent(metric.dropoffRate) })}
                  </span>
                )}
              </li>
            ))}
          </ol>
          <p className="sub an-funnel-summary">
            {t("analytics.overallConversion", { from: metrics[0]!.event, to: metrics[metrics.length - 1]!.event, rate: formatRatePercent(overall) })}
          </p>
          <Link className="btn sm an-funnel-link" to="/sessions">
            {t("analytics.openSessionReplays")}
          </Link>
        </>
      )}
    </Card>
  );
}

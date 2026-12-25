import { IconPlus, IconX } from "@tabler/icons-react";
import { useState, type FormEvent } from "react";
import { Link } from "react-router";

import { useAnalyticsFunnels } from "@/api/hooks";
import { Card } from "@/components/pennant/kit";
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
      setStepError("Add at least two steps.");
      return;
    }
    setStepError("");
    setSteps(clean);
    setApplied(clean);
  };

  const metrics = funnelMetrics(q.data?.steps ?? []);
  const overall = metrics.length > 1 ? metrics[metrics.length - 1]!.share : 0;

  return (
    <Card title="Funnels" sub="Ordered conversion across comma-separated event steps.">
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
                aria-label={`Step ${index + 1} event`}
                placeholder="Event name"
                autoComplete="off"
                maxLength={200}
              />
              <button
                type="button"
                className="icon-btn"
                aria-label={`Remove step ${index + 1}`}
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
            Add step
          </button>
          <button type="submit" className="btn sm">
            Run funnel
          </button>
        </div>
        {stepError && (
          <p className="an-inline-error" role="alert">
            {stepError}
          </p>
        )}
      </form>

      {applied.length < 2 ? (
        <p className="empty-line">Add at least two steps to run a funnel.</p>
      ) : q.isPending ? (
        <p className="sub an-status" role="status">
          Loading funnel...
        </p>
      ) : q.error ? (
        <div role="alert" className="callout down">
          {errorMessage(q.error, "Could not load the funnel.")}
        </div>
      ) : metrics.length === 0 ? (
        <p className="empty-line">No funnel steps were returned for this window.</p>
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
                    {formatCount(metric.count)} {metric.count === 1 ? "person" : "people"}
                    {index > 0 ? ` - ${formatRatePercent(metric.stepRate)} from previous` : ""}
                  </span>
                </div>
                <div className="an-funnel-bar" aria-hidden="true">
                  <i style={{ width: `${Math.min(100, Math.max(metric.count > 0 ? 2 : 0, metric.share))}%` }} />
                </div>
                {index > 0 && (
                  <span className="an-funnel-meta">
                    {formatCount(metric.dropoff)} dropped off ({formatRatePercent(metric.dropoffRate)})
                  </span>
                )}
              </li>
            ))}
          </ol>
          <p className="sub an-funnel-summary">
            Overall conversion from {metrics[0]!.event} to {metrics[metrics.length - 1]!.event}: {formatRatePercent(overall)}.
          </p>
          <Link className="btn sm an-funnel-link" to="/sessions">
            Open session replays
          </Link>
        </>
      )}
    </Card>
  );
}

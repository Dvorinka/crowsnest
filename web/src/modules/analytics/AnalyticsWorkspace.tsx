import { IconChartBar } from "@tabler/icons-react";
import { Link } from "react-router";

import { useAnalyticsOverview } from "@/api/hooks";
import { Card, EmptyState } from "@/components/pennant/kit";
import { errorMessage, errorStatus, isTelemetryGateError } from "@/modules/analytics/helpers";
import { FunnelsPanel } from "@/modules/analytics/FunnelsPanel";
import { OverviewPanel } from "@/modules/analytics/OverviewPanel";
import { PersonsPanel } from "@/modules/analytics/PersonsPanel";
import { RetentionPanel } from "@/modules/analytics/RetentionPanel";
import { TrendsPanel } from "@/modules/analytics/TrendsPanel";

export function AnalyticsWorkspace({ range, enabled }: { range: string; enabled: boolean }) {
  const overviewQ = useAnalyticsOverview(range, enabled);

  if (overviewQ.isPending) {
    return (
      <Card>
        <p className="sub an-status" role="status">
          Loading analytics overview...
        </p>
      </Card>
    );
  }

  if (overviewQ.error) {
    if (isTelemetryGateError(overviewQ.error)) {
      const status = errorStatus(overviewQ.error);
      return (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title={status === 403 ? "Analytics module is disabled" : "Analytics is unavailable"}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            {errorMessage(
              overviewQ.error,
              status === 403
                ? "Enable the Analytics module in project settings to query product events."
                : "The ClickHouse telemetry plane is not available. Check its configuration and try again.",
            )}
          </EmptyState>
        </Card>
      );
    }
    return (
      <Card>
        <div role="alert" className="callout down">
          {errorMessage(overviewQ.error, "Could not load the analytics overview.")}
        </div>
      </Card>
    );
  }

  if (!overviewQ.data) return null;

  return (
    <div className="an-stack">
      <OverviewPanel data={overviewQ.data} range={range} />
      <div className="an-two">
        <TrendsPanel range={range} enabled={enabled} />
        <FunnelsPanel range={range} enabled={enabled} />
      </div>
      <RetentionPanel range={range} enabled={enabled} />
      <PersonsPanel enabled={enabled} />
    </div>
  );
}

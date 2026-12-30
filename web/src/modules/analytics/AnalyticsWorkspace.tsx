import { IconChartBar } from "@tabler/icons-react";
import { Link } from "react-router";

import { useAnalyticsOverview } from "@/api/hooks";
import { Card, EmptyState } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import { errorMessage, errorStatus, isTelemetryGateError } from "@/modules/analytics/helpers";
import { FunnelsPanel } from "@/modules/analytics/FunnelsPanel";
import { OverviewPanel } from "@/modules/analytics/OverviewPanel";
import { PersonsPanel } from "@/modules/analytics/PersonsPanel";
import { RetentionPanel } from "@/modules/analytics/RetentionPanel";
import { TrendsPanel } from "@/modules/analytics/TrendsPanel";

export function AnalyticsWorkspace({ range, enabled }: { range: string; enabled: boolean }) {
  const { t } = useTranslate();
  const overviewQ = useAnalyticsOverview(range, enabled);

  if (overviewQ.isPending) {
    return (
      <Card>
        <p className="sub an-status" role="status">
          {t("analytics.loadingOverview")}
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
            title={status === 403 ? t("analytics.moduleDisabledTitle") : t("analytics.unavailableTitle")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {errorMessage(
              overviewQ.error,
              status === 403
                ? t("analytics.enableModule")
                : t("analytics.telemetryUnavailable"),
            )}
          </EmptyState>
        </Card>
      );
    }
    return (
      <Card>
        <div role="alert" className="callout down">
          {errorMessage(overviewQ.error, t("analytics.loadOverviewError"))}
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

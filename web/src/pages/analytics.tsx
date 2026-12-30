import { IconChartBar } from "@tabler/icons-react";
import { Link, useSearchParams } from "react-router";

import { useProjectModules, useTelemetryStatus } from "@/api/hooks";
import { Card, EmptyState, Seg } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";
import { AnalyticsWorkspace } from "@/modules/analytics/AnalyticsWorkspace";
import { ANALYTICS_RANGES, parseAnalyticsRange, type AnalyticsRange } from "@/modules/analytics/helpers";
import "@/styles/analytics.css";

export function AnalyticsPage() {
  const { t } = useTranslate();
  const enabled = useModuleEnabled("analytics");
  const modulesQ = useProjectModules();
  const statusQ = useTelemetryStatus();
  const [params, setParams] = useSearchParams();
  const range = parseAnalyticsRange(params.get("range"));
  const chConfigured = statusQ.data?.store?.configured;
  const chAvailable = statusQ.data?.store?.available;
  const canQuery = enabled && chConfigured === true && chAvailable === true;
  const moduleDisabled = modulesQ.isSuccess && !enabled;
  const moduleError = modulesQ.isError;

  const setRange = (next: AnalyticsRange) => {
    const updated = new URLSearchParams(params);
    updated.set("range", next);
    setParams(updated, { replace: true });
  };

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.analytics")}</h1>
          <p>{t("analytics.desc")}</p>
        </div>
        <span className="grow" />
        <Seg
          label={t("analytics.rangeLabel")}
          value={range}
          onChange={setRange}
          items={ANALYTICS_RANGES.map((value) => ({ value, label: value }))}
        />
      </div>

      {statusQ.isPending && (
        <Card>
          <p className="sub an-status" role="status">
            {t("common.checkingClickHouse")}
          </p>
        </Card>
      )}

      {moduleDisabled && (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title={t("analytics.moduleOffTitle")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {t("analytics.moduleOffBody")}
          </EmptyState>
        </Card>
      )}

      {moduleError && (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title={t("common.couldNotLoadModuleSettings")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {t("analytics.moduleErrorBody")}
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === false && (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title={t("common.telemetryNotConfigured")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {t("analytics.setup")}
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === true && chAvailable === false && (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title={t("common.telemetryUnavailable")}
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                {t("common.openModuleSettings")}
              </Link>
            }
          >
            {statusQ.data?.store?.error || t("common.telemetryHealth")}
          </EmptyState>
        </Card>
      )}

      {canQuery && <AnalyticsWorkspace range={range} enabled={enabled} />}
    </div>
  );
}

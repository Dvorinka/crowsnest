import { IconChartBar } from "@tabler/icons-react";
import { Link, useSearchParams } from "react-router";

import { useProjectModules, useTelemetryStatus } from "@/api/hooks";
import { Card, EmptyState, Seg } from "@/components/pennant/kit";
import { useModuleEnabled } from "@/lib/modules";
import { AnalyticsWorkspace } from "@/modules/analytics/AnalyticsWorkspace";
import { ANALYTICS_RANGES, parseAnalyticsRange, type AnalyticsRange } from "@/modules/analytics/helpers";
import "@/styles/analytics.css";

export function AnalyticsPage() {
  const enabled = useModuleEnabled("analytics");
  const modulesQ = useProjectModules();
  const statusQ = useTelemetryStatus();
  const [params, setParams] = useSearchParams();
  const range = parseAnalyticsRange(params.get("range"));
  const chConfigured = statusQ.data?.clickhouse.configured;
  const chAvailable = statusQ.data?.clickhouse.available;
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
          <h1>Analytics</h1>
          <p>Web overview, trends, funnels, retention and person profiles from the events your apps send.</p>
        </div>
        <span className="grow" />
        <Seg
          label="Analytics range"
          value={range}
          onChange={setRange}
          items={ANALYTICS_RANGES.map((value) => ({ value, label: value }))}
        />
      </div>

      {statusQ.isPending && (
        <Card>
          <p className="sub an-status" role="status">
            Checking ClickHouse...
          </p>
        </Card>
      )}

      {moduleDisabled && (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title="Analytics is off for this project"
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            Turn the Analytics module on in project settings to query product events and web vitals.
          </EmptyState>
        </Card>
      )}

      {moduleError && (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title="Could not load module settings"
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            Refresh the page or check module settings before querying analytics.
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === false && (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title="ClickHouse is not configured"
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            Set CROWSNEST_CLICKHOUSE_URL and run crowsnest migrate up to enable analytics and sessions. Core monitoring continues without it.
          </EmptyState>
        </Card>
      )}

      {statusQ.isSuccess && chConfigured === true && chAvailable === false && (
        <Card>
          <EmptyState
            icon={IconChartBar}
            title="ClickHouse is unavailable"
            action={
              <Link className="btn pri" to="/settings?tab=modules">
                Open module settings
              </Link>
            }
          >
            {statusQ.data?.clickhouse.error || "Check CROWSNEST_CLICKHOUSE_URL and ClickHouse health."}
          </EmptyState>
        </Card>
      )}

      {canQuery && <AnalyticsWorkspace range={range} enabled={enabled} />}
    </div>
  );
}

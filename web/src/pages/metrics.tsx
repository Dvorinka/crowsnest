import { useState } from "react";

import { Seg } from "@/components/pennant/kit";
import { useModuleEnabled } from "@/lib/modules";
import { AlertsView } from "@/modules/metrics/AlertsView";
import { CardinalityView } from "@/modules/metrics/CardinalityView";
import { ExploreView } from "@/modules/metrics/ExploreView";
import { TargetsView } from "@/modules/metrics/TargetsView";
import type { Tab } from "@/modules/metrics/helpers";

export function MetricsPage() {
  const metricsEnabled = useModuleEnabled("metrics");
  const [tab, setTab] = useState<Tab>("explore");

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Metrics</h1>
          <p>PromQL explorer, remote write, OTLP metrics, scraping and alert rules.</p>
        </div>
        <span className="grow" />
        <Seg
          label="Metrics view"
          value={tab}
          onChange={setTab}
          items={[
            { value: "explore", label: "Explore" },
            { value: "cardinality", label: "Cardinality" },
            { value: "targets", label: "Targets" },
            { value: "alerts", label: "Alerts" },
          ]}
        />
      </div>

      {tab === "explore" && <ExploreView enabled={metricsEnabled} />}
      {tab === "cardinality" && <CardinalityView enabled={metricsEnabled} />}
      {tab === "targets" && <TargetsView enabled={metricsEnabled} />}
      {tab === "alerts" && <AlertsView enabled={metricsEnabled} />}
    </div>
  );
}

import { useState } from "react";
import { useSearchParams } from "react-router";

import { Seg } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";
import { AlertsView } from "@/modules/metrics/AlertsView";
import { CardinalityView } from "@/modules/metrics/CardinalityView";
import { ExploreView } from "@/modules/metrics/ExploreView";
import { TargetsView } from "@/modules/metrics/TargetsView";
import type { Tab } from "@/modules/metrics/helpers";

export function MetricsPage() {
  const { t } = useTranslate();
  const metricsEnabled = useModuleEnabled("metrics");
  const [params, setParams] = useSearchParams();
  const selected = params.get("view");
  const tab: Tab = selected === "targets" || selected === "alerts" || selected === "cardinality" ? selected : "explore";
  const [expression, setExpression] = useState("");
  const setTab = (next: Tab) => {
    const query = new URLSearchParams(params);
    query.set("view", next);
    setParams(query);
    setExpression("");
  };

  return (
    <div className="page">
      <div className="ph">
        <h1>{t("nav.metrics")}</h1>
        <span className="grow" />
        <Seg
          label={t("metrics.viewLabel")}
          value={tab}
          onChange={setTab}
          items={[
            { value: "explore", label: t("daily.explore") },
            { value: "cardinality", label: t("daily.cardinality") },
            { value: "targets", label: t("daily.targets") },
            { value: "alerts", label: t("daily.alerts") },
          ]}
        />
      </div>

      {tab === "explore" && <ExploreView enabled={metricsEnabled} onAlert={(expr) => { setTab("alerts"); setExpression(expr); }} />}
      {tab === "cardinality" && <CardinalityView enabled={metricsEnabled} />}
      {tab === "targets" && <TargetsView enabled={metricsEnabled} />}
      {tab === "alerts" && <AlertsView enabled={metricsEnabled} initialExpression={expression} />}
    </div>
  );
}

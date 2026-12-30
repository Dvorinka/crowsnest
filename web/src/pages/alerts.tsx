import { useSearchParams } from "react-router";
import { IconBell } from "@tabler/icons-react";

import { useChannels, useNotificationRules } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card, Seg } from "@/components/pennant/kit";
import { QueryRulesSection } from "@/components/pennant/QueryRulesSection";
import { useTranslate } from "@/lib/i18n";
import { AlertRulesPanel } from "@/modules/alerts/AlertRulesPanel";
import { EscalationPoliciesSection } from "@/modules/alerts/EscalationPoliciesSection";
import { OnCallSection } from "@/modules/alerts/OnCallSection";
import { RoutingMap } from "@/modules/alerts/RoutingMap";
import { SilencesSection } from "@/modules/alerts/SilencesSection";
import { ChannelsSettings, RoutingRulesSettings } from "@/pages/settings";

/** Alerts and on-call: the one place that decides who is told, where and when. Every module sends through here. */
export function AlertsPage() {
  const { t } = useTranslate();
  const [params, setParams] = useSearchParams();
  const tabs = [
    { value: "routing", label: t("alerts.routing") }, { value: "channels", label: t("alerts.channels") },
    { value: "rules", label: t("alerts.rules") }, { value: "silences", label: t("alerts.silences") }, { value: "oncall", label: t("alerts.oncall") },
  ];
  const view = tabs.find((tab) => tab.value === params.get("view"))?.value ?? "routing";
  const rules = useNotificationRules();
  const channels = useChannels();
  const loading = rules.isPending || channels.isPending;
  const error = rules.error ?? channels.error;
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.alerts")}</h1>

        </div>
      </div>
      <Seg label={t("alerts.settingsLabel")} value={view} items={tabs} onChange={(v) => setParams({ view: v })} />
      {view === "routing" && <>
      <Card
        title={
          <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
            <IconBell size={15} /> {t("alerts.whoTold")}
          </span>
        }
        action={<span className="sub">{t("alerts.hoverBox")}</span>}
      >
        {loading || error ? <QueryState loading={loading} error={error}>{null}</QueryState> : <RoutingMap rules={rules.data ?? []} channels={channels.data ?? []} />}
      </Card>
      <RoutingRulesSettings />
      </>}
      {view === "channels" && <ChannelsSettings />}
      {view === "oncall" && <><OnCallSection /><EscalationPoliciesSection /></>}
      {view === "silences" && <SilencesSection />}
      {view === "rules" && <><QueryRulesSection /><AlertRulesPanel /></>}
    </div>
  );
}

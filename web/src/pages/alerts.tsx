import { IconBell } from "@tabler/icons-react";

import { useChannels, useNotificationRules } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card } from "@/components/pennant/kit";
import { QueryRulesSection } from "@/components/pennant/QueryRulesSection";
import { AlertRulesPanel } from "@/modules/alerts/AlertRulesPanel";
import { EscalationPoliciesSection } from "@/modules/alerts/EscalationPoliciesSection";
import { OnCallSection } from "@/modules/alerts/OnCallSection";
import { RoutingMap } from "@/modules/alerts/RoutingMap";
import { SilencesSection } from "@/modules/alerts/SilencesSection";
import { ChannelsSettings, RoutingRulesSettings } from "@/pages/settings";

/** Alerts and on-call: the one place that decides who is told, where and when. Every module sends through here. */
export function AlertsPage() {
  const rules = useNotificationRules();
  const channels = useChannels();
  const loading = rules.isPending || channels.isPending;
  const error = rules.error ?? channels.error;
  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>Alerts and on-call</h1>
          <p>Rules decide which events reach a person; channels decide where the message lands. Checks, domains, incidents and telemetry rules send through here.</p>
        </div>
      </div>
      <Card
        title={
          <span style={{ display: "inline-flex", alignItems: "center", gap: 8 }}>
            <IconBell size={15} /> Who is told about what
          </span>
        }
        action={<span className="sub">Hover a box to follow its path</span>}
      >
        {loading || error ? <QueryState loading={loading} error={error}>{null}</QueryState> : <RoutingMap rules={rules.data ?? []} channels={channels.data ?? []} />}
      </Card>
      <OnCallSection />
      <EscalationPoliciesSection />
      <SilencesSection />
      <QueryRulesSection />
      <AlertRulesPanel />
      <RoutingRulesSettings />
      <ChannelsSettings />
    </div>
  );
}

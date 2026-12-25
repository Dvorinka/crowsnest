import { IconChartBar, IconClick, IconClock, IconEye, IconUsers } from "@tabler/icons-react";

import type { AnalyticsOverview } from "@/api/hooks";
import { Card, Pennant } from "@/components/pennant/kit";
import { formatCount, formatDurationSeconds, formatRatePercent, vitalsRows } from "@/modules/analytics/helpers";

type BreakdownItem = AnalyticsOverview["topPages"][number];

function BreakdownList({ title, items, empty }: { title: string; items: BreakdownItem[]; empty: string }) {
  const max = Math.max(1, ...items.map((item) => item.value));
  return (
    <section className="an-bd">
      <h3>{title}</h3>
      {items.length === 0 ? (
        <p className="sub">No data</p>
      ) : (
        <ul className="an-bd-list">
          {items.slice(0, 6).map((item) => (
            <li key={item.label} className="an-bd-row">
              <span className="an-bd-label" title={item.label || empty}>
                {item.label || empty}
              </span>
              <span className="an-bd-val">{formatCount(item.value)}</span>
              <span className="an-bd-bar" aria-hidden="true">
                <i style={{ width: `${Math.max(2, (item.value / max) * 100)}%` }} />
              </span>
            </li>
          ))}
        </ul>
      )}
    </section>
  );
}

export function OverviewPanel({ data, range }: { data: AnalyticsOverview; range: string }) {
  const vitals = vitalsRows(data.vitals);
  const metrics = [
    { key: "visitors", label: "Visitors", value: formatCount(data.visitors), note: "Unique people", icon: IconUsers },
    { key: "pageviews", label: "Pageviews", value: formatCount(data.pageviews), note: "Pages seen", icon: IconEye },
    { key: "sessions", label: "Sessions", value: formatCount(data.sessions), note: "Browser visits", icon: IconClick },
    { key: "bounce", label: "Bounce rate", value: formatRatePercent(data.bounceRate), note: "One page only", icon: IconChartBar },
    { key: "avg", label: "Avg session", value: formatDurationSeconds(data.avgSessionSeconds), note: "Time on site", icon: IconClock },
  ];

  return (
    <Card title="Web overview" sub={`Traffic and web vitals from browser events in the last ${range}.`}>
      <div className="an-metrics">
        {metrics.map(({ key, label, value, note, icon: Icon }) => (
          <div key={key} className="an-metric">
            <div className="an-metric-k">
              <Icon size={14} />
              {label}
            </div>
            <div className="an-metric-v">{value}</div>
            <span className="sub">{note}</span>
          </div>
        ))}
      </div>

      <h3 className="an-section-title">Web vitals</h3>
      <div className="an-vitals" aria-label="Web vitals">
        {vitals.map((row) => (
          <div key={row.key} className="an-vital">
            <div className="an-vital-h">
              <Pennant status={row.tone} size={12} label={`${row.label}: ${row.note}`} />
              <span>{row.label}</span>
            </div>
            <div className="an-vital-v">{row.value}</div>
            <div className="an-vital-note" data-tone={row.tone}>
              {row.note}
            </div>
          </div>
        ))}
      </div>
      <p className="sub an-vitals-note">{formatCount(data.vitals.samples)} web vitals samples in this range.</p>

      <div className="an-bd-grid">
        <BreakdownList title="Top pages" items={data.topPages} empty="Unknown page" />
        <BreakdownList title="Referrers" items={data.topReferrers} empty="Direct" />
        <BreakdownList title="Countries" items={data.countries} empty="Unknown" />
        <BreakdownList title="Devices" items={data.devices} empty="Unknown" />
      </div>
    </Card>
  );
}

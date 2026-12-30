import { IconChartBar, IconClick, IconClock, IconEye, IconUsers } from "@tabler/icons-react";

import type { AnalyticsOverview } from "@/api/hooks";
import { Card, Pennant } from "@/components/pennant/kit";
import { useTranslate } from "@/lib/i18n";
import { formatCount, formatDurationSeconds, formatRatePercent, vitalsRows } from "@/modules/analytics/helpers";

type BreakdownItem = AnalyticsOverview["topPages"][number];

function BreakdownList({ title, items, empty }: { title: string; items: BreakdownItem[]; empty: string }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const max = Math.max(1, ...items.map((item) => item.value));
  return (
    <section className="an-bd">
      <h3>{title}</h3>
      {items.length === 0 ? (
        <p className="sub">{t("analytics.noData")}</p>
      ) : (
        <ul className="an-bd-list">
          {items.slice(0, 6).map((item) => (
            <li key={item.label} className="an-bd-row">
              <span className="an-bd-label" title={item.label || empty}>
                {item.label || empty}
              </span>
              <span className="an-bd-val">{formatCount(item.value, locale)}</span>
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
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const vitals = vitalsRows(data.vitals, t);
  const metrics = [
    { key: "visitors", label: t("analytics.visitors"), value: formatCount(data.visitors, locale), note: t("analytics.uniquePeople"), icon: IconUsers },
    { key: "pageviews", label: t("analytics.pageviews"), value: formatCount(data.pageviews, locale), note: t("analytics.pagesSeen"), icon: IconEye },
    { key: "sessions", label: t("analytics.sessionsLabel"), value: formatCount(data.sessions, locale), note: t("analytics.browserVisits"), icon: IconClick },
    { key: "bounce", label: t("analytics.bounceRate"), value: formatRatePercent(data.bounceRate), note: t("analytics.onePageOnly"), icon: IconChartBar },
    { key: "avg", label: t("analytics.avgSession"), value: formatDurationSeconds(data.avgSessionSeconds), note: t("analytics.timeOnSite"), icon: IconClock },
  ];

  return (
    <Card title={t("analytics.webOverview")} sub={t("analytics.webOverviewSub", { range })}>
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

      <h3 className="an-section-title">{t("analytics.webVitals")}</h3>
      <div className="an-vitals" aria-label={t("analytics.webVitals")}>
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
      <p className="sub an-vitals-note">{t("analytics.vitalsSamples", { count: formatCount(data.vitals.samples, locale) })}</p>

      <div className="an-bd-grid">
        <BreakdownList title={t("analytics.topPages")} items={data.topPages} empty={t("analytics.unknownPage")} />
        <BreakdownList title={t("analytics.referrers")} items={data.topReferrers} empty={t("analytics.direct")} />
        <BreakdownList title={t("analytics.countries")} items={data.countries} empty={t("common.unknown")} />
        <BreakdownList title={t("analytics.devices")} items={data.devices} empty={t("common.unknown")} />
      </div>
    </Card>
  );
}

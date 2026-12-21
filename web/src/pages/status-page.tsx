import { IconCheck, IconCopy } from "@tabler/icons-react";
import { useState } from "react";
import { useParams } from "react-router";

import { usePublicStatus } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { SkipLink } from "@/components/skip-link";
import { Mark, StatusDot, UptimeStrip } from "@/components/status";
import type { Bar } from "@/lib/types";
import { publicMonitorStatus, publicStatusHeadline, publicStatusState } from "@/lib/browser-status";
import { Card, Pennant, StatusPill } from "@/components/pennant/kit";
import { DAY, formatDate, pct, parseDate } from "@/lib/format";
import { useTranslate } from "@/lib/i18n";

const dayLabel = (i: number) => formatDate(new Date(Date.now() - (89 - i) * DAY)).replace(/, \d{4}$/, "");

function BadgeRow({ label, url }: { label: string; url: string }) {
  const { t } = useTranslate();
  const [copied, setCopied] = useState(false);
  const markdown = `![${label}](${url})`;
  return (
    <div className="flex items-center gap-3">
      <img src={url} alt={label} width={160} height={20} className="h-5 shrink-0" loading="lazy" />
      <span className="min-w-0 flex-1 truncate font-mono text-xs text-muted-foreground">{markdown}</span>
      <button type="button" aria-label={t("statusPage.copyBadgeMarkdown", { label })} className="shrink-0 rounded-md p-1 text-muted-foreground hover:text-foreground" onClick={() => { void navigator.clipboard?.writeText(markdown); setCopied(true); setTimeout(() => setCopied(false), 1400); }}>
        {copied ? <IconCheck aria-hidden className="size-4 text-success-foreground" /> : <IconCopy aria-hidden className="size-4" />}
      </button>
      <span className="sr-only" role="status" aria-live="polite">{copied ? t("common.copied") : ""}</span>
    </div>
  );
}

export function StatusPage() {
  const { t } = useTranslate();
  const { slug } = useParams();
  const query = usePublicStatus(slug);
  if (query.isPending || query.error) {
    return (
      <div className="flex min-h-dvh items-center justify-center px-4">
        <div className="w-full max-w-md"><QueryState loading={query.isPending} error={query.error}>{null}</QueryState></div>
      </div>
    );
  }
  const page = query.data;
  if (!page) return null;
  const groups = page.groups ?? [];
  const shown = groups.flatMap((group) => group.monitors ?? []);
  const state = publicStatusState(shown);
  const headline = t(publicStatusHeadline(shown));
  const incidents = page.incidents ?? [];
  const active = incidents.filter((incident) => incident.state === "open");
  const resolved = incidents.filter((incident) => incident.state === "resolved");
  const updated = parseDate(page.updatedAt);

  return (
    <div className="min-h-dvh">
      <SkipLink />
      <header className="mx-auto flex max-w-3xl items-center gap-3 px-4 pt-10 pb-6">
        <Mark className="size-9 shrink-0" />
        <div className="flex-1">
          <div className="font-semibold">{page.title}</div>
          <div className="text-[13px] text-muted-foreground">{t("statusPage.serviceStatus")}</div>
        </div>
      </header>

      <main id="main" tabIndex={-1} className="mx-auto max-w-3xl space-y-6 px-4 pb-16">
        <Card pad={false} className="relative gap-0 overflow-hidden px-6 py-6">
          <div className="relative flex items-center gap-3">
            <span aria-hidden="true"><Pennant status={state} size={28} /></span>
            <div>
              <h1 className="text-xl font-semibold tracking-tight">{headline}</h1>
              <p className="text-[13px] text-muted-foreground">{t("statusPage.updated", { time: updated?.toISOString().slice(11, 16) ?? "--:--" })}</p>
            </div>
          </div>
        </Card>

        {active.length > 0 && (
          <Card pad={false} className="grid grid-cols-1 gap-3 px-6 py-5">
            <h2 className="text-sm font-semibold text-text-2">{t("statusPage.activeIncidents")}</h2>
            {active.map((incident) => (
              <div key={incident.id}>
                <div className="font-medium">{incident.title}</div>
                <p className="mt-1 text-[13px] text-muted-foreground"><StatusPill status="warn">{t("statusPage.investigating")}</StatusPill> - {t("statusPage.started")} {formatDate(parseDate(incident.startedAt))}.</p>
              </div>
            ))}
          </Card>
        )}

        {groups.map((group) => (
          <Card pad={false} key={group.name} className="gap-0 divide-y overflow-hidden py-0">
            <h2 className="px-6 py-3 text-sm font-semibold text-text-2">{group.name}</h2>
            {(group.monitors ?? []).map((monitor, index) => {
              const bars = (monitor.history ?? []) as Bar[];
              return (
                <div key={monitor.id ?? `${group.name}-${index}`} className="px-6 py-4">
                  <div className="mb-2 flex items-center gap-2.5">
                    <StatusDot status={publicMonitorStatus(monitor.status)} />
                    <span className="flex-1 truncate font-medium">{monitor.name}</span>
                    {monitor.maintenance && <StatusPill status="off">{t("statusPage.maintenance")}</StatusPill>}
                    <span className="text-[13px] text-muted-foreground">{pct(monitor.uptime?.d90)} {t("statusPage.uptime")}</span>
                  </div>
                  <UptimeStrip bars={bars} height="h-8" label={dayLabel} />
                </div>
              );
            })}
          </Card>
        ))}
        {groups.length > 0 && <div className="-mt-3 flex justify-between px-1 text-xs text-muted-foreground"><span>{t("statusPage.ninetyDaysAgo")}</span><span>{t("statusPage.today")}</span></div>}

        <Card pad={false} className="grid grid-cols-1 gap-4 px-6 py-5">
          <h2 className="text-sm font-semibold text-text-2">{t("statusPage.pastIncidents")}</h2>
          {resolved.map((incident) => (
            <div key={incident.id} className="rounded-lg border border-line-2 bg-raise-2 px-3 py-2">
              <div className="flex items-center gap-2">
                <Pennant status="up" size={14} label={t("statusPage.resolved")} />
                <div className="font-medium">{incident.title}</div>
              </div>
              <p className="mt-0.5 text-[13px] text-muted-foreground">{incident.resolvedAt ? `${t("statusPage.resolved")} ${formatDate(parseDate(incident.resolvedAt))}.` : t("statusPage.resolvedDot")} {t("statusPage.started")} {formatDate(parseDate(incident.startedAt))}.</p>
            </div>
          ))}
          {resolved.length === 0 && <p className="text-[13px] text-muted-foreground">{t("statusPage.noIncidents90Days")}</p>}
        </Card>

        <Card pad={false} className="grid grid-cols-1 gap-3 px-6 py-5">
          <h2 className="text-sm font-semibold text-text-2">{t("statusPage.badges")}</h2>
          <BadgeRow label="status" url={`${window.location.origin}/api/v1/public/badge/status/${page.slug}.svg`} />
          {shown.map((monitor) => monitor.id && <BadgeRow key={monitor.id} label={`${monitor.name} uptime`} url={`${window.location.origin}/api/v1/public/badge/monitor/${monitor.id}.svg`} />)}
        </Card>

        <footer className="flex items-center justify-center gap-1.5 pt-4 text-xs text-muted-foreground">
          {t("statusPage.poweredBy")}
          <a href="https://github.com/Dvorinka/crowsnest" className="inline-flex items-center gap-1 font-medium text-foreground/80 hover:text-foreground"><Mark className="size-3.5" /> crowsnest</a>
        </footer>
      </main>
    </div>
  );
}

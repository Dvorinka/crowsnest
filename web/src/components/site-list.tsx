import { IconChevronRight, IconPlus } from "@tabler/icons-react";
import { Link } from "react-router";
import { useIsMutating } from "@tanstack/react-query";
import { useWatchSites, useMe } from "@/api/hooks";
import { Strip } from "@/components/charts";
import { barCells } from "@/components/charts/helpers";
import { Pennant } from "@/components/pennant/kit";
import { useApp } from "@/components/pennant/state";
import { monitorStatus } from "@/lib/entities";
import { daysUntil, parseDate, pct } from "@/lib/format";
import { useTranslate } from "@/lib/i18n";
import { monitorAverageLabel } from "@/lib/monitor-helpers";
import { useModuleEnabled } from "@/lib/modules";
import type { SiteRow } from "@/lib/site-list";

export function WatchSites({ names }: { names: string[] }) {
  const { t } = useTranslate();
  const { toast } = useApp();
  const create = useWatchSites();
  const me = useMe().data;
  const busy = useIsMutating({ mutationKey: ["watchSites", me?.projectId] });
  if (!me || (me.workspaceRole ?? me.user.role) === "viewer" || !names.length) return null;
  return (
    <button className="btn sm" type="button" disabled={busy > 0}
      onClick={() => create.mutate(names, {
        onSuccess: (count) => toast(count === 1 && names.length === 1 ? t("daily.started", { name: names[0]! }) : t("daily.checked", { count }), { tone: "up" }),
        onError: (err) => toast(err.message, { tone: "down" }),
      })}>
      <IconPlus size={14} />{create.isPending ? t("common.loading") : names.length === 1 ? t("daily.watch") : t("daily.watchAll", { count: names.length })}
    </button>
  );
}

export function SiteList({ rows }: { rows: SiteRow[] }) {
  const { t } = useTranslate();
  const uptime = useModuleEnabled("uptime");
  const domains = useModuleEnabled("domains");
  return (
    <div className="site-list" data-domains={domains}>
      <div className="site-line site-labels">
        <span>{t("monitors.name")}</span>
        <span>{t("monitors.last60Checks")}</span>
        <span>{t("monitors.h24")}</span><span>{t("monitors.avg")}</span>
        {domains && <span>{t("home.kindCert")}</span>}
      </div>
      {rows.map(({ check, domain }) => {
        const name = domain?.domain.name ?? "";
        const report = "/domains/" + encodeURIComponent(name);
        const days = daysUntil(parseDate(domain?.certExpiry));
        const active = check && check.status !== "paused" && check.lastCheckAt;
        const cells = barCells(check?.recent ?? []).slice(-60).padStart(60, "n");
        return (
          <div className="site-line" key={check ? check.id : "domain:" + name}>
            <Link className="site-name" to={check ? "/monitors/" + check.id : report}>
              <Pennant status={check && active ? monitorStatus[check.status] : "off"} size={16}
                label={check ? (!active ? (check.status === "paused" ? t("monitors.paused") : t("daily.waiting")) : undefined) : t("daily.unwatched")} />
              <span><b>{check?.name ?? name}</b>{check && check.target !== check.name && <small>{check.target}</small>}</span>
            </Link>
            {active ? (
              <Strip name={check.name} cells={cells} h={23} labels={(i) => t("daily.ago", { count: 60 - i })} />
            ) : (
              <div className="site-missing">
                {check ? check.status === "paused" ? t("monitors.paused") : t("daily.waiting") : t("daily.unwatched")}
                {!check && domain && !domain.domain.archived && uptime && <WatchSites names={[name]} />}
              </div>
            )}
            <span className="site-uptime">{active && pct(check.uptime?.d1)}</span>
            <span className="site-latency">{active && check.type !== "push" && monitorAverageLabel(check)}</span>
            {domains && (domain ? (
              <Link className="site-cert" to={report} aria-label={`${t("daily.report", { name })}: ${Number.isFinite(days) ? t("daily.days", { count: days }) : t("home.kindDomain")}`}>
                <span className={days <= 14 ? "down" : days <= 30 ? "warn" : ""}>
                  {Number.isFinite(days) ? t("daily.days", { count: days }) : t("home.kindDomain")}
                </span><IconChevronRight size={14} />
              </Link>
            ) : <span />)}
          </div>
        );
      })}
    </div>
  );
}

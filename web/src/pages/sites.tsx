import { IconPlus, IconSearch, IconWorld } from "@tabler/icons-react";
import { useState } from "react";
import { Link } from "react-router";
import { useDomains, useMonitors, useProjectModules } from "@/api/hooks";
import { Seg } from "@/components/pennant/kit";
import { QueryState } from "@/components/query-state";
import { SiteList, WatchSites } from "@/components/site-list";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";
import { siteRows, missingSites } from "@/lib/site-list";

export function SitesPage() {
  const { t } = useTranslate();
  const modules = useProjectModules();
  const uptime = useModuleEnabled("uptime");
  const domains = useModuleEnabled("domains");
  const checksQ = useMonitors(uptime);
  const domainsQ = useDomains(domains);
  const [query, setQuery] = useState("");
  const [filter, setFilter] = useState<"all" | "web" | "other" | "missing">("all");
  const rows = siteRows(uptime ? checksQ.data ?? [] : [], domains ? domainsQ.data ?? [] : []);
  const matches = rows.filter(({ check, domain }) => {
    const kind = !check ? "missing" : ["http", "keyword", "json"].includes(check.type) ? "web" : "other";
    return (filter === "all" || kind === filter) &&
      [check?.name, check?.target, domain?.domain.name].some((v) => v?.toLowerCase().includes(query.trim().toLowerCase()));
  });
  const missing = missingSites(matches);
  return (
    <div className="page sites-page">
      <header className="ph">
        <h1>{t("nav.sites")}</h1><span className="grow" />
        {domains && <Link className="btn" to="/domains?add=1"><IconWorld size={16} />{t("overview.addDomain")}</Link>}
        {uptime && <Link className="btn pri" to="/monitors?add=1"><IconPlus size={16} />{t("overview.addMonitor")}</Link>}
      </header>
      <QueryState loading={modules.isPending || (uptime && checksQ.isPending) || (domains && domainsQ.isPending)}
        error={modules.error ?? (uptime ? checksQ.error : null) ?? (domains ? domainsQ.error : null)}>
        <div className="bar">
          <label className="input"><IconSearch size={16} /><input type="search" value={query} onChange={(e) => setQuery(e.target.value)} placeholder={t("daily.filter")} aria-label={t("daily.filter")} /></label>
          <Seg label={t("nav.sites")} value={filter} onChange={setFilter} items={[
            { value: "all", label: t("home.all") },
            { value: "web", label: "HTTP" },
            { value: "other", label: t("daily.other") },
            { value: "missing", label: t("daily.unwatched") },
          ]} />
          {uptime && missing.length > 1 && <WatchSites names={missing} />}
        </div>
        <section className="card">
          {matches.length ? <SiteList rows={matches} /> : <p className="empty-line">{rows.length ? t("daily.noMatches") : t("home.noChecks")}</p>}
          {!uptime && <Link className="btn m-4" to="/settings?tab=modules">{t("settings.modules")}</Link>}
        </section>
      </QueryState>
    </div>
  );
}

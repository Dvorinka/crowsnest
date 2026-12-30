import { IconActivityHeartbeat, IconArrowUpRight, IconCertificate, IconFlame, IconGitCompare, IconPlus, IconServer2, IconWorld } from "@tabler/icons-react";
import { Fragment, useMemo, useState, type ReactNode } from "react";
import { Link } from "react-router";
import { useInboxMisses } from "@/api/hooks";
import { compactLabel } from "@/components/charts/helpers";
import { LayerChart, SeriesChart, type Lane, type Marker } from "@/components/charts";
import { Fleet } from "@/components/pennant/Fleet";
import { Card, Seg, type Status } from "@/components/pennant/kit";
import { minutesOf } from "@/components/pennant/lib";
import { QueryState } from "@/components/query-state";
import { SiteList, WatchSites } from "@/components/site-list";
import { SetupCover } from "@/components/setup-cover";
import { TelemetryStoreNotice } from "@/components/telemetry-store-notice";
import { HomeLayoutButton } from "@/components/home-layout";
import { usePrefs } from "@/components/prefs";
import type { HomeSectionId } from "@/lib/prefs";
import { useModuleEnabled } from "@/lib/modules";
import { siteRows, missingSites } from "@/lib/site-list";
import { DATA, ms, when } from "@/modules/overview/helpers";
import { NeedRow } from "@/modules/overview/NeedRows";
import { ProjectCard } from "@/modules/overview/ProjectCard";
import { useOverviewData } from "@/modules/overview/useOverviewData";

export function Overview() {
  const [scope, setScope] = useState<"here" | "all">("here");
  const [view, setView] = useState<"lines" | "lanes">("lines");
  const [focus, setFocus] = useState<string | null>(null);
  const [expanded, setExpanded] = useState(false);
  const [only, setOnly] = useState<"all" | "problems">("all");
  const data = useOverviewData(scope === "all");
  const { prefs } = usePrefs();
  const inbox = useModuleEnabled("inbox");
  const misses = useInboxMisses(inbox);
  const { t, lang, app, state, headline, open, watched, problems, needs, monitors, domains, hosts,
    uptimeEnabled, domainsEnabled, hostsEnabled, onCallPrimary, heroSightline, activeOpenIncident,
    changes, runsOut, chart, ranked, vitalsQ, vitalsByProject, projectEntities, projectStatus, activeProjectId, openProject } = data;
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const watch = useMemo(() => {
    const chart = data.chart;
    const open = data.open;
    if (!chart || !chart.series.length) return null;
    const litIds = new Set(chart.lit.map((m) => m.id));
    const chosen = chart.series.filter((s) => litIds.has(s.id));
    const picks = (chosen.length ? chosen : chart.series).slice(0, 4);
    const lanes: Lane[] = picks.map((s) => {
      const values = s.values;
      const sorted = [...values].sort((a, b) => a - b);
      const base = sorted[Math.floor(sorted.length / 2)] ?? 1;
      const deviations = sorted.map((v) => Math.abs(v - base)).sort((a, b) => a - b);
      const spread = Math.max(1, deviations[Math.floor(deviations.length / 2)] ?? 1);
      const last = values[values.length - 1] ?? 0;
      const monitor = chart.lit.find((m) => m.id === s.id);
      const sev: Status = monitor?.status === "down" ? "down" : monitor?.status === "degraded" ? "warn" : "up";
      let onset = values.findIndex((v) => Math.abs(v - base) > spread * 2.5);
      if (onset < 0) onset = values.length - 1;
      const delta = base > 0 ? Math.round(((last - base) / base) * 100) : 0;
      return {
        key: s.id,
        name: s.name,
        metric: t("daily.response"),
        values,
        base,
        spread,
        onset,
        sev,
        unit: (v) => `${Math.round(v)} ms`,
        figure: `${Math.round(last)} ms`,
        delta: t("home.vsMedian", { delta: `${delta > 0 ? "+" : ""}${delta}` }),
      };
    });
    const incidentMarker = open
      .map((i) => ({ min: minutesOf(i.startedAt), title: i.title }))
      .filter((m) => Number.isFinite(m.min) && m.min >= chart.t0)
      .sort((a, b) => a.min - b.min)[0];
    const markers: Marker[] = chart.marks.map((m) => ({ min: m.min, label: m.label }));
    return {
      lanes,
      markers,
      incidentAt: incidentMarker?.min,
      incidentLabel: incidentMarker ? compactLabel(incidentMarker.title, 30) : undefined,
      incidentTitle: incidentMarker ? t("home.incidentOpened", { title: incidentMarker.title }) : undefined,
    };
  }, [data.chart, data.open, t]);



  const sites = siteRows(monitors, domains);
  const missing = missingSites(sites);
  const measured = monitors.filter((m) => m.status !== "paused" && m.lastCheckAt);
  const summaries = [
    ...(uptimeEnabled ? [{ icon: IconActivityHeartbeat, to: "/monitors", label: t("home.vitalsChecks"), value: measured.filter((m) => m.status === "up").length, total: monitors.length, detail: t("home.up") }] : []),
    ...(domainsEnabled ? [{ icon: IconWorld, to: "/domains", label: t("nav.domains"), value: domains.length, detail: t("daily.tracked") }] : []),
    ...(hostsEnabled ? [{ icon: IconServer2, to: "/hosts", label: t("nav.hosts"), value: hosts.filter((h) => h.status === "up").length, total: hosts.length, detail: t("home.up") }] : []),
    { icon: IconFlame, to: "/incidents", label: t("nav.incidents"), value: open.length, detail: t("daily.open") },
  ];
  return (
    <div className="page daily-home">
      <header className="ph">
        <h1>{scope === "all" ? t("daily.allProjects") : data.loading || data.error ? t("nav.home") : headline}</h1>
        <span className="grow" />
        <Seg label={t("home.projects")} value={scope} onChange={setScope}
          items={[{ value: "here", label: t("daily.thisProject") }, { value: "all", label: t("daily.allProjects") }]} />
        {scope === "here" && <HomeLayoutButton />}
        {scope === "here" && uptimeEnabled && <Link className="btn pri" to="/monitors?add=1"><IconPlus size={16} />{t("overview.addMonitor")}</Link>}
      </header>
      <TelemetryStoreNotice />
      {scope === "all" ? (
        <QueryState loading={data.projectsLoading || (ranked.length > 0 && vitalsQ.isPending)} error={data.projectsError ?? vitalsQ.error}>
          <div className="project-grid">
            {ranked.map((project) => (
              <ProjectCard key={project.id} project={project} isCurrent={project.id === activeProjectId}
                vitals={vitalsByProject.get(project.id)} loadError={vitalsQ.isError} loadPending={vitalsQ.isPending}
                entities={projectEntities.get(project.id) ?? []} status={projectStatus(project)} t={t}
                onOpenProject={(dest) => void openProject(project.id, dest)} />
            ))}
          </div>
          {data.allMisses.map((miss) => <p className="callout warn" key={miss.conversation.id}>{miss.projectName} / {miss.conversation.subject}</p>)}
          <Link className="btn self-start" to="/settings?tab=projects">{t("home.manageProjects")}</Link>
        </QueryState>
      ) : (
        <QueryState loading={data.loading} error={data.error}>
          {watched.length === 0 && !open.length ? (
            <Card title={t("home.startTitle")}>
              <div className="start">
                {uptimeEnabled && <Link className="start-i" to="/monitors?add=1"><IconActivityHeartbeat size={22} /><b>{t("overview.addMonitor")}</b><span>{t("home.startCheck")}</span></Link>}
                {domainsEnabled && <Link className="start-i" to="/domains?add=1"><IconWorld size={22} /><b>{t("overview.addDomain")}</b><span>{t("home.startDomain")}</span></Link>}
                {hostsEnabled && <Link className="start-i" to="/hosts?add=1"><IconServer2 size={22} /><b>{t("daily.addHost")}</b><span>{t("daily.hostHint")}</span></Link>}
                <Link className="start-i" to="/integrations"><IconArrowUpRight size={22} /><b>{t("nav.integrations")}</b><span>{t("home.startConnect")}</span></Link>
              </div>
            </Card>
          ) : null}
          {inbox && !!misses.data?.length && <Link to="/inbox" className="callout warn">{t("home.vitalsInbox")} ({misses.data.length})</Link>}
          <SetupCover missing={missing} hosts={hosts.length} />
          {(() => {
            const nodes: Partial<Record<HomeSectionId, ReactNode>> = {
              totals: watched.length > 0 || open.length > 0 ? (
                <div className="card daily-totals">
                  {summaries.map(({ icon: Icon, label, value, total, detail, to }) => (
                    <Link key={to} to={to}>
                      <span><Icon size={17} />{label}</span>
                      <strong>{value}{total !== undefined && total > 0 && <small> / {total}</small>}</strong>
                      {total !== 0 && <small>{detail}</small>}
                    </Link>
                  ))}
                </div>
              ) : null,
              focus: needs.length > 0 || (chart && watch) ? (
          <div className="daily-focus">
            {needs.length > 0 && (
              <Card className="daily-queue" title={t("daily.review")} pad={false} action={<Link to="/alerts">{t("nav.alerts")}<IconArrowUpRight size={14} /></Link>}>
                {heroSightline?.hasSufficientData && activeOpenIncident && <Link className="callout" to={"/incidents/" + activeOpenIncident.id}>{lang === "cs" ? heroSightline.summaryCs : heroSightline.summaryEn}</Link>}
                {(expanded ? needs : needs.slice(0, 5)).map((need) => <NeedRow key={need.id} need={need} />)}
                {needs.length > 5 && <button className="btn ghost m-2" onClick={() => setExpanded(!expanded)}>{expanded ? t("daily.less") : t("daily.showAll", { count: needs.length })}</button>}
              </Card>
            )}
            {chart && watch && (
              <Card className="daily-chart" title={t("daily.response")} action={
                <Seg size="sm" label={t("daily.response")} value={view} onChange={setView}
                  items={[{ value: "lines", label: t("daily.combined") }, { value: "lanes", label: t("daily.separate") }]} />
              }>
                {view === "lines" ? <>
                  <SeriesChart series={chart.series} t0={chart.t0} step={chart.step} unit={(v) => ms(v, t)} h={184} focus={focus} onFocus={setFocus}
                    onPick={(id) => app.inspect("check:" + id)} marks={chart.marks} shadeFrom={chart.shadeFrom} status={state} />
                  <div className="legend">
                    {chart.lit.map((m, i) => <button key={m.id} className="legend-i" onPointerEnter={() => setFocus(m.id)} onPointerLeave={() => setFocus(null)}
                      onFocus={() => setFocus(m.id)} onBlur={() => setFocus(null)} onClick={() => app.inspect("check:" + m.id)}>
                      <i style={{ background: DATA[i] }} />{m.name}
                    </button>)}
                  </div>
                </> : <LayerChart lanes={watch.lanes} t0={chart.t0} step={chart.step} markers={watch.markers}
                  incidentAt={watch.incidentAt} incidentLabel={watch.incidentLabel} incidentTitle={watch.incidentTitle} status={state} laneH={66} />}
              </Card>
            )}
          </div>
              ) : null,
              sites: sites.length > 0 ? (
                <Card pad={false} title={t("nav.sites")} action={<>{uptimeEnabled && missing.length > 1 && <WatchSites names={missing} />}<Link to="/sites">{t("daily.showAll", { count: sites.length })}<IconArrowUpRight size={15} /></Link></>}>
                  <SiteList rows={sites.slice(0, 6)} />
                </Card>
              ) : null,
              fleet: watched.length > 0 ? (
                <Card title={t("home.everything")} action={
                  <Seg size="sm" label={t("home.show")} value={only} onChange={setOnly}
                    items={[{ value: "all", label: t("home.all") }, { value: "problems", label: t("daily.review") + " " + problems.length }]} />
                }>
                  <Fleet only={only} entities={watched} />
                </Card>
              ) : null,
              changes: domainsEnabled && (changes.length > 0 || runsOut.length > 0) ? (
                <div className="daily-focus">
                  {changes.length > 0 && <Card title={t("overview.recentChanges")} pad={false}>
                    {changes.map((c) => <button key={c.id} className="row" onClick={() => app.inspect("domain:" + c.domainName)}>
                      <IconGitCompare size={16} /><span><b>{c.domainName}</b><span className="sub">{c.section} / {c.path}</span></span><span className="row-time">{when(c.confirmedAt, t, locale)}</span>
                    </button>)}
                  </Card>}
                  {runsOut.length > 0 && <Card title={t("home.runsOutNext")} action={<Link to="/calendar">{t("nav.calendar")}</Link>} pad={false}>
                    {runsOut.map(({ entity, days }) => <button key={entity.id} className="row" onClick={() => app.inspect(entity.id)}>
                      {entity.kind === "cert" ? <IconCertificate size={16} /> : <IconWorld size={16} />}
                      <span>{entity.name}</span><span className="row-time">{t("daily.days", { count: days })}</span>
                    </button>)}
                  </Card>}
                </div>
              ) : null,
            };
            return prefs.homeOrder
              .filter((id) => !prefs.homeHidden.includes(id) && nodes[id])
              .map((id) => <Fragment key={id}>{nodes[id]}</Fragment>);
          })()}
          {onCallPrimary && <Link className="sub" to="/alerts">{t("alerts.onCallShort", { name: onCallPrimary.userName })}</Link>}
        </QueryState>
      )}
    </div>
  );
}

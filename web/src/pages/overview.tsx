import {
  IconActivityHeartbeat,
  IconAlertTriangle,
  IconArrowUpRight,
  IconCalendarDue,
  IconCertificate,
  IconGitCommit,
  IconGitCompare,
  IconPlus,
  IconWorld,
} from "@tabler/icons-react";
import { useMemo, useState } from "react";
import { Link } from "react-router";

import { compactLabel } from "@/components/charts/helpers";
import { LayerChart, SeriesChart, type Lane, type Marker } from "@/components/charts";
import { Fleet } from "@/components/pennant/Fleet";
import { Card, Pennant, Seg, StatusPill, type Status } from "@/components/pennant/kit";
import { minutesOf } from "@/components/pennant/lib";
import { QueryState } from "@/components/query-state";
import { worstStatus } from "@/lib/browser-status";
import { daysUntil } from "@/lib/format";
import { DATA, fmtNum, kindIcon, ms, when } from "@/modules/overview/helpers";
import { EdgeLaneRow, NeedAction, NeedRow } from "@/modules/overview/NeedRows";
import { ProjectCard } from "@/modules/overview/ProjectCard";
import { useOverviewData } from "@/modules/overview/useOverviewData";

/** Home: what needs a person now, then every project side by side, worst first, then everything we watch. */
export function Overview() {
  const data = useOverviewData();
  const [only, setOnly] = useState<"all" | "problems">("all");
  const [focus, setFocus] = useState<string | null>(null);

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
        metric: "Response time",
        values,
        base,
        spread,
        onset,
        sev,
        unit: (v) => `${Math.round(v)} ms`,
        figure: `${Math.round(last)} ms`,
        delta: `${delta > 0 ? "+" : ""}${delta}% vs median`,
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
      incidentTitle: incidentMarker ? `${incidentMarker.title} opened` : undefined,
    };
  }, [data.chart, data.open]);


  if (data.loading || data.error || data.projectsLoading || data.projectsError) {
    return (
      <div className="page">
        <h1 className="sr-only">Overview</h1>
        <QueryState loading={data.loading || data.projectsLoading} error={data.error ?? data.projectsError}>{null}</QueryState>
      </div>
    );
  }

  const {
    t, lang, app, state, headline, watched, open, first, activeProjectId, projects, coming, up, live,
    domainCount, domainProblems, ingestTotal, activeSources, heroSightline, activeOpenIncident,
    onCallPrimary, onCallSecondary, onCallSched, needs, latestDeploy, changes, chart, vitalsQ, vitalsReady,
    ranked, vitalsByProject, projectEntities, entityProject, projectNames, projectStatus, anyUptime,
    anyDomains, anyInbox, allMisses, worstMiss, checkEnts, domEnts, worstCheck, worstDom, servicesRows,
    kindLabel, statusLabel, runsOut, problems, warnChecks, downChecks, checksSummary, openProject, inspectEntity,
  } = data;



  return (
    <div className="page">
      <section className="card hero" data-state={state}>
        <div className="hero-in home-hero">
          <div className="hero-flag">
            <Pennant status={state} size={48} wave={state !== "up"} />
          </div>
          <div style={{ minWidth: 0 }}>
            <header className="ph">
              <div>
                <h1 className="hero-h">{headline}</h1>
                <p className="hero-p">
                  {watched.length
                    ? t("home.summary", { up, live: live.length, domains: domainCount })
                    : t("home.startHint")}
                  {coming[0] ? ` ${t("home.nextRenewal", { what: coming[0].title, days: daysUntil(coming[0].date) })}` : ""}
                </p>
                {heroSightline?.hasSufficientData && (
                  <p className="sub" style={{ margin: "6px 0 0", maxWidth: "68ch" }}>
                    <Link to={`/incidents/${activeOpenIncident!.id}`} style={{ color: "inherit", textDecoration: "none" }}>
                      {t("alerts.sightlineTitle")}: {lang === "cs" ? heroSightline.summaryCs : heroSightline.summaryEn}
                    </Link>
                  </p>
                )}
              </div>
            </header>
            <div className="hero-act">
              {open[0] ? (
                open[0].projectId && open[0].projectId !== activeProjectId ? (
                  <button type="button" className="btn pri" onClick={() => void openProject(open[0]!.projectId, `/incidents/${open[0]!.id}`)}>
                    {t("home.openIncident")}
                  </button>
                ) : (
                  <Link className="btn pri" to={`/incidents/${open[0].id}`}>
                    {t("home.openIncident")}
                  </Link>
                )
              ) : first ? (
                <NeedAction need={first} primary activeProjectId={activeProjectId} onInspect={inspectEntity} onOpenProject={openProject} />
              ) : (
                <Link className="btn pri" to="/monitors?add=1">
                  <IconPlus size={15} />
                  {t("overview.addMonitor")}
                </Link>
              )}
              <Link className="btn ghost" to="/domains?add=1">
                <IconWorld size={15} />
                {t("overview.addDomain")}
              </Link>
            </div>
          </div>

          {needs.length > 0 ? (
            <ol className="needs" aria-label={t("home.needsYou")}>
              {needs.slice(0, 5).map((n) => (
                <li key={n.id}>
                  <NeedRow need={n} activeProjectId={activeProjectId} onInspect={inspectEntity} onOpenProject={openProject} />
                </li>
              ))}
              {needs.length > 5 && <li className="needs-more">{t("home.moreNeeds", { count: needs.length - 5 })}</li>}
            </ol>
          ) : (
            <aside className="horizon" aria-label={t("home.horizon")}>
              <div className="horizon-h">{t("home.horizon")}</div>
              {!latestDeploy && coming.length === 0 && changes.length === 0 ? (
                <p className="m-0 text-[13px] text-text-3">{t("home.horizonQuiet")}</p>
              ) : (
                <ul className="horizon-list">
                  {latestDeploy && (
                    <li>
                      <Link className="horizon-item" to={latestDeploy.entityId ? `/entities/${encodeURIComponent(latestDeploy.entityId)}` : "/events"}>
                        <span className="row-ico">
                          <IconGitCommit size={14} />
                        </span>
                        <span className="min-w-0 flex-1">
                          <span className="block truncate font-medium">{latestDeploy.version ? `${latestDeploy.kind} ${latestDeploy.version}` : latestDeploy.title}</span>
                          <span className="sub">{t("home.horizonDeploy")}, {when(latestDeploy.occurredAt)}</span>
                        </span>
                      </Link>
                    </li>
                  )}
                  {coming.slice(0, 2).map((e) => {
                    const I = kindIcon[e.kind] ?? IconCalendarDue;
                    return (
                      <li key={e.id}>
                        <Link className="horizon-item" to={e.domainName ? `/domains/${encodeURIComponent(e.domainName)}` : "/calendar"}>
                          <span className="row-ico">
                            <I size={14} />
                          </span>
                          <span className="min-w-0 flex-1">
                            <span className="block truncate font-medium">{e.title}</span>
                            <span className="sub">{e.domainName}</span>
                          </span>
                          <span className="row-time tabular-nums">{t("home.horizonDue", { days: daysUntil(e.date) })}</span>
                        </Link>
                      </li>
                    );
                  })}
                </ul>
              )}
            </aside>
          )}
        </div>
        <div className="vitals-strip" role="group" aria-label="Quick overview">
          <Link to="/monitors" className="vital-cell">
            <span className="vital-k">{t("home.vitalsChecks")}</span>
            <b className="vital-v">{live.length ? `${up} / ${live.length}` : "0"}</b>
            {live.length > 0 ? (
              <>
                <span className="vital-bar" aria-hidden="true">
                  {up > 0 && <i style={{ flex: up, background: "var(--green)" }} />}
                  {warnChecks > 0 && <i style={{ flex: warnChecks, background: "var(--amber-fill)" }} />}
                  {downChecks > 0 && <i style={{ flex: downChecks, background: "var(--red)" }} />}
                </span>
                <span className="vital-sub" data-tone={downChecks > 0 ? "down" : warnChecks > 0 ? "warn" : undefined}>
                  {checksSummary}
                </span>
              </>
            ) : (
              <span className="vital-sub">{t("home.noChecks")}</span>
            )}
          </Link>
          <Link to="/domains" className="vital-cell">
            <span className="vital-k">{t("home.vitalsDomains")}</span>
            <b className="vital-v">{domainCount}</b>
            <span className="vital-sub" data-tone={domainProblems > 0 ? "warn" : undefined}>
              {domainCount === 0 ? "-" : domainProblems > 0 ? t("home.domainsExpiring", { count: domainProblems }) : t("home.domainsAllHealthy")}
            </span>
          </Link>
          <Link to="/integrations" className="vital-cell">
            <span className="vital-k">{t("home.vitalsIngest")}</span>
            <b className="vital-v">{fmtNum.format(ingestTotal)}</b>
            <span className="vital-sub">
              {activeSources === 0 ? t("home.ingestIdle") : activeSources === 1 ? t("home.ingestActiveOne") : t("home.ingestActive", { count: activeSources })}
            </span>
          </Link>
          {coming[0] ? (
            <Link to="/calendar" className="vital-cell">
              <span className="vital-k">{t("home.vitalsNextDue")}</span>
              <b className="vital-v">{t("home.horizonDue", { days: daysUntil(coming[0].date) })}</b>
              <span className="vital-sub">{coming[0].domainName ?? coming[0].title}</span>
            </Link>
          ) : (
            <Link to={latestDeploy?.entityId ? `/entities/${encodeURIComponent(latestDeploy.entityId)}` : "/events"} className="vital-cell">
              <span className="vital-k">{t("home.horizonDeploy")}</span>
              <b className="vital-v">{latestDeploy ? (latestDeploy.version || latestDeploy.title) : "-"}</b>
              <span className="vital-sub">{latestDeploy ? when(latestDeploy.occurredAt) : t("home.horizonQuiet")}</span>
            </Link>
          )}
        </div>
      </section>

      {(anyUptime || anyDomains || anyInbox || onCallPrimary) && (
        <Card title={t("home.edge")} sub={t("home.edgeSub")}>
          <div className="edge-lanes">
            {anyUptime && (
              <EdgeLaneRow
                href="/monitors"
                label={t("home.vitalsChecks")}
                status={checkEnts.length ? worstStatus(checkEnts) : "off"}
                figure={
                  vitalsQ.isPending && !vitalsReady
                    ? t("common.loading")
                    : checkEnts.length
                      ? t("statusPage.ratioUp", { up: checkEnts.filter((e) => e.status === "up").length, total: checkEnts.length })
                      : t("monitors.noMonitorsYet")
                }
                signal={worstCheck ? `${worstCheck.name}, ${worstCheck.value}` : undefined}
              />
            )}
            {anyDomains && (
              <EdgeLaneRow
                href="/domains"
                label={t("home.vitalsDomains")}
                status={domEnts.length ? worstStatus(domEnts) : "off"}
                figure={
                  vitalsQ.isPending && !vitalsReady
                    ? t("common.loading")
                    : domainCount
                      ? t("home.domainsWatched", { count: domainCount })
                      : t("domains.noDomainsYet")
                }
                signal={worstDom ? `${worstDom.name}, ${worstDom.value}` : undefined}
              />
            )}
            {anyInbox && (
              <EdgeLaneRow
                href="/inbox"
                label={t("home.vitalsInbox")}
                status={allMisses.length ? "down" : "up"}
                figure={vitalsQ.isPending && !vitalsReady ? t("common.loading") : allMisses.length ? t("home.inboxMisses", { count: allMisses.length }) : t("home.inboxClear")}
                signal={worstMiss ? `${worstMiss.conversation.subject}, +${worstMiss.overdueMinutes}m` : undefined}
              />
            )}
            {onCallPrimary && (
              <EdgeLaneRow
                href="/alerts"
                label={t("home.vitalsOnCall")}
                status="up"
                figure={onCallPrimary.userName}
                signal={onCallSecondary ? t("alerts.secondaryShort", { name: onCallSecondary.userName }) : onCallSched?.scheduleName}
              />
            )}
          </div>
        </Card>
      )}

      {vitalsQ.isError && ranked.length > 0 ? (
        <section className="card p-5">
          <div role="alert" className="flex items-center gap-2 text-[13px] text-danger-foreground">
            <IconAlertTriangle size={16} stroke={2} />
            <span>{t("home.projectsError")}</span>
          </div>
        </section>
      ) : ranked.length > 0 && (
        <Card
          title={t("home.projects")}
          sub={ranked.length === 1 ? t("home.projectsSubOne") : t("home.projectsSub", { count: ranked.length })}
          action={<Link className="btn ghost sm" to="/settings?tab=projects">{t("home.manageProjects")}</Link>}
        >
          <div className="grid gap-4 [grid-template-columns:repeat(auto-fit,minmax(260px,1fr))]">
            {ranked.map((p) => (
              <ProjectCard
                key={p.id}
                project={p}
                isCurrent={p.id === activeProjectId}
                vitals={vitalsByProject.get(p.id)}
                loadError={vitalsQ.isError}
                loadPending={vitalsQ.isPending}
                entities={projectEntities.get(p.id) ?? []}
                status={projectStatus(p)}
                t={t}
                onOpenProject={(dest) => void openProject(p.id, dest)}
              />
            ))}
          </div>
        </Card>
      )}

      {watch && chart && (
        <Card
          title={t("home.watch")}
          action={
            <span className="sub">
              {open.length > 0 ? t("home.watchIncidents", { count: open.length }) : t("home.watchClear")}
              {runsOut[0] ? ` · ${t("home.nextRenewal", { what: runsOut[0].entity.name, days: runsOut[0].days })}` : ""}
            </span>
          }
        >
          <p className="sub" style={{ margin: "-4px 0 10px" }}>{t("home.watchSub")}</p>
          <LayerChart
            lanes={watch.lanes}
            t0={chart.t0}
            step={chart.step}
            markers={watch.markers}
            incidentAt={watch.incidentAt}
            incidentLabel={watch.incidentLabel}
            incidentTitle={watch.incidentTitle}
            status={state}
            laneH={66}
          />
        </Card>
      )}

      {chart && (
        <Card
          title={t("home.responseTime")}
          action={
            <span className="legend">
              {chart.lit.map((m, i) => (
                <button key={m.id} type="button" className="legend-i" onPointerEnter={() => setFocus(m.id)} onPointerLeave={() => setFocus(null)} onClick={() => app.inspect(`check:${m.id}`)}>
                  <i style={{ background: DATA[i] }} />
                  {m.name}
                </button>
              ))}
            </span>
          }
        >
          <p className="sub" style={{ margin: "-4px 0 10px" }}>
            {chart.lit.length === 1
              ? t("home.chartLitOne", { total: chart.series.length })
              : chart.lit.length > 1
                ? t("home.chartLit", { lit: chart.lit.length, total: chart.series.length })
                : t("home.chartQuiet", { total: chart.series.length })}
          </p>
          <SeriesChart series={chart.series} t0={chart.t0} step={chart.step} unit={ms} h={220} focus={focus} onFocus={setFocus} onPick={(id) => app.inspect(`check:${id}`)} marks={chart.marks} shadeFrom={chart.shadeFrom} status={state} />
        </Card>
      )}

      {watched.length > 0 && (
        <Card
          title={t("home.everything")}
          action={
            <Seg
              size="sm"
              label={t("home.show")}
              items={[
                { value: "all", label: `${t("home.all")} ${watched.length}` },
                { value: "problems", label: `${t("home.needsYou")} ${problems.length}` },
              ]}
              value={only}
              onChange={setOnly}
            />
          }
        >
          <p className="sub" style={{ margin: "-4px 0 14px" }}>{t("home.fieldHint")}</p>
          <Fleet only={only} entities={watched} onInspect={(e) => void inspectEntity(e.id)} />
        </Card>
      )}

      {servicesRows.length > 0 && (
        <Card title={t("home.services")} sub={t("home.servicesSub")} pad={false}>
          <div className="t-scroll-y">
            <table className="t">
              <thead>
                <tr>
                  <th scope="col">{t("monitors.name")}</th>
                  <th scope="col" className="hide-sm">{t("common.kind")}</th>
                  <th scope="col">{t("common.status")}</th>
                  <th scope="col" className="hide-sm">{t("common.detail")}</th>
                  {projects.length > 1 && <th scope="col" className="hide-sm">{t("common.project")}</th>}
                </tr>
              </thead>
              <tbody>
                {servicesRows.map((e) => {
                  const owner = entityProject.get(e.id);
                  return (
                    <tr key={e.id}>
                      <th scope="row" style={{ fontWeight: 500 }}>
                        <button type="button" className="t-cell-btn" onClick={() => void inspectEntity(e.id)}>
                          <Pennant status={e.status} size={13} />
                          {e.name}
                        </button>
                      </th>
                      <td className="hide-sm">{kindLabel(e.kind)}</td>
                      <td>
                        <StatusPill status={e.status}>{statusLabel(e.status)}</StatusPill>
                      </td>
                      <td className="tabular-nums hide-sm">{e.value}</td>
                      {projects.length > 1 && <td className="hide-sm">{owner ? projectNames.get(owner) : ""}</td>}
                    </tr>
                  );
                })}
              </tbody>
            </table>
          </div>
        </Card>
      )}

      <div className="grid2 even">
        <Card title={t("overview.recentChanges")} action={<Link to="/domains">{t("nav.domains")}</Link>} pad={false}>
          {changes.length === 0 ? (
            <p className="empty-line">{t("overview.noConfirmedChanges")}</p>
          ) : (
            <ul className="rows">
              {changes.map((c) => (
                <li key={c.id}>
                  <button type="button" className="row" onClick={() => app.inspect(`domain:${c.domainName}`)}>
                    <span className="row-ico">
                      <IconGitCompare size={14} />
                    </span>
                    <span style={{ minWidth: 0 }}>
                      <span className="row-t">{c.domainName}</span>
                      <span className="sub">
                        {c.section}: {c.path}
                      </span>
                    </span>
                    <span className="row-time">{when(c.confirmedAt)}</span>
                  </button>
                </li>
              ))}
            </ul>
          )}
        </Card>
        <Card title={t("home.runsOutNext")} action={<Link to="/calendar">{t("nav.calendar")}</Link>} pad={false}>
          {runsOut.length === 0 ? (
            <p className="empty-line">{t("home.nothingRunsOut")}</p>
          ) : (
            <ul className="rows">
              {runsOut.map(({ entity: e, days: d }) => {
                const I = e.kind === "cert" ? IconCertificate : IconWorld;
                const owner = entityProject.get(e.id);
                return (
                  <li key={e.id}>
                    <button type="button" className="row" onClick={() => void inspectEntity(e.id)}>
                      <span className="row-ico" data-bad={d <= 14 || undefined}>
                        <I size={14} />
                      </span>
                      <span style={{ minWidth: 0 }}>
                        <span className="row-t">{e.name}</span>
                        <span className="sub">
                          {kindLabel(e.kind)}
                          {projects.length > 1 && owner ? `, ${projectNames.get(owner)}` : ""}
                        </span>
                      </span>
                      <span className="days" data-soon={d <= 14 || undefined}>
                        {d < 0 ? t("home.overdueBy", { days: -d }) : (
                          <>
                            <b>{d}</b> {t("home.days")}
                          </>
                        )}
                      </span>
                    </button>
                  </li>
                );
              })}
            </ul>
          )}
        </Card>
      </div>

      {watched.length === 0 && (
        <Card title={t("home.startTitle")}>
          <div className="start">
            <Link className="start-i" to="/monitors?add=1">
              <IconActivityHeartbeat size={20} />
              <b>{t("overview.addMonitor")}</b>
              <span>{t("home.startCheck")}</span>
            </Link>
            <Link className="start-i" to="/domains?add=1">
              <IconWorld size={20} />
              <b>{t("overview.addDomain")}</b>
              <span>{t("home.startDomain")}</span>
            </Link>
            <Link className="start-i" to="/integrations">
              <IconArrowUpRight size={20} />
              <b>{t("nav.integrations")}</b>
              <span>{t("home.startConnect")}</span>
            </Link>
          </div>
        </Card>
      )}
    </div>
  );
}

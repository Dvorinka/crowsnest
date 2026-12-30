import { IconArrowLeft, IconExternalLink, IconPlayerPause, IconRefresh } from "@tabler/icons-react";
import { useState } from "react";
import { Link, useParams } from "react-router";

import { useChangeEvents, useChannels, useCheckMonitor, useDomains, useIncident, useMe, useMonitor, usePatchMonitor, usePauseMonitor, type Incident, type Monitor } from "@/api/hooks";
import { AreaChart, UptimeStrip } from "@/components/charts";
import { statusColor, type Status } from "@/components/pennant/kit";
import { minutesOf } from "@/components/pennant/lib";
import { QueryState } from "@/components/query-state";
import { localChecks, parseRegions, RegionalCheckFields } from "@/components/regional-check-fields";
import { Favicon, MonitorBadge, Section, ToneText } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogDescription, DialogFooter, DialogHeader, DialogTitle } from "@/components/ui/dialog";
import type { Schema } from "@/api/client";
import { DAY, daysUntil, formatDate, formatShort, parseDate, pct, relativeDays } from "@/lib/format";
import type { Bar } from "@/lib/types";
import { NotFound } from "@/pages/not-found";
import { every, padRecent, typeLabel } from "@/pages/monitors";
import { useTranslate } from "@/lib/i18n";

const ms = (v: number) => (Number.isNaN(v) ? "no data" : v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);
const flag: Record<Monitor["status"], Status> = { up: "up", degraded: "warn", down: "down", paused: "off" };

/** Response time of one check, coloured by its state (green is the normal range, amber slow, red down). */
function LatencyChart({ points, status, changes = [] }: { points: number[]; status: Monitor["status"]; changes?: Schema<"ChangeEvent">[] }) {
  if (!points.length) return <p className="empty-line">No response times yet. The first check fills this in.</p>;
  const sorted = [...points].sort((a, b) => a - b);
  const p95 = sorted[Math.floor(sorted.length * 0.95)] ?? 0;
  const avg = points.reduce((a, b) => a + b, 0) / points.length;
  const t0 = minutesOf(Date.now()) - (points.length - 1) * 15;
  const markers = changes
    .map((c) => ({ i: Math.round((minutesOf(c.occurredAt) - t0) / 15), label: c.version ? `${c.kind} ${c.version}` : c.title }))
    .filter((m) => m.i >= 0 && m.i < points.length)
    .slice(0, 5);
  return (
    <>
      <p className="ph-m" style={{ margin: "0 0 10px" }}>
        <span>Avg <b className="text-foreground">{ms(avg)}</b></span>
        <span>p95 <b className="text-foreground">{ms(p95)}</b></span>
        <span>Max <b className="text-foreground">{ms(sorted.at(-1) ?? 0)}</b></span>
      </p>
      <AreaChart values={points} t0={t0} step={15} unit={ms} color={statusColor[flag[status]]} markers={markers} label="Response time" h={170} status={flag[status]} />
    </>
  );
}

function duration(incident: Incident) {
  if (incident.durationSeconds != null) {
    const minutes = Math.max(1, Math.round(incident.durationSeconds / 60));
    return minutes >= 60 ? `${Math.floor(minutes / 60)} h ${minutes % 60} min` : `${minutes} min`;
  }
  const started = parseDate(incident.startedAt);
  if (!started) return "-";
  const minutes = Math.max(1, Math.round((Date.now() - started.getTime()) / 60_000));
  return minutes >= 60 ? `${Math.floor(minutes / 60)} h ${minutes % 60} min` : `${minutes} min`;
}

function padBars(bars: Bar[] | undefined, len: number) {
  const out = Array.from({ length: len }, () => "none" as Bar);
  if (!bars?.length) return out;
  return out.map((_, i) => bars[i - (len - bars.length)] ?? "none");
}

function OpenIncident({ incident }: { incident: Incident }) {
  const detail = useIncident(incident.id);
  const events = detail.data?.events ?? [];
  return (
    <div>
      <div className="mb-3 flex flex-wrap items-baseline justify-between gap-2">
        <span className="font-medium">{incident.title}</span>
        <span className="text-[13px] text-text-3">{formatShort(parseDate(incident.startedAt))}, {duration(incident)}</span>
      </div>
      <ol className="relative m-0 list-none space-y-3 border-l border-line-2 pl-4">
        {events.length === 0 ? (
          <li className="relative text-[13px] text-muted-foreground">
            <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-raise bg-line-3" />
            Incident opened after the configured retries failed.
          </li>
        ) : (
          events.map((event) => (
            <li key={event.id} className="relative text-[13px]">
              <span className="absolute top-1.5 -left-[21px] size-2.5 rounded-full border-2 border-raise bg-line-3" />
              <span className="mr-2 font-mono text-xs text-muted-foreground">{formatShort(parseDate(event.createdAt))}</span>
              {event.text}
            </li>
          ))
        )}
      </ol>
    </div>
  );
}

function RegionalEditor({ monitor, close }: { monitor: Monitor; close: () => void }) {
  const { t } = useTranslate();
  const edit = usePatchMonitor();
  const [routing, setRouting] = useState({
    labels: (monitor.regions ?? []).join(", "),
    minRegions: monitor.minRegions ?? 1,
    requiredRegions: monitor.requiredRegions ?? 1,
  });
  return (
    <Dialog open onOpenChange={(open) => { if (!open) close(); }}>
      <DialogContent>
        <DialogHeader>
          <DialogTitle>{t("monitorDetail.sectionRegionalChecks")}</DialogTitle>
          <DialogDescription>Each region contributes one result per round. A round without enough reports leaves the last monitor status in place.</DialogDescription>
        </DialogHeader>
        <form className="space-y-3" onSubmit={(event) => {
          event.preventDefault();
          const regions = parseRegions(routing.labels);
          const { minRegions, requiredRegions } = regions.length ? routing : localChecks;
          edit.mutate({ id: monitor.id, body: { regions, minRegions, requiredRegions } }, { onSuccess: close });
        }}>
          <RegionalCheckFields value={routing} onChange={setRouting} />
          {edit.error && <p role="alert" className="text-sm text-danger-foreground">{edit.error.message}</p>}
          <DialogFooter><Button type="submit" disabled={edit.isPending}>{t("common.save")}</Button></DialogFooter>
        </form>
      </DialogContent>
    </Dialog>
  );
}

function RegionalStatus({ monitor, results, editable }: { monitor: Monitor; results: Schema<"CheckResult">[]; editable: boolean }) {
  const { t } = useTranslate();
  const [open, setOpen] = useState(false);
  const regions = monitor.regions ?? [];
  if (monitor.type === "push") return null;
  return (
    <Section id="probe-regions" title={t("monitorDetail.sectionRegionalChecks")} actions={editable && <Button variant="outline" size="sm" onClick={() => setOpen(true)}>{t("monitorDetail.regionalEdit")}</Button>}>
      {open && <RegionalEditor monitor={monitor} close={() => setOpen(false)} />}
      {regions.length === 0 ? <p className="text-sm text-muted-foreground">{t("monitorDetail.regionalChecksRunLocally")}</p> : (
        <>
          <p className="mb-3 text-sm text-muted-foreground">{t("monitorDetail.regionalRequiredRegions", { required: monitor.requiredRegions ?? 0, total: regions.length, min: monitor.minRegions ?? 0 })}.</p>
          <ul className="list-rows m-0 list-none p-0">
            {regions.map((region) => {
              const result = results.find((item) => item.probeRegion === region);
              return (
                <li key={region} className="flex flex-wrap items-center justify-between gap-2 py-2 text-sm">
                  <span className="font-mono break-all">{region}</span>
                  {result ? (
                    <span className="flex items-center gap-2">
                      <time className="text-xs text-muted-foreground" dateTime={result.createdAt}>{formatShort(parseDate(result.createdAt))}</time>
                      <MonitorBadge status={result.status} />
                    </span>
                  ) : <span className="text-xs text-muted-foreground">{t("monitorDetail.regionalNoResultYet")}</span>}
                </li>
              );
            })}
          </ul>
        </>
      )}
    </Section>
  );
}

export function MonitorDetail() {
  const { t } = useTranslate();
  const { id } = useParams();
  const detail = useMonitor(id);
  const role = useMe().data?.user.role;
  const domainsQuery = useDomains();
  const channelsQuery = useChannels();
  const changeEventsQuery = useChangeEvents();
  const check = useCheckMonitor();
  const monitor = detail.data?.monitor;
  const pause = usePauseMonitor(monitor?.status === "paused");

  if (detail.isPending || domainsQuery.isPending || channelsQuery.isPending) {
    return (
      <div className="page">
        <h1 className="sr-only">Monitor</h1>
        <QueryState loading error={null}>{null}</QueryState>
      </div>
    );
  }
  if (detail.error) {
    if ((detail.error as { status?: number }).status === 404) return <NotFound />;
    return (
      <div className="page">
        <h1 className="sr-only">Monitor</h1>
        <QueryState loading={false} error={detail.error}>{null}</QueryState>
      </div>
    );
  }
  if (!monitor) return <NotFound />;

  const domainName = monitor.domainName ?? null;
  const domain = (domainsQuery.data ?? []).find((item) => item.domain.name === domainName);
  const own = detail.data?.incidents ?? [];
  const results = detail.data?.results ?? [];
  const threshold = typeof monitor.config.latencyWarningMs === "number" ? monitor.config.latencyWarningMs : undefined;
  const certExpiry = parseDate(domain?.certExpiry);
  const lastCheck = parseDate(monitor.lastCheckAt);
  const history = monitor.history?.length ? monitor.history : Array.from({ length: 90 }, () => "none" as Bar);
  const recent = padBars(monitor.recent, 60);
  const latency = monitor.latency?.length ? monitor.latency : results.slice().reverse().map((r) => r.latencyMs).filter((v): v is number => typeof v === "number");

  const open = own.filter((i) => i.state === "open");
  const certDays = daysUntil(certExpiry);
  const monChanges = (changeEventsQuery.data ?? []).filter((c) => !c.entityId || c.entityId === `ent_mon_${monitor.id}`).slice(0, 5);

  return (
    <div className="page">
      <Link to="/monitors" className="back">
        <IconArrowLeft size={15} aria-hidden /> {t("monitorDetail.backToMonitors")}
      </Link>

      <header className="ph">
        <div className="min-w-0">
          <div className="ph-t">
            <h1 className="truncate">{monitor.name}</h1>
            <MonitorBadge status={monitor.status} />
            <span className="tag">{t(typeLabel(monitor.type))}</span>
          </div>
          <p className="ph-m">
            {monitor.target.startsWith("http") ? (
              <a href={monitor.target} target="_blank" rel="noreferrer" className="mono">
                {monitor.target} <IconExternalLink size={13} aria-hidden />
              </a>
            ) : (
              <span className="mono">{monitor.target}</span>
            )}
            <span>
              every {every(monitor.intervalSeconds)}, last check {lastCheck ? relativeDays(lastCheck) : t("common.never")}
            </span>
          </p>
        </div>
        <span className="grow" />
        <div className="flex flex-wrap gap-2">
          <Button variant="outline" disabled={check.isPending || monitor.status === "paused"} onClick={() => check.mutate(monitor.id)}>
            <IconRefresh /> {t("monitorDetail.checkNow")}
          </Button>
          <Button variant="outline" disabled={pause.isPending} onClick={() => pause.mutate(monitor.id)}>
            <IconPlayerPause /> {monitor.status === "paused" ? t("monitorDetail.resume") : t("monitorDetail.pause")}
          </Button>
        </div>
      </header>

      {check.error && <p role="alert" className="callout down">{check.error.message}</p>}
      <dl className="stats">
        <div>
          <dt>{t("monitorDetail.uptime24h")}</dt>
          <dd>{pct(monitor.uptime?.d1)}</dd>
        </div>
        <div>
          <dt>{t("monitorDetail.uptime30d")}</dt>
          <dd>{pct(monitor.uptime?.d30)}</dd>
        </div>
        <div>
          <dt>{t("monitorDetail.avgResponse")}</dt>
          <dd>{monitor.type === "push" ? "-" : ms(monitor.avgMs ?? 0)}</dd>
        </div>
        {domain ? (
          <div>
            <dt>{t("monitorDetail.certificate")}</dt>
            <dd>
              <Favicon domain={domain.domain.name} className="self-center" /> {formatShort(certExpiry)}
              <small>
                <ToneText tone={certDays <= 14 ? "red" : certDays <= 45 ? "orange" : "slate"}>{relativeDays(certExpiry)}</ToneText>
              </small>
            </dd>
          </div>
        ) : (
          <div>
            <dt>{t("monitorDetail.uptime90d")}</dt>
            <dd>{pct(monitor.uptime?.d90)}</dd>
          </div>
        )}
      </dl>

      <div className="grid2">
        <div className="stack">
          {open.length > 0 && (
            <Section title={t("monitorDetail.sectionOpenIncident")}>
              {open.map((i) => (
                <OpenIncident key={i.id} incident={i} />
              ))}
            </Section>
          )}

          {monitor.type !== "push" && (
            <Section title={t("monitorDetail.sectionResponseTime")} description="Last 24 hours, one point per 15 minutes">
              <LatencyChart points={latency} status={monitor.status} changes={monChanges} />
            </Section>
          )}

          <Section title={t("monitorDetail.sectionAvailability")} description="One bar per day, last 90 days">
            <UptimeStrip bars={history} label={(i) => formatShort(new Date(Date.now() - (89 - i) * DAY))} height={28} />
            <div className="mt-2 flex justify-between text-xs text-text-3">
              <span>90 d ago</span>
              <span>today</span>
            </div>
            <dl className="kv kv-4 mt-4">
              {(["d1", "d7", "d30", "d90"] as const).map((key) => (
                <div key={key} className="kv-i">
                  <dt>{t(`monitorDetail.${key}Label`)}</dt>
                  <dd>{pct(monitor.uptime?.[key])}</dd>
                </div>
              ))}
            </dl>
          </Section>
        </div>

        <div className="stack">
          {(() => {
            const latest = [...results].sort((a, b) => Date.parse(b.createdAt) - Date.parse(a.createdAt))[0];
            const label = (key: string) => {
              const keyMap: Record<string, string> = {
                stratum: "monitorDetail.evidence.stratum",
                offsetMs: "monitorDetail.evidence.offsetMs",
                roundTripMs: "monitorDetail.evidence.roundTripMs",
                serverTime: "monitorDetail.evidence.serverTime",
                server: "monitorDetail.evidence.server",
                port: "monitorDetail.evidence.port",
                oid: "monitorDetail.evidence.oid",
                responseOid: "monitorDetail.evidence.responseOid",
                value: "monitorDetail.evidence.value",
                valueType: "monitorDetail.evidence.valueType",
                statusCode: "monitorDetail.evidence.statusCode",
                title: "monitorDetail.evidence.title",
                finalUrl: "monitorDetail.evidence.finalUrl",
                keywordPresent: "monitorDetail.evidence.keywordPresent",
                profile: "monitorDetail.evidence.profile",
                healthStatus: "monitorDetail.evidence.healthStatus",
              };
              const found = keyMap[key];
              return found ? t(found) : key;
            };
            const detailsObj = latest && latest.details && typeof latest.details === "object" && !Array.isArray(latest.details) ? (latest.details as Record<string, unknown>) : {};
            return (
              <Section title={t("monitorDetail.sectionLatestCheck")}>
                {!latest ? (
                  <p className="m-0 text-[13px] text-text-3">{t("monitorDetail.latestNoCheck")}</p>
                ) : (
                  <div className="grid gap-3">
                    <div className="flex flex-wrap items-center gap-3 text-[13px]">
                      <MonitorBadge status={latest.status} />
                      <span className="text-text-3">{formatShort(parseDate(latest.createdAt))}</span>
                      {typeof latest.latencyMs === "number" && <span className="mono">{t("monitorDetail.latestLatency")}: {latest.latencyMs} ms</span>}
                    </div>
                    {latest.error && <p role="alert" className="m-0 text-[13px] text-danger-foreground">{t("monitorDetail.latestError")}: {latest.error}</p>}
                    {Object.keys(detailsObj).length > 0 && (
                      <dl className="rows-kv m-0">
                        {Object.entries(detailsObj).map(([key, value]) => (
                          <div key={key}>
                            <dt>{label(key)}</dt>
                            <dd className="mono" style={{ overflowWrap: "anywhere" }}>{typeof value === "object" && value !== null ? JSON.stringify(value) : String(value ?? "-")}</dd>
                          </div>
                        ))}
                      </dl>
                    )}
                  </div>
                )}
              </Section>
            );
          })()}

          <Section title={t("monitorDetail.sectionRecentChecks")} description="Last 60, newest on the right">
            <UptimeStrip bars={padRecent(recent)} height={32} label={(i) => `${60 - i} checks ago`} />
          </Section>

          <Section title="Change markers" actions={<Link to={`/entities/ent_mon_${encodeURIComponent(monitor.id)}`} className="text-[12.5px] text-text-3 hover:text-foreground">Entity</Link>}>
            {monChanges.length === 0 ? (
              <p className="m-0 text-[13px] text-text-3">No change markers recorded yet.</p>
            ) : (
              <ul className="list-rows m-0 list-none p-0">
                {monChanges.map((c) => (
                  <li key={c.id} className="flex items-baseline justify-between gap-2 py-2 text-[13px]">
                    <span className="truncate">{c.title}</span>
                    <span className="shrink-0 text-xs text-text-3">{formatShort(parseDate(c.occurredAt))}</span>
                  </li>
                ))}
              </ul>
            )}
          </Section>

          <Section title={t("monitorDetail.sectionIncidentHistory")}>
            {own.length === 0 ? (
              <p className="m-0 text-[13px] text-text-3">{t("monitorDetail.noIncidentsRecorded")}</p>
            ) : (
              <ul className="list-rows m-0 list-none p-0">
                {own.map((i) => (
                  <li key={i.id} className="py-2.5 text-[13px]">
                    <div className="flex items-center justify-between gap-2">
                      <span className="truncate font-medium">{i.title}</span>
                      <ToneText tone={i.state === "open" ? "red" : "slate"} className="shrink-0 text-xs">
                        {i.state === "open" ? t("monitorDetail.open") : t("monitorDetail.resolved")}
                      </ToneText>
                    </div>
                    <div className="mt-0.5 text-xs text-text-3">
                      {formatDate(parseDate(i.startedAt))}, lasted {duration(i)}
                    </div>
                  </li>
                ))}
              </ul>
            )}
          </Section>

          <Section title={t("monitorDetail.sectionAlerts")} actions={<Link to="/alerts" className="text-[12.5px] text-text-3 hover:text-foreground">Routing</Link>}>
            {(channelsQuery.data ?? []).length === 0 ? (
              <p className="m-0 text-[13px] text-text-3">{t("monitorDetail.noChannelsConfigured")}</p>
            ) : (
              <dl className="rows-kv m-0">
                {(channelsQuery.data ?? []).map((channel) => (
                  <div key={channel.id}>
                    <dt className="truncate" style={{ color: "var(--text)" }}>{channel.name}</dt>
                    <dd className="text-xs text-text-3">{channel.events.join(", ")}</dd>
                  </div>
                ))}
              </dl>
            )}
          </Section>

          <RegionalStatus monitor={monitor} results={detail.data?.regionalResults ?? []} editable={role === "owner" || role === "admin"} />

          <Section title={t("monitorDetail.sectionCheckSettings")}>
            <dl className="rows-kv m-0">
              <div>
                <dt>{t("monitorDetail.checkSettingsInterval")}</dt>
                <dd>{every(monitor.intervalSeconds)}</dd>
              </div>
              <div>
                <dt>{t("monitorDetail.checkSettingsRetries")}</dt>
                <dd>{monitor.retries}, then incident</dd>
              </div>
              <div>
                <dt>{t("monitorDetail.checkSettingsTimeout")}</dt>
                <dd>{monitor.timeoutSeconds} s</dd>
              </div>
              {threshold && (
                <div>
                  <dt>{t("monitorDetail.checkSettingsDegradedAbove")}</dt>
                  <dd>{threshold} ms</dd>
                </div>
              )}
              {domainName && (
                <div>
                  <dt>{t("monitorDetail.checkSettingsDomain")}</dt>
                  <dd>
                    <Link to={`/domains/${domainName}`} className="mono hover:underline">
                      {domainName}
                    </Link>
                  </dd>
                </div>
              )}
            </dl>
          </Section>
        </div>
      </div>
    </div>
  );
}

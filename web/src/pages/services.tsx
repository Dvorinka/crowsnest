import { IconChevronDown, IconChevronRight, IconGitCommit, IconLink, IconStack2 } from "@tabler/icons-react";
import { Fragment, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router";

import { useEntities, useEntityDetails, useServiceMap, useTelemetryStatus, type EntityDetail, type EntityRecord } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { Card, EmptyState, Pennant } from "@/components/pennant/kit";
import { ServiceMap } from "@/components/pennant/ServiceMap";
import { SortTh, useSort } from "@/components/pennant/sort";
import { useTranslate } from "@/lib/i18n";
import { useModuleEnabled } from "@/lib/modules";
import {
  attrEntries,
  changeSubLabel,
  countByKind,
  formatWhen,
  latestChanges,
  linkSummaryText,
  peerHomeHref,
  peerOf,
  peerSubLabel,
} from "@/lib/services-helpers";

type ServiceRow = {
  entity: EntityRecord;
  detail: EntityDetail | undefined;
  pending: boolean;
  error: unknown;
};

/** Services: what you run in this project. Real entities from the project API,
 *  each with its key, attributes, linked entities and recent change events.
 *  No owners, latency or request counts are shown: the API has no such data yet. */
export function ServicesPage() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const [params, setParams] = useSearchParams();
  const tracesEnabled = useModuleEnabled("traces");
  const statusQ = useTelemetryStatus();
  const chReady = tracesEnabled && statusQ.data?.store?.configured === true && statusQ.data?.store?.available === true;
  const range = (["1h", "6h", "24h", "7d"].includes(params.get("range") ?? "") ? params.get("range") : "1h") as "1h" | "6h" | "24h" | "7d";
  const focus = params.get("focus") ?? "";
  const focusList = focus ? focus.split(",").map((s) => s.trim()).filter(Boolean) : [];
  const hops = (params.get("hops") === "2" ? 2 : 1) as 1 | 2;
  const healthFilter = (["warn", "down"].includes(params.get("health") ?? "") ? params.get("health") : "all") as "all" | "warn" | "down";
  const mapQuery = params.get("q") ?? "";
  const mapView = (params.get("view") === "table" ? "table" : "graph") as "graph" | "table";
  const patchParams = (next: Record<string, string | null>) => {
    const u = new URLSearchParams(params);
    for (const [k, v] of Object.entries(next)) {
      if (!v) u.delete(k);
      else u.set(k, v);
    }
    setParams(u, { replace: true });
  };
  const invalidRange = params.has("range") && params.get("range") !== range;
  const mapQ = useServiceMap({ range, focus: focus || undefined, hops }, chReady && !invalidRange);
  const mapNodeByName = useMemo(() => {
    const m = new Map<string, { health: string; throughput: number; errorRate: number; p95: number }>();
    for (const n of mapQ.data?.nodes ?? []) {
      if (n.type === "service") m.set(n.name, { health: n.health, throughput: n.throughput, errorRate: n.errorRate, p95: n.p95 });
    }
    return m;
  }, [mapQ.data?.nodes]);

  const servicesQ = useEntities("service");
  const services = useMemo(() => servicesQ.data ?? [], [servicesQ.data]);
  const serviceIds = useMemo(() => services.map((s) => s.id), [services]);
  const details = useEntityDetails(serviceIds, servicesQ.isSuccess);

  // A link carries the peer name and kind but not its key. Monitor entity keys are
  // the monitor id, so fetch monitor peers to link them to their check page.
  // Domain peers need no fetch: their key is the domain name, which the link carries.
  const monitorPeerIds = useMemo(() => {
    const ids = new Set<string>();
    for (const d of details) {
      const data = d.data;
      if (!data) continue;
      for (const l of data.links) {
        const peer = peerOf(l, data.entity.id);
        if (peer.kind === "monitor") ids.add(peer.id);
      }
    }
    return [...ids];
  }, [details]);
  const monitorPeers = useEntityDetails(monitorPeerIds, servicesQ.isSuccess);
  const monitorKeyById = useMemo(() => {
    const map = new Map<string, string>();
    monitorPeers.forEach((q, i) => {
      const id = monitorPeerIds[i];
      const key = q.data?.entity.key;
      if (id && key) map.set(id, key);
    });
    return map;
  }, [monitorPeers, monitorPeerIds]);

  const rows = useMemo<ServiceRow[]>(
    () =>
      services.map((entity, i) => {
        const q = details[i];
        return { entity, detail: q?.data, pending: !q || q.isPending, error: q?.error ?? null };
      }),
    [services, details],
  );

  const { sorted, sort, toggle } = useSort(rows, { key: "name", dir: 1 }, (r, k) => {
    if (k === "name") return r.entity.name;
    if (k === "seen") return Date.parse(r.entity.lastSeenAt) || 0;
    if (k === "links") return r.detail ? r.detail.links.length : Number.NaN;
    if (k === "changes") return r.detail ? r.detail.changes.length : Number.NaN;
    return "";
  });

  const [openId, setOpenId] = useState<string | null>(null);
  const toggleRow = (id: string) => setOpenId((cur) => (cur === id ? null : id));

  return (
    <div className="page">
      <div className="ph">
        <div>
          <h1>{t("nav.services")}</h1>
          <p>{t("services.desc")}</p>
        </div>
      </div>

      {statusQ.isSuccess && statusQ.data?.store?.configured === true && statusQ.data?.store?.available === false && (
        <div className="sample-note" role="note">
          <span>{t("common.telemetryUnavailable")}</span>
        </div>
      )}

      {chReady && invalidRange && <p className="callout warn" role="alert">
        {t("services.rangeSupport")} <button className="btn sm" onClick={() => patchParams({ range: "1h" })}>{t("services.use1h")}</button>
      </p>}
      {chReady && !invalidRange && (
        <QueryState loading={mapQ.isPending} error={mapQ.error}>
          {mapQ.data && (
            <ServiceMap
              data={mapQ.data}
              range={range}
              focusList={focusList}
              hops={hops}
              healthFilter={healthFilter}
              query={mapQuery}
              view={mapView}
              onPatch={patchParams}
            />
          )}
        </QueryState>
      )}

      <QueryState loading={servicesQ.isPending} error={servicesQ.error}>
        {services.length === 0 ? (
          <Card>
            <EmptyState
              icon={IconStack2}
              title={t("services.noServices")}
              action={
                <Link className="btn" to="/entities">
                  {t("services.browseEntities")}
                </Link>
              }
            >
              {t("services.noServicesBody")}
            </EmptyState>
          </Card>
        ) : (
          <Card pad={false}>
            <div className="tw">
              <table className="t">
                <thead>
                  <tr>
                    <th scope="col" style={{ width: 40 }}>
                      <span className="sr-only">{t("services.details")}</span>
                    </th>
                    <SortTh k="name" sort={sort} toggle={toggle} first={1}>
                      {t("services.service")}
                    </SortTh>
                    <SortTh k="links" sort={sort} toggle={toggle} className="hide-sm">
                      {t("services.linkedEntities")}
                    </SortTh>
                    <SortTh k="changes" sort={sort} toggle={toggle} className="hide-sm">
                      {t("services.changes")}
                    </SortTh>
                    <SortTh k="seen" sort={sort} toggle={toggle} className="r hide-sm">
                      {t("services.lastSeen")}
                    </SortTh>
                  </tr>
                </thead>
                <tbody>
                  {sorted.map((row) => {
                    const id = row.entity.id;
                    const open = openId === id;
                    const peers = row.detail ? row.detail.links.map((l) => peerOf(l, id)) : [];
                    return (
                      <Fragment key={id}>
                        <tr className="click" onClick={() => toggleRow(id)}>
                          <td>
                            <button
                              type="button"
                              className="cell-btn"
                              aria-expanded={open}
                              aria-controls={`svc-detail-${id}`}
                              aria-label={open ? t("services.hideDetails", { name: row.entity.name }) : t("services.showDetails", { name: row.entity.name })}
                              onClick={(e) => {
                                e.stopPropagation();
                                toggleRow(id);
                              }}
                            >
                              {open ? <IconChevronDown size={15} /> : <IconChevronRight size={15} />}
                            </button>
                          </td>
                          <th scope="row">
                            <span className="cellx">
                              <Pennant
                                status={
                                  mapNodeByName.get(row.entity.key)?.health === "down"
                                    ? "down"
                                    : mapNodeByName.get(row.entity.key)?.health === "warn"
                                      ? "warn"
                                      : mapNodeByName.get(row.entity.key)?.health === "up"
                                        ? "up"
                                        : "off"
                                }
                                size={12}
                              />
                              <span>
                                <Link to={`/entities/${encodeURIComponent(id)}`} onClick={(e) => e.stopPropagation()} className="font-medium hover:underline">
                                  <b>{row.entity.name}</b>
                                </Link>
                                <span className="sub mono">{row.entity.key}</span>
                              </span>
                            </span>
                          </th>
                          <td className="hide-sm">
                            {row.pending ? (
                              <span className="sub">{t("common.loading")}</span>
                            ) : row.error ? (
                              <span className="sub">{t("common.unavailable")}</span>
                            ) : peers.length === 0 ? (
                              <span className="sub">{t("common.none")}</span>
                            ) : (
                              linkSummaryText(countByKind(peers), t)
                            )}
                          </td>
                          <td className="hide-sm">
                            {row.pending ? <span className="sub">{t("common.loading")}</span> : row.error ? <span className="sub">{t("common.unavailable")}</span> : String(row.detail?.changes.length ?? 0)}
                          </td>
                          <td className="r hide-sm">{formatWhen(row.entity.lastSeenAt, new Date(), locale)}</td>
                        </tr>
                        {open && (
                          <tr>
                            <td colSpan={5} style={{ padding: "4px 16px 16px" }}>
                              <div id={`svc-detail-${id}`}>
                                <ServiceDetail row={row} monitorKeyById={monitorKeyById} />
                              </div>
                            </td>
                          </tr>
                        )}
                      </Fragment>
                    );
                  })}
                </tbody>
              </table>
            </div>
          </Card>
        )}
      </QueryState>
    </div>
  );
}

/** Expanded service: linked entities, recent change events, attributes and record facts.
 *  Every peer links to its entity page; domains and checks also link to their own pages
 *  when their key is known. */
function ServiceDetail({ row, monitorKeyById }: { row: ServiceRow; monitorKeyById: Map<string, string> }) {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en";
  const { entity, detail, pending, error } = row;
  if (pending) {
    return <p className="sub" style={{ margin: 0 }}>{t("services.loadingDetail")}</p>;
  }
  if (error || !detail) {
    return (
      <p role="alert" className="sub" style={{ margin: 0 }}>
        <span className="text-danger-foreground">{t("services.detailLoadError")}{error instanceof Error ? `: ${error.message}` : "."}</span>
      </p>
    );
  }

  const peers = detail.links.map((l) => peerOf(l, entity.id));
  const changes = latestChanges(detail.changes, 10);
  const attrs = attrEntries(entity.attrs);
  const kindLabel = (k: string) =>
    k === "check" ? t("services.kindCheck")
      : k === "domain" ? t("services.kindDomain")
        : k === "host" ? t("services.kindHost")
          : k === "service" ? t("services.kindService")
            : k === "container" ? t("services.kindContainer")
              : k;

  return (
    <div className="grid2">
      <div className="stack">
        <Card title={t("services.linkedEntities")} pad={false}>
          {peers.length === 0 ? (
            <p className="empty-line">{t("services.noLinked")}</p>
          ) : (
            <ul className="rows">
              {peers.map((p) => {
                const home = peerHomeHref(p, monitorKeyById.get(p.id), t);
                return (
                  <li key={`${p.id}:${p.linkKind}:${p.direction}`}>
                    <div className="row" style={{ cursor: "default" }}>
                      <span className="row-ico">
                        <IconLink size={14} />
                      </span>
                      <span style={{ minWidth: 0 }}>
                        <Link to={`/entities/${encodeURIComponent(p.id)}`} className="row-t hover:underline">
                          {p.name}
                        </Link>
                        <span className="sub">{peerSubLabel(p, t)}</span>
                      </span>
                      {home && (
                        <Link to={home.href} className="sub" style={{ whiteSpace: "nowrap" }}>
                          {home.label}
                        </Link>
                      )}
                    </div>
                  </li>
                );
              })}
            </ul>
          )}
        </Card>

        <Card title={t("services.recentChanges")} pad={false}>
          {changes.length === 0 ? (
            <p className="empty-line">{t("services.noChangeEvents")}</p>
          ) : (
            <ul className="rows">
              {changes.map((c) => (
                <li key={c.id} className="row" style={{ cursor: "default" }}>
                  <span className="row-ico">
                    <IconGitCommit size={14} />
                  </span>
                  <span style={{ minWidth: 0 }}>
                    <span className="row-t">{c.title}</span>
                    <span className="sub">{changeSubLabel(c)}</span>
                  </span>
                  <span className="row-time">{formatWhen(c.occurredAt, new Date(), locale)}</span>
                </li>
              ))}
            </ul>
          )}
          {detail.changes.length > changes.length && (
            <p className="empty-line">
              {t("services.showingNewest", { shown: changes.length, total: detail.changes.length })} <Link to={`/entities/${encodeURIComponent(entity.id)}`}>{t("services.openEntityPage")}</Link>{t("services.forAll")}
            </p>
          )}
        </Card>
      </div>

      <div className="stack">
        <Card title={t("entities.attributes")}>
          {attrs.length === 0 ? (
            <p className="sub" style={{ margin: 0 }}>
              {t("entities.noAttributes")}
            </p>
          ) : (
            <dl className="rows-kv m-0">
              {attrs.map(([k, v]) => (
                <div key={k}>
                  <dt className="mono">{k}</dt>
                  <dd className="mono">{v}</dd>
                </div>
              ))}
            </dl>
          )}
        </Card>

        <Card title={t("services.record")}>
          <dl className="rows-kv m-0">
            <div>
              <dt>{t("entities.key")}</dt>
              <dd className="mono">{entity.key}</dd>
            </div>
            <div>
              <dt>{t("common.kind")}</dt>
              <dd>{kindLabel(entity.kind)}</dd>
            </div>
            <div>
              <dt>{t("issues.firstSeen")}</dt>
              <dd>{formatWhen(entity.firstSeenAt, new Date(), locale)}</dd>
            </div>
            <div>
              <dt>{t("entities.lastSeen")}</dt>
              <dd>{formatWhen(entity.lastSeenAt, new Date(), locale)}</dd>
            </div>
          </dl>
        </Card>
      </div>
    </div>
  );
}

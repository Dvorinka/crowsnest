import { IconBellOff, IconLink, IconX } from "@tabler/icons-react";
import { useCreateSilence, useMe, useSilences } from "@/api/hooks";
import { Link } from "react-router";
import { byStatus, isProblem, type Entity } from "@/components/pennant/entity";
import { useApp } from "@/components/pennant/state";
import { AreaChart } from "@/components/charts";
import { Drawer } from "@/components/pennant/overlay";
import { Pennant, Spark, StatusPill, Strip, statusColor } from "@/components/pennant/kit";
import { SampleTag } from "@/components/pennant/sample";
import { useTranslate } from "@/lib/i18n";

function kindOne(kind: Entity["kind"], t: (key: string) => string): string {
  if (kind === "service") return t("components.inspector.kindService");
  if (kind === "check") return t("components.inspector.kindCheck");
  if (kind === "host") return t("components.inspector.kindHost");
  if (kind === "container") return t("components.inspector.kindContainer");
  if (kind === "domain") return t("components.inspector.kindDomain");
  return t("components.inspector.kindCert");
}

/** Details for anything crowsnest watches, without leaving the page. */
export function Inspector() {
  const { inspected, inspect, entityById } = useApp();
  const { t } = useTranslate();
  const e = inspected ? entityById.get(inspected) : undefined;
  return (
    <Drawer open={!!e} onClose={() => inspect(null)} label={e ? `${kindOne(e.kind, t)} ${e.name}` : t("components.inspector.details")}>
      {e && <Body e={e} />}
    </Drawer>
  );
}

function Body({ e }: { e: Entity }) {
  const { inspect, toast, entities, entityById } = useApp();
  const { t } = useTranslate();
  const kindName = kindOne(e.kind, t);
  const problem = isProblem(e);
  const me = useMe().data;
  const monitor = !e.sample && e.kind === "check" && e.id.startsWith("check:") ? e.id.slice(6) : "";
  const editable = !!monitor && me && (me.workspaceRole ?? me.user.role) !== "viewer";
  const silence = useCreateSilence();
  const silences = useSilences(!!editable);
  const active = silences.data?.some((item) => item.matchers?.monitor === monitor && !item.expiredAt &&
    Object.keys(item.matchers).length === 1 && Date.parse(item.endsAt) > Date.now());
  const children = e.kind === "host" ? entities.filter((c) => c.parent === e.id).sort(byStatus) : [];
  const parent = e.parent ? entityById.get(e.parent) : undefined;
  const last = e.series[e.series.length - 1] ?? Number.NaN;
  const span = e.step && e.series.length ? (e.series.length * e.step) / 60 : 0;
  return (
    <div className="insp">
      <div className="insp-top">
        <span className="sub">{kindName}</span>
        {e.sample && <SampleTag />}
        <span style={{ flex: 1 }} />
        <kbd>Esc</kbd>
        <button type="button" className="icon-btn" aria-label={t("components.inspector.close")} onClick={() => inspect(null)}>
          <IconX size={16} />
        </button>
      </div>

      <div style={{ display: "flex", gap: 14, alignItems: "flex-start" }}>
        <span style={{ marginTop: 4 }}>
          <Pennant status={e.status} size={26} wave={problem} />
        </span>
        <div style={{ minWidth: 0 }}>
          <h2 className="insp-name">{e.name}</h2>
          <div className="sub" style={{ overflowWrap: "anywhere" }}>{e.sub}</div>
          <div style={{ marginTop: 10 }}>
            <StatusPill status={e.status}>{t(`components.status.${e.status}`)}</StatusPill>
          </div>
        </div>
      </div>

      {e.note && (
        <p className={`callout ${e.status}`}>
          {e.note}
        </p>
      )}

      {e.series.length > 0 && (
        <section className="insp-sec insp-chart-box">
          <div style={{ display: "flex", alignItems: "baseline", gap: 10, marginBottom: 8 }}>
            <span className="sub">
              {span >= 1
                ? t("components.inspector.lastHours", { metric: e.metric, hours: Math.round(span) })
                : t("components.inspector.lastChecks", { metric: e.metric, checks: e.series.length })}
            </span>
            <span style={{ flex: 1 }} />
            <b style={{ fontSize: 18, letterSpacing: "-0.02em", color: problem ? statusColor[e.status] : undefined }}>{Number.isNaN(last) ? t("components.inspector.noData") : e.unit(last)}</b>
          </div>
          {e.t0 != null && e.step ? (
            <AreaChart values={e.series} t0={e.t0} step={e.step} unit={e.unit} color={problem ? statusColor[e.status] : e.status === "off" ? "var(--text-3)" : "var(--green)"} label={e.metric} h={110} status={e.status} />
          ) : (
            <Spark values={e.series} w={380} h={90} fill color={problem ? statusColor[e.status] : "var(--green)"} />
          )}
        </section>
      )}

      <dl className="facts">
        {e.facts.map(([k, v, tone]) => (
          <div key={k}>
            <dt>{k}</dt>
            <dd className={tone === "warn" ? "warn" : tone === "down" ? "down" : undefined}>{v}</dd>
          </div>
        ))}
      </dl>

      {e.days && (
        <section className="insp-sec">
          <div className="sub" style={{ marginBottom: 8 }}>{t("components.inspector.last90Days")}</div>
          <Strip cells={e.days} h={26} days />
        </section>
      )}

      {children.length > 0 && (
        <section className="insp-sec">
          <div className="sub" style={{ marginBottom: 6 }}>{t("components.inspector.containersOnHost")}</div>
          <ul className="mini-list">
            {children.map((c) => (
              <li key={c.id}>
                <button type="button" onClick={() => inspect(c.id)}>
                  <Pennant status={c.status} size={13} />
                  <span className="mono" style={{ flex: 1, overflow: "hidden", textOverflow: "ellipsis", whiteSpace: "nowrap" }}>{c.name}</span>
                  <span className="sub">{c.value}</span>
                </button>
              </li>
            ))}
          </ul>
        </section>
      )}

      {parent && (
        <section className="insp-sec">
          <div className="sub" style={{ marginBottom: 6 }}>{t("components.inspector.runsOn")}</div>
          <ul className="mini-list">
            <li>
              <button type="button" onClick={() => inspect(parent.id)}>
                <Pennant status={parent.status} size={13} />
                <span style={{ flex: 1 }}>{parent.name}</span>
                <span className="sub">{parent.value}</span>
              </button>
            </li>
          </ul>
        </section>
      )}

      <div className="insp-actions">
        <Link className="btn pri" to={e.href} onClick={() => inspect(null)}>
          {t("components.inspector.openKind", { kind: kindName })}
        </Link>
        {!e.sample && e.kind === "check" && (
          <Link className="btn" to={`/entities/ent_mon_${encodeURIComponent(e.id.replace(/^check:/, ""))}`} onClick={() => inspect(null)}>
            {t("components.inspector.entityChanges")}
          </Link>
        )}
        {editable && (active ? <Link className="btn" to="/alerts?view=silences">{t("components.inspector.manageSilence")}</Link> :
          <button type="button" className="btn" disabled={silence.isPending || silences.isLoading}
            onClick={() => silence.mutate({
              name: e.name.slice(0, 120), durationMinutes: 60, matchers: { monitor },
            }, {
              onSuccess: () => toast(t("components.inspector.silenced"), { tone: "up" }),
              onError: (err) => toast(err.message, { tone: "down" }),
            })}>
            <IconBellOff size={15} />{t("components.inspector.silenceHour")}
          </button>)}
        <button
          type="button"
          className="btn ghost"
          onClick={async () => {
            try {
              await navigator.clipboard.writeText(new URL(e.href, location.origin).href);
              toast(t("components.inspector.linkCopied"));
            } catch {
              toast(t("components.inspector.copyFailed"), { tone: "down" });
            }
          }}
        >
          <IconLink size={15} />
          {t("components.inspector.copyLink")}
        </button>
      </div>
    </div>
  );
}

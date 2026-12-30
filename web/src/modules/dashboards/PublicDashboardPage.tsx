import { IconDeviceTv } from "@tabler/icons-react";
import { useEffect, useState } from "react";
import { useParams, useSearchParams } from "react-router";

import type { Dashboard, Panel } from "@/api/hooks";
import { Seg } from "@/components/pennant/kit";
import { DASHBOARD_RANGES, alignSeries, formatUnit, parsePromRange, promDuration, type DashboardRange } from "@/lib/dashboard-helpers";
import { useTranslate } from "@/lib/i18n";
import { sanitizeText } from "@/lib/issues-helpers";
import { PanelVisual, emptyPanelState, type PanelDataState } from "./panel-visual";

type PublicPanelData = { panelId: string; payload?: unknown; error?: string };
type PublicDataResponse = {
  dashboard: Dashboard;
  variables: Record<string, string>;
  range: string;
  stepSeconds: number;
  start: number;
  end: number;
  panels: PublicPanelData[];
};

export function PublicDashboardPage() {
  const { t, lang } = useTranslate();
  const locale = lang === "cs" ? "cs-CZ" : "en-US";
  const { token = "" } = useParams();
  const [params, setParams] = useSearchParams();
  const rangeParam = params.get("range");
  const range: DashboardRange = DASHBOARD_RANGES.includes(rangeParam as DashboardRange) ? (rangeParam as DashboardRange) : "6h";
  const [data, setData] = useState<PublicDataResponse | null>(null);
  const [error, setError] = useState("");
  const [updatedAt, setUpdatedAt] = useState<number | null>(null);
  const [loading, setLoading] = useState(true);

  useEffect(() => {
    let cancelled = false;
    let timer: ReturnType<typeof setInterval> | null = null;
    const load = async () => {
      try {
        const res = await fetch(`/api/v1/share/dashboards/${encodeURIComponent(token)}/data?range=${range}`, { credentials: "omit", cache: "no-store" });
        if (res.status === 404) {
          if (!cancelled) {
            setError(t("dashboard.shareInvalid"));
            setLoading(false);
          }
          if (timer) clearInterval(timer);
          return;
        }
        if (!res.ok) throw new Error(`HTTP ${res.status}`);
        const body = (await res.json()) as PublicDataResponse;
        if (!cancelled) {
          setData(body);
          setError("");
          setUpdatedAt(Date.now());
          setLoading(false);
        }
      } catch (err) {
        if (!cancelled) {
          setError(err instanceof Error ? err.message : t("dashboard.loadSharedError"));
          setLoading(false);
        }
      }
    };
    void load();
    timer = setInterval(load, 15_000);
    return () => {
      cancelled = true;
      if (timer) clearInterval(timer);
    };
  }, [token, range]);

  if (loading && !data) {
    return (
      <main className="tv-page">
        <div className="tv-head"><h1>{t("dashboard.sharedDashboard")}</h1></div>
        <p className="sub" role="status">{t("dashboard.loadingDashboard")}</p>
      </main>
    );
  }
  if (error && !data) {
    return (
      <main className="tv-page">
        <div className="tv-head"><h1>{t("dashboard.sharedDashboard")}</h1></div>
        <div role="alert" className="callout down">{error}</div>
      </main>
    );
  }
  if (!data) return null;

  const panelMap = new Map(data.panels.map((p) => [p.panelId, p]));
  const panelsSorted = [...data.dashboard.panels].sort((a, b) => a.y - b.y || a.x - b.x);
  const stateFor = (panel: Panel): PanelDataState => {
    if (panel.kind === "text" || panel.kind === "note" || panel.kind === "section") return emptyPanelState(panel, locale);
    const item = panelMap.get(panel.id);
    if (!item) return { ...emptyPanelState(panel, locale), error: t("dashboard.noDataForPanel") };
    if (item.error) return { ...emptyPanelState(panel, locale), error: item.error };
    const parsed = parsePromRange(item.payload);
    const aligned = alignSeries(parsed, data.start, data.end, data.stepSeconds);
    return {
      loading: false,
      error: "",
      series: parsed,
      values: aligned.values,
      t0Min: aligned.t0Min,
      stepMin: aligned.stepMin,
      unitFn: formatUnit(panel.unit, locale),
      empty: parsed.length === 0 || aligned.values.every((v) => !v.some((x) => Number.isFinite(x))),
    };
  };

  return (
    <main className="tv-page">
      <div className="tv-head">
        <IconDeviceTv size={20} />
        <h1>{sanitizeText(data.dashboard.name, 120)}</h1>
        <span className="sub">{data.variables ? Object.entries(data.variables).map(([k, v]) => `${k}=${v}`).join(", ") : ""}</span>
        <span className="grow" />
        <Seg
          size="sm"
          label={t("dashboard.tvRange")}
          value={range}
          onChange={(v) => setParams((prev) => {
            const next = new URLSearchParams(prev);
            next.set("range", v);
            return next;
          }, { replace: true })}
          items={DASHBOARD_RANGES.map((r) => ({ value: r, label: r }))}
        />
        {updatedAt && <span className="sub">{t("dashboard.updatedAt", { time: new Date(updatedAt).toLocaleTimeString() })}</span>}
      </div>
      {error && <div role="alert" className="callout down">{error}</div>}
      {panelsSorted.length === 0 ? (
        <div className="card"><p className="empty-line">{t("dashboard.noPanels")}</p></div>
      ) : (
        <div className="board-grid">
          {panelsSorted.map((panel) => {
            const style = panel.kind === "section"
              ? { gridColumn: `${panel.x + 1} / span ${panel.w}`, gridRow: `${panel.y + 1} / span ${Math.min(panel.h, 2)}` }
              : { gridColumn: `${panel.x + 1} / span ${panel.w}`, gridRow: `${panel.y + 1} / span ${panel.h}` };
            if (panel.kind === "section") {
              return (
                <div key={panel.id} className="board-panel section-panel" style={style}>
                  <h3>{sanitizeText(panel.title, 200)}</h3>
                </div>
              );
            }
            return (
              <div key={panel.id} className="board-panel" style={style}>
                <div className="panel-card">
                  <div className="panel-card-head">
                    <h3 className="panel-card-title">{sanitizeText(panel.title, 200)}</h3>
                  </div>
                  <div className="panel-card-body">
                    <PanelVisual panel={panel} state={stateFor(panel)} markers={[]} table={false} />
                  </div>
                </div>
              </div>
            );
          })}
        </div>
      )}
      <p className="sub" style={{ margin: 0 }}>
        {t("dashboard.tvFoot", { step: promDuration(data.stepSeconds) })}
      </p>
    </main>
  );
}

import { IconLayoutGrid, IconPlus } from "@tabler/icons-react";
import { useMemo, useState } from "react";

import { Heatmap, HeatLegend } from "@/components/pennant/Heatmap";
import { Card, Spark, statusColor, type Status } from "@/components/pennant/kit";
import { LayerChart } from "@/components/pennant/LayerChart";
import { SampleNote } from "@/components/pennant/sample";
import { SeriesChart } from "@/components/pennant/SeriesChart";
import { ClockProvider, useApp } from "@/components/pennant/state";
import { changes, lanesFor } from "@/sample/data";
import { byStatus, entities, hostRows, SERIES_T0 } from "@/sample/entities";

const boards = ["Checkout path", "Hosts", "Go runtime", "Postgres"];
const pct = (v: number) => (Number.isNaN(v) ? "no data" : `${Math.round(v)}%`);
const ms = (v: number) => (Number.isNaN(v) ? "no data" : v >= 1000 ? `${(v / 1000).toFixed(2)} s` : `${Math.round(v)} ms`);
const DATA = ["var(--d1)", "var(--d2)", "var(--d3)", "var(--d4)"];

type Stat = { label: string; value: string; was: string; status: Status; values: number[] };

/** Dashboards: boards of panels over any signal. One board shown; boards are edited here and nowhere else. */
export function DashboardsPage() {
  const app = useApp();
  const [board, setBoard] = useState(boards[0]!);
  const [focus, setFocus] = useState<string | null>(null);
  const { lanes, t0, step } = useMemo(() => lanesFor(app.range), [app.range]);
  const svc = entities.filter((e) => e.kind === "service");
  const lit = svc.filter((e) => e.status !== "up").slice(0, 4);
  const stats: Stat[] = [
    { label: "Checkout requests", value: "412/min", was: "640/min at 13:30", status: "warn", values: lanes[4]?.values ?? [] },
    { label: "Checkout p95", value: "1.92 s", was: "380 ms before 14:01", status: "down", values: lanes[2]?.values ?? [] },
    { label: "Error rate", value: "4.8%", was: "0.2% before 14:01", status: "down", values: lanes[3]?.values ?? [] },
    { label: "Orders paid", value: "384", was: "1,120 expected today", status: "warn", values: lanes[0]?.values.map((v) => -v) ?? [] },
  ];
  const markers = changes.filter((c) => c.kind === "deploy" || c.kind === "flag").map((c) => ({ min: c.min, label: c.label }));
  const rows = [...hostRows].sort(byStatus).slice(0, 10);

  return (
    <div className="page">
      <SampleNote module="metrics" />
      <div className="ph">
        <div>
          <h1>Dashboards</h1>
          <p>Boards of panels over metrics, logs, traces and checks. They follow the time range above and share one clock: hover any panel and the others follow.</p>
        </div>
        <span className="grow" />
        <button type="button" className="btn" disabled title="Board editing arrives with roadmap v1.5">
          <IconPlus size={15} />
          New board
        </button>
      </div>

      <div className="tabs" role="tablist" aria-label="Boards">
        {boards.map((b) => (
          <button key={b} type="button" role="tab" aria-selected={board === b} className="tab" onClick={() => setBoard(b)}>
            <IconLayoutGrid size={14} />
            {b}
          </button>
        ))}
      </div>

      {board !== boards[0] ? (
        <Card>
          <p className="sub" style={{ margin: 0 }}>
            {board} is one of the built-in boards that ship with the Metrics module (roadmap v1.2 and v1.5). Only the Checkout path board has sample panels in this preview.
          </p>
        </Card>
      ) : (
        <ClockProvider>
          <div className="kpis">
            {stats.map((s) => (
              <div key={s.label} className="card kpi">
                <div className="sub">{s.label}</div>
                <div className="kpi-v" style={{ color: s.status === "up" ? undefined : statusColor[s.status] }}>{s.value}</div>
                <Spark values={s.values} w={220} h={34} fill color={s.status === "up" ? "var(--green)" : statusColor[s.status]} />
                <div className="sub">{s.was}</div>
              </div>
            ))}
          </div>
          <Card title="Every layer of the checkout path" pad={false}>
            <LayerChart lanes={lanes} t0={t0} step={step} incidentAt={14 * 60 + 2} markers={markers} status="warn" laneH={62} />
          </Card>
          <div className="grid2 even">
            <Card title="p95 by service">
              <SeriesChart
                series={svc.map((e) => ({ id: e.id, name: e.name, values: e.series, color: lit.includes(e) ? DATA[lit.indexOf(e)] : undefined }))}
                t0={SERIES_T0}
                step={5}
                unit={ms}
                h={200}
                focus={focus}
                onFocus={setFocus}
                onPick={app.inspect}
                shadeFrom={14 * 60 + 2}
              />
            </Card>
            <Card title="IO wait, busiest hosts" action={<HeatLegend max={40} unit={pct} />}>
              <Heatmap rows={rows.map((h) => ({ id: h.id, name: h.name, sub: h.role, status: h.status, values: h.m.io, now: pct(h.m.io[h.m.io.length - 1]!) }))} t0={SERIES_T0} step={5} max={40} unit={pct} metric="IO wait" onRow={app.inspect} />
            </Card>
          </div>
        </ClockProvider>
      )}
    </div>
  );
}

import { IconBrandDocker, IconCopy, IconLayoutGrid, IconLayoutList, IconPlus, IconTable } from "@tabler/icons-react";
import { SampleNote } from "@/components/pennant/sample";
import { useMemo, useState } from "react";
import { SERIES_T0, byStatus, count, entities, hostRows, type HostRow } from "@/sample/entities";
import { useApp } from "@/components/pennant/state";
import { HeatLegend, Heatmap } from "@/components/pennant/Heatmap";
import { Card, Meter, Pennant, Seg, Spark, StatusPill, statusColor } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";
import { SortTh, useSort } from "@/components/pennant/sort";

type Metric = "cpu" | "mem" | "io";
const metrics: Record<Metric, { label: string; long: string; max: number }> = {
  cpu: { label: "CPU", long: "CPU used", max: 100 },
  mem: { label: "Memory", long: "Memory used", max: 100 },
  io: { label: "IO wait", long: "Time waiting on disk", max: 40 },
};
const pct = (v: number) => (Number.isNaN(v) ? "-" : `${Math.round(v)}%`);
const tone = (v: number, warnAt = 75) => (v >= warnAt + 10 ? "var(--red)" : v >= warnAt ? "var(--amber)" : "var(--text-3)");
const ctrCount = (h: string) => entities.filter((e) => e.parent === `host:${h}`).length;

const CMD = `docker run -d --name crowsnest-agent \\
  -v /var/run/docker.sock:/var/run/docker.sock:ro \\
  -e CROWSNEST_SERVER=https://watch.kestrel.shop \\
  -e CROWSNEST_AGENT_TOKEN=cnag_7Hq2... \\
  ghcr.io/dvorinka/crowsnest agent`;

export function HostsPage() {
  const { inspect, toast } = useApp();
  const [view, setView] = useState<"heat" | "table" | "cards">("heat");
  const [metric, setMetric] = useState<Metric>("io");
  const [adding, setAdding] = useState(false);
  const c = count("host");
  const rows = useMemo(() => [...hostRows].sort(byStatus), []);
  const m = metrics[metric];

  const copy = () => {
    navigator.clipboard?.writeText(CMD).catch(() => {});
    toast("Command copied. The host shows up here a few seconds after it runs.");
  };

  return (
    <div className="page">
      <SampleNote module="hosts" />
      <div className="ph">
        <div>
          <h1>Hosts</h1>
          <p>
            {c.total} hosts report through the agent. db-1 is down and {c.warn} more are degraded because they wait on it. build-2 is off for the weekend.
          </p>
        </div>
        <span className="grow" />
        <Seg
          label="View"
          items={[
            { value: "heat", label: <><IconLayoutList size={14} />Heatmap</> },
            { value: "table", label: <><IconTable size={14} />Table</> },
            { value: "cards", label: <><IconLayoutGrid size={14} />Cards</> },
          ]}
          value={view}
          onChange={setView}
        />
        <button type="button" className="btn pri" onClick={() => setAdding(true)}>
          <IconPlus size={15} />
          Add host
        </button>
      </div>

      {view === "heat" && (
        <Card
          title={`${m.long}, last 6 hours`}
          action={
            <>
              <HeatLegend max={m.max} unit={pct} />
              <Seg size="sm" label="Metric" items={(Object.keys(metrics) as Metric[]).map((k) => ({ value: k, label: metrics[k].label }))} value={metric} onChange={setMetric} />
            </>
          }
        >
          <p className="sub" style={{ margin: "-4px 0 12px" }}>One row per host, one cell per 5 minutes. Brighter is busier. Hover or focus a cell to read it; click a row or press Enter for details.</p>
          <Heatmap
            rows={rows.map((h) => ({ id: h.id, name: h.name, sub: h.role, status: h.status, values: h.m[metric], now: pct(h.m[metric][h.m[metric].length - 1]!) }))}
            t0={SERIES_T0}
            step={5}
            max={m.max}
            unit={pct}
            metric={m.long}
            onRow={inspect}
          />
        </Card>
      )}

      {view === "table" && <HostTable rows={rows} onOpen={inspect} />}

      {view === "cards" && (
        <div className="host-cards">
          {rows.map((h) => (
            <HostCard key={h.id} h={h} onOpen={() => inspect(h.id)} />
          ))}
        </div>
      )}

      <Containers onOpen={inspect} />

      <Modal open={adding} onClose={() => setAdding(false)} label="Add a host" className="add-host">
        <div style={{ padding: 22 }}>
          <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>Add a host</h2>
          <p className="dim" style={{ margin: "0 0 14px" }}>Run this on the host. The agent dials out, so no port needs to be open.</p>
          <div className="code">
            <pre className="mono" role="region" aria-label="Host installation command" tabIndex={0}>{CMD}</pre>
            <button type="button" className="icon-btn" aria-label="Copy command" onClick={copy}>
              <IconCopy size={15} />
            </button>
          </div>
          <p className="sub" style={{ margin: "12px 0 0" }}>Already running beszel agents? They can report here without a reinstall.</p>
          <div style={{ display: "flex", justifyContent: "flex-end", gap: 8, marginTop: 18 }}>
            <button type="button" className="btn ghost" onClick={() => setAdding(false)}>
              Close
            </button>
            <button
              type="button"
              className="btn pri"
              onClick={() => {
                copy();
                setAdding(false);
              }}
            >
              <IconCopy size={15} />
              Copy and close
            </button>
          </div>
        </div>
      </Modal>
    </div>
  );
}

function HostTable({ rows, onOpen }: { rows: HostRow[]; onOpen: (id: string) => void }) {
  const rank = { down: 0, warn: 1, off: 2, up: 3 };
  const { sorted, sort, toggle } = useSort(rows, { key: "status", dir: 1 }, (h, k) => (k === "status" ? rank[h.status] : k === "name" ? h.name : k === "ctr" ? ctrCount(h.name) : (h[k as "cpu" | "mem" | "disk" | "io"] as number)));
  return (
    <Card pad={false}>
      <div className="tw">
        <table className="t">
          <thead>
            <tr>
              <SortTh k="name" sort={sort} toggle={toggle} first={1} style={{ width: "28%" }}>Host</SortTh>
              <SortTh k="status" sort={sort} toggle={toggle} first={1}>Status</SortTh>
              <SortTh k="cpu" sort={sort} toggle={toggle}>CPU</SortTh>
              <SortTh k="mem" sort={sort} toggle={toggle}>Memory</SortTh>
              <SortTh k="disk" sort={sort} toggle={toggle}>Disk</SortTh>
              <SortTh k="io" sort={sort} toggle={toggle} className="r">IO wait</SortTh>
              <SortTh k="ctr" sort={sort} toggle={toggle} className="r hide-sm">Containers</SortTh>
            </tr>
          </thead>
          <tbody>
            {sorted.map((h) => (
              <tr key={h.id} className="click" onClick={() => onOpen(h.id)}>
                <th scope="row">
                  <button type="button" className="cell-btn" onClick={(e) => { e.stopPropagation(); onOpen(h.id); }}>
                    <b>{h.name}</b>
                    <span className="sub">{h.role}. {h.os}, {h.cores} cores</span>
                  </button>
                </th>
                <td><StatusPill status={h.status} /></td>
                {(["cpu", "mem", "disk"] as const).map((k) => (
                  <td key={k}>
                    <span className="meter-cell">
                      <Meter value={Number.isNaN(h[k]) ? 0 : h[k]} color={tone(h[k])} />
                      <span>{pct(h[k])}</span>
                    </span>
                  </td>
                ))}
                <td className="r" style={{ fontWeight: 550, color: h.io >= 20 ? "var(--red)" : undefined }}>{pct(h.io)}</td>
                <td className="r hide-sm">{ctrCount(h.name)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
    </Card>
  );
}

function HostCard({ h, onOpen }: { h: HostRow; onOpen: () => void }) {
  const bad = h.status === "down" || h.status === "warn";
  return (
    <button type="button" className="card host-card" data-status={h.status} onClick={onOpen}>
      <span className="host-card-h">
        <Pennant status={h.status} size={16} />
        <b>{h.name}</b>
        <span className="sub" style={{ marginLeft: "auto" }}>{h.status === "off" ? "off" : `up ${h.up}`}</span>
      </span>
      <span className="sub" style={{ display: "block", marginTop: 2 }}>{h.role}</span>
      <span className="host-meters">
        {(
          [
            ["CPU", h.cpu, 75],
            ["Memory", h.mem, 75],
            ["Disk", h.disk, 75],
            ["IO wait", h.io, 15],
          ] as const
        ).map(([k, v, at]) => (
          <span key={k} className="hm-row">
            <span className="sub">{k}</span>
            <Meter value={Number.isNaN(v) ? 0 : k === "IO wait" ? v * 2.5 : v} color={tone(v, at)} />
            <b style={{ color: v >= at ? tone(v, at) : undefined }}>{pct(v)}</b>
          </span>
        ))}
      </span>
      <span className="host-card-f">
        <Spark values={h.m.cpu} w={110} h={20} color={bad ? statusColor[h.status] : "var(--text-3)"} />
        <span className="sub">CPU, 6 h</span>
        <span className="sub" style={{ marginLeft: "auto", display: "inline-flex", alignItems: "center", gap: 5 }}>
          <IconBrandDocker size={14} />
          {ctrCount(h.name)}
        </span>
      </span>
      {h.note && <span className="host-note">{h.note}</span>}
    </button>
  );
}

function Containers({ onOpen }: { onOpen: (id: string) => void }) {
  const [all, setAll] = useState(false);
  const list = useMemo(() => entities.filter((e) => e.kind === "container").map((e) => ({ e, cpu: e.status === "off" ? -1 : e.series[e.series.length - 1]! })), []);
  const { sorted, sort, toggle } = useSort(list, { key: "cpu", dir: -1 }, (r, k) => (k === "name" ? r.e.name : k === "host" ? r.e.parent! : r.cpu));
  const shown = all ? sorted : sorted.slice(0, 8);
  return (
    <Card title="Containers" action={<span className="sub">{list.length} on {hostRows.length} hosts</span>} pad={false}>
      <div className="tw">
        <table className="t">
          <thead>
            <tr>
              <SortTh k="name" sort={sort} toggle={toggle} first={1} className="ctr-col">Container</SortTh>
              <SortTh k="host" sort={sort} toggle={toggle} first={1} className="hide-sm">Host</SortTh>
              <th scope="col">Status</th>
              <th scope="col" className="hide-sm">CPU, 6 h</th>
              <SortTh k="cpu" sort={sort} toggle={toggle} className="r">CPU now</SortTh>
            </tr>
          </thead>
          <tbody>
            {shown.map(({ e, cpu }) => (
              <tr key={e.id} className="click" onClick={() => onOpen(e.id)}>
                <th scope="row">
                  <button type="button" className="cell-btn" onClick={(ev) => { ev.stopPropagation(); onOpen(e.id); }}>
                    <b>{e.name}</b>
                    <span className="sub mono">{e.sub.split(" on ")[0]}</span>
                  </button>
                </th>
                <td className="hide-sm">{e.parent!.slice(5)}</td>
                <td><StatusPill status={e.status} /></td>
                <td className="hide-sm">
                  <Spark values={e.series} w={110} h={20} color={e.status === "down" || e.status === "warn" ? statusColor[e.status] : "var(--text-3)"} />
                </td>
                <td className="r" style={{ fontWeight: 550 }}>{cpu < 0 ? <span className="muted">stopped</span> : pct(cpu)}</td>
              </tr>
            ))}
          </tbody>
        </table>
      </div>
      <button type="button" className="more" onClick={() => setAll((v) => !v)}>
        {all ? "Show the busiest 8" : `Show all ${list.length}`}
      </button>
    </Card>
  );
}

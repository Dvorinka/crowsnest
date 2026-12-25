import { IconDownload, IconFocusCentered, IconLink, IconMinus, IconPlus, IconRoute, IconShare, IconTerminal2, IconX } from "@tabler/icons-react";
import { useMemo, useRef, useState } from "react";
import { Link } from "react-router";

import type { ServiceMapEdge, ServiceMapResponse } from "@/api/hooks";
import { Card, Pennant, Seg, Spark } from "@/components/pennant/kit";
import { NodeIdentityMark } from "@/components/pennant/SpanIdentity";
import { useApp } from "@/components/pennant/state";
import { buildServiceMapLayout, connectedSubgraph, edgeStrokeWidth } from "@/lib/service-map-layout";

function fmtRate(rps: number): string {
  if (rps >= 100) return `${Math.round(rps)}/s`;
  if (rps >= 1) return `${rps.toFixed(1)}/s`;
  if (rps > 0) return `${(rps * 60).toFixed(1)}/m`;
  return "0/s";
}

function fmtDurNs(ns: number): string {
  const ms = ns / 1e6;
  if (ms >= 1000) return `${(ms / 1000).toFixed(2)} s`;
  if (ms >= 1) return `${Math.round(ms)} ms`;
  return `${Math.round(ns / 1000)} us`;
}

function fmtPct(ratio: number): string {
  return `${(ratio * 100).toFixed(ratio > 0 && ratio < 0.01 ? 2 : 1)}%`;
}

function healthStatus(h: string): "up" | "warn" | "down" | "off" {
  if (h === "up" || h === "warn" || h === "down") return h;
  return "off";
}

function healthLabel(h: string): string {
  if (h === "up") return "Healthy";
  if (h === "warn") return "Degraded";
  if (h === "down") return "Failing";
  return "Idle";
}

export function ServiceMap({
  data,
  range,
  focusList,
  hops,
  healthFilter,
  query,
  view,
  onPatch,
}: {
  data: ServiceMapResponse;
  range: "1h" | "6h" | "24h" | "7d";
  focusList: string[];
  hops: 1 | 2;
  healthFilter: "all" | "warn" | "down";
  query: string;
  view: "graph" | "table";
  onPatch: (next: Record<string, string | null>) => void;
}) {
  const { toast } = useApp();
  const svgRef = useRef<SVGSVGElement>(null);
  const [zoom, setZoom] = useState(1);
  const [pan, setPan] = useState({ x: 0, y: 0 });
  const dragRef = useRef<{ x: number; y: number; px: number; py: number } | null>(null);
  const [hoverId, setHoverId] = useState<string | null>(null);
  const [selectedId, setSelectedId] = useState<string | null>(null);

  const visibleNodes = useMemo(() => {
    const needle = query.trim().toLowerCase();
    return data.nodes.filter((n) => {
      if (healthFilter === "warn" && n.health !== "warn" && n.health !== "down") return false;
      if (healthFilter === "down" && n.health !== "down") return false;
      if (needle && !n.name.toLowerCase().includes(needle) && !(n.system ?? "").toLowerCase().includes(needle) && !(n.language ?? "").toLowerCase().includes(needle)) return false;
      return true;
    });
  }, [data.nodes, healthFilter, query]);

  const visibleNodeIds = useMemo(() => new Set(visibleNodes.map((n) => n.id)), [visibleNodes]);
  const visibleEdges = useMemo(
    () => data.edges.filter((e) => visibleNodeIds.has(e.source) && visibleNodeIds.has(e.target)),
    [data.edges, visibleNodeIds],
  );

  const layout = useMemo(() => buildServiceMapLayout(visibleNodes, visibleEdges), [visibleNodes, visibleEdges]);
  const activeId = hoverId ?? selectedId;
  const lit = useMemo(() => (activeId ? connectedSubgraph(activeId, visibleEdges) : null), [activeId, visibleEdges]);
  const selectedNode = useMemo(() => visibleNodes.find((n) => n.id === selectedId) ?? null, [visibleNodes, selectedId]);

  const toggleFocus = (id: string) => {
    const set = new Set(focusList);
    if (set.has(id)) set.delete(id);
    else set.add(id);
    onPatch({ focus: set.size > 0 ? [...set].join(",") : null });
  };

  const shareLink = async () => {
    try {
      await navigator.clipboard.writeText(location.href);
      toast("Service map link copied", { tone: "up" });
    } catch {
      toast("Could not copy link", { tone: "down" });
    }
  };

  const exportJSON = () => {
    const payload = {
      range: data.range,
      sample: data.sample,
      truncated: data.truncated,
      filters: { focus: focusList, hops, health: healthFilter, query },
      nodes: visibleNodes,
      edges: visibleEdges,
    };
    const blob = new Blob([JSON.stringify(payload, null, 2)], { type: "application/json" });
    const url = URL.createObjectURL(blob);
    const a = document.createElement("a");
    a.href = url;
    a.download = `service-map-${range}.json`;
    a.click();
    URL.revokeObjectURL(url);
    toast("Exported visible service map JSON", { tone: "up" });
  };

  const exportPNG = () => {
    const styles = getComputedStyle(document.documentElement);
    const tok = (name: string) => styles.getPropertyValue(name).trim() || "currentColor";
    const scale = 2;
    const w = Math.max(720, layout.width);
    const h = Math.max(240, layout.height);
    const canvas = document.createElement("canvas");
    canvas.width = w * scale;
    canvas.height = h * scale;
    const ctx = canvas.getContext("2d");
    if (!ctx) return;
    ctx.scale(scale, scale);
    ctx.fillStyle = tok("--bg");
    ctx.fillRect(0, 0, w, h);

    // Draw edges using live theme tokens.
    for (const e of visibleEdges) {
      const s = layout.positions.get(e.source);
      const t = layout.positions.get(e.target);
      if (!s || !t) continue;
      const x1 = s.x + s.w;
      const y1 = s.y + s.h / 2;
      const x2 = t.x;
      const y2 = t.y + t.h / 2;
      const cx = (x1 + x2) / 2;
      ctx.beginPath();
      ctx.moveTo(x1, y1);
      ctx.bezierCurveTo(cx, y1, cx, y2, x2, y2);
      ctx.lineWidth = edgeStrokeWidth(e.callCount);
      ctx.strokeStyle = e.errorRate > 0.05 ? tok("--red") : e.errorRate > 0.01 ? tok("--amber") : tok("--line-3");
      ctx.stroke();
    }

    // Draw nodes.
    for (const p of layout.nodes) {
      const n = p.node;
      ctx.fillStyle = tok("--raise-2");
      ctx.strokeStyle = n.health === "down" ? tok("--red") : n.health === "warn" ? tok("--amber") : tok("--line-2");
      ctx.lineWidth = 1.5;
      ctx.beginPath();
      ctx.roundRect(p.x, p.y, p.w, p.h, 8);
      ctx.fill();
      ctx.stroke();

      ctx.fillStyle = tok("--text");
      ctx.font = "600 13px sans-serif";
      ctx.fillText(n.name.slice(0, 22), p.x + 12, p.y + 26);

      ctx.fillStyle = tok("--text-3");
      ctx.font = "11px monospace";
      ctx.fillText(`${fmtRate(n.throughput)}  ${fmtPct(n.errorRate)} err`, p.x + 12, p.y + 48);
      ctx.fillText(`p95 ${fmtDurNs(n.p95)}  ${healthLabel(n.health)}`, p.x + 12, p.y + 66);
    }

    canvas.toBlob((blob) => {
      if (!blob) return;
      const url = URL.createObjectURL(blob);
      const a = document.createElement("a");
      a.href = url;
      a.download = `service-map-${range}.png`;
      a.click();
      URL.revokeObjectURL(url);
      toast("Exported service map PNG", { tone: "up" });
    });
  };

  const incoming = selectedNode ? visibleEdges.filter((e) => e.target === selectedNode.id) : [];
  const outgoing = selectedNode ? visibleEdges.filter((e) => e.source === selectedNode.id) : [];

  return (
    <div className="stack" style={{ gap: 14 }}>
      <Card
        title="Service map"
        sub={`Nodes and dependency totals cover ${range} (span_metrics_1m / dependency_metrics_1m). Service-to-service edges are sampled from the newest ${data.sample.spanCount.toLocaleString("en-US")} of ${data.sample.maxSpans.toLocaleString("en-US")} spans${data.sample.truncated ? " (truncated)" : ""}.`}
        action={
          <div className="flex flex-wrap items-center gap-2">
            <Seg
              size="sm"
              label="Range"
              items={[
                { value: "1h", label: "1h" },
                { value: "6h", label: "6h" },
                { value: "24h", label: "24h" },
                { value: "7d", label: "7d" },
              ]}
              value={range}
              onChange={(v) => onPatch({ range: v })}
            />
            <Seg
              size="sm"
              label="Health filter"
              items={[
                { value: "all", label: "All" },
                { value: "warn", label: "Degraded+" },
                { value: "down", label: "Failing" },
              ]}
              value={healthFilter}
              onChange={(v) => onPatch({ health: v === "all" ? null : v })}
            />
            <Seg
              size="sm"
              label="Map view"
              items={[
                { value: "graph", label: "Graph" },
                { value: "table", label: "Table" },
              ]}
              value={view}
              onChange={(v) => onPatch({ view: v === "graph" ? null : v })}
            />
            <button type="button" className="btn sm" onClick={() => void shareLink()}><IconShare size={14} /> Share</button>
            <button type="button" className="btn sm" onClick={exportJSON}><IconDownload size={14} /> JSON</button>
            <button type="button" className="btn sm" onClick={exportPNG}>PNG</button>
          </div>
        }
        pad={false}
      >
        <div className="toolbar" style={{ flexWrap: "wrap", gap: 8 }}>
          <input
            className="smap-filter"
            value={query}
            onChange={(e) => onPatch({ q: e.target.value || null })}
            placeholder="Filter nodes by name, system or language"
            aria-label="Filter service map nodes"
          />
          {focusList.length > 0 && (
            <>
              <Seg
                size="sm"
                label="Hops"
                items={[
                  { value: "1", label: "1 hop" },
                  { value: "2", label: "2 hops" },
                ]}
                value={String(hops) as "1" | "2"}
                onChange={(v) => onPatch({ hops: v })}
              />
              {focusList.map((f) => (
                <span key={f} className="chip">
                  {f}
                  <button type="button" aria-label={`Remove focus ${f}`} onClick={() => toggleFocus(f)}><IconX size={12} /></button>
                </span>
              ))}
              <button type="button" className="btn sm ghost" onClick={() => onPatch({ focus: null })}>Clear focus</button>
            </>
          )}
          <span className="grow" />
          {data.sample.truncated && <span className="pill warn">Sample truncated</span>}
          {view === "graph" && (
            <div className="flex items-center gap-1">
              <button type="button" className="icon-btn" aria-label="Zoom out" onClick={() => setZoom((z) => Math.max(0.4, z - 0.15))}><IconMinus size={14} /></button>
              <button type="button" className="icon-btn" aria-label="Reset view" onClick={() => { setZoom(1); setPan({ x: 0, y: 0 }); }}><IconFocusCentered size={14} /></button>
              <button type="button" className="icon-btn" aria-label="Zoom in" onClick={() => setZoom((z) => Math.min(2.2, z + 0.15))}><IconPlus size={14} /></button>
            </div>
          )}
        </div>

        {visibleNodes.length === 0 ? (
          <p className="empty-line">No services or dependencies match these filters in the selected range.</p>
        ) : view === "table" ? (
          <div className="stack" style={{ gap: 12, padding: 16 }}>
            <div className="tw">
              <table className="t">
                <thead>
                  <tr>
                    <th scope="col">Node</th>
                    <th scope="col">Type</th>
                    <th scope="col">Health</th>
                    <th scope="col" className="r">Rate</th>
                    <th scope="col" className="r">Errors</th>
                    <th scope="col" className="r">p95</th>
                    <th scope="col" className="r">Action</th>
                  </tr>
                </thead>
                <tbody>
                  {visibleNodes.map((n) => (
                    <tr key={n.id} className="click" onClick={() => setSelectedId(n.id)}>
                      <th scope="row">
                        <span className="cellx" style={{ gap: 8 }}>
                          <NodeIdentityMark node={n} size={18} />
                          <span>
                            <b>{n.name}</b>
                            {(n.system || n.language) && <span className="sub">{n.system ?? n.language}</span>}
                          </span>
                        </span>
                      </th>
                      <td>{n.type}</td>
                      <td>
                        <span className={n.health === "down" ? "pill down" : n.health === "warn" ? "pill warn" : n.health === "up" ? "pill up" : "pill"}>
                          <Pennant status={healthStatus(n.health)} size={11} /> {healthLabel(n.health)}
                        </span>
                      </td>
                      <td className="r mono tabular-nums">{fmtRate(n.throughput)}</td>
                      <td className="r mono tabular-nums">{fmtPct(n.errorRate)}</td>
                      <td className="r mono tabular-nums">{fmtDurNs(n.p95)}</td>
                      <td className="r">
                        <button type="button" className="btn sm ghost" onClick={(e) => { e.stopPropagation(); toggleFocus(n.id); }}>
                          {focusList.includes(n.id) ? "Unfocus" : "Focus"}
                        </button>
                      </td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
            <div className="tw">
              <table className="t">
                <thead>
                  <tr>
                    <th scope="col">Source</th>
                    <th scope="col">Target</th>
                    <th scope="col" className="r">Calls</th>
                    <th scope="col" className="r">Error rate</th>
                    <th scope="col" className="r">Mean latency</th>
                    <th scope="col" className="r">Authority</th>
                  </tr>
                </thead>
                <tbody>
                  {visibleEdges.map((e: ServiceMapEdge) => (
                    <tr key={`${e.source}->${e.target}`}>
                      <th scope="row" className="mono">{e.source}</th>
                      <td className="mono">{e.target}</td>
                      <td className="r tabular-nums">{e.callCount.toLocaleString("en-US")}</td>
                      <td className="r tabular-nums">{fmtPct(e.errorRate)}</td>
                      <td className="r mono tabular-nums">{fmtDurNs(e.meanDuration)}</td>
                      <td className="r"><span className="pill">{e.sampled ? (e.inferred ? "Sampled (inferred)" : "Sampled") : "Whole range"}</span></td>
                    </tr>
                  ))}
                </tbody>
              </table>
            </div>
          </div>
        ) : (
          <div
            className="smap-wrap"
            style={{ overflow: "hidden", cursor: "grab", userSelect: "none", touchAction: "none" }}
            onPointerDown={(e) => {
              if ((e.target as HTMLElement).closest(".smap-node")) return;
              dragRef.current = { x: e.clientX, y: e.clientY, px: pan.x, py: pan.y };
            }}
            onPointerMove={(e) => {
              if (!dragRef.current) return;
              setPan({ x: dragRef.current.px + (e.clientX - dragRef.current.x), y: dragRef.current.py + (e.clientY - dragRef.current.y) });
            }}
            onPointerUp={() => { dragRef.current = null; }}
            onPointerLeave={() => { dragRef.current = null; }}
          >
            <svg
              ref={svgRef}
              className="smap"
              viewBox={`0 0 ${layout.width} ${layout.height}`}
              role="region"
              aria-label="Interactive service dependency map"
              style={{ transform: `translate(${pan.x}px, ${pan.y}px) scale(${zoom})`, transformOrigin: "0 0" }}
            >
              {visibleEdges.map((e) => {
                const s = layout.positions.get(e.source);
                const t = layout.positions.get(e.target);
                if (!s || !t) return null;
                const x1 = s.x + s.w;
                const y1 = s.y + s.h / 2;
                const x2 = t.x;
                const y2 = t.y + t.h / 2;
                const cx = (x1 + x2) / 2;
                const mx = (x1 + x2) / 2;
                const my = (y1 + y2) / 2 - 6;
                const dim = lit !== null && !(lit.has(e.source) && lit.has(e.target));
                const hot = e.errorRate > 0.05;
                const warn = !hot && e.errorRate > 0.01;
                return (
                  <g key={`${e.source}->${e.target}`} style={{ opacity: dim ? 0.16 : 1 }}>
                    <path
                      className="smap-edge"
                      d={`M${x1} ${y1} C${cx} ${y1} ${cx} ${y2} ${x2} ${y2}`}
                      strokeWidth={edgeStrokeWidth(e.callCount)}
                      data-hot={hot ? "" : undefined}
                      style={warn ? { stroke: "var(--amber)" } : undefined}
                    />
                    <text x={mx} y={my} textAnchor="middle" className="smap-elbl">
                      {e.callCount} ({fmtPct(e.errorRate)})
                    </text>
                  </g>
                );
              })}

              {layout.nodes.map((p) => {
                const n = p.node;
                const dim = lit !== null && !lit.has(n.id);
                const selected = selectedId === n.id;
                const hs = healthStatus(n.health);
                return (
                  <g
                    key={n.id}
                    className="smap-node"
                    role="button"
                    tabIndex={0}
                    aria-label={`${n.name}, ${healthLabel(n.health)}, ${fmtRate(n.throughput)}, ${fmtPct(n.errorRate)} errors, p95 ${fmtDurNs(n.p95)}`}
                    style={{ opacity: dim ? 0.2 : 1 }}
                    onMouseEnter={() => setHoverId(n.id)}
                    onMouseLeave={() => setHoverId(null)}
                    onFocus={() => setHoverId(n.id)}
                    onBlur={() => setHoverId(null)}
                    onClick={() => setSelectedId(n.id)}
                    onKeyDown={(ev) => {
                      if (ev.key === "Enter" || ev.key === " ") {
                        ev.preventDefault();
                        setSelectedId(n.id);
                      }
                    }}
                  >
                    <rect
                      className="smap-box"
                      x={p.x}
                      y={p.y}
                      width={p.w}
                      height={p.h}
                      rx={10}
                      data-s={selected ? undefined : hs === "down" || hs === "warn" ? hs : undefined}
                      style={selected ? { stroke: "var(--green)", strokeWidth: 2 } : undefined}
                    />
                    <foreignObject x={p.x + 10} y={p.y + 8} width={p.w - 20} height={p.h - 16}>
                      <div className="smap-card">
                        <div className="smap-ch">
                          <NodeIdentityMark node={n} size={18} />
                          <span className="smap-name truncate">{n.name}</span>
                          <Pennant status={hs} size={11} />
                        </div>
                        <div className="smap-cm mono">
                          <span>{fmtRate(n.throughput)}</span>
                          <span style={{ color: hs === "down" ? "var(--red)" : hs === "warn" ? "var(--amber)" : undefined }}>{fmtPct(n.errorRate)}</span>
                          <span>p95 {fmtDurNs(n.p95)}</span>
                        </div>
                        <div className="smap-cs">
                          <span className="sub">{n.system ?? n.language ?? n.type}</span>
                          {(n.sparkline?.length ?? 0) > 1 && <Spark values={n.sparkline ?? []} w={56} h={16} color="var(--d1)" />}
                        </div>
                      </div>
                    </foreignObject>
                  </g>
                );
              })}
            </svg>
          </div>
        )}
      </Card>

      {selectedNode && (
        <Card
          title={
            <span className="flex items-center gap-2">
              <NodeIdentityMark node={selectedNode} size={20} />
              <span>{selectedNode.name}</span>
              <span className={selectedNode.health === "down" ? "pill down" : selectedNode.health === "warn" ? "pill warn" : selectedNode.health === "up" ? "pill up" : "pill"}>
                <Pennant status={healthStatus(selectedNode.health)} size={11} /> {healthLabel(selectedNode.health)}
              </span>
            </span>
          }
          action={
            <div className="flex flex-wrap gap-2">
              <button type="button" className="btn sm" onClick={() => toggleFocus(selectedNode.id)}>
                {focusList.includes(selectedNode.id) ? "Remove focus" : "Focus neighborhood"}
              </button>
              <Link className="btn sm" to={`/traces?q=${encodeURIComponent(`service:${selectedNode.name}`)}`}>
                <IconRoute size={14} /> Traces
              </Link>
              <Link className="btn sm" to={`/logs?q=${encodeURIComponent(`service:${selectedNode.name}`)}`}>
                <IconTerminal2 size={14} /> Logs
              </Link>
              {selectedNode.entityId && (
                <Link className="btn sm" to={`/entities/${encodeURIComponent(selectedNode.entityId)}`}>
                  <IconLink size={14} /> Entity
                </Link>
              )}
              <button type="button" className="icon-btn" aria-label="Close inspector" onClick={() => setSelectedId(null)}>
                <IconX size={15} />
              </button>
            </div>
          }
        >
          <div className="kv kv-4" style={{ marginBottom: 14 }}>
            <div className="kv-i"><span className="sub">Requests / calls</span><b className="mono">{selectedNode.requestCount.toLocaleString("en-US")}</b></div>
            <div className="kv-i"><span className="sub">Errors</span><b className="mono">{selectedNode.errorCount.toLocaleString("en-US")} ({fmtPct(selectedNode.errorRate)})</b></div>
            <div className="kv-i"><span className="sub">Throughput</span><b className="mono">{fmtRate(selectedNode.throughput)}</b></div>
            <div className="kv-i"><span className="sub">p95 latency</span><b className="mono">{fmtDurNs(selectedNode.p95)}</b></div>
          </div>
          <div className="grid2">
            <div>
              <div className="sub" style={{ marginBottom: 6 }}>Incoming ({incoming.length})</div>
              {incoming.length === 0 ? <p className="sub m-0">No incoming edges in range.</p> : (
                <ul className="rows">
                  {incoming.map((e) => (
                    <li key={e.source} className="row" style={{ cursor: "default" }}>
                      <span className="mono">{e.source}</span>
                      <span className="sub mono">{e.callCount} calls, {fmtPct(e.errorRate)} err</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
            <div>
              <div className="sub" style={{ marginBottom: 6 }}>Outgoing ({outgoing.length})</div>
              {outgoing.length === 0 ? <p className="sub m-0">No outgoing edges in range.</p> : (
                <ul className="rows">
                  {outgoing.map((e) => (
                    <li key={e.target} className="row" style={{ cursor: "default" }}>
                      <span className="mono">{e.target}</span>
                      <span className="sub mono">{e.callCount} calls, {fmtPct(e.errorRate)} err</span>
                    </li>
                  ))}
                </ul>
              )}
            </div>
          </div>
        </Card>
      )}
    </div>
  );
}

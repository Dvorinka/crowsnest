import { IconActivityHeartbeat, IconBug, IconRoute, IconTerminal2 } from "@tabler/icons-react";
import { useState } from "react";
import { Link } from "react-router";

import { Card, Pennant, Spark, StatusPill, statusColor, type Status } from "@/components/pennant/kit";
import { SampleNote } from "@/components/pennant/sample";
import { SortTh, useSort } from "@/components/pennant/sort";
import { useApp } from "@/components/pennant/state";
import { services } from "@/sample/data";
import { byId } from "@/sample/entities";

const owner: Record<string, string> = { api: "Platform", storefront: "Web", payments: "Payments", search: "Platform", worker: "Platform", auth: "Accounts" };
const signals: Record<string, { checks: number; issues: number }> = { api: { checks: 6, issues: 2 }, storefront: { checks: 9, issues: 2 }, payments: { checks: 3, issues: 1 }, search: { checks: 2, issues: 0 }, worker: { checks: 1, issues: 1 }, auth: { checks: 2, issues: 0 } };

type Node = { id: string; label: string; sub: string; x: number; y: number; status: Status; ref?: string };
const db1 = byId.get("host:db-1");
const nodes: Node[] = [
  { id: "web", label: "Customers", sub: "42 checks", x: 70, y: 150, status: "warn" },
  { id: "storefront", label: "storefront", sub: "840 ms", x: 260, y: 150, status: "warn", ref: "service:storefront" },
  { id: "auth", label: "auth", sub: "64 ms", x: 460, y: 50, status: "up", ref: "service:auth" },
  { id: "api", label: "api", sub: "1.92 s", x: 460, y: 150, status: "down", ref: "service:api" },
  { id: "search", label: "search", sub: "48 ms", x: 460, y: 250, status: "up", ref: "service:search" },
  { id: "payments", label: "payments", sub: "610 ms", x: 660, y: 90, status: "warn", ref: "service:payments" },
  { id: "worker", label: "worker", sub: "1.1 s", x: 660, y: 210, status: "up", ref: "service:worker" },
  { id: "postgres", label: "postgres on db-1", sub: db1?.value ?? "", x: 870, y: 150, status: db1?.status ?? "down", ref: "host:db-1" },
];
const edges: [string, string, number, boolean?][] = [
  ["web", "storefront", 3],
  ["storefront", "auth", 1.4],
  ["storefront", "api", 3, true],
  ["storefront", "search", 1.6],
  ["api", "payments", 1.6],
  ["api", "postgres", 2.6, true],
  ["payments", "postgres", 1.2],
  ["worker", "postgres", 1.2],
  ["api", "worker", 1],
];

/** Services: what you run, who owns it and what it depends on. It owns no data; every signal links here. */
export function ServicesPage() {
  const app = useApp();
  const [hover, setHover] = useState<string | null>(null);
  const rows = services.map((s) => ({ ...s, owner: owner[s.name] ?? "-", ...signals[s.name]! }));
  const { sorted, sort, toggle } = useSort(rows, { key: "status", dir: 1 }, (r, k) =>
    k === "status" ? ({ down: 0, warn: 1, off: 2, up: 3 } as const)[r.status] : k === "p95" ? parseFloat(r.p95) * (r.p95.endsWith(" s") ? 1000 : 1) : String(r[k as "name"]),
  );
  const pos = Object.fromEntries(nodes.map((n) => [n.id, n]));
  const lit = (id: string) => !hover || hover === id || edges.some(([a, b]) => (a === hover && b === id) || (b === hover && a === id));

  return (
    <div className="page">
      <SampleNote module="traces" />
      <div className="ph">
        <div>
          <h1>Services</h1>
          <p>What you run, who owns it and what it depends on. api and everything that calls it slowed down after 2.14.0; the path that hurts runs from the storefront through api to postgres on db-1.</p>
        </div>
      </div>

      <Card title="How requests flow" action={<span className="sub">Line width is traffic. Red is the slow path. Click a service to open it.</span>}>
        <div className="smap-wrap">
          <svg className="smap" viewBox="0 0 960 300" role="group" aria-label="Service map: storefront calls auth, api and search; api calls payments, worker and postgres">
            {edges.map(([a, b, w, hot]) => {
              const p = pos[a]!;
              const q = pos[b]!;
              const mx = (p.x + q.x) / 2;
              const on = lit(a) && lit(b) && (!hover || hover === a || hover === b);
              return (
                <path
                  key={a + b}
                  d={`M ${p.x + 54} ${p.y} C ${mx} ${p.y}, ${mx} ${q.y}, ${q.x - 54} ${q.y}`}
                  className="smap-edge"
                  data-hot={hot || undefined}
                  strokeWidth={w * 1.6}
                  opacity={on ? 1 : 0.18}
                />
              );
            })}
            {nodes.map((n) => (
              <g
                key={n.id}
                className="smap-node"
                transform={`translate(${n.x - 54} ${n.y - 22})`}
                opacity={lit(n.id) ? 1 : 0.35}
                onPointerEnter={() => setHover(n.id)}
                onPointerLeave={() => setHover(null)}
                onClick={() => n.ref && app.inspect(n.ref)}
                role={n.ref ? "button" : undefined}
                tabIndex={n.ref ? 0 : undefined}
                aria-label={`${n.label}, ${n.sub}`}
                onKeyDown={(e) => {
                  if ((e.key === "Enter" || e.key === " ") && n.ref) {
                    e.preventDefault();
                    app.inspect(n.ref);
                  }
                }}
              >
                <rect width="108" height="44" rx="10" className="smap-box" data-s={n.status} />
                <g transform="translate(12 13)">
                  <Pennant status={n.status} size={16} />
                </g>
                <text x="34" y="19" className="smap-l">{n.label.length > 12 ? `${n.label.slice(0, 11)}...` : n.label}</text>
                <text x="34" y="34" className="smap-s" fill={n.status === "up" ? undefined : statusColor[n.status]}>{n.sub}</text>
              </g>
            ))}
          </svg>
        </div>
      </Card>

      <Card pad={false}>
        <div className="tw">
          <table className="t">
            <thead>
              <tr>
                <SortTh k="name" sort={sort} toggle={toggle} first={1}>Service</SortTh>
                <SortTh k="owner" sort={sort} toggle={toggle} first={1} className="hide-sm">Owner</SortTh>
                <SortTh k="status" sort={sort} toggle={toggle} first={1}>Health</SortTh>
                <th scope="col" className="hide-sm">Requests, 4 h</th>
                <SortTh k="p95" sort={sort} toggle={toggle} className="r">p95</SortTh>
                <th scope="col" className="r hide-sm">Errors</th>
                <th scope="col" className="hide-sm">Last deploy</th>
                <th scope="col" className="hide-sm">Signals</th>
              </tr>
            </thead>
            <tbody>
              {sorted.map((s) => (
                <tr key={s.name} className="click" onClick={() => app.inspect(`service:${s.name}`)}>
                  <th scope="row">
                    <button type="button" className="cell-btn" onClick={(e) => { e.stopPropagation(); app.inspect(`service:${s.name}`); }}>
                      <span className="cellx">
                        <Pennant status={s.status} size={14} />
                        <span>
                          <b>{s.name}</b>
                          <span className="sub">{s.kind}</span>
                        </span>
                      </span>
                    </button>
                  </th>
                  <td className="hide-sm">{s.owner}</td>
                  <td>
                    <StatusPill status={s.status} />
                  </td>
                  <td className="hide-sm">
                    <Spark values={s.req} w={120} h={24} color={s.status === "up" ? "var(--text-3)" : statusColor[s.status]} />
                  </td>
                  <td className="r" style={{ fontWeight: 550 }}>{s.p95}</td>
                  <td className="r hide-sm">{s.err}</td>
                  <td className="hide-sm">
                    <span className="mono">{s.deploy}</span> <span className="sub">{s.ago}</span>
                  </td>
                  <td className="hide-sm" onClick={(e) => e.stopPropagation()}>
                    <span className="sig">
                      <Link to="/monitors" title="Uptime checks">
                        <IconActivityHeartbeat size={14} />
                        {s.checks}
                      </Link>
                      <Link to="/issues" title="Open issues" data-bad={s.issues > 0 || undefined}>
                        <IconBug size={14} />
                        {s.issues}
                      </Link>
                      <Link to="/traces" title="Traces">
                        <IconRoute size={14} />
                      </Link>
                      <Link to="/logs" title="Logs">
                        <IconTerminal2 size={14} />
                      </Link>
                    </span>
                  </td>
                </tr>
              ))}
            </tbody>
          </table>
        </div>
      </Card>
    </div>
  );
}

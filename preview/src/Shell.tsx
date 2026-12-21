import type { ComponentType, ReactNode } from "react";
import {
  IconActivityHeartbeat,
  IconBell,
  IconBroadcast,
  IconBug,
  IconCalendarUser,
  IconChartBar,
  IconChartLine,
  IconFlame,
  IconKeyboard,
  IconLayoutDashboard,
  IconLayoutGrid,
  IconLayoutSidebarLeftCollapse,
  IconLayoutSidebarLeftExpand,
  IconMenu2,
  IconPalette,
  IconPlayerPlay,
  IconPlug,
  IconRoute,
  IconSearch,
  IconSelector,
  IconServer2,
  IconSettings,
  IconTerminal2,
  IconX,
} from "@tabler/icons-react";
import logo from "./assets/logo-dark.svg";
import { count, worst, entities } from "./entities";
import { RANGES, useApp } from "./state";
import { Av, Mark, Pennant, Seg, type Status } from "./ui/kit";

type Item = { id: string; label: string; icon: ComponentType<{ size?: number; className?: string; stroke?: number }> };
type Group = { label?: string; items: Item[] };

export const nav: Group[] = [
  {
    items: [
      { id: "overview", label: "Overview", icon: IconLayoutDashboard },
      { id: "incident", label: "Incidents", icon: IconFlame },
    ],
  },
  {
    label: "Edge",
    items: [
      { id: "edge", label: "Domains and checks", icon: IconActivityHeartbeat },
      { id: "status", label: "Status pages", icon: IconBroadcast },
    ],
  },
  {
    label: "Infrastructure",
    items: [
      { id: "hosts", label: "Hosts", icon: IconServer2 },
      { id: "metrics", label: "Metrics", icon: IconChartLine },
      { id: "dashboards", label: "Dashboards", icon: IconLayoutGrid },
    ],
  },
  {
    label: "Application",
    items: [
      { id: "errors", label: "Errors", icon: IconBug },
      { id: "traces", label: "Traces", icon: IconRoute },
      { id: "logs", label: "Logs", icon: IconTerminal2 },
    ],
  },
  {
    label: "Product",
    items: [
      { id: "analytics", label: "Analytics", icon: IconChartBar },
      { id: "replays", label: "Replays", icon: IconPlayerPlay },
    ],
  },
  {
    label: "Respond",
    items: [
      { id: "alerts", label: "Alerts", icon: IconBell },
      { id: "oncall", label: "On-call", icon: IconCalendarUser },
    ],
  },
  {
    label: "Workspace",
    items: [
      { id: "sources", label: "Sources", icon: IconPlug },
      { id: "brand", label: "Design system", icon: IconPalette },
      { id: "settings", label: "Settings", icon: IconSettings },
    ],
  },
];

export const labelOf = (id: string) => nav.flatMap((g) => g.items).find((i) => i.id === id)?.label ?? "Overview";

/** Sidebar tails come from the same data as every screen, so the counts always agree. */
function tails(resolved: boolean): Record<string, { status: Status; text?: string }> {
  const edge = entities.filter((e) => e.kind === "check" || e.kind === "domain" || e.kind === "cert");
  const edgeBad = edge.filter((e) => e.status === "warn" || e.status === "down").length;
  const hosts = count("host");
  const out: Record<string, { status: Status; text?: string }> = {
    edge: { status: worst(edge), text: edgeBad ? String(edgeBad) : undefined },
    hosts: { status: worst(entities.filter((e) => e.kind === "host")), text: hosts.problems ? String(hosts.problems) : undefined },
    errors: { status: "down", text: "3 new" },
  };
  if (!resolved) out.incident = { status: "warn", text: "1" };
  return out;
}

export function Shell({ route, children, crumb, ranged = false, scope }: { route: string; children: ReactNode; crumb?: ReactNode; ranged?: boolean; scope?: string }) {
  const app = useApp();
  const t = tails(app.resolved);
  return (
    <div className={app.railed ? "shell railed" : "shell"}>
      {app.drawer && <div className="scrim nav-scrim" onClick={() => app.setDrawer(false)} aria-hidden="true" />}
      <aside className={app.drawer ? "side open" : "side"} aria-label="Sidebar">
        <div className="side-top">
          <a className="brand" href="#overview" aria-label="crowsnest overview">
            {app.railed ? <Mark size={26} /> : <img src={logo} alt="crowsnest" />}
          </a>
          <button type="button" className="icon-btn rail-btn" onClick={() => app.setRailed(!app.railed)} aria-label={app.railed ? "Expand sidebar" : "Collapse sidebar"} title={app.railed ? "Expand sidebar  [" : "Collapse sidebar  ["}>
            {app.railed ? <IconLayoutSidebarLeftExpand size={17} /> : <IconLayoutSidebarLeftCollapse size={17} />}
          </button>
          <button type="button" className="icon-btn drawer-x" onClick={() => app.setDrawer(false)} aria-label="Close menu">
            <IconX size={17} />
          </button>
        </div>
        <button type="button" className="ws" title="Kestrel Supply, Production">
          <span className="ws-mark">K</span>
          <span className="ws-t" style={{ flex: 1 }}>
            <b>Kestrel Supply</b>
            <span>Production</span>
          </span>
          <IconSelector size={16} className="muted ws-sel" />
        </button>
        <button type="button" className="search" onClick={() => app.setPalette(true)} title="Search  Ctrl K">
          <IconSearch size={15} />
          <span>Search or jump to</span>
          <kbd>Ctrl K</kbd>
        </button>
        <nav className="nav" aria-label="Main">
          {nav.map((g, gi) => (
            <div className="nav-g" key={gi}>
              {g.label && <div className="nav-h">{g.label}</div>}
              {g.items.map((it) => {
                const tail = t[it.id];
                return (
                  <a key={it.id} href={`#${it.id}`} aria-current={route === it.id ? "page" : undefined} title={app.railed ? it.label : undefined} onClick={() => app.setDrawer(false)}>
                    <span className="ico-wrap">
                      <it.icon size={17} stroke={1.6} className="ico" />
                      {tail && <span className="ico-flag"><Pennant status={tail.status} size={10} /></span>}
                    </span>
                    <span className="nav-l">{it.label}</span>
                    {tail && (
                      <span className="tail">
                        {tail.text}
                        <Pennant status={tail.status} size={13} />
                      </span>
                    )}
                  </a>
                );
              })}
            </div>
          ))}
        </nav>
        <a className="watch" href="#oncall" title="Ana Novak is on watch until 20:00">
          <Av n="Ana Novak" lg tint="#4ade80" />
          <span className="watch-t" style={{ flex: 1 }}>
            <b>Ana Novak is on watch</b>
            <span>Until 20:00, then Petr Svoboda</span>
          </span>
        </a>
      </aside>
      <main className="main" data-state={app.resolved ? "up" : "warn"} id="main">
        <div className="top">
          <button type="button" className="icon-btn menu-btn" onClick={() => app.setDrawer(true)} aria-label="Open menu">
            <IconMenu2 size={19} />
          </button>
          <div className="crumb">{crumb}</div>
          <span className="grow" />
          {ranged ? <Seg items={RANGES} value={app.range} onChange={app.setRange} label="Time range" /> : scope ? <span className="scope">{scope}</span> : null}
          <button type="button" className="live" aria-pressed={app.live} onClick={() => app.setLive(!app.live)} title={app.live ? "Pause live updates" : "Resume live updates"}>
            <i />
            {app.live ? "Live" : "Paused"}
          </button>
          <button type="button" className="icon-btn top-help" onClick={() => app.setHelp(true)} aria-label="Keyboard shortcuts" title="Keyboard shortcuts  ?">
            <IconKeyboard size={17} />
          </button>
        </div>
        {children}
      </main>
    </div>
  );
}

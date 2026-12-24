import {
  IconArrowRight,
  IconBolt,
  IconClock,
  IconCornerDownLeft,
  IconFlame,
  IconFolder,
  IconKey,
  IconKeyboard,
  IconLayoutSidebarLeftCollapse,
  IconLink,
  IconMoon,
  IconSearch,
  IconSun,
} from "@tabler/icons-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { useNavigate } from "react-router";
import type { Incident, Project } from "@/api/hooks";
import { isProblem, kinds } from "@/components/pennant/entity";
import { fuzzy } from "@/components/pennant/lib";
import { NAV, useModules, visible } from "@/lib/modules";
import { RANGES, useApp } from "@/components/pennant/state";
import { Pennant } from "@/components/pennant/kit";
import { Modal } from "@/components/pennant/overlay";

type Item = { id: string; group: string; label: string; sub?: string; icon: ReactNode; hint?: string; run: () => void };

export type PaletteExtras = {
  projects: Project[];
  activeProjectId: string;
  onSwitchProject: (project: Project) => void;
  openIncidents: Incident[];
  isDark: boolean;
  onToggleTheme: () => void;
};

/** Ctrl K: jump to any screen, switch projects or theme, open anything we watch, or run an action. */
export function Palette({ extras }: { extras: PaletteExtras }) {
  const { palette, setPalette } = useApp();
  return (
    <Modal open={palette} onClose={() => setPalette(false)} label="Search and jump" className="palette">
      <Body close={() => setPalette(false)} extras={extras} />
    </Modal>
  );
}

function Body({ close, extras }: { close: () => void; extras: PaletteExtras }) {
  const app = useApp();
  const navigate = useNavigate();
  const on = useModules();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(0);
  const list = useRef<HTMLDivElement>(null);

  const all = useMemo<Item[]>(() => {
    const go = (to: string) => () => void navigate(to);
    const incidentItems: Item[] = extras.openIncidents.map((inc) => ({
      id: `inc:${inc.id}`,
      group: "Needs you",
      label: inc.title,
      sub: inc.monitorName ? `${inc.monitorName}, open incident` : "Open incident",
      icon: <IconFlame size={16} stroke={1.6} />,
      hint: "Incident",
      run: go(`/incidents/${inc.id}`),
    }));
    const screens: Item[] = NAV.flatMap((g) =>
      g.items
        .filter((it) => visible(it, on))
        .map((it) => ({
          id: `go:${it.to}`,
          group: "Go to",
          label: it.label,
          sub: g.label,
          hint: it.key ? `g ${it.key}` : undefined,
          icon: <it.icon size={16} stroke={1.6} />,
          run: go(it.to),
        })),
    );
    const projectItems: Item[] = extras.projects.map((p) => ({
      id: `proj:${p.id}`,
      group: "Projects",
      label: p.name,
      sub: p.id === extras.activeProjectId ? "Current project" : "Switch project",
      hint: p.id === extras.activeProjectId ? "Current" : undefined,
      icon: <IconFolder size={16} stroke={1.6} />,
      run: () => extras.onSwitchProject(p),
    }));
    const things: Item[] = app.entities.map((e) => ({
      id: e.id,
      group: "Things we watch",
      label: e.name,
      sub: `${kinds.find((k) => k.kind === e.kind)!.one}, ${e.value}`,
      icon: <Pennant status={e.status} size={15} />,
      hint: e.sample ? "Sample" : kinds.find((k) => k.kind === e.kind)!.one,
      run: () => app.inspect(e.id),
    }));
    const actions: Item[] = [
      { id: "a:entities", group: "Go to", label: "Entities", sub: "Monitor", icon: <IconLink size={16} />, run: go("/entities") },
      { id: "a:domain", group: "Actions", label: "Add a domain", icon: <IconBolt size={16} />, run: go("/domains?add=1") },
      { id: "a:check", group: "Actions", label: "Add an uptime check", icon: <IconBolt size={16} />, run: go("/monitors?add=1") },
      { id: "a:ingest", group: "Actions", label: "New ingest key", sub: "Integrations", icon: <IconKey size={16} />, run: go("/integrations") },
      {
        id: "a:theme",
        group: "Actions",
        label: extras.isDark ? "Switch to light theme" : "Switch to dark theme",
        sub: "Appearance",
        icon: extras.isDark ? <IconSun size={16} /> : <IconMoon size={16} />,
        run: extras.onToggleTheme,
      },
      {
        id: "a:copy-url",
        group: "Actions",
        label: "Copy page link",
        sub: "Share current view",
        icon: <IconLink size={16} />,
        run: () => {
          void navigator.clipboard?.writeText(location.href).catch(() => undefined);
          app.toast("Link copied");
        },
      },
      ...RANGES.map((r) => ({ id: `a:range:${r}`, group: "Actions", label: `Show the last ${r}`, sub: "Time range for charts", icon: <IconClock size={16} />, run: () => app.setRange(r) })),
      { id: "a:rail", group: "Actions", label: app.railed ? "Expand the sidebar" : "Collapse the sidebar", hint: "[", icon: <IconLayoutSidebarLeftCollapse size={16} />, run: () => app.setRailed(!app.railed) },
      { id: "a:keys", group: "Actions", label: "Keyboard shortcuts", hint: "?", icon: <IconKeyboard size={16} />, run: () => app.setHelp(true) },
    ];
    return [...incidentItems, ...screens, ...projectItems, ...things, ...actions];
  }, [app, extras, navigate, on]);

  const shown = useMemo(() => {
    if (!q.trim()) {
      return [
        ...all.filter((i) => i.group === "Needs you").slice(0, 3),
        ...app.entities
          .filter((e) => isProblem(e) && !e.sample)
          .slice(0, 3)
          .map((e) => ({ ...all.find((i) => i.id === e.id)!, group: "Needs you" })),
        ...all.filter((i) => i.group === "Go to").slice(0, 5),
        ...all.filter((i) => i.group === "Projects" && i.id !== `proj:${extras.activeProjectId}`).slice(0, 3),
        ...all.filter((i) => i.group === "Actions").slice(0, 4),
      ];
    }
    const scored = all
      .map((i) => ({ i, s: Math.max(fuzzy(q, i.label), fuzzy(q, i.sub ?? "") - 30) }))
      .filter((x) => x.s >= 0)
      .sort((a, b) => b.s - a.s);
    const cap: Record<string, number> = { "Needs you": 4, "Go to": 5, Projects: 5, "Things we watch": 8, Actions: 5 };
    const out: Item[] = [];
    for (const g of Object.keys(cap)) out.push(...scored.filter((x) => x.i.group === g).slice(0, cap[g]).map((x) => x.i));
    return out;
  }, [q, all, app.entities, extras.activeProjectId]);

  useEffect(() => setSel(0), [q]);
  useEffect(() => {
    list.current?.querySelector(`[data-i="${sel}"]`)?.scrollIntoView({ block: "nearest" });
  }, [sel]);

  const run = (i: Item | undefined) => {
    if (!i) return;
    close();
    i.run();
  };

  let last = "";
  return (
    <div className="pal">
      <div className="pal-in">
        <IconSearch size={17} className="muted" />
        <input
          autoFocus
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder="Search screens, projects, hosts, checks, domains..."
          aria-label="Search"
          role="combobox"
          aria-expanded="true"
          aria-controls="pal-list"
          aria-activedescendant={shown[sel] ? `pal-${sel}` : undefined}
          onKeyDown={(e) => {
            if (e.key === "ArrowDown") {
              e.preventDefault();
              setSel((s) => Math.min(shown.length - 1, s + 1));
            } else if (e.key === "ArrowUp") {
              e.preventDefault();
              setSel((s) => Math.max(0, s - 1));
            } else if (e.key === "Enter") {
              e.preventDefault();
              run(shown[sel]);
            }
          }}
        />
        <kbd>Esc</kbd>
      </div>
      <div className="pal-list" id="pal-list" role="listbox" ref={list}>
        {shown.length === 0 && <p className="pal-empty">Nothing matches "{q}". Try a project, host name, domain or screen.</p>}
        {shown.map((i, k) => {
          const head = i.group !== last ? i.group : null;
          last = i.group;
          return (
            <div key={`${i.group}:${i.id}`}>
              {head && <div className="pal-g">{head}</div>}
              <div id={`pal-${k}`} data-i={k} role="option" aria-selected={k === sel} className="pal-item" onPointerMove={() => setSel(k)} onClick={() => run(i)}>
                <span className="pal-ico">{i.icon}</span>
                <span style={{ minWidth: 0, flex: 1 }}>
                  <span className="pal-l">{i.label}</span>
                  {i.sub && <span className="pal-s">{i.sub}</span>}
                </span>
                {i.hint && <span className="pal-h">{i.hint}</span>}
                {k === sel && (i.group === "Go to" ? <IconArrowRight size={15} className="muted" /> : <IconCornerDownLeft size={15} className="muted" />)}
              </div>
            </div>
          );
        })}
      </div>
      <div className="pal-foot">
        <span><kbd>Up</kbd> <kbd>Down</kbd> to move</span>
        <span><kbd>Enter</kbd> to open</span>
        <span style={{ marginLeft: "auto" }}>{app.entities.filter((e) => !e.sample).length} things watched</span>
      </div>
    </div>
  );
}

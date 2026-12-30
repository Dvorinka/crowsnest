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
import { useTranslate } from "@/lib/i18n";

type Group = "needs" | "goto" | "projects" | "things" | "actions";
type Item = { id: string; group: Group; label: string; sub?: string; icon: ReactNode; hint?: string; run: () => void };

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
  const { palette, setPalette, t } = usePaletteTranslate();
  return (
    <Modal open={palette} onClose={() => setPalette(false)} label={t("components.palette.label")} className="palette">
      <Body close={() => setPalette(false)} extras={extras} />
    </Modal>
  );
}

function usePaletteTranslate() {
  const { palette, setPalette } = useApp();
  const { t } = useTranslate();
  return { palette, setPalette, t };
}

function Body({ close, extras }: { close: () => void; extras: PaletteExtras }) {
  const app = useApp();
  const { t } = useTranslate();
  const navigate = useNavigate();
  const on = useModules();
  const [q, setQ] = useState("");
  const [sel, setSel] = useState(0);
  const list = useRef<HTMLDivElement>(null);

  const groupLabel = (g: Group) => {
    if (g === "needs") return t("components.palette.groupNeeds");
    if (g === "goto") return t("components.palette.groupGo");
    if (g === "projects") return t("components.palette.groupProjects");
    if (g === "things") return t("components.palette.groupThings");
    return t("components.palette.groupActions");
  };

  const all = useMemo<Item[]>(() => {
    const go = (to: string) => () => void navigate(to);
    const incidentItems: Item[] = extras.openIncidents.map((inc) => ({
      id: `inc:${inc.id}`,
      group: "needs" as Group,
      label: inc.title,
      sub: inc.monitorName ? t("components.palette.incidentWithMonitor", { monitor: inc.monitorName }) : t("components.palette.incidentOpen"),
      icon: <IconFlame size={16} stroke={1.6} />,
      hint: t("components.palette.incidentHint"),
      run: go(`/incidents/${inc.id}`),
    }));
    const navText = (id: string, fallback: string) => {
      const v = t(`nav.${id}`);
      return v === `nav.${id}` ? fallback : v;
    };
    const screens: Item[] = NAV.flatMap((g) =>
      g.items
        .filter((it) => visible(it, on))
        .map((it) => ({
          id: `go:${it.to}`,
          group: "goto" as Group,
          label: navText(it.id, it.label),
          sub: g.id ? navText(g.id, g.label ?? "") : g.label,
          hint: it.key ? `g ${it.key}` : undefined,
          icon: <it.icon size={16} stroke={1.6} />,
          run: go(it.to),
        })),
    );
    const projectItems: Item[] = extras.projects.map((p) => ({
      id: `proj:${p.id}`,
      group: "projects" as Group,
      label: p.name,
      sub: p.id === extras.activeProjectId ? t("components.palette.currentProject") : t("components.palette.switchProject"),
      hint: p.id === extras.activeProjectId ? t("components.palette.current") : undefined,
      icon: <IconFolder size={16} stroke={1.6} />,
      run: () => extras.onSwitchProject(p),
    }));
    const things: Item[] = app.entities.map((e) => {
      const kindOne = kinds.find((k) => k.kind === e.kind)!.one;
      return {
        id: e.id,
        group: "things" as Group,
        label: e.name,
        sub: t("components.palette.thingSub", { kind: kindOne, value: e.value }),
        icon: <Pennant status={e.status} size={15} />,
        hint: e.sample ? t("components.palette.sample") : kindOne,
        run: () => app.inspect(e.id),
      };
    });
    const actions: Item[] = [
      { id: "a:entities", group: "goto", label: t("components.palette.entities"), sub: t("components.palette.monitorGroup"), icon: <IconLink size={16} />, run: go("/entities") },
      { id: "a:domain", group: "actions", label: t("components.palette.addDomain"), icon: <IconBolt size={16} />, run: go("/domains?add=1") },
      { id: "a:check", group: "actions", label: t("components.palette.addCheck"), icon: <IconBolt size={16} />, run: go("/monitors?add=1") },
      { id: "a:ingest", group: "actions", label: t("components.palette.newIngestKey"), sub: t("components.palette.integrations"), icon: <IconKey size={16} />, run: go("/integrations") },
      {
        id: "a:theme",
        group: "actions",
        label: extras.isDark ? t("components.palette.switchLight") : t("components.palette.switchDark"),
        sub: t("components.palette.appearance"),
        icon: extras.isDark ? <IconSun size={16} /> : <IconMoon size={16} />,
        run: extras.onToggleTheme,
      },
      {
        id: "a:copy-url",
        group: "actions",
        label: t("components.palette.copyLink"),
        sub: t("components.palette.shareView"),
        icon: <IconLink size={16} />,
        run: () => {
          void navigator.clipboard?.writeText(location.href).catch(() => undefined);
          app.toast(t("components.palette.linkCopied"));
        },
      },
      ...RANGES.map((r) => ({ id: `a:range:${r}`, group: "actions" as Group, label: t("components.palette.lastRange", { range: r }), sub: t("components.palette.timeRange"), icon: <IconClock size={16} />, run: () => app.setRange(r) })),
      { id: "a:rail", group: "actions", label: app.railed ? t("components.palette.expandSidebar") : t("components.palette.collapseSidebar"), hint: "[", icon: <IconLayoutSidebarLeftCollapse size={16} />, run: () => app.setRailed(!app.railed) },
      { id: "a:keys", group: "actions", label: t("components.palette.shortcuts"), hint: "?", icon: <IconKeyboard size={16} />, run: () => app.setHelp(true) },
    ];
    return [...incidentItems, ...screens, ...projectItems, ...things, ...actions];
  }, [app, extras, navigate, on, t]);

  const shown = useMemo(() => {
    if (!q.trim()) {
      return [
        ...all.filter((i) => i.group === "needs").slice(0, 3),
        ...app.entities
          .filter((e) => isProblem(e) && !e.sample)
          .slice(0, 3)
          .map((e) => ({ ...all.find((i) => i.id === e.id)!, group: "needs" as Group })),
        ...all.filter((i) => i.group === "goto").slice(0, 5),
        ...all.filter((i) => i.group === "projects" && i.id !== `proj:${extras.activeProjectId}`).slice(0, 3),
        ...all.filter((i) => i.group === "actions").slice(0, 4),
      ];
    }
    const scored = all
      .map((i) => ({ i, s: Math.max(fuzzy(q, i.label), fuzzy(q, i.sub ?? "") - 30) }))
      .filter((x) => x.s >= 0)
      .sort((a, b) => b.s - a.s);
    const cap: Record<Group, number> = { needs: 4, goto: 5, projects: 5, things: 8, actions: 5 };
    const out: Item[] = [];
    for (const g of Object.keys(cap) as Group[]) out.push(...scored.filter((x) => x.i.group === g).slice(0, cap[g]).map((x) => x.i));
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

  let last: Group | "" = "";
  return (
    <div className="pal">
      <div className="pal-in">
        <IconSearch size={17} className="muted" />
        <input
          autoFocus
          value={q}
          onChange={(e) => setQ(e.target.value)}
          placeholder={t("components.palette.placeholder")}
          aria-label={t("components.palette.searchAria")}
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
        {shown.length === 0 && <p className="pal-empty">{t("components.palette.nothingMatches", { q })}</p>}
        {shown.map((i, k) => {
          const head = i.group !== last ? groupLabel(i.group) : null;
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
                {k === sel && (i.group === "goto" ? <IconArrowRight size={15} className="muted" /> : <IconCornerDownLeft size={15} className="muted" />)}
              </div>
            </div>
          );
        })}
      </div>
      <div className="pal-foot">
        <span><kbd>Up</kbd> <kbd>Down</kbd> {t("components.palette.footerMove")}</span>
        <span><kbd>Enter</kbd> {t("components.palette.footerOpen")}</span>
        <span style={{ marginLeft: "auto" }}>{t("components.palette.thingsWatched", { count: app.entities.filter((e) => !e.sample).length })}</span>
      </div>
    </div>
  );
}

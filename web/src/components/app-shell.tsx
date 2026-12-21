import {
  IconAlertTriangle,
  IconCheck,
  IconDeviceDesktop,
  IconKeyboard,
  IconLanguage,
  IconLayoutSidebarLeftCollapse,
  IconLayoutSidebarLeftExpand,
  IconLogout,
  IconMenu2,
  IconMoon,
  IconSearch,
  IconSelector,
  IconSun,
  IconX,
} from "@tabler/icons-react";
import { useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { NavLink, Link, Outlet, useLocation, useNavigate } from "react-router";
import { useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { useDomains, useIncidents, useLogout, useMe, useMonitors, useSettings, useWorkspaces, useProjects, type Incident, type Project } from "@/api/hooks";
import { SkipLink } from "@/components/skip-link";
import { Inspector } from "@/components/pennant/Inspector";
import { angle, Av, EmptyState, Mark, Pennant, Seg, type Status } from "@/components/pennant/kit";
import { ConfirmDialog, Modal, Toasts } from "@/components/pennant/overlay";
import { Palette } from "@/components/pennant/Palette";
import { AppProvider, RANGES, useApp } from "@/components/pennant/state";
import { worst } from "@/components/pennant/entity";
import {
  DropdownMenu,
  DropdownMenuContent,
  DropdownMenuGroup,
  DropdownMenuItem,
  DropdownMenuLabel,
  DropdownMenuRadioGroup,
  DropdownMenuRadioItem,
  DropdownMenuSeparator,
  DropdownMenuTrigger,
} from "@/components/ui/dropdown-menu";
import { browserStatus, browserTitle } from "@/lib/browser-status";
import { domainEntities, monitorEntity } from "@/lib/entities";
import { useTranslate } from "@/lib/i18n";
import { NAV, moduleById, moduleForPath, navItems, navLabel, useModules, visible, type ModuleId } from "@/lib/modules";
import { entities as sampleEntities } from "@/sample/entities";

type Theme = "light" | "dark" | "system";

/** Pennant is dark first; light is available from the account menu. */
function useTheme() {
  const [theme, setTheme] = useState<Theme>(() => (localStorage.getItem("theme") as Theme | null) ?? "dark");
  useEffect(() => {
    const media = matchMedia("(prefers-color-scheme: dark)");
    const apply = () => document.documentElement.classList.toggle("dark", theme === "dark" || (theme === "system" && media.matches));
    apply();
    localStorage.setItem("theme", theme);
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [theme]);
  return [theme, setTheme] as const;
}

/** Pages that follow the time range control; the rest name the window they show. */
const META: Record<string, { ranged?: boolean; scope?: string; live?: boolean }> = {
  "/metrics": { ranged: true, live: true },
  "/dashboards": { ranged: true, live: true },
  "/events": { ranged: true, live: true },
  "/hosts": { scope: "Last 6 hours", live: true },
  "/logs": { scope: "Last hour", live: true },
  "/traces": { scope: "Last hour", live: true },
  "/issues": { scope: "Last 24 hours" },
  "/sessions": { scope: "Last 24 hours" },
  "/analytics": { scope: "Last 30 days" },
};

const flagHex: Record<Status, string> = { up: "#22c55e", warn: "#f7b32b", down: "#ff5a52", off: "#8a958d" }; // design-ok(raw-colour): Favicon data URL has no access to the page tokens.
/** The favicon flies the worst open state, like the pennant everywhere else. */
function favicon(s: Status) {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><style>.i{fill:#0a0a0a}@media (prefers-color-scheme:dark){.i{fill:#fafafa}}</style><g transform="rotate(${angle[s]} 24 6)"><path d="M24 5 Q34 3 42 8 Q34 13 24 16 Z" fill="${flagHex[s]}"/></g><rect x="21" y="3" width="6" height="41" rx="3" class="i"/><path d="M10 20 H38 L34.5 32 H13.5 Z" class="i"/></svg>`; // design-ok(raw-colour): Favicon data URL has no access to the page tokens.
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

export function AppShell() {
  const on = useModules();
  const monitorsQuery = useMonitors(on.has("uptime"));
  const domainsQuery = useDomains(on.has("domains"));
  const incidentsQuery = useIncidents();
  const monitors = monitorsQuery.data;
  const domains = domainsQuery.data;
  const entities = useMemo(() => {
    const real = [...(on.has("uptime") ? (monitors ?? []).map(monitorEntity) : []), ...(on.has("domains") ? (domains ?? []).flatMap(domainEntities) : [])];
    // Services, hosts and containers have no API yet: their sample entities keep those screens and the inspector working, tagged as sample.
    const sample = sampleEntities.filter((e) => (e.kind === "service" || (on.has("hosts") && (e.kind === "host" || e.kind === "container"))));
    return [...real, ...sample];
  }, [monitors, domains, on]);
  const loading =
    incidentsQuery.isPending ||
    (on.has("uptime") && monitorsQuery.isPending) ||
    (on.has("domains") && domainsQuery.isPending);
  const error = Boolean(
    incidentsQuery.error ||
      (on.has("uptime") && monitorsQuery.error) ||
      (on.has("domains") && domainsQuery.error),
  );
  return (
    <AppProvider entities={entities}>
      <Frame incidents={incidentsQuery.data ?? []} loading={loading} error={error} />
    </AppProvider>
  );
}

function Frame({ incidents, loading, error }: { incidents: Incident[]; loading: boolean; error: boolean }) {
  const app = useApp();
  const sidebarRef = useRef<HTMLElement>(null);
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const { t } = useTranslate();
  const [theme, setTheme] = useTheme();
  const on = useModules();
  const settings = useSettings().data;
  const open = incidents.filter((i) => i.state === "open").length;
  const browser = useMemo(
    () => browserStatus({ entities: app.entities, incidents, loading, error }),
    [app.entities, incidents, loading, error],
  );
  const real = app.entities.filter((e) => !e.sample);
  const state: Status = browser.state;
  const label = (id: string, fallback: string) => {
    const v = t(`nav.${id}`);
    return v === `nav.${id}` ? fallback : v;
  };
  const page = navLabel(pathname);
  const meta = Object.entries(META).find(([p]) => pathname === p || pathname.startsWith(`${p}/`))?.[1] ?? {};
  const blocked = moduleForPath(pathname);
  const blockedOn = blocked ? on.has(blocked) : true;

  useEffect(() => {
    document.title = browserTitle(page, browser);
    const link = document.querySelector<HTMLLinkElement>("link[rel=icon]");
    if (link) link.href = favicon(state);
  }, [page, browser, state]);

  const { setDrawer, inspect } = app;
  useEffect(() => {
    setDrawer(false);
    inspect(null);
    window.scrollTo(0, 0);
  }, [pathname, setDrawer, inspect]);

  useEffect(() => {
    const media = window.matchMedia("(max-width: 860px)");
    if (!app.drawer || !media.matches) return;
    const onBreakpoint = () => {
      if (!media.matches) app.setDrawer(false);
    };
    media.addEventListener("change", onBreakpoint);
    const previous = document.activeElement as HTMLElement | null;
    const sidebar = sidebarRef.current;
    sidebar?.focus();
    const onKey = (event: KeyboardEvent) => {
      if (event.key === "Escape") {
        event.preventDefault();
        app.setDrawer(false);
        return;
      }
      if (event.key !== "Tab" || !sidebar) return;
      const focusable = Array.from(
        sidebar.querySelectorAll<HTMLElement>('a[href], button:not([disabled]), input:not([disabled]), select:not([disabled]), textarea:not([disabled]), [tabindex]:not([tabindex="-1"])'),
      ).filter((element) => element.getClientRects().length > 0 && getComputedStyle(element).visibility !== "hidden");
      if (focusable.length === 0) {
        event.preventDefault();
        sidebar.focus();
        return;
      }
      const first = focusable[0]!;
      const last = focusable[focusable.length - 1]!;
      if (event.shiftKey && (document.activeElement === first || document.activeElement === sidebar)) {
        event.preventDefault();
        last.focus();
      } else if (!event.shiftKey && document.activeElement === last) {
        event.preventDefault();
        first.focus();
      }
    };
    addEventListener("keydown", onKey);
    return () => {
      media.removeEventListener("change", onBreakpoint);
      removeEventListener("keydown", onKey);
      const restore = previous?.isConnected && previous.getClientRects().length > 0 && getComputedStyle(previous).visibility !== "hidden"
        ? previous
        : document.querySelector<HTMLElement>("main#main");
      restore?.focus?.();
    };
  }, [app.drawer, app.setDrawer]);

  useEffect(() => {
    let g = false;
    let timer = 0;
    const onKey = (e: KeyboardEvent) => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        app.setPalette(true);
        return;
      }
      const el = e.target as HTMLElement;
      if (el.closest("input, textarea, select, [contenteditable]") || e.ctrlKey || e.metaKey || e.altKey || document.querySelector("dialog[open], [role=dialog]")) return;
      if (g) {
        g = false;
        const to = navItems.find((i) => i.key === e.key && visible(i, on));
        if (to) void navigate(to.to);
        return;
      }
      if (e.key === "/") {
        e.preventDefault();
        app.setPalette(true);
      } else if (e.key === "?") app.setHelp(true);
      else if (e.key === "[") app.setRailed(!app.railed);
      else if (e.key === "g") {
        g = true;
        clearTimeout(timer);
        timer = window.setTimeout(() => (g = false), 900);
      }
    };
    addEventListener("keydown", onKey);
    return () => removeEventListener("keydown", onKey);
  }, [app, navigate, on]);

  // Tails come from the same data as the pages, so counts agree everywhere. Sample modules get none.
  const tails: Record<string, { status: Status; text?: string }> = {};
  if (open) tails["/incidents"] = { status: "down", text: String(open) };
  const checks = real.filter((e) => e.kind === "check");
  const badChecks = checks.filter((e) => e.status === "down" || e.status === "warn").length;
  if (badChecks) tails["/monitors"] = { status: worst(checks), text: String(badChecks) };
  const doms = real.filter((e) => e.kind === "domain" || e.kind === "cert");
  const badDoms = doms.filter((e) => e.status === "down" || e.status === "warn").length;
  if (badDoms) tails["/domains"] = { status: worst(doms), text: String(badDoms) };

  const workspace = settings?.orgName || "Workspace";

  return (
    <div className={app.railed ? "shell railed" : "shell"}>
      <SkipLink />
      {app.drawer && <div className="scrim nav-scrim" onClick={() => app.setDrawer(false)} aria-hidden="true" />}
      <aside ref={sidebarRef} className={app.drawer ? "side open" : "side"} aria-label="Sidebar" role={app.drawer ? "dialog" : undefined} aria-modal={app.drawer ? true : undefined} tabIndex={-1}>
        <div className="side-top">
          <NavLink className="brand" to="/" aria-label="crowsnest home">
            <Mark size={24} status={state} />
            <span className="brand-word">crowsnest</span>
          </NavLink>
          <button type="button" className="icon-btn rail-btn" onClick={() => app.setRailed(!app.railed)} aria-label={app.railed ? "Expand sidebar" : "Collapse sidebar"} title={app.railed ? "Expand sidebar  [" : "Collapse sidebar  ["}>
            {app.railed ? <IconLayoutSidebarLeftExpand size={17} /> : <IconLayoutSidebarLeftCollapse size={17} />}
          </button>
          <button type="button" className="icon-btn drawer-x" onClick={() => app.setDrawer(false)} aria-label="Close menu">
            <IconX size={17} />
          </button>
        </div>
        <ProjectSwitcher />
        <button type="button" className="search" onClick={() => app.setPalette(true)} title="Search  Ctrl K">
          <IconSearch size={15} />
          <span>Search or jump to</span>
          <kbd>Ctrl K</kbd>
        </button>
        <nav className="nav" aria-label={t("common.mainNav")}>
          {NAV.filter((g) => !g.foot).map((g, gi) => {
            const items = g.items.filter((it) => visible(it, on));
            if (!items.length) return null;
            return (
              <div className="nav-g" key={gi}>
                {g.label && <div className="nav-h">{label(g.id ?? "", g.label)}</div>}
                {items.map((it) => (
                  <NavRow key={it.to} to={it.to} icon={<it.icon size={17} stroke={1.6} className="ico" />} label={label(it.id, it.label)} tail={tails[it.to]} railed={app.railed} />
                ))}
              </div>
            );
          })}
        </nav>
        <div className="side-foot">
          {NAV.filter((g) => g.foot).flatMap((g) => g.items).map((it) => (
            <NavRow key={it.to} to={it.to} icon={<it.icon size={17} stroke={1.6} className="ico" />} label={label(it.id, it.label)} railed={app.railed} />
          ))}
          <Account theme={theme} setTheme={setTheme} />
        </div>
      </aside>
      <main className="main" id="main" tabIndex={-1}>
        <div className="top">
          <button type="button" className="icon-btn menu-btn" onClick={() => app.setDrawer(true)} aria-label="Open menu">
            <IconMenu2 size={19} />
          </button>
          <div className="crumb">
            <span className="crumb-ws">{workspace}</span>
            <span className="crumb-ws">/</span>
            <b>{page ?? ""}</b>
          </div>
          <span className="grow" />
          {meta.ranged ? <Seg items={RANGES} value={app.range} onChange={app.setRange} label="Time range" /> : meta.scope ? <span className="scope">{meta.scope}</span> : null}
          {meta.live && (
            <button type="button" className="live" aria-pressed={app.live} onClick={() => app.setLive(!app.live)} title={app.live ? "Pause live updates" : "Resume live updates"}>
              <i />
              {app.live ? "Live" : "Paused"}
            </button>
          )}
          <button type="button" className="icon-btn top-help" onClick={() => app.setHelp(true)} aria-label="Keyboard shortcuts" title="Keyboard shortcuts  ?">
            <IconKeyboard size={17} />
          </button>
        </div>
        <div className="page-wrap">
          {blocked && !blockedOn ? <ModuleBlocked module={blocked} /> : <Outlet />}
        </div>
      </main>
      <Inspector />
      <Palette />
      <Help />
      <Toasts />
      <ConfirmDialog />
    </div>
  );
}

function ModuleBlocked({ module }: { module: ModuleId }) {
  const def = moduleById[module];
  return (
    <EmptyState
      icon={IconAlertTriangle}
      title={`${def.label} is off`}
      action={
        <div className="row" style={{ gap: 8, justifyContent: "center" }}>
          <Link className="btn sm" to="/">
            Back to Home
          </Link>
          <Link className="btn sm ghost" to="/settings?tab=modules">
            Module settings
          </Link>
        </div>
      }
    >
      This project has the {def.label.toLowerCase()} module disabled, so its screens are hidden and blocked. Data already collected stays.
    </EmptyState>
  );
}

function NavRow({ to, icon, label, tail, railed }: { to: string; icon: ReactNode; label: string; tail?: { status: Status; text?: string }; railed: boolean }) {
  return (
    <NavLink to={to} end={to === "/"} title={railed ? label : undefined}>
      <span className="ico-wrap">
        {icon}
        {tail && (
          <span className="ico-flag">
            <Pennant status={tail.status} size={10} />
          </span>
        )}
      </span>
      <span className="nav-l">{label}</span>
      {tail && (
        <span className="tail">
          {tail.text}
          <Pennant status={tail.status} size={13} />
        </span>
      )}
    </NavLink>
  );
}

/** Workspace and project switcher. Lists the user's workspaces and their projects; picking a project persists the choice server-side so every request resolves to it. */
function ProjectSwitcher() {
  const qc = useQueryClient();
  const { toast } = useApp();
  const [wsId, setWsId] = useState<string | undefined>(undefined);
  const [sel, setSel] = useState<{ workspaceId: string; projectId: string; projectName: string } | null>(null);
  const workspaces = useWorkspaces().data ?? [];
  const projects = useProjects(wsId)?.data ?? [];

  const switchProject = async (workspaceId: string, project: Project) => {
    // Persisting the selection happens only on this explicit switch (GET /workspaces with the project header).
    try {
      await api.GET("/workspaces", { params: { header: { "X-Crowsnest-Project": project.id } } });
      // Every page reads against the now-persisted selection; refetch so the active view shows it.
      qc.invalidateQueries();
      setSel({ workspaceId, projectId: project.id, projectName: project.name });
      setWsId(workspaceId);
    } catch {
      toast("Could not switch project.", { tone: "down" });
    }
  };

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button type="button" className="ws" title={sel ? `${sel.workspaceId}, ${sel.projectName}` : "Switch workspace or project"}>
            <span className="ws-mark">{sel ? sel.workspaceId.slice(0, 1).toUpperCase() : "?"}</span>
            <span className="ws-t" style={{ flex: 1 }}>
              <b>{sel ? workspaces.find((w) => w.id === sel.workspaceId)?.name : "Workspace"}</b>
              <span>{sel ? sel.projectName : "Select a project"}</span>
            </span>
            <IconSelector size={16} className="muted ws-sel" />
          </button>
        }
      />
      <DropdownMenuContent align="start" className="w-64">
        {workspaces.map((ws) => {
          const showing = wsId === ws.id;
          return (
            <DropdownMenuGroup key={ws.id}>
              <DropdownMenuLabel onClick={() => setWsId(ws.id)}>{ws.name}</DropdownMenuLabel>
              {showing ? (
                projects.length ? (
                  projects.map((p) => (
                    <DropdownMenuItem key={p.id} onClick={() => switchProject(ws.id, p)}>
                      {sel?.projectId === p.id ? <IconCheck size={14} /> : null}
                      {p.name}
                    </DropdownMenuItem>
                  ))
                ) : (
                  <div className="px-3 py-1 text-xs text-muted-foreground">No projects yet</div>
                )
              ) : (
                <div className="px-3 py-1 text-xs text-muted-foreground">Choose a project</div>
              )}
            </DropdownMenuGroup>
          );
        })}
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

function Account({ theme, setTheme }: { theme: Theme; setTheme: (t: Theme) => void }) {
  const me = useMe();
  const logout = useLogout();
  const navigate = useNavigate();
  const { t, lang, setLang } = useTranslate();
  const name = me.data?.user.name ?? t("common.account");
  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button type="button" className="me" aria-label={t("auth.accountMenu")}>
            <Av n={name} />
            <span className="me-t">
              <b>{name}</b>
              <span>{me.data?.user.role ?? ""}</span>
            </span>
            <IconSelector size={15} className="muted" />
          </button>
        }
      />
      <DropdownMenuContent align="start" side="top" className="w-60">
        <DropdownMenuGroup>
          <DropdownMenuLabel>
            <div className="font-medium text-foreground">{name}</div>
            <div className="text-xs font-normal">{me.data?.user.email ?? ""}</div>
          </DropdownMenuLabel>
        </DropdownMenuGroup>
        <DropdownMenuSeparator />
        <DropdownMenuRadioGroup value={theme} onValueChange={(v) => setTheme(v as Theme)}>
          <DropdownMenuRadioItem value="dark">
            <IconMoon /> {t("auth.themeDark")}
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="light">
            <IconSun /> {t("auth.themeLight")}
          </DropdownMenuRadioItem>
          <DropdownMenuRadioItem value="system">
            <IconDeviceDesktop /> {t("auth.themeSystem")}
          </DropdownMenuRadioItem>
        </DropdownMenuRadioGroup>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => setLang(lang === "en" ? "cs" : "en")}>
          <IconLanguage /> {lang === "en" ? t("common.czech") : t("common.english")}
        </DropdownMenuItem>
        <DropdownMenuSeparator />
        <DropdownMenuItem onClick={() => logout.mutate(undefined, { onSuccess: () => void navigate("/login", { replace: true }) })}>
          <IconLogout /> {t("auth.signOut")}
        </DropdownMenuItem>
      </DropdownMenuContent>
    </DropdownMenu>
  );
}

const keys: [string[], string][] = [
  [["Ctrl K", "/"], "Search and jump"],
  [["g", "o"], "Home"],
  [["g", "n"], "Inbox"],
  [["g", "e"], "Issues"],
  [["g", "i"], "Incidents"],
  [["g", "u"], "Uptime"],
  [["g", "d"], "Domains"],
  [["g", "h"], "Hosts"],
  [["g", "l"], "Logs"],
  [["g", "t"], "Traces"],
  [["g", "m"], "Metrics"],
  [["["], "Collapse or expand the sidebar"],
  [["j", "k"], "Next or previous item in Inbox and Issues"],
  [["Esc"], "Close the panel or dialog"],
  [["?"], "This list"],
];

function Help() {
  const { help, setHelp } = useApp();
  return (
    <Modal open={help} onClose={() => setHelp(false)} label="Keyboard shortcuts" className="help">
      <div style={{ padding: 22 }}>
        <h2 style={{ margin: "0 0 4px", fontSize: 18, fontWeight: 600, letterSpacing: "-0.02em" }}>Keyboard shortcuts</h2>
        <p className="sub" style={{ margin: "0 0 14px" }}>On time charts, drag across to zoom and double-click to reset.</p>
        <dl className="keys">
          {keys.map(([k, v]) => (
            <div key={v}>
              <dt>
                {k.map((p, i) => (
                  <span key={p}>
                    {i > 0 && <span className="muted">{k[0] === "g" ? " then " : " or "}</span>}
                    <kbd>{p}</kbd>
                  </span>
                ))}
              </dt>
              <dd>{v}</dd>
            </div>
          ))}
        </dl>
        <div style={{ display: "flex", justifyContent: "flex-end", marginTop: 16 }}>
          <button type="button" className="btn" onClick={() => setHelp(false)}>
            Close
          </button>
        </div>
      </div>
    </Modal>
  );
}

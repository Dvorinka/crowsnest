import {
  IconAlertTriangle,
  IconCheck,
  IconDeviceDesktop,
  IconDots,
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
import { lazy, Suspense, useEffect, useMemo, useRef, useState, type ReactNode } from "react";
import { NavLink, Link, Outlet, useLocation, useNavigate, useSearchParams } from "react-router";
import { useQuery, useQueryClient } from "@tanstack/react-query";

import { api } from "@/api/client";
import { keys as queryKeys, useDomains, useEntities, useHosts, useIncidents, useLogout, useMe, useMonitors, useProjectModules, useTelemetryStatus, useWorkspaces } from "@/api/hooks/core";
import type { Incident, Project } from "@/api/hooks";
import { PrefsProvider, usePrefs } from "@/components/prefs";
import { useChangeEventsStream, useHealth } from "@/api/hooks";
import { QueryState } from "@/components/query-state";
import { SkipLink } from "@/components/skip-link";
import { angle, Av, EmptyState, Mark, Pennant, Seg, StatusPill, type Status } from "@/components/pennant/kit";
import { ConfirmDialog, Modal, Toasts } from "@/components/pennant/overlay";
import { AppProvider, ClockProvider, ENVIRONMENTS, RANGES, useApp } from "@/components/pennant/state";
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
import { domainEntities, monitorEntity, hostEntity } from "@/lib/entities";
import { useTranslate } from "@/lib/i18n";

import { NAV, moduleById, moduleForPath, navItems, useModuleEnabled, useModules, visible, visibleNavGroups, type ModuleId } from "@/lib/modules";

const Palette = lazy(() => import("@/components/pennant/Palette").then((m) => ({ default: m.Palette })));
const Inspector = lazy(() => import("@/components/pennant/Inspector").then((m) => ({ default: m.Inspector })));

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
  "/dashboards": { live: true },
  "/events": { ranged: true },


  "/logs": { ranged: true },
  "/traces": { ranged: true },
  "/issues": { scope: "components.scope.last24h" },
  "/sessions": { scope: "components.scope.last24h" },
  "/analytics": { scope: "components.scope.last30d" },
};

const flagHex: Record<Status, string> = { up: "#22c55e", warn: "#f7b32b", down: "#ff5a52", off: "#8a958d" }; // design-ok(raw-colour): Favicon data URL has no access to the page tokens.
/** The favicon flies the worst open state, like the pennant everywhere else. */
function favicon(s: Status) {
  const svg = `<svg xmlns="http://www.w3.org/2000/svg" viewBox="0 0 48 48"><style>.i{fill:#0a0a0a}@media (prefers-color-scheme:dark){.i{fill:#fafafa}}</style><g transform="rotate(${angle[s]} 24 6)"><path d="M24 5 Q34 3 42 8 Q34 13 24 16 Z" fill="${flagHex[s]}"/></g><rect x="21" y="3" width="6" height="41" rx="3" class="i"/><path d="M10 20 H38 L34.5 32 H13.5 Z" class="i"/></svg>`; // design-ok(raw-colour): Favicon data URL has no access to the page tokens.
  return `data:image/svg+xml,${encodeURIComponent(svg)}`;
}

export function AppShell() {
  const uptimeEnabled = useModuleEnabled("uptime");
  const domainsEnabled = useModuleEnabled("domains");
  const hostsEnabled = useModuleEnabled("hosts");
  const monitorsQuery = useMonitors(uptimeEnabled);
  const domainsQuery = useDomains(domainsEnabled);
  const incidentsQuery = useIncidents(uptimeEnabled);
  const hostsQuery = useHosts(hostsEnabled);
  const servicesQuery = useEntities("service");
  const monitors = monitorsQuery.data;
  const domains = domainsQuery.data;
  const hosts = hostsQuery.data;
  const services = servicesQuery.data;
  const entities = useMemo(() => {
    const svcEntities = (services ?? []).map((s) => ({
      id: `service:${s.id}`,
      kind: "service" as const,
      name: s.name,
      sub: s.key,
      status: "off" as Status,
      value: "tracked",
      metric: "Entity",
      series: [] as number[],
      unit: (v: number) => String(v),
      facts: [["Key", s.key] as [string, string]],
      href: `/entities/${encodeURIComponent(s.id)}`,
    }));
    return [
      ...(uptimeEnabled ? (monitors ?? []).map(monitorEntity) : []),
      ...(domainsEnabled ? (domains ?? []).flatMap(domainEntities) : []),
      ...(hostsEnabled ? (hosts ?? []).map(hostEntity) : []),
      ...svcEntities,
    ];
  }, [monitors, domains, hosts, services, hostsEnabled, uptimeEnabled, domainsEnabled]);
  const loading =
    (uptimeEnabled && (incidentsQuery.isPending || monitorsQuery.isPending)) ||
    (domainsEnabled && domainsQuery.isPending) ||
    (hostsEnabled && hostsQuery.isPending);
  const error = Boolean(
    (uptimeEnabled && (incidentsQuery.error || monitorsQuery.error)) ||
      (domainsEnabled && domainsQuery.error) ||
      (hostsEnabled && hostsQuery.error),
  );
  return (
    <ClockProvider>
      <AppProvider entities={entities}>
        <PrefsProvider>
          <Frame incidents={incidentsQuery.data ?? []} loading={loading} error={error} />
        </PrefsProvider>
      </AppProvider>
    </ClockProvider>
  );
}

function useWorkspaceProjects() {
  const qc = useQueryClient();
  const { toast } = useApp();
  const me = useMe();
  const workspacesQ = useWorkspaces();
  const workspaces = workspacesQ.data ?? [];
  const wsKey = workspaces.map((w) => w.id).join(",");
  const projectsByWsQ = useQuery({
    queryKey: ["switcher-projects", wsKey],
    queryFn: async () => {
      const entries = await Promise.all(
        workspaces.map(async (ws) => {
          const { data } = await api.GET("/workspaces/{workspaceId}/projects", { params: { path: { workspaceId: ws.id } } });
          return [ws.id, data?.projects ?? []] as const;
        }),
      );
      return Object.fromEntries(entries) as Record<string, Project[]>;
    },
    enabled: workspaces.length > 0,
    staleTime: 30_000,
  });

  const activeWsId = me.data?.workspaceId ?? "";
  const activeWsName = me.data?.workspaceName || workspaces.find((w) => w.id === activeWsId)?.name || "Workspace";
  const activeProjectId = me.data?.projectId ?? "";
  const activeProjectName = me.data?.projectName || "Select a project";
  const allProjects = useMemo(() => workspaces.flatMap((ws) => projectsByWsQ.data?.[ws.id] ?? []), [workspaces, projectsByWsQ.data]);

  const switchProject = async (project: Project) => {
    if (project.id === activeProjectId) return;
    // Persisting the selection happens only on this explicit switch (GET /workspaces with the project header).
    try {
      const { error } = await api.GET("/workspaces", { params: { header: { "X-Crowsnest-Project": project.id } } });
      if (error) throw new Error("switch failed");
      // Drop anything still in flight under the previous project so a late response
      // can never land in a cache the new project reads. Query keys are partitioned
      // by project and workspace, so old-key data is never rendered either.
      await qc.cancelQueries();
      await qc.refetchQueries({ queryKey: queryKeys.me });
      await Promise.all([
        qc.invalidateQueries({ queryKey: queryKeys.projectModules(project.id) }),
        qc.invalidateQueries({ queryKey: ["all-project-vitals"] }),
        qc.invalidateQueries({ queryKey: queryKeys.workspaces }),
      ]);
      toast(`Switched to ${project.name}`, { tone: "up" });
    } catch {
      toast("Could not switch project.", { tone: "down" });
    }
  };

  return { workspaces, projectsByWsQ, allProjects, activeWsName, activeProjectId, activeProjectName, switchProject };
}

function Frame({ incidents, loading, error }: { incidents: Incident[]; loading: boolean; error: boolean }) {
  const app = useApp();
  const { prefs } = usePrefs();
  const sidebarRef = useRef<HTMLElement>(null);
  const { pathname } = useLocation();
  const navigate = useNavigate();
  const { t } = useTranslate();
  const [theme, setTheme] = useTheme();
  const wsProjects = useWorkspaceProjects();
  const on = useModules();
  const modulesQuery = useProjectModules();
  const telemetryStatus = useTelemetryStatus();

  const storeMissing = telemetryStatus.isSuccess && telemetryStatus.data?.store?.configured === true && telemetryStatus.data.store.available === false;

  const me = useMe();

  const [params] = useSearchParams();
  const carried = useMemo(() => {
    const keep = new URLSearchParams();
    const r = params.get("range");
    const e = params.get("env");
    if (r) keep.set("range", r);
    if (e) keep.set("env", e);
    const qs = keep.toString();
    return qs ? `?${qs}` : "";
  }, [params]);
  const openIncidents = useMemo(() => incidents.filter((i) => i.state === "open"), [incidents]);
  const open = openIncidents.length;
  const isDark = theme === "dark" || (theme === "system" && typeof document !== "undefined" && document.documentElement.classList.contains("dark"));
  const toggleTheme = () => setTheme(isDark ? "light" : "dark");
  const healthQ = useHealth();
  useChangeEventsStream();
  const browser = useMemo(
    () => browserStatus({ entities: app.entities, incidents, loading, error, health: healthQ.data }),
    [app.entities, incidents, loading, error, healthQ.data],
  );
  const real = app.entities.filter((e) => !e.sample);
  const state: Status = browser.state;
  const label = (id: string, fallback: string) => {
    const v = t(`nav.${id}`);
    return v === `nav.${id}` ? fallback : v;
  };
  const current = navItems.find((item) => pathname === item.to || pathname.startsWith(item.to + "/"));
  const section = current?.parent ?? current?.id;
  const page = current ? label(current.id, current.label) : pathname.startsWith("/entities") ? t("components.palette.entities") : undefined;
  const siblings = navItems.filter((item) => (item.id === section || item.parent === section) && visible(item, on));
  const groups = visibleNavGroups(on, { storeMissing });
  const primary = groups.flatMap(({ items }) => items).filter((item) => ["home", "sites", "hosts", "incidents"].includes(item.id));
  const meta = pathname === "/metrics" && ["alerts", "targets", "cardinality"].includes(params.get("view") ?? "") ? {} : META[pathname] ?? {};
  const blocked = moduleForPath(pathname);
  const blockedOn = blocked ? on.has(blocked) : true;

  useEffect(() => {
    document.title = browserTitle(page, browser);
    const link = document.querySelector<HTMLLinkElement>("link[rel=icon]");
    if (link) link.href = favicon(state);
  }, [page, browser, state]);

  const { setDrawer, inspect } = app;
  const [paletteLoaded, setPaletteLoaded] = useState(false);
  const [inspectorLoaded, setInspectorLoaded] = useState(false);
  useEffect(() => {
    if (app.palette) setPaletteLoaded(true);
  }, [app.palette]);
  useEffect(() => {
    if (app.inspected) setInspectorLoaded(true);
  }, [app.inspected]);
  const prevPathRef = useRef(pathname);
  const routeActionsRef = useRef({ setDrawer, inspect });
  routeActionsRef.current = { setDrawer, inspect };
  useEffect(() => {
    if (prevPathRef.current === pathname) return;
    prevPathRef.current = pathname;
    routeActionsRef.current.setDrawer(false);
    if (!params.has("entity")) routeActionsRef.current.inspect(null);
    window.scrollTo(0, 0);
  }, [pathname]);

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
  const hostsReal = real.filter((e) => e.kind === "host");
  const downHosts = hostsReal.filter((e) => e.status === "down" || e.status === "warn").length;
  if (downHosts) tails["/hosts"] = { status: worst(hostsReal), text: String(downHosts) };

  if (badChecks + badDoms) tails["/sites"] = { status: worst([...checks, ...doms]), text: String(badChecks + badDoms) };
  const activeProject = me.data?.projectName || "";

  return (
    <div className={app.railed ? "shell railed" : "shell"}>
      <SkipLink />
      {app.drawer && <div className="scrim nav-scrim" onClick={() => app.setDrawer(false)} aria-hidden="true" />}
      <aside id="app-sidebar" ref={sidebarRef} className={app.drawer ? "side open" : "side"} aria-label="Sidebar" role={app.drawer ? "dialog" : undefined} aria-modal={app.drawer ? true : undefined} tabIndex={-1}>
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
        <ProjectSwitcher data={wsProjects} />
        <button type="button" className="search" onClick={() => app.setPalette(true)} title="Search  Ctrl K">
          <IconSearch size={15} />
          <span>{t("nav.search")}</span>
          <kbd>Ctrl K</kbd>
        </button>
        <nav className="nav" aria-label={t("common.mainNav")}>
          {(() => {
            const all = groups.flatMap(({ items }) => items);
            const pinned = prefs.pinnedNav.map((id) => all.find((it) => it.id === id)).filter((it): it is (typeof all)[number] => Boolean(it));
            const rest = groups.map(({ index: gi, group: g, items }) => ({
              index: gi, group: g,
              items: items.filter((it) => !prefs.pinnedNav.includes(it.id)),
            })).filter(({ items }) => items.length > 0);
            return (
              <>
                {pinned.length > 0 && (
                  <div className="nav-g nav-pinned">
                    {(() => {
                      const key = "daily.pinnedNav";
                      const v = t(key);
                      return <div className="nav-h">{v === key ? "Pinned" : v}</div>;
                    })()}
                    {pinned.map((it) => (
                      <NavRow key={it.to} to={it.to + carried} active={it.id === section} icon={<it.icon size={17} stroke={1.6} className="ico" />} label={label(it.id, it.label)} tail={tails[it.to]} railed={app.railed} />
                    ))}
                  </div>
                )}
                {rest.map(({ index: gi, group: g, items }) => (
                  <div className="nav-g" key={gi}>
                    {g.label && <div className="nav-h">{label(g.id ?? "", g.label)}</div>}
                    {items.map((it) => (
                      <NavRow key={it.to} to={it.to + carried} active={it.id === section} icon={<it.icon size={17} stroke={1.6} className="ico" />} label={label(it.id, it.label)} tail={tails[it.to]} railed={app.railed} />
                    ))}
                  </div>
                ))}
              </>
            );
          })()}
        </nav>
        <div className="side-foot">
          {NAV.filter((g) => g.foot).flatMap((g) => g.items).map((it) => (
            <NavRow key={it.to} to={it.to} icon={<it.icon size={17} stroke={1.6} className="ico" />} label={label(it.id, it.label)} railed={app.railed} />
          ))}
          <Account theme={theme} setTheme={setTheme} />
        </div>
      </aside>
      <main className="main" id="main" tabIndex={-1} inert={app.drawer ? true : undefined}>
        <div className="top">
          <button type="button" className="icon-btn menu-btn" onClick={() => app.setDrawer(true)} aria-label="Open menu" aria-expanded={app.drawer} aria-controls="app-sidebar">
            <IconMenu2 size={19} />
          </button>
          <div className="crumb">
            {activeProject && <span className="crumb-project">{activeProject}</span>}
            {page && (
              <>
                <span className="crumb-ws">/</span>
                <b>{page}</b>
              </>
            )}
          </div>
          <span className="grow" />
          {(pathname === "/events" || pathname === "/dashboards") && (
            <Seg
              size="sm"
              items={ENVIRONMENTS.map((e) => ({ value: e, label: e === "all" ? "All env" : e === "production" ? "Prod" : "Staging" }))}
              value={app.env}
              onChange={app.setEnv}
              label="Environment"
            />
          )}
          {meta.ranged ? <Seg items={RANGES} value={app.range} onChange={app.setRange} label={t("components.scope.timeRange")} /> : meta.scope ? <span className="scope">{t(meta.scope)}</span> : null}
          {meta.live && (
            <button type="button" className="live" aria-pressed={app.live} onClick={() => app.setLive(!app.live)} title={app.live ? t("common.pauseLive") : t("common.resumeLive")}>
              <i />
              {app.live ? t("common.live") : t("common.paused")}
            </button>
          )}
          {pathname !== "/" && browser.openCount > 0 && !loading && !error && (
            <Link to="/" className="top-status">
              <StatusPill status={browser.state}>{t("nav.statusNeeds", { count: browser.openCount })}</StatusPill>
            </Link>
          )}
          <button type="button" className="icon-btn" onClick={toggleTheme} aria-label={isDark ? t("auth.themeLight") : t("auth.themeDark")}>
            {isDark ? <IconSun size={18} /> : <IconMoon size={18} />}
          </button>
          <button type="button" className="icon-btn top-help" onClick={() => app.setHelp(true)} aria-label={t("common.keyboardShortcuts")} title={`${t("common.keyboardShortcuts")}  ?`}>
            <IconKeyboard size={17} />
          </button>
        </div>
        {siblings.length > 1 && (
          <nav className="section-tabs" aria-label={t("common.mainNav")}>
            {siblings.map((item) => <NavLink key={item.id} to={item.to + carried}><item.icon size={16} />{item.id === "sites" ? t("daily.allSites") : item.id === "metrics" ? t("daily.explore") : label(item.id, item.label)}</NavLink>)}
          </nav>
        )}
        <div className="page-wrap">
          {blocked && modulesQuery.isPending ? (
            <QueryState loading error={null}>{null}</QueryState>
          ) : blocked && !blockedOn ? (
            <ModuleBlocked module={blocked} />
          ) : (
            <Suspense fallback={<div className="page"><h1 className="sr-only">{t("common.loading")}</h1><QueryState loading error={null}>{null}</QueryState></div>}>
              <Outlet />
            </Suspense>
          )}
        </div>
      </main>
      <nav className="phone-nav" aria-label={t("common.mainNav")} inert={app.drawer || undefined}>
        {primary.map((item) => (
          <Link key={item.id} to={item.to + carried} aria-current={section === item.id ? "page" : undefined}>
            <item.icon size={20} />{label(item.id, item.label)}
          </Link>
        ))}
        <button type="button" onClick={() => app.setDrawer(true)} aria-controls="app-sidebar" aria-expanded={app.drawer}>
          <IconDots size={20} />{t("nav.more")}
        </button>
      </nav>
      {inspectorLoaded && (
        <Suspense fallback={null}>
          <Inspector />
        </Suspense>
      )}
      {paletteLoaded && (
        <Suspense fallback={null}>
          <Palette
            extras={{
              projects: wsProjects.allProjects,
              activeProjectId: wsProjects.activeProjectId,
              onSwitchProject: (p) => void wsProjects.switchProject(p),
              openIncidents,
              isDark,
              onToggleTheme: toggleTheme,
            }}
          />
        </Suspense>
      )}
      <Help />
      <Toasts />
      <ConfirmDialog />
    </div>
  );
}

function ModuleBlocked({ module }: { module: ModuleId }) {
  const { t } = useTranslate();
  const def = moduleById[module];
  const title = t("common.moduleOffTitle", { module: def.label });
  return (
    <EmptyState
      icon={IconAlertTriangle}
      title={title}
      headingLevel="h1"
      action={
        <div className="mt-2.5 flex flex-wrap items-center justify-center gap-2">
          <Link className="btn sm" to="/">
            {t("common.backHome")}
          </Link>
          <Link className="btn sm ghost" to="/settings?tab=modules">
            {t("common.moduleSettings")}
          </Link>
        </div>
      }
    >
      {t("common.moduleOffBody", { module: def.label.toLowerCase() })}
    </EmptyState>
  );
}

function NavRow({ to, icon, label, tail, railed, active }: { active?: boolean; to: string; icon: ReactNode; label: string; tail?: { status: Status; text?: string }; railed: boolean }) {
  return (
    <NavLink to={to} end aria-label={railed ? label : undefined} data-active={active || undefined} title={railed ? label : undefined}>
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

/** Workspace and project switcher. Initializes from /me, lists all projects directly, and persists deliberate switches server-side. */
function ProjectSwitcher({ data }: { data: ReturnType<typeof useWorkspaceProjects> }) {
  const { t } = useTranslate();
  const { workspaces, projectsByWsQ, activeWsName, activeProjectId, activeProjectName, switchProject } = data;

  return (
    <DropdownMenu>
      <DropdownMenuTrigger
        render={
          <button type="button" className="ws" title={`${activeWsName}, ${activeProjectName}`}>
            <span className="ws-mark">{activeWsName.slice(0, 1).toUpperCase()}</span>
            <span className="ws-t" style={{ flex: 1 }}>
              <b>{activeWsName}</b>
              <span>{activeProjectName}</span>
            </span>
            <IconSelector size={16} className="muted ws-sel" />
          </button>
        }
      />
      <DropdownMenuContent align="start" className="w-64">
        {workspaces.map((ws) => {
          const list = projectsByWsQ.data?.[ws.id] ?? [];
          return (
            <DropdownMenuGroup key={ws.id}>
              <DropdownMenuLabel>{ws.name}</DropdownMenuLabel>
              {projectsByWsQ.isPending ? (
                <div className="px-3 py-1 text-xs text-text-3">{t("common.loadingProjects")}</div>
              ) : list.length ? (
                list.map((p) => (
                  <DropdownMenuItem key={p.id} onClick={() => void switchProject(p)}>
                    <span className="inline-flex size-4 shrink-0 items-center justify-center">
                      {activeProjectId === p.id ? <IconCheck size={14} /> : null}
                    </span>
                    <span className="truncate">{p.name}</span>
                  </DropdownMenuItem>
                ))
              ) : (
                <div className="px-3 py-1 text-xs text-text-3">{t("common.noProjectsYet")}</div>
              )}
            </DropdownMenuGroup>
          );
        })}
        <DropdownMenuSeparator />
        <DropdownMenuItem render={<Link to="/settings?tab=projects" />}>
          {t("common.manageProjects")}
        </DropdownMenuItem>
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
          <button type="button" className="me">
            <span className="sr-only">{t("auth.accountMenu")}: </span>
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
  [["j", "k"], "Next or previous item in lists (Monitors, Domains, Incidents, Inbox, Issues)"],
  [["i"], "Quick-inspect the focused check or domain"],
  [["Enter"], "Open the focused list item"],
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

import {
  IconBell,
  IconCalendarEvent,
  IconDeviceDesktop,
  IconHeartbeat,
  IconLayoutDashboard,
  IconMoon,
  IconPlus,
  IconSearch,
  IconSettings,
  IconSun,
  IconWorld,
  IconWorldWww,
} from "@tabler/icons-react";
import { Command } from "cmdk";
import { useEffect, useState } from "react";
import { NavLink, Outlet, useLocation, useNavigate } from "react-router";

import { Favicon, Mark, StatusDot } from "@/components/status";
import { Button } from "@/components/ui/button";
import { Dialog, DialogContent, DialogTitle } from "@/components/ui/dialog";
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
import { Kbd } from "@/components/ui/kbd";
import { useDomains, useIncidents, useLogout, useMe, useMonitors } from "@/api/hooks";
import { cn } from "@/lib/utils";

export const NAV = [
  { to: "/", label: "Overview", icon: IconLayoutDashboard },
  { to: "/domains", label: "Domains", icon: IconWorld },
  { to: "/monitors", label: "Monitors", icon: IconHeartbeat },
  { to: "/calendar", label: "Calendar", icon: IconCalendarEvent },
  { to: "/settings", label: "Settings", icon: IconSettings },
] as const;

type Theme = "light" | "dark" | "system";

function useTheme() {
  const [theme, setTheme] = useState<Theme>(() => (localStorage.getItem("theme") as Theme | null) ?? "system");
  useEffect(() => {
    const media = matchMedia("(prefers-color-scheme: dark)");
    const apply = () => document.documentElement.classList.toggle("dark", theme === "dark" || (theme === "system" && media.matches));
    apply();
    if (theme === "system") localStorage.removeItem("theme");
    else localStorage.setItem("theme", theme);
    media.addEventListener("change", apply);
    return () => media.removeEventListener("change", apply);
  }, [theme]);
  return [theme, setTheme] as const;
}

export function AppShell() {
  const [paletteOpen, setPaletteOpen] = useState(false);
  const [theme, setTheme] = useTheme();
  const { pathname } = useLocation();
  const incidentsQuery = useIncidents();
  const me = useMe();
  const logout = useLogout();
  const navigate = useNavigate();

  useEffect(() => {
    const onKey = (e: KeyboardEvent) => {
      if ((e.metaKey || e.ctrlKey) && e.key.toLowerCase() === "k") {
        e.preventDefault();
        setPaletteOpen((o) => !o);
      }
    };
    window.addEventListener("keydown", onKey);
    return () => window.removeEventListener("keydown", onKey);
  }, []);
  useEffect(() => {
    window.scrollTo(0, 0);
  }, [pathname]);

  const incidents = incidentsQuery.data ?? [];
  const open = incidents.filter((i) => i.state === "open").length;
  const userName = me.data?.user.name ?? "Account";
  const initials = userName.split(/\s+/).map((part) => part[0]).join("").slice(0, 2).toUpperCase();

  return (
    <div className="min-h-dvh">
      <header className="sticky top-0 z-40 border-b bg-background/80 backdrop-blur">
        <div className="mx-auto flex h-16 max-w-[1280px] items-center gap-3 px-4 md:px-6">
          <NavLink to="/" className="flex items-center gap-2 rounded-md pr-2 outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50">
            <Mark className="size-7" />
            <span className="text-[17px] font-semibold tracking-[-0.045em]">crowsnest</span>
          </NavLink>
          <nav aria-label="Main" className="ml-4 hidden items-center gap-1 lg:flex">
            {NAV.map(({ to, label }) => (
              <NavLink
                key={to}
                to={to}
                end={to === "/"}
                className={({ isActive }) =>
                  cn(
                    "rounded-md px-3 py-1.5 text-[13px] font-medium text-muted-foreground transition-colors hover:bg-muted hover:text-foreground",
                    isActive && "bg-muted text-foreground",
                  )
                }
              >
                {label}
              </NavLink>
            ))}
          </nav>
          <div className="ml-auto flex items-center gap-2">
            <Button
              variant="outline"
              className="h-8 w-9 justify-start gap-2 px-2.5 text-muted-foreground sm:w-56"
              onClick={() => setPaletteOpen(true)}
              aria-label="Search domains, monitors and pages"
            >
              <IconSearch />
              <span className="hidden flex-1 text-left font-normal sm:inline">Search...</span>
              <Kbd className="hidden sm:inline-flex">Ctrl K</Kbd>
            </Button>
            <Button variant="ghost" size="icon-sm" aria-label={`Notifications, ${open} open incidents`} className="relative">
              <IconBell />
              {open > 0 && <span className="absolute top-1.5 right-1.5 size-2 rounded-full bg-red-500 ring-2 ring-background" />}
            </Button>
            <DropdownMenu>
              <DropdownMenuTrigger
                render={
                  <button
                    type="button"
                    aria-label="Account menu"
                    className="inline-flex size-8 cursor-pointer items-center justify-center rounded-full bg-primary text-[12px] font-semibold text-primary-foreground outline-none focus-visible:ring-[3px] focus-visible:ring-ring/50"
                  >
                    {initials}
                  </button>
                }
              />
              <DropdownMenuContent align="end" className="w-56">
                <DropdownMenuGroup>
                  <DropdownMenuLabel>
                    <div className="font-medium text-foreground">{userName}</div>
                    <div className="text-xs font-normal">{me.data?.user.email ?? "Signed in"}</div>
                  </DropdownMenuLabel>
                </DropdownMenuGroup>
                <DropdownMenuSeparator />
                <DropdownMenuRadioGroup value={theme} onValueChange={(v) => setTheme(v as Theme)}>
                  <DropdownMenuRadioItem value="light">
                    <IconSun /> Light
                  </DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="dark">
                    <IconMoon /> Dark
                  </DropdownMenuRadioItem>
                  <DropdownMenuRadioItem value="system">
                    <IconDeviceDesktop /> System
                  </DropdownMenuRadioItem>
                </DropdownMenuRadioGroup>
                <DropdownMenuSeparator />
                <DropdownMenuItem onClick={() => logout.mutate(undefined, { onSuccess: () => navigate("/login", { replace: true }) })}>Sign out</DropdownMenuItem>
              </DropdownMenuContent>
            </DropdownMenu>
          </div>
        </div>
        <nav aria-label="Main" className="mx-auto flex max-w-[1280px] gap-1 overflow-x-auto px-4 pb-2 lg:hidden">
          {NAV.map(({ to, label, icon: Icon }) => (
            <NavLink
              key={to}
              to={to}
              end={to === "/"}
              className={({ isActive }) =>
                cn(
                  "inline-flex shrink-0 items-center gap-1.5 rounded-md px-2.5 py-1.5 text-[13px] font-medium text-muted-foreground",
                  isActive && "bg-muted text-foreground",
                )
              }
            >
              <Icon className="size-4" aria-hidden />
              {label}
            </NavLink>
          ))}
        </nav>
      </header>
      <main className="mx-auto max-w-[1280px] px-4 py-8 md:px-6">
        <Outlet />
      </main>
      <Palette open={paletteOpen} onOpenChange={setPaletteOpen} onTheme={setTheme} />
    </div>
  );
}

const itemClass =
  "flex cursor-pointer items-center gap-3 rounded-md px-3 py-2 text-[13px] data-[selected=true]:bg-muted [&_svg]:size-4 [&_svg]:text-muted-foreground";
const groupClass =
  "[&_[cmdk-group-heading]]:px-3 [&_[cmdk-group-heading]]:pt-3 [&_[cmdk-group-heading]]:pb-1 [&_[cmdk-group-heading]]:text-[10px] [&_[cmdk-group-heading]]:tracking-[0.08em] [&_[cmdk-group-heading]]:text-muted-foreground [&_[cmdk-group-heading]]:uppercase";

function Palette({ open, onOpenChange, onTheme }: { open: boolean; onOpenChange: (o: boolean) => void; onTheme: (t: Theme) => void }) {
  const navigate = useNavigate();
  const domains = useDomains().data ?? [];
  const monitors = useMonitors().data ?? [];
  const go = (to: string) => {
    onOpenChange(false);
    void navigate(to);
  };
  return (
    <Dialog open={open} onOpenChange={onOpenChange}>
      <DialogContent showCloseButton={false} className="top-[-10vh] gap-0 p-0 sm:max-w-xl">
        <DialogTitle className="sr-only">Search</DialogTitle>
        <Command loop>
          <div className="flex items-center gap-2 border-b px-4">
            <IconSearch className="size-4 text-muted-foreground" aria-hidden />
            <Command.Input
              autoFocus
              placeholder="Search domains, monitors, pages..."
              className="h-12 flex-1 bg-transparent text-sm outline-none placeholder:text-muted-foreground"
            />
          </div>
          <Command.List className="max-h-[min(60vh,420px)] overflow-y-auto p-2">
            <Command.Empty className="px-3 py-8 text-center text-muted-foreground">Nothing matches.</Command.Empty>
            <Command.Group heading="Go to" className={groupClass}>
              {NAV.map(({ to, label, icon: Icon }) => (
                <Command.Item key={to} value={`go ${label}`} onSelect={() => go(to)} className={itemClass}>
                  <Icon aria-hidden /> {label}
                </Command.Item>
              ))}
              <Command.Item value="go status page public" onSelect={() => go("/status/tdvorak")} className={itemClass}>
                <IconWorldWww aria-hidden /> Public status page
              </Command.Item>
            </Command.Group>
            <Command.Group heading="Domains" className={groupClass}>
              {domains.map((item) => (
                <Command.Item key={item.domain.name} value={`domain ${item.domain.name}`} onSelect={() => go(`/domains/${item.domain.name}`)} className={itemClass}>
                  <Favicon domain={item.domain.name} /> <span className="font-mono">{item.domain.name}</span>
                </Command.Item>
              ))}
            </Command.Group>
            <Command.Group heading="Monitors" className={groupClass}>
              {monitors.map((m) => (
                <Command.Item key={m.id} value={`monitor ${m.name} ${m.target}`} onSelect={() => go(`/monitors/${m.id}`)} className={itemClass}>
                  <StatusDot status={m.status} /> {m.name}
                  <span className="ml-auto truncate font-mono text-xs text-muted-foreground">{m.target}</span>
                </Command.Item>
              ))}
            </Command.Group>
            <Command.Group heading="Actions" className={groupClass}>
              <Command.Item value="add domain" onSelect={() => go("/domains?add=1")} className={itemClass}>
                <IconPlus aria-hidden /> Add domain
              </Command.Item>
              <Command.Item value="theme dark" onSelect={() => (onTheme("dark"), onOpenChange(false))} className={itemClass}>
                <IconMoon aria-hidden /> Dark theme
              </Command.Item>
              <Command.Item value="theme light" onSelect={() => (onTheme("light"), onOpenChange(false))} className={itemClass}>
                <IconSun aria-hidden /> Light theme
              </Command.Item>
            </Command.Group>
          </Command.List>
        </Command>
      </DialogContent>
    </Dialog>
  );
}

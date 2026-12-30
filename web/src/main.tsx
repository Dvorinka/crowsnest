import "./index.css";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { lazy, StrictMode, Suspense } from "react";
import { createRoot } from "react-dom/client";
import { createBrowserRouter, Navigate, RouterProvider } from "react-router";

import { useAuthState } from "@/api/hooks/core";
import { AppShell } from "@/components/app-shell";
import { QueryState } from "@/components/query-state";
import { I18nProvider } from "@/lib/i18n";
import { LoginPage, SetupPage } from "@/pages/auth";
import { NotFound } from "@/pages/not-found";

const AlertsPage = lazy(() => import("@/pages/alerts").then((m) => ({ default: m.AlertsPage })));
const Overview = lazy(() => import("@/pages/overview").then((m) => ({ default: m.Overview })));
const AnalyticsPage = lazy(() => import("@/pages/analytics").then((m) => ({ default: m.AnalyticsPage })));
const CalendarPage = lazy(() => import("@/pages/calendar").then((m) => ({ default: m.CalendarPage })));
const DashboardsPage = lazy(() => import("@/pages/dashboards").then((m) => ({ default: m.DashboardsPage })));
const PublicDashboardPage = lazy(() => import("@/pages/dashboards").then((m) => ({ default: m.PublicDashboardPage })));
const DomainReport = lazy(() => import("@/pages/domain-report").then((m) => ({ default: m.DomainReport })));
const DomainsPage = lazy(() => import("@/pages/domains").then((m) => ({ default: m.DomainsPage })));
const EntitiesPage = lazy(() => import("@/pages/entities").then((m) => ({ default: m.EntitiesPage })));
const EntityDetailPage = lazy(() => import("@/pages/entity-detail").then((m) => ({ default: m.EntityDetailPage })));
const EventsPage = lazy(() => import("@/pages/events").then((m) => ({ default: m.EventsPage })));
const FlagsPage = lazy(() => import("@/pages/flags").then((m) => ({ default: m.FlagsPage })));
const HostDetailPage = lazy(() => import("@/pages/host-detail").then((m) => ({ default: m.HostDetailPage })));
const HostsPage = lazy(() => import("@/pages/hosts").then((m) => ({ default: m.HostsPage })));
const InboxPage = lazy(() => import("@/pages/inbox").then((m) => ({ default: m.InboxPage })));
const IncidentsPage = lazy(() => import("@/pages/incidents").then((m) => ({ default: m.IncidentsPage })));
const IncidentDetail = lazy(() => import("@/pages/incidents").then((m) => ({ default: m.IncidentDetail })));
const IntegrationsPage = lazy(() => import("@/pages/integrations").then((m) => ({ default: m.IntegrationsPage })));
const IssuesPage = lazy(() => import("@/pages/issues").then((m) => ({ default: m.IssuesPage })));
const LogsPage = lazy(() => import("@/pages/logs").then((m) => ({ default: m.LogsPage })));
const MetricsPage = lazy(() => import("@/pages/metrics").then((m) => ({ default: m.MetricsPage })));
const MonitorDetail = lazy(() => import("@/pages/monitor-detail").then((m) => ({ default: m.MonitorDetail })));
const MonitorsPage = lazy(() => import("@/pages/monitors").then((m) => ({ default: m.MonitorsPage })));
const SitesPage = lazy(() => import("@/pages/sites").then((m) => ({ default: m.SitesPage })));
const ServicesPage = lazy(() => import("@/pages/services").then((m) => ({ default: m.ServicesPage })));
const SessionsPage = lazy(() => import("@/pages/sessions").then((m) => ({ default: m.SessionsPage })));
const SettingsPage = lazy(() => import("@/pages/settings").then((m) => ({ default: m.SettingsPage })));
const StatusPage = lazy(() => import("@/pages/status-page").then((m) => ({ default: m.StatusPage })));
const StatusPagesPage = lazy(() => import("@/pages/status-pages").then((m) => ({ default: m.StatusPagesPage })));
const TracesPage = lazy(() => import("@/pages/traces").then((m) => ({ default: m.TracesPage })));

function bootLabel(what: string) {
  const czech = typeof localStorage !== "undefined" && localStorage.getItem("crowsnest_lang") === "cs";
  if (czech) {
    if (what === "crowsnest") return "Načítání crowsnest";
    if (what === "dashboard") return "Načítání nástěnky";
    return "Načítání stavové stránky";
  }
  return `Loading ${what}`;
}

function RequireAuth() {
  const state = useAuthState();
  if (state.isPending) return <main className="grid min-h-dvh w-full min-w-0 place-items-center px-4"><h1 className="sr-only">{bootLabel("crowsnest")}</h1><QueryState loading error={null}>{null}</QueryState></main>;
  if (state.data?.needsSetup) return <Navigate to="/setup" replace />;
  if (!state.data?.authenticated) return <Navigate to="/login" replace />;
  return <AppShell />;
}

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: 1, staleTime: 10_000, refetchOnWindowFocus: false },
  },
});

const router = createBrowserRouter([  {
    element: <RequireAuth />,
    children: [
      { path: "/", element: <Overview /> },
      // Respond
      { path: "/inbox", element: <InboxPage /> },
      { path: "/issues", element: <IssuesPage /> },
      { path: "/incidents", element: <IncidentsPage /> },
      { path: "/incidents/:id", element: <IncidentDetail /> },
      // Monitor
      { path: "/sites", element: <SitesPage /> },
      { path: "/services", element: <ServicesPage /> },
      { path: "/monitors", element: <MonitorsPage /> },
      { path: "/monitors/:id", element: <MonitorDetail /> },
      { path: "/domains", element: <DomainsPage /> },
      { path: "/domains/:name", element: <DomainReport /> },
      { path: "/entities", element: <EntitiesPage /> },
      { path: "/entities/:id", element: <EntityDetailPage /> },
      { path: "/hosts", element: <HostsPage /> },
      { path: "/hosts/:id", element: <HostDetailPage /> },
      { path: "/calendar", element: <CalendarPage /> },
      // Explore
      { path: "/logs", element: <LogsPage /> },
      { path: "/traces", element: <TracesPage /> },
      { path: "/metrics", element: <MetricsPage /> },
      { path: "/events", element: <EventsPage /> },
      { path: "/flags", element: <FlagsPage /> },
      { path: "/dashboards", element: <DashboardsPage /> },
      // Product
      { path: "/sessions", element: <SessionsPage /> },
      { path: "/analytics", element: <AnalyticsPage /> },
      // Share, and the footer
      { path: "/status-pages", element: <StatusPagesPage /> },
      { path: "/alerts", element: <AlertsPage /> },
      { path: "/integrations", element: <IntegrationsPage /> },
      { path: "/settings", element: <SettingsPage /> },
      { path: "*", element: <NotFound /> },
    ],
  },
  { path: "/login", element: <LoginPage /> },
  { path: "/setup", element: <SetupPage /> },
  {
    path: "/tv/:token",
    element: (
      <Suspense fallback={<main className="grid min-h-dvh w-full min-w-0 place-items-center px-4"><h1 className="sr-only">{bootLabel("dashboard")}</h1><QueryState loading error={null}>{null}</QueryState></main>}>
        <PublicDashboardPage />
      </Suspense>
    ),
  },
  {
    path: "/status/:slug",
    element: (
      <Suspense fallback={<main className="grid min-h-dvh w-full min-w-0 place-items-center px-4"><h1 className="sr-only">{bootLabel("status page")}</h1><QueryState loading error={null}>{null}</QueryState></main>}>
        <StatusPage />
      </Suspense>
    ),
  },
]);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <I18nProvider>
        <RouterProvider router={router} />
      </I18nProvider>
    </QueryClientProvider>
  </StrictMode>,
);

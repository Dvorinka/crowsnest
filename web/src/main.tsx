import "./index.css";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { createBrowserRouter, Navigate, RouterProvider } from "react-router";

import { useAuthState } from "@/api/hooks";
import { AppShell } from "@/components/app-shell";
import { QueryState } from "@/components/query-state";
import { TooltipProvider } from "@/components/ui/tooltip";
import { I18nProvider } from "@/lib/i18n";
import { AlertsPage } from "@/pages/alerts";
import { AnalyticsPage } from "@/pages/analytics";
import { CalendarPage } from "@/pages/calendar";
import { DashboardsPage } from "@/pages/dashboards";
import { DomainReport } from "@/pages/domain-report";
import { DomainsPage } from "@/pages/domains";
import { EventsPage } from "@/pages/events";
import { HostsPage } from "@/pages/hosts";
import { InboxPage } from "@/pages/inbox";
import { IncidentDetail, IncidentsPage } from "@/pages/incidents";
import { IntegrationsPage } from "@/pages/integrations";
import { IssuesPage } from "@/pages/issues";
import { LogsPage } from "@/pages/logs";
import { MetricsPage } from "@/pages/metrics";
import { MonitorDetail } from "@/pages/monitor-detail";
import { MonitorsPage } from "@/pages/monitors";
import { NotFound } from "@/pages/not-found";
import { Overview } from "@/pages/overview";
import { ServicesPage } from "@/pages/services";
import { SessionsPage } from "@/pages/sessions";
import { SettingsPage } from "@/pages/settings";
import { LoginPage, SetupPage } from "@/pages/auth";
import { StatusPage } from "@/pages/status-page";
import { StatusPagesPage } from "@/pages/status-pages";
import { TracesPage } from "@/pages/traces";


function RequireAuth() {
  const state = useAuthState();
  if (state.isPending) return <main className="grid min-h-dvh place-items-center"><QueryState loading error={null}>{null}</QueryState></main>;
  if (state.data?.needsSetup) return <Navigate to="/setup" replace />;
  if (!state.data?.authenticated) return <Navigate to="/login" replace />;
  return <AppShell />;
}

const queryClient = new QueryClient({
  defaultOptions: {
    queries: { retry: 1, refetchOnWindowFocus: true },
  },
});

const router = createBrowserRouter([
  {
    element: <RequireAuth />,
    children: [
      { path: "/", element: <Overview /> },
      // Respond
      { path: "/inbox", element: <InboxPage /> },
      { path: "/issues", element: <IssuesPage /> },
      { path: "/incidents", element: <IncidentsPage /> },
      { path: "/incidents/:id", element: <IncidentDetail /> },
      // Monitor
      { path: "/services", element: <ServicesPage /> },
      { path: "/monitors", element: <MonitorsPage /> },
      { path: "/monitors/:id", element: <MonitorDetail /> },
      { path: "/domains", element: <DomainsPage /> },
      { path: "/domains/:name", element: <DomainReport /> },
      { path: "/hosts", element: <HostsPage /> },
      { path: "/calendar", element: <CalendarPage /> },
      // Explore
      { path: "/logs", element: <LogsPage /> },
      { path: "/traces", element: <TracesPage /> },
      { path: "/metrics", element: <MetricsPage /> },
      { path: "/events", element: <EventsPage /> },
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
  { path: "/status/:slug", element: <StatusPage /> },
]);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <QueryClientProvider client={queryClient}>
      <TooltipProvider>
        <I18nProvider>
          <RouterProvider router={router} />
        </I18nProvider>
      </TooltipProvider>
    </QueryClientProvider>
  </StrictMode>,
);

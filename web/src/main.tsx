import "./index.css";

import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { createBrowserRouter, Navigate, RouterProvider } from "react-router";

import { useAuthState } from "@/api/hooks";
import { AppShell } from "@/components/app-shell";
import { QueryState } from "@/components/query-state";
import { TooltipProvider } from "@/components/ui/tooltip";
import { CalendarPage } from "@/pages/calendar";
import { DomainReport } from "@/pages/domain-report";
import { DomainsPage } from "@/pages/domains";
import { MonitorDetail } from "@/pages/monitor-detail";
import { MonitorsPage } from "@/pages/monitors";
import { NotFound } from "@/pages/not-found";
import { Overview } from "@/pages/overview";
import { SettingsPage } from "@/pages/settings";
import { LoginPage, SetupPage } from "@/pages/auth";
import { StatusPage } from "@/pages/status-page";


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
      { path: "/domains", element: <DomainsPage /> },
      { path: "/domains/:name", element: <DomainReport /> },
      { path: "/monitors", element: <MonitorsPage /> },
      { path: "/monitors/:id", element: <MonitorDetail /> },
      { path: "/calendar", element: <CalendarPage /> },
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
        <RouterProvider router={router} />
      </TooltipProvider>
    </QueryClientProvider>
  </StrictMode>,
);

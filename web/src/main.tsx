import "./index.css";

import { StrictMode } from "react";
import { createRoot } from "react-dom/client";
import { createBrowserRouter, RouterProvider } from "react-router";

import { AppShell } from "@/components/app-shell";
import { TooltipProvider } from "@/components/ui/tooltip";
import { CalendarPage } from "@/pages/calendar";
import { DomainReport } from "@/pages/domain-report";
import { DomainsPage } from "@/pages/domains";
import { MonitorDetail } from "@/pages/monitor-detail";
import { MonitorsPage } from "@/pages/monitors";
import { NotFound } from "@/pages/not-found";
import { Overview } from "@/pages/overview";
import { SettingsPage } from "@/pages/settings";
import { StatusPage } from "@/pages/status-page";

const router = createBrowserRouter([
  {
    element: <AppShell />,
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
  { path: "/status/:slug", element: <StatusPage /> },
]);

createRoot(document.getElementById("root")!).render(
  <StrictMode>
    <TooltipProvider>
      <RouterProvider router={router} />
    </TooltipProvider>
  </StrictMode>,
);

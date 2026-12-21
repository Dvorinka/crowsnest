import type { Status } from "@/components/pennant/kit";
import { statusRank, worstStatus } from "@/lib/browser-status";

export type Kind = "service" | "check" | "host" | "container" | "domain" | "cert";
export type Fact = [label: string, value: string, tone?: Status];

/** Anything crowsnest watches, in one shape, so the field, search and the inspector read every module the same way. */
export type Entity = {
  id: string;
  kind: Kind;
  name: string;
  sub: string;
  status: Status;
  /** Headline figure, shown in tooltips and lists. */
  value: string;
  /** What `series` measures. */
  metric: string;
  /** Oldest first. NaN means no data. */
  series: number[];
  unit: (v: number) => string;
  facts: Fact[];
  /** Why it is not fine, in one sentence. */
  note?: string;
  /** Router path of its one home. */
  href: string;
  parent?: string;
  /** Daily cells, oldest first: u up, w degraded, d down, n no data. */
  days?: string;
  /** Minutes since midnight of the first point and minutes between points; absent when points are check runs, not clock times. */
  t0?: number;
  step?: number;
  /** Comes from sample data because its module is not connected to the API yet. */
  sample?: boolean;
};

export const kinds: { kind: Kind; label: string; one: string; href: string }[] = [
  { kind: "service", label: "Services", one: "Service", href: "/services" },
  { kind: "check", label: "Checks", one: "Check", href: "/monitors" },
  { kind: "host", label: "Hosts", one: "Host", href: "/hosts" },
  { kind: "container", label: "Containers", one: "Container", href: "/hosts" },
  { kind: "domain", label: "Domains", one: "Domain", href: "/domains" },
  { kind: "cert", label: "Certificates", one: "Certificate", href: "/domains" },
];

/** Worst first, then by name. */
export const byStatus = (a: { status: Status; name: string }, b: { status: Status; name: string }) => statusRank[a.status] - statusRank[b.status] || a.name.localeCompare(b.name);
export const isProblem = (e: { status: Status }) => e.status === "down" || e.status === "warn";
export const worst = (list: readonly { status: Status }[]): Status => worstStatus(list);

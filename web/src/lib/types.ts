import type { DomainSummary, Monitor } from "@/api/hooks";

export type Health = DomainSummary["health"];
export type MonitorStatus = Monitor["status"];
export type Bar = NonNullable<Monitor["recent"]>[number];

// Pure helper for the Monitors list average response cell. No runtime imports.

export type AverageLatencyMonitor = {
  status?: string;
  type?: string;
  avgMs?: number | null;
  latency?: number[];
};

/** Paused, push and no-data rows have no measured average and render a dash. */
export function monitorAverageLabel(m: AverageLatencyMonitor): string {
  if (m.status === "paused" || m.type === "push" || m.avgMs == null || !Number.isFinite(m.avgMs)) return "-";
  if (m.latency?.length === 0) return "-";
  return `${m.avgMs} ms`;
}

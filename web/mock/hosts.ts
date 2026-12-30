import type { components } from "../src/api/schema";

type Host = components["schemas"]["Host"];
type Metric = "cpu" | "mem" | "io" | "disk";

export function sampleHosts(project: string): Host[] {
  if (project !== "proj_mock_staging") return [];
  const now = new Date().toISOString();
  return ["edge-01", "web-01", "web-02", "postgres-01", "worker-01", "backup-01"].map((name, i) => ({
    id: "host_mock_" + i, name, role: ["Proxy", "API", "API", "Database", "Queue", "Storage"][i],
    source: i === 3 ? "proxmox" : "agent", status: i === 3 ? "warn" : i === 5 ? "pending" : "up",
    lastSeenAt: i === 5 ? null : now, createdAt: now, updatedAt: now,
    os: "Linux", arch: "amd64", kernel: "", cores: 4, uptimeSeconds: 86400,
    region: "", labels: {}, memoryBytes: 8589934592, agentVersion: "", containerCount: 0,
    latestMetrics: i === 5 ? undefined : {
      cpuPct: [18, 31, 25, 82, 44][i], memPct: [41, 52, 48, 91, 67][i],
      diskPct: [30, 35, 38, 72, 43][i], cpuIOWaitPct: i === 3 ? 9 : 2,
    },
  }));
}

export function sampleHistory(host: Host, metric: Metric) {
  const keys = { cpu: "cpuPct", mem: "memPct", disk: "diskPct", io: "cpuIOWaitPct" } as const;
  const now = host.latestMetrics?.[keys[metric]];
  return Array.from({ length: 72 }, (_, i) => {
    if (now == null || (host.name === "web-02" && i >= 35 && i <= 42)) return null;
    const wave = Math.sin((71 - i) / 5) * Math.cos(i * now);
    return Math.max(0, Math.min(100, Math.round(now + wave * (metric === "cpu" ? 18 : 4))));
  });
}

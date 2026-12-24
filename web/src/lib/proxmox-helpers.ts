// Pure helpers for the Proxmox connection and LXC guest UI.

export type ProxmoxGuestStatus = "running" | "stopped" | "unavailable" | "stale" | "retired" | "unknown";

export type ProxmoxGuestLike = {
  name: string;
  node: string;
  status: string;
  vmid: number;
  cpus: number;
  cpuRatio: number;
  memoryBytes: number;
  maxMemoryBytes: number;
  diskBytes: number;
  maxDiskBytes: number;
  diskScope?: string;
  netInRate?: number | null;
  netOutRate?: number | null;
  diskReadRate?: number | null;
  diskWriteRate?: number | null;
  lastSampleAt?: string | null;
  retiredAt?: string | null;
  uptimeSeconds?: number;
};

export function proxmoxGuestTone(status: string): "up" | "warn" | "down" | "off" {
  switch (status) {
    case "running":
      return "up";
    case "stale":
      return "warn";
    case "unavailable":
      return "down";
    default:
      return "off";
  }
}

export function proxmoxGuestLabel(status: string): string {
  switch (status) {
    case "running":
      return "Running";
    case "stopped":
      return "Stopped";
    case "unavailable":
      return "Unavailable";
    case "stale":
      return "Stale";
    case "retired":
      return "Retired";
    default:
      return "Unknown";
  }
}

export function formatBytes(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value) || value <= 0) return "-";
  const units = ["B", "KiB", "MiB", "GiB", "TiB"];
  let n = value;
  let i = 0;
  while (n >= 1024 && i < units.length - 1) {
    n /= 1024;
    i++;
  }
  return `${n >= 10 || i === 0 ? Math.round(n) : n.toFixed(1)} ${units[i]}`;
}

export function formatRate(value: number | null | undefined): string {
  if (value == null || !Number.isFinite(value) || value < 0) return "-";
  return `${formatBytes(value)}/s`;
}

export function ratioPercent(used: number, limit: number): string {
  if (!Number.isFinite(limit) || limit <= 0) return "-";
  if (!Number.isFinite(used) || used < 0) return "-";
  return `${Math.round(Math.min(100, (used / limit) * 100))}%`;
}

export function cpuPercent(guest: Pick<ProxmoxGuestLike, "cpuRatio">): string {
  if (!Number.isFinite(guest.cpuRatio) || guest.cpuRatio < 0) return "-";
  return `${Math.round(Math.min(100, guest.cpuRatio * 100))}%`;
}

export function parseVmids(raw: string): number[] | null {
  const parts = raw.split(/[,\s]+/).map((s) => s.trim()).filter(Boolean);
  const out: number[] = [];
  for (const part of parts) {
    if (!/^\d+$/.test(part)) return null;
    const n = Number(part);
    if (!Number.isSafeInteger(n) || n <= 0 || n > 999999999) return null;
    if (!out.includes(n)) out.push(n);
  }
  return out;
}

export function freshnessLabel(iso: string | null | undefined, now: number): string {
  if (!iso) return "No sample yet";
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return "No sample yet";
  const diff = Math.max(0, now - t);
  const min = Math.floor(diff / 60_000);
  if (min < 1) return "Fresh now";
  if (min < 60) return `Fresh ${min}m ago`;
  const hr = Math.floor(min / 60);
  if (hr < 24) return `Stale ${hr}h ago`;
  const day = Math.floor(hr / 24);
  return `Stale ${day}d ago`;
}

/** Plain action name for the three allow-listed Proxmox guest actions. */
export function actionLabel(action: string): string {
  switch (action) {
    case "start":
      return "Start";
    case "shutdown":
      return "Shut down";
    case "reboot":
      return "Reboot";
    default:
      return action;
  }
}

/** Impact sentence for the action confirmation dialog. */
export function actionImpact(action: string, name: string, vmid: number, node: string, connection: string): string {
  const target = `CT ${vmid} (${name}) on ${node} in ${connection}`;
  switch (action) {
    case "start":
      return `Start ${target}. The guest and its services will begin running.`;
    case "shutdown":
      return `Shut down ${target} gracefully. Running services inside it will stop.`;
    case "reboot":
      return `Reboot ${target}. Services inside it will be interrupted and come back after the guest restarts.`;
    default:
      return `Run ${action} on ${target}.`;
  }
}

export function isActiveTaskState(state: string): boolean {
  return state === "pending" || state === "running";
}

export function taskStateLabel(state: string): string {
  switch (state) {
    case "pending":
      return "Pending";
    case "running":
      return "Running";
    case "succeeded":
      return "Succeeded";
    case "failed":
      return "Failed";
    case "denied":
      return "Denied";
    case "unknown":
      return "Outcome unknown";
    default:
      return state;
  }
}

export function taskStateTone(state: string): "up" | "warn" | "down" | "off" {
  switch (state) {
    case "succeeded":
      return "up";
    case "pending":
    case "running":
    case "unknown":
      return "warn";
    case "failed":
    case "denied":
      return "down";
    default:
      return "off";
  }
}

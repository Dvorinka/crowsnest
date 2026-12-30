// Pure helpers for the Proxmox connection and LXC guest UI.

import { tr, type Translate } from "./translate.ts";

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

export function proxmoxGuestLabel(status: string, t?: Translate): string {
  switch (status) {
    case "running":
      return tr(t, "hostDetail.guestStatusRunning", "Running");
    case "stopped":
      return tr(t, "hostDetail.guestStatusStopped", "Stopped");
    case "unavailable":
      return tr(t, "hostDetail.guestStatusUnavailable", "Unavailable");
    case "stale":
      return tr(t, "hostDetail.guestStatusStale", "Stale");
    case "retired":
      return tr(t, "hostDetail.guestStatusRetired", "Retired");
    default:
      return tr(t, "hostDetail.guestStatusUnknown", "Unknown");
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

export function freshnessLabel(iso: string | null | undefined, now: number, t?: Translate): string {
  if (!iso) return tr(t, "hostDetail.freshnessNoSample", "No sample yet");
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return tr(t, "hostDetail.freshnessNoSample", "No sample yet");
  const diff = Math.max(0, now - parsed);
  const min = Math.floor(diff / 60_000);
  if (min < 1) return tr(t, "hostDetail.freshnessNow", "Fresh now");
  if (min < 60) return tr(t, "hostDetail.freshnessFresh", "Fresh {{min}}m ago", { min });
  const hr = Math.floor(min / 60);
  if (hr < 24) return tr(t, "hostDetail.freshnessStaleHours", "Stale {{hr}}h ago", { hr });
  const day = Math.floor(hr / 24);
  return tr(t, "hostDetail.freshnessStaleDays", "Stale {{day}}d ago", { day });
}

/** Plain action name for the three allow-listed Proxmox guest actions. */
export function actionLabel(action: string, t?: Translate): string {
  switch (action) {
    case "start":
      return tr(t, "hostDetail.actionStart", "Start");
    case "shutdown":
      return tr(t, "hostDetail.actionShutdown", "Shut down");
    case "reboot":
      return tr(t, "hostDetail.actionReboot", "Reboot");
    default:
      return action;
  }
}

/** Impact sentence for the action confirmation dialog. */
export function actionImpact(action: string, name: string, vmid: number, node: string, connection: string, t?: Translate): string {
  const vars = { action, name, vmid, node, connection };
  switch (action) {
    case "start":
      return tr(
        t,
        "hostDetail.actionImpactStart",
        "Start CT {{vmid}} ({{name}}) on {{node}} in {{connection}}. The guest and its services will begin running.",
        vars,
      );
    case "shutdown":
      return tr(
        t,
        "hostDetail.actionImpactShutdown",
        "Shut down CT {{vmid}} ({{name}}) on {{node}} in {{connection}} gracefully. Running services inside it will stop.",
        vars,
      );
    case "reboot":
      return tr(
        t,
        "hostDetail.actionImpactReboot",
        "Reboot CT {{vmid}} ({{name}}) on {{node}} in {{connection}}. Services inside it will be interrupted and come back after the guest restarts.",
        vars,
      );
    default:
      return tr(t, "hostDetail.actionImpactOther", "Run {{action}} on CT {{vmid}} ({{name}}) on {{node}} in {{connection}}.", vars);
  }
}

export function isActiveTaskState(state: string): boolean {
  return state === "pending" || state === "running";
}

export function taskStateLabel(state: string, t?: Translate): string {
  switch (state) {
    case "pending":
      return tr(t, "hostDetail.taskPending", "Pending");
    case "running":
      return tr(t, "hostDetail.taskRunning", "Running");
    case "succeeded":
      return tr(t, "hostDetail.taskSucceeded", "Succeeded");
    case "failed":
      return tr(t, "hostDetail.taskFailed", "Failed");
    case "denied":
      return tr(t, "hostDetail.taskDenied", "Denied");
    case "unknown":
      return tr(t, "hostDetail.taskUnknown", "Outcome unknown");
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

// Pure helpers for the admin audit log. No runtime imports so the node test runner
// can exercise them directly.

const SENSITIVE_KEY = /secret|token|password|passwd|cookie|authorization/i;

const KIND_LABELS: Record<string, string> = {
  config: "Config",
  mcp_write: "MCP write",
  sql_console: "SQL console",
  proxmox: "Proxmox",
  deletion: "Deletion",
};

/** Defensive complement to server-side redaction: never render secret-like keys. */
export function isSensitiveAuditKey(key: string): boolean {
  return SENSITIVE_KEY.test(key);
}

export function sanitizeAuditMetadata(value: unknown, depth = 0): unknown {
  if (value === undefined || value === null || typeof value === "string" || typeof value === "number" || typeof value === "boolean") return value;
  if (depth >= 6) return "[truncated]";
  if (Array.isArray(value)) return value.slice(0, 50).map((item) => sanitizeAuditMetadata(item, depth + 1));
  if (typeof value === "object") {
    const out: Record<string, unknown> = {};
    for (const [key, item] of Object.entries(value as Record<string, unknown>)) {
      if (isSensitiveAuditKey(key)) continue;
      out[key] = sanitizeAuditMetadata(item, depth + 1);
    }
    return out;
  }
  return String(value);
}

/** Safe JSON summary with a hard length cap. Returns null for empty metadata. */
export function formatAuditMetadata(value: unknown, maxLength = 140): { full: string; summary: string } | null {
  if (value === undefined || value === null) return null;
  let full: string;
  try {
    full = JSON.stringify(sanitizeAuditMetadata(value)) ?? "";
  } catch {
    full = "[unserializable]";
  }
  if (!full || full === "{}" || full === "[]") return null;
  const summary = full.length > maxLength ? `${full.slice(0, Math.max(0, maxLength - 3))}...` : full;
  return { full, summary };
}

export function truncateAuditText(value: string, maxLength = 160): string {
  if (value.length <= maxLength) return value;
  return `${value.slice(0, Math.max(0, maxLength - 3))}...`;
}

export function auditKindLabel(kind: string): string {
  return KIND_LABELS[kind] ?? kind;
}

export function auditStatusTone(status: string): "up" | "warn" | "down" | "off" {
  const value = status.toLowerCase();
  if (/deny|denied|fail|error|reject|forbid|block/.test(value)) return "down";
  if (/warn|pending|queued|retry/.test(value)) return "warn";
  if (/ok|success|succeed|succeeded|allowed|applied|created|deleted|completed|done|executed/.test(value)) return "up";
  return "off";
}

// Pure helpers for the Issues page. Deliberately no runtime imports except the
// pure translator bridge so node --experimental-strip-types can exercise them
// directly in web/tests. The types below structurally mirror the JSON tags in
// internal/store/errors.go (Issue, ErrorEvent, ErrorKey); the page passes API
// objects straight in.

import { tr, type Translate } from "./translate.ts";

export type IssueStatus = "unresolved" | "resolved" | "ignored" | "regressed";

export type IssueLike = {
  id: string;
  title: string;
  culprit: string;
  level: string;
  status: string;
  resolvedInRelease?: string;
  resolvedInNextRelease?: boolean;
  ignoreUntil?: string | null;
  assignedUserId?: string | null;
  firstSeenAt: string;
  lastSeenAt: string;
  eventCount: number;
  userCount: number;
  release?: string;
  environment?: string;
  platform?: string;
  tags?: unknown;
};

export type ErrorEventLike = {
  id: string;
  eventId: string;
  receivedAt: string;
  occurredAt: string;
  level: string;
  message?: string;
  culprit?: string;
  exceptionType?: string;
  exceptionValue?: string;
  release?: string;
  environment?: string;
  transaction?: string;
  stacktrace?: unknown;
  breadcrumbs?: unknown;
  tags?: unknown;
  request?: unknown;
  userContext?: unknown;
  sdk?: unknown;
  payload?: unknown;
};

export type ErrorKeyLike = {
  id: string;
  dsnProjectId: number;
  publicKey: string;
  enabled: boolean;
  rateLimitPerMin: number;
  lastUsedAt?: string | null;
  createdAt: string;
};

export type IssueFilters = {
  status?: IssueStatus | "";
  environment?: string;
  release?: string;
  level?: string;
  search?: string;
  cursor?: string;
  limit?: number;
};

export type StackFrame = {
  fn: string;
  file: string;
  line: number;
  inApp: boolean;
  mapped?: boolean;
  context?: string;
  pre?: string[];
  post?: string[];
};

/** Pennant status word for an issue workflow status. */
export function issueStatusLabel(status: string, t?: Translate): string {
  switch (status) {
    case "unresolved":
      return tr(t, "issues.statusUnresolved", "Unresolved");
    case "resolved":
      return tr(t, "issues.statusResolved", "Resolved");
    case "ignored":
      return tr(t, "issues.statusIgnored", "Ignored");
    case "regressed":
      return tr(t, "issues.statusRegressed", "Regressed");
    default:
      return status;
  }
}

/** Pennant tone for an issue status: open problems hang, resolved flies, ignored is lowered. */
export function issueStatusTone(status: string): "up" | "warn" | "down" | "off" {
  switch (status) {
    case "unresolved":
      return "down";
    case "regressed":
      return "down";
    case "resolved":
      return "up";
    case "ignored":
      return "off";
    default:
      return "off";
  }
}

/** Pennant tone for an error level. */
export function levelTone(level: string): "up" | "warn" | "down" | "off" {
  switch (level) {
    case "fatal":
    case "error":
      return "down";
    case "warning":
    case "warn":
      return "warn";
    case "info":
    case "debug":
      return "off";
    default:
      return "warn";
  }
}

/** Format a 0..1 crash-free ratio as a whole percentage; "-" when absent. */
export function formatPercent(ratio: number): string {
  if (!Number.isFinite(ratio)) return "-";
  const clamped = Math.min(1, Math.max(0, ratio));
  return `${Math.round(clamped * 100)}%`;
}

/** Pennant tone for release health from crash-free session and user ratios. */
export function releaseHealthTone(sessions: number, crashFreeSessions: number, totalUsers: number, crashFreeUsers: number): "up" | "warn" | "down" | "off" {
  if (!Number.isFinite(sessions) || sessions <= 0) return "off";
  const worst = Math.min(
    Number.isFinite(crashFreeSessions) ? crashFreeSessions : 1,
    totalUsers > 0 && Number.isFinite(crashFreeUsers) ? crashFreeUsers : 1,
  );
  if (worst >= 0.99) return "up";
  if (worst >= 0.95) return "warn";
  return "down";
}

/** Format a count for display: 1204 -> "1,204". */
export function formatCount(n: number, locale = "en-US"): string {
  if (!Number.isFinite(n)) return "0";
  return Math.round(n).toLocaleString(locale);
}

/** Relative "x ago" for recent timestamps, absolute date for older ones. */
export function formatWhen(iso: string, now: number, t?: Translate, locale?: string): string {
  const parsed = Date.parse(iso);
  if (Number.isNaN(parsed)) return iso;
  const diffMs = now - parsed;
  if (diffMs < 0) return new Date(parsed).toLocaleString(locale);
  const min = Math.floor(diffMs / 60_000);
  if (min < 1) return tr(t, "issues.whenJustNow", "just now");
  if (min < 60) return tr(t, "issues.whenMinutes", "{{min}}m ago", { min });
  const hr = Math.floor(min / 60);
  if (hr < 24) return tr(t, "issues.whenHours", "{{hr}}h ago", { hr });
  const day = Math.floor(hr / 24);
  if (day < 30) return tr(t, "issues.whenDays", "{{day}}d ago", { day });
  return new Date(parsed).toLocaleDateString(locale);
}

/** Build the query params object for GET /issues from UI filter state. */
export function buildIssueQuery(filters: IssueFilters): Record<string, string | number | undefined> {
  const q: Record<string, string | number | undefined> = {};
  if (filters.status) q.status = filters.status;
  if (filters.environment?.trim()) q.environment = filters.environment.trim();
  if (filters.release?.trim()) q.release = filters.release.trim();
  if (filters.level?.trim()) q.level = filters.level.trim();
  if (filters.search?.trim()) q.search = filters.search.trim();
  if (filters.cursor) q.cursor = filters.cursor;
  q.limit = filters.limit ?? 50;
  return q;
}

/** Stable query-key parts for the issues list cache. */
export function issueQueryKey(filters: IssueFilters): unknown[] {
  return [
    filters.status ?? "",
    filters.environment ?? "",
    filters.release ?? "",
    filters.level ?? "",
    filters.search ?? "",
  ];
}

/** Build a Sentry DSN from its public parts. Never includes a secret. */
export function buildDsn(origin: string, dsnProjectId: number, publicKey: string): string {
  try {
    const u = new URL(origin);
    return `${u.protocol}//${publicKey}@${u.host}/${dsnProjectId}`;
  } catch {
    return `${origin.replace(/\/+$/, "")}/${dsnProjectId}`;
  }
}

export type SdkSnippet = { id: string; label: string; code: string };

/** SDK init snippets for each supported platform, given a DSN. */
export function sdkSnippets(dsn: string, t?: Translate): SdkSnippet[] {
  return [
    {
      id: "browser",
      label: tr(t, "issues.sdkBrowser", "Browser"),
      code: [
        "import * as Sentry from \"@sentry/browser\";",
        "",
        "Sentry.init({",
        `  dsn: "${dsn}",`,
        "  // tracesSampleRate: 1.0,",
        "});",
      ].join("\n"),
    },
    {
      id: "node",
      label: tr(t, "issues.sdkNode", "Node"),
      code: [
        "const Sentry = require(\"@sentry/node\");",
        "",
        "Sentry.init({",
        `  dsn: "${dsn}",`,
        "  // tracesSampleRate: 1.0,",
        "});",
      ].join("\n"),
    },
    {
      id: "python",
      label: tr(t, "issues.sdkPython", "Python"),
      code: [
        "import sentry_sdk",
        "",
        `sentry_sdk.init(dsn="${dsn}")`,
      ].join("\n"),
    },
    {
      id: "go",
      label: tr(t, "issues.sdkGo", "Go"),
      code: [
        "import \"github.com/getsentry/sentry-go\"",
        "",
        "sentry.Init(sentry.ClientOptions{",
        `\tDsn: "${dsn}",`,
        "})",
      ].join("\n"),
    },
  ];
}

/** SDK init snippet for the browser SDK, given a DSN. */
export function sdkSnippet(dsn: string): string {
  return sdkSnippets(dsn)[0]?.code ?? "";
}

/** Clean one source-context line while preserving indentation and tabs. */
function sanitizeContextLine(value: string, maxLen = 300): string {
  const clean = value.replace(/\r/g, "").replace(/[\x00-\x08\x0B\x0C\x0E-\x1F\x7F]/g, "");
  if (clean.length <= maxLen) return clean;
  return `${clean.slice(0, maxLen - 1)}\u2026`;
}

/** Strip control characters and truncate for safe display. Returns "" for non-strings. */
export function sanitizeText(value: unknown, maxLen = 200): string {
  if (typeof value !== "string") return "";
  // Remove control chars except tab/newline, collapse whitespace runs.
  const clean = value.replace(/[\x00-\x08\x0B\x0C\x0E-\x1F\x7F]/g, "").replace(/\s+/g, " ").trim();
  if (clean.length <= maxLen) return clean;
  return `${clean.slice(0, maxLen - 1)}\u2026`;
}

/** Parse a JSON raw message safely. Returns fallback on any failure. */
export function parseJson(raw: unknown, fallback: unknown = null): unknown {
  if (raw == null) return fallback;
  if (typeof raw === "object") return raw;
  if (typeof raw !== "string") return fallback;
  try {
    return JSON.parse(raw);
  } catch {
    return fallback;
  }
}

/** Extract stack frames from a scrubbed stacktrace payload. Safe against malformed input. */
export function summarizeStacktrace(raw: unknown, t?: Translate): StackFrame[] {
  const parsed = parseJson(raw, null);
  if (!parsed || typeof parsed !== "object") return [];
  // Sentry sends { frames: [...] } or a bare array.
  const frames = Array.isArray(parsed)
    ? parsed
    : Array.isArray((parsed as Record<string, unknown>).frames)
      ? ((parsed as Record<string, unknown>).frames as unknown[])
      : [];
  const out: StackFrame[] = [];
  for (const f of frames) {
    if (!f || typeof f !== "object") continue;
    const r = f as Record<string, unknown>;
    const frame: StackFrame = {
      fn: sanitizeText(r.function ?? r.functionName ?? r.method ?? "", 120) || tr(t, "issues.anonymousFunction", "(anonymous)"),
      file: sanitizeText(r.filename ?? r.file ?? r.absPath ?? "", 200),
      line: typeof r.lineno === "number" ? r.lineno : typeof r.lineNo === "number" ? r.lineNo : typeof r.line === "number" ? r.line : 0,
      inApp: r.inApp === true || r.in_app === true,
    };
    if (typeof r.mapped === "boolean") frame.mapped = r.mapped;
    if (typeof r.context_line === "string" && r.context_line.trim()) frame.context = sanitizeContextLine(r.context_line, 300);
    const lines = (v: unknown): string[] | undefined => {
      if (!Array.isArray(v)) return undefined;
      const clean = v.filter((x): x is string => typeof x === "string").map((x) => sanitizeContextLine(x, 300));
      return clean.length > 0 ? clean : undefined;
    };
    const pre = lines(r.pre_context);
    const post = lines(r.post_context);
    if (pre) frame.pre = pre;
    if (post) frame.post = post;
    out.push(frame);
  }
  return out;
}

/** Format source context lines with original line numbers, trimmed for display. */
export function formatFrameContext(frame: StackFrame, maxLines = 5): string {
  if (!frame.context) return "";
  const pre = (frame.pre ?? []).slice(-2);
  const post = (frame.post ?? []).slice(0, 2);
  const rows: [number, string, boolean][] = [];
  const start = frame.line - pre.length;
  pre.forEach((line, i) => rows.push([start + i, line, false]));
  rows.push([frame.line, frame.context, true]);
  post.forEach((line, i) => rows.push([frame.line + 1 + i, line, false]));
  return rows.slice(0, maxLines).map(([n, line, hit]) => `${hit ? ">" : " "} ${String(n).padStart(3, " ")} | ${line}`).join("\n");
}

/** One-line summary of a scrubbed payload: top-level key names and count. Never dumps values. */
export function summarizePayload(raw: unknown, t?: Translate): string {
  const parsed = parseJson(raw, null);
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return tr(t, "issues.payloadNone", "No payload.");
  const keys = Object.keys(parsed as Record<string, unknown>);
  if (keys.length === 0) return tr(t, "issues.payloadEmpty", "Empty payload.");
  const shown = keys.slice(0, 8).map((k) => sanitizeText(k, 40)).filter(Boolean);
  const extra = keys.length - shown.length;
  const vars = {
    count: keys.length,
    keys: shown.join(", "),
    more: extra > 0 ? tr(t, "issues.payloadMore", ", +{{extra}} more", { extra }) : "",
  };
  return keys.length === 1
    ? tr(t, "issues.payloadOne", "1 field: {{keys}}{{more}}", vars)
    : tr(t, "issues.payloadMany", "{{count}} fields: {{keys}}{{more}}", vars);
}

/** Parse issue tags into [key, [[value, count], ...]] pairs for display. */
export function parseTags(raw: unknown): [string, [string, number][]][] {
  const parsed = parseJson(raw, null);
  if (!parsed || typeof parsed !== "object" || Array.isArray(parsed)) return [];
  const out: [string, [string, number][]][] = [];
  for (const [k, v] of Object.entries(parsed as Record<string, unknown>)) {
    const key = sanitizeText(k, 40);
    if (!key) continue;
    if (Array.isArray(v)) {
      // [[value, count], ...] form
      const pairs: [string, number][] = [];
      for (const item of v) {
        if (Array.isArray(item) && item.length >= 2) {
          pairs.push([sanitizeText(item[0], 80), typeof item[1] === "number" ? item[1] : 0]);
        }
      }
      if (pairs.length) out.push([key, pairs]);
    } else if (typeof v === "string" || typeof v === "number") {
      out.push([key, [[sanitizeText(String(v), 80), 100]]]);
    }
  }
  return out;
}

/** Ignore-duration presets for the workflow action menu. */
export function ignoreUntilPresets(now: number, t?: Translate): { label: string; until: string }[] {
  return [
    { label: tr(t, "issues.ignore24h", "Ignore for 24 hours"), until: new Date(now + 24 * 3_600_000).toISOString() },
    { label: tr(t, "issues.ignore7d", "Ignore for 7 days"), until: new Date(now + 7 * 86_400_000).toISOString() },
  ];
}

/** Format a byte count for attachment rows. */
export function formatFileSize(bytes: number): string {
  if (!Number.isFinite(bytes) || bytes < 0) return "0 B";
  if (bytes < 1024) return `${Math.round(bytes)} B`;
  if (bytes < 1024 * 1024) return `${(bytes / 1024).toFixed(1)} KB`;
  return `${(bytes / (1024 * 1024)).toFixed(1)} MB`;
}

/** Short label for an error key row: first 8 chars of the public key. */
export function shortKey(publicKey: string): string {
  return publicKey.length > 12 ? `${publicKey.slice(0, 8)}\u2026` : publicKey;
}

export type ErrorRuleKind = "new_issue" | "regression" | "frequency" | "crash_free";
export type ErrorRuleSeverity = "info" | "warning" | "critical";

export type ErrorRuleLike = {
  id: string;
  name: string;
  kind: string;
  enabled: boolean;
  severity: string;
  threshold: number;
  windowMinutes: number;
  channelId?: string | null;
  state: string;
  lastFiredAt?: string | null;
};

/** Plain label for an error rule kind. */
export function errorRuleKindLabel(kind: string, t?: Translate): string {
  switch (kind) {
    case "new_issue":
      return tr(t, "issues.ruleNewIssue", "New issue");
    case "regression":
      return tr(t, "issues.ruleRegression", "Regression");
    case "frequency":
      return tr(t, "issues.ruleFrequency", "Frequency");
    case "crash_free":
      return tr(t, "issues.ruleCrashFree", "Crash-free rate");
    default:
      return kind;
  }
}

/** One-line condition summary for an error rule. */
export function errorRuleSummary(rule: Pick<ErrorRuleLike, "kind" | "threshold" | "windowMinutes">, t?: Translate): string {
  switch (rule.kind) {
    case "new_issue":
      return tr(t, "issues.ruleSummaryNewIssue", "Fires when a new issue is first seen.");
    case "regression":
      return tr(t, "issues.ruleSummaryRegression", "Fires when a resolved issue happens again.");
    case "frequency":
      return tr(
        t,
        "issues.ruleSummaryFrequency",
        "Fires at {{threshold}} or more events in {{minutes}} minutes.",
        { threshold: rule.threshold, minutes: rule.windowMinutes },
      );
    case "crash_free":
      return tr(
        t,
        "issues.ruleSummaryCrashFree",
        "Fires when crash-free sessions drop below {{threshold}}%.",
        { threshold: rule.threshold },
      );
    default:
      return "";
  }
}

/** Pennant tone for an error rule state. */
export function errorRuleTone(rule: Pick<ErrorRuleLike, "enabled" | "state">): "up" | "warn" | "down" | "off" {
  if (!rule.enabled) return "off";
  if (rule.state === "firing") return "down";
  if (rule.state === "pending") return "warn";
  return "up";
}

/** Validate an error rule form and build the API payload. Returns an error string when invalid. */
export function buildErrorRuleInput(form: {
  name: string;
  kind: string;
  enabled: boolean;
  severity: string;
  threshold: string;
  windowMinutes: string;
  channelId: string;
}, t?: Translate): { input?: { name: string; kind: ErrorRuleKind; enabled: boolean; severity: ErrorRuleSeverity; threshold: number; windowMinutes: number; channelId?: string }; error?: string } {
  const name = form.name.trim();
  if (!name) return { error: tr(t, "issues.ruleErrName", "Give the rule a name.") };
  if (name.length > 120) return { error: tr(t, "issues.ruleErrNameLong", "Keep the name under 120 characters.") };
  const kinds: ErrorRuleKind[] = ["new_issue", "regression", "frequency", "crash_free"];
  if (!kinds.includes(form.kind as ErrorRuleKind)) return { error: tr(t, "issues.ruleErrKind", "Choose a rule kind.") };
  const severities: ErrorRuleSeverity[] = ["info", "warning", "critical"];
  if (!severities.includes(form.severity as ErrorRuleSeverity)) return { error: tr(t, "issues.ruleErrSeverity", "Choose a severity.") };
  let threshold = 0;
  let windowMinutes = 60;
  if (form.kind === "frequency") {
    threshold = Number(form.threshold);
    if (!Number.isFinite(threshold) || threshold < 1) return { error: tr(t, "issues.ruleErrThreshold", "Frequency threshold must be at least 1 event.") };
    windowMinutes = Math.trunc(Number(form.windowMinutes));
    if (!Number.isFinite(windowMinutes) || windowMinutes < 1 || windowMinutes > 1440) return { error: tr(t, "issues.ruleErrWindow", "Window must be between 1 and 1440 minutes.") };
  } else if (form.kind === "crash_free") {
    threshold = Number(form.threshold);
    if (!Number.isFinite(threshold) || threshold < 0 || threshold > 100) return { error: tr(t, "issues.ruleErrCrashFree", "Crash-free threshold must be between 0 and 100 percent.") };
  }
  const input: { name: string; kind: ErrorRuleKind; enabled: boolean; severity: ErrorRuleSeverity; threshold: number; windowMinutes: number; channelId?: string } = {
    name,
    kind: form.kind as ErrorRuleKind,
    enabled: form.enabled,
    severity: form.severity as ErrorRuleSeverity,
    threshold,
    windowMinutes,
  };
  if (form.channelId.trim()) input.channelId = form.channelId.trim();
  return { input };
}

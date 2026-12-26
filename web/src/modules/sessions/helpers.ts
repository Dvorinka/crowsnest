// Pure helpers for the live Sessions screen and the sandboxed rrweb replay.
// No runtime imports so node --experimental-strip-types can exercise them.

export const SESSION_RANGES = ["24h", "7d"] as const;
export type SessionRange = (typeof SESSION_RANGES)[number];
export const DEFAULT_SESSION_RANGE: SessionRange = "24h";

export function parseSessionRange(value: string | null | undefined): SessionRange {
  return value && (SESSION_RANGES as readonly string[]).includes(value) ? (value as SessionRange) : DEFAULT_SESSION_RANGE;
}

export type ReplayNode = {
  type?: number;
  id?: number;
  tagName?: string;
  attributes?: Record<string, unknown> | null;
  childNodes?: unknown[] | null;
  textContent?: string | null;
};

export type NormalizedReplayEvent = {
  type: number;
  timestamp: number;
  /** Position in the raw API events array, which marker arrays reference. */
  sourceIndex: number;
  data: unknown;
  raw: Record<string, unknown>;
};

function eventTimestamp(value: unknown): number | null {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string") {
    const trimmed = value.trim();
    if (!trimmed) return null;
    if (/^\d+(?:\.\d+)?$/.test(trimmed)) {
      const n = Number(trimmed);
      return Number.isFinite(n) ? n : null;
    }
    const parsed = Date.parse(trimmed);
    return Number.isNaN(parsed) ? null : parsed;
  }
  return null;
}

function eventType(value: unknown): number | null {
  if (typeof value === "number" && Number.isFinite(value)) return value;
  if (typeof value === "string" && /^\d+$/.test(value.trim())) return Number(value);
  return null;
}

/** Accepts raw rrweb event rows (optionally wrapped under payload/event) and sorts by timestamp. */
export function normalizeReplayEvents(events: unknown): NormalizedReplayEvent[] {
  const list = Array.isArray(events) ? events : [];
  const out: NormalizedReplayEvent[] = [];
  for (let sourceIndex = 0; sourceIndex < list.length; sourceIndex++) {
    const entry = list[sourceIndex];
    if (!entry || typeof entry !== "object") continue;
    let record = entry as Record<string, unknown>;
    let type = eventType(record.type);
    if (type === null) {
      const nested = record.payload ?? record.event;
      if (nested && typeof nested === "object") {
        record = nested as Record<string, unknown>;
        type = eventType(record.type);
      }
    }
    if (type === null) continue;
    const timestamp = eventTimestamp(record.timestamp ?? record.time ?? record.ts);
    if (timestamp === null) continue;
    let data = record.data;
    if (typeof data === "string") {
      try {
        data = JSON.parse(data);
      } catch {
        // Keep the raw string so one malformed row does not discard the timeline.
      }
    }
    out.push({ type, timestamp, data, raw: record, sourceIndex });
  }
  return out.sort((a, b) => a.timestamp - b.timestamp);
}

function snapshotNodeFromEvent(event: NormalizedReplayEvent): ReplayNode | null {
  if (event.type !== 2) return null;
  if (!event.data || typeof event.data !== "object") return null;
  const node = (event.data as { node?: unknown }).node;
  if (!node || typeof node !== "object") return null;
  return node as ReplayNode;
}

export type ReplayTimeline = {
  startMs: number;
  endMs: number;
  durationMs: number;
  events: NormalizedReplayEvent[];
};

export function replayTimeline(input: { session?: { startedAt?: string; durationMs?: number } | null; events?: unknown }): ReplayTimeline {
  const events = normalizeReplayEvents(input.events);
  const minTs = events[0]?.timestamp;
  const maxTs = events[events.length - 1]?.timestamp;
  const started = input.session?.startedAt ? Date.parse(input.session.startedAt) : Number.NaN;
  const validStarted = Number.isFinite(started) ? started : null;
  let startMs: number;
  if (validStarted !== null) startMs = minTs !== undefined ? Math.min(validStarted, minTs) : validStarted;
  else startMs = minTs ?? 0;
  const span = maxTs !== undefined ? Math.max(0, maxTs - startMs) : 0;
  const sessionDuration = typeof input.session?.durationMs === "number" && Number.isFinite(input.session.durationMs) ? Math.max(0, input.session.durationMs) : 0;
  const durationMs = Math.max(sessionDuration, span, events.length > 0 ? 1 : 0);
  return { startMs, endMs: startMs + durationMs, durationMs, events };
}

/** Latest full snapshot at or before atMs, falling back to the first snapshot before recording starts. */
export function snapshotAt(events: NormalizedReplayEvent[], atMs: number, startMs: number): ReplayNode | null {
  let first: ReplayNode | null = null;
  let best: ReplayNode | null = null;
  for (const event of events) {
    const node = snapshotNodeFromEvent(event);
    if (!node) continue;
    if (!first) first = node;
    if (event.timestamp - startMs <= atMs) best = node;
  }
  return best ?? first;
}

export function pageUrlAt(events: NormalizedReplayEvent[], atMs: number, startMs: number): string {
  let first = "";
  let current = "";
  for (const event of events) {
    if (event.type !== 4) continue;
    if (!event.data || typeof event.data !== "object") continue;
    const data = event.data as { href?: unknown; url?: unknown };
    const href = typeof data.href === "string" ? data.href : typeof data.url === "string" ? data.url : "";
    if (!href) continue;
    if (!first) first = href;
    if (event.timestamp - startMs <= atMs) current = href;
  }
  return current || first;
}

export function displayReplayUrl(url: string): string {
  if (!url) return "about:blank";
  try {
    const parsed = new URL(url);
    const path = `${parsed.pathname}${parsed.search}${parsed.hash}`;
    return `${parsed.host}${path === "/" ? "" : path}`;
  } catch {
    return url.length > 120 ? `${url.slice(0, 119)}…` : url;
  }
}

export function formatReplayTime(ms: number): string {
  if (typeof ms !== "number" || !Number.isFinite(ms) || ms < 0) return "0:00";
  const total = Math.floor(ms / 1000);
  const h = Math.floor(total / 3600);
  const m = Math.floor((total % 3600) / 60);
  const s = total % 60;
  if (h > 0) return `${h}:${String(m).padStart(2, "0")}:${String(s).padStart(2, "0")}`;
  return `${m}:${String(s).padStart(2, "0")}`;
}

function clamp(value: number, lo: number, hi: number): number {
  return Math.min(hi, Math.max(lo, value));
}

/** The API returns marker event indices into the raw events array; map each to its timeline offset. */
export function markerTimes(markers: number[], events: NormalizedReplayEvent[], startMs: number, durationMs: number): number[] {
  if (!Array.isArray(markers) || markers.length === 0) return [];
  const byIndex = new Map<number, number>();
  for (const event of events) byIndex.set(event.sourceIndex, event.timestamp);
  const upper = durationMs > 0 ? durationMs : 0;
  const offsets: number[] = [];
  for (const marker of markers) {
    if (typeof marker !== "number" || !Number.isFinite(marker)) continue;
    const timestamp = byIndex.get(marker);
    if (timestamp === undefined) continue;
    offsets.push(clamp(timestamp - startMs, 0, upper));
  }
  return offsets.sort((a, b) => a - b);
}

export type ReplayMarker = {
  kind: "error" | "rage";
  atMs: number;
  label: string;
  index: number;
};

export type ReplayMarkers = {
  errors: number[];
  rage: number[];
  markers: ReplayMarker[];
};

export function buildMarkers(
  errorMarkers: number[],
  rageClickMarkers: number[],
  events: NormalizedReplayEvent[],
  startMs: number,
  durationMs: number,
): ReplayMarkers {
  const errors = markerTimes(errorMarkers, events, startMs, durationMs);
  const rage = markerTimes(rageClickMarkers, events, startMs, durationMs);
  const markers: ReplayMarker[] = [
    ...errors.map((atMs, index) => ({ kind: "error" as const, atMs, label: `Error at ${formatReplayTime(atMs)}`, index })),
    ...rage.map((atMs, index) => ({ kind: "rage" as const, atMs, label: `Rage click at ${formatReplayTime(atMs)}`, index })),
  ].sort((a, b) => a.atMs - b.atMs || (a.kind === "error" ? -1 : 1));
  return { errors, rage, markers };
}

const FORBIDDEN_TAGS = new Set([
  "script",
  "iframe",
  "object",
  "embed",
  "link",
  "meta",
  "base",
  "frame",
  "frameset",
  "applet",
  "noembed",
  "noframes",
  "template",
  "portal",
]);

const VOID_TAGS = new Set(["area", "br", "col", "hr", "img", "input", "param", "source", "track", "wbr"]);

const URL_ATTRS = new Set([
  "href",
  "src",
  "xlink:href",
  "srcset",
  "poster",
  "action",
  "formaction",
  "background",
  "cite",
  "data",
  "codebase",
  "ping",
  "manifest",
  "longdesc",
  "usemap",
  "profile",
]);

function escapeHtml(value: string): string {
  return value
    .replace(/&/g, "&amp;")
    .replace(/</g, "&lt;")
    .replace(/>/g, "&gt;")
    .replace(/"/g, "&quot;")
    .replace(/'/g, "&#39;");
}

export function sanitizeCss(css: string): string {
  return css
    .replace(/@import[^;]*;?/gi, "")
    .replace(/url\s*\([^)]*\)/gi, "none")
    .replace(/expression\s*\([^)]*\)/gi, "")
    .replace(/behavior\s*:[^;]*;?/gi, "")
    .replace(/\b(?:javascript|vbscript|data)\s*:/gi, "")
    .replace(/</g, "\\3C ");
}

const REPLAY_MASK = "••••";

function isSensitiveReplayNode(tag: string, attributes: Record<string, unknown> | null | undefined): boolean {
  if (tag === "textarea" || tag === "select" || tag === "option") return true;
  if (!attributes || typeof attributes !== "object") return false;
  if ("data-sensitive" in attributes || "ph-no-capture" in attributes) return true;
  const cls = attributes.class;
  if (typeof cls === "string" && /(^|\s)(ph-no-capture|sensitive)(\s|$)/i.test(cls)) return true;
  const editable = attributes.contenteditable ?? attributes.contentEditable;
  return editable === true || String(editable ?? "").toLowerCase() === "true" || String(editable ?? "").toLowerCase() === "plaintext-only";
}

function sanitizeAttributes(attributes: Record<string, unknown> | null | undefined, maskValues = false): string {
  if (!attributes || typeof attributes !== "object") return "";
  let out = "";
  for (const [name, rawValue] of Object.entries(attributes)) {
    if (!/^[a-zA-Z_:][-a-zA-Z0-9_:.]*$/.test(name)) continue;
    const lower = name.toLowerCase();
    if (lower.startsWith("on") || lower === "srcdoc" || lower === "sandbox") continue;
    if (URL_ATTRS.has(lower)) {
      if (lower === "href" || lower === "xlink:href") {
        const value = String(rawValue ?? "").trim();
        if (value.startsWith("#") && !value.toLowerCase().startsWith("#javascript")) {
          out += ` ${name}="${escapeHtml(value)}"`;
        }
      }
      continue;
    }
    if (rawValue === false || rawValue === null || rawValue === undefined) continue;
    let value: string;
    if (maskValues && lower === "value") value = REPLAY_MASK;
    else if (rawValue === true) value = "";
    else if (lower === "style") value = sanitizeCss(String(rawValue));
    else value = String(rawValue);
    out += ` ${name}="${escapeHtml(value)}"`;
  }
  return out;
}

function collectText(node: ReplayNode): string {
  if (typeof node.textContent === "string") return node.textContent;
  const children = Array.isArray(node.childNodes) ? node.childNodes : [];
  let text = "";
  for (const child of children) {
    if (!child || typeof child !== "object") continue;
    text += collectText(child as ReplayNode);
  }
  return text;
}

type SerializeBudget = { nodes: number; maxNodes: number; maxDepth: number };

function childNodesOf(node: ReplayNode): unknown[] {
  return Array.isArray(node.childNodes) ? node.childNodes : [];
}

function serializeChildren(node: ReplayNode, budget: SerializeBudget, depth: number, masked = false): string {
  if (depth > budget.maxDepth) return "";
  let out = "";
  for (const child of childNodesOf(node)) {
    out += serializeNode(child, budget, depth + 1, masked);
    if (budget.nodes > budget.maxNodes) break;
  }
  return out;
}

function serializeNode(input: unknown, budget: SerializeBudget, depth: number, masked = false): string {
  if (!input || typeof input !== "object") return "";
  if (budget.nodes > budget.maxNodes || depth > budget.maxDepth) return "";
  budget.nodes += 1;
  const node = input as ReplayNode;
  if (node.type === 3) return masked ? REPLAY_MASK : escapeHtml(typeof node.textContent === "string" ? node.textContent : "");
  if (node.type === 1 || node.type === 4 || node.type === 5) return "";
  if (node.type === 0) return serializeChildren(node, budget, depth + 1, masked);
  if (node.type !== 2) return serializeChildren(node, budget, depth + 1, masked);

  const tag = typeof node.tagName === "string" ? node.tagName.toLowerCase() : "";
  if (!/^[a-z][a-z0-9:-]*$/.test(tag)) return serializeChildren(node, budget, depth + 1, masked);
  if (FORBIDDEN_TAGS.has(tag)) return "";
  if (tag === "style") {
    const css = sanitizeCss(collectText(node));
    return `<style>${css}</style>`;
  }
  const childMasked = masked || isSensitiveReplayNode(tag, node.attributes);
  const maskValue = childMasked || tag === "input";
  const attrs = sanitizeAttributes(node.attributes, maskValue);
  if (VOID_TAGS.has(tag)) return `<${tag}${attrs}>`;
  return `<${tag}${attrs}>${serializeChildren(node, budget, depth + 1, childMasked)}</${tag}>`;
}

function findElement(root: ReplayNode, tag: string): ReplayNode | null {
  const stack: { node: ReplayNode; depth: number }[] = [{ node: root, depth: 0 }];
  while (stack.length > 0) {
    const current = stack.pop()!;
    if (current.depth > 64) continue;
    if (current.node.type === 2 && typeof current.node.tagName === "string" && current.node.tagName.toLowerCase() === tag) {
      return current.node;
    }
    for (const child of childNodesOf(current.node)) {
      if (child && typeof child === "object") stack.push({ node: child as ReplayNode, depth: current.depth + 1 });
    }
  }
  return null;
}

function directChild(node: ReplayNode, tag: string): ReplayNode | null {
  for (const child of childNodesOf(node)) {
    if (!child || typeof child !== "object") continue;
    const candidate = child as ReplayNode;
    if (candidate.type === 2 && typeof candidate.tagName === "string" && candidate.tagName.toLowerCase() === tag) return candidate;
  }
  return null;
}

export type SanitizedSnapshot = { head: string; body: string };

/** Converts an untrusted rrweb full snapshot node into escaped head style content and body HTML. */
export function sanitizeReplaySnapshot(input: unknown): SanitizedSnapshot {
  if (!input || typeof input !== "object") return { head: "", body: "" };
  const root = input as ReplayNode;
  const budget: SerializeBudget = { nodes: 0, maxNodes: 25_000, maxDepth: 64 };
  const html = root.type === 2 && root.tagName?.toLowerCase() === "html" ? root : findElement(root, "html");
  if (html) {
    const headNode = directChild(html, "head");
    const bodyNode = directChild(html, "body");
    let head = "";
    if (headNode) {
      for (const child of childNodesOf(headNode)) {
        if (!child || typeof child !== "object") continue;
        const candidate = child as ReplayNode;
        const tag = typeof candidate.tagName === "string" ? candidate.tagName.toLowerCase() : "";
        if (candidate.type === 2 && (tag === "style" || tag === "title")) head += serializeNode(candidate, budget, 0);
      }
    }
    const bodyMasked = isSensitiveReplayNode("body", bodyNode?.attributes);
    const body = bodyNode ? serializeChildren(bodyNode, budget, 0, bodyMasked) : serializeChildren(html, budget, 0);
    return { head, body };
  }
  return { head: "", body: serializeNode(root, budget, 0) };
}

const REPLAY_BASE_CSS =
  "html,body{margin:0;padding:0;background:Canvas;color:CanvasText;font:14px/1.45 system-ui,sans-serif}" +
  "*,*::before,*::after{box-sizing:border-box}img,video,canvas,svg{max-width:100%}";

/** Complete sandboxed-frame document. The caller must also set sandbox="" on the iframe. */
export function buildReplayDocument(snapshotNode: unknown): string {
  if (!snapshotNode || typeof snapshotNode !== "object") return "";
  const { head, body } = sanitizeReplaySnapshot(snapshotNode);
  return (
    "<!doctype html><html><head><meta charset=\"utf-8\">" +
    "<meta http-equiv=\"Content-Security-Policy\" content=\"default-src 'none'; style-src 'unsafe-inline'; img-src 'none'; font-src 'none'; media-src 'none'; frame-src 'none'; connect-src 'none'; form-action 'none'; base-uri 'none'\">" +
    `<style>${REPLAY_BASE_CSS}</style>${head}</head><body>${body}</body></html>`
  );
}

export function shortDistinctId(id: string, max = 18): string {
  if (!id) return "Anonymous";
  if (id.length <= max) return id;
  return `${id.slice(0, Math.max(1, max - 1))}…`;
}

const MONTHS = ["Jan", "Feb", "Mar", "Apr", "May", "Jun", "Jul", "Aug", "Sep", "Oct", "Nov", "Dec"];

export function formatStartedAt(iso: string, now = Date.now()): string {
  if (!iso) return "-";
  const t = Date.parse(iso);
  if (Number.isNaN(t)) return iso;
  const diff = now - t;
  if (diff >= 0 && diff < 60_000) return "just now";
  if (diff >= 0 && diff < 3_600_000) return `${Math.floor(diff / 60_000)}m ago`;
  if (diff >= 0 && diff < 86_400_000) return `${Math.floor(diff / 3_600_000)}h ago`;
  const d = new Date(t);
  const pad = (v: number) => String(v).padStart(2, "0");
  return `${MONTHS[d.getMonth()]} ${d.getDate()}, ${pad(d.getHours())}:${pad(d.getMinutes())}`;
}

export type SessionSummaryLike = {
  sessionId: string;
  distinctId: string;
  personId?: string;
  startedAt?: string;
  browser?: string;
  device?: string;
  country?: string;
  errorCount?: number;
  rageClickCount?: number;
};

export function sessionTone(session: { errorCount?: number; rageClickCount?: number }): "up" | "warn" | "down" {
  if ((session.errorCount ?? 0) > 0) return "down";
  if ((session.rageClickCount ?? 0) > 0) return "warn";
  return "up";
}

export function filterSessions<T extends SessionSummaryLike>(sessions: T[], query: string): T[] {
  const q = query.trim().toLowerCase();
  if (!q) return sessions;
  return sessions.filter((session) =>
    [session.sessionId, session.distinctId, session.personId, session.browser, session.device, session.country]
      .some((value) => (value ?? "").toLowerCase().includes(q)),
  );
}

export function errorStatus(error: unknown): number | null {
  if (typeof error !== "object" || error === null) return null;
  const status = (error as { status?: unknown }).status;
  return typeof status === "number" ? status : null;
}

export function isTelemetryGateError(error: unknown): boolean {
  const status = errorStatus(error);
  return status === 403 || status === 503;
}

export function errorMessage(error: unknown, fallback: string): string {
  return error instanceof Error && error.message ? error.message : fallback;
}

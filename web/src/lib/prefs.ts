/** Per-person layout preferences. The server stores the same shape per user
 *  and project; the browser keeps a copy so the first paint never flickers. */

export type HomeSectionId = "totals" | "focus" | "sites" | "fleet" | "changes";
export type Spacing = "comfortable" | "compact";

export type PreferenceThreshold = { cpuPercent?: number; memoryPercent?: number; diskPercent?: number };
export type PreferenceThresholds = {
  default?: PreferenceThreshold;
  tags?: Record<string, PreferenceThreshold>;
  hosts?: Record<string, PreferenceThreshold>;
};

export type Prefs = {
  spacing: Spacing;
  homeOrder: HomeSectionId[];
  homeHidden: HomeSectionId[];
  pinnedNav: string[];
  thresholds: PreferenceThresholds;
};

export const HOME_SECTIONS: { id: HomeSectionId; label: string }[] = [
  { id: "totals", label: "Totals" },
  { id: "focus", label: "Needs and response time" },
  { id: "sites", label: "Sites" },
  { id: "fleet", label: "Everything we watch" },
  { id: "changes", label: "Recent changes and expiries" },
];

export const DEFAULT_PREFS: Prefs = {
  spacing: "comfortable",
  homeOrder: HOME_SECTIONS.map((s) => s.id),
  homeHidden: [],
  pinnedNav: [],
  thresholds: {},
};

const percent = (v: unknown): number | undefined =>
  typeof v === "number" && Number.isFinite(v) && v > 0 && v <= 100 ? Math.round(v * 100) / 100 : undefined;

function cleanThreshold(input: unknown): PreferenceThreshold | undefined {
  if (!input || typeof input !== "object") return undefined;
  const raw = input as Record<string, unknown>;
  const out: PreferenceThreshold = {};
  const cpu = percent(raw.cpuPercent);
  const mem = percent(raw.memoryPercent);
  const disk = percent(raw.diskPercent);
  if (cpu !== undefined) out.cpuPercent = cpu;
  if (mem !== undefined) out.memoryPercent = mem;
  if (disk !== undefined) out.diskPercent = disk;
  return Object.keys(out).length ? out : undefined;
}

function cleanThresholdMap(input: unknown): Record<string, PreferenceThreshold> | undefined {
  if (!input || typeof input !== "object") return undefined;
  const out: Record<string, PreferenceThreshold> = {};
  for (const [key, value] of Object.entries(input as Record<string, unknown>)) {
    const name = key.trim();
    if (!name || name.length > 64) continue;
    const clean = cleanThreshold(value);
    if (clean) out[name] = clean;
  }
  return Object.keys(out).length ? out : undefined;
}

export function normalizeThresholds(input: unknown): PreferenceThresholds {
  if (!input || typeof input !== "object") return {};
  const raw = input as Record<string, unknown>;
  const out: PreferenceThresholds = {};
  const def = cleanThreshold(raw.default);
  if (def) out.default = def;
  const tags = cleanThresholdMap(raw.tags);
  if (tags) out.tags = tags;
  const hosts = cleanThresholdMap(raw.hosts);
  if (hosts) out.hosts = hosts;
  return out;
}

/** Merge stored values with the defaults so a new section, a removed key or a
 *  corrupt value never hides content or blanks the page. */
export function normalizePrefs(input: unknown): Prefs {
  const raw = (input && typeof input === "object" ? input : {}) as Partial<Prefs>;
  const known = new Set(HOME_SECTIONS.map((s) => s.id));
  const order = Array.isArray(raw.homeOrder) ? raw.homeOrder.filter((id): id is HomeSectionId => known.has(id as HomeSectionId)) : [];
  const homeOrder = [...new Set([...order, ...DEFAULT_PREFS.homeOrder])];
  const hidden = Array.isArray(raw.homeHidden) ? raw.homeHidden.filter((id): id is HomeSectionId => known.has(id as HomeSectionId)) : [];
  const pinnedNav = Array.isArray(raw.pinnedNav) ? raw.pinnedNav.filter((id): id is string => typeof id === "string") : [];
  return {
    spacing: raw.spacing === "compact" ? "compact" : "comfortable",
    homeOrder,
    homeHidden: [...new Set(hidden)],
    pinnedNav: [...new Set(pinnedNav)],
    thresholds: normalizeThresholds(raw.thresholds),
  };
}

export function readLocalPrefs(scope: string): Prefs {
  try {
    const raw = localStorage.getItem(`cn.prefs.${scope}`);
    return normalizePrefs(raw ? JSON.parse(raw) : undefined);
  } catch {
    return DEFAULT_PREFS;
  }
}

export function writeLocalPrefs(scope: string, prefs: Prefs) {
  try {
    localStorage.setItem(`cn.prefs.${scope}`, JSON.stringify(prefs));
  } catch {
    // Private mode or full storage: the session still works in memory.
  }
}

export function applySpacing(spacing: Spacing) {
  document.documentElement.dataset.density = spacing;
}

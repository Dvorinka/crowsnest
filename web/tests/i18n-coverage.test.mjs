import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { join, relative } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";

const web = fileURLToPath(new URL("..", import.meta.url));
const src = join(web, "src");
const i18nPath = join(src, "lib", "i18n.tsx");
const i18nCsPath = join(src, "lib", "i18n-cs.ts");

const ownedPages = [
  "alerts.tsx",
  "analytics.tsx",
  "dashboards.tsx",
  "entities.tsx",
  "entity-detail.tsx",
  "events.tsx",
  "host-detail.tsx",
  "inbox.tsx",
  "issues.tsx",
  "logs.tsx",
  "services.tsx",
  "sessions.tsx",
  "status-pages.tsx",
  "traces.tsx",
].map((name) => join(src, "pages", name));

const ownedModuleDirs = [
  "alerts",
  "analytics",
  "dashboards",
  "issues",
  "overview",
  "sessions",
  "incidents",
].map((name) => join(src, "modules", name));

const ownedModuleFiles = [
  join(src, "modules", "metrics", "AlertsView.tsx"),
  join(src, "modules", "metrics", "CardinalityView.tsx"),
  join(src, "modules", "metrics", "ImportYamlDialog.tsx"),
  join(src, "modules", "metrics", "TargetsView.tsx"),
  join(src, "modules", "settings", "AuditSettings.tsx"),
  join(src, "modules", "settings", "PrivacySettings.tsx"),
];

const ownedFiles = [
  ...ownedPages,
  ...ownedModuleDirs.flatMap((dir) => readdirSync(dir).filter((name) => name.endsWith(".tsx")).sort().map((name) => join(dir, name))),
  ...ownedModuleFiles,
  // Shared Pennant components and chart captions must stay translated (D15 leftovers).
  join(src, "components", "app-shell.tsx"),
  join(src, "components", "query-state.tsx"),
  join(src, "components", "pennant", "ServiceMap.tsx"),
  join(src, "components", "pennant", "QueryRulesSection.tsx"),
  join(src, "components", "pennant", "SQLConsoleSection.tsx"),
  join(src, "components", "pennant", "TraceWaterfall.tsx"),
  join(src, "components", "pennant", "Palette.tsx"),
  join(src, "components", "pennant", "Inspector.tsx"),
  join(src, "components", "pennant", "sample.tsx"),
  join(src, "components", "pennant", "kit.tsx"),
  join(src, "components", "charts", "LayerChart.tsx"),
  join(src, "components", "charts", "AreaChart.tsx"),
  join(src, "components", "charts", "UptimeStrip.tsx"),
  join(src, "components", "charts", "SeriesChart.tsx"),
  join(src, "components", "charts", "BarChart.tsx"),
  join(src, "components", "charts", "Heatmap.tsx"),
  join(src, "pages", "status-page.tsx"),
  join(src, "pages", "hosts.tsx"),
  join(src, "pages", "settings.tsx"),
  join(src, "pages", "flags.tsx"),
  join(src, "pages", "domains.tsx"),
  join(src, "components", "cloudflare-panel.tsx"),
];

// Pure helpers use tr(t, "key", ...) and key maps instead of literal t("..."),
// so scan their section-prefixed key literals as well.
const helperFiles = [
  join(src, "lib", "proxmox-helpers.ts"),
  join(src, "lib", "services-helpers.ts"),
  join(src, "lib", "issues-helpers.ts"),
  join(src, "lib", "inbox-helpers.ts"),
  join(src, "lib", "sightline-timeline.ts"),
  join(src, "modules", "analytics", "helpers.ts"),
  join(src, "modules", "settings", "audit-helpers.ts"),
  join(src, "modules", "overview", "helpers.ts"),
  join(src, "modules", "dashboards", "constants.ts"),
  join(src, "pages", "integrations.tsx"),
  join(src, "pages", "calendar.tsx"),
  join(src, "pages", "metrics.tsx"),
  join(src, "modules", "metrics", "helpers.ts"),
  join(src, "modules", "metrics", "ExploreView.tsx"),
  join(src, "lib", "format.ts"),
];

/** Flatten a TS object literal into dotted keys. Only strings and nested objects are expected. */
function flattenCatalogue(file, declaration) {
  const text = readFileSync(file, "utf8");
  const startMatch = new RegExp(declaration).exec(text);
  assert.ok(startMatch, `could not find ${declaration} in ${relative(web, file)}`);
  const start = text.indexOf("{", startMatch.index);
  assert.ok(start >= 0, `could not find opening brace in ${relative(web, file)}`);

  let i = start;
  const keys = new Map();

  const skipSpace = () => {
    for (;;) {
      while (i < text.length && /\s/.test(text[i])) i++;
      if (text.startsWith("//", i)) {
        while (i < text.length && text[i] !== "\n") i++;
      } else if (text.startsWith("/*", i)) {
        i = text.indexOf("*/", i) + 2;
      } else break;
    }
  };

  const readName = () => {
    if (text[i] === '"' || text[i] === "'") return readString();
    const begin = i;
    while (i < text.length && /[\w$-]/.test(text[i])) i++;
    return text.slice(begin, i);
  };

  const readString = () => {
    const quote = text[i++];
    let out = "";
    while (i < text.length) {
      const ch = text[i++];
      if (ch === "\\") {
        out += text[i++] ?? "";
      } else if (ch === quote) {
        return out;
      } else {
        out += ch;
      }
    }
    throw new Error("unterminated string");
  };

  const skipValue = () => {
    let depth = 0;
    let quote = null;
    for (; i < text.length; i++) {
      const ch = text[i];
      if (quote) {
        if (ch === "\\") i++;
        else if (ch === quote) quote = null;
        continue;
      }
      if (ch === '"' || ch === "'" || ch === "`") quote = ch;
      else if (ch === "{" || ch === "[" || ch === "(") depth++;
      else if (ch === "}" || ch === "]" || ch === ")") {
        if (depth === 0) return;
        depth--;
      } else if (ch === "," && depth === 0) return;
    }
  };

  const parseObject = (prefix) => {
    assert.equal(text[i], "{", "expected object");
    i++;
    for (;;) {
      skipSpace();
      if (text[i] === "}") {
        i++;
        return;
      }
      if (text[i] === ",") {
        i++;
        continue;
      }
      const name = readName();
      skipSpace();
      if (text[i] !== ":") {
        skipValue();
        continue;
      }
      i++;
      skipSpace();
      const key = prefix ? `${prefix}.${name}` : name;
      if (text[i] === "{") {
        parseObject(key);
      } else if (text[i] === '"' || text[i] === "'") {
        keys.set(key, readString());
      } else if (text[i] === "`") {
        const quote = text[i++];
        let out = "";
        while (i < text.length && text[i] !== quote) out += text[i++];
        i++;
        keys.set(key, out);
      } else {
        skipValue();
        keys.set(key, "");
      }
    }
  };

  parseObject("");
  return keys;
}

function catalogues() {
  return {
    en: flattenCatalogue(i18nPath, "const en: Translations ="),
    cs: flattenCatalogue(i18nCsPath, "export const cs: Translations ="),
  };
}

function literalKeys(file) {
  const text = readFileSync(file, "utf8");
  return [...text.matchAll(/(?<![\w.])t\(\s*["']([\w.]+)["']/g)].map((m) => m[1]);
}

function helperKeys(file) {
  const text = readFileSync(file, "utf8");
  const literalTr = [...text.matchAll(/\btr\(\s*\w+\s*,\s*["']([\w.]+)["']/g)].map((m) => m[1]);
  const mapKeys = [...text.matchAll(/["']((?:hostDetail|services|issues|inbox|analytics|settings|home|incidents|dashboard|calendar|integrations|metrics|events)\.[A-Za-z0-9_.]+)["']/g)].map((m) => m[1]);
  return [...new Set([...literalTr, ...mapKeys])];
}

test("owned page and module t() keys exist in both catalogues", () => {
  const { en, cs } = catalogues();
  const missing = [];
  for (const file of ownedFiles) {
    for (const key of literalKeys(file)) {
      if (!en.has(key)) missing.push(`${relative(web, file)}: t("${key}") missing in en`);
      if (!cs.has(key)) missing.push(`${relative(web, file)}: t("${key}") missing in cs`);
    }
  }
  for (const file of helperFiles) {
    for (const key of helperKeys(file)) {
      if (!en.has(key)) missing.push(`${relative(web, file)}: key "${key}" missing in en`);
      if (!cs.has(key)) missing.push(`${relative(web, file)}: key "${key}" missing in cs`);
    }
  }
  assert.deepEqual(missing.sort(), []);
});

test("English and Czech catalogues have identical keys", () => {
  const { en, cs } = catalogues();
  const missingInCs = [...en.keys()].filter((key) => !cs.has(key)).sort();
  const missingInEn = [...cs.keys()].filter((key) => !en.has(key)).sort();
  assert.deepEqual(missingInCs, [], "keys missing from cs");
  assert.deepEqual(missingInEn, [], "keys missing from en");
});


#!/usr/bin/env node
// Design check: the rules in docs/design/system.md that a machine can see.
// Run: pnpm design (part of `just web-check`). Exit 1 on any finding.
//
// A line may opt out of one rule with a trailing comment naming the rule and why:
//   // design-ok(raw-colour): brand mark is always #22C55E
// Every opt-out is listed in the output so a reviewer sees it.

import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const web = fileURLToPath(new URL("..", import.meta.url));
const src = join(web, "src");

const walk = (dir) =>
  readdirSync(dir).flatMap((name) => {
    const p = join(dir, name);
    return statSync(p).isDirectory() ? walk(p) : [p];
  });
const files = walk(src).filter((f) => /\.(tsx?|css)$/.test(f) && !f.endsWith(".d.ts"));
const rel = (f) => relative(web, f);

// Rules per line. `where` picks the files, `skip` excludes some. Messages say what to do instead.
const rules = [
  {
    id: "raw-colour",
    where: /\.tsx?$/,
    skip: /src\/index\.css$/,
    test: /#[0-9a-fA-F]{3}(?:[0-9a-fA-F]{3}(?:[0-9a-fA-F]{2})?)?\b(?![\w-])|\b(?:rgba?|hsla?|oklch|oklab)\(/,
    fix: "Use a token: var(--text), var(--green), var(--red), var(--d1)..var(--d4). Tokens live in src/index.css.",
  },
  {
    id: "raw-colour",
    where: /\.css$/,
    skip: /src\/index\.css$/,
    test: /#[0-9a-fA-F]{3,8}\b/,
    fix: "Use a token (var(--...)) or color-mix() with one. Only src/index.css defines colours.",
  },
  {
    id: "tailwind-palette",
    where: /\.tsx?$/,
    test: /\b(?:bg|text|border|ring|fill|stroke|from|via|to|shadow|outline|decoration|divide|accent|caret|placeholder)-(?:red|orange|amber|yellow|lime|green|emerald|teal|cyan|sky|blue|indigo|violet|purple|fuchsia|pink|rose|slate|gray|zinc|neutral|stone)-\d{2,3}\b|\b(?:bg|text|border)-(?:white|black)\b/,
    fix: "Tailwind palette colours bypass the theme. Use token classes (text-text-3, bg-raise-2, text-up, text-down) or var(--...).",
  },
  {
    id: "all-caps",
    test: /\buppercase\b|text-transform:\s*uppercase|\btracking-(?:wide|wider|widest)\b|letter-spacing:\s*0?\.(?:0[5-9]|[1-9])\d*em/,
    fix: "No all-caps labels or tracked-out eyebrows. Write the label in sentence case.",
  },
  {
    id: "side-stripe",
    test: /\bborder-[lrse]-(?:[2-9]|\[)|border-(?:left|right|inline-start|inline-end)(?:-width)?:\s*[2-9]px|inset\s+[2-9]px\s+0\s+0/,
    fix: "No coloured bar on the edge of a row, card or message. Show state with a fill (var(--red-wash)) or a full 1px ring.",
  },
  {
    id: "glow",
    where: /\.tsx?$/,
    test: /\bglow-|\bbg-(?:gradient|linear|radial|conic)-|radial-gradient\(/,
    fix: "No decorative glows or gradient washes. Cards are flat var(--raise); state is told by the pennant and the pill.",
  },
  {
    id: "dash",
    test: /[–—]/,
    fix: "Use a plain hyphen (-), a comma or a full stop instead of an en or em dash.",
  },
  {
    id: "emoji",
    test: /\p{Extended_Pictographic}/u,
    fix: "No emojis. Use a Tabler icon (@tabler/icons-react) or a word.",
  },
  {
    id: "arrow-text",
    test: /[←-↙⟶»]/,
    fix: "No arrows in text. Name the action ('Open incident'); add an icon component if it needs one.",
  },
  {
    id: "chart-library",
    test: /from\s+["'](?:recharts|chart\.js|react-chartjs-2|apexcharts|react-apexcharts|echarts|echarts-for-react|plotly\.js|react-plotly\.js|highcharts|victory|@nivo\/[\w-]+|@visx\/[\w-]+|@mui\/x-charts)["']/,
    fix: "Charts are hand-rolled SVG: SeriesChart, AreaChart, LayerChart, Heatmap, Spark, Strip in src/components/pennant/.",
  },
  {
    id: "browser-dialog",
    test: /(?<![\w.])(?:window\.)?(?:alert|confirm)\(|window\.prompt\(/,
    fix: "Use Dialog from src/components/ui/dialog.tsx for confirmation and toast() from useApp() for feedback.",
  },
  {
    id: "green-series",
    where: /src\/pages\/.*\.tsx$/,
    test: /\bcolor\s*[:=]\s*\{?\s*["'`]var\(--green(?:-hi)?\)/,
    fix: "Green means healthy, never a data series. Use var(--d1) for one series, --d1..--d4 in fixed order for more.",
  },
  {
    id: "shadcn-layout",
    where: /src\/pages\/.*\.tsx$/,
    test: /from\s+["']@\/components\/ui\/(?:card|badge|tabs|toggle-group|toggle|empty|separator)["']/,
    fix: "Pages use the Pennant pieces: Card from components/pennant/kit, .pill/.tag for badges, Seg for toggles, .tabs for tabs, EmptyState for empty.",
  },
];

const findings = [];
const optOuts = [];

for (const file of files) {
  const lines = readFileSync(file, "utf8").split("\n");
  lines.forEach((line, i) => {
    for (const rule of rules) {
      if (rule.where && !rule.where.test(file)) continue;
      if (rule.skip && rule.skip.test(file)) continue;
      if (!rule.test.test(line)) continue;
      const ok = line.match(new RegExp(`design-ok\\(${rule.id}\\):\\s*(\\S.*)`));
      if (ok) optOuts.push(`${rel(file)}:${i + 1} ${rule.id}: ${ok[1].replace(/\s*\*\/\s*$/, "")}`);
      else findings.push({ at: `${rel(file)}:${i + 1}`, id: rule.id, fix: rule.fix, line: line.trim().slice(0, 140) });
    }
  });
}

// ---------- whole-file rules ----------

const read = (p) => readFileSync(join(src, p), "utf8");
const main = read("main.tsx");
const pages = readdirSync(join(src, "pages")).filter((f) => f.endsWith(".tsx"));
// Standalone screens outside the app shell (sign-in, the public status page, 404) skip the page shell rule.
const standalone = new Set(["auth.tsx", "status-page.tsx", "not-found.tsx"]);

for (const page of pages) {
  const at = `src/pages/${page}`;
  const text = read(`pages/${page}`);
  if (!main.includes(`@/pages/${page.replace(/\.tsx$/, "")}"`))
    findings.push({ at, id: "route", fix: "Import the page in src/main.tsx and give it a route.", line: "page is not routed" });
  if (!standalone.has(page)) {
    if (!/className="page[ "]/.test(text) && !/className="page"/.test(text))
      findings.push({ at, id: "page-shell", fix: 'Wrap the screen in <div className="page">.', line: "no .page wrapper" });
    if (!/className="ph"|<PageHeader\b/.test(text))
      findings.push({ at, id: "page-shell", fix: 'Open with <header className="ph"> (h1 plus one sentence that answers first) or <PageHeader>.', line: "no .ph header" });
  }
  if (/from\s+["']@\/sample\//.test(text) && !/<SampleNote\b/.test(text))
    findings.push({ at, id: "sample-note", fix: 'Sample data must say so: render <SampleNote module="..."> as the first child of .page.', line: "imports @/sample without SampleNote" });
}

const navTargets = [...read("lib/modules.ts").matchAll(/\bto:\s*"([^"]+)"/g)].map((m) => m[1]);
const routes = new Set([...main.matchAll(/path:\s*"([^"]+)"/g)].map((m) => m[1]));
for (const to of navTargets)
  if (!routes.has(to)) findings.push({ at: "src/lib/modules.ts", id: "route", fix: `Add a route for ${to} in src/main.tsx.`, line: `NAV links to ${to}` });

// ---------- translations ----------
// Every literal t("a.b") key must exist in both languages. Strings on screens that do not call t() are English inline.

function translationKeys() {
  const sf = ts.createSourceFile("i18n.tsx", read("lib/i18n.tsx"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const out = {};
  const collect = (obj, prefix, set) => {
    for (const p of obj.properties) {
      if (!ts.isPropertyAssignment(p)) continue;
      const name = p.name.getText(sf).replace(/^["']|["']$/g, "");
      const key = prefix ? `${prefix}.${name}` : name;
      if (ts.isObjectLiteralExpression(p.initializer)) collect(p.initializer, key, set);
      else set.add(key);
    }
  };
  sf.forEachChild(function visit(node) {
    if (ts.isVariableDeclaration(node) && node.name.getText(sf) === "translations" && node.initializer && ts.isObjectLiteralExpression(node.initializer)) {
      for (const lang of node.initializer.properties) {
        if (!ts.isPropertyAssignment(lang) || !ts.isObjectLiteralExpression(lang.initializer)) continue;
        collect(lang.initializer, "", (out[lang.name.getText(sf)] = new Set()));
      }
    }
    node.forEachChild(visit);
  });
  return out;
}

const keys = translationKeys();
const langs = Object.keys(keys);
if (langs.length < 2) findings.push({ at: "src/lib/i18n.tsx", id: "i18n", fix: "Keep the translations object literal so the check can read it.", line: "could not read translations" });
for (const file of files.filter((f) => f.endsWith(".tsx"))) {
  const text = readFileSync(file, "utf8");
  for (const m of text.matchAll(/(?<![\w.])t\(\s*["']([\w.]+)["']/g)) {
    const missing = langs.filter((l) => !keys[l].has(m[1]));
    if (missing.length) {
      const line = text.slice(0, m.index).split("\n").length;
      findings.push({ at: `${rel(file)}:${line}`, id: "i18n", fix: `Add "${m[1]}" to the ${missing.join(" and ")} translations in src/lib/i18n.tsx.`, line: `t("${m[1]}")` });
    }
  }
}

// ---------- report ----------

if (optOuts.length) {
  console.log(`Opt-outs (${optOuts.length}):`);
  for (const o of optOuts) console.log(`  ${o}`);
  console.log("");
}
if (!findings.length) {
  console.log(`design check: ${files.length} files clean.`);
  process.exit(0);
}
const byRule = Map.groupBy(findings, (f) => f.id);
for (const [id, list] of byRule) {
  console.log(`${id} (${list.length}): ${list[0].fix}`);
  for (const f of list) console.log(`  ${f.at}  ${f.line}`);
  console.log("");
}
console.log(`design check: ${findings.length} finding(s). Fix them or add a design-ok(<rule>): <reason> comment on the line.`);
process.exit(1);

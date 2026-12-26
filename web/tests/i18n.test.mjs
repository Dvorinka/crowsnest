import assert from "node:assert/strict";
import { readFileSync, readdirSync, statSync } from "node:fs";
import { join, relative } from "node:path";
import test from "node:test";
import { fileURLToPath } from "node:url";
import ts from "typescript";

const web = fileURLToPath(new URL("..", import.meta.url));
const src = join(web, "src");
const i18nPath = join(src, "lib", "i18n.tsx");
const i18nCsPath = join(src, "lib", "i18n-cs.ts");

function parseCatalogue(file, variable, langName) {
  const sf = ts.createSourceFile(file, readFileSync(file, "utf8"), ts.ScriptTarget.Latest, true, ts.ScriptKind.TSX);
  const out = { set: new Set(), map: new Map() };
  const collect = (obj, prefix) => {
    for (const prop of obj.properties) {
      if (!ts.isPropertyAssignment(prop)) continue;
      const name = prop.name.getText(sf).replace(/^["']|["']$/g, "");
      const key = prefix ? `${prefix}.${name}` : name;
      if (ts.isObjectLiteralExpression(prop.initializer)) collect(prop.initializer, key);
      else if (ts.isStringLiteral(prop.initializer) || ts.isNoSubstitutionTemplateLiteral(prop.initializer)) {
        out.set.add(key);
        out.map.set(key, prop.initializer.text);
      }
    }
  };
  sf.forEachChild(function visit(node) {
    if (ts.isVariableDeclaration(node) && ts.isIdentifier(node.name) && node.name.text === variable && node.initializer && ts.isObjectLiteralExpression(node.initializer)) {
      if (langName) {
        for (const lang of node.initializer.properties) {
          if (!ts.isPropertyAssignment(lang) || !ts.isObjectLiteralExpression(lang.initializer)) continue;
          if (lang.name.getText(sf).replace(/^["']|["']$/g, "") === langName) collect(lang.initializer, "");
        }
      } else {
        collect(node.initializer, "");
      }
    }
    node.forEachChild(visit);
  });
  return out;
}

function leafKeys() {
  return {
    en: parseCatalogue(i18nPath, "en", null),
    cs: parseCatalogue(i18nCsPath, "cs", null),
  };
}

function walk(dir) {
  return readdirSync(dir).flatMap((name) => {
    const full = join(dir, name);
    return statSync(full).isDirectory() ? walk(full) : [full];
  });
}

test("EN and CS translations expose the same leaf keys and placeholders", () => {
  const langs = leafKeys();
  assert.deepEqual(Object.keys(langs).sort(), ["cs", "en"]);
  const missingInCs = [...langs.en.set].filter((key) => !langs.cs.set.has(key)).sort();
  const missingInEn = [...langs.cs.set].filter((key) => !langs.en.set.has(key)).sort();
  assert.deepEqual(missingInCs, [], "keys missing from cs translations");
  assert.deepEqual(missingInEn, [], "keys missing from en translations");

  const placeholders = (value) => [...value.matchAll(/\{\{(\w+)\}\}/g)].map((m) => m[1]).sort().join(",");
  const mismatched = [...langs.en.map].filter(([key, value]) => placeholders(value) !== placeholders(langs.cs.map.get(key) ?? "")).map(([key]) => key);
  assert.deepEqual(mismatched, [], "placeholder names differ between en and cs");
});

test("literal t() keys across web/src exist in both languages", () => {
  const langs = leafKeys();
  const missing = [];
  for (const file of walk(src)) {
    if (!/\.(tsx?|mjs)$/.test(file) || file === i18nPath) continue;
    const text = readFileSync(file, "utf8");
    for (const match of text.matchAll(/(?<![\w.])t\(\s*["']([\w.]+)["']/g)) {
      const key = match[1];
      for (const lang of ["en", "cs"]) {
        if (!langs[lang].set.has(key)) missing.push(`${relative(web, file)}: t("${key}") missing in ${lang}`);
      }
    }
  }
  assert.deepEqual(missing.sort(), []);
});

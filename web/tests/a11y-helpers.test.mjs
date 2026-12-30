import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import test from "node:test";

import { contrastRatio, meetsWcagAA, parseHexColor, relativeLuminance } from "../src/lib/a11y.ts";
import {
  auditKindLabel,
  auditStatusTone,
  formatAuditMetadata,
  isSensitiveAuditKey,
  sanitizeAuditMetadata,
  truncateAuditText,
} from "../src/modules/settings/audit-helpers.ts";

test("contrast helpers calculate WCAG ratios and reject malformed colours", () => {
  assert.deepEqual(parseHexColor("#fff"), [255, 255, 255]);
  assert.deepEqual(parseHexColor("0a0d0b"), [10, 13, 11]);
  assert.equal(parseHexColor("not-a-colour"), null);
  assert.equal(parseHexColor("#ffff"), null);
  assert.ok(Math.abs(contrastRatio("#000000", "#ffffff") - 21) < 0.01);
  assert.ok(Math.abs(contrastRatio("#ffffff", "#ffffff") - 1) < 0.001);
  assert.ok(Number.isNaN(contrastRatio("zzz", "#ffffff")));
  assert.ok(Number.isNaN(relativeLuminance("#12345")));
  assert.equal(meetsWcagAA("#000000", "#ffffff"), true);
  assert.equal(meetsWcagAA("#777777", "#ffffff"), false);
  assert.equal(meetsWcagAA("#777777", "#ffffff", 3), true);
});

test("theme text tokens pass WCAG AA contrast in light and dark", () => {
  const css = readFileSync(new URL("../src/index.css", import.meta.url), "utf8");
  const block = (selector) => {
    const match = css.match(new RegExp(`${selector}\\s*\\{([^}]*)\\}`));
    assert.ok(match, `missing ${selector} block`);
    return Object.fromEntries([...match[1].matchAll(/--([\w-]+):\s*([^;]+);/g)].map((m) => [m[1], m[2].trim()]));
  };
  const light = block(":root");
  const dark = { ...light, ...block("\\.dark") };
  for (const [name, tokens] of [["light", light], ["dark", dark]]) {
    for (const fg of ["text", "text-2", "text-3"]) {
      for (const bg of ["bg", "raise", "raise-2"]) {
        assert.ok(
          meetsWcagAA(tokens[fg], tokens[bg], 4.5),
          `${name} --${fg} on --${bg} is ${contrastRatio(tokens[fg], tokens[bg]).toFixed(2)}:1`,
        );
      }
    }
    for (const fg of ["green-hi", "amber", "red"]) {
      assert.ok(
        meetsWcagAA(tokens[fg], tokens.raise, 4.5),
        `${name} --${fg} on --raise is ${contrastRatio(tokens[fg], tokens.raise).toFixed(2)}:1`,
      );
    }
  }
});

test("sensitive audit keys are detected case-insensitively", () => {
  for (const key of ["secret", "clientSecret", "TOKEN", "access_token", "password", "passwd", "Cookie", "Authorization", "api_secret_value"]) {
    assert.equal(isSensitiveAuditKey(key), true, key);
  }
  for (const key of ["action", "actor", "projectId", "safe", "count", "keyName"]) {
    assert.equal(isSensitiveAuditKey(key), false, key);
  }
});

test("audit metadata strips secret-like keys recursively before formatting", () => {
  const raw = {
    action: "rotate",
    token: "tok_live_123",
    nested: {
      password: "hunter2",
      cookie: "session=abc",
      authorization: "Bearer xyz",
      keep: "visible",
    },
    list: [{ api_token: "drop-me", name: "fine" }],
  };
  const clean = sanitizeAuditMetadata(raw);
  assert.deepEqual(clean, { action: "rotate", nested: { keep: "visible" }, list: [{ name: "fine" }] });
  const meta = formatAuditMetadata(raw, 80);
  assert.ok(meta);
  for (const secret of ["tok_live_123", "hunter2", "session=abc", "Bearer xyz", "drop-me"]) {
    assert.equal(meta.full.includes(secret), false, `${secret} leaked`);
  }
  assert.equal(meta.summary, meta.full);
});

test("audit metadata summaries are truncated with safe full JSON", () => {
  const meta = formatAuditMetadata({ note: "x".repeat(200) }, 40);
  assert.ok(meta);
  assert.equal(meta.full.length > 40, true);
  assert.equal(meta.summary.length, 40);
  assert.equal(meta.summary.endsWith("..."), true);
  assert.equal(formatAuditMetadata(null), null);
  assert.equal(formatAuditMetadata({}), null);
  assert.equal(formatAuditMetadata([]), null);
  assert.equal(formatAuditMetadata({ token: "only-secret" }), null);
});

test("audit text, kind and status helpers are stable", () => {
  assert.equal(truncateAuditText("short", 10), "short");
  assert.equal(truncateAuditText("0123456789abcdef", 10), "0123456...");
  assert.equal(auditKindLabel("mcp_write"), "MCP write");
  assert.equal(auditKindLabel("deletion"), "Deletion");
  assert.equal(auditKindLabel("custom"), "custom");
  assert.equal(auditStatusTone("denied"), "down");
  assert.equal(auditStatusTone("failed"), "down");
  assert.equal(auditStatusTone("pending"), "warn");
  assert.equal(auditStatusTone("ok"), "up");
  assert.equal(auditStatusTone("completed"), "up");
  assert.equal(auditStatusTone("succeeded"), "up");
  assert.equal(auditStatusTone("SUCCEEDED"), "up");
  assert.equal(auditStatusTone("queued"), "warn");
  assert.equal(auditStatusTone("unknown"), "off");
});

test("audit kind labels follow the active translator", async () => {
  const { cs } = await import("../src/lib/i18n-cs.ts");
  const csT = (key) => key.split(".").reduce((node, part) => node?.[part], cs) ?? key;
  assert.equal(auditKindLabel("config", csT), "Konfigurace");
  assert.equal(auditKindLabel("mcp_write", csT), "MCP zápis");
  assert.equal(auditKindLabel("deletion", csT), "Mazání");
  assert.equal(auditKindLabel("proxmox", csT), "Proxmox");
  assert.equal(auditKindLabel("custom", csT), "custom");
});

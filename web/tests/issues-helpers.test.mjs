import assert from "node:assert/strict";
import test from "node:test";

import {
  buildDsn,
  buildErrorRuleInput,
  buildIssueQuery,
  errorRuleKindLabel,
  errorRuleSummary,
  errorRuleTone,
  formatCount,
  formatFileSize,
  formatFrameContext,
  formatPercent,
  formatWhen,
  ignoreUntilPresets,
  issueQueryKey,
  issueStatusLabel,
  issueStatusTone,
  levelTone,
  parseTags,
  releaseHealthTone,
  sanitizeText,
  shortKey,
  sdkSnippet,
  sdkSnippets,
  summarizePayload,
  summarizeStacktrace,
} from "../src/lib/issues-helpers.ts";

const NOW = Date.parse("2026-03-04T14:00:00Z");

test("issueStatusLabel maps workflow statuses to plain words", () => {
  assert.equal(issueStatusLabel("unresolved"), "Unresolved");
  assert.equal(issueStatusLabel("resolved"), "Resolved");
  assert.equal(issueStatusLabel("ignored"), "Ignored");
  assert.equal(issueStatusLabel("regressed"), "Regressed");
  assert.equal(issueStatusLabel("something-else"), "something-else");
});

test("issueStatusTone maps status to pennant tone", () => {
  assert.equal(issueStatusTone("unresolved"), "down");
  assert.equal(issueStatusTone("regressed"), "down");
  assert.equal(issueStatusTone("resolved"), "up");
  assert.equal(issueStatusTone("ignored"), "off");
  assert.equal(issueStatusTone("unknown"), "off");
});

test("levelTone maps error levels to pennant tones", () => {
  assert.equal(levelTone("error"), "down");
  assert.equal(levelTone("fatal"), "down");
  assert.equal(levelTone("warning"), "warn");
  assert.equal(levelTone("info"), "off");
  assert.equal(levelTone("debug"), "off");
  assert.equal(levelTone("unusual"), "warn");
});

test("formatCount formats thousands with separators", () => {
  assert.equal(formatCount(0), "0");
  assert.equal(formatCount(42), "42");
  assert.equal(formatCount(1204), "1,204");
  assert.equal(formatCount(2_310_000), "2,310,000");
  assert.equal(formatCount(Number.NaN), "0");
});

test("formatPercent clamps crash-free ratios and handles missing data", () => {
  assert.equal(formatPercent(1), "100%");
  assert.equal(formatPercent(0.955), "96%");
  assert.equal(formatPercent(0), "0%");
  assert.equal(formatPercent(1.2), "100%");
  assert.equal(formatPercent(-0.2), "0%");
  assert.equal(formatPercent(Number.NaN), "-");
});

test("releaseHealthTone classifies crash-free health with no sessions off", () => {
  assert.equal(releaseHealthTone(0, 0, 0, 0), "off");
  assert.equal(releaseHealthTone(10, 1, 8, 1), "up");
  assert.equal(releaseHealthTone(10, 0.98, 25, 0.96), "warn");
  assert.equal(releaseHealthTone(10, 0.8, 8, 0.9), "down");
  assert.equal(releaseHealthTone(10, 0.999, 0, 0), "up");
});

test("formatWhen gives relative time for recent, absolute for old", () => {
  assert.equal(formatWhen("2026-03-04T13:59:30Z", NOW), "just now");
  assert.equal(formatWhen("2026-03-04T13:45:00Z", NOW), "15m ago");
  assert.equal(formatWhen("2026-03-04T10:00:00Z", NOW), "4h ago");
  assert.equal(formatWhen("2026-03-01T14:00:00Z", NOW), "3d ago");
  assert.equal(formatWhen("2025-01-01T00:00:00Z", NOW), new Date("2025-01-01T00:00:00Z").toLocaleDateString());
  assert.equal(formatWhen("not-a-date", NOW), "not-a-date");
});

test("buildIssueQuery includes only set filters and always sets limit", () => {
  assert.deepEqual(buildIssueQuery({}), { limit: 50 });
  assert.deepEqual(buildIssueQuery({ status: "unresolved", search: "  timeout  ", limit: 25 }), {
    status: "unresolved",
    search: "timeout",
    limit: 25,
  });
  assert.deepEqual(buildIssueQuery({ environment: "", release: "  ", level: "error", cursor: "abc" }), {
    level: "error",
    cursor: "abc",
    limit: 50,
  });
});

test("issueQueryKey produces stable cache key parts", () => {
  assert.deepEqual(issueQueryKey({ status: "unresolved", search: "x" }), ["unresolved", "", "", "", "x"]);
  assert.deepEqual(issueQueryKey({}), ["", "", "", "", ""]);
});

test("buildDsn produces a Sentry DSN without a secret", () => {
  assert.equal(
    buildDsn("https://errors.example.com", 42, "abc123"),
    "https://abc123@errors.example.com/42",
  );
  assert.equal(
    buildDsn("http://localhost:8080/", 7, "key"),
    "http://key@localhost:8080/7",
  );
  assert.equal(buildDsn("not a url", 7, "key"), "not a url/7");
});

test("sdkSnippet embeds the DSN in a Sentry init call", () => {
  const s = sdkSnippet("https://k@x.example.com/1");
  assert.ok(s.includes('dsn: "https://k@x.example.com/1"'));
  assert.ok(s.includes("Sentry.init({"));
  assert.ok(s.includes("@sentry/browser"));
});

test("sdkSnippets covers browser, node, python and go with the same DSN", () => {
  const dsn = "https://k@x.example.com/1";
  const all = sdkSnippets(dsn);
  assert.deepEqual(all.map((s) => s.id), ["browser", "node", "python", "go"]);
  assert.equal(all[0].code, sdkSnippet(dsn));
  for (const s of all) {
    assert.ok(s.label.length > 0);
    assert.ok(s.code.includes(dsn), `${s.id} snippet embeds the DSN`);
  }
  assert.ok(all[1].code.includes("@sentry/node"));
  assert.ok(all[2].code.includes("sentry_sdk.init"));
  assert.ok(all[3].code.includes("getsentry/sentry-go"));
});

test("sanitizeText strips control chars, collapses whitespace, truncates", () => {
  assert.equal(sanitizeText("hello world"), "hello world");
  assert.equal(sanitizeText("a\x00b\x1Fc"), "abc");
  assert.equal(sanitizeText("  spaced   out  "), "spaced out");
  assert.equal(sanitizeText(42), "");
  assert.equal(sanitizeText(null), "");
  const long = "x".repeat(300);
  const out = sanitizeText(long, 200);
  assert.equal(out.length, 200);
  assert.ok(out.endsWith("\u2026"));
});

test("summarizeStacktrace parses Sentry frame arrays safely", () => {
  const frames = summarizeStacktrace(JSON.stringify({
    frames: [
      { function: "computeTotals", filename: "checkout/summary.ts", lineNo: 41, inApp: true },
      { function: "processTicks", filename: "node:internal", lineNo: 95, inApp: false },
    ],
  }));
  assert.equal(frames.length, 2);
  assert.deepEqual(frames[0], { fn: "computeTotals", file: "checkout/summary.ts", line: 41, inApp: true });
  assert.equal(frames[1].inApp, false);

  // Bare array form
  const bare = summarizeStacktrace(JSON.stringify([{ function: "f", filename: "a.ts", lineNo: 1 }]));
  assert.equal(bare.length, 1);

  // Malformed input yields no frames, never throws
  assert.deepEqual(summarizeStacktrace("not json"), []);
  assert.deepEqual(summarizeStacktrace(null), []);
  assert.deepEqual(summarizeStacktrace({ frames: "nope" }), []);
  assert.deepEqual(summarizeStacktrace({ frames: [null, 42, { function: "ok" }] }), [
    { fn: "ok", file: "", line: 0, inApp: false },
  ]);
});

test("summarizeStacktrace exposes mapped source context and formatFrameContext numbers lines", () => {
  const frames = summarizeStacktrace(JSON.stringify([
    {
      function: "origFn",
      filename: "src/app.js",
      lineno: 2,
      colno: 1,
      in_app: true,
      mapped: true,
      context_line: "  const value = b + 1;",
      pre_context: ["line one"],
      post_context: ["line three"],
    },
  ]));
  assert.equal(frames.length, 1);
  assert.equal(frames[0].context, "  const value = b + 1;");
  assert.deepEqual(frames[0].pre, ["line one"]);
  assert.deepEqual(frames[0].post, ["line three"]);
  assert.equal(frames[0].mapped, true);
  assert.equal(
    formatFrameContext(frames[0]),
    "    1 | line one\n>   2 |   const value = b + 1;\n    3 | line three",
  );
  assert.equal(formatFrameContext({ fn: "f", file: "a.js", line: 1, inApp: true }), "");
});

test("summarizePayload names top-level keys without dumping values", () => {
  assert.equal(summarizePayload(JSON.stringify({ a: 1, b: 2 })), "2 fields: a, b");
  assert.equal(summarizePayload(JSON.stringify({})), "Empty payload.");
  assert.equal(summarizePayload(null), "No payload.");
  assert.equal(summarizePayload("not json"), "No payload.");
  assert.equal(summarizePayload(JSON.stringify([1, 2, 3])), "No payload.");
  const many = Object.fromEntries(Array.from({ length: 12 }, (_, i) => [`key${i}`, i]));
  const s = summarizePayload(JSON.stringify(many));
  assert.ok(s.includes("12 fields"));
  assert.ok(s.includes("+4 more"));
  // Values are never leaked
  assert.ok(!s.includes("secret-value"));
});

test("parseTags reads [key, [[value, count]]] and scalar forms", () => {
  const tags = parseTags(JSON.stringify({
    browser: [["Chrome 131", 61], ["Safari 18", 27]],
    release: [["5.3.1", 100]],
    env: "production",
  }));
  assert.deepEqual(tags, [
    ["browser", [["Chrome 131", 61], ["Safari 18", 27]]],
    ["release", [["5.3.1", 100]]],
    ["env", [["production", 100]]],
  ]);
  assert.deepEqual(parseTags(null), []);
  assert.deepEqual(parseTags("bad json"), []);
  assert.deepEqual(parseTags(JSON.stringify([1, 2])), []);
});

test("ignoreUntilPresets returns 24h and 7d options from now", () => {
  const presets = ignoreUntilPresets(NOW);
  assert.equal(presets.length, 2);
  assert.equal(presets[0].label, "Ignore for 24 hours");
  assert.equal(Date.parse(presets[0].until) - NOW, 24 * 3_600_000);
  assert.equal(presets[1].label, "Ignore for 7 days");
  assert.equal(Date.parse(presets[1].until) - NOW, 7 * 86_400_000);
});

test("shortKey truncates long public keys", () => {
  assert.equal(shortKey("abc123"), "abc123");
  assert.equal(shortKey("abcdef1234567890"), "abcdef12\u2026");
});

test("error rule helpers label kinds, summarize conditions and map state tones", () => {
  assert.equal(errorRuleKindLabel("new_issue"), "New issue");
  assert.equal(errorRuleKindLabel("regression"), "Regression");
  assert.equal(errorRuleKindLabel("frequency"), "Frequency");
  assert.equal(errorRuleKindLabel("crash_free"), "Crash-free rate");
  assert.equal(errorRuleKindLabel("other"), "other");
  assert.match(errorRuleSummary({ kind: "frequency", threshold: 10, windowMinutes: 15 }), /10 or more events in 15 minutes/);
  assert.match(errorRuleSummary({ kind: "crash_free", threshold: 95, windowMinutes: 60 }), /below 95%/);
  assert.equal(errorRuleTone({ enabled: false, state: "firing" }), "off");
  assert.equal(errorRuleTone({ enabled: true, state: "firing" }), "down");
  assert.equal(errorRuleTone({ enabled: true, state: "pending" }), "warn");
  assert.equal(errorRuleTone({ enabled: true, state: "inactive" }), "up");
});

test("buildErrorRuleInput validates form fields and builds API payloads", () => {
  assert.deepEqual(buildErrorRuleInput({ name: " ", kind: "new_issue", enabled: true, severity: "warning", threshold: "", windowMinutes: "60", channelId: "" }).error, "Give the rule a name.");
  assert.ok(buildErrorRuleInput({ name: "x", kind: "frequency", enabled: true, severity: "warning", threshold: "0", windowMinutes: "60", channelId: "" }).error);
  assert.ok(buildErrorRuleInput({ name: "x", kind: "frequency", enabled: true, severity: "warning", threshold: "5", windowMinutes: "2000", channelId: "" }).error);
  assert.ok(buildErrorRuleInput({ name: "x", kind: "crash_free", enabled: true, severity: "warning", threshold: "120", windowMinutes: "60", channelId: "" }).error);
  const built = buildErrorRuleInput({ name: " Spikes ", kind: "frequency", enabled: true, severity: "critical", threshold: "10", windowMinutes: "15", channelId: "ch_1" });
  assert.deepEqual(built.input, { name: "Spikes", kind: "frequency", enabled: true, severity: "critical", threshold: 10, windowMinutes: 15, channelId: "ch_1" });
  const noChannel = buildErrorRuleInput({ name: "New", kind: "new_issue", enabled: false, severity: "info", threshold: "999", windowMinutes: "999", channelId: "  " });
  assert.deepEqual(noChannel.input, { name: "New", kind: "new_issue", enabled: false, severity: "info", threshold: 0, windowMinutes: 60 });
});

test("issues helpers use the active translator for Czech labels and messages", async () => {
  const { cs } = await import("../src/lib/i18n-cs.ts");
  const csT = (key, vars = {}) => {
    const value = key.split(".").reduce((node, part) => node?.[part], cs);
    if (typeof value !== "string") return key;
    return value.replace(/\{\{(\w+)\}\}/g, (_m, k) => (vars[k] === undefined ? `{{${k}}}` : String(vars[k])));
  };
  assert.equal(issueStatusLabel("unresolved", csT), "Nevyřešené");
  assert.equal(formatWhen("2026-03-04T13:45:00Z", NOW, csT), "před 15 min");
  assert.equal(ignoreUntilPresets(NOW, csT)[0].label, "Ignorovat na 24 hodin");
  assert.equal(sdkSnippets("https://k@x.example.com/1", csT)[0].label, "Prohlížeč");
  assert.equal(summarizePayload(JSON.stringify({ a: 1, b: 2 }), csT), "2 polí: a, b");
  assert.equal(summarizePayload(JSON.stringify({}), csT), "Prázdná data.");
  assert.equal(errorRuleKindLabel("frequency", csT), "Frekvence");
  assert.match(errorRuleSummary({ kind: "frequency", threshold: 10, windowMinutes: 15 }, csT), /10 a více událostech za 15 minut/);
  assert.equal(buildErrorRuleInput({ name: " ", kind: "new_issue", enabled: true, severity: "warning", threshold: "", windowMinutes: "60", channelId: "" }, csT).error, "Zadejte pravidlu název.");
  assert.notEqual(formatCount(1234567, "cs-CZ"), "1,234,567");
});

test("formatFileSize formats bytes, KB and MB", () => {
  assert.equal(formatFileSize(0), "0 B");
  assert.equal(formatFileSize(512), "512 B");
  assert.equal(formatFileSize(1536), "1.5 KB");
  assert.equal(formatFileSize(2 * 1024 * 1024), "2.0 MB");
  assert.equal(formatFileSize(-1), "0 B");
  assert.equal(formatFileSize(Number.NaN), "0 B");
});

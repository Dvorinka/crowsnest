import assert from "node:assert/strict";
import test from "node:test";

import {
  DEFAULT_SESSION_RANGE,
  buildMarkers,
  buildReplayDocument,
  displayReplayUrl,
  filterSessions,
  formatReplayTime,
  formatStartedAt,
  markerTimes,
  normalizeReplayEvents,
  pageUrlAt,
  parseSessionRange,
  replayTimeline,
  sanitizeCss,
  sanitizeReplaySnapshot,
  sessionTone,
  shortDistinctId,
  snapshotAt,
} from "../src/modules/sessions/helpers.ts";

const START = Date.parse("2026-12-25T10:00:00Z");

function el(tagName, attributes = {}, childNodes = []) {
  return { type: 2, tagName, attributes, childNodes };
}

function text(textContent) {
  return { type: 3, textContent };
}

test("parseSessionRange accepts 24h and 7d and falls back to 24h", () => {
  assert.equal(parseSessionRange("24h"), "24h");
  assert.equal(parseSessionRange("7d"), "7d");
  assert.equal(parseSessionRange("30d"), DEFAULT_SESSION_RANGE);
  assert.equal(parseSessionRange(null), DEFAULT_SESSION_RANGE);
});

test("normalizeReplayEvents sorts by time and unwraps payloads", () => {
  const events = normalizeReplayEvents([
    { type: 3, timestamp: START + 2000, data: "{\"x\":1}" },
    null,
    "bad",
    { payload: { type: "2", timestamp: START + 1000, data: { node: { type: 0 } } } },
    { event: { type: 4, timestamp: new Date(START + 3000).toISOString(), data: { href: "/a" } } },
    { type: 5, timestamp: "not-a-time" },
  ]);
  assert.deepEqual(events.map((event) => event.type), [2, 3, 4]);
  assert.equal(events[0].timestamp, START + 1000);
  assert.equal(events[0].sourceIndex, 3);
  assert.equal(events[1].sourceIndex, 0);
  assert.deepEqual(events[1].data, { x: 1 });
});

test("replayTimeline keeps session duration when events are inside it and extends for late events", () => {
  const timeline = replayTimeline({
    session: { startedAt: "2026-12-25T10:00:00Z", durationMs: 30_000 },
    events: [
      { type: 4, timestamp: START + 1000, data: { href: "/" } },
      { type: 2, timestamp: START + 20_000, data: { node: { type: 0 } } },
    ],
  });
  assert.equal(timeline.startMs, START);
  assert.equal(timeline.durationMs, 30_000);

  const late = replayTimeline({
    session: { startedAt: "2026-12-25T10:00:00Z", durationMs: 5_000 },
    events: [{ type: 4, timestamp: START + 20_000, data: { href: "/late" } }],
  });
  assert.equal(late.durationMs, 20_000);

  const fromEvents = replayTimeline({
    session: null,
    events: [{ type: 4, timestamp: START + 5000, data: {} }],
  });
  assert.equal(fromEvents.startMs, START + 5000);
  assert.equal(fromEvents.durationMs, 1);
});

test("snapshotAt picks the latest full snapshot and falls back to the first", () => {
  const events = normalizeReplayEvents([
    { type: 2, timestamp: START + 1000, data: { node: { type: 2, tagName: "body", childNodes: [text("first")] } } },
    { type: 3, timestamp: START + 4000, data: {} },
    { type: 2, timestamp: START + 8000, data: { node: { type: 2, tagName: "body", childNodes: [text("second")] } } },
  ]);
  const atStart = snapshotAt(events, 0, START);
  assert.equal(atStart?.childNodes?.[0]?.textContent, "first");
  const middle = snapshotAt(events, 5000, START);
  assert.equal(middle?.childNodes?.[0]?.textContent, "first");
  const later = snapshotAt(events, 9000, START);
  assert.equal(later?.childNodes?.[0]?.textContent, "second");
  assert.equal(snapshotAt([], 5000, START), null);
});

test("pageUrlAt follows meta events and falls back to the first URL", () => {
  const events = normalizeReplayEvents([
    { type: 4, timestamp: START + 1000, data: { href: "https://shop.test/" } },
    { type: 4, timestamp: START + 10_000, data: { href: "https://shop.test/cart" } },
  ]);
  assert.equal(pageUrlAt(events, 0, START), "https://shop.test/");
  assert.equal(pageUrlAt(events, 5000, START), "https://shop.test/");
  assert.equal(pageUrlAt(events, 15_000, START), "https://shop.test/cart");
  assert.equal(displayReplayUrl("https://shop.test/cart?x=1"), "shop.test/cart?x=1");
  assert.equal(displayReplayUrl("https://shop.test/"), "shop.test");
  assert.equal(displayReplayUrl(""), "about:blank");
  assert.equal(displayReplayUrl("not a url"), "not a url");
});

test("formatReplayTime formats minutes and hours", () => {
  assert.equal(formatReplayTime(0), "0:00");
  assert.equal(formatReplayTime(65_000), "1:05");
  assert.equal(formatReplayTime(3_665_000), "1:01:05");
  assert.equal(formatReplayTime(Number.NaN), "0:00");
});

test("markerTimes maps raw event indices to clamped timeline offsets", () => {
  const events = normalizeReplayEvents([
    { type: 4, timestamp: START + 1000, data: {} },
    { type: 5, timestamp: START + 5000, data: {} },
    { type: 3, timestamp: START + 9000, data: {} },
  ]);
  // Marker arrays are indices into the raw events array returned by the API.
  assert.deepEqual(markerTimes([2, 0], events, START, 10_000), [1000, 9000]);
  assert.deepEqual(markerTimes([1], events, START, 3000), [3000]);
  assert.deepEqual(markerTimes([99, NaN], events, START, 10_000), []);
  assert.deepEqual(markerTimes([], events, START, 10_000), []);
});

test("buildMarkers orders markers by time with plain labels", () => {
  const events = normalizeReplayEvents([
    { type: 4, timestamp: START + 1000, data: {} },
    { type: 3, timestamp: START + 6000, data: {} },
    { type: 5, timestamp: START + 2000, data: {} },
  ]);
  const result = buildMarkers([2], [1], events, START, 10_000);
  assert.deepEqual(result.errors, [2000]);
  assert.deepEqual(result.rage, [6000]);
  assert.deepEqual(result.markers.map((marker) => marker.kind), ["error", "rage"]);
  assert.equal(result.markers[0].label, "Error at 0:02");
  assert.equal(result.markers[1].label, "Rage click at 0:06");
});

test("sanitizeCss strips imports, url loads and style-tag breakouts", () => {
  const css = "@import url(https://evil.example/x.css); body{background:url('https://evil.example/x.png')} .x{width:expression(1)} </style><script>alert(1)</script>";
  const out = sanitizeCss(css);
  assert.ok(!out.includes("@import"));
  assert.ok(!out.includes("https://evil"));
  assert.ok(!out.includes("expression("));
  assert.ok(!out.includes("</style"));
  assert.ok(!out.includes("<script"));
});

test("sanitizeReplaySnapshot and buildReplayDocument strip untrusted tags, handlers and URLs", () => {
  const tree = {
    type: 0,
    childNodes: [
      {
        type: 2,
        tagName: "html",
        childNodes: [
          {
            type: 2,
            tagName: "head",
            childNodes: [
              {
                type: 2,
                tagName: "style",
                childNodes: [text("@import url(https://evil.example/a.css); body{background:url(https://evil.example/b.png)} </style><script>alert(1)</script>")],
              },
              { type: 2, tagName: "meta", attributes: { httpEquiv: "refresh", content: "0;url=https://evil.example" } },
            ],
          },
          {
            type: 2,
            tagName: "body",
            attributes: { onload: "alert(1)", style: "background:url(https://evil.example/c.png)" },
            childNodes: [
              { type: 2, tagName: "script", childNodes: [text("alert(1)")] },
              { type: 2, tagName: "iframe", attributes: { src: "https://evil.example/frame" } },
              { type: 2, tagName: "object", attributes: { data: "https://evil.example/obj" } },
              { type: 2, tagName: "embed", attributes: { src: "https://evil.example/embed" } },
              { type: 2, tagName: "link", attributes: { href: "https://evil.example/link" } },
              { type: 2, tagName: "meta", attributes: { httpEquiv: "refresh" } },
              {
                type: 2,
                tagName: "div",
                attributes: {
                  onclick: "alert(1)",
                  href: "javascript:alert(1)",
                  src: "data:text/html,<script>alert(1)</script>",
                  title: "ok",
                },
                childNodes: [text('Hello <world> & "friends"')],
              },
              el("a", { href: "#section" }, [text("Jump")]),
              el("a", { href: "javascript:alert(1)" }, [text("Bad")]),
              el("img", { src: "https://evil.example/img.png", alt: "safe alt" }),
            ],
          },
        ],
      },
    ],
  };

  const { head, body } = sanitizeReplaySnapshot(tree);
  assert.ok(head.includes("<style>"));
  assert.ok(!head.includes("httpEquiv"));
  assert.ok(!body.includes("<script"));
  assert.ok(!body.includes("<iframe"));
  assert.ok(!body.includes("<object"));
  assert.ok(!body.includes("<embed"));
  assert.ok(!body.includes("<link"));
  assert.ok(!body.includes("<meta"));
  assert.ok(!body.includes("alert(1)"));
  assert.ok(!body.includes("onload"));
  assert.ok(!body.includes("onclick"));
  assert.ok(!body.includes("javascript:"));
  assert.ok(!body.includes("data:"));
  assert.ok(!body.includes("https://evil"));
  assert.ok(body.includes("Hello &lt;world&gt; &amp; &quot;friends&quot;"));
  assert.ok(body.includes('href="#section"'));
  assert.ok(!body.includes('href="javascript:alert(1)"'));
  assert.ok(body.includes('alt="safe alt"'));
  assert.ok(body.includes("<img"));

  const doc = buildReplayDocument(tree);
  assert.ok(doc.startsWith("<!doctype html>"));
  assert.ok(doc.includes("Content-Security-Policy"));
  assert.ok(doc.includes("default-src &#39;none&#39;") || doc.includes("default-src 'none'"));
  assert.ok(!doc.includes("https://evil"));
  assert.ok(!doc.includes("<script"));
  assert.ok(!doc.includes("javascript:"));
  assert.equal(buildReplayDocument(null), "");
});

test("session list helpers filter and tone", () => {
  const sessions = [
    { sessionId: "s-1", distinctId: "user-alpha", browser: "Chrome", device: "Desktop", country: "DE", errorCount: 0, rageClickCount: 0 },
    { sessionId: "s-2", distinctId: "user-beta", browser: "Safari", device: "Mobile", country: "CZ", errorCount: 2, rageClickCount: 0 },
    { sessionId: "s-3", distinctId: "user-gamma", browser: "Firefox", device: "Desktop", country: "US", errorCount: 0, rageClickCount: 3 },
  ];
  assert.equal(filterSessions(sessions, "").length, 3);
  assert.deepEqual(filterSessions(sessions, "ALPHA").map((session) => session.sessionId), ["s-1"]);
  assert.deepEqual(filterSessions(sessions, "safari").map((session) => session.sessionId), ["s-2"]);
  assert.deepEqual(filterSessions(sessions, "cz").map((session) => session.sessionId), ["s-2"]);
  assert.equal(sessionTone(sessions[0]), "up");
  assert.equal(sessionTone(sessions[1]), "down");
  assert.equal(sessionTone(sessions[2]), "warn");
  assert.equal(shortDistinctId("short"), "short");
  assert.equal(shortDistinctId("a-very-long-distinct-id-value", 10), "a-very-lo…");
  assert.equal(shortDistinctId(""), "Anonymous");
});

test("formatStartedAt shows recent relative times and stable older dates", () => {
  const now = Date.parse("2026-12-25T12:00:00Z");
  assert.equal(formatStartedAt("2026-12-25T11:59:40Z", now), "just now");
  assert.equal(formatStartedAt("2026-12-25T11:45:00Z", now), "15m ago");
  assert.equal(formatStartedAt("2026-12-25T09:00:00Z", now), "3h ago");
  assert.equal(formatStartedAt("not-a-date", now), "not-a-date");
});


test("replay player masks input values and sensitive blocks by default", () => {
  const tree = {
    type: 0,
    childNodes: [
      {
        type: 2,
        tagName: "body",
        childNodes: [
          { type: 2, tagName: "input", attributes: { type: "email", value: "customer@example.com" } },
          { type: 2, tagName: "textarea", attributes: { name: "note" }, childNodes: [text("private note text")] },
          { type: 2, tagName: "div", attributes: { "data-sensitive": "true" }, childNodes: [text("secret account balance")] },
          { type: 2, tagName: "div", attributes: { class: "card ph-no-capture" }, childNodes: [text("hidden card number")] },
          { type: 2, tagName: "p", childNodes: [text("Public heading")] },
        ],
      },
    ],
  };
  const { body } = sanitizeReplaySnapshot(tree);
  for (const secret of ["customer@example.com", "private note text", "secret account balance", "hidden card number"]) {
    assert.ok(!body.includes(secret), `replay leaked ${secret}: ${body}`);
  }
  assert.ok(body.includes("••••"));
  assert.ok(body.includes("Public heading"));
  const doc = buildReplayDocument(tree);
  assert.ok(!doc.includes("customer@example.com"));
});

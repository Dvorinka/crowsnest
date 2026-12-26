package api

import (
	"net/http"

	"github.com/gin-gonic/gin"
)

// pageviewScriptJS is served as a standalone browser tag. It keeps its random
// distinct id in memory and sends one $pageview plus web vitals to /e/, so the
// tag works on pages with no cookies or local storage available.
const pageviewScriptJS = `(function () {
  if (window.__crowsnestPageview) return;
  window.__crowsnestPageview = true;
  var doc = document;
  var script = doc.currentScript;
  var key = "";
  try {
    var u = new URL(script && script.src ? script.src : "", location.href);
    key = u.searchParams.get("key") || "";
  } catch (e) {}
  if (!key && script) key = script.getAttribute("data-key") || "";
  if (!key) return;
  var id = "";
  try {
    var a = new Uint8Array(16);
    (window.crypto || window.msCrypto).getRandomValues(a);
    for (var i = 0; i < a.length; i++) id += ("0" + a[i].toString(16)).slice(-2);
  } catch (e) {
    id = "anon-" + Math.random().toString(36).slice(2) + Date.now().toString(36);
  }
  function send(events) {
    if (!events.length) return;
    var body = JSON.stringify({ api_key: key, batch: events });
    var url = "/e/";
    if (navigator.sendBeacon) {
      try {
        if (navigator.sendBeacon(url, new Blob([body], { type: "text/plain" }))) return;
      } catch (e) {}
    }
    try {
      fetch(url, { method: "POST", body: body, headers: { "Content-Type": "text/plain" }, keepalive: true, credentials: "omit" });
    } catch (e) {}
  }
  function event(name, props) {
    return { event: name, distinct_id: id, timestamp: new Date().toISOString(), properties: props || {} };
  }
  send([event("$pageview", { $current_url: location.href, $pathname: location.pathname, $referrer: doc.referrer || "" })]);
  var lcp = 0, cls = 0, inp = 0, flushed = false;
  var vitals = [];
  function record(metric, value) {
    if (typeof value !== "number" || !isFinite(value) || value < 0) return;
    vitals.push(event("$web_vitals", { metric: metric, value: value, page: location.pathname, $current_url: location.href }));
  }
  function observe(type, options, fn) {
    try {
      if (!window.PerformanceObserver) return;
      new PerformanceObserver(function (list) { fn(list.getEntries()); }).observe(Object.assign({ type: type, buffered: true }, options || {}));
    } catch (e) {}
  }
  observe("largest-contentful-paint", null, function (entries) {
    if (entries.length) lcp = entries[entries.length - 1].startTime;
  });
  observe("layout-shift", null, function (entries) {
    entries.forEach(function (entry) { if (!entry.hadRecentInput) cls += entry.value; });
  });
  observe("event", { durationThreshold: 40 }, function (entries) {
    entries.forEach(function (entry) { if (entry.duration > inp) inp = entry.duration; });
  });
  function flush() {
    if (flushed) return;
    flushed = true;
    if (lcp > 0) record("lcp", lcp);
    if (cls >= 0) record("cls", cls);
    if (inp > 0) record("inp", inp);
    try {
      var paints = performance.getEntriesByType("paint") || [];
      for (var i = 0; i < paints.length; i++) if (paints[i].name === "first-contentful-paint") record("fcp", paints[i].startTime);
      var nav = (performance.getEntriesByType("navigation") || [])[0];
      if (nav && nav.responseStart > 0) record("ttfb", nav.responseStart);
    } catch (e) {}
    send(vitals);
  }
  window.addEventListener("pagehide", flush);
  doc.addEventListener("visibilitychange", function () { if (doc.visibilityState === "hidden") flush(); });
})();
`

func pageviewScript(c *gin.Context) {
	c.Header("Cache-Control", "public, max-age=300")
	c.Data(http.StatusOK, "application/javascript; charset=utf-8", []byte(pageviewScriptJS))
}

import assert from "node:assert/strict";
import test from "node:test";

import { browserStatus, browserTitle, publicMonitorStatus, publicStatusHeadline, publicStatusHasUnknown, publicStatusState, statusRank, worstStatus } from "../src/lib/browser-status.ts";
import { chartMarks, expiryDays, projectOrderRank, runsOutNext, signalRank } from "../src/components/pennant/home-signals.ts";

const entity = (id, status, kind = "check", sample = false) => ({ id, kind, status, ...(sample ? { sample: true } : {}) });
const incident = (id, monitorId, state = "open") => ({ id, monitorId, state });

test("severity is deterministic: down, degraded, up, paused, then empty", () => {
  assert.deepEqual(statusRank, { down: 0, warn: 1, up: 2, off: 3 });
  assert.equal(worstStatus([]), "off");
  assert.equal(worstStatus([entity("check:1", "off")]), "off");
  assert.equal(worstStatus([entity("check:1", "off"), entity("check:2", "up")]), "up");
  assert.equal(worstStatus([entity("check:1", "up"), entity("check:2", "warn")]), "warn");
  assert.equal(worstStatus([entity("check:1", "warn"), entity("check:2", "down")]), "down");
  const states = ["down", "warn", "up", "off"];
  for (const first of states) {
    for (const second of states) {
      assert.equal(worstStatus([entity("a", first), entity("b", second)]), worstStatus([entity("b", second), entity("a", first)]));
    }
  }
});

test("open incidents drive down and are not counted twice with their check", () => {
  const status = browserStatus({
    entities: [entity("check:m1", "down"), entity("domain:example.test", "warn", "domain")],
    incidents: [incident("i1", "m1"), incident("i2", "m1", "resolved")],
  });
  assert.equal(status.state, "down");
  assert.equal(status.openCount, 2);
  assert.equal(status.empty, false);
  assert.equal(browserTitle("Uptime", status), "(2) Uptime - crowsnest");
});

test("no-open-state cases distinguish healthy, paused, empty, and sample data", () => {
  const healthy = browserStatus({ entities: [entity("check:m1", "up"), entity("check:m2", "off")], incidents: [] });
  assert.equal(healthy.state, "up");
  assert.equal(healthy.openCount, 0);
  assert.equal(browserTitle("Home", healthy), "Home - crowsnest");

  const paused = browserStatus({ entities: [entity("check:m1", "off")], incidents: [] });
  assert.equal(paused.state, "off");
  assert.equal(paused.openCount, 0);

  const empty = browserStatus({ entities: [], incidents: [] });
  assert.equal(empty.state, "off");
  assert.equal(empty.empty, true);
  assert.equal(browserTitle(undefined, empty), "crowsnest");

  const sampleOnly = browserStatus({ entities: [entity("service:api", "down", "service", true)], incidents: [] });
  assert.equal(sampleOnly.state, "off");
  assert.equal(sampleOnly.openCount, 0);
  assert.equal(sampleOnly.empty, true);
});

test("degraded and unrepresented problems contribute to the title count", () => {
  const status = browserStatus({ entities: [entity("check:m1", "warn")], incidents: [] });
  assert.equal(status.state, "warn");
  assert.equal(status.openCount, 1);
  assert.equal(browserTitle("Uptime", status), "(1) Uptime - crowsnest");
});

test("public status states preserve outage, maintenance, paused, empty, and healthy semantics", () => {
  assert.equal(publicStatusState([{ status: "up" }, { status: "down" }]), "down");
  assert.equal(publicStatusState([{ status: "up" }, { status: "degraded" }]), "warn");
  assert.equal(publicStatusState([{ status: "up", maintenance: true }]), "off");
  assert.equal(publicStatusState([{ status: "paused" }]), "off");
  assert.equal(publicStatusState([]), "off");
  assert.equal(publicStatusState([{ status: "up" }, { status: "paused" }]), "up");
  assert.equal(publicStatusState([{ status: "up" }]), "up");
  assert.equal(publicStatusState([{ status: "up" }, {}]), "off");
  assert.equal(publicStatusState([{ status: "unexpected" }]), "off");
});

test("unknown public states stay lowered and never claim operational health", () => {
  assert.equal(publicMonitorStatus(undefined), "paused");
  assert.equal(publicMonitorStatus("unexpected"), "paused");
  assert.equal(publicMonitorStatus("down"), "down");
  assert.equal(publicStatusHasUnknown([{ status: "up" }, {}]), true);
  assert.equal(publicStatusHasUnknown([{ status: "up" }, { status: "paused" }]), false);
  assert.equal(publicStatusHeadline([]), "statusPage.noData");
  assert.equal(publicStatusHeadline([{ status: "unexpected" }]), "statusPage.noData");
  assert.equal(publicStatusHeadline([{ status: "up" }, {}]), "statusPage.noData");
  assert.equal(publicStatusHeadline([{ status: "up", maintenance: true }, {}]), "statusPage.noData");
  assert.equal(publicStatusHeadline([{ status: "down" }, {}]), "statusPage.partialOutage");
  assert.equal(publicStatusHeadline([{ status: "degraded" }, {}]), "statusPage.degradedPerformance");
  assert.equal(publicStatusHeadline([{ status: "up", maintenance: true }]), "statusPage.maintenanceInProgress");
  assert.equal(publicStatusHeadline([{ status: "paused" }]), "statusPage.paused");
  assert.equal(publicStatusHeadline([{ status: "up" }]), "statusPage.allSystemsOperational");
});

test("loading and error are neutral and explicit, with error taking precedence", () => {
  const loading = browserStatus({ entities: [], incidents: [], loading: true });
  assert.equal(loading.state, "off");
  assert.equal(loading.openCount, 0);
  assert.equal(browserTitle("Uptime", loading), "Uptime - crowsnest - Loading");

  const failed = browserStatus({ entities: [entity("check:m1", "down")], incidents: [], loading: true, error: true });
  assert.equal(failed.state, "off");
  assert.equal(failed.openCount, 0);
  assert.equal(browserTitle("Uptime", failed), "Uptime - crowsnest - Status unavailable");
});

test("expiry days parse real entity values and never invent a date", () => {
  assert.equal(expiryDays("expires in 12 days"), 12);
  assert.equal(expiryDays("expires in 1 day"), 1);
  assert.equal(expiryDays("expires in -3 days"), -3);
  assert.equal(expiryDays("expires in 0 days"), 0);
  assert.equal(expiryDays("no expiry data"), null);
  assert.equal(expiryDays("unverified"), null);
  assert.equal(expiryDays("paused"), null);
  assert.equal(expiryDays("823 ms"), null);
  assert.equal(expiryDays("CPU 41%"), null);
});

test("runs out next orders real expiries soonest first and skips unknown dates", () => {
  const ent = (id, kind, value) => ({ id, kind, name: id, status: "up", value });
  const rows = runsOutNext([
    ent("check:1", "check", "823 ms"),
    ent("domain:b.test", "domain", "expires in 40 days"),
    ent("domain:a.test", "domain", "expires in -2 days"),
    ent("cert:a.test", "cert", "expires in 5 days"),
    ent("domain:c.test", "domain", "no expiry data"),
    ent("domain:d.test", "domain", "unverified"),
  ]);
  assert.deepEqual(rows.map((r) => [r.entity.id, r.days]), [
    ["domain:a.test", -2],
    ["cert:a.test", 5],
    ["domain:b.test", 40],
  ]);
  // overdue sorts before upcoming, and the limit holds
  assert.equal(runsOutNext([ent("domain:a.test", "domain", "expires in 9 days"), ent("domain:b.test", "domain", "expires in 3 days")], 1).length, 1);
  assert.equal(runsOutNext([ent("domain:a.test", "domain", "expires in 9 days"), ent("domain:b.test", "domain", "expires in 3 days")], 1)[0].entity.id, "domain:b.test");
  // equal days break by name
  assert.deepEqual(
    runsOutNext([ent("domain:z.test", "domain", "expires in 7 days"), ent("domain:a.test", "domain", "expires in 7 days")]).map((r) => r.entity.id),
    ["domain:a.test", "domain:z.test"],
  );
  // nothing known means an empty list, not a fabricated ranking
  assert.deepEqual(runsOutNext([ent("domain:a.test", "domain", "no expiry data")]), []);
});

test("a failed project read ranks as needing attention, never as healthy", () => {
  assert.equal(signalRank.down, 0);
  assert.equal(projectOrderRank("down", false), 0);
  assert.equal(projectOrderRank("warn", false), 1);
  assert.equal(projectOrderRank("up", false), 2);
  assert.equal(projectOrderRank("off", false), 3);
  // a read failure outranks healthy and disabled projects but not a real outage
  assert.equal(projectOrderRank("off", true), signalRank.warn);
  assert.equal(projectOrderRank("up", true), signalRank.warn);
  assert.ok(projectOrderRank("down", false) < projectOrderRank("up", true));
  assert.ok(projectOrderRank("up", true) < projectOrderRank("up", false));
  assert.ok(projectOrderRank("up", true) < projectOrderRank("off", false));
});

test("confirmed domain changes and deploy events reach chart markers inside the window", () => {
  const day = new Date();
  day.setHours(0, 0, 0, 0);
  const at = (minutes) => new Date(day.getTime() + minutes * 60000).toISOString();
  const marks = chartMarks(
    [
      { occurredAt: at(30), kind: "deploy", version: "v2", title: "Deploy" },
      { occurredAt: at(10), kind: "config", title: "Applied config" },
    ],
    [{ confirmedAt: at(20), domainName: "example.test", section: "dns" }],
    15,
  );
  assert.deepEqual(marks.map((m) => m.label), ["example.test dns", "deploy v2"]);
  assert.deepEqual(marks.map((m) => m.min), [20, 30]);
});

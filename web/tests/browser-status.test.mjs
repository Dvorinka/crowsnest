import assert from "node:assert/strict";
import test from "node:test";

import { browserStatus, browserTitle, publicMonitorStatus, publicStatusHeadline, publicStatusHasUnknown, publicStatusState, statusRank, worstStatus } from "../src/lib/browser-status.ts";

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

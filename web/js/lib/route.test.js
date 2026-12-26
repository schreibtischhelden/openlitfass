// Unit tests for lib/route.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { decodeHash, parseRoute, periodRoute } from "./route.js";

for (const [page, hash, want] of [
  ["events", "", { view: "list", period: "day", day: "" }],
  ["events", "2026-12-23", { view: "list", period: "day", day: "2026-12-23" }],
  ["events", "jazz-1a2b3c4d", { view: "detail", id: "jazz-1a2b3c4d" }],
  ["events", "2026-02-31", { view: "detail", id: "2026-02-31" }],
  ["weekend", "", { view: "list", period: "weekend", day: "" }],
  ["weekend", "2026-12-26", { view: "list", period: "weekend", day: "2026-12-26" }],
  ["weekend", "soon", { view: "list", period: "weekend", day: "" }],
  ["period", "", { view: "list", period: "period", day: "", days: 7 }],
  ["period", "2026-12-23", { view: "list", period: "period", day: "2026-12-23", days: 7 }],
  ["period", "2027-06-11/3", { view: "list", period: "period", day: "2027-06-11", days: 3 }],
  ["period", "2027-06-11/365", { view: "list", period: "period", day: "2027-06-11", days: 60 }],
  ["period", "2027-06-11/0", { view: "list", period: "period", day: "", days: 7 }],
  ["period", "2027-06-31/3", { view: "list", period: "period", day: "", days: 7 }],
  ["places", "", { view: "places" }],
  ["places", "park-am-weissen-see", { view: "place", id: "park-am-weissen-see" }],
  ["saved", "", { view: "saved" }],
  ["about", "", { view: "about" }],
  ["settings", "", { view: "settings" }]
]) {
  test(`parseRoute reads ${page}/#${hash}`, () => assert.deepEqual(parseRoute(page, hash), want));
}

for (const [page, hash] of [["events", ""], ["events", "2026-12-23"], ["weekend", "2026-12-26"], ["period", "2026-12-23"], ["period", "2027-06-11/3"]]) {
  test(`periodRoute writes ${page}/#${hash} as parseRoute reads it`, () => {
    const { period, day, days = 7 } = parseRoute(page, hash);
    assert.deepEqual(periodRoute(period, day, days), { page, hash });
  });
}

for (const [hash, want] of [
  ["#caf%C3%A9", "café"],
  ["2026-12-26", "2026-12-26"],
  ["#", ""],
  ["#%", ""],
  ["#%E0", ""],
  ["#%zz", ""]
]) {
  test(`decodeHash reads ${hash}`, () => assert.equal(decodeHash(hash), want));
}

// Unit tests for lib/route.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { decodeHash, parseRoute, periodHash } from "./route.js";

for (const [hash, want] of [
  ["", { view: "list" }],
  ["tag/2026-12-23", { view: "list", period: "tag", day: "2026-12-23" }],
  ["wochenende/2026-12-26", { view: "list", period: "wochenende", day: "2026-12-26" }],
  ["woche/2026-12-23", { view: "list", period: "zeitraum", day: "2026-12-23", days: 7 }],
  ["zeitraum/2027-06-11/3", { view: "list", period: "zeitraum", day: "2027-06-11", days: 3 }],
  ["zeitraum/2027-06-11/365", { view: "list", period: "zeitraum", day: "2027-06-11", days: 60 }],
  ["zeitraum/2027-06-11/0", { view: "detail", id: "zeitraum/2027-06-11/0" }],
  ["zeitraum/2027-06-31/3", { view: "detail", id: "zeitraum/2027-06-31/3" }],
  ["gemerkt", { view: "saved" }],
  ["ueber", { view: "about" }],
  ["einstellungen", { view: "settings" }],
  ["orte", { view: "places" }],
  ["ort/park-am-weissen-see", { view: "place", id: "park-am-weissen-see" }],
  ["jazz-1a2b3c4d", { view: "detail", id: "jazz-1a2b3c4d" }],
  ["tag/morgen", { view: "detail", id: "tag/morgen" }]
]) {
  test(`parseRoute reads #${hash}`, () => assert.deepEqual(parseRoute(hash), want));
}

for (const hash of ["tag/2026-12-23", "wochenende/2026-12-26", "woche/2026-12-23", "zeitraum/2027-06-11/3"]) {
  test(`periodHash writes ${hash} as parseRoute reads it`, () => {
    const { period, day, days = 7 } = parseRoute(hash);
    assert.equal(periodHash(period, day, days), hash);
  });
}

for (const [hash, want] of [
  ["#ort/caf%C3%A9", "ort/café"],
  ["gemerkt", "gemerkt"],
  ["#", ""],
  ["#%", ""],
  ["#termin/%E0", ""],
  ["#ort/%zz", ""]
]) {
  test(`decodeHash reads ${hash}`, () => assert.equal(decodeHash(hash), want));
}

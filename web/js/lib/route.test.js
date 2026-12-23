// Unit tests for lib/route.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { decodeHash, parseRoute } from "./route.js";

for (const [hash, want] of [
  ["", { view: "list" }],
  ["tag/2026-12-23", { view: "list", period: "tag", day: "2026-12-23" }],
  ["wochenende/2026-12-26", { view: "list", period: "wochenende", day: "2026-12-26" }],
  ["woche/2026-12-23", { view: "list", period: "woche", day: "2026-12-23" }],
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

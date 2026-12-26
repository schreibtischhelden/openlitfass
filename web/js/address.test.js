// Unit tests for address.js. What changes the
// address bar is covered by e2e/. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { addressOf, currentRoute, eventAddress, periodAddress, placeAddress } from "./address.js";

for (const [name, address, want] of [
  ["a view", addressOf("saved"), "../saved/"],
  ["an event", eventAddress("jazz 1"), "../events/#jazz%201"],
  ["a place", placeAddress("café"), "../places/#caf%C3%A9"],
  ["today", periodAddress("day", "", 7), "../events/"],
  ["a weekend", periodAddress("weekend", "2026-12-26", 7), "../weekend/#2026-12-26"],
  ["seven days", periodAddress("period", "2026-12-23", 7), "../period/#2026-12-23"],
  ["a free period", periodAddress("period", "2026-12-23", 3), "../period/#2026-12-23/3"]
]) {
  test(`the address of ${name}`, () => assert.equal(address, want));
}

for (const [path, want] of [
  ["/kiez/places/#hof", { view: "place", id: "hof" }],
  ["/kiez/de/places/index.html", { view: "places" }],
  ["/de/saved/?a=1", { view: "saved" }],
  ["/de/events/", { view: "list", period: "day", day: "" }]
]) {
  test(`${path} is read`, (t) => {
    globalThis.location = new URL(path, "https://musterstadt.test");
    t.after(() => { delete globalThis.location; });

    assert.deepEqual(currentRoute(), want);
  });
}

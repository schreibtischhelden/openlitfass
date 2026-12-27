// Unit tests for lib/places.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { findPlaces, openPlaces, sortPlaces, withFeatures } from "./places.js";

const cinema = { id: "k", name: "Kino Lumen", type: "Kultur", address: "Musterstraße 11, 99999 Musterstadt" };
const cafe = { id: "c", name: "Café Straße", type: "Treffpunkt" };
const lake = { id: "s", name: "Ährenwiese", type: "Natur", address: "Feldweg 155" };
const places = [cinema, cafe, lake];
const ids = (list) => list.map((place) => place.id).join("");

for (const [query, want] of [
  ["", "kcs"],
  ["  ", "kcs"],
  ["lumen", "k"],
  ["treffpunkt", "c"],
  ["feldweg 155", "s"],
  ["musterstadt kultur", "k"],
  ["cafe strasse", "c"],
  ["AHREN", "s"],
  ["lumen feldweg", ""]
]) {
  test(`findPlaces: "${query}"`, () => assert.equal(ids(findPlaces(places, query)), want));
}

const by = (events, distances = {}) => ({
  hasEvents: (place) => events.includes(place.id), distanceOf: (place) => distances[place.id] ?? null, locale: "de"
});

test("sortPlaces: places with upcoming events first, then by name", () => {
  assert.equal(ids(sortPlaces(places, by(""))), "sck");
  assert.equal(ids(sortPlaces(places, by("k"))), "ksc");
  assert.equal(ids(places), "kcs", "the given list stays as it is");
});

test("sortPlaces: by distance, places without one at the end in their usual order", () => {
  assert.equal(ids(sortPlaces(places, by("c", { k: 2.5, s: 0 }))), "skc");
  assert.equal(ids(sortPlaces(places, by("k", { s: 1 }))), "skc");
});

test("only places with all the features", () => {
  const places = [{ id: "a", features: ["free", "family"] }, { id: "b", features: ["free"] }, { id: "c" }];
  const ids = (features) => withFeatures(places, features).map((place) => place.id);
  assert.deepEqual(ids([]), ["a", "b", "c"]);
  assert.deepEqual(ids(["free"]), ["a", "b"]);
  assert.deepEqual(ids(["free", "family"]), ["a"]);
});

test("places are open on a day by their hours", () => {
  // Monday to Friday, and closed on a holiday.
  const hoursRules = [{ days: [0, 1, 2, 3, 4], times: [{ start: 540, end: 1020 }] }, { ph: true, off: true }];
  const places = [{ id: "weekdays", hoursRules }, { id: "none" }];
  const open = (from, to, holidays = []) => openPlaces(places, { from, to }, new Set(holidays)).open.map((place) => place.id);
  assert.deepEqual(open("2026-12-30", "2026-12-30"), ["weekdays"]); // a Wednesday
  assert.deepEqual(open("2027-01-02", "2027-01-03"), []); // a weekend
  assert.deepEqual(open("2027-01-02", "2027-01-04"), ["weekdays"]);
  assert.deepEqual(open("2026-12-31", "2026-12-31", ["2026-12-31"]), []);
  assert.deepEqual(openPlaces(places, { from: "2026-12-30", to: "2026-12-30" }, new Set()).unknown.map((place) => place.id), ["none"]);
});

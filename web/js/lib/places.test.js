// Unit tests for lib/places.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { findPlaces, sortPlaces } from "./places.js";

const cinema = { id: "k", name: "Kino Toni", type: "Kultur", address: "Antonplatz 1, 13086 Berlin" };
const cafe = { id: "c", name: "Café Straße", type: "Treffpunkt" };
const lake = { id: "s", name: "Ärztesee", type: "Natur", address: "Berliner Allee 155" };
const places = [cinema, cafe, lake];
const ids = (list) => list.map((place) => place.id).join("");

for (const [query, want] of [
  ["", "kcs"],
  ["  ", "kcs"],
  ["toni", "k"],
  ["treffpunkt", "c"],
  ["allee 155", "s"],
  ["berlin kultur", "k"],
  ["cafe strasse", "c"],
  ["ARZTE", "s"],
  ["toni allee", ""]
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

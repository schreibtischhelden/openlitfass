// Unit tests for lib/filter.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { filterEvents, filterNear, frequentCategories, toggleCategory } from "./filter.js";

const today = "2026-12-23";
const events = [
  { id: "past", date: "2026-12-22", title: "Gestern" },
  { id: "jazz", date: today, title: "Jazz", category: "Jazz", price: { free: true }, familyFriendly: true },
  { id: "rock", date: today, title: "Rock", category: "Rock", ticketRequired: true },
  { id: "art", date: "2026-12-30", title: "Bilder", category: "Kunst", registrationRequired: true }
];
const ids = (list) => list.map((ev) => ev.id);
const day = { from: today, to: today };

test("filterEvents keeps upcoming events in the range", () => {
  assert.deepEqual(ids(filterEvents(events, { today })), ["jazz", "rock", "art"]);
  assert.deepEqual(ids(filterEvents(events, { today, range: day })), ["jazz", "rock"]);
});

test("filterEvents searches all days, not only the range", () => {
  assert.deepEqual(ids(filterEvents(events, { today, range: day, search: "bilder" })), ["art"]);
});

test("filterEvents matches a category itself or by its group", () => {
  const categoryGroup = new Map([["Jazz", "Musik"], ["Rock", "Musik"]]);
  assert.deepEqual(ids(filterEvents(events, { today, categoryGroup, categories: new Set(["Musik"]) })), ["jazz", "rock"]);
  assert.deepEqual(ids(filterEvents(events, { today, categoryGroup, categories: new Set(["Rock", "Kunst"]) })), ["rock", "art"]);
});

test("filterEvents needs every chosen attribute", () => {
  for (const [key, want] of [["free", "jazz"], ["family", "jazz"], ["ticket", "rock"], ["registration", "art"]]) {
    assert.deepEqual(ids(filterEvents(events, { today, attributes: new Set([key]) })), [want]);
  }
  assert.deepEqual(filterEvents(events, { today, attributes: new Set(["free", "ticket"]) }), []);
});

const origin = { lat: 52.55, lng: 13.46 };
const coords = { far: { lat: 52.6, lng: 13.46 }, near: { lat: 52.551, lng: 13.46 } };
const placed = [{ id: "far", date: today }, { id: "near", date: today }, { id: "none", date: today }];
const coordsOf = (ev) => coords[ev.id] || null;
const distanceOf = (ev) => ({ far: 5.6, near: 0.1 })[ev.id] ?? null;

test("filterNear changes nothing without a position", () => {
  assert.deepEqual(filterNear(placed, { origin: null, radius: 1, sort: true }, coordsOf, distanceOf), { events: placed, noCoords: 0 });
});

test("filterNear filters by radius and counts events without coordinates", () => {
  const { events: kept, noCoords } = filterNear(placed, { origin, radius: 1, sort: false }, coordsOf, distanceOf);
  assert.deepEqual(ids(kept), ["near"]);
  assert.equal(noCoords, 1);
});

test("filterNear sorts by distance without dropping events", () => {
  assert.deepEqual(ids(filterNear(placed, { origin, radius: 0, sort: true }, coordsOf, distanceOf).events), ["near", "far", "none"]);
});

test("frequentCategories keeps all when at most one would be left over", () => {
  assert.deepEqual([...frequentCategories(["a", "b", "c"], ["c"], 2)], ["a", "b", "c"]);
});

test("frequentCategories keeps those with the most events, then the first ones", () => {
  const names = ["a", "b", "c", "d"];
  assert.deepEqual([...frequentCategories(names, ["c", "d", "d", "unknown"], 2)], ["d", "c"]);
  assert.deepEqual([...frequentCategories(names, ["d"], 2)], ["d", "a"]);
});

const groupOf = new Map([["Jazz", "Musik"], ["Rock", "Musik"]]);
for (const [name, before, choice, members, want] of [
  ["switches a category on", [], "Kunst", [], ["Kunst"]],
  ["switches a category off", ["Kunst"], "Kunst", [], []],
  ["a group replaces its members", ["Jazz", "Kunst"], "Musik", ["Jazz", "Rock"], ["Kunst", "Musik"]],
  ["a member narrows its group down", ["Musik"], "Jazz", [], ["Jazz"]],
  ["switching a group off keeps the others", ["Musik", "Kunst"], "Musik", ["Jazz", "Rock"], ["Kunst"]]
]) {
  test(`toggleCategory: ${name}`, () => {
    const chosen = new Set(before);
    toggleCategory(chosen, choice, groupOf, members);
    assert.deepEqual([...chosen], want);
  });
}

test("a place leaves only its events", () => {
  const events = [{ id: "a", date: "2026-12-30", placeId: "farm" }, { id: "b", date: "2026-12-30", placeId: "hall" }, { id: "c", date: "2026-12-30" }];
  assert.deepEqual(filterEvents(events, { today: "2026-12-30", place: "farm" }).map((ev) => ev.id), ["a"]);
});

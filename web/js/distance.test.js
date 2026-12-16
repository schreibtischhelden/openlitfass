// Unit tests for js/distance.js. Run with Node's built-in test runner
// (no npm packages): `node --test "web/js/*.test.js"` or `scripts/check.sh js`.
// build-site leaves *.test.js out of the published site.
"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const D = require("./distance.js");

const ALEX = { lat: 52.5219, lng: 13.4132 };   // Alexanderplatz, Berlin
const MUNICH = { lat: 48.1374, lng: 11.5755 };  // Marienplatz, München

function near(actual, expected, tolerance) {
  assert.ok(Math.abs(actual - expected) <= tolerance, `${actual} is not within ${tolerance} of ${expected}`);
}

test("distanceKm is zero for the same point", () => {
  // Act
  const d = D.distanceKm(ALEX, ALEX);

  // Assert
  assert.equal(d, 0);
});

test("distanceKm matches known distances", () => {
  // Arrange
  const oneDegreeNorth = { lat: ALEX.lat + 1, lng: ALEX.lng };

  // Act
  const toMunich = D.distanceKm(ALEX, MUNICH);
  const degree = D.distanceKm(ALEX, oneDegreeNorth);

  // Assert
  near(toMunich, 504.5, 1.5);
  near(degree, 111.2, 0.1);
});

test("distanceKm is symmetric", () => {
  // Act
  const there = D.distanceKm(ALEX, MUNICH);
  const back = D.distanceKm(MUNICH, ALEX);

  // Assert
  near(there, back, 1e-9);
});

test("validCoords accepts numbers and numeric strings", () => {
  // Act + Assert
  assert.deepEqual(D.validCoords(52.5, 13.4), { lat: 52.5, lng: 13.4 });
  assert.deepEqual(D.validCoords("52.5", "13.4"), { lat: 52.5, lng: 13.4 });
  assert.deepEqual(D.validCoords(0, 13.4), { lat: 0, lng: 13.4 });
});

test("validCoords rejects missing, invalid, out-of-range and 0/0 values", () => {
  // Arrange
  const invalid = [
    [null, 13.4], [52.5, undefined], ["", ""], ["abc", 13.4], [NaN, 1],
    [91, 13.4], [-91, 13.4], [52.5, 181], [52.5, -181], [0, 0], ["0", "0"]
  ];

  // Act + Assert
  for (const [lat, lng] of invalid) {
    assert.equal(D.validCoords(lat, lng), null, `validCoords(${lat}, ${lng})`);
  }
});

test("eventCoords prefers the event's own coordinates", () => {
  // Arrange
  const places = new Map([["kino", { id: "kino", lat: 1, lon: 2 }]]);
  const ev = { location: { lat: 52.55, lng: 13.46 }, placeId: "kino" };

  // Act
  const c = D.eventCoords(ev, places);

  // Assert
  assert.deepEqual(c, { lat: 52.55, lng: 13.46 });
});

test("eventCoords falls back to the matched place", () => {
  // Arrange
  const places = new Map([["kino", { id: "kino", lat: 52.54, lon: 13.45 }]]);
  const withoutCoords = { location: { name: "Kino" }, placeId: "kino" };
  const withInvalidCoords = { location: { lat: 0, lng: 0 }, placeId: "kino" };

  // Act
  const a = D.eventCoords(withoutCoords, places);
  const b = D.eventCoords(withInvalidCoords, places);

  // Assert
  assert.deepEqual(a, { lat: 52.54, lng: 13.45 });
  assert.deepEqual(b, { lat: 52.54, lng: 13.45 });
});

test("eventCoords returns null without coordinates", () => {
  // Arrange
  const places = new Map([["park", { id: "park" }]]);

  // Act + Assert
  assert.equal(D.eventCoords({ location: { name: "Irgendwo" } }, places), null);
  assert.equal(D.eventCoords({ placeId: "park" }, places), null);
  assert.equal(D.eventCoords({ placeId: "unknown" }, places), null);
  assert.equal(D.eventCoords({}, null), null);
});

test("filterByRadius keeps events within the radius and counts events without coordinates", () => {
  // Arrange
  const origin = { lat: 52.553, lng: 13.463 };
  const events = [
    { id: "close", c: { lat: 52.556, lng: 13.463 } },     // about 0.3 km
    { id: "far", c: { lat: 52.60, lng: 13.463 } },        // about 5.2 km
    { id: "none", c: null },
    { id: "also-close", c: { lat: 52.553, lng: 13.47 } }  // about 0.5 km
  ];

  // Act
  const { kept, noCoords } = D.filterByRadius(events, origin, 1, (ev) => ev.c);

  // Assert
  assert.deepEqual(kept.map((ev) => ev.id), ["close", "also-close"]);
  assert.equal(noCoords, 1);
});

test("filterByRadius includes events exactly on the radius", () => {
  // Arrange
  const origin = { lat: 52.553, lng: 13.463 };
  const edge = { lat: 52.563, lng: 13.463 };
  const radius = D.distanceKm(origin, edge);

  // Act
  const { kept } = D.filterByRadius([{ c: edge }], origin, radius, (ev) => ev.c);

  // Assert
  assert.equal(kept.length, 1);
});

test("filterByRadius with no events returns nothing", () => {
  // Act
  const result = D.filterByRadius([], ALEX, 3, () => ALEX);

  // Assert
  assert.deepEqual(result, { kept: [], noCoords: 0 });
});

test("sortByDistance sorts within each group and keeps the group order", () => {
  // Arrange
  const events = [
    { id: "a", date: "2026-12-16", d: 3 },
    { id: "b", date: "2026-12-16", d: 1 },
    { id: "c", date: "2026-12-17", d: 0.5 },
    { id: "d", date: "2026-12-16", d: 2 },
    { id: "e", date: "2026-12-17", d: 4 }
  ];

  // Act
  const sorted = D.sortByDistance(events, (ev) => ev.d, (ev) => ev.date);

  // Assert
  assert.deepEqual(sorted.map((ev) => ev.id), ["b", "d", "a", "c", "e"]);
});

test("sortByDistance puts events without distance last and keeps ties in order", () => {
  // Arrange
  const events = [
    { id: "none1", d: null },
    { id: "tie1", d: 2 },
    { id: "near", d: 1 },
    { id: "none2", d: undefined },
    { id: "tie2", d: 2 }
  ];

  // Act
  const sorted = D.sortByDistance(events, (ev) => ev.d);

  // Assert
  assert.deepEqual(sorted.map((ev) => ev.id), ["near", "tie1", "tie2", "none1", "none2"]);
});

test("sortByDistance does not change the input", () => {
  // Arrange
  const events = [{ id: "x", d: 2 }, { id: "y", d: 1 }];

  // Act
  D.sortByDistance(events, (ev) => ev.d);

  // Assert
  assert.deepEqual(events.map((ev) => ev.id), ["x", "y"]);
});

test("formatDistance rounds for display", () => {
  // Arrange
  const cases = [
    [0, "< 100 m"], [0.05, "< 100 m"], [0.1, "100 m"], [0.37, "350 m"], [0.96, "950 m"],
    [0.98, "1,0 km"], [1, "1,0 km"], [2.44, "2,4 km"], [9.94, "9,9 km"], [9.96, "10 km"],
    [12.4, "12 km"], [123.6, "124 km"]
  ];

  // Act + Assert
  for (const [km, want] of cases) {
    assert.equal(D.formatDistance(km), want, `formatDistance(${km})`);
  }
});

test("formatDistance returns nothing for invalid values", () => {
  // Act + Assert
  assert.equal(D.formatDistance(-1), "");
  assert.equal(D.formatDistance(NaN), "");
  assert.equal(D.formatDistance(Infinity), "");
});

test("the radius chips are 1, 3 and 10 km", () => {
  // Act + Assert
  assert.deepEqual(D.RADII_KM, [1, 3, 10]);
});

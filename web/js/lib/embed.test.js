// Unit tests for lib/embed.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { dayRange, inRange, matches, needsLater, parseLook, parseOptions } from "./embed.js";

// The device is far ahead of the instance: at the fixed time it is already
// 2 January in Auckland, but still 31 December in New York.
process.env.TZ = "Pacific/Auckland";
const now = new Date("2027-01-01T03:00:00Z");

const options = (query) => parseOptions(new URLSearchParams(query));

test("parseOptions reads the parameters", () => {
  assert.deepEqual(options("category=%20Musik%20&category=&category=Kino&place=%20Hof&start=2027-06-11&days=14&limit=10"),
    { categories: ["musik", "kino"], place: "hof", start: "2027-06-11", days: 14, limit: 10 });
});

test("the former names keep working", () => {
  assert.deepEqual(options("kategorie=Musik&kategorie=Kino&ort=Hof&beginn=2027-06-11&tage=14&anzahl=10"),
    { categories: ["musik", "kino"], place: "hof", start: "2027-06-11", days: 14, limit: 10 });
  assert.deepEqual(options("category=Musik&kategorie=Kino").categories, ["musik"]);
});

test("parseLook reads the theme and the accent colour, also under the former names", () => {
  const look = (query) => parseLook(new URLSearchParams(query));

  assert.deepEqual(look("theme=dark&accent=%23B4532A"), { theme: "dark", accent: "#B4532A" });
  assert.deepEqual(look("design=hell&akzent=abc"), { theme: "light", accent: "#abc" });
  for (const query of ["", "theme=auto&accent=red", "design=auto&akzent="]) assert.deepEqual(look(query), { theme: "", accent: "" }, query);
});

test("parseOptions ignores missing and unusable values", () => {
  for (const query of ["", "days=0&limit=0", "days=-3&limit=-1", "days=x&limit=&start=", "start=2027-02-30", "start=morgen"]) {
    assert.deepEqual(options(query), { categories: [], place: "", start: "", days: 0, limit: Infinity }, query);
  }
});

test("matches takes the category or its group", () => {
  const entry = { category: "Kino|Kultur" };

  assert.equal(matches(options(""), entry), true);
  assert.equal(matches(options("category=kino"), entry), true);
  assert.equal(matches(options("category=KULTUR"), entry), true);
  assert.equal(matches(options("category=Sport&category=Kino"), entry), true);
  assert.equal(matches(options("category=Sport"), entry), false);
  assert.equal(matches(options("category=Kino"), {}), false);
});

test("matches takes the place id or a part of its name", () => {
  const entry = { place: "kino-hof", placeName: "Kino im Hof" };

  assert.equal(matches(options("place=Kino-Hof"), entry), true);
  assert.equal(matches(options("place=im%20hof"), entry), true);
  assert.equal(matches(options("place=kino-"), entry), false); // a part of the id is not enough
  assert.equal(matches(options("place=Garten"), entry), false);
});

test("matches needs both category and place", () => {
  const entry = { category: "Kino", place: "hof" };

  assert.equal(matches(options("category=Kino&place=hof"), entry), true);
  assert.equal(matches(options("category=Kino&place=garten"), entry), false);
});

test("dayRange starts today in the instance time zone, not on the device", () => {
  assert.equal(now.getDate(), 1, "device zone not in effect");
  assert.deepEqual(dayRange({ start: "", days: 0 }, "America/New_York", now), { from: "2026-12-31", until: "" });
  assert.deepEqual(dayRange({ start: "", days: 2 }, "America/New_York", now), { from: "2026-12-31", until: "2027-01-02" });
  assert.deepEqual(dayRange({ start: "", days: 1 }, "Europe/Berlin", now), { from: "2027-01-01", until: "2027-01-02" });
});

test("dayRange with a start is a fixed span without the days that are over", () => {
  const range = (start, days) => dayRange({ start, days }, "Europe/Berlin", now);

  assert.deepEqual(range("2027-06-11", 3), { from: "2027-06-11", until: "2027-06-14" });
  assert.deepEqual(range("2027-06-11", 0), { from: "2027-06-11", until: "" });
  assert.deepEqual(range("2026-12-31", 3), { from: "2027-01-01", until: "2027-01-03" });
  assert.equal(inRange("2027-01-01", range("2026-12-01", 3)), false);
});

test("needsLater asks for the later days only when the span reaches them", () => {
  const needs = (start, until, later = "2027-03-01") => needsLater({ start }, { until }, later);

  assert.equal(needs("", ""), false);
  assert.equal(needs("", "2027-03-01"), false); // until is not shown any more
  assert.equal(needs("", "2027-03-02"), true);
  assert.equal(needs("2027-06-11", "2027-06-14"), true);
  assert.equal(needs("2027-06-11", ""), true);
  assert.equal(needs("2027-06-11", "2027-06-14", ""), false);
});

test("dayRange falls back to the device time without a usable zone", () => {
  for (const timeZone of ["", "Nowhere/City"]) {
    assert.equal(dayRange({ start: "", days: 0 }, timeZone, now).from, "2027-01-01", timeZone);
  }
});

test("inRange includes the first day and excludes until", () => {
  const range = { from: "2026-12-31", until: "2027-01-02" };
  const dates = ["2026-12-30", "2026-12-31", "2027-01-01", "2027-01-02"];

  assert.deepEqual(dates.filter((d) => inRange(d, range)), ["2026-12-31", "2027-01-01"]);
  assert.equal(inRange("2099-01-01", { from: "2026-12-31", until: "" }), true);
});

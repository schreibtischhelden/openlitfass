// Unit tests for js/search.js. Run with Node's built-in test runner
// (no npm packages): `node --test "web/js/*.test.js"` or `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import * as S from "./search.js";
import { translate } from "./translations.js";

test("fold ignores case and accents and treats ß as ss", () => {
  assert.equal(S.fold("Musterstraße"), "musterstrasse");
  assert.equal(S.fold("CAFÉ Über"), "cafe uber");
  assert.equal(S.fold(undefined), "");
});

test("matcher finds the query in every searched field", () => {
  const ev = {
    title: "Lesung",
    description: "Mit Musik",
    category: "Literatur",
    organizer: "Kiezverein",
    location: { name: "Beispielkino", address: "Musterstraße 15" },
  };

  for (const q of ["lesung", "musik", "literatur", "kiez", "beispielkino"]) {
    assert.equal(S.matcher(q)(ev), true, q);
  }
  assert.equal(S.matcher("musterstr")(ev), false, "address is not searched");
});

test("matcher treats umlauts, accents and ß alike on both sides", () => {
  const ev = { title: "Straßenfest in Musterstadt", location: { name: "Café Müller" } };

  for (const q of ["STRASSE", "straße", "STRASSENFEST", "cafe muller", "Café Müller"]) {
    assert.equal(S.matcher(q)(ev), true, q);
  }
});

test("matcher handles events without optional fields", () => {
  assert.equal(S.matcher("x")({}), false);
  assert.equal(S.matcher("")({}), true);
});

test("matcher prepares an event's text once and leaves the event unchanged", () => {
  // Arrange
  const ev = { title: "Flohmarkt" };
  S.matcher("floh")(ev);

  // Act
  ev.title = "Konzert";

  // Assert
  assert.equal(S.matcher("floh")(ev), true);
  assert.deepEqual(Object.keys(ev), ["title"]);
});

test("debounce runs once, after the pause following the last call", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const fn = t.mock.fn();
  const d = S.debounce(fn, 300);
  d.schedule();
  t.mock.timers.tick(299);
  d.schedule();
  t.mock.timers.tick(299);
  assert.equal(fn.mock.callCount(), 0);
  assert.equal(d.pending(), true);
  t.mock.timers.tick(1);
  assert.equal(fn.mock.callCount(), 1);
  assert.equal(d.pending(), false);
});

test("debounce cancel drops and flush runs the waiting call once", (t) => {
  t.mock.timers.enable({ apis: ["setTimeout"] });
  const fn = t.mock.fn();
  const d = S.debounce(fn, 300);
  d.flush();
  d.schedule();
  d.cancel();
  t.mock.timers.tick(300);
  assert.equal(fn.mock.callCount(), 0);
  d.schedule();
  d.flush();
  t.mock.timers.tick(300);
  assert.equal(fn.mock.callCount(), 1);
});

test("matcher with a field finds exactly this title or location, in any spelling", () => {
  const events = [
    { title: "Kino-Lumen", location: { name: "Hof" } },
    { title: "KINO Lumen!", location: { name: "Kino Lumen" } },
    { title: "Kino Lumen spezial", description: "Kino Lumen" },
    {}
  ];
  const found = (field) => events.map((ev, i) => (S.matcher("Kino Lumen", field)(ev) ? i : -1)).filter((i) => i >= 0);
  assert.deepEqual(found("title"), [0, 1]);
  assert.deepEqual(found("location"), [1]);
});

const event = (date, title, place, category, placeId) => ({ date, title, category, placeId, location: place && { name: place } });
const counts = (entries) => entries.map((e) => `${e.label}:${e.count}`);

test("suggestionIndex merges names that differ in case, spaces, punctuation and accents", () => {
  const index = S.suggestionIndex([
    event("2026-01-01", "Vorbei", "Altes Haus", "Kino"),
    event("2026-02-01", "Kino-Abend", "KINO Beispielkino", "Literatur"),
    event("2026-02-02", "KINO ABEND!", "Kino Lumen", "Literatur"),
    event("2026-02-03", "Kinoabend", "Kino „Lumen“", undefined),
    event("2026-02-03", "???", undefined, undefined),
    event("2026-02-04", "Café", undefined, undefined),
    event("2026-02-05", "Cafe", undefined, undefined)
  ], "2026-02-01");
  assert.deepEqual(counts(index.places), ["KINO Beispielkino:1", "Kino Lumen:2"]);
  assert.deepEqual(counts(index.categories), ["Literatur:2"]);
  assert.deepEqual(counts(index.titles), ["Kino-Abend:3", "???:1", "Café:2"]);
});

test("suggestionIndex counts an event for its category and the group of it", () => {
  const groups = new Map([["Jazz", "Musik"], ["Rock", "Musik"]]);
  const index = S.suggestionIndex([
    event("2026-02-01", "A", undefined, "Jazz"),
    event("2026-02-01", "B", undefined, "Rock"),
    event("2026-02-01", "C", undefined, "Musik")
  ], "2026-02-01", [], groups);
  assert.deepEqual(counts(index.categories), ["Jazz:1", "Musik:3", "Rock:1"]);
});

test("a place with a page stands for the locations of its events", () => {
  const places = [{ id: "beispielkino", name: "Beispielkino" }, { id: "park", name: "Park" }];
  const index = S.suggestionIndex([
    event("2026-02-01", "A", "KINO Beispielkino", "", "beispielkino"),
    event("2026-02-01", "B", "Kino Beispielkino", ""),
    event("2026-02-01", "C", "PARK", ""),
    event("2026-02-01", "D", "Kino Lumen", "", "gone")
  ], "2026-02-01", places);
  assert.deepEqual(S.suggest(index, "kino", 3).places.map(({ label, count, id }) => [label, count, id]),
    [["Kino Lumen", 1, undefined], ["Beispielkino", 1, "beispielkino"]]);
  assert.deepEqual(S.suggest(index, "park", 3).places.map(({ id, count }) => [id, count]), [["park", 0]]);
});

test("suggest ranks start of name, then start of word, then count and label, up to the limit", () => {
  const index = S.suggestionIndex([
    event("2026-02-01", "Am Markt"),
    event("2026-02-01", "Flohmarkt"),
    event("2026-02-01", "Marktfest"),
    event("2026-02-01", "Markt B"),
    event("2026-02-01", "Markt A"),
    event("2026-02-01", "Markt A"),
    event("2026-02-01", "Weihnachtsmarkt")
  ], "2026-02-01");
  const titles = (query, max) => counts(S.suggest(index, query, max).titles);
  assert.deepEqual(titles(" MARKT ", 4), ["Markt A:2", "Markt B:1", "Marktfest:1", "Am Markt:1"]);
  assert.deepEqual(titles("markt", 3), ["Markt A:2", "Markt B:1", "Marktfest:1"]);
  assert.deepEqual(titles("markt-a", 3), ["Markt A:2"]);
  assert.deepEqual(titles("m", 3), []);
  // The index stays unchanged.
  assert.deepEqual(titles("flohmarkt", 3), ["Flohmarkt:1"]);
  assert.equal(index.titles.length, 6);
});

for (const [name, active, step, count, want] of [
  ["down with no selection selects the first", -1, 1, 4, 0],
  ["up with no selection selects the last", -1, -1, 4, 3],
  ["down moves one on", 1, 1, 4, 2],
  ["up moves one back", 2, -1, 4, 1],
  ["down wraps from the last", 3, 1, 4, 0],
  ["up wraps from the first", 0, -1, 4, 3],
  ["a single entry stays selected", 0, 1, 1, 0]
]) {
  test(`nextIndex: ${name}`, () => assert.equal(S.nextIndex(active, step, count), want));
}

test("a translated event is found in both languages", () => {
  // Arrange
  const [ev] = translate([{ id: "a", title: "Lesung", date: "2030-06-01" }], { a: { title: "Reading" } });

  // Act and assert
  for (const query of ["reading", "lesung"]) {
    assert.equal(S.matcher(query)(ev), true, query);
    assert.equal(S.matcher(query, "title")(ev), true, query);
  }
  assert.equal(S.matcher("konzert")(ev), false);
});

test("the suggestion of a translated title says so", () => {
  const events = translate([{ id: "a", title: "Lesung", date: "2030-06-01" }, { id: "b", title: "Konzert", date: "2030-06-01" }], { a: { title: "Reading" } });

  const { titles } = S.suggestionIndex(events, "2000-01-01");

  assert.deepEqual(titles.map(({ label, isTranslated }) => [label, Boolean(isTranslated)]), [["Reading", true], ["Konzert", false]]);
});

// Unit tests for js/search.js. Run with Node's built-in test runner
// (no npm packages): `node --test "web/js/*.test.js"` or `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import * as S from "./search.js";

test("fold ignores case and accents and treats ß as ss", () => {
  assert.equal(S.fold("Weißensee"), "weissensee");
  assert.equal(S.fold("CAFÉ Über"), "cafe uber");
  assert.equal(S.fold(undefined), "");
});

test("matcher finds the query in every searched field", () => {
  const ev = {
    title: "Lesung",
    description: "Mit Musik",
    category: "Literatur",
    organizer: "Kiezverein",
    location: { name: "Brotfabrik", address: "Caligariplatz 1" },
  };

  for (const q of ["lesung", "musik", "literatur", "kiez", "brotfabrik"]) {
    assert.equal(S.matcher(q)(ev), true, q);
  }
  assert.equal(S.matcher("caligari")(ev), false, "address is not searched");
});

test("matcher treats umlauts, accents and ß alike on both sides", () => {
  const ev = { title: "Straßenfest in Weissensee", location: { name: "Café Müller" } };

  for (const q of ["STRASSE", "straße", "weißensee", "cafe muller", "Café Müller"]) {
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

const TYPES = [{ key: "place", max: 4 }, { key: "type", max: 2 }, { key: "name", max: 4 }];
const event = (date, title, place, category) => ({ date, title, category, location: place && { name: place } });

test("suggestionIndex counts upcoming names once per spelling-insensitive key", () => {
  const index = S.suggestionIndex([
    event("2026-01-01", "Vorbei", "Altes Haus", "Kino"),
    event("2026-02-01", "Lesung", "KINO Brotfabrik", "Literatur"),
    event("2026-02-02", "LESUNG", "Kino Toni", "Literatur"),
    event("2026-02-03", "Markt", undefined, undefined)
  ], "2026-02-01");
  const counts = (pool) => pool.map((e) => `${e.label}:${e.count}`);
  assert.deepEqual(counts(index.place), ["KINO Brotfabrik:1", "Kino:2", "Brotfabrik:1", "Kino Toni:1", "Toni:1"]);
  assert.deepEqual(counts(index.type), ["Literatur:2"]);
  assert.deepEqual(counts(index.name), ["Lesung:2", "Markt:1"]);
});

test("suggest ranks start of name, then start of word, then count and label, per type limit", () => {
  const index = S.suggestionIndex([
    event("2026-02-01", "Am Markt"),
    event("2026-02-01", "Flohmarkt"),
    event("2026-02-01", "Marktfest"),
    event("2026-02-01", "Markt B"),
    event("2026-02-01", "Markt A"),
    event("2026-02-01", "Markt A"),
    event("2026-02-01", "Weihnachtsmarkt")
  ], "2026-02-01");
  assert.deepEqual(S.suggest(index, " MARKT ", TYPES).map((s) => `${s.type}:${s.label}:${s.count}`),
    ["name:Markt A:2", "name:Markt B:1", "name:Marktfest:1", "name:Am Markt:1"]);
  assert.deepEqual(S.suggest(index, "m", TYPES), []);
  // Die Suche lässt den Index unverändert.
  assert.equal(S.suggest(index, "flohmarkt", TYPES).length, 1);
  assert.equal(index.name.length, 6);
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

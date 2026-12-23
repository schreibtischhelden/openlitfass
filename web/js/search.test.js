// Unit tests for js/search.js. Run with Node's built-in test runner
// (no npm packages): `node --test "web/js/*.test.js"` or `scripts/check.sh js`.
"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const S = require("./search.js");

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

// Unit tests for js/price.js. Run with Node's built-in test runner
// (no npm packages): `node --test "web/js/*.test.js"` or `scripts/check.sh js`.
"use strict";

const test = require("node:test");
const assert = require("node:assert/strict");
const P = require("./price.js");

// Intl separates amount and € with a no-break space.
const nbsp = (s) => s.replace(/ €/g, " €");

test("priceText shows nothing when the price is unknown", () => {
  assert.equal(P.priceText(undefined, "Kostenlos"), "");
  assert.equal(P.priceText({ free: false, amount: null }, "Kostenlos"), "");
});

test("priceText shows the free label only when free is known", () => {
  // Act
  const text = P.priceText({ free: true, amount: null }, "Kostenlos");

  // Assert
  assert.equal(text, "Kostenlos");
});

test("priceText shows an unlabelled amount without a label", () => {
  assert.equal(P.priceText({ free: false, amount: 12 }, "Kostenlos"), nbsp("12 €"));
  assert.equal(P.priceText({ free: false, amount: 12.5 }, "Kostenlos"), nbsp("12,50 €"));
});

test("priceText uses whole euros or always two decimals", () => {
  assert.equal(P.priceText({ free: false, amount: 13.5 }, "Kostenlos"), nbsp("13,50 €"));
  assert.equal(P.priceText({ free: false, amount: 15 }, "Kostenlos"), nbsp("15 €"));
  assert.equal(P.priceText({ free: false, amount: 11.34 }, "Kostenlos"), nbsp("11,34 €"));
  assert.equal(P.priceText({ free: false, amount: null, advance: 13.5, door: 15 }, "Kostenlos"), nbsp("VVK 13,50 € · AK 15 €"));
});

test("priceText labels advance and door prices", () => {
  assert.equal(P.priceText({ free: false, amount: null, advance: 11.34 }, "Kostenlos"), nbsp("VVK 11,34 €"));
  assert.equal(P.priceText({ free: false, amount: null, door: 15 }, "Kostenlos"), nbsp("AK 15 €"));
  assert.equal(P.priceText({ free: false, amount: null, advance: 11.34, door: 15 }, "Kostenlos"), nbsp("VVK 11,34 € · AK 15 €"));
});

test("priceText prefers labelled prices over the amount", () => {
  // Arrange: data the back end wouldn't write, e.g. from an old instance.
  const price = { free: false, amount: 9, advance: 11 };

  // Act
  const text = P.priceText(price, "Kostenlos");

  // Assert
  assert.equal(text, nbsp("VVK 11 €"));
});

test("priceText ignores values that are not numbers", () => {
  assert.equal(P.priceText({ free: false, amount: "12", advance: null, door: NaN }, "Kostenlos"), "");
});

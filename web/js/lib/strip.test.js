// Unit tests for lib/strip.js. Run with `scripts/check.sh js`.
import assert from "node:assert/strict";
import { test } from "node:test";
import { isSeen, stripGap } from "./strip.js";

test("isSeen: half of a card or more counts", () => {
  assert.equal(isSeen({ isIntersecting: true, intersectionRatio: 1 }), true);
  assert.equal(isSeen({ isIntersecting: true, intersectionRatio: 0.4999 }), true);
  assert.equal(isSeen({ isIntersecting: true, intersectionRatio: 0.2 }), false);
  assert.equal(isSeen({ isIntersecting: false, intersectionRatio: 0 }), false);
});

test("stripGap: while the bar is pinned the list stays in place", () => {
  assert.equal(stripGap(0, 100, 52, true), 48);
  assert.equal(stripGap(48, 52, 100, true), 0);
  assert.equal(stripGap(0, 52, 100, true), -48);
});

test("stripGap: else the list follows the strip", () => {
  assert.equal(stripGap(48, 100, 52, false), 0);
});

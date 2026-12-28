// Unit tests for lib/strip.js. Run with `scripts/check.sh js`.
import assert from "node:assert/strict";
import { test } from "node:test";
import { isSeen } from "./strip.js";

test("isSeen: from half of a card, until a third is left", () => {
  const at = (intersectionRatio) => ({ isIntersecting: intersectionRatio > 0, intersectionRatio });
  assert.equal(isSeen(at(1), false), true);
  assert.equal(isSeen(at(0.4999), false), true);
  assert.equal(isSeen(at(0.4), false), false);
  assert.equal(isSeen(at(0.4), true), true);
  assert.equal(isSeen(at(0.2), true), false);
  assert.equal(isSeen(at(0), true), false);
});

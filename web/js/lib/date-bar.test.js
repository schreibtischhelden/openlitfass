import assert from "node:assert/strict";
import { test } from "node:test";
import { collapses } from "./date-bar.js";

const bar = { top: 60, saving: 100 };

test("collapses once the visitor has scrolled down past the full bar", () => {
  assert.equal(collapses(false, { ...bar, y: 100, moved: 40 }), false);
  assert.equal(collapses(false, { ...bar, y: 160, moved: 40 }), true);
});

test("stays one line while the visitor scrolls up, and is full at the top", () => {
  assert.equal(collapses(true, { ...bar, y: 800, moved: -40 }), true);
  assert.equal(collapses(true, { ...bar, y: 100, moved: -40 }), true);
  assert.equal(collapses(true, { ...bar, y: 60, moved: -40 }), false);
  assert.equal(collapses(true, { ...bar, y: 0, moved: 0 }), false);
});

test("a scroll of the app changes nothing below the top", () => {
  assert.equal(collapses(false, { ...bar, y: 800, moved: 0 }), false);
  assert.equal(collapses(true, { ...bar, y: 800, moved: 0 }), true);
});

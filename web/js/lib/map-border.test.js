import assert from "node:assert/strict";
import { test } from "node:test";
import { borderPath, parseBorder } from "./map-border.js";
import { tilePoint } from "./map-tiles.js";

const ring = /** @type {[number, number][]} */ ([[13.4, 52.5], [13.5, 52.5], [13.5, 52.6]]);

test("parseBorder takes rings of points and nothing else", () => {
  assert.deepEqual(parseBorder({ relation: 1, rings: [ring] }), [ring]);
  for (const bad of [null, "x", {}, { rings: [] }, { rings: [ring.slice(0, 2)] }, { rings: [[[1, 2], [3, 4], ["5", 6]]] }]) {
    assert.equal(parseBorder(bad), null);
  }
});

test("borderPath draws each ring closed, from the top left of the map", () => {
  const { x, y } = tilePoint(52.5, 13.4, 12);
  const path = borderPath({ zoom: 12, x, y }, { width: 200, height: 100 }, [ring, ring]);
  assert.ok(path.startsWith("M100 50L"), path);
  assert.equal(path.match(/M/g)?.length, 2);
  assert.equal(path.match(/Z/g)?.length, 2);
});

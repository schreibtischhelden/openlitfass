// Unit tests for lib/map-tiles.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { offsetIn, sectionAround, TILE_SIZE, tilePoint, tilesOf } from "./map-tiles.js";

const frame = { width: 600, height: 320, padding: 24, maxZoom: 17 };
const berlin = { lat: 52.52, lng: 13.405 };

test("tilePoint: the middle of the world and a known tile", () => {
  assert.deepEqual(tilePoint(0, 0, 1), { x: 1, y: 1 });
  const { x, y } = tilePoint(berlin.lat, berlin.lng, 10);
  assert.deepEqual([Math.floor(x), Math.floor(y)], [550, 335]);
});

test("tilePoint: the poles stay on the map", () => {
  assert.ok(Math.abs(tilePoint(90, 0, 0).y) < 1e-6);
  assert.ok(Math.abs(tilePoint(-90, 0, 0).y - 1) < 1e-6);
});

test("sectionAround: one point is in the centre, as close as allowed", () => {
  const section = sectionAround([berlin], frame);
  assert.equal(section.zoom, 17);
  assert.deepEqual(offsetIn(section, berlin), { left: 0, top: 0 });
});

for (const [name, points] of [
  ["a district", [berlin, { lat: 52.56, lng: 13.48 }, { lat: 52.55, lng: 13.44 }]],
  ["one line from north to south", [berlin, { lat: 52.6, lng: 13.405 }]],
  ["two continents", [berlin, { lat: -33.9, lng: 151.2 }]]
]) {
  test(`sectionAround: ${name} fits into the frame, the next zoom level would not`, () => {
    const section = sectionAround(points, frame);
    const isInside = (at) => points.every((point) => {
      const { left, top } = offsetIn(at, point);
      return Math.abs(left) <= frame.width / 2 - frame.padding + 1 && Math.abs(top) <= frame.height / 2 - frame.padding + 1;
    });
    assert.ok(isInside(section));
    assert.ok(!isInside({ zoom: section.zoom + 1, x: section.x * 2, y: section.y * 2 }));
  });
}

test("sectionAround: a frame without room shows the whole world", () => {
  assert.equal(sectionAround([berlin, { lat: 52.6, lng: 13.5 }], { ...frame, width: 10 }).zoom, 0);
});

test("tilesOf: the tiles cover the frame without a gap", () => {
  const { width, height } = frame;
  const tiles = tilesOf(sectionAround([berlin], frame), width, height);
  const lefts = tiles.map((tile) => tile.left);
  const tops = tiles.map((tile) => tile.top);
  assert.ok(Math.min(...lefts) <= -width / 2 && Math.max(...lefts) + TILE_SIZE >= width / 2);
  assert.ok(Math.min(...tops) <= -height / 2 && Math.max(...tops) + TILE_SIZE >= height / 2);
  assert.equal(new Set(tiles.map((tile) => tile.path)).size, tiles.length);
  assert.equal(tiles.length, new Set(lefts).size * new Set(tops).size);
});

test("tilesOf: goes on around the world, ends at the poles", () => {
  const tiles = tilesOf({ zoom: 1, x: 0, y: 0.5 }, 512, 1024);
  assert.deepEqual(tiles.map((tile) => tile.path), ["1/1/0", "1/0/0", "1/1/1", "1/0/1"]);
});

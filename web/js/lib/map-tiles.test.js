// Unit tests for lib/map-tiles.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync } from "node:fs";
import { edgeIn, isInArea, isOverview, keepInside, movedBy, offsetIn, OVERVIEW, pinchedBy, sectionAround, sectionBetween, settled, TILE_SIZE, tilePoint, tilesOf, zoomedTo } from "./map-tiles.js";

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

const district = { south: 52.53, west: 13.42, north: 52.58, east: 13.51 };

test("sectionAround: never farther out than the lowest zoom level", () => {
  assert.equal(sectionAround([berlin, { lat: -33.9, lng: 151.2 }], { ...frame, minZoom: 12 }).zoom, 12);
});

test("tilesOf: leaves out what lies beyond the edge of the area", () => {
  const { x, y } = tilePoint(district.north, district.west, 15);
  const corner = { zoom: 15, x, y };
  const isBeyond = ({ path }) => {
    const [, column, row] = path.split("/").map(Number);
    return column + 1 <= x || row + 1 <= y;
  };
  assert.ok(tilesOf(corner, 1024, 768).some(isBeyond));
  const tiles = tilesOf(corner, 1024, 768, district);
  assert.ok(tiles.length > 0);
  assert.ok(!tiles.some(isBeyond));
});

const wide = { width: 1120, height: 448 };
const spanOf = (/** @type {{ left: number, top: number }[]} */ tiles) => ({
  left: Math.min(...tiles.map((tile) => tile.left)),
  right: Math.max(...tiles.map((tile) => tile.left)) + TILE_SIZE,
  top: Math.min(...tiles.map((tile) => tile.top)),
  bottom: Math.max(...tiles.map((tile) => tile.top)) + TILE_SIZE
});

for (const zoom of [12, 13]) {
  test(`tilesOf: at zoom ${zoom} of 12 to 17 the tiles fill the frame of a wide screen`, () => {
    const section = keepInside({ zoom, ...tilePoint(52.55, 13.45, zoom) }, wide, district);
    const { left, right, top, bottom } = spanOf(tilesOf(section, wide.width, wide.height, district, 12));
    assert.ok(left <= -wide.width / 2 && right >= wide.width / 2);
    assert.ok(top <= -wide.height / 2 && bottom >= wide.height / 2);
  });
}

test("tilesOf: above the overview levels the tiles end with the area", () => {
  const section = { zoom: 14, ...tilePoint(52.55, 13.45, 14) };
  assert.deepEqual(tilesOf(section, 5000, 5000, district, 12), tilesOf(section, 5000, 5000, district, 0));
});

test("tilesOf: a frame beyond the overview size asks for no tile that is not rendered", () => {
  const { x, y } = tilePoint(52.555, 13.465, 12);
  const columns = tilesOf({ zoom: 12, x, y }, 6000, 3000, district, 12).map((tile) => Number(tile.path.split("/")[1]));
  // The columns that render-map.yml renders for this area.
  assert.deepEqual([Math.min(...columns), Math.max(...columns)], [2198, 2203]);
});

test("the workflow renders the overview levels for the same frame", () => {
  const workflow = readFileSync(new URL("../../../example-instance/.github/workflows/render-map.yml", import.meta.url), "utf8");
  const { levels, width, height } = OVERVIEW;
  assert.ok(workflow.includes(`{ levels: ${levels}, width: ${width}, height: ${height} } as $overview`));
});

test("tilesOf: the copies of a tile around the world have different keys", () => {
  const tiles = tilesOf({ zoom: 0, x: 0.5, y: 0.5 }, 700, 200);
  assert.deepEqual(tiles.map((tile) => tile.path), ["0/0/0", "0/0/0", "0/0/0"]);
  assert.equal(new Set(tiles.map((tile) => tile.key)).size, 3);
});

test("isInArea: the edge belongs to the area", () => {
  assert.ok(isInArea(district, { lat: 52.53, lng: 13.42 }));
  assert.ok(!isInArea(district, { lat: 52.52, lng: 13.45 }));
  assert.ok(!isInArea(district, { lat: 52.55, lng: 13.52 }));
});

test("keepInside: a map moved beyond the edge stops there", () => {
  const size = { width: 300, height: 200 };
  const far = movedBy({ zoom: 16, ...tilePoint(52.55, 13.45, 16) }, -100000, -100000);
  const kept = keepInside(far, size, district);
  const corner = offsetIn(kept, { lat: district.north, lng: district.west });
  assert.deepEqual(corner, { left: -150, top: -100 });
});

test("keepInside: with room the map goes on beyond the edge by that much", () => {
  const size = { width: 300, height: 200 };
  for (const [step, corner, expected] of /** @type {const} */ ([
    [-100000, { lat: district.north, lng: district.west }, { left: -126, top: -76 }],
    [100000, { lat: district.south, lng: district.east }, { left: 126, top: 76 }]
  ])) {
    const far = movedBy({ zoom: 16, ...tilePoint(52.55, 13.45, 16) }, step, step);
    assert.deepEqual(offsetIn(keepInside(far, size, district, 24), corner), expected);
  }
});

test("edgeIn: the corners of the area", () => {
  const section = { zoom: 12, ...tilePoint(52.55, 13.45, 12) };
  const northWest = offsetIn(section, { lat: district.north, lng: district.west });
  const southEast = offsetIn(section, { lat: district.south, lng: district.east });
  assert.deepEqual(edgeIn(section, wide, district), {
    left: northWest.left, right: southEast.left, top: northWest.top, bottom: southEast.top
  });
});

test("edgeIn: sides outside the map stay near it, however close up", () => {
  const section = { zoom: 20, ...tilePoint(52.55, 13.45, 20) };
  assert.deepEqual(edgeIn(section, { width: 300, height: 200 }, district), { left: -250, right: 250, top: -200, bottom: 200 });
});

test("isOverview: the two lowest zoom levels of the map", () => {
  assert.deepEqual([12, 13, 14, 17].map((zoom) => isOverview(zoom, 12)), [true, true, false, false]);
});

test("keepInside: an area smaller than the frame is in the middle", () => {
  const kept = keepInside({ zoom: 10, x: 0, y: 0 }, { width: 900, height: 700 }, district);
  const northWest = offsetIn(kept, { lat: district.north, lng: district.west });
  const southEast = offsetIn(kept, { lat: district.south, lng: district.east });
  assert.ok(Math.abs(northWest.left + southEast.left) <= 1 && Math.abs(northWest.top + southEast.top) <= 1);
});

test("keepInside: without an area the map ends at the poles only", () => {
  const kept = keepInside({ zoom: 3, x: -20, y: -5 }, { width: 256, height: 512 }, null);
  assert.deepEqual(kept, { zoom: 3, x: -20, y: 1 });
});

test("zoomedTo: the spot under the pointer stays there", () => {
  const section = sectionAround([berlin], { ...frame, maxZoom: 14 });
  const pointer = { left: 120, top: -60 };
  const spot = movedBy(section, pointer.left, pointer.top);
  for (const zoom of [13, 15, 17]) {
    const next = zoomedTo(section, zoom, pointer);
    const factor = 2 ** (zoom - 14);
    const same = movedBy(next, pointer.left, pointer.top);
    assert.equal(next.zoom, zoom);
    assert.ok(Math.abs(same.x - spot.x * factor) < 1e-6 && Math.abs(same.y - spot.y * factor) < 1e-6);
  }
});

const near = (/** @type {number} */ a, /** @type {number} */ b) => Math.abs(a - b) < 1e-6;
const limits = { minZoom: 12, maxZoom: 17 };

test("sectionBetween: starts and ends at the two sections, the level goes evenly", () => {
  const from = sectionAround([berlin], { ...frame, maxZoom: 13 });
  const to = zoomedTo(from, 15, { left: 100, top: 40 });
  for (const [part, end] of /** @type {const} */ ([[0, from], [1, to]])) {
    const { zoom, x, y } = sectionBetween(from, to, part);
    assert.ok(zoom === end.zoom && near(x, end.x) && near(y, end.y));
  }
  assert.equal(sectionBetween(from, to, 0.25).zoom, 13.5);
});

test("sectionBetween: the spot under the pointer stays there on the whole way", () => {
  const pointer = { left: 100, top: 40 };
  const from = sectionAround([berlin], { ...frame, maxZoom: 14 });
  const spot = movedBy(from, pointer.left, pointer.top);
  for (const zoom of [13, 15]) {
    const to = zoomedTo(from, zoom, pointer);
    for (const part of [0.2, 0.5, 0.9]) {
      const between = sectionBetween(from, to, part);
      const same = movedBy(between, pointer.left, pointer.top);
      const factor = 2 ** (between.zoom - 14);
      assert.ok(near(same.x, spot.x * factor) && near(same.y, spot.y * factor));
    }
  }
});

test("sectionBetween: on one level it moves in a straight line", () => {
  assert.deepEqual(sectionBetween({ zoom: 3, x: 2, y: 4 }, { zoom: 3, x: 4, y: 2 }, 0.5), { zoom: 3, x: 3, y: 3 });
});

test("pinchedBy: twice the distance is one level, within the limits", () => {
  const section = sectionAround([berlin], { ...frame, maxZoom: 14 });
  assert.equal(pinchedBy(section, 2, limits).zoom, 15);
  assert.equal(pinchedBy(section, 0.5, limits).zoom, 13);
  assert.ok(near(pinchedBy(section, 1.5, limits).zoom, 14 + Math.log2(1.5)));
  assert.equal(pinchedBy(section, 100, limits).zoom, 17);
  assert.equal(pinchedBy(section, 0.01, limits).zoom, 12);
});

test("settled: comes to rest on the nearest whole level", () => {
  const section = sectionAround([berlin], { ...frame, maxZoom: 14 });
  assert.equal(settled(pinchedBy(section, 1.3, limits)).zoom, 14);
  assert.equal(settled(pinchedBy(section, 1.5, limits)).zoom, 15);
  assert.equal(settled(pinchedBy(section, 0.6, limits)).zoom, 13);
});

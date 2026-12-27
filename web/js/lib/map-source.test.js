// Unit tests for lib/map-source.js. Run with `scripts/check.sh js`.
import test from "node:test";
import assert from "node:assert/strict";
import { parseSource, tileUrl } from "./map-source.js";

const page = "https://calendar.example/town/places/hall.html";
const source = (tiles, more = {}) => parseSource(JSON.stringify({ tiles, minZoom: 12, maxZoom: 17, ...more }), page);

test("parseSource: tiles below the site are its own", () => {
  const area = { south: 1, west: 2, north: 3, east: 4 };
  assert.deepEqual(source("../tiles/{z}/{x}/{y}.webp", { area }), {
    tiles: "../tiles/{z}/{x}/{y}.webp", darkTiles: "", area, minZoom: 12, maxZoom: 17, border: "", isOwn: true, host: "calendar.example"
  });
});

test("parseSource: another server is named, an area is optional", () => {
  const { isOwn, host, area } = source("https://tiles.example/{z}/{x}/{y}.png");
  assert.deepEqual([isOwn, host, area], [false, "tiles.example", null]);
});

test("parseSource: nothing usable means no map", () => {
  for (const text of ["", "null", "{", "{}"]) assert.equal(parseSource(text, "about:blank"), null);
});

test("tileUrl: the tiles for dark mode have an address of their own", () => {
  const both = source("../tiles/{z}/{x}/{y}.webp", { darkTiles: "../tiles/dark/{z}/{x}/{y}.webp" });
  assert.equal(tileUrl(both, "12/2200/1343"), "../tiles/12/2200/1343.webp");
  assert.equal(tileUrl(both, "12/2200/1343", true), "../tiles/dark/12/2200/1343.webp");
});

test("tileUrl: fills in the placeholders in any order", () => {
  assert.equal(tileUrl(source("https://tiles.example/{y}/{x}/{z}.png?v=1"), "12/2200/1343"), "https://tiles.example/1343/2200/12.png?v=1");
});

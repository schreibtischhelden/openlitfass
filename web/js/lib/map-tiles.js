/* openLitfass – geometry of the map tiles (Web Mercator)
   Pure functions without DOM: which tiles of a zoom level cover a section,
   and where a point lies on it. Positions are in tiles, offsets in px. */

/** @typedef {import("./distance.js").Coords} Coords */
/** @typedef {{ zoom: number, x: number, y: number }} Section Zoom level and centre. */

/** Width and height of a tile in px. */
export const TILE_SIZE = 256;

// The projection ends here: the poles would lie at infinity.
const MAX_LAT = 85.0511;

/**
 * @param {number} lat
 * @param {number} lon
 * @param {number} zoom
 * @returns {{ x: number, y: number }} Position on the tile grid.
 */
export function tilePoint(lat, lon, zoom) {
  const n = 2 ** zoom;
  const r = Math.max(-MAX_LAT, Math.min(MAX_LAT, lat)) * Math.PI / 180;
  return {
    x: (lon + 180) / 360 * n,
    y: (1 - Math.log(Math.tan(r) + 1 / Math.cos(r)) / Math.PI) / 2 * n
  };
}

/**
 * The closest section that shows all points, with the middle of them in its
 * centre.
 *
 * @param {Coords[]} points At least one.
 * @param {{ width: number, height: number, padding: number, maxZoom: number }} frame In px;
 *   padding is kept free around the points.
 * @returns {Section}
 */
export function sectionAround(points, { width, height, padding, maxZoom }) {
  const world = points.map(({ lat, lng }) => tilePoint(lat, lng, 0));
  const xs = world.map((p) => p.x);
  const ys = world.map((p) => p.y);
  const [left, right, top, bottom] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
  const fits = (/** @type {number} */ zoom) => {
    const size = TILE_SIZE * 2 ** zoom;
    return (right - left) * size <= width - 2 * padding && (bottom - top) * size <= height - 2 * padding;
  };
  let zoom = maxZoom;
  while (zoom > 0 && !fits(zoom)) zoom--;
  const n = 2 ** zoom;
  return { zoom, x: (left + right) / 2 * n, y: (top + bottom) / 2 * n };
}

/**
 * @param {Section} section
 * @param {Coords} point
 * @returns {{ left: number, top: number }} From the centre of the section.
 */
export function offsetIn(section, { lat, lng }) {
  const p = tilePoint(lat, lng, section.zoom);
  return { left: Math.round((p.x - section.x) * TILE_SIZE), top: Math.round((p.y - section.y) * TILE_SIZE) };
}

/**
 * The tiles that cover a section. East and west go on around the world, north
 * and south end.
 *
 * @param {Section} section
 * @param {number} width
 * @param {number} height
 * @returns {{ path: string, left: number, top: number }[]} path "zoom/column/row",
 *   offsets from the centre of the section.
 */
export function tilesOf({ zoom, x, y }, width, height) {
  const n = 2 ** zoom;
  const halfX = width / 2 / TILE_SIZE;
  const halfY = height / 2 / TILE_SIZE;
  const tiles = [];
  for (let row = Math.max(0, Math.floor(y - halfY)); row < Math.min(n, y + halfY); row++) {
    for (let column = Math.floor(x - halfX); column < x + halfX; column++) {
      tiles.push({
        path: `${zoom}/${((column % n) + n) % n}/${row}`,
        left: Math.round((column - x) * TILE_SIZE),
        top: Math.round((row - y) * TILE_SIZE)
      });
    }
  }
  return tiles;
}

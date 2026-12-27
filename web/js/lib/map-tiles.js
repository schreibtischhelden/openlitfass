/* openLitfass – geometry of the map tiles (Web Mercator)
   Pure functions without DOM: which tiles of a zoom level cover a section,
   and where a point lies on it. Positions are in tiles, offsets in px. */

/** @typedef {import("./distance.js").Coords} Coords */
/** @typedef {{ zoom: number, x: number, y: number }} Section Zoom level and centre. While the
    map zooms the level is a fraction; tiles exist for whole ones only. */
/** @typedef {{ south: number, west: number, north: number, east: number }} Area In degrees. */
/** @typedef {{ width: number, height: number }} Size In px. */

/** Width and height of a tile in px. */
export const TILE_SIZE = 256;

/** The lowest zoom levels, on which the tiles go on beyond the area until they
    fill a frame of this size in px: the overview map at the full width of the
    page (--container in css/tokens.css). An instance renders the same tiles
    (example-instance, render-map.yml). */
export const OVERVIEW = { levels: 2, width: 1152, height: 448 };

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
 * @param {{ width: number, height: number, padding: number, minZoom?: number, maxZoom: number }} frame In px;
 *   padding is kept free around the points, as far as minZoom allows it.
 * @returns {Section}
 */
export function sectionAround(points, { width, height, padding, minZoom = 0, maxZoom }) {
  const world = points.map(({ lat, lng }) => tilePoint(lat, lng, 0));
  const xs = world.map((p) => p.x);
  const ys = world.map((p) => p.y);
  const [left, right, top, bottom] = [Math.min(...xs), Math.max(...xs), Math.min(...ys), Math.max(...ys)];
  const fits = (/** @type {number} */ zoom) => {
    const size = TILE_SIZE * 2 ** zoom;
    return (right - left) * size <= width - 2 * padding && (bottom - top) * size <= height - 2 * padding;
  };
  let zoom = maxZoom;
  while (zoom > minZoom && !fits(zoom)) zoom--;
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
  // Whole pixels are sharper, but would shake while the map zooms.
  const px = Number.isInteger(section.zoom) ? Math.round : (/** @type {number} */ offset) => offset;
  return { left: px((p.x - section.x) * TILE_SIZE), top: px((p.y - section.y) * TILE_SIZE) };
}

/**
 * The tiles that cover a section. East and west go on around the world, north
 * and south end.
 *
 * @param {Section} section
 * @param {number} width
 * @param {number} height
 * @param {Area | null} [area] Leaves out the tiles beyond its edge.
 * @param {number} [minZoom] Lowest zoom level of the map, see OVERVIEW.
 * @returns {{ key: string, path: string, column: number, row: number }[]} path "zoom/column/row";
 *   key and column also tell the copies of a tile around the world apart.
 */
export function tilesOf({ zoom, x, y }, width, height, area = null, minZoom = 0) {
  const n = 2 ** zoom;
  const halfX = width / 2 / TILE_SIZE;
  const halfY = height / 2 / TILE_SIZE;
  const edge = area && tileEdge(area, zoom, minZoom);
  const tiles = [];
  for (let row = Math.max(0, Math.floor(y - halfY)); row < Math.min(n, y + halfY); row++) {
    for (let column = Math.floor(x - halfX); column < x + halfX; column++) {
      if (edge && (row + 1 <= edge.top || row >= edge.bottom || column + 1 <= edge.left || column >= edge.right)) continue;
      tiles.push({
        key: `${zoom}/${column}/${row}`,
        path: `${zoom}/${((column % n) + n) % n}/${row}`,
        column,
        row,
        left: Math.round((column - x) * TILE_SIZE),
        top: Math.round((row - y) * TILE_SIZE)
      });
    }
  }
  return tiles;
}

/**
 * @param {Area} area
 * @param {number} zoom
 * @returns {{ left: number, right: number, top: number, bottom: number }} On the tile grid.
 */
function edgeOf({ south, west, north, east }, zoom) {
  const { x: left, y: top } = tilePoint(north, west, zoom);
  const { x: right, y: bottom } = tilePoint(south, east, zoom);
  return { left, right, top, bottom };
}

/**
 * Do the tiles go on beyond the area at this zoom level, see OVERVIEW?
 *
 * @param {number} zoom
 * @param {number} minZoom
 */
export function isOverview(zoom, minZoom) { return zoom < minZoom + OVERVIEW.levels; }

/**
 * The edge of the tiles that there are.
 *
 * @param {Area} area
 * @param {number} zoom
 * @param {number} minZoom
 */
function tileEdge(area, zoom, minZoom) {
  const edge = edgeOf(area, zoom);
  if (!isOverview(zoom, minZoom)) return edge;
  const n = 2 ** zoom;
  const x = (edge.left + edge.right) / 2;
  const y = (edge.top + edge.bottom) / 2;
  const halfX = OVERVIEW.width / 2 / TILE_SIZE;
  const halfY = OVERVIEW.height / 2 / TILE_SIZE;
  return {
    left: Math.min(edge.left, Math.max(0, x - halfX)),
    right: Math.max(edge.right, Math.min(n, x + halfX)),
    top: Math.min(edge.top, Math.max(0, y - halfY)),
    bottom: Math.max(edge.bottom, Math.min(n, y + halfY))
  };
}

// Of a side that lies outside the frame only that matters: a browser cannot
// draw a box as large as a wide area is close up.
const OUTSIDE = 100; // px

/**
 * The edge of the area on a map.
 *
 * @param {Section} section
 * @param {Size} size
 * @param {Area} area
 * @returns {{ left: number, right: number, top: number, bottom: number }} From the centre of
 *   the section in px; a side outside the map lies just outside it.
 */
export function edgeIn(section, { width, height }, { south, west, north, east }) {
  const { left, top } = offsetIn(section, { lat: north, lng: west });
  const { left: right, top: bottom } = offsetIn(section, { lat: south, lng: east });
  const within = (/** @type {number} */ offset, /** @type {number} */ extent) =>
    Math.max(-extent / 2 - OUTSIDE, Math.min(extent / 2 + OUTSIDE, offset));
  return { left: within(left, width), right: within(right, width), top: within(top, height), bottom: within(bottom, height) };
}

/**
 * @param {Area} area
 * @param {Coords} point
 */
export function isInArea({ south, west, north, east }, { lat, lng }) {
  return lat >= south && lat <= north && lng >= west && lng <= east;
}

// The centre of a view of the given extent that shows nothing beyond the edge,
// or the middle when there is less to show than room.
/**
 * @param {number} centre
 * @param {number} extent
 * @param {number} from
 * @param {number} to
 */
function clampCentre(centre, extent, from, to) {
  if (to - from <= extent) return (from + to) / 2;
  return Math.max(from + extent / 2, Math.min(to - extent / 2, centre));
}

/**
 * Moves a section back so that it does not go beyond the edge of the area;
 * without one only the north and south end of the world count.
 *
 * @param {Section} section
 * @param {Size} size
 * @param {Area | null} area
 * @param {number} [room] What the map may show beyond the edge of the area, in px.
 * @returns {Section}
 */
export function keepInside({ zoom, x, y }, { width, height }, area, room = 0) {
  const w = width / TILE_SIZE;
  const h = height / TILE_SIZE;
  if (!area) return { zoom, x, y: clampCentre(y, h, 0, 2 ** zoom) };
  const { left, right, top, bottom } = edgeOf(area, zoom);
  const r = room / TILE_SIZE;
  return { zoom, x: clampCentre(x, w, left - r, right + r), y: clampCentre(y, h, top - r, bottom + r) };
}

/**
 * @param {Section} section
 * @param {number} left In px; the map shows what lies there.
 * @param {number} top
 * @returns {Section}
 */
export function movedBy({ zoom, x, y }, left, top) {
  return { zoom, x: x + left / TILE_SIZE, y: y + top / TILE_SIZE };
}

/**
 * Another zoom level, with the same spot of the map under the pointer.
 *
 * @param {Section} section
 * @param {number} zoom
 * @param {{ left: number, top: number }} [pointer] From the centre in px.
 * @returns {Section}
 */
export function zoomedTo(section, zoom, { left, top } = { left: 0, top: 0 }) {
  const factor = 2 ** (zoom - section.zoom);
  const at = movedBy(section, left, top);
  return movedBy({ zoom, x: at.x * factor, y: at.y * factor }, -left, -top);
}

/**
 * What the map shows on the way from one section to another. The zoom level
 * goes evenly, and the spot that lies in the same place on both stays there.
 *
 * @param {Section} from
 * @param {Section} to
 * @param {number} part 0 at the start, 1 at the end.
 * @returns {Section}
 */
export function sectionBetween(from, to, part) {
  const zoom = from.zoom + (to.zoom - from.zoom) * part;
  // Width of a tile on the map of the world: the centre moves in line with it.
  const [first, last, now] = [from.zoom, to.zoom, zoom].map((level) => 2 ** -level);
  const share = first === last ? part : (now - first) / (last - first);
  const centre = (/** @type {number} */ start, /** @type {number} */ end) => (start * first + (end * last - start * first) * share) / now;
  return { zoom, x: centre(from.x, to.x), y: centre(from.y, to.y) };
}

/**
 * The section while two fingers move apart or together, any level between
 * the lowest and the highest.
 *
 * @param {Section} section
 * @param {number} ratio Distance of the fingers, compared to that of the section.
 * @param {{ minZoom: number, maxZoom: number }} limits
 * @param {{ left: number, top: number }} [middle] Between the fingers; it stays where it is.
 * @returns {Section}
 */
export function pinchedBy(section, ratio, { minZoom, maxZoom }, middle) {
  return zoomedTo(section, Math.max(minZoom, Math.min(maxZoom, section.zoom + Math.log2(ratio))), middle);
}

/**
 * The nearest whole level, where the map comes to rest.
 *
 * @param {Section} section
 * @param {{ left: number, top: number }} [pointer] It stays where it is.
 * @returns {Section}
 */
export function settled(section, pointer) { return zoomedTo(section, Math.round(section.zoom), pointer); }

/* openLitfass – where the map tiles come from and what the maps show
   build-site writes it into the element #map of a page (site/map.go). */

/**
 * @typedef {object} MapSource
 * @property {string} tiles Address of a tile with {z}, {x} and {y}.
 * @property {string} darkTiles The same for dark mode, "" when there are no such tiles.
 * @property {import("./map-tiles.js").Area | null} area The maps end at its edge.
 * @property {number} minZoom
 * @property {number} maxZoom
 * @property {string} border Address of the outline of a place, "" without one.
 * @property {boolean} isOwn The tiles come from this site: no other server sees the visitor.
 * @property {string} host Server of the tiles.
 */

/**
 * @param {string} text Content of the element #map.
 * @param {string} page Address of the page.
 * @returns {MapSource | null} null when the text is not usable.
 */
export function parseSource(text, page) {
  try {
    const { tiles, darkTiles = "", area = null, minZoom, maxZoom, border = "" } = JSON.parse(text);
    const { origin, host } = new URL(tiles, page);
    return { tiles, darkTiles, area, minZoom, maxZoom, border, isOwn: origin === new URL(page).origin, host };
  } catch {
    return null;
  }
}

/** @type {MapSource | null | undefined} */
let current;

/** @returns {MapSource | null} The source of this page; null on a page without maps. */
export function mapSource() {
  current ??= parseSource(document.getElementById("map")?.textContent ?? "", document.baseURI);
  return current;
}

/**
 * @param {MapSource} source
 * @param {string} path "zoom/column/row"
 * @param {boolean} [isDark] From the tiles for dark mode.
 */
export function tileUrl({ tiles, darkTiles }, path, isDark = false) {
  const [z, x, y] = path.split("/");
  return (isDark ? darkTiles : tiles).replace("{z}", z).replace("{x}", x).replace("{y}", y);
}

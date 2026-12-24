/* openLitfass – overview map of the places
   All places as points on one fixed section of the map. Like the map snippet
   (map.js) it asks OpenStreetMap for tiles only after a click. */
import { t } from "../i18n.js";
import { validCoords } from "../lib/distance.js";
import { html, setHtml } from "../lib/html.js";
import { offsetIn, sectionAround, tilesOf } from "../lib/map-tiles.js";
import { creditHtml, mountMap, moveTo, tileHtml } from "./map.js";

/** @typedef {{ id: string, name: string, coords: import("../lib/distance.js").Coords }} Point */

const MAX_ZOOM = 17;
// Free space around the points, so that none is cut off at the edge.
const PADDING = 24;

// Once loaded, the map comes back with the list, as after "back" from a place.
let isOpen = false;

/**
 * @param {Place[]} places
 * @returns {Point[]} The places with coordinates.
 */
export function pointsOf(places) {
  return places.flatMap(({ id, name, lat, lon }) => {
    const coords = validCoords(lat, lon);
    return coords ? [{ id, name, coords }] : [];
  });
}

// Fits the section to the size of the frame.
/**
 * @param {HTMLElement} map
 * @param {Point[]} points
 */
function draw(map, points) {
  const { clientWidth: width, clientHeight: height } = map;
  if (!width || !height) return; // the view is hidden
  const section = sectionAround(points.map((p) => p.coords), { width, height, padding: PADDING, maxZoom: MAX_ZOOM });
  const tiles = tilesOf(section, width, height);
  const layer = /** @type {HTMLElement} */ (map.querySelector(".map-snippet__tiles"));
  const paths = tiles.map((tile) => tile.path).join(" ");
  if (layer.dataset.paths !== paths) {
    layer.dataset.paths = paths;
    setHtml(layer, html`${tiles.map((tile) => tileHtml(tile.path))}`);
  }
  moveTo(layer.children, tiles);
  moveTo(map.querySelectorAll(".places-map__point"), points.map((p) => offsetIn(section, p.coords)));
}

/**
 * Shows only the points of these places. The section stays.
 *
 * @param {HTMLElement} box
 * @param {Place[]} places
 */
export function syncPlacesMap(box, places) {
  const map = box.querySelector(".map-snippet__map");
  if (!map) return;
  const shown = new Set(places.map((place) => place.id));
  let count = 0;
  for (const point of /** @type {NodeListOf<HTMLElement>} */ (map.querySelectorAll(".places-map__point"))) {
    point.hidden = !shown.has(point.dataset.place ?? "");
    if (!point.hidden) count++;
  }
  map.setAttribute("aria-label", t("map.placesLabel", { count }));
}

/**
 * Fills the placeholder of the overview map.
 *
 * @param {HTMLElement} box
 * @param {Place[]} places All places: they define the section.
 * @param {() => Place[]} shownPlaces The places the list shows.
 */
export function mountPlacesMap(box, places, shownPlaces) {
  const points = pointsOf(places);
  if (!points.length) return;
  mountMap(box, () => {
    isOpen = true;
    setHtml(box, html`
      <div class="map-snippet__map" role="img"><div class="map-snippet__tiles"></div>
        <div class="places-map__points">${points.map(({ id, name }) =>
          html`<span class="places-map__point" data-place="${id}" title="${name}"></span>`)}</div></div>
      ${creditHtml()}`);
    const map = /** @type {HTMLElement} */ (box.querySelector(".map-snippet__map"));
    syncPlacesMap(box, shownPlaces());
    // Runs at once and whenever the size of the frame changes.
    new ResizeObserver(() => draw(map, points)).observe(map);
  }, { label: t("map.loadPlaces"), isOpen });
}

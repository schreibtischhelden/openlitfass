/* openLitfass – overview map of the places
   All places as points on one map, at first as close as shows all of them.
   When its tiles load is up to mountMap (map.js). */
import { placeAddress } from "../address.js";
import { t } from "../i18n.js";
import { validCoords } from "../lib/distance.js";
import { html, setHtml } from "../lib/html.js";
import { sectionAround } from "../lib/map-tiles.js";
import { areaFor, creditHtml, mountMap } from "./map.js";
import { mapHtml, MapView } from "./map-view.js";

/** @typedef {{ id: string, name: string, coords: import("../lib/distance.js").Coords }} Point */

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

/**
 * Shows only the points of these places. The map stays where it is.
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

// Only for the mouse and touch: the list below has the same links.
/** @param {Point} point */
function pointHtml({ id, name }) {
  return html`<a class="places-map__point" href="${placeAddress(id)}" data-place="${id}" title="${name}" tabindex="-1"></a>`;
}

/**
 * Fills the placeholder of the overview map.
 *
 * @param {HTMLElement} box
 * @param {Place[]} places All places: they define the section at the start.
 * @param {() => Place[]} shownPlaces The places the list shows.
 */
export function mountPlacesMap(box, places, shownPlaces) {
  const all = pointsOf(places);
  if (!all.length) return;
  mountMap(box, (source) => {
    isOpen = true;
    // Points beyond the edge of the area are left out, unless all are.
    const inside = source.area ? all.filter(({ coords }) => areaFor(source, coords).area) : all;
    const points = inside.length ? inside : all;
    const area = inside.length ? source.area : null;
    setHtml(box, html`${mapHtml("", points.map(pointHtml))}${creditHtml()}`);
    syncPlacesMap(box, shownPlaces());
    const coords = points.map((point) => point.coords);
    const { minZoom, maxZoom } = source;
    new MapView(box, { source, area, points: coords, start: (size) => sectionAround(coords, { ...size, padding: PADDING, minZoom, maxZoom }) });
  }, { label: t("map.loadPlaces"), isOpen });
}

/* openLitfass – map snippet
   A placeholder .map-snippet[data-lat][data-lon] shows a map around its point,
   with a link to the route. Tiles of this site (instance.json mapTiles) load at
   once: no other server sees the visitor. Those of another server load only
   after a click on the button. What the visitor has chosen
   (device-settings.js, "maps") wins over both. The tiles are plain images (no
   iframe, no library); crossorigin="anonymous" leaves out cookies in both
   directions.
   Used by the app and the static pages. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { validCoords } from "../lib/distance.js";
import { fillHtml, html, setHtml } from "../lib/html.js";
import { mapSource } from "../lib/map-source.js";
import { isInArea, sectionAround } from "../lib/map-tiles.js";
import { moveLostFocus } from "./focus.js";
import { extLink } from "./links.js";
import { mapHtml, MapView } from "./map-view.js";

/** @typedef {import("../lib/distance.js").Coords} Coords */
/** @typedef {import("../lib/map-source.js").MapSource} MapSource */

const COPYRIGHT = html`<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>`;
const ROUTE_ZOOM = 17;
const PIN = html`<svg class="map-snippet__pin" viewBox="0 0 24 24">
  <path d="M12 2a7 7 0 0 0 -7 7c0 5.25 7 13 7 13s7 -7.75 7 -13a7 7 0 0 0 -7 -7z"/>
  <circle cx="12" cy="9" r="2.6"/></svg>`;

/** @returns {import("../lib/html.js").Html} */
export function creditHtml() {
  return html`<p class="map-snippet__credit">${fillHtml(t("map.credit"), { link: COPYRIGHT })}</p>`;
}

/** @returns {string} The setting "maps", with a default that suits the source of the tiles. */
export function mapsMode() { return settings.get("maps", mapSource()?.isOwn ? "auto" : "click"); }

/**
 * The area that limits a map of a point. A point beyond it still has a map
 * where the tiles go on, which those of the site do not.
 *
 * @param {MapSource} source
 * @param {Coords} point
 * @returns {{ hasMap: boolean, area: import("../lib/map-tiles.js").Area | null }}
 */
export function areaFor({ area, isOwn }, point) {
  if (!area || isInArea(area, point)) return { hasMap: true, area };
  return { hasMap: !isOwn, area: null };
}

// Directions to the point; the start is entered there.
/** @param {Coords} point */
function routeLink({ lat, lng }) {
  const url = `https://www.openstreetmap.org/directions?to=${encodeURIComponent(`${lat},${lng}`)}#map=${ROUTE_ZOOM}/${lat}/${lng}`;
  return extLink(url, t("map.route"), "btn map-snippet__route");
}

/**
 * Shows a map as the setting "maps" says: "click" shows a button first,
 * "auto" loads at once, "off" shows nothing.
 *
 * @param {HTMLElement} box Placeholder.
 * @param {(source: MapSource) => void} load Fills the box; asks for the tiles.
 * @param {{ label?: string, isOpen?: boolean }} [options] label of the button; isOpen
 *   when the visitor has loaded this map before.
 */
export function mountMap(box, load, { label = t("map.load"), isOpen = false } = {}) {
  if (box.getAttribute("data-mounted")) return;
  const source = mapSource();
  const mode = mapsMode();
  if (!source || mode === "off") return;
  box.setAttribute("data-mounted", "1");
  box.hidden = false;
  if (mode === "auto" || isOpen) {
    load(source);
    return;
  }
  setHtml(box, html`
    <button type="button" class="btn map-snippet__load">${svg(ICON.map)} ${label}</button>
    ${source.isOwn ? "" : html`<p class="map-snippet__note">${t("map.note", { host: source.host })}</p>`}`);
  // The map takes the place of the button, also for the keyboard focus.
  /** @type {HTMLButtonElement} */ (box.querySelector("button")).addEventListener("click", () => {
    moveLostFocus(() => load(source), () => box.querySelector(".map-snippet__map"));
  });
}

/** @param {HTMLElement} box */
function mountSnippet(box) {
  const point = validCoords(box.dataset.lat, box.dataset.lon);
  const source = mapSource();
  if (!point || !source) return;
  const { hasMap, area } = areaFor(source, point);
  if (!hasMap) {
    box.hidden = mapsMode() === "off";
    setHtml(box, routeLink(point));
    return;
  }
  const label = box.dataset.label ? `${t("map.label")}: ${box.dataset.label}` : t("map.label");
  mountMap(box, () => {
    setHtml(box, html`${mapHtml(label, PIN)}${creditHtml()}${routeLink(point)}`);
    const { minZoom, maxZoom } = source;
    new MapView(box, { source, area, points: [point], start: (size) => sectionAround([point], { ...size, padding: 0, minZoom, maxZoom }) });
  });
}

/**
 * Fills every map placeholder below root.
 *
 * @param {ParentNode} root
 */
export function mountMaps(root) {
  for (const box of /** @type {NodeListOf<HTMLElement>} */ (root.querySelectorAll(".map-snippet[data-lat]"))) mountSnippet(box);
}

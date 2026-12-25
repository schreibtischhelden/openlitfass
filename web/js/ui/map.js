/* openLitfass – map snippet on request
   A placeholder .map-snippet[data-lat][data-lon] loads map tiles from
   OpenStreetMap only after a click on its button. Before that no request goes
   to a third party. The route is offered together with the map only. The tiles
   are plain images (no iframe, no library); crossorigin="anonymous" leaves out
   cookies in both directions. Used by the app and the static pages. The setting "maps" (device-settings.js) can also load
   the map at once or leave it out. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { fillHtml, html, setHtml } from "../lib/html.js";
import { TILE_SIZE as SIZE, tilePoint } from "../lib/map-tiles.js";
import { moveLostFocus } from "./focus.js";
import { extLink } from "./links.js";

const TILE = "https://tile.openstreetmap.org/";
const COPYRIGHT = html`<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>`;
const ZOOM = 17;
// 5 x 3 tiles around the point are enough for up to 1024 x 512 px.
const COLS = 2;
const ROWS = 1;
const PIN = html`<svg class="map-snippet__pin" viewBox="0 0 24 24" aria-hidden="true">
  <path d="M12 2a7 7 0 0 0 -7 7c0 5.25 7 13 7 13s7 -7.75 7 -13a7 7 0 0 0 -7 -7z"/>
  <circle cx="12" cy="9" r="2.6"/></svg>`;

// The tiles around the point, with their place relative to it in px.
/**
 * @param {number} lat
 * @param {number} lon
 */
function tilesAround(lat, lon) {
  const p = tilePoint(lat, lon, ZOOM);
  const ix = Math.floor(p.x);
  const iy = Math.floor(p.y);
  const fx = (p.x - ix) * SIZE;
  const fy = (p.y - iy) * SIZE;
  const max = 2 ** ZOOM;
  const tiles = [];
  for (let dy = -ROWS; dy <= ROWS; dy++) {
    const ty = iy + dy;
    if (ty < 0 || ty >= max) continue;
    for (let dx = -COLS; dx <= COLS; dx++) {
      const tx = (((ix + dx) % max) + max) % max;
      tiles.push({ path: `${ZOOM}/${tx}/${ty}`, left: Math.round(dx * SIZE - fx), top: Math.round(dy * SIZE - fy) });
    }
  }
  return tiles;
}

/**
 * @param {string} path "zoom/column/row"
 * @returns {import("../lib/html.js").Html}
 */
export function tileHtml(path) {
  return html`<img src="${TILE}${path}.png" alt="" width="256" height="256"
  crossorigin="anonymous" referrerpolicy="strict-origin-when-cross-origin">`;
}

/** @returns {import("../lib/html.js").Html} */
export function creditHtml() {
  return html`<p class="map-snippet__credit">${fillHtml(t("map.credit"), { link: COPYRIGHT })}</p>`;
}

// Not as style attributes: the Content-Security-Policy blocks those.
/**
 * @param {Iterable<Element>} elements
 * @param {{ left: number, top: number }[]} offsets
 */
export function moveTo(elements, offsets) {
  [.../** @type {Iterable<HTMLElement>} */ (elements)].forEach((element, i) => {
    element.style.left = `${offsets[i].left}px`;
    element.style.top = `${offsets[i].top}px`;
  });
}

// Directions to the point; the start is entered there.
/**
 * @param {number} lat
 * @param {number} lon
 */
function routeUrl(lat, lon) {
  return `https://www.openstreetmap.org/directions?to=${encodeURIComponent(`${lat},${lon}`)}#map=${ZOOM}/${lat}/${lon}`;
}

/** @param {Element} box */
function show(box) {
  const lat = parseFloat(box.getAttribute("data-lat") ?? "");
  const lon = parseFloat(box.getAttribute("data-lon") ?? "");
  if (!Number.isFinite(lat) || !Number.isFinite(lon)) return;
  const label = box.getAttribute("data-label") || "";
  const tiles = tilesAround(lat, lon);
  setHtml(box, html`
    <div class="map-snippet__map" role="img" aria-label="${t("map.label")}${label ? `: ${label}` : ""}">
      <div class="map-snippet__tiles">${tiles.map((tile) => tileHtml(tile.path))}</div>${PIN}</div>
    ${creditHtml()}
    ${extLink(routeUrl(lat, lon), t("map.route"), "btn map-snippet__route")}`);
  moveTo(box.querySelectorAll(".map-snippet__tiles img"), tiles);
  box.classList.add("is-loaded");
}

/**
 * Shows a map as the setting "maps" says: "click" shows a button first,
 * "auto" loads at once, "off" shows nothing.
 *
 * @param {HTMLElement} box Placeholder.
 * @param {() => void} load Fills the box; asks OpenStreetMap for the tiles.
 * @param {{ label?: string, isOpen?: boolean }} [options] label of the button; isOpen
 *   when the visitor has loaded this map before.
 */
export function mountMap(box, load, { label = t("map.load"), isOpen = false } = {}) {
  if (box.getAttribute("data-mounted")) return;
  const mode = settings.get("maps");
  if (mode === "off") return;
  box.setAttribute("data-mounted", "1");
  box.hidden = false;
  if (mode === "auto" || isOpen) {
    load();
    return;
  }
  setHtml(box, html`
    <button type="button" class="btn map-snippet__load">${svg(ICON.map)} ${label}</button>
    <p class="map-snippet__note">${t("map.note")}</p>`);
  // The map takes the place of the button, also for the keyboard focus.
  /** @type {HTMLButtonElement} */ (box.querySelector("button")).addEventListener("click", () => {
    moveLostFocus(load, () => box.querySelector(".map-snippet__map"));
  });
}

/**
 * Fills every map placeholder below root.
 *
 * @param {ParentNode} root
 */
export function mountMaps(root) {
  for (const box of /** @type {NodeListOf<HTMLElement>} */ (root.querySelectorAll(".map-snippet[data-lat]"))) mountMap(box, () => show(box));
}

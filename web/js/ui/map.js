/* openLitfass – map snippet on request
   A placeholder .map-snippet[data-lat][data-lon] loads map tiles from
   OpenStreetMap only after a click on its button. Before that no request goes
   to a third party. The route is offered together with the map only. The tiles are plain images (no iframe, no library);
   crossorigin="anonymous" leaves out cookies in both directions. Used by the
   app and the static pages. The setting "maps" (device-settings.js) can also load
   the map at once or leave it out. */
import { settings } from "../device-settings.js";
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { fillHtml, html, setHtml } from "../lib/html.js";
import { moveLostFocus } from "./focus.js";
import { extLink } from "./links.js";

const TILE = "https://tile.openstreetmap.org/";
const COPYRIGHT = html`<a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">OpenStreetMap</a>`;
const ZOOM = 17;
const SIZE = 256;
// 5 x 3 tiles around the point are enough for up to 1024 x 512 px.
const COLS = 2;
const ROWS = 1;
const PIN = html`<svg class="map-snippet__pin" viewBox="0 0 24 24" aria-hidden="true">
  <path d="M12 2a7 7 0 0 0 -7 7c0 5.25 7 13 7 13s7 -7.75 7 -13a7 7 0 0 0 -7 -7z"/>
  <circle cx="12" cy="9" r="2.6"/></svg>`;

// Position on the tile grid of the zoom level (Web Mercator).
/**
 * @param {number} lat
 * @param {number} lon
 */
function tilePoint(lat, lon) {
  const n = 2 ** ZOOM;
  const r = lat * Math.PI / 180;
  return {
    x: (lon + 180) / 360 * n,
    y: (1 - Math.log(Math.tan(r) + 1 / Math.cos(r)) / Math.PI) / 2 * n
  };
}

// The tiles around the point, with their place relative to it in px.
/**
 * @param {number} lat
 * @param {number} lon
 */
function tilesAround(lat, lon) {
  const p = tilePoint(lat, lon);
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
      tiles.push({ src: `${TILE}${ZOOM}/${tx}/${ty}.png`, left: Math.round(dx * SIZE - fx), top: Math.round(dy * SIZE - fy) });
    }
  }
  return tiles;
}

const tileHtml = (/** @type {{ src: string }} */ { src }) => html`<img src="${src}" alt="" width="256" height="256"
  crossorigin="anonymous" referrerpolicy="strict-origin-when-cross-origin">`;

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
      <div class="map-snippet__tiles">${tiles.map(tileHtml)}</div>${PIN}</div>
    <p class="map-snippet__credit">${fillHtml(t("map.credit"), { link: COPYRIGHT })}</p>
    ${extLink(routeUrl(lat, lon), t("map.route"), "btn map-snippet__route")}`);
  // Not as style attributes: the Content-Security-Policy blocks those.
  /** @type {NodeListOf<HTMLImageElement>} */ (box.querySelectorAll(".map-snippet__tiles img")).forEach((img, i) => {
    img.style.left = `${tiles[i].left}px`;
    img.style.top = `${tiles[i].top}px`;
  });
  box.classList.add("is-loaded");
}

// Setting "maps": "click" shows the button first, "auto" loads at once,
// "off" shows nothing.
/** @param {HTMLElement} box */
function mount(box) {
  if (box.getAttribute("data-mounted")) return;
  const mode = settings.get("maps");
  if (mode === "off") return;
  box.setAttribute("data-mounted", "1");
  box.hidden = false;
  if (mode === "auto") {
    show(box);
    return;
  }
  setHtml(box, html`
    <button type="button" class="btn map-snippet__load">${svg(ICON.map)} ${t("map.load")}</button>
    <p class="map-snippet__note">${t("map.note")}</p>`);
  // The map takes the place of the button, also for the keyboard focus.
  /** @type {HTMLButtonElement} */ (box.querySelector("button")).addEventListener("click", () => {
    moveLostFocus(() => show(box), () => box.querySelector(".map-snippet__map"));
  });
}

/**
 * Fills every map placeholder below root.
 *
 * @param {ParentNode} root
 */
export function mountMaps(root) {
  for (const box of /** @type {NodeListOf<HTMLElement>} */ (root.querySelectorAll(".map-snippet[data-lat]"))) mount(box);
}

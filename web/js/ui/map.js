/* openLitfass – map snippet on request
   A placeholder .map-snippet[data-lat][data-lon] loads map tiles from
   OpenStreetMap only after a click on its button. Before that no request goes
   to a third party. The tiles are plain images (no iframe, no library);
   crossorigin="anonymous" leaves out cookies in both directions. Used by the
   app and the static pages. The setting "maps" (device-settings.js) can also load
   the map at once or leave it out. */
import { settings } from "../device-settings.js";

const TILE = "https://tile.openstreetmap.org/";
const ZOOM = 17;
const SIZE = 256;
// 5 x 3 tiles around the point are enough for up to 1024 x 512 px.
const COLS = 2;
const ROWS = 1;
const PIN = '<svg class="map-snippet__pin" viewBox="0 0 24 24" aria-hidden="true">' +
  '<path d="M12 2a7 7 0 0 0 -7 7c0 5.25 7 13 7 13s7 -7.75 7 -13a7 7 0 0 0 -7 -7z"/>' +
  '<circle cx="12" cy="9" r="2.6"/></svg>';

// Position on the tile grid of the zoom level (Web Mercator).
function tilePoint(lat, lon) {
  const n = 2 ** ZOOM;
  const r = lat * Math.PI / 180;
  return {
    x: (lon + 180) / 360 * n,
    y: (1 - Math.log(Math.tan(r) + 1 / Math.cos(r)) / Math.PI) / 2 * n
  };
}

function tilesHtml(lat, lon) {
  const p = tilePoint(lat, lon);
  const ix = Math.floor(p.x);
  const iy = Math.floor(p.y);
  const fx = (p.x - ix) * SIZE;
  const fy = (p.y - iy) * SIZE;
  const max = 2 ** ZOOM;
  let html = "";
  for (let dy = -ROWS; dy <= ROWS; dy++) {
    const ty = iy + dy;
    if (ty < 0 || ty >= max) continue;
    for (let dx = -COLS; dx <= COLS; dx++) {
      const tx = (((ix + dx) % max) + max) % max;
      html += `<img src="${TILE}${ZOOM}/${tx}/${ty}.png" alt="" ` +
        'width="256" height="256" crossorigin="anonymous" referrerpolicy="strict-origin-when-cross-origin" ' +
        `style="left:${Math.round(dx * SIZE - fx)}px;top:${Math.round(dy * SIZE - fy)}px">`;
    }
  }
  return html;
}

function show(box) {
  const lat = parseFloat(box.getAttribute("data-lat"));
  const lon = parseFloat(box.getAttribute("data-lon"));
  if (!Number.isFinite(lat) || !Number.isFinite(lon)) return;
  const label = box.getAttribute("data-label") || "";
  box.innerHTML =
    `<div class="map-snippet__map" role="img" aria-label="Kartenausschnitt${label ? `: ${escapeAttr(label)}` : ""}">` +
    `<div class="map-snippet__tiles">${tilesHtml(lat, lon)}</div>${PIN}</div>` +
    '<p class="map-snippet__credit">© <a href="https://www.openstreetmap.org/copyright" target="_blank" rel="noopener">' +
    "OpenStreetMap</a>-Mitwirkende</p>";
  box.classList.add("is-loaded");
}

function escapeAttr(s) {
  return String(s).replace(/[&<>"]/g, (c) => ({ "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;" }[c]));
}

// Setting "maps": "click" shows the button first, "auto" loads at once,
// "off" shows nothing.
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
  box.innerHTML =
    '<button type="button" class="btn map-snippet__load">' +
    '<svg viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round" aria-hidden="true">' +
    '<path d="M3 7l6 -3l6 3l6 -3v13l-6 3l-6 -3l-6 3v-13"/><path d="M9 4v13"/><path d="M15 7v13"/></svg> Karte anzeigen</button>' +
    '<p class="map-snippet__note">Lädt Kartenbilder von openstreetmap.org – erst nach dem Klick, ohne Cookies. ' +
    "Dabei sieht OpenStreetMap deine IP-Adresse.</p>";
  box.querySelector("button").addEventListener("click", () => show(box));
}

/**
 * Fills every map placeholder below root.
 *
 * @param {ParentNode} root
 */
export function mountMaps(root) {
  for (const box of root.querySelectorAll(".map-snippet[data-lat]")) mount(box);
}

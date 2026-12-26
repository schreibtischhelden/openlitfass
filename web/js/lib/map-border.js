/* openLitfass – the border of a place on a map (instance.json mapBorder)
   Pure functions without DOM. The file is tiles/border.json, which the
   workflow render-map.yml makes from OpenStreetMap. */
import { offsetIn } from "./map-tiles.js";

/** @typedef {[number, number][][]} Rings Each a ring of [longitude, latitude]. */

/**
 * @param {unknown} data Content of the file.
 * @returns {Rings | null} null when the text is not usable.
 */
export function parseBorder(data) {
  const rings = /** @type {{ rings?: unknown } | null} */ (data)?.rings;
  const isRing = (/** @type {unknown} */ ring) => Array.isArray(ring) && ring.length > 2 &&
    ring.every((point) => Array.isArray(point) && Number.isFinite(point[0]) && Number.isFinite(point[1]));
  return Array.isArray(rings) && rings.length && rings.every(isRing) ? rings : null;
}

/**
 * @param {import("./map-tiles.js").Section} section
 * @param {import("./map-tiles.js").Size} size Of the map.
 * @param {Rings} rings
 * @returns {string} The attribute "d" of an SVG path over the map.
 */
export function borderPath(section, { width, height }, rings) {
  return rings.map((ring) => ring.map(([lng, lat], i) => {
    const { left, top } = offsetIn(section, { lat, lng });
    return `${i ? "L" : "M"}${left + width / 2} ${top + height / 2}`;
  }).join("") + "Z").join("");
}

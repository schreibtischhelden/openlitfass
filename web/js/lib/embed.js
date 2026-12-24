/* openLitfass – filters of the embeddable list (embed.html)
   Pure functions without DOM. Days are strings (YYYY-MM-DD). */

import { addDays, iso, zonedNow } from "./dates.js";

/**
 * @typedef {object} EmbedOptions
 * @property {string[]} categories Lower-cased; empty = all.
 * @property {string} place Lower-cased place id or part of the name; "" = all.
 * @property {number} days Only the next n days; 0 = all.
 * @property {number} limit At most n events; Infinity = all.
 */

/**
 * @param {URLSearchParams} params
 * @param {string} name
 */
function positive(params, name) {
  const n = parseInt(params.get(name) ?? "", 10);
  return n > 0 ? n : 0;
}

/**
 * Filters from the URL parameters kategorie, ort, tage and anzahl.
 *
 * @param {URLSearchParams} params
 * @returns {EmbedOptions}
 */
export function parseOptions(params) {
  return {
    categories: params.getAll("kategorie").map((c) => c.trim().toLowerCase()).filter(Boolean),
    place: (params.get("ort") || "").trim().toLowerCase(),
    days: positive(params, "tage"),
    limit: positive(params, "anzahl") || Infinity,
  };
}

/**
 * @param {EmbedOptions} options
 * @param {{ kategorie?: string, ort?: string, ortname?: string }} entry The
 *   data attributes of an entry; kategorie holds the category and its group,
 *   separated by "|".
 * @returns {boolean} Whether category and place match.
 */
export function matches({ categories, place }, { kategorie = "", ort = "", ortname = "" }) {
  return (!categories.length || kategorie.toLowerCase().split("|").some((c) => categories.includes(c))) &&
    (!place || ort.toLowerCase() === place || ortname.toLowerCase().includes(place));
}

/**
 * The days to show, counted from today in the time zone of the instance.
 *
 * @param {number} days 0 = no end.
 * @param {string} timeZone "" or unknown: the device time.
 * @param {Date} [now]
 * @returns {{ from: string, until: string }} until is the first day after the
 *   range, "" = open.
 */
export function dayRange(days, timeZone, now = new Date()) {
  const today = zonedNow(timeZone, now);
  return { from: iso(today), until: days ? iso(addDays(today, days)) : "" };
}

/**
 * @param {string} date
 * @param {{ from: string, until: string }} range
 */
export function inRange(date, { from, until }) {
  return date >= from && (!until || date < until);
}

/* openLitfass – filters of the embeddable list (embed.html)
   Pure functions without DOM. Days are strings (YYYY-MM-DD). */

import { addDays, isDay, iso, parseDate, zonedNow } from "./dates.js";

/**
 * @typedef {object} EmbedOptions
 * @property {string[]} categories Lower-cased; empty = all.
 * @property {string} place Lower-cased place id or part of the name; "" = all.
 * @property {string} start First day; "" = today.
 * @property {number} days Only n days from the start; 0 = all.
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
 * Filters from the URL parameters kategorie, ort, beginn, tage and anzahl.
 *
 * @param {URLSearchParams} params
 * @returns {EmbedOptions}
 */
export function parseOptions(params) {
  const start = (params.get("beginn") ?? "").trim();
  return {
    categories: params.getAll("kategorie").map((c) => c.trim().toLowerCase()).filter(Boolean),
    place: (params.get("ort") || "").trim().toLowerCase(),
    start: isDay(start) ? start : "",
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
 * The days to show, counted from the start or from today in the time zone of
 * the instance. A fixed span that has begun keeps its end; days that are over
 * are not shown.
 *
 * @param {Pick<EmbedOptions, "start" | "days">} options
 * @param {string} timeZone "" or unknown: the device time.
 * @param {Date} [now]
 * @returns {{ from: string, until: string }} until is the first day after the
 *   range, "" = open.
 */
export function dayRange({ start, days }, timeZone, now = new Date()) {
  const today = iso(zonedNow(timeZone, now));
  const first = start || today;
  return { from: first < today ? today : first, until: days ? iso(addDays(parseDate(first), days)) : "" };
}

/**
 * Whether the days go beyond those of the page, so that the file with the
 * later ones is needed. Without a start and a number of days the page is
 * enough: it lists what comes next.
 *
 * @param {Pick<EmbedOptions, "start">} options
 * @param {{ until: string }} range
 * @param {string} later First day that is not on the page, "" = none.
 */
export function needsLater({ start }, { until }, later) {
  return later !== "" && (until ? until > later : start !== "");
}

/**
 * @param {string} date
 * @param {{ from: string, until: string }} range
 */
export function inRange(date, { from, until }) {
  return date >= from && (!until || date < until);
}

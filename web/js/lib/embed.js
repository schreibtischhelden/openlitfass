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

// The names up to v0.16.0-rc.4. Pages that embed the list keep them.
const FORMER_NAMES = {
  category: "kategorie", place: "ort", start: "beginn", days: "tage", limit: "anzahl", theme: "design", accent: "akzent"
};
const THEMES = new Map([["light", "light"], ["dark", "dark"], ["hell", "light"], ["dunkel", "dark"]]);

/** @typedef {keyof typeof FORMER_NAMES} Name */

/**
 * @param {URLSearchParams} params
 * @param {Name} name
 */
function values(params, name) {
  return params.getAll(params.has(name) ? name : FORMER_NAMES[name]).map((value) => value.trim());
}

/**
 * @param {URLSearchParams} params
 * @param {Name} name
 */
const value = (params, name) => values(params, name)[0] ?? "";

/**
 * @param {URLSearchParams} params
 * @param {Name} name
 */
function positive(params, name) {
  const n = parseInt(value(params, name), 10);
  return n > 0 ? n : 0;
}

/**
 * Filters from the URL parameters category, place, start, days and limit.
 *
 * @param {URLSearchParams} params
 * @returns {EmbedOptions}
 */
export function parseOptions(params) {
  const start = value(params, "start");
  return {
    categories: values(params, "category").map((c) => c.toLowerCase()).filter(Boolean),
    place: value(params, "place").toLowerCase(),
    start: isDay(start) ? start : "",
    days: positive(params, "days"),
    limit: positive(params, "limit") || Infinity,
  };
}

/**
 * The look from the URL parameters theme and accent.
 *
 * @param {URLSearchParams} params
 * @returns {{ theme: string, accent: string }} theme is "light" or "dark", accent
 *   a colour; "" = as on the site.
 */
export function parseLook(params) {
  const accent = value(params, "accent").replace(/^#?/, "#");
  return {
    theme: THEMES.get(value(params, "theme")) ?? "",
    accent: /^#([0-9a-f]{3}|[0-9a-f]{6})$/i.test(accent) ? accent : ""
  };
}

/**
 * @param {EmbedOptions} options
 * @param {{ category?: string, place?: string, placeName?: string }} entry The
 *   data attributes of an entry; category holds the category and its group,
 *   separated by "|".
 * @returns {boolean} Whether category and place match.
 */
export function matches({ categories, place: wanted }, { category = "", place = "", placeName = "" }) {
  return (!categories.length || category.toLowerCase().split("|").some((c) => categories.includes(c))) &&
    (!wanted || place.toLowerCase() === wanted || placeName.toLowerCase().includes(wanted));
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

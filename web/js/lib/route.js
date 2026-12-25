/* openLitfass – addresses of the views
   The hash names the view, so that links can be shared. The names are part
   of the address and never translated. */

import { DEFAULT_DAYS, isDay, MAX_DAYS } from "./dates.js";

/** @typedef {"list" | "saved" | "about" | "settings" | "places" | "place" | "detail" | "missing"} View "missing" is the view for an address that leads to nothing. */

const PERIOD = /^(tag|wochenende)\/([\d-]+)$/;
// "woche" is the short form of a free period with the default length.
const FREE_PERIOD = /^(?:woche\/([\d-]+)|zeitraum\/([\d-]+)\/([1-9]\d{0,3}))$/;
const NAMED = /** @type {Map<string, View>} */ (new Map([["", "list"], ["gemerkt", "saved"], ["ueber", "about"], ["einstellungen", "settings"], ["orte", "places"]]));

/**
 * @param {string} hash As in location.hash, with or without "#".
 * @returns {string} Decoded, without "#". Empty, the address of the list, for
 *   a hash that is not valid percent-encoding, such as "#%".
 */
export function decodeHash(hash) {
  try {
    return decodeURIComponent(hash.replace(/^#/, ""));
  } catch {
    return "";
  }
}

/**
 * @param {string} hash Decoded, without "#".
 * @returns {{ view: View, id?: string, period?: import("./dates.js").Period, day?: string, days?: number }}
 *   id of the place or event; period and day for a link to a period, days for
 *   a free one.
 */
export function parseRoute(hash) {
  const named = PERIOD.exec(hash);
  if (named && isDay(named[2])) return { view: "list", period: /** @type {import("./dates.js").Period} */ (named[1]), day: named[2] };
  const free = FREE_PERIOD.exec(hash);
  const start = free?.[1] ?? free?.[2] ?? "";
  if (isDay(start)) {
    return { view: "list", period: "zeitraum", day: start, days: Math.min(Number(free?.[3] ?? DEFAULT_DAYS), MAX_DAYS) };
  }
  if (NAMED.has(hash)) return { view: /** @type {View} */ (NAMED.get(hash)) };
  if (hash.startsWith("ort/")) return { view: "place", id: hash.slice("ort/".length) };
  return { view: "detail", id: hash };
}

/**
 * The address of a period, read by parseRoute.
 *
 * @param {import("./dates.js").Period} period
 * @param {string} day First day.
 * @param {number} days Length of a free period.
 * @returns {string} Without "#".
 */
export function periodHash(period, day, days) {
  if (period !== "zeitraum") return `${period}/${day}`;
  return days === DEFAULT_DAYS ? `woche/${day}` : `zeitraum/${day}/${days}`;
}

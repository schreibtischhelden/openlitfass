/* openLitfass – addresses of the views
   A page per view, such as weekend/, and after "#" what it shows: a day, an
   event or a place. The names are the same in every language; the language is
   up to ../address.js. */

import { DEFAULT_DAYS, isDay, MAX_DAYS } from "./dates.js";

/** @typedef {"events" | "weekend" | "period" | "places" | "saved" | "about" | "settings"} Page */
/** @typedef {"list" | "saved" | "about" | "settings" | "places" | "place" | "detail" | "missing"} View "missing" is the view for an address that leads to nothing. */

const FREE_PERIOD = /^([\d-]+)(?:\/([1-9]\d{0,3}))?$/;

/**
 * @param {string} hash As in location.hash, with or without "#".
 * @returns {string} Decoded, without "#". Empty for a hash that is not valid
 *   percent-encoding, such as "#%".
 */
export function decodeHash(hash) {
  try {
    return decodeURIComponent(hash.replace(/^#/, ""));
  } catch {
    return "";
  }
}

/**
 * @param {Page} page
 * @param {string} hash Decoded, without "#".
 * @returns {{ view: View, id?: string, period?: import("./dates.js").Period, day?: string, days?: number }}
 *   id of the place or event; the period of a list with its first day, "" for
 *   today, and the length of a free one.
 */
export function parseRoute(page, hash) {
  if (page === "events") {
    if (hash && !isDay(hash)) return { view: "detail", id: hash };
    return { view: "list", period: "day", day: hash };
  }
  if (page === "weekend") return { view: "list", period: "weekend", day: isDay(hash) ? hash : "" };
  if (page === "period") {
    const [, day = "", days = DEFAULT_DAYS] = FREE_PERIOD.exec(hash) ?? [];
    if (!isDay(day)) return { view: "list", period: "period", day: "", days: DEFAULT_DAYS };
    return { view: "list", period: "period", day, days: Math.min(Number(days), MAX_DAYS) };
  }
  if (page === "places" && hash) return { view: "place", id: hash };
  return { view: page };
}

/** @type {Record<import("./dates.js").Period, Page>} */
const PERIOD_PAGES = { day: "events", weekend: "weekend", period: "period" };

/**
 * The address of a period, read by parseRoute.
 *
 * @param {import("./dates.js").Period} period
 * @param {string} day First day, "" for today.
 * @param {number} days Length of a free period.
 * @returns {{ page: Page, hash: string }}
 */
export function periodRoute(period, day, days) {
  const length = day && period === "period" && days !== DEFAULT_DAYS ? `/${days}` : "";
  return { page: PERIOD_PAGES[period], hash: day + length };
}

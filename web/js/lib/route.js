/* openLitfass – addresses of the views
   The hash names the view, so that links can be shared. The names are part
   of the address and never translated. */

/** @typedef {"list" | "saved" | "about" | "settings" | "places" | "place" | "detail"} View */

const PERIOD = /^(tag|wochenende|woche)\/(\d{4}-\d{2}-\d{2})$/;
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
 * @returns {{ view: View, id?: string, period?: import("./dates.js").Period, day?: string }}
 *   id of the place or event; period and day for a link to a period.
 */
export function parseRoute(hash) {
  const range = PERIOD.exec(hash);
  if (range) return { view: "list", period: /** @type {import("./dates.js").Period} */ (range[1]), day: range[2] };
  if (NAMED.has(hash)) return { view: /** @type {View} */ (NAMED.get(hash)) };
  if (hash.startsWith("ort/")) return { view: "place", id: hash.slice("ort/".length) };
  return { view: "detail", id: hash };
}

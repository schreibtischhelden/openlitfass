/* openLitfass – the address bar
   Every view has a page of its own (weekend/, de/weekend/), all of them the same
   app, so the app changes the address without loading the next page. The names
   are the same in every language (addresses.go); what follows "#" is up to
   lib/route.js.

   All pages are at the same depth: a relative address fits on each of them. */
import { decodeHash, parseRoute, periodRoute } from "./lib/route.js";
import { state } from "./state.js";
import { setVersionsPage } from "./ui/language-menu.js";

/** @typedef {import("./lib/route.js").Page} Page */
/** @type {Page[]} */
const PAGES = ["events", "weekend", "period", "places", "saved", "about", "settings"];

/**
 * @param {Page} page
 * @param {string} [hash] Encoded, without "#".
 * @returns {string} Relative address.
 */
export function addressOf(page, hash = "") { return `../${page}/${hash && `#${hash}`}`; }

/** @param {string} id */
export function eventAddress(id) { return addressOf("events", encodeURIComponent(id)); }

/** @param {string} id */
export function placeAddress(id) { return addressOf("places", encodeURIComponent(id)); }

/**
 * @param {import("./lib/dates.js").Period} period
 * @param {string} day First day, "" for today.
 * @param {number} days Length of a free period.
 */
export function periodAddress(period, day, days) {
  const { page, hash } = periodRoute(period, day, days);
  return addressOf(page, hash);
}

/** @returns {string} The list of events as it was last shown. */
export function listAddress() { return periodAddress(state.period, state.anchor, state.days); }

/**
 * The page a path in this language leads to.
 *
 * @param {string} path
 * @returns {Page | undefined}
 */
function pageAt(path) {
  const own = new URL("../", location.href).pathname;
  if (!path.startsWith(own)) return undefined;
  const name = path.slice(own.length).replace(/\/(index\.html)?$/, "");
  return PAGES.find((page) => page === name);
}

const currentPage = () => pageAt(location.pathname) ?? "events";

/** @returns {string} What the address names after "#", decoded. */
export function currentHash() { return decodeHash(location.hash); }

/** @returns {ReturnType<typeof parseRoute>} What the address asks for. */
export function currentRoute() { return parseRoute(currentPage(), currentHash()); }

// The address that is shown. A changed "#" fires popstate and hashchange.
let shown = "";

/** Remembers the address as shown, and leads the language menu to the same view. */
function settle() {
  shown = location.href;
  setVersionsPage(currentPage());
}

/** @type {() => void} Shows the view for the address, set by bindAddress. */
let show = () => {};

/**
 * Goes to an address of the app, as a link does.
 *
 * @param {string} address
 */
export function open(address) {
  if (new URL(address, location.href).href !== location.href) history.pushState(null, "", address);
  settle();
  show();
}

/**
 * Changes the address without a new entry in the history, for what is already
 * shown. The query stays.
 *
 * @param {string} address
 */
export function replaceAddress(address) {
  const url = new URL(address, location.href);
  url.search = location.search;
  history.replaceState(null, "", url);
  settle();
}

/**
 * @param {string} name
 * @returns {string | null} The value of a parameter of the address, which is
 *   gone from there afterwards.
 */
export function takeParameter(name) {
  const url = new URL(location.href);
  const value = url.searchParams.get(name);
  if (value === null) return null;
  url.searchParams.delete(name);
  history.replaceState(null, "", url);
  settle();
  return value;
}

// Links to the app stay in the page. What opens a new tab or saves the link is
// left to the browser.
/** @param {MouseEvent} e */
function onClick(e) {
  if (e.defaultPrevented || e.button !== 0 || e.altKey || e.ctrlKey || e.metaKey || e.shiftKey) return;
  const link = /** @type {HTMLAnchorElement | null} */ (/** @type {Element} */ (e.target).closest("a[href]"));
  if (!link || link.target || link.hasAttribute("download")) return;
  if (link.origin !== location.origin || !pageAt(link.pathname)) return;
  e.preventDefault();
  open(link.href);
}

/**
 * Follows links, "back" and changes of the address.
 *
 * @param {() => void} route Shows the view for the address.
 */
export function bindAddress(route) {
  show = route;
  settle();
  const follow = () => {
    if (location.href === shown) return;
    settle();
    show();
  };
  window.addEventListener("popstate", follow);
  window.addEventListener("hashchange", follow);
  document.addEventListener("click", onClick);
}

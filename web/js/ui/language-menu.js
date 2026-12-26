/* openLitfass – language menu in the header (app and static pages)
   build-site writes it as a disclosure with plain links, one per language of
   the site, and leaves it out with a single language. The links work without
   this module; with it the choice is stored on the device, where it wins over
   the browser's languages (language.js, start.js), and query and hash are kept. */
import { settings } from "../device-settings.js";

/** @typedef {{ code: string, name: string, url: string, current: boolean }} LanguageVersion */

/**
 * The address of the same page in another language. Query (embed and campaign
 * parameters) and hash (what the view shows) are not translated.
 *
 * @param {string} url Address of that version, as the page names it.
 * @param {{ href: string, search: string, hash: string }} here The address of this page.
 */
export function versionAddress(url, here) {
  const target = new URL(url, here.href);
  target.search = here.search;
  target.hash = here.hash;
  return target.href;
}

const menu = () => /** @type {HTMLDetailsElement | null} */ (globalThis.document?.getElementById("languageMenu") ?? null);
const links = () => [.../** @type {NodeListOf<HTMLAnchorElement>} */ (menu()?.querySelectorAll("a[hreflang]") ?? [])];

/** @returns {LanguageVersion[]} The languages of this page, none on a site with one. */
export function languageVersions() {
  return links().map((a) => ({
    code: a.hreflang, name: a.textContent ?? "", url: a.getAttribute("href") ?? "", current: a.hasAttribute("aria-current")
  }));
}

/**
 * Leads the menu to another view, whose directory is the last part of every
 * address of the app.
 *
 * @param {string} page
 */
export function setVersionsPage(page) {
  for (const a of links()) a.href = new URL(`../${page}/`, a.href).href;
}

/**
 * Stores the choice and goes to this page in that language; nothing happens
 * for a language the site does not have.
 *
 * @param {string} code
 */
export function switchLanguage(code) {
  const version = languageVersions().find((v) => v.code === code);
  if (!version) return;
  settings.set("language", code);
  if (!version.current) location.assign(versionAddress(version.url, location));
}

// The links carry the present query and hash before they are used, also for
// "open in a new tab".
function addressLinks() {
  for (const a of links()) a.href = versionAddress(a.getAttribute("href") ?? "", location);
}

/** @param {HTMLDetailsElement} details */
function bind(details) {
  const toggle = /** @type {HTMLElement} */ (details.querySelector("summary"));
  toggle.addEventListener("click", addressLinks);
  details.addEventListener("click", (e) => {
    const link = /** @type {Element} */ (e.target).closest("a[hreflang]");
    if (!link) return;
    addressLinks();
    settings.set("language", /** @type {HTMLAnchorElement} */ (link).hreflang);
    details.open = false;
  });
  details.addEventListener("keydown", (e) => {
    if (e.key !== "Escape" || !details.open) return;
    details.open = false;
    toggle.focus();
  });
  // Tabbing out closes it. Without a new target (a click in Safari, which does
  // not focus links) it stays open, or the click would be lost.
  details.addEventListener("focusout", (e) => {
    const next = /** @type {Node | null} */ (e.relatedTarget);
    if (next && !details.contains(next)) details.open = false;
  });
  document.addEventListener("pointerdown", (e) => {
    if (!details.contains(/** @type {Node} */ (e.target))) details.open = false;
  });
}

const found = menu();
if (found) bind(found);

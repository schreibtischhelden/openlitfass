/* openLitfass – choice of the interface language
   build-site lists the versions of the page in <script id="languages">, only
   on a site with several languages. The choice is a link to the other version;
   a click also stores it on the device, so that language.js does not send the
   visitor back. */
import { settings } from "../device-settings.js";
import { html } from "../lib/html.js";

/** @typedef {{ lang: string, name: string, url: string, current?: boolean }} LanguageVersion */

/** @returns {LanguageVersion[]} This page in every language, empty with only one. */
export function languageVersions() {
  return JSON.parse(document.getElementById("languages")?.textContent || "[]");
}

/**
 * Links to the versions of this page, each named in its own language.
 *
 * @param {string} className
 * @returns {import("../lib/html.js").Html[]}
 */
export function languageLinks(className) {
  return languageVersions().map(({ lang, name, url, current }) =>
    html`<a class="${className}${current ? " is-active" : ""}" href="${url}" hreflang="${lang}" lang="${lang}" data-language="${lang}"${
      current ? html` aria-current="true"` : ""}>${name}</a>`);
}

/**
 * Address of another version, showing the same view and the same filters.
 *
 * @param {string} url Address of the version.
 * @param {{ search: string, hash: string }} here
 * @returns {string}
 */
export function sameView(url, { search, hash }) {
  const target = new URL(url);
  target.search = search;
  target.hash = hash;
  return target.href;
}

/**
 * Binds all language links of the page, also those drawn later.
 *
 * @param {() => void} onStay Called after a click on the language of the page.
 */
export function bindLanguageLinks(onStay) {
  document.addEventListener("click", (e) => {
    const link = /** @type {HTMLAnchorElement | null} */ (/** @type {Element} */ (e.target).closest("a[data-language]"));
    if (!link) return;
    settings.set("language", /** @type {string} */ (link.dataset.language));
    if (link.hasAttribute("aria-current")) {
      e.preventDefault();
      onStay();
    } else {
      link.href = sameView(link.href, location);
    }
  });
}

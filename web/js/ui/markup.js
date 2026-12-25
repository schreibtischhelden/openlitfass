/* openLitfass – small pieces of markup used in several places
   Parameters called "content" take markup or text; text is escaped. */
import { t } from "../i18n.js";
import { svg } from "../icons.js";
import { html, isExternal, safeUrl } from "../lib/html.js";
import { mountImages } from "./image.js";
import { contentTag, extLink } from "./links.js";
import { mountMaps } from "./map.js";

export { extLink };

const classAttr = (/** @type {string | undefined} */ className) => (className ? html` class="${className}"` : "");

const baseOf = (/** @type {string} */ tag) => tag.toLowerCase().split("-")[0];

/**
 * Marks an element whose text is content with its language, on a page in
 * another one (WCAG 3.1.2).
 *
 * @param {string} [language] See languageOf; without it that of the content of
 *   the instance.
 * @returns {import("../lib/html.js").Html | ""} The attribute, "" when the
 *   page is in the same language.
 */
export function contentLang(language = contentTag()) {
  if (!language || baseOf(language) === baseOf(document.documentElement.lang)) return "";
  return html` lang="${language}"`;
}

/**
 * The same for content that shares its element with texts of the
 * page.
 *
 * @template {string | import("../lib/html.js").Html | undefined} T
 * @param {T} content
 * @param {string} [language]
 * @returns {T | import("../lib/html.js").Html}
 */
export function inContent(content, language) {
  const lang = contentLang(language);
  return lang && content ? html`<span${lang}>${content}</span>` : content;
}

/**
 * Link for an address in a text, see linkify.
 *
 * @param {string} [language] That of the text.
 * @returns {(url: string) => import("../lib/html.js").Html}
 */
export function textLink(language) {
  const isMarked = Boolean(contentLang(language));
  return (url) => extLink(url, url, undefined, isMarked);
}

/**
 * Link from the configuration: marked as external when it leaves the site.
 *
 * @param {string} url
 * @param {import("../lib/html.js").Html | string} content
 * @param {string} [className]
 * @returns {import("../lib/html.js").Html}
 */
export function siteLink(url, content, className) {
  if (isExternal(url, location.href)) return extLink(url, content, className);
  return html`<a${classAttr(className)} href="${safeUrl(url)}">${content}</a>`;
}

/**
 * One line of the facts of an event or a place.
 *
 * @param {string[]} paths Icon.
 * @param {import("../lib/html.js").Html | string | (import("../lib/html.js").Html | string)[]} content
 * @returns {import("../lib/html.js").Html}
 */
export function fact(paths, content) { return html`<li>${svg(paths)}<div>${content}</div></li>`; }

/**
 * One labelled line of a list of facts (<dl class="fact-list">). The icon is
 * decoration, the label carries the meaning.
 *
 * @param {string[]} paths Icon.
 * @param {string} label
 * @param {import("../lib/html.js").Html | string | (import("../lib/html.js").Html | string)[]} content
 * @returns {import("../lib/html.js").Html}
 */
export function labelledFact(paths, label, content) {
  return html`<div><dt>${svg(paths)}${label}</dt><dd>${content}</dd></div>`;
}

/**
 * @param {string} kind The value goes into data-<kind>.
 * @param {string} value
 * @param {string} label
 * @param {string[]} paths Icon.
 * @param {string} [className]
 * @returns {import("../lib/html.js").Html}
 */
export function filterChip(kind, value, label, paths, className = "chip") {
  const isContent = value && (kind === "category" || kind === "place-type");
  return html`<button type="button" class="${className}" data-${kind}="${value}" aria-pressed="false">${
    svg(paths)}<span${isContent ? contentLang() : ""}>${label}</span></button>`;
}

/**
 * @param {HTMLElement} button
 * @param {boolean} on
 */
export function setPressed(button, on) {
  button.classList.toggle("is-active", on);
  button.setAttribute("aria-pressed", String(on));
}

/**
 * Placeholder of a map, filled by mountExternal.
 *
 * @param {number} lat
 * @param {number} lon
 * @param {string | undefined} label
 * @returns {import("../lib/html.js").Html | ""} "" without coordinates (0/0 counts as none).
 */
export function mapSnippet(lat, lon, label) {
  if (!Number.isFinite(lat) || !Number.isFinite(lon) || (!lat && !lon)) return "";
  return html`<div class="map-snippet" data-lat="${lat}" data-lon="${lon}" data-label="${label || ""}" hidden></div>`;
}

/**
 * Placeholder of the image of an event, filled by mountExternal.
 *
 * @param {{ image?: string, title: string }} ev
 * @returns {import("../lib/html.js").Html | ""}
 */
export function eventImage(ev) {
  if (!ev.image || !/^https:\/\//i.test(ev.image)) return "";
  return html`<figure class="event-image" data-src="${ev.image}" data-alt="${t("image.alt", { title: ev.title })}" hidden></figure>`;
}

/**
 * Fills the placeholders of maps and images below root.
 *
 * @param {ParentNode} root
 */
export function mountExternal(root) {
  mountMaps(root);
  mountImages(root);
}

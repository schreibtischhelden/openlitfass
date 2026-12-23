/* openLitfass – small pieces of markup used in several places
   Parameters called "content" are inserted as they are; everything else is
   escaped here. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html, isExternal, safeUrl, trustedHtml } from "../lib/html.js";
import { mountImages } from "./image.js";
import { mountMaps } from "./map.js";

const classAttr = (className) => (className ? html` class="${className}"` : "");

// Views not moved to the html tag yet still pass strings of markup (#315).
const markup = (content) => trustedHtml(String(content));

/**
 * @param {string[]} paths
 * @returns {import("../lib/html.js").Html}
 */
export const icon = (paths) => trustedHtml(svg(paths));

/**
 * Link to another site: opens a new tab and says so, visibly and for screen
 * readers.
 *
 * @param {string} url
 * @param {import("../lib/html.js").Html | string} content
 * @param {string} [className]
 * @returns {import("../lib/html.js").Html}
 */
export function extLink(url, content, className) {
  return html`<a${classAttr(className)} href="${safeUrl(url)}" target="_blank" rel="noopener">${
    markup(content)}<span class="ext-icon">${icon(ICON.external)}</span><span class="sr-only"> ${t("common.newTab")}</span></a>`;
}

/**
 * Link for an address in a text, see linkify.
 *
 * @param {string} url
 * @returns {import("../lib/html.js").Html}
 */
export function textLink(url) { return extLink(url, html`${url}`); }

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
  return html`<a${classAttr(className)} href="${safeUrl(url)}">${markup(content)}</a>`;
}

/**
 * One line of the facts of an event or a place.
 *
 * @param {string[]} paths Icon.
 * @param {import("../lib/html.js").Html | string} content
 * @returns {import("../lib/html.js").Html}
 */
export function fact(paths, content) { return html`<li>${icon(paths)}<div>${markup(content)}</div></li>`; }

/**
 * @param {string} kind The value goes into data-<kind>.
 * @param {string} value
 * @param {string} label
 * @param {string[]} paths Icon.
 * @param {string} [className]
 * @returns {import("../lib/html.js").Html}
 */
export function filterChip(kind, value, label, paths, className = "chip") {
  return html`<button type="button" class="${className}" data-${kind}="${value}" aria-pressed="false">${
    icon(paths)}<span>${label}</span></button>`;
}

/**
 * "zurücksetzen" of a filter group, hidden until something is chosen.
 *
 * @param {string} group See clearGroup in filters.js.
 * @returns {import("../lib/html.js").Html}
 */
export function resetLink(group) {
  return html`<button type="button" class="link-btn" data-clear="${group}" hidden>${t("common.reset")}</button>`;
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
 * @param {string} label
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

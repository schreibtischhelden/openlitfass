/* openLitfass – small pieces of markup used in several places
   Parameters called "html" are inserted as they are; everything else is
   escaped here. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { escapeHtml, isExternal, safeUrl } from "../lib/html.js";
import { mountImages } from "./image.js";
import { mountMaps } from "./map.js";

const classAttr = (/** @type {string | undefined} */ className) => (className ? ` class="${className}"` : "");

/**
 * Link to another site: opens a new tab and says so, visibly and for screen
 * readers.
 *
 * @param {string} url
 * @param {string} html
 * @param {string} [className]
 * @returns {string}
 */
export function extLink(url, html, className) {
  return `<a${classAttr(className)} href="${escapeHtml(safeUrl(url))}" target="_blank" rel="noopener">` +
    `${html}<span class="ext-icon">${svg(ICON.external)}</span><span class="sr-only"> ${t("common.newTab")}</span></a>`;
}

/**
 * Link for an address in a text, see linkify.
 *
 * @param {string} url
 * @returns {string}
 */
export function textLink(url) { return extLink(url, escapeHtml(url)); }

/**
 * Link from the configuration: marked as external when it leaves the site.
 *
 * @param {string} url
 * @param {string} html
 * @param {string} [className]
 * @returns {string}
 */
export function siteLink(url, html, className) {
  if (isExternal(url, location.href)) return extLink(url, html, className);
  return `<a${classAttr(className)} href="${escapeHtml(safeUrl(url))}">${html}</a>`;
}

/**
 * One line of the facts of an event or a place.
 *
 * @param {string[]} icon
 * @param {string} html
 * @returns {string}
 */
export function fact(icon, html) { return `<li>${svg(icon)}<div>${html}</div></li>`; }

/**
 * @param {string} kind The value goes into data-<kind>.
 * @param {string} value
 * @param {string} label
 * @param {string[]} icon
 * @param {string} [className]
 * @returns {string}
 */
export function filterChip(kind, value, label, icon, className = "chip") {
  return `<button type="button" class="${className}" data-${kind}="${escapeHtml(value)}" aria-pressed="false">` +
    `${svg(icon)}<span>${escapeHtml(label)}</span></button>`;
}

/**
 * "zurücksetzen" of a filter group, hidden until something is chosen.
 *
 * @param {string} group See clearGroup in filters.js.
 * @returns {string}
 */
export function resetLink(group) {
  return `<button type="button" class="link-btn" data-clear="${group}" hidden>${escapeHtml(t("common.reset"))}</button>`;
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
 * @returns {string} "" without coordinates (0/0 counts as none).
 */
export function mapSnippet(lat, lon, label) {
  if (!Number.isFinite(lat) || !Number.isFinite(lon) || (!lat && !lon)) return "";
  return `<div class="map-snippet" data-lat="${lat}" data-lon="${lon}" data-label="${escapeHtml(label || "")}" hidden></div>`;
}

/**
 * Placeholder of the image of an event, filled by mountExternal.
 *
 * @param {{ image?: string, title: string }} ev
 * @returns {string}
 */
export function eventImage(ev) {
  if (!ev.image || !/^https:\/\//i.test(ev.image)) return "";
  return `<figure class="event-image" data-src="${escapeHtml(ev.image)}" data-alt="${escapeHtml(t("image.alt", { title: ev.title }))}" hidden></figure>`;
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

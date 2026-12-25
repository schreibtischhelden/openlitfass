/* openLitfass – links to other sites */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html, safeUrl } from "../lib/html.js";

/**
 * build-site sets data-content-lang on the pages of another interface language
 * than that of the content.
 *
 * @returns {string | undefined} The language of the content on such a page.
 */
export const contentTag = () => globalThis.document?.documentElement?.dataset.contentLang;

const pageLang = (/** @type {boolean} */ isMarked) => (isMarked ? html` lang="${document.documentElement.lang}"` : "");

/**
 * Link to another site: opens a new tab and says so, visibly and for screen
 * readers.
 *
 * @param {string} url
 * @param {import("../lib/html.js").Html | string} content
 * @param {string} [className]
 * @param {boolean} [isMarked] The link is or may be inside text marked with
 *   another language than that of the page.
 * @returns {import("../lib/html.js").Html}
 */
export function extLink(url, content, className, isMarked = Boolean(contentTag())) {
  return html`<a${className ? html` class="${className}"` : ""} href="${safeUrl(url)}" target="_blank" rel="noopener">${
    content}<span class="ext-icon">${svg(ICON.external)}</span><span class="sr-only"${pageLang(isMarked)}> ${t("common.newTab")}</span></a>`;
}

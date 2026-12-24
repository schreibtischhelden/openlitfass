/* openLitfass – links to other sites */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html, safeUrl } from "../lib/html.js";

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
  return html`<a${className ? html` class="${className}"` : ""} href="${safeUrl(url)}" target="_blank" rel="noopener">${
    content}<span class="ext-icon">${svg(ICON.external)}</span><span class="sr-only"> ${t("common.newTab")}</span></a>`;
}

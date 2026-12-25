/* openLitfass – the one message for a view without content
   What is the case, what helps, and one action: nothing found, nothing saved,
   not loaded, unknown address. templates/404.html, list.html and embed.html
   write the same markup; the styles are in style.css (.empty-state). */
import { html, setHtml } from "../lib/html.js";

/** @typedef {import("../lib/html.js").Html} Html */

/**
 * One of: href, a link; isReload, loads the page again; id, a button that the
 * view binds.
 *
 * @typedef {{ label: string, href?: string, id?: string, isReload?: boolean }} Action
 */

/** @typedef {{ title: Html | string, hint?: string, action?: Action }} Message */

/** @param {Action} action */
function actionHtml({ label, href, id, isReload }) {
  if (href !== undefined) return html`<a class="btn" href="${href}">${label}</a>`;
  if (isReload) return html`<button type="button" class="btn" data-reload>${label}</button>`;
  return html`<button type="button" class="btn" id="${id}">${label}</button>`;
}

/**
 * The content of an element with the class "empty-state".
 *
 * @param {Message} message
 * @param {{ isPage?: boolean }} [options] isPage: the title is the heading of the page.
 * @returns {Html}
 */
export function messageHtml({ title, hint, action }, { isPage = false } = {}) {
  return html`${isPage ? html`<h1 class="empty-state__title">${title}</h1>` : html`<p class="empty-state__title">${title}</p>`}${
    hint ? html`<p class="empty-state__hint">${hint}</p>` : ""}${action ? actionHtml(action) : ""}`;
}

/**
 * Says that the events are an older copy, for as long as the page is open.
 *
 * @param {HTMLElement} box A live region that has been empty.
 * @param {string} text
 * @param {string} retry Label of the button.
 */
export function showNotice(box, text, retry) {
  setHtml(box, html`<p>${text}</p>${actionHtml({ label: retry, isReload: true })}`);
}

/** Binds "try again" for the whole page, also when the app itself could not start. */
export function bindReload() {
  document.addEventListener("click", (e) => {
    if (/** @type {Element} */ (e.target).closest("[data-reload]")) location.reload();
  });
}

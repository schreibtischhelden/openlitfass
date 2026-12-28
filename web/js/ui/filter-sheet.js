/* openLitfass – where the filter panel is
   In the sidebar next to the list from 64rem on, in narrower windows in a
   sheet at the bottom that the filter button opens, and so in a week, which
   needs the width of the sidebar for its columns. There is one panel; it
   moves, so its state and its events stay. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html, setHtml } from "../lib/html.js";
import { el } from "../state.js";
import { moveLostFocus } from "./focus.js";

const sidebarFits = window.matchMedia("(width >= 64rem)");
let isFolded = false;
const hasSidebar = () => sidebarFits.matches && !isFolded;

function sheetHtml() {
  const close = t("common.close");
  return html`<div class="filter-head"><h2 id="filterSheetHead">${t("filter.label")}</h2>
      <button type="button" class="icon-btn" data-close aria-label="${close}" title="${close}">${svg(ICON.clear)}</button></div>
    <div class="filter-sheet__body"></div>
    <div class="filter-sheet__actions">
      <button type="button" class="btn" data-clear="panel" hidden>${t("common.reset")}</button>
      <button type="button" class="btn btn--primary" data-show></button></div>
    <p class="sr-only" role="status"></p>`;
}

// Does nothing when the panel is there already: the change event of the media
// query can come after a click that has already seen the new width.
function placePanel() {
  const place = hasSidebar() ? el.filterSidebar : /** @type {Element} */ (el.filterSheet.querySelector(".filter-sheet__body"));
  if (el.filterPanel.parentElement === place) return;
  closeFilterSheet();
  moveLostFocus(() => place.append(el.filterPanel), () => (hasSidebar() ? el.filterPanel.querySelector("button") : el.filterToggle));
}

/** Builds the sheet and the head of the sidebar, and puts the panel in its place. */
export function buildFilterSheet() {
  const sheet = document.createElement("dialog");
  sheet.className = "filter-sheet";
  sheet.setAttribute("aria-labelledby", "filterSheetHead");
  setHtml(sheet, sheetHtml());
  document.body.append(sheet);
  el.filterSheet = sheet;

  const head = document.createElement("div");
  head.className = "filter-head";
  setHtml(head, html`<h2>${t("filter.label")}</h2>
    <span class="filter-head__count" hidden></span>
    <button type="button" class="link-btn" data-clear="panel" hidden>${t("common.reset")}</button>`);
  el.filterSidebar.prepend(head);

  placePanel();
  sidebarFits.addEventListener("change", placePanel);
}

/**
 * Folds the sidebar to the filter button, or brings it back.
 *
 * @param {boolean} folded
 */
export function foldSidebar(folded) {
  if (folded === isFolded) return;
  isFolded = folded;
  document.body.classList.toggle("has-folded-filters", folded);
  placePanel();
}

/** Opens the sheet; the browser keeps the focus in it and closes it on Escape. */
export function openFilterSheet() {
  placePanel();
  // The button can still have the focus and take a key in a window that has
  // just become wide.
  if (hasSidebar()) return;
  // Safari does not focus a button on a click, and the focus returns to where it was.
  el.filterToggle.focus();
  el.filterSheet.showModal();
}

export function closeFilterSheet() { el.filterSheet.close(); }

/**
 * Shows the number of events on the button of the sheet that leads to them and,
 * while a filter or a search narrows the list, at the head of the sidebar.
 *
 * @param {number} count Events in the list.
 * @param {boolean} isNarrowed
 */
export function showCount(count, isNarrowed) {
  const inHead = /** @type {HTMLElement} */ (el.filterSidebar.querySelector(".filter-head__count"));
  inHead.textContent = t("list.eventCount", { count });
  inHead.hidden = !isNarrowed;
  /** @type {Element} */ (el.filterSheet.querySelector("[data-show]")).textContent = t("filter.show", { count });
  // The status of the list cannot be heard while the sheet is open.
  const status = /** @type {Element} */ (el.filterSheet.querySelector('[role="status"]'));
  const text = t("list.eventCount", { count });
  if (status.textContent !== text) status.textContent = text;
}

/** @param {boolean} canReset Is anything chosen in the panel? */
export function syncReset(canReset) {
  for (const parent of [el.filterSheet, el.filterSidebar]) {
    /** @type {HTMLElement} */ (parent.querySelector('[data-clear="panel"]')).hidden = !canReset;
  }
}

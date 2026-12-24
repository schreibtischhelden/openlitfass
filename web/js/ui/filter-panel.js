/* openLitfass – panel with the filters
   Period, "In der Nähe" (near.js), categories and attributes as chips. Where
   the panel is, in the sheet or in the sidebar, is up to filter-sheet.js. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { frequentCategories } from "../lib/filter.js";
import { appendHtml, fillHtml, html, setHtml } from "../lib/html.js";
import { $, el, state, todayISO } from "../state.js";
import { syncActiveFilters } from "./active-filters.js";
import { ATTRS } from "./cards.js";
import { filterChip, inContent, setPressed } from "./markup.js";
import { syncNearMenu } from "./near.js";
import { syncToolbar } from "./toolbar.js";

// The arrows of the toolbar move by exactly one of these.
const PERIODS = [
  { key: "tag", label: t("period.day"), icon: ICON.periodDay },
  { key: "wochenende", label: t("period.weekend"), icon: ICON.periodWeekend },
  { key: "woche", label: t("period.week"), icon: ICON.periodWeek }
];

// Main categories in sight; the ones with the fewest events are behind "Mehr".
const MAX_CATEGORIES = 6;

// Members of a group (categories.json "group") unfold below it. The group
// chooses all of them, a member narrows the group down.
/** @param {Category} category */
function categoryHtml({ name, icon }) {
  const chip = filterChip("category", name, name, icon);
  const members = state.groupMembers.get(name);
  if (!members?.length) return chip;
  const id = `fpGroup${state.categories.findIndex((c) => c.name === name)}`;
  const label = t("filter.subcategories", { name });
  return html`<span class="chip-split">${chip}<button type="button" class="chip fp-unfold" aria-expanded="false" aria-controls="${id}" aria-label="${label}" title="${label}">${svg(ICON.unfold)}</button></span>
    <div class="fp-fold fp-fold--sub" id="${id}" role="group" aria-labelledby="${id}Head" hidden>
      <p class="fp-fold__head" id="${id}Head">${fillHtml(t("filter.subcategories"), { name: inContent(name) })}</p>
      ${members.map((m) => filterChip("category", m.name, m.name, m.icon))}</div>`;
}

function categoriesHtml() {
  const mainOf = (/** @type {string} */ name) => {
    const group = state.categoryGroup.get(name);
    return group && state.categoryIcons.has(group) ? group : name;
  };
  const main = state.categories.filter((c) => mainOf(c.name) === c.name);
  const today = todayISO();
  const used = state.events.filter((ev) => ev.date >= today).map((ev) => mainOf(ev.category));
  const frequent = frequentCategories(main.map((c) => c.name), used, MAX_CATEGORIES);
  const rare = main.filter((c) => !frequent.has(c.name));
  return html`${main.filter((c) => frequent.has(c.name)).map(categoryHtml)}${rare.length ? html`
    <button type="button" class="chip fp-unfold" aria-expanded="false" aria-controls="fpRare">${t("filter.more")}${svg(ICON.unfold)}</button>
    <div class="fp-fold" id="fpRare" hidden>${rare.map(categoryHtml)}</div>` : ""}`;
}

function searchClearButton() {
  const label = t("search.clear");
  return html`<button type="button" class="icon-btn search-clear" data-clear="search" hidden aria-label="${label}" title="${label}">${svg(ICON.clear)}</button>`;
}

/** Builds the panel and the button that empties the search. */
export function buildFilterPanel() {
  setHtml($("periodMenu"), html`${PERIODS.map((p) => filterChip("period", p.key, p.label, p.icon))}`);
  setHtml(el.categoryMenu, categoriesHtml());
  /** @type {HTMLElement} */ (el.categoryMenu.closest(".fp-group")).hidden = state.categories.length === 0;
  setHtml(el.quickFilters, html`${ATTRS.map((a) => filterChip("attr", a.key, a.label, a.icon))}`);
  el.filterPanel.hidden = false;
  appendHtml(el.searchBar, searchClearButton());
  el.searchClear = /** @type {HTMLElement} */ (el.searchBar.querySelector("[data-clear]"));
}

/**
 * Shows or hides what a button with aria-expanded controls.
 *
 * @param {Element} button
 * @param {boolean} [open] Without it the part switches.
 */
export function unfold(button, open = button.getAttribute("aria-expanded") !== "true") {
  button.setAttribute("aria-expanded", String(open));
  $(/** @type {string} */ (button.getAttribute("aria-controls"))).hidden = !open;
}

// A chosen category must be in sight, wherever it was chosen.
/** @param {HTMLElement} chip */
function reveal(chip) {
  for (let fold = chip.closest(".fp-fold"); fold; fold = fold.parentElement?.closest(".fp-fold") ?? null) {
    unfold(/** @type {Element} */ (el.categoryMenu.querySelector(`[aria-controls="${fold.id}"]`)), true);
  }
}

/** Shows the chosen filters on the chips, above the list and in the toolbar. */
export function syncFilters() {
  for (const chip of /** @type {NodeListOf<HTMLElement>} */ (el.categoryMenu.querySelectorAll("[data-category]"))) {
    const name = /** @type {string} */ (chip.dataset.category);
    const isOn = state.categoriesOn.has(name);
    const isImplied = !isOn && state.categoriesOn.has(/** @type {string} */ (state.categoryGroup.get(name)));
    setPressed(chip, isOn || isImplied);
    chip.classList.toggle("is-implied", isImplied);
    if (isOn) reveal(chip);
  }
  for (const chip of /** @type {NodeListOf<HTMLElement>} */ (el.quickFilters.querySelectorAll("[data-attr]"))) {
    setPressed(chip, state.attrsOn.has(/** @type {import("../lib/filter.js").Attribute} */ (chip.dataset.attr)));
  }
  el.searchClear.hidden = !state.search;
  syncNearMenu();
  syncActiveFilters();
  syncToolbar();
}

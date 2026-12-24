/* openLitfass – panel with the filters
   Period, "In der Nähe" (near.js), categories and attributes as chips. Each
   group has its own "zurücksetzen". */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { appendHtml, html, setHtml } from "../lib/html.js";
import { $, el, state } from "../state.js";
import { ATTRS } from "./cards.js";
import { measureSticky } from "./layout.js";
import { contentLang, filterChip, resetLink, setPressed } from "./markup.js";
import { syncNearMenu } from "./near.js";
import { syncActiveFilters, syncToolbar } from "./toolbar.js";

// The arrows of the toolbar move by exactly one of these.
const PERIODS = [
  { key: "tag", label: t("period.day"), icon: ICON.periodDay },
  { key: "wochenende", label: t("period.weekend"), icon: ICON.periodWeekend },
  { key: "woche", label: t("period.week"), icon: ICON.periodWeek }
];

// Members of a group (categories.json "group") share a frame with it. The
// group chooses all of them, a member narrows the group down.
/** @param {Category} category */
function categoryHtml(category) {
  const chip = filterChip("category", category.name, category.name, category.icon);
  const members = state.groupMembers.get(category.name);
  if (!members?.length) return chip;
  const memberChips = members.map((m) => filterChip("category", m.name, m.name, m.icon, "chip chip--sub"));
  return html`<span class="chip-group" role="group" aria-label="${category.name}"${contentLang()}>${chip}${memberChips}</span>`;
}

function searchClearButton() {
  const label = t("search.clear");
  return html`<button type="button" class="icon-btn search-clear" data-clear="search" hidden aria-label="${label}" title="${label}">${svg(ICON.clear)}</button>`;
}

/** Builds the panel and the button that empties the search. */
export function buildFilterPanel() {
  setHtml($("periodMenu"), html`${PERIODS.map((p) => filterChip("period", p.key, p.label, p.icon))}`);
  const topLevel = state.categories.filter((c) => !c.group || !state.categoryIcons.has(c.group));
  setHtml(el.categoryMenu, html`${topLevel.map(categoryHtml)}`);
  setHtml($("catClearSlot"), resetLink("categories"));
  /** @type {HTMLElement} */ (el.categoryMenu.closest(".fp-group")).hidden = state.categories.length === 0;
  setHtml(el.quickFilters, html`${ATTRS.map((a) => filterChip("attr", a.key, a.label, a.icon))}`);
  setHtml($("attrClearSlot"), resetLink("quick"));
  appendHtml(el.searchBar, searchClearButton());
  el.searchClear = /** @type {HTMLElement} */ (el.searchBar.querySelector("[data-clear]"));
}

/** Shows the chosen filters on the chips and in the toolbar. */
export function syncFilters() {
  for (const chip of /** @type {NodeListOf<HTMLElement>} */ (el.categoryMenu.querySelectorAll("[data-category]"))) {
    const name = /** @type {string} */ (chip.dataset.category);
    const isOn = state.categoriesOn.has(name);
    const isImplied = !isOn && state.categoriesOn.has(/** @type {string} */ (state.categoryGroup.get(name)));
    setPressed(chip, isOn || isImplied);
    chip.classList.toggle("is-implied", isImplied);
  }
  for (const chip of /** @type {NodeListOf<HTMLElement>} */ (el.quickFilters.querySelectorAll("[data-attr]"))) {
    setPressed(chip, state.attrsOn.has(/** @type {import("../lib/filter.js").Attribute} */ (chip.dataset.attr)));
  }
  /** @type {HTMLElement} */ ($("catClearSlot").querySelector("[data-clear]")).hidden = state.categoriesOn.size === 0;
  /** @type {HTMLElement} */ ($("attrClearSlot").querySelector("[data-clear]")).hidden = state.attrsOn.size === 0;
  el.searchClear.hidden = !el.searchInput.value.trim();
  syncNearMenu();
  syncActiveFilters();
  syncToolbar();
}

/** @param {boolean} [open] Without it the panel switches. */
export function toggleFilterPanel(open = /** @type {boolean} */ (el.filterPanel.hidden)) {
  el.filterPanel.hidden = !open;
  el.filterToggle.setAttribute("aria-expanded", String(open));
  el.filterToggle.classList.toggle("is-active", open);
  measureSticky();
}

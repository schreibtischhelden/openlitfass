/* openLitfass – panel with the filters
   Period, "In der Nähe" (near.js), categories and attributes as chips. Each
   group has its own "zurücksetzen". */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { escapeHtml } from "../lib/html.js";
import { $, el, state } from "../state.js";
import { ATTRS } from "./cards.js";
import { measureSticky } from "./layout.js";
import { filterChip, resetLink, setPressed } from "./markup.js";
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
  return `<span class="chip-group" role="group" aria-label="${escapeHtml(category.name)}">${chip}` +
    `${members.map((m) => filterChip("category", m.name, m.name, m.icon, "chip chip--sub")).join("")}</span>`;
}

function searchClearButton() {
  const label = escapeHtml(t("search.clear"));
  return `<button type="button" class="icon-btn search-clear" data-clear="search" hidden aria-label="${label}" title="${label}">${svg(ICON.clear)}</button>`;
}

/** Builds the panel and the button that empties the search. */
export function buildFilterPanel() {
  $("periodMenu").innerHTML = PERIODS.map((p) => filterChip("period", p.key, p.label, p.icon)).join("");
  el.categoryMenu.innerHTML = state.categories
    .filter((c) => !c.group || !state.categoryIcons.has(c.group))
    .map(categoryHtml).join("");
  $("catClearSlot").innerHTML = resetLink("categories");
  /** @type {HTMLElement} */ (el.categoryMenu.closest(".fp-group")).hidden = state.categories.length === 0;
  el.quickFilters.innerHTML = ATTRS.map((a) => filterChip("attr", a.key, a.label, a.icon)).join("");
  $("attrClearSlot").innerHTML = resetLink("quick");
  el.searchBar.insertAdjacentHTML("beforeend", searchClearButton());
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
  el.searchClear.hidden = !state.search;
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

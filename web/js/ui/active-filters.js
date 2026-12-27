/* openLitfass – the chosen filters above the list
   One chip each; a tap removes the filter (filters.js). */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html, setHtml } from "../lib/html.js";
import { el, state } from "../state.js";
import { ATTRS } from "./cards.js";
import { syncReset } from "./filter-sheet.js";
import { inContent } from "./markup.js";

/** @type {Record<import("../lib/dates.js").DateName, () => string>} */
export const DATE_LABELS = {
  today: () => t("date.today"), tomorrow: () => t("date.tomorrow"), weekend: () => t("period.weekend"), week: () => t("filter.week")
};

/**
 * @param {import("../lib/html.js").Html | string} attribute
 * @param {string} label
 * @param {string[]} icon
 * @param {import("../lib/html.js").Html | string} [content] The label as markup.
 */
function removeChip(attribute, label, icon, content = label) {
  const text = `${label} – ${t("common.remove")}`;
  return html`<button type="button" class="chip chip--remove" ${attribute} title="${text}" aria-label="${text}">${
    svg(icon)}<span>${content}</span>${svg(ICON.clear)}</button>`;
}

/**
 * @param {Set<string>} categories
 * @param {Set<import("../lib/filter.js").Attribute>} attributes
 * @param {number} radius
 */
function filterChips(categories, attributes, radius) {
  const items = [...categories].map((name) =>
    removeChip(html`data-remove-category="${name}"`, name, state.categoryIcons.get(name) || ICON.fallback, inContent(name)));
  if (radius) items.push(removeChip("data-remove-near", t("near.radiusLong", { km: radius }), ICON.near));
  for (const a of ATTRS) if (attributes.has(a.key)) items.push(removeChip(html`data-remove-attr="${a.key}"`, a.label, a.icon));
  return items;
}

/** The chips of the saved events: what a command chose for them. */
function savedChips() {
  const { categoriesOn, attrsOn, radius, date } = state.savedBy;
  const items = filterChips(categoriesOn, attrsOn, state.near.origin ? radius : 0);
  if (date) items.push(removeChip("data-remove-date", DATE_LABELS[date](), ICON.calendar));
  return items;
}

/** Draws the chips and the number at the filter button. */
export function syncActiveFilters() {
  const { near } = state;
  const items = filterChips(state.categoriesOn, state.attrsOn, near.radius);
  if (near.sort) items.push(removeChip("data-remove-near-sort", t("near.sortLong"), ICON.sort));
  const place = state.placeById.get(state.placeFilter);
  if (place) items.push(removeChip("data-remove-place", place.name, ICON.pin, inContent(place.name)));
  setHtml(el.activeFilters, html`${state.view === "saved" ? savedChips() : items}`);
  el.filterCount.hidden = items.length === 0;
  el.filterCount.textContent = String(items.length);
  el.filterToggle.classList.toggle("has-filters", items.length > 0);
  // Without a chosen distance the page may still know the position.
  syncReset(items.length > 0 || Boolean(near.origin));
}

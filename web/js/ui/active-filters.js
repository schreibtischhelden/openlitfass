/* openLitfass – the chosen filters above the list
   One chip each; a tap removes the filter (filters.js). */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { html, setHtml } from "../lib/html.js";
import { el, state } from "../state.js";
import { ATTRS } from "./cards.js";
import { syncReset } from "./filter-sheet.js";
import { inContent } from "./markup.js";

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

/** Draws the chips and the number at the filter button. */
export function syncActiveFilters() {
  const { near } = state;
  const items = [...state.categoriesOn].map((name) =>
    removeChip(html`data-remove-category="${name}"`, name, state.categoryIcons.get(name) || ICON.fallback, inContent(name)));
  if (near.radius) items.push(removeChip("data-remove-near", t("near.radiusLong", { km: near.radius }), ICON.near));
  if (near.sort) items.push(removeChip("data-remove-near-sort", t("near.sortLong"), ICON.sort));
  for (const a of ATTRS) if (state.attrsOn.has(a.key)) items.push(removeChip(html`data-remove-attr="${a.key}"`, a.label, a.icon));
  setHtml(el.activeFilters, html`${items}`);
  el.filterCount.hidden = items.length === 0;
  el.filterCount.textContent = String(items.length);
  el.filterToggle.classList.toggle("has-filters", items.length > 0);
  // Without a chosen distance the page may still know the position.
  syncReset(items.length > 0 || Boolean(near.origin));
}

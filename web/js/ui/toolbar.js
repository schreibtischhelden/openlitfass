/* openLitfass – toolbar of the list
   [‹] [today] [date] [›] … [chosen filters] [filter button]. The period (Tag,
   Wochenende, 7 Tage) is in the panel below, see filter-panel.js. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { rangeText } from "../lib/format.js";
import { html, setHtml } from "../lib/html.js";
import { $, currentRange, el, state, todayISO } from "../state.js";
import { ATTRS } from "./cards.js";
import { setPressed } from "./markup.js";

// Button with an icon: the label is its name and its tooltip.
/**
 * @param {string} className
 * @param {string | import("../lib/html.js").Html} attributes
 * @param {string} label
 * @param {import("../lib/html.js").Html} content
 */
function iconButton(className, attributes, label, content) {
  return html`<button type="button" class="${className}" ${attributes} aria-label="${label}" title="${label}">${content}</button>`;
}

/** Builds the toolbar. The date opens the date picker of the browser. */
export function buildToolbar() {
  setHtml(el.dateNav, html`
    ${iconButton("date-step", html`data-step="-1"`, t("period.earlier"), svg(ICON.back))}
    ${iconButton("date-step", "data-today", t("period.backToToday"), svg(ICON.calendarToday))}
    <label class="date-label" title="${t("period.pickDate")}"><span class="date-label__text" id="dateText"></span>${svg(ICON.calendar)}
      <input type="date" class="date-input" id="dateInput" aria-label="${t("period.pickDate")}"></label>
    ${iconButton("date-step", html`data-step="1"`, t("period.later"), svg(ICON.forward))}
    <span class="active-filters" id="activeFilters" role="group" aria-label="${t("filter.active")}"></span>
    ${iconButton("filter-toggle", html`id="filterToggle" aria-expanded="false" aria-controls="filterPanel"`, t("filter.label"),
      html`${svg(ICON.filter)}<span class="badge" id="filterCount" hidden></span>`)}`);
  for (const id of ["dateText", "dateInput", "activeFilters", "filterToggle", "filterCount"]) {
    /** @type {Record<string, HTMLElement>} */ (/** @type {unknown} */ (el))[id] = $(id);
  }
}

/** Shows the chosen period; with a search the list covers all days. */
export function syncToolbar() {
  if (!el.dateText) return;
  const today = todayISO();
  const range = currentRange();
  const isSearching = Boolean(state.search);
  el.dateText.textContent = isSearching ? t("period.allDates") : rangeText(state.period, range);
  el.dateInput.min = today;
  el.dateInput.value = range.from;
  el.dateNav.classList.toggle("is-searching", isSearching);
  const isFirst = isSearching || range.from <= today;
  const dateButton = (/** @type {string} */ selector) => /** @type {HTMLButtonElement} */ (el.dateNav.querySelector(selector));
  dateButton('[data-step="-1"]').disabled = isFirst;
  dateButton("[data-today]").disabled = isFirst;
  dateButton('[data-step="1"]').disabled = isSearching;
  for (const chip of /** @type {NodeListOf<HTMLElement>} */ ($("periodMenu").querySelectorAll("[data-period]"))) {
    setPressed(chip, chip.dataset.period === state.period);
  }
}

/**
 * @param {string | import("../lib/html.js").Html} attribute
 * @param {string} label
 * @param {string[]} icon
 */
function activeFilter(attribute, label, icon) {
  const text = `${label} – ${t("common.remove")}`;
  return html`<button type="button" class="active-filter" ${attribute} title="${text}" aria-label="${text}">${svg(icon)}</button>`;
}

/** Shows the chosen filters as small icons; a tap removes one. */
export function syncActiveFilters() {
  if (!el.activeFilters) return;
  const { near } = state;
  const items = [...state.categoriesOn].map((name) =>
    activeFilter(html`data-remove-category="${name}"`, name, state.categoryIcons.get(name) || ICON.fallback));
  if (near.radius) items.push(activeFilter("data-remove-near", t("near.radiusLong", { km: near.radius }), ICON.near));
  if (near.sort) items.push(activeFilter("data-remove-near-sort", t("near.sortLong"), ICON.sort));
  for (const a of ATTRS) if (state.attrsOn.has(a.key)) items.push(activeFilter(html`data-remove-attr="${a.key}"`, a.label, a.icon));
  setHtml(el.activeFilters, html`${items}`);
  el.filterCount.hidden = items.length === 0;
  el.filterCount.textContent = String(items.length);
  el.filterToggle.classList.toggle("has-filters", items.length > 0);
}

/* openLitfass – toolbar of the list
   [‹] [today] [date] [›] … [filter button] [Tag | Wochenende | Zeitraum]
   [Von] [Bis]. On narrow windows the period is in a second row and its two
   date fields are in a third one. */
import { t } from "../i18n.js";
import { ICON, svg } from "../icons.js";
import { editRange } from "../lib/dates.js";
import { rangeText } from "../lib/format.js";
import { html, setHtml } from "../lib/html.js";
import { $, currentRange, el, state, todayISO } from "../state.js";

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

// One of three; the free period has a date field for each of its ends.
/**
 * @param {import("../lib/dates.js").Period} period
 * @param {import("../lib/html.js").Html} label
 */
function periodChoice(period, label) {
  return html`<label class="period-switch__choice"><input type="radio" name="period" value="${period}">${label}</label>`;
}

/**
 * @param {string} id
 * @param {string} label
 */
function dateField(id, label) {
  return html`<label class="period-range__field"><span>${label}</span><input type="date" id="${id}" required></label>`;
}

function periodSwitch() {
  return html`<fieldset class="period" id="periodSwitch"><legend class="sr-only">${t("period.label")}</legend>
    <div class="period-switch">
      ${periodChoice("tag", html`<span>${t("period.day")}</span>`)}
      ${periodChoice("wochenende", html`<span>${t("period.weekend")}</span>`)}
      ${periodChoice("zeitraum", html`<span>${t("period.label")}</span>`)}
    </div>
    <div class="period-range" id="periodFields" hidden>
      ${dateField("periodFrom", t("period.from"))}
      ${dateField("periodTo", t("period.until"))}
    </div>
  </fieldset>`;
}

/** Builds the toolbar. The date opens the date picker of the browser. */
export function buildToolbar() {
  setHtml(el.dateNav, html`<div class="date-nav__row">
    ${iconButton("date-step", html`data-step="-1"`, t("period.earlier"), svg(ICON.back))}
    ${iconButton("date-step", "data-today", t("period.backToToday"), svg(ICON.calendarToday))}
    <label class="date-label" title="${t("period.pickDate")}"><span class="date-label__text" id="dateText"></span>${svg(ICON.calendar)}
      <input type="date" class="date-input" id="dateInput" aria-label="${t("period.pickDate")}"></label>
    ${iconButton("date-step", html`data-step="1"`, t("period.later"), svg(ICON.forward))}
    ${iconButton("filter-toggle", html`id="filterToggle" aria-haspopup="dialog"`, t("filter.label"),
      html`${svg(ICON.filter)}<span class="badge" id="filterCount" hidden></span>`)}</div>
    ${periodSwitch()}`);
  for (const id of ["dateText", "dateInput", "filterToggle", "filterCount", "periodSwitch", "periodFields", "periodFrom", "periodTo"]) {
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
  syncPeriod(isSearching, range, today);
}

/**
 * @param {boolean} isSearching
 * @param {{ from: string, to: string }} range
 * @param {string} today
 */
function syncPeriod(isSearching, range, today) {
  const isFree = state.period === "zeitraum";
  el.periodSwitch.disabled = isSearching;
  for (const choice of /** @type {NodeListOf<HTMLInputElement>} */ (el.periodSwitch.querySelectorAll('[name="period"]'))) {
    choice.checked = choice.value === state.period;
  }
  el.periodFields.hidden = !isFree;
  el.periodFrom.min = today;
  el.periodTo.min = range.from;
  // The latest day the field offers: as many days as a period may have.
  el.periodTo.max = editRange("to", "9999-12-31", range, today).to;
  // Only when it differs: writing a field while its date is typed starts over.
  if (el.periodFrom.value !== range.from) el.periodFrom.value = range.from;
  if (el.periodTo.value !== range.to) el.periodTo.value = range.to;
}
